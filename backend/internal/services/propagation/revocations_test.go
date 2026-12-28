package propagation

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
	"syndra/internal/models"
)

// 1.24/1.25 — the one background drain, and the properties that make it safe to
// have one at all.

func revokeRows(ids ...string) func(context.Context, string, int) ([]models.PendingPropagation, error) {
	return func(context.Context, string, int) ([]models.PendingPropagation, error) {
		out := make([]models.PendingPropagation, 0, len(ids))
		for _, id := range ids {
			out = append(out, models.PendingPropagation{
				ID: id, Target: db.TargetZitadel, OpType: "revoke",
				UserID: "u", ProjectID: "p", RoleKeys: []string{"r"},
			})
		}
		return out, nil
	}
}

func TestDrainRevocations_DispatchesWithdrawals(t *testing.T) {
	stubDrainDeps(t)
	t.Cleanup(swap(&claimRevocations, revokeRows("r1")))
	// A live grant the revoke has to remove, or alreadyExists short-circuits.
	liveUserGrant = func(context.Context, string, string) (string, map[string]bool, error) {
		return "g1", map[string]bool{"r": true}, nil
	}
	var removed string
	zitadelRemoveUserGrant = func(_ context.Context, _, grantID string) error { removed = "called"; _ = grantID; return nil }
	var applied string
	markApplied = func(_ context.Context, id string) error { applied = id; return nil }

	res, err := DrainRevocations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if removed == "" || applied != "r1" || res.Applied != 1 {
		t.Fatalf("want the revoke dispatched and settled, got removed=%q applied=%q res=%+v", removed, applied, res)
	}
}

