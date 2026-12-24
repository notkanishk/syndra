package propagation

import (
	"context"
	"errors"
	"net"
	"os"
	"regexp"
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

// A lifecycle word Syndra does not know halts as read_only, as the add-on
// reads one: the reason is a word the pages say, not the add-on's own.
func TestAnUnknownLifecycleHaltsAsReadOnly(t *testing.T) {
	for in, want := range map[string]string{"": "", "active": "", "draining": "draining", "read_only": "read_only", "readonly": "read_only"} {
		if got := haltReason(addons.HealthState{State: addons.StateAnswering, Lifecycle: in}); got != want {
			t.Errorf("haltReason(%q) = %q, want %q", in, got, want)
		}
	}
}

// A version hold (the add-on's version_check holds apply) halts both passes
// as addon_outdated before anything is claimed: a revocation queued while
// held is not sent and spends no attempt, however many passes run, and lands
// on the first pass after the hold ends (design-version-check §7, slice 9g).
func TestAVersionHoldWaitsUnsentAndLandsWhenItEnds(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	held := true
	t.Cleanup(swap(&addonState, func(string) addons.HealthState {
		return addons.HealthState{State: addons.StateAnswering, Held: held}
	}))
	t.Cleanup(swap(&registeredAddons, func() []addons.Registration { return []addons.Registration{{Target: "truenas"}} }))
	queued := true
	claims := 0
	t.Cleanup(swap(&claimRevocations, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
		if target == db.TargetZitadel || !queued {
			return nil, nil
		}
		claims++
		return []models.PendingPropagation{addonRow("lock-1")}, nil
	}))
	sends := 0
	t.Cleanup(swap(&markSending, func(context.Context, string) error { sends++; return nil }))
	t.Cleanup(swap(&countPendingFor, func(context.Context, string) (int, error) { return 2, nil }))

	for pass := range 3 {
		bg, err := DrainRevocations(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		op, err := DrainAddon(context.Background(), "truenas")
		if err != nil {
			t.Fatal(err)
		}
		if !bg.Halted || bg.Reason != addons.ReasonAddonOutdated || bg.HaltedTarget != "truenas" {
			t.Fatalf("pass %d runner: want a halt as addon_outdated naming truenas, got %+v", pass, bg)
		}
		if !op.Halted || op.Reason != addons.ReasonAddonOutdated || op.Waiting != 2 {
			t.Fatalf("pass %d send: want a halt as addon_outdated saying how many wait, got %+v", pass, op)
		}
	}
	if claims != 0 || sends != 0 || len(h.dispatched) != 0 {
		t.Fatalf("held: nothing claimed, no attempt spent, nothing sent; got %d claims, %d attempts, %d sent", claims, sends, len(h.dispatched))
	}

	held = false
	if _, err := DrainRevocations(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sends != 1 || len(h.applied) != 1 || h.applied[0] != "lock-1" {
		t.Fatalf("the first pass after the hold sends the revocation once: %d attempts, applied %v", sends, h.applied)
	}
}

// The hold is the add-on's answer, so it halts only an answering target: one
// that is down halts as down. It comes before the maintenance switch, whose
// next step (make it active) would not send anything either.
func TestHaltReasonReadsTheVersionHold(t *testing.T) {
	for _, tc := range []struct {
		st   addons.HealthState
		want string
	}{
		{addons.HealthState{State: addons.StateAnswering, Held: true}, addons.ReasonAddonOutdated},
		{addons.HealthState{State: addons.StateAnswering, Held: true, Lifecycle: "draining"}, addons.ReasonAddonOutdated},
		{addons.HealthState{State: addons.StateAppUnreachable, Held: true}, string(addons.StateAppUnreachable)},
		{addons.HealthState{State: addons.StateAnswering}, ""},
	} {
		if got := haltReason(tc.st); got != tc.want {
			t.Errorf("haltReason(%+v) = %q, want %q", tc.st, got, tc.want)
		}
	}
}

// The waiting-removals count is asked only while the pass halts for the
// version hold, and is then the outbox's count (slice 9g).
func TestHeldRemovalsCountsOnlyWhileTheHoldHalts(t *testing.T) {
	stubAddonDrain(t)
	asked := 0
	t.Cleanup(swap(&countRemovals, func(_ context.Context, target string) (int, error) { asked++; return 3, nil }))
	for _, tc := range []struct {
		st   addons.HealthState
		want int
	}{
		{addons.HealthState{State: addons.StateAnswering, Held: true}, 3},
		{addons.HealthState{State: addons.StateAnswering}, 0},
		{addons.HealthState{State: addons.StateAnswering, Lifecycle: "read_only"}, 0},
		{addons.HealthState{State: addons.StateAddonUnreachable, Held: true}, 0},
	} {
		asked = 0
		t.Cleanup(swap(&addonState, func(string) addons.HealthState { return tc.st }))
		n, err := HeldRemovals(context.Background(), "truenas")
		if err != nil || n != tc.want || (asked == 1) != (tc.want > 0) {
			t.Errorf("%+v: got %d (%v), asked %d times, want %d", tc.st, n, err, asked, tc.want)
		}
	}
}