// The runner must be unable to reach a grant. It is asserted as "it never asks
// the question": the operator claim is the only seam that can return a
// conferring row, and the runner does not hold it.
func TestDrainRevocations_NeverUsesTheUnrestrictedClaim(t *testing.T) {
	stubDrainDeps(t)
	t.Cleanup(swap(&claimRevocations, revokeRows()))
	claimPending = func(context.Context, string, int) ([]models.PendingPropagation, error) {
		t.Fatal("the background runner must never use the unrestricted claim: it can return access-conferring rows")
		return nil, nil
	}
	claimOne = func(context.Context, string, string) (*models.PendingPropagation, bool, error) {
		t.Fatal("the background runner must not reach the targeted claim either")
		return nil, false, nil
	}
	if _, err := DrainRevocations(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Sharing the operator drain's lock is the point: two drains dispatching one
// subject's rows concurrently is the interleaving the lock exists to forbid.
// Losing it is not an error and not a spin — the pass returns and the next tick
// tries again, so a busy operator drain slows this runner instead of starving it.
func TestDrainRevocations_YieldsToAConcurrentDrainWithoutClaiming(t *testing.T) {
	stubDrainDeps(t)
	acquireDrainLock = func(context.Context) (func(), bool, error) { return nil, false, nil }
	t.Cleanup(swap(&claimRevocations, func(context.Context, string, int) ([]models.PendingPropagation, error) {
		t.Fatal("nothing may be claimed without the drain lock")
		return nil, nil
	}))

	res, err := DrainRevocations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Halted || res.Reason != "drain_in_progress" {
		t.Fatalf("want halted/drain_in_progress, got %+v", res)
	}
}

// One probe, not a retry budget. A switched-off target must cost a reachability
// check, or an outage exhausts every revocation's attempts and halts the runner
// permanently on the row class where a silent permanent stop is worst.
func TestDrainRevocations_UnreachableTargetCostsAProbeNotABudget(t *testing.T) {
	stubDrainDeps(t)
	zitadelReachable = func(context.Context) bool { return false }
	t.Cleanup(swap(&claimRevocations, func(context.Context, string, int) ([]models.PendingPropagation, error) {
		t.Fatal("an unreachable target must be discovered before anything is claimed")
		return nil, nil
	}))
	requeue = func(context.Context, string, string) (int, error) {
		t.Fatal("nothing may spend a retry when nothing was dispatched")
		return 0, nil
	}

	res, err := DrainRevocations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Halted || res.Reason != "zitadel_offline" {
		t.Fatalf("want halted/zitadel_offline, got %+v", res)
	}
}

// The retry budget matters more here than in the operator drain, because
// nobody is watching. A spent row that halted the pass without going terminal
// was re-claimed first on every tick — so every revocation queued behind it
// never drained, for ever, on the one row class where delay IS the exposure.
func TestDrainRevocations_ASpentRowDoesNotBlockTheOnesBehindIt(t *testing.T) {
	stubDrainDeps(t)
	rows := revokeRows("r1", "r2")
	t.Cleanup(swap(&claimRevocations, func(ctx context.Context, target string, limit int) ([]models.PendingPropagation, error) {
		out, err := rows(ctx, target, limit)
		if err != nil {
			return nil, err
		}
		out[0].Attempts = maxRetries
		return out, nil
	}))
	liveUserGrant = func(context.Context, string, string) (string, map[string]bool, error) {
		return "g1", map[string]bool{"r": true}, nil
	}
	zitadelRemoveUserGrant = func(context.Context, string, string) error { return statusErr(503) }
	var requeued []string
	requeue = func(_ context.Context, id, _ string) (int, error) {
		requeued = append(requeued, id)
		return 1, nil
	}
	failed := map[string]string{}
	markFailed = func(_ context.Context, id, msg string) error { failed[id] = msg; return nil }

	res, err := DrainRevocations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Halted {
		t.Fatalf("a spent revocation must not stop the runner: %+v", res)
	}
	if res.Exhausted != 1 || failed["r1"] == "" {
		t.Fatalf("the spent row must be terminal with a reason: %+v %v", res, failed)
	}
	if len(requeued) != 1 || requeued[0] != "r2" {
		t.Fatalf("the revocation behind it must still be attempted: %v", requeued)
	}
}

// The seam is not merely named right — it is bound to the restricted claim. A
// deps.go edit pointing it at the unrestricted one would pass every test above,
// because the fakes replace it.
func TestRevocationSeamIsBoundToTheRestrictedClaim(t *testing.T) {
	b, err := os.ReadFile("deps.go")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`claimRevocations\s*=\s*db\.ClaimPendingRevocations`).Match(b) {
		t.Fatal("claimRevocations must bind to db.ClaimPendingRevocations, the only claim that cannot return a conferring row")
	}
	src, err := os.ReadFile("revocations.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"claimPending(", "claimOne("} {
		if strings.Contains(string(src), forbidden) {
			t.Errorf("the background runner must not call %s", forbidden)
		}
	}
}

// §17 — the add-on leg. A target revocation queues an `apply` row, and before
// this the background runner claimed only `revoke`: the lock sat in the queue
// while the response told the operator it drains on its own.
//
// The dispatcher is the entitlement one, not the Zitadel one — a TrueNAS row has
// no project and no roles for that path to send.
func TestDrainRevocations_DrainsAddonWithdrawals(t *testing.T) {
	h := stubAddonDrain(t)
	t.Cleanup(swap(&registeredAddons, func() []addons.Registration {
		return []addons.Registration{{Target: "truenas"}}
	}))
	t.Cleanup(swap(&claimRevocations, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
		if target == db.TargetZitadel {
			return nil, nil
		}
		return []models.PendingPropagation{addonRow("lock-1")}, nil
	}))

	res, err := DrainRevocations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 1 || h.dispatched[0].Subject != "sub-1" {
		t.Fatalf("the queued lock must be dispatched to its target, got %+v", h.dispatched)
	}
	if res.Applied != 1 {
		t.Fatalf("want the lock applied, got %+v", res)
	}
}

// An unreachable NAS must not stop a door system's revocation, and neither must
// stop Zitadel's. Each leg is a separate deployment with a separate outage.
func TestDrainRevocations_OneTargetsOutageDoesNotStopAnother(t *testing.T) {
	h := stubAddonDrain(t)
	h.reachable = false
	t.Cleanup(swap(&registeredAddons, func() []addons.Registration {
		return []addons.Registration{{Target: "truenas"}}
	}))
	t.Cleanup(swap(&claimRevocations, revokeRows("r1")))
	liveUserGrant = func(context.Context, string, string) (string, map[string]bool, error) {
		return "g1", map[string]bool{"r": true}, nil
	}
	var applied []string
	markApplied = func(_ context.Context, id string) error { applied = append(applied, id); return nil }

	res, err := DrainRevocations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0] != "r1" {
		t.Fatalf("Zitadel's revoke must still land while the add-on is down, got %v", applied)
	}
	if !res.Halted || res.HaltedTarget != "truenas" || res.Reason != "addon_unreachable" {
		t.Errorf("the unreachable target must be named rather than folded into a total: %+v", res)
	}
}

// The unattended runner reports a halt for an unreachable add-on only when it
// has changes queued (or the count can't be read), as the operator's drain does.
func TestDrainRevocations_UnreachableAddonWithNothingQueuedIsNotAHalt(t *testing.T) {
	for _, tc := range []struct {
		waiting int
		halted  bool
	}{{0, false}, {2, true}} {
		h := stubAddonDrain(t)
		h.reachable = false
		t.Cleanup(swap(&registeredAddons, func() []addons.Registration { return []addons.Registration{{Target: "truenas"}} }))
		t.Cleanup(swap(&claimRevocations, revokeRows()))
		t.Cleanup(swap(&countPendingFor, func(context.Context, string) (int, error) { return tc.waiting, nil }))
		res, err := DrainRevocations(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if res.Halted != tc.halted {
			t.Errorf("waiting=%d: halted=%v, want %v: %+v", tc.waiting, res.Halted, tc.halted, res)
		}
	}
}

// A row deferred when nothing went out (attempts 0, not_before set) that the
// runner later sends is an automatic try like any other: the history says
// Syndra sent it on its own, try 1.
func TestDrainRevocations_AuditsADeferredRowItSends(t *testing.T) {
	stubAddonDrain(t)
	t.Cleanup(swap(&registeredAddons, func() []addons.Registration { return []addons.Registration{{Target: "truenas"}} }))
	due := time.Now().Add(-time.Minute)
	t.Cleanup(swap(&claimRevocations, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
		if target == db.TargetZitadel {
			return nil, nil
		}
		row := addonRow("lock-1")
		row.NotBefore = &due
		return []models.PendingPropagation{row}, nil
	}))
	var action string
	var audited map[string]any
	insertAudit = func(_ context.Context, _, _, act, _ string, details any) error {
		action, audited = act, details.(map[string]any)
		return nil
	}
	if _, err := DrainRevocations(context.Background()); err != nil {
		t.Fatal(err)
	}
	if action != "propagation.retried" || audited["try"] != 1 || audited["outcome"] != "applied" {
		t.Fatalf("a deferred row sent on its own must be audited as try 1, got %q %v", action, audited)
	}
}

// A deferred row sent again by itself, where again nothing went out, spends no
// try, so its audit line says how many are spent and no try number: it never
// repeats "try 1" each time the row is deferred (8e, from 8b fix round 3).
func TestDrainRevocations_AReDeferredRowSaysNoTryWasSpent(t *testing.T) {
	h := stubAddonDrain(t)
	closed := addons.CallResponse{Outcome: addons.OutcomeUnreached,
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Err: closed.Err, Why: addons.Unread(closed)}
	t.Cleanup(swap(&registeredAddons, func() []addons.Registration { return []addons.Registration{{Target: "truenas"}} }))
	due := time.Now().Add(-time.Minute)
	t.Cleanup(swap(&claimRevocations, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
		if target == db.TargetZitadel {
			return nil, nil
		}
		row := addonRow("lock-1")
		row.NotBefore = &due
		return []models.PendingPropagation{row}, nil
	}))
	var audited map[string]any
	insertAudit = func(_ context.Context, _, _, _, _ string, details any) error {
		audited = details.(map[string]any)
		return nil
	}
	if _, err := DrainRevocations(context.Background()); err != nil {
		t.Fatal(err)
	}
	if audited["outcome"] != "not_sent" || audited["tries_spent"] != 0 {
		t.Fatalf("a re-deferred row must say nothing went out and no try was spent, got %v", audited)
	}
	if _, numbered := audited["try"]; numbered {
		t.Fatalf("a re-deferred row must carry no try number, got %v", audited)
	}
}

// An add-on an operator set to read-only or draining refuses every change, so
// neither the runner nor the operator's Send sends its rows: the pass halts
// on the switch, says how many wait, and spends nothing.
func TestAddonPassesHaltOnTheMaintenanceSwitch(t *testing.T) {
	for _, lifecycle := range []string{"read_only", "draining"} {
		h := stubAddonDrain(t, addonRow("o1"))
		t.Cleanup(swap(&registeredAddons, func() []addons.Registration { return []addons.Registration{{Target: "truenas"}} }))
		t.Cleanup(swap(&claimRevocations, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
			if target == db.TargetZitadel {
				return nil, nil
			}
			return []models.PendingPropagation{addonRow("lock-1")}, nil
		}))
		t.Cleanup(swap(&addonState, func(string) addons.HealthState {
			return addons.HealthState{State: addons.StateAnswering, Lifecycle: lifecycle}
		}))
		t.Cleanup(swap(&countPendingFor, func(context.Context, string) (int, error) { return 2, nil }))

		bg, err := DrainRevocations(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		op, err := DrainAddon(context.Background(), "truenas")
		if err != nil {
			t.Fatal(err)
		}
		if len(h.dispatched) != 0 {
			t.Fatalf("%s: nothing may be sent to a target in maintenance, sent %d", lifecycle, len(h.dispatched))
		}
		if !bg.Halted || bg.Reason != lifecycle || bg.HaltedTarget != "truenas" {
			t.Errorf("%s runner: want a halt on the switch naming truenas, got %+v", lifecycle, bg)
		}
		if !op.Halted || op.Reason != lifecycle {
			t.Errorf("%s send: want a halt on the switch, got %+v", lifecycle, op)
		}
		if op.Waiting != 2 {
			t.Errorf("%s: the halt must say how many wait, got %+v", lifecycle, op)
		}
	}
}

// haltOf is haltWhy's reason, "" when the pass may send.
func haltOf(st addons.HealthState) string {
	if why := haltWhy(st); why != nil {
		return why.Reason
	}
	return ""
}

// A lifecycle word Syndra does not know halts as read_only, as the add-on
// reads one: the reason is a word the pages say, not the add-on's own.
func TestAnUnknownLifecycleHaltsAsReadOnly(t *testing.T) {
	for in, want := range map[string]string{"": "", "active": "", "draining": "draining", "read_only": "read_only", "readonly": "read_only"} {
		if got := haltOf(addons.HealthState{State: addons.StateAnswering, Lifecycle: in}); got != want {
			t.Errorf("haltWhy(%q) = %q, want %q", in, got, want)
		}
	}
}

// A version hold never halts a pass (design-version-check §14): the add-on
// holds each change that needs a changed function, the row records the
// functions it named and waits with no attempt spent, and the row behind it
// is sent in the same pass.
func TestAVersionHoldHoldsTheRowAndSendsTheOneBehindIt(t *testing.T) {
	h := stubAddonDrain(t, addonRow("held"), addonRow("sent"))
	t.Cleanup(swap(&applyEntitlement, func(_ context.Context, req addons.ApplyRequest) addons.ApplyResponse {
		h.dispatched = append(h.dispatched, req)
		if req.CallID == "held" {
			return addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: addons.CodeTargetVersionUnsupported,
				Why: addons.Why{Reason: addons.ReasonAddonOutdated, Detail: "user.update"}, Held: addons.VersionHold{Functions: []string{"user.update"}, Refused: true}}
		}
		return addons.ApplyResponse{Outcome: addons.OutcomeSucceeded}
	}))
	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if res.Halted || len(h.dispatched) != 2 || !slices.Equal(h.applied, []string{"sent"}) || res.Held != 1 || res.Requeued != 1 {
		t.Fatalf("the pass goes on past a held row: %+v, sent %d, applied %v", res, len(h.dispatched), h.applied)
	}
	if !slices.Equal(h.released, []string{"held"}) || len(h.heldBy) != 1 || !slices.Equal(h.heldBy[0], []string{"user.update"}) ||
		h.attempts != 0 {
		t.Fatalf("the held row waits with what held it and no attempt spent: released %v, held by %v, attempts %d",
			h.released, h.heldBy, h.attempts)
	}
	if haltOf(addons.HealthState{State: addons.StateAnswering}) != "" {
		t.Fatal("an answering active target halts nothing")
	}
}

// An outage defers a row with no functions: it carries no hold reason.
func TestAnOutageDefersARowHeldByNothing(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	closed := addons.CallResponse{Outcome: addons.OutcomeUnreached, Err: errors.New("dial tcp: connection refused")}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Err: closed.Err, Why: addons.Unread(closed)}
	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if res.Held != 0 {
		t.Fatalf("an outage is not counted as held: %+v", res)
	}
	if len(h.heldBy) != 1 || h.heldBy[0] != nil {
		t.Fatalf("an outage holds by no function, got %v", h.heldBy)
	}
}

// What a version hold keeps waiting is the add-on's refusals, counted only
// under a function the report lists as not unchanged, and never as zero.
func TestWaitingCountsOnlyTheReportsHeldFunctions(t *testing.T) {
	stubAddonDrain(t)
	var asked []string
	var askedAll bool
	t.Cleanup(swap(&countRemovals, func(_ context.Context, _ string, all bool, functions, _ []string) (int, error) {
		askedAll, asked = all, functions
		return 3, nil
	}))
	t.Cleanup(swap(&countByFunction, func(context.Context, string) (map[string]int, error) {
		return map[string]int{"user.update": 5, "pool.dataset.set_quota": 1, "user.query": 2, "not.in.report": 4}, nil
	}))
	report := addons.VersionCheck{State: "changed", Functions: []addons.VersionFunction{
		{Name: "user.update", Verdict: "changed"},
		{Name: "pool.dataset.set_quota", Verdict: "missing"},
		{Name: "user.query", Verdict: "unchanged"},
		{Name: "group.query", Verdict: "changed"},
	}}
	removals, byFunction, err := Waiting(context.Background(), "truenas", report)
	want := map[string]int{"user.update": 5, "pool.dataset.set_quota": 1}
	if err != nil || removals != 3 || !maps.Equal(byFunction, want) {
		t.Fatalf("got %d %v (%v), want 3 %v", removals, byFunction, err, want)
	}
	// The removals are counted under the same functions (CountWaitingRemovals).
	if askedAll || !slices.Equal(asked, []string{"user.update", "pool.dataset.set_quota", "group.query"}) {
		t.Fatalf("removals counted under %v, want the report's held functions", asked)
	}
	// The whole-version gate's report names no function and holds every one: all held rows.
	if _, _, err := Waiting(context.Background(), "truenas", addons.VersionCheck{State: "changed"}); err != nil || !askedAll || asked != nil {
		t.Fatalf("a report naming no function counts every held removal: asked %v (%v)", asked, err)
	}
	// A changed report that lists only unchanged functions holds none of them:
	// no removal is counted under it, never every held one (all above).
	t.Cleanup(swap(&countRemovals, func(_ context.Context, _ string, all bool, functions, _ []string) (int, error) {
		askedAll, asked = all, functions
		if !all && len(functions) == 0 {
			return 0, nil // rows naming one of no functions: none
		}
		return 3, nil
	}))
	onlyUnchanged := addons.VersionCheck{State: "changed", Functions: []addons.VersionFunction{{Name: "user.query", Verdict: "unchanged"}}}
	if removals, byFunction, err := Waiting(context.Background(), "truenas", onlyUnchanged); err != nil || removals != 0 || byFunction != nil || askedAll || len(asked) != 0 {
		t.Fatalf("a report listing only unchanged functions: %d %v, asked %v (%v); want 0, under no function", removals, byFunction, asked, err)
	}
	t.Cleanup(swap(&countRemovals, func(context.Context, string, bool, []string, []string) (int, error) {
		t.Fatal("a report holding nothing reads nothing")
		return 0, nil
	}))
	for _, state := range []string{"unchanged", "unread", ""} {
		if removals, byFunction, _ := Waiting(context.Background(), "truenas", addons.VersionCheck{State: state}); removals != 0 || byFunction != nil {
			t.Fatalf("a %q report counts nothing: %d %v", state, removals, byFunction)
		}
	}
}

// A narrowed record leaves the report unchanged, and its account's removal
// ended at the plan's blocked, so it is counted under the narrowed accounts
// alone, under no held function (design-version-check §12.4).
func TestWaitingCountsANarrowedAccountsRemoval(t *testing.T) {
	stubAddonDrain(t)
	var functions, narrowed []string
	var all bool
	t.Cleanup(swap(&countRemovals, func(_ context.Context, _ string, a bool, f, n []string) (int, error) {
		all, functions, narrowed = a, f, n
		return 1, nil
	}))
	t.Cleanup(swap(&countByFunction, func(context.Context, string) (map[string]int, error) {
		t.Fatal("an unchanged report counts no held change")
		return nil, nil
	}))
	report := addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{{
		Name: "user.update", Verdict: "unchanged",
		Observed: []addons.ObservedRecord{{Subject: "kane", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}, {Subject: "edge", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}},
	}}}
	removals, byFunction, err := Waiting(context.Background(), "truenas", report)
	if err != nil || removals != 1 || byFunction != nil {
		t.Fatalf("got %d %v (%v), want 1 and no function", removals, byFunction, err)
	}
	if all || len(functions) != 0 || !slices.Equal(narrowed, []string{"kane", "edge"}) {
		t.Fatalf("counted under %v and %v, want no function and the narrowed accounts", functions, narrowed)
	}
}

// A function the add-on stopped keeps its schema's verdict, unchanged, and
// its report's state with it (design-version-check §12.2): the report halts
// all the same (VersionCheck.Halts), so what it holds is waiting, counted
// under the stopped function, beside a narrowed account's removal.
func TestWaitingCountsAStoppedFunctionsHeldChanges(t *testing.T) {
	stubAddonDrain(t)
	var functions, narrowed []string
	var all bool
	t.Cleanup(swap(&countRemovals, func(_ context.Context, _ string, a bool, f, n []string) (int, error) {
		all, functions, narrowed = a, f, n
		return 2, nil
	}))
	t.Cleanup(swap(&countByFunction, func(context.Context, string) (map[string]int, error) {
		return map[string]int{"user.update": 4, "user.query": 1}, nil
	}))
	report := addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{
		{Name: "user.update", Verdict: "unchanged", Observed: []addons.ObservedRecord{{Subject: "kane", SeenAt: "2026-12-28T08:35:12Z"}, {Subject: "edge", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}}},
		{Name: "user.query", Verdict: "unchanged"},
	}}
	removals, byFunction, err := Waiting(context.Background(), "truenas", report)
	if err != nil || removals != 2 || !maps.Equal(byFunction, map[string]int{"user.update": 4}) {
		t.Fatalf("got %d %v (%v), want 2 and user.update's 4", removals, byFunction, err)
	}
	if all || !slices.Equal(functions, []string{"user.update"}) || !slices.Equal(narrowed, []string{"edge"}) {
		t.Fatalf("counted under %v and %v, want user.update and the narrowed account", functions, narrowed)
	}
}

// A halt while checking carries the last miss's cause and wait, so Try again
// and the one-row pass word it as the monitor saw it (HaltWhy).
func TestACheckingHaltCarriesTheLastMissesCause(t *testing.T) {
	st := addons.HealthState{State: addons.StateChecking, LastMiss: addons.StateAddonUnreachable, LastMissCause: addons.CauseTimeout, RetryAfter: 30}
	want := addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseTimeout, RetryAfter: 30}
	if got := haltWhy(st); got == nil || *got != want {
		t.Fatalf("haltWhy = %+v, want %+v", got, want)
	}
	t.Cleanup(swap(&addonState, func(string) addons.HealthState { return st }))
	res, err := SendAddonRow(context.Background(), "truenas", "o1")
	if err != nil || !res.Halted || res.Unsent == nil || *res.Unsent != want {
		t.Fatalf("SendAddonRow = %+v %v, want halted with %+v", res, err, want)
	}
}
