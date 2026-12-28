package propagation

import (
	"context"
	"encoding/json"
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

// 1.10's deferred add-on dispatcher, and 1.22's first read path.
//
// The property under everything here: an operator-initiated change is an
// approval, and the diff that was approved is the diff that lands.

func addonRow(id string) models.PendingPropagation {
	return models.PendingPropagation{ID: id, Target: "truenas", OpType: "apply", UserID: "sub-1"}
}

type addonHarness struct {
	reachable  bool
	dispatched []addons.ApplyRequest
	resp       addons.ApplyResponse
	intent     db.EntitlementIntent
	intentErr  error
	applied    []string
	failed     map[string]string
	refused    []string
	// conflicted are the rows settled on a binding's conflict (db.WaitReasonBindingConflict).
	conflicted []string
	// stale are the rows settled as PLAN_STALE (db.WaitReasonPlanStale).
	stale    []string
	requeued []string
	released []string
	// deferredFor is how long each deferred row waits before it is due, and
	// heldBy the functions each was held for (held_by).
	deferredFor []time.Duration
	heldBy      [][]string
	attempts    int
	// bases is what the drain recorded as the target's observed state. The
	// assertions on it are mostly negative: an apply the add-on could not read
	// back must record NOTHING here.
	bases []db.MergeBase
	// findings is the standing findings the drain raised (a blocked apply's
	// binding conflict, 7t-3).
	findings []db.MergeFinding
	// bound is the backend's recorded bindings by subject.
	bound map[string]db.TargetBinding
}

func stubAddonDrain(t *testing.T, rows ...models.PendingPropagation) *addonHarness {
	t.Helper()
	stubDrainDeps(t)
	// No busy run carries over from another test (busySince is per process).
	busySince.Lock()
	clear(busySince.at)
	busySince.Unlock()
	h := &addonHarness{
		reachable: true,
		failed:    map[string]string{},
		resp:      addons.ApplyResponse{Outcome: addons.OutcomeSucceeded},
		intent: db.EntitlementIntent{
			OutboxID: "o1", Target: "truenas", SubjectID: "sub-1",
			Fingerprint: "fp-1", Version: 3,
			DesiredJSON: []byte(`{"group":["lab_makers"],"enabled":true}`),
		},
	}
	t.Cleanup(swap(&claimPending, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
		if target != "truenas" {
			t.Fatalf("the claim must be scoped to the dispatched target, got %q", target)
		}
		return rows, nil
	}))
	t.Cleanup(swap(&addonState, func(string) addons.HealthState {
		if h.reachable {
			return addons.HealthState{State: addons.StateAnswering}
		}
		return addons.HealthState{State: addons.StateAddonUnreachable, Cause: addons.CauseNoAnswer}
	}))
	t.Cleanup(swap(&saveMergeFinding, func(_ context.Context, f db.MergeFinding) error {
		h.findings = append(h.findings, f)
		return nil
	}))
	t.Cleanup(swap(&systemName, func(context.Context, string) string { return "TrueNAS" }))
	// Nobody has a binding unless a test says so: an apply is then a create.
	t.Cleanup(swap(&getBinding, func(_ context.Context, target, subject string) (db.TargetBinding, bool, error) {
		b, ok := h.bound[subject]
		return b, ok, nil
	}))
	t.Cleanup(swap(&saveMergeBase, func(_ context.Context, b db.MergeBase) error {
		h.bases = append(h.bases, b)
		return nil
	}))
	t.Cleanup(swap(&readIntent, func(context.Context, string) (db.EntitlementIntent, error) {
		return h.intent, h.intentErr
	}))
	t.Cleanup(swap(&applyEntitlement, func(_ context.Context, req addons.ApplyRequest) addons.ApplyResponse {
		h.dispatched = append(h.dispatched, req)
		return h.resp
	}))
	markApplied = func(_ context.Context, id string) error { h.applied = append(h.applied, id); return nil }
	markFailed = func(_ context.Context, id, msg string) error { h.failed[id] = msg; return nil }
	// A refusal is a failure too, marked so the runner holds the person's next
	// withdrawal (db.WaitReasonTargetRefused); h.refused says which ones.
	t.Cleanup(swap(&markTargetRefused, func(_ context.Context, id, msg string) error {
		h.failed[id] = msg
		h.refused = append(h.refused, id)
		return nil
	}))
	t.Cleanup(swap(&markBindingConflict, func(_ context.Context, id, msg string) error {
		h.failed[id] = msg
		h.conflicted = append(h.conflicted, id)
		return nil
	}))
	t.Cleanup(swap(&markPlanStale, func(_ context.Context, id, msg string) error {
		h.failed[id] = msg
		h.stale = append(h.stale, id)
		return nil
	}))
	requeue = func(_ context.Context, id, _ string) (int, error) {
		h.requeued = append(h.requeued, id)
		h.attempts++
		return h.attempts, nil
	}
	t.Cleanup(swap(&deferRow, func(_ context.Context, id, _ string, after time.Duration, heldBy []string) error {
		h.released = append(h.released, id)
		h.deferredFor = append(h.deferredFor, after)
		h.heldBy = append(h.heldBy, heldBy)
		return nil
	}))
	return h
}

// The approved snapshot is what is dispatched. Re-resolving at drain time would
// send whatever policy says now, which is a different decision wearing the
// approval's plan id.
func TestTheDispatcherSendsTheApprovedSnapshot(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 1 || len(h.applied) != 1 {
		t.Fatalf("want one applied row: %+v", res)
	}
	if len(h.dispatched) != 1 {
		t.Fatalf("want one dispatch, got %d", len(h.dispatched))
	}
	sent := h.dispatched[0]
	if sent.Subject != "sub-1" || sent.Fingerprint != "fp-1" {
		t.Errorf("the subject and the reviewed fingerprint must travel: %+v", sent)
	}
	// The outbox row's id is the dedup token, so a re-drive returns the
	// original outcome rather than converging twice.
	if sent.CallID != "o1" {
		t.Errorf("the call id must be the outbox row: %q", sent.CallID)
	}
	var desired map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`{"group":["lab_makers"],"enabled":true}`), &desired); err != nil {
		t.Fatal(err)
	}
	if len(sent.Desired) != len(desired) || string(sent.Desired["group"]) != string(desired["group"]) {
		t.Errorf("the approved set must be sent verbatim: %v", sent.Desired)
	}
}

// A row citing no approved snapshot must not be dispatched. Sending an empty
// desired state would converge the subject to nothing, which is the most
// destructive possible reading of a missing citation.
func TestARowWithNoApprovedIntentIsFailedRatherThanDispatched(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intentErr = db.ErrNoApprovedIntent

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 0 {
		t.Fatal("nothing may be sent without an approved desired state")
	}
	if res.Failed != 1 || !strings.Contains(h.failed["o1"], "no approved desired state") {
		t.Fatalf("want a named failure: %+v %v", res, h.failed)
	}
}

// A Zitadel-shaped row on an add-on target names a project and roles this
// dispatcher cannot send. Terminal, because no number of retries changes that.
func TestAZitadelShapedRowIsFailedRatherThanRetriedForever(t *testing.T) {
	row := addonRow("o1")
	row.OpType = "add"
	h := stubAddonDrain(t, row)

	res, _ := DrainAddon(context.Background(), "truenas")
	if len(h.dispatched) != 0 || len(h.requeued) != 0 {
		t.Fatal("it must not be dispatched or requeued")
	}
	if res.Failed != 1 || !strings.Contains(h.failed["o1"], `"add"`) {
		t.Fatalf("the failure must name the shape it could not send: %v", h.failed)
	}
}

// A lifecycle refusal accounts as queued, never failed, and does not spend the
// retry budget: the budget exists for real failures, and a maintenance window
// converting every pending change into a failed row is the false finality the
// queued accounting exists to prevent.
func TestALifecycleRefusalRequeuesWithoutFailing(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, LifecycleRefusal: true}

	// The budget is already at its limit, so anything that SPENT one would halt.
	h.attempts = maxRetries

	res, _ := DrainAddon(context.Background(), "truenas")
	if res.Failed != 0 {
		t.Fatalf("a maintenance window is not a failure: %+v", res)
	}
	if res.Requeued != 1 || len(h.released) != 1 {
		t.Fatalf("it must be released back to pending: %+v released=%v", res, h.released)
	}
	if len(h.requeued) != 0 {
		t.Fatal("a maintenance window must not spend a retry: nothing was attempted")
	}
	if res.Halted {
		t.Error("and so it must not halt the pass — a long window would otherwise exhaust every queued row's budget")
	}
}

// The four outcomes are four outcomes. Rejected is terminal, unreached is
// retryable, and indeterminate is neither — retrying it duplicates a mutation
// the target may already hold, and counting it either way asserts what the
// backend does not know.
func TestEachDispatchOutcomeIsRecordedAsItself(t *testing.T) {
	for _, tc := range []struct {
		name           string
		resp           addons.ApplyResponse
		applied, faild int
		requeued       int
		errored        int
	}{
		{"succeeded", addons.ApplyResponse{Outcome: addons.OutcomeSucceeded}, 1, 0, 0, 0},
		{"rejected", addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 400}, 0, 1, 0, 0},
		{"unreached", addons.ApplyResponse{Outcome: addons.OutcomeUnreached}, 0, 0, 1, 0},
		{"indeterminate", addons.ApplyResponse{Outcome: addons.OutcomeIndeterminate}, 0, 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := stubAddonDrain(t, addonRow("o1"))
			h.resp = tc.resp

			res, _ := DrainAddon(context.Background(), "truenas")
			if res.Applied != tc.applied || res.Failed != tc.faild ||
				res.Requeued != tc.requeued || res.Errored != tc.errored {
				t.Fatalf("%s recorded as %+v", tc.name, res)
			}
		})
	}
}

// An apply the add-on answered TARGET_CHANGED (the target changed while it read it) sent
// nothing: the row is requeued with that reason, never left errored as possibly applied, and
// never failed.
func TestATargetThatChangedMidReadIsRequeuedNotInDoubt(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: addons.CodeTargetChanged}
	var reason string
	requeue = func(_ context.Context, _, why string) (int, error) { reason = why; return 1, nil }
	res, _ := DrainAddon(context.Background(), "truenas")
	if res.Requeued != 1 || res.Errored != 0 || res.Failed != 0 || reason != "TrueNAS changed while Syndra was reading it" {
		t.Fatalf("recorded as %+v, reason %q", res, reason)
	}
}

// The add-on's own detail may reach `last_error`; its response body may not.
func TestARefusalRecordsTheAddonsAnswerAndNotItsBody(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 422, Detail: "lab_makers does not exist"}

	DrainAddon(context.Background(), "truenas")
	if !strings.Contains(h.failed["o1"], "lab_makers does not exist") {
		t.Fatalf("the operator needs the reason: %q", h.failed["o1"])
	}
}

// A spent row goes terminal and the pass continues, as it does on the Zitadel
// side. A row left non-terminal at the head of the queue is one every later
// pass re-claims and halts on, which stops everything behind it in silence.
func TestTheAddonDrainTerminatesASpentRowAndKeepsGoing(t *testing.T) {
	spent := addonRow("o1")
	spent.Attempts = maxRetries
	h := stubAddonDrain(t, spent, addonRow("o2"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached}

	res, _ := DrainAddon(context.Background(), "truenas")
	if res.Halted {
		t.Fatalf("one spent row must not stop the queue: %+v", res)
	}
	if res.Failed != 1 || res.Exhausted != 1 {
		t.Fatalf("the spent row must be terminal and counted as such: %+v", res)
	}
	if !strings.Contains(h.failed["o1"], "out of retries") {
		t.Errorf("the reason must say nobody will try again: %q", h.failed["o1"])
	}
	if len(h.refused) != 0 {
		t.Errorf("an unreachable target refused nothing; marking it refused would hold the person's next withdrawal: %v", h.refused)
	}
	if len(h.requeued) != 1 || h.requeued[0] != "o2" {
		t.Fatalf("the pass must reach the rows behind it: %v", h.requeued)
	}
}

// A drain holds one dispatcher. Reaching this one with the built-in target is a
// wrong model of which pass does what, and it is refused rather than absorbed.
func TestTheAddonDispatcherRefusesTheBuiltInTarget(t *testing.T) {
	stubAddonDrain(t)
	if _, err := DrainAddon(context.Background(), db.TargetZitadel); err == nil {
		t.Fatal("the built-in target has its own dispatcher")
	}
}

// It shares the one drain lock, so it cannot run beside the Zitadel pass or the
// revocation runner.
func TestTheAddonDrainYieldsToAConcurrentDrain(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	acquireDrainLock = func(context.Context) (func(), bool, error) { return nil, false, nil }

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Halted || res.Reason != "drain_in_progress" {
		t.Fatalf("want drain_in_progress, got %+v", res)
	}
	if len(h.dispatched) != 0 {
		t.Fatal("nothing may be dispatched without the lock")
	}
}

// An unreadable snapshot yields nothing to send rather than an empty set. An
// empty desired state removes every entitlement the subject has, and a JSON
// column that would not parse is not a reason to do that.
func TestAnUnreadableSnapshotSendsNothingRatherThanAnEmptySet(t *testing.T) {
	intent := db.EntitlementIntent{DesiredJSON: []byte(`{not json`)}
	if got := intent.Desired(); got != nil {
		t.Fatalf("want nil, got %v", got)
	}
	empty := db.EntitlementIntent{}
	if got := empty.Desired(); got != nil {
		t.Fatalf("an absent snapshot must not decode to an empty set, got %v", got)
	}
}

// The decode returning nil is only half the guard. Nothing read it: the
// dispatcher sent `intent.Desired()` straight out, and nil desired state is
// zero managed fields — which the add-on answers `no_change` and this drain
// records as applied. An approval marked converged having done nothing.
func TestAnUnreadableSnapshotIsRefusedBeforeItIsDispatched(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intent.DesiredJSON = []byte(`{not json`)

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 0 {
		t.Fatalf("nothing may be dispatched for a snapshot nobody can read: %+v", h.dispatched)
	}
	if res.Failed != 1 || h.failed["o1"] == "" {
		t.Fatalf("the row must be failed with a reason: %+v %v", res, h.failed)
	}
}

// A plan subject with no fingerprint verifies vacuously at the add-on. The row
// is refused here rather than spending a dispatch and a retry to learn it.
func TestARowWithNoFingerprintIsNotDispatched(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intent.Fingerprint = ""

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 0 {
		t.Fatal("an apply that could not verify anything must not be sent")
	}
	if res.Failed != 1 {
		t.Fatalf("want the row failed: %+v", res)
	}
}

// A read that failed is not a citation that is missing. `failed` has no way
// back, so a connection blip must not permanently fail an approved change.
func TestATransientIntentReadFailureDoesNotFailTheRowTerminally(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intentErr = errors.New("connection reset by peer")

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.failed) != 0 {
		t.Fatalf("a transient read must not be terminal: %v", h.failed)
	}
	if res.Failed != 0 || res.Errored != 1 {
		t.Fatalf("it must be recorded as an error on this pass: %+v", res)
	}
}

// The add-on's mutation log promises who did what to whom, and the add-on knows
// only the whom.
func TestTheDispatchCarriesWhoDecidedIt(t *testing.T) {
	row := addonRow("o1")
	row.InitiatedBy = "op_7"
	h := stubAddonDrain(t, row)

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 1 || h.dispatched[0].Actor != "op_7" {
		t.Fatalf("the actor must travel with the apply: %+v", h.dispatched)
	}
}

// One probe before any row is claimed, like the Zitadel passes. Without it an
// outage spends one retry per row to learn what a single call establishes — and
// a spent budget is terminal, so the target being switched off would FAIL work
// an operator approved instead of leaving it queued for the target coming back.
func TestTheAddonDrainProbesBeforeItSpendsARetry(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"), addonRow("o2"))
	h.reachable = false

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Halted || res.Reason != "addon_unreachable" {
		t.Fatalf("want a clean halt, got %+v", res)
	}
	if len(h.dispatched) != 0 || len(h.requeued) != 0 || len(h.failed) != 0 {
		t.Fatalf("nothing may be claimed or spent: %+v %v %v", h.dispatched, h.requeued, h.failed)
	}
}

// Browser pass, 8 Nov: with TrueNAS switched off and nothing of its own
// queued, Send said "Not all sent. TrueNAS was skipped. Its changes are still
// waiting" beside "Everything has reached Zitadel". A target with no rows was
// not skipped; one with rows says how many it left waiting.
func TestAnUnansweredTargetIsSkippedOnlyWhenItHasChangesWaiting(t *testing.T) {
	for _, tc := range []struct {
		name    string
		waiting int
		err     error
		halted  bool
	}{
		{"nothing of its own queued", 0, nil, false},
		{"three of its own queued", 3, nil, true},
		{"the count can't be read", 0, errors.New("db down"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := stubAddonDrain(t)
			h.reachable = false
			t.Cleanup(swap(&claimPending, func(context.Context, string, int) ([]models.PendingPropagation, error) { return nil, nil }))
			t.Cleanup(swap(&registeredAddons, func() []addons.Registration { return []addons.Registration{{Target: "truenas"}} }))
			t.Cleanup(swap(&countPendingFor, func(_ context.Context, target string) (int, error) {
				if target != "truenas" {
					t.Fatalf("only the target that did not answer is counted, got %q", target)
				}
				return tc.waiting, tc.err
			}))

			res, err := Drain(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if res.Halted != tc.halted {
				t.Fatalf("halted = %v, want %v: %+v", res.Halted, tc.halted, res)
			}
			pass := res.Passes[len(res.Passes)-1]
			if pass.Target != "truenas" || pass.Halted != tc.halted || pass.Waiting != tc.waiting {
				t.Fatalf("the pass must say whether it halted and how many it left: %+v", pass)
			}
			if tc.halted && (res.Reason != "addon_unreachable" || res.HaltedTarget != "truenas") {
				t.Fatalf("a halt names its target and reason: %+v", res)
			}
		})
	}
}

// 2.26/2.27 — a plan whose target moved underneath it is withheld, and the
// refusal says which of the two things happened.
//
// This is the resolution path for a provisional plan and for an ordinary one
// alike, and deliberately the same path: the add-on re-verifies the recorded
// fingerprint against live state immediately before writing, so "the target
// came back and nothing had changed" and "the target came back changed" are
// answered by the write itself rather than by a second protocol.
//
// Terminal, because a stale approval must not be retried into a world it does
// not describe. What makes it actionable rather than a phantom failure is that
// the reason names the re-plan — every other refusal means "fix it and retry".
func TestAStalePlanIsWithheldAndSaysSo(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{
		Outcome: addons.OutcomeRejected, Status: 409,
		Code:   addons.CodePlanStale,
		Detail: "charlotte moved on the target since the plan was approved",
	}

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 1 {
		t.Fatalf("a stale plan must settle rather than sit in the queue: %+v", res)
	}
	if len(h.applied) != 0 {
		t.Fatal("nothing may be recorded as applied for a call the target refused")
	}
	if len(h.requeued) != 0 {
		t.Fatal("a stale approval must not be retried into a world it does not describe")
	}
	// Distinguishable from an ordinary refusal by its wait reason
	// (db.WaitReasonPlanStale), never by a code in the sentence.
	if len(h.stale) != 1 || len(h.refused) != 0 {
		t.Errorf("the refusal must be settled as stale: stale %v refused %v", h.stale, h.refused)
	}
	if reason := h.failed["o1"]; !strings.Contains(reason, "Pending changes") {
		// Every other refusal means "fix it and retry". This one comes back by
		// itself at the next check, and an operator reading the queue has only
		// this sentence and its wait reason to tell them apart.
		t.Errorf("the refusal must say what happens next: %q", reason)
	}
}

// The dispatched fingerprint is the one the approval recorded — not one read at
// dispatch time, which would verify a world against itself and pass always.
func TestTheDispatchCarriesTheApprovedFingerprintAndNotAFreshOne(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intent.Fingerprint = "fp-approved"

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 1 {
		t.Fatalf("want one dispatch, got %d", len(h.dispatched))
	}
	if h.dispatched[0].Fingerprint != "fp-approved" {
		t.Errorf("fingerprint = %q, want the one the approval recorded", h.dispatched[0].Fingerprint)
	}
}

// The defect this pass was written for and did not have: nothing called it.
//
// `DrainAddon` was complete and tested, and no scheduler or route reached it —
// so an approved entitlement change queued an outbox row that no code path
// would ever dispatch, with no error anywhere to say so. Found by deploying and
// pressing the operator's own Resume button, which drained Zitadel and reported
// success while the NAS row sat pending.
//
// The property, stated so it stays: the operator's drain dispatches EVERY
// registered target, not only the built-in one.
func TestTheOperatorDrainDispatchesAddOnTargetsToo(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	claimed := map[string]bool{}
	t.Cleanup(swap(&claimPending, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
		claimed[target] = true
		if target == "truenas" {
			return []models.PendingPropagation{addonRow("o1")}, nil
		}
		return nil, nil
	}))
	t.Cleanup(swap(&registeredAddons, func() []addons.Registration {
		return []addons.Registration{{Target: "truenas"}}
	}))

	res, err := Drain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !claimed[db.TargetZitadel] || !claimed["truenas"] {
		t.Fatalf("both targets must have a pass, claimed=%v", claimed)
	}
	if len(h.dispatched) != 1 {
		t.Fatalf("the add-on row was never dispatched: %+v", res)
	}
	if res.Applied != 1 {
		t.Errorf("the combined summary must count the add-on row: %+v", res)
	}
	if len(res.Passes) != 2 {
		t.Errorf("each target's pass must be reported separately: %+v", res.Passes)
	}
}

// And a Zitadel outage does not hold a reachable NAS's approved work. They are
// separate deployments with separate outages; coupling them is the thing the
// target column was introduced to remove.
func TestAZitadelOutageDoesNotHoldAnAddOnTarget(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	t.Cleanup(swap(&zitadelReachable, func(context.Context) bool { return false }))
	t.Cleanup(swap(&claimPending, func(_ context.Context, target string, _ int) ([]models.PendingPropagation, error) {
		if target == db.TargetZitadel {
			t.Fatal("no row may be claimed for an unreachable Zitadel")
		}
		return []models.PendingPropagation{addonRow("o1")}, nil
	}))
	t.Cleanup(swap(&registeredAddons, func() []addons.Registration {
		return []addons.Registration{{Target: "truenas"}}
	}))

	res, err := Drain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 1 || res.Applied != 1 {
		t.Fatalf("the add-on pass must run regardless of Zitadel: %+v", res)
	}
	// And the operator is still told which half stopped, or "halted" is a
	// sentence about nothing.
	if !res.Halted || res.Reason != "zitadel_offline" || res.HaltedTarget != db.TargetZitadel {
		t.Errorf("want the halt attributed to zitadel: %+v", res)
	}
}

// The pre-flight reads the health monitor, the one owner of "reachable"
// (design §13.2), whose probe is the add-on's /health: the TARGET, not merely
// the add-on's own process (a manifest read answered while the NAS was off).
func TestThePreflightReadsTheMonitor(t *testing.T) {
	src, err := os.ReadFile("deps.go")
	if err != nil {
		t.Fatalf("read source: %v", err)
	}
	if !regexp.MustCompile(`addonState\s*=\s*addons\.HealthOf\n`).Match(src) {
		t.Error("the pre-flight must be the monitor's state, not a probe of its own")
	}
}

// A failure to write the mirror never un-applies a convergence. The binding is
// the backend's copy of a decision the add-on already persisted, so a write
// that failed must not convert a successful convergence into a terminal
// failure an operator has to triage. There is no conflict to raise either
// (7t-6): the mirror follows the add-on and clears a stale row itself
// (db.RecordTargetBinding), so a successful apply is never settled otherwise.
func TestATransientBindingWriteFailureStillSettlesApplied(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeSucceeded, Username: "charlotte", AccountID: "3001"}
	t.Cleanup(swap(&saveBinding, func(context.Context, db.TargetBinding) error {
		return errors.New("connection reset by peer")
	}))

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 1 || len(h.applied) != 1 {
		t.Fatalf("a blip writing the mirror must not un-apply a convergence that happened: %+v", res)
	}
	if res.Failed != 0 {
		t.Errorf("and it is not a finding: %+v", res)
	}
}

// The merge base is written from what the add-on OBSERVED, and from nothing
// else (change `reconciliation-as-merge`).
//
// This is the failure mode the whole change exists to prevent, reached through
// the error path: a write that landed and could not be read back must leave the
// subject baseless rather than based on what Syndra asked for. A base equal to
// the desired state by construction can never produce a conflict, so recording
// one here would restore the old behaviour while looking like the new one.

func TestAConfirmedApplyRecordsWhatTheTargetReported(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{
		Outcome: addons.OutcomeSucceeded, Username: "charlotte", AccountID: "3001",
		Observed: map[string]json.RawMessage{
			"group":   json.RawMessage(`["lab_makers"]`),
			"enabled": json.RawMessage(`true`),
		},
	}

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.bases) != 1 {
		t.Fatalf("want one recorded base: %+v", h.bases)
	}
	base := h.bases[0]
	if base.Target != "truenas" || base.SubjectID != "sub-1" {
		t.Fatalf("the base must name what it is about: %+v", base)
	}
	if string(base.Base["enabled"]) != "true" {
		t.Fatalf("the base must hold what the target reported: %v", base.Base)
	}
	if base.Partial {
		t.Fatal("an ordinary apply observes the whole managed set: its base replaces the last")
	}
}

// A withdraw-only row sends the lifecycle switch alone, so what it reads back
// is part of the managed set: recorded Partial, and the groups the base held
// before stand.
func TestAWithdrawOnlyApplyRecordsAPartialBase(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intent.WithdrawsOnly = true
	h.resp = addons.ApplyResponse{
		Outcome: addons.OutcomeSucceeded, Username: "charlotte", AccountID: "3001",
		Observed: map[string]json.RawMessage{"enabled": json.RawMessage(`false`), "smb_enabled": json.RawMessage(`false`)},
	}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.bases) != 1 || !h.bases[0].Partial {
		t.Fatalf("want one Partial base, got %+v", h.bases)
	}
}

func TestAnUnverifiedApplyRecordsNoBase(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	// The write landed; the read after it did not. The add-on says so and sends
	// no observation.
	h.resp = addons.ApplyResponse{
		Outcome: addons.OutcomeSucceeded, Username: "charlotte", AccountID: "3001", Unverified: true,
	}

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.bases) != 0 {
		t.Fatalf("an unverified apply must record no base: %+v", h.bases)
	}
	// And it is still an apply. The mutation happened, and settling the row as
	// failed would re-drive something already done.
	if len(h.applied) != 1 {
		t.Fatalf("the row must still settle as applied: %v", h.applied)
	}
}

// An add-on too old to send observations lands in the same state, which is why
// absence is legible rather than an error.
func TestAnApplyWithNoObservationRecordsNoBase(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeSucceeded, Username: "charlotte", AccountID: "3001"}

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.bases) != 0 {
		t.Fatalf("no observation means no base: %+v", h.bases)
	}
}

// A deterministic refusal is marked as the target's (db.WaitReasonTargetRefused),
// which is what makes the person's next withdrawal wait for an operator: a
// retry of the same call would be refused the same way.
func TestATargetsRefusalIsMarkedAsOne(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 422}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.refused) != 1 || h.refused[0] != "o1" {
		t.Fatalf("want o1 marked as refused by its target, got %v (failed %v)", h.refused, h.failed)
	}
}

// A stale plan is not a refusal a retry would repeat: the subject moved since
// the approval. Settled as plan_stale, which holds nobody's next withdrawal,
// with a plain sentence that names no code and no system and ends in what
// happens next, which differs: the sweep's next pass queues the change again,
// and a withdrawal then sends on its own while anything else waits in Pending
// changes (copy guide §16).
func TestAStalePlanIsSettledAsStaleInPlainWords(t *testing.T) {
	for _, c := range []struct {
		withdraws bool
		want      string
	}{{true, planStaleWithdrawal}, {false, planStaleChange}} {
		h := stubAddonDrain(t, addonRow("o1"))
		h.intent.WithdrawsOnly = c.withdraws
		h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 409, Code: addons.CodePlanStale,
			Detail: "PLAN_STALE: fingerprint mismatch"}
		if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
			t.Fatal(err)
		}
		if len(h.refused) != 0 || len(h.conflicted) != 0 || len(h.stale) != 1 || h.stale[0] != "o1" {
			t.Fatalf("want o1 settled as plan_stale only: stale %v refused %v conflicted %v", h.stale, h.refused, h.conflicted)
		}
		got := h.failed["o1"]
		if got != c.want {
			t.Fatalf("withdraws %t: want %q, got %q", c.withdraws, c.want, got)
		}
		for _, raw := range []string{"PLAN_STALE", "plan", "subject", "target", "TrueNAS", "fingerprint", "Make the change again"} {
			if strings.Contains(got, raw) {
				t.Errorf("the sentence must not carry %q: %q", raw, got)
			}
		}
	}
	if !strings.Contains(planStaleWithdrawal, "on its own") || strings.Contains(planStaleChange, "on its own") {
		t.Error("only a withdrawal is sent again on its own; anything else waits in Pending changes")
	}
}

// The rollback shape (contract 2, task 1.5): the new backend against a
// contract-1 add-on. Its CONTRACT_VERSION_MISMATCH reaches here as unreached
// (addons.classifyStatus), so the row is requeued and, once spent, failed as
// out of retries: never target_refused, so the person's next withdrawal never
// waits for an operator.
func TestAShapeRefusalIsRequeuedNeverTargetRefused(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 422, Code: "CONTRACT_VERSION_MISMATCH"}
	res, _ := DrainAddon(context.Background(), "truenas")
	if res.Requeued != 1 || len(h.refused) != 0 || res.Failed != 0 {
		t.Fatalf("a shape refusal must requeue and refuse nothing: %+v refused %v", res, h.refused)
	}

	spent := addonRow("o2")
	spent.Attempts = maxRetries
	h = stubAddonDrain(t, spent)
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 422, Code: "CONTRACT_VERSION_MISMATCH"}
	DrainAddon(context.Background(), "truenas")
	if len(h.refused) != 0 || !strings.Contains(h.failed["o2"], "out of retries") {
		t.Fatalf("a spent shape refusal must fail as out of retries, never target_refused: %v %v", h.refused, h.failed)
	}
}

// The add-on's observed carries the managed limit it read back (addon-contract
// 2.7), and the base records it, so the next drift pass can tell a hand edit
// of the limit from Syndra's own write straight after an apply.
func TestAnAppliedLimitIsInTheBase(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{
		Outcome: addons.OutcomeSucceeded, Username: "charlotte", AccountID: "3001",
		Observed: map[string]json.RawMessage{"enabled": json.RawMessage(`true`), "home_quota": json.RawMessage(`["5368709120"]`)},
	}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.bases) != 1 || string(h.bases[0].Base["home_quota"]) != `["5368709120"]` {
		t.Fatalf("the base must hold the limit the target reported: %+v", h.bases)
	}
}

// A row answered with a reachability cause spends no attempt (design §13.4):
// nothing went out, so ten passes against a closed port leave it queued with
// attempts at 0, never "out of retries". A shape refusal still spends one.
func TestAnOutageSpendsNoAttempt(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	closed := addons.CallResponse{Outcome: addons.OutcomeUnreached,
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Err: closed.Err, Why: addons.Unread(closed)}
	for range 10 {
		if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
			t.Fatal(err)
		}
	}
	if h.attempts != 0 || len(h.requeued) != 0 || len(h.failed) != 0 || len(h.released) != 10 {
		t.Fatalf("an outage must leave the row queued with no attempt spent: attempts %d requeued %v failed %v released %d",
			h.attempts, h.requeued, h.failed, len(h.released))
	}

	shape := addons.CallResponse{Outcome: addons.OutcomeUnreached, Status: 400, ShapeRefusal: true}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 400, Why: addons.Unread(shape)}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if h.attempts != 1 {
		t.Fatalf("a shape refusal still spends an attempt, got %d", h.attempts)
	}
}

// A row nothing went out for is deferred, not merely released: due again
// after the monitor's next probe, or the add-on's Retry-After when that is
// later, so the background drain (ClaimDueRetries) sends it by itself
// (design §13.4). Both "nothing went out" cases take that one path.
func TestARowNothingWentOutForIsDueAgainBySelf(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	closed := addons.CallResponse{Outcome: addons.OutcomeUnreached,
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Err: closed.Err, Why: addons.Unread(closed)}
	DrainAddon(context.Background(), "truenas")
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, LifecycleRefusal: true,
		Why: addons.Why{Reason: addons.ReasonReadRefused, RetryAfter: 600}}
	DrainAddon(context.Background(), "truenas")
	want := []time.Duration{addons.ProbeInterval(), 600 * time.Second}
	if len(h.deferredFor) != 2 || h.deferredFor[0] != want[0] || h.deferredFor[1] != want[1] || h.attempts != 0 {
		t.Fatalf("deferred for %v (want %v), attempts %d", h.deferredFor, want, h.attempts)
	}
}

// A target registered since the last probe is checking: the drain halts with
// a word the pages say (addon_unreachable), never "checking".
func TestACheckingTargetHaltsAsAddonUnreachable(t *testing.T) {
	stubAddonDrain(t, addonRow("o1"))
	t.Cleanup(swap(&addonState, func(string) addons.HealthState { return addons.HealthState{State: addons.StateChecking} }))
	res, _ := DrainAddon(context.Background(), "truenas")
	if !res.Halted || res.Reason != addons.ReasonAddonUnreachable {
		t.Fatalf("want an addon_unreachable halt, got %+v", res)
	}
}

// Design §13.4: a revocation is recorded at once and lands only on the
// add-on's succeeded. With the add-on stopped it waits, queued, without limit
// (never terminal, however many attempts it carries), and lands on the first
// pass after the add-on answers (its revocation.landed line is written with
// markApplied: db's TestLiveALandedRevocationIsAuditedWithBothTimes).
func TestARevocationWaitsForItsSystemAndLandsWhenItAnswers(t *testing.T) {
	row := addonRow("o1")
	row.Attempts = maxRetries + 3
	h := stubAddonDrain(t, row)
	h.intent.WithdrawsOnly = true

	// Stopped: the monitor holds it down, nothing is claimed or sent.
	h.reachable = false
	if res, _ := DrainAddon(context.Background(), "truenas"); !res.Halted || len(h.dispatched) != 0 {
		t.Fatalf("a held system is not sent to: %+v, %d sent", res, len(h.dispatched))
	}
	// Answering to the monitor and refused at dial: deferred, never terminal.
	h.reachable = true
	closed := addons.CallResponse{Outcome: addons.OutcomeUnreached, Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Err: closed.Err, Why: addons.Unread(closed)}
	for range 5 {
		DrainAddon(context.Background(), "truenas")
	}
	if len(h.failed) != 0 || len(h.applied) != 0 {
		t.Fatalf("an outage made the revocation terminal or landed: failed %v applied %v", h.failed, h.applied)
	}
	// Back: the first pass lands it, and only now is it landed.
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeSucceeded}
	DrainAddon(context.Background(), "truenas")
	if len(h.applied) != 1 {
		t.Fatalf("want landed once, got applied %v", h.applied)
	}
}

// While checking, the halt names the class the last probe saw; with no probe
// yet it is addon_unreachable, Syndra holding no answer.
func TestACheckingHaltNamesTheLastMissAndNeverAnUnseenCause(t *testing.T) {
	for _, tc := range []struct {
		miss addons.ReachState
		want string
	}{
		{"", addons.ReasonAddonUnreachable},
		{addons.StateAppUnreachable, addons.ReasonAppUnreachable},
		{addons.StateAddonUnreachable, addons.ReasonAddonUnreachable},
	} {
		if got := haltOf(addons.HealthState{State: addons.StateChecking, LastMiss: tc.miss}); got != tc.want {
			t.Errorf("checking after %q: halt %q, want %q", tc.miss, got, tc.want)
		}
	}
}

// busyResp is the add-on answering 503 TARGET_BUSY to an apply.
func busyResp() addons.ApplyResponse {
	r := addons.CallResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: "TARGET_BUSY", RetryAfter: 5}
	return addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Code: r.Code, Why: addons.Unread(r)}
}

// A busy target is not an outage and not a failure: nothing went out, so the
// row is deferred like an unsent one, no attempt spent, and its last_error
// says busy, not unreachable (8g fix round 3).
func TestABusyApplySpendsNoAttemptAndIsDeferred(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = busyResp()
	var why string
	t.Cleanup(swap(&deferRow, func(_ context.Context, id, w string, after time.Duration, _ []string) error {
		h.released, why = append(h.released, id), w
		h.deferredFor = append(h.deferredFor, after)
		return nil
	}))
	res, _ := DrainAddon(context.Background(), "truenas")
	if h.attempts != 0 || len(h.requeued) != 0 || len(h.released) != 1 || res.Halted {
		t.Fatalf("busy: attempts %d, requeued %v, deferred %v, %+v; want deferred, nothing spent", h.attempts, h.requeued, h.released, res)
	}
	if want := "TrueNAS was busy; nothing was sent. Syndra sends it again by itself."; why != want {
		t.Fatalf("last_error %q, want %q", why, want)
	}
}

// A target busy without a break for more than busyHaltAfter halts its pass
// as busy, saying since when; under it, rows only defer; any other answer
// clears the run (8g fix round 3).
func TestABusyTargetHaltsAfterHalfAnHourAndClearsOnAnotherAnswer(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"), addonRow("o2"))
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	t.Cleanup(swap(&busyClock, func() time.Time { return now }))
	var why string
	t.Cleanup(swap(&deferRow, func(_ context.Context, id, w string, _ time.Duration, _ []string) error {
		h.released, why = append(h.released, id), w
		return nil
	}))
	h.resp = busyResp()
	pass := func() DrainResult {
		h.released = nil
		res, err := DrainAddon(context.Background(), "truenas")
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := pass(); res.Halted || len(h.released) != 2 {
		t.Fatalf("busy from now: want both deferred, no halt, got %+v, deferred %v", res, h.released)
	}
	start := now
	// Asked again every probe, as the background drain does, so the run holds.
	for now.Sub(start) < busyHaltAfter-addons.ProbeInterval() {
		now = now.Add(addons.ProbeInterval())
		pass()
	}
	now = start.Add(busyHaltAfter)
	if res := pass(); res.Halted {
		t.Fatalf("busy for exactly the limit: want no halt, got %+v", res)
	}
	now = now.Add(time.Second)
	res := pass()
	if !res.Halted || res.Reason != addons.ReasonBusy || res.BusySince == nil || !res.BusySince.Equal(start) || len(h.released) != 1 {
		t.Fatalf("busy past the limit: want a busy halt since %v after one row, got %+v, deferred %v", start, res, h.released)
	}
	if !strings.HasPrefix(why, "TrueNAS has been busy since ") || !strings.HasSuffix(why, "; nothing was sent. Syndra sends it again by itself.") {
		t.Fatalf("halted last_error %q", why)
	}
	if h.attempts != 0 {
		t.Fatalf("busy spent %d attempts", h.attempts)
	}
	if got := BusyHalted("truenas"); got == nil || !got.Equal(start) {
		t.Fatalf("the target page must say busy since %v, got %v", start, got)
	}
	// One other answer ends the run; the next busy starts the half hour again.
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeSucceeded}
	pass()
	if got := BusyHalted("truenas"); got != nil {
		t.Fatalf("a normal answer must clear the target page's busy, got %v", got)
	}
	h.resp = busyResp()
	if res := pass(); res.Halted {
		t.Fatalf("a normal answer must clear the busy run, got %+v", res)
	}
}

// A busy run ends when nobody asks: a quiet longer than busyGap (the row was
// settled elsewhere, or the queue emptied) leaves no halt on the target page,
// and the next busy answer starts the half hour again (PR 261 review P2).
func TestABusyRunGoesStaleAfterAQuietGap(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	t.Cleanup(swap(&busyClock, func() time.Time { return now }))
	t.Cleanup(swap(&deferRow, func(context.Context, string, string, time.Duration, []string) error { return nil }))
	h.resp = busyResp()
	start := now
	for now.Sub(start) <= busyHaltAfter+addons.ProbeInterval() {
		if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
			t.Fatal(err)
		}
		now = now.Add(addons.ProbeInterval())
	}
	if BusyHalted("truenas") == nil {
		t.Fatal("a run asked every probe past the half hour must halt")
	}
	// At a 1 min tick and a 30 s deferral the run holds 3 min past its latest
	// answer, and not a second more.
	last := now.Add(-addons.ProbeInterval())
	now = last.Add(3 * time.Minute)
	if BusyHalted("truenas") == nil {
		t.Fatal("a run asked 3 min ago must still say halted")
	}
	now = now.Add(time.Second)
	if got := BusyHalted("truenas"); got != nil {
		t.Fatalf("a run nobody asked about for 3 min 1 s must not say halted, got %v", got)
	}
	res, _ := DrainAddon(context.Background(), "truenas")
	if res.Halted {
		t.Fatalf("a busy answer after a quiet gap must start a new run, got %+v", res)
	}
	if got := noteBusy("truenas", true, addons.ProbeInterval()).since; !got.Equal(now) {
		t.Fatalf("new run since %v, want %v", got, now)
	}
}

// The drain and the target page decide the halt from one answer's time: a
// lookup that takes a moment between the answer and the decision must not
// halt a pass the page does not call halted (PR 262 review P2).
func TestABusyHaltIsDecidedFromTheAnswerNotALaterClock(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	start := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	now := start
	t.Cleanup(swap(&busyClock, func() time.Time { return now }))
	t.Cleanup(swap(&deferRow, func(context.Context, string, string, time.Duration, []string) error { return nil }))
	t.Cleanup(swap(&systemName, func(context.Context, string) string {
		now = now.Add(time.Second)
		return "TrueNAS"
	}))
	h.resp = busyResp()
	for now.Sub(start) < busyHaltAfter {
		if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
			t.Fatal(err)
		}
		now = now.Add(addons.ProbeInterval())
	}
	now = start.Add(busyHaltAfter)
	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if page := BusyHalted("truenas") != nil; res.Halted || page {
		t.Fatalf("an answer exactly at the limit halts nothing: drain halted %v, page halted %v", res.Halted, page)
	}
}

// busyAtCadence drives the background drain's tick every d against a target
// answering busy with Retry-After retryAfter, each call answering late(k)
// after its tick, through until. The queue is the real one's shape: a
// deferred row is claimed only at a tick past its deferral (db.DeferPropagation,
// db.ClaimDueRetries). The run must hold unbroken: every asked pass halts
// exactly when its answer is past busyHaltAfter, since the first answer, and
// the target page says busy since then exactly when a pass has halted, never
// before (PR 262 review).
func busyAtCadence(t *testing.T, d time.Duration, retryAfter int, late func(k int) time.Duration, until time.Duration) {
	t.Helper()
	h := stubAddonDrain(t, addonRow("o1"))
	SetDrainEvery(d)
	t.Cleanup(func() { SetDrainEvery(time.Minute) })
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Code: "TARGET_BUSY", Why: addons.Unread(
		addons.CallResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: "TARGET_BUSY", RetryAfter: retryAfter})}
	start := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	tick, now := start, start
	var due time.Time
	t.Cleanup(swap(&busyClock, func() time.Time { return now }))
	t.Cleanup(swap(&deferRow, func(_ context.Context, _, _ string, after time.Duration, _ []string) error {
		due = now.Add(after)
		return nil
	}))
	t.Cleanup(swap(&claimPending, func(context.Context, string, int) ([]models.PendingPropagation, error) {
		if tick.Before(due) {
			return nil, nil
		}
		return []models.PendingPropagation{addonRow("o1")}, nil
	}))
	halted := false
	for k := 0; tick.Sub(start) <= until; k++ {
		tick = start.Add(time.Duration(k) * d)
		now = tick
		if got := BusyHalted("truenas"); (got != nil) != halted || got != nil && !got.Equal(start) {
			t.Fatalf("tick %d (%v in): the target page says busy since %v, want it only once halted (%v), since %v", k, tick.Sub(start), got, halted, start)
		}
		now = tick.Add(late(k))
		asked := len(h.dispatched)
		res, err := DrainAddon(context.Background(), "truenas")
		if err != nil {
			t.Fatal(err)
		}
		if len(h.dispatched) == asked {
			continue
		}
		if past := now.Sub(start) > busyHaltAfter; res.Halted != past || past && !res.BusySince.Equal(start) {
			t.Fatalf("tick %d (%v in): halted %v since %v, want %v since %v", k, now.Sub(start), res.Halted, res.BusySince, past, start)
		}
		halted = halted || res.Halted
	}
	if !halted {
		t.Fatal("a target busy past the half hour must halt its pass")
	}
}

// At the background drain's real cadence, a tick a minute with each answer a
// little late by however long its call took, a busy run holds unbroken (PR 262
// review P1: a gap of 2x the probe broke the run on any call slower than the
// last).
func TestABusyRunHoldsAtTheDrainsCadence(t *testing.T) {
	busyAtCadence(t, time.Minute, 5, func(k int) time.Duration { return time.Duration(k%2) * 100 * time.Millisecond }, 40*time.Minute)
}

// A tick equal to the deferral: the row comes due just after the next tick, so
// it is asked every other tick, and the quiet is two ticks plus the calls'
// slack (PR 262 fix round 2, P2: 2*max(tick, deferral) broke the run here).
func TestABusyRunHoldsWhenTheTickEqualsTheDeferral(t *testing.T) {
	if addons.ProbeInterval() != 30*time.Second {
		t.Fatalf("this test needs the 30 s probe as the deferral, got %v", addons.ProbeInterval())
	}
	busyAtCadence(t, 30*time.Second, 5, func(k int) time.Duration { return time.Duration(k%5) * time.Millisecond }, 40*time.Minute)
}

// Retry-After: 3600 at a 1 m tick: the row is asked once an hour, and those
// answers are one run, so the pass halts at the second. Between, the run is
// past the half hour by the clock but no pass has halted, so the target page
// says nothing (PR 262 fix round 2, P2 and P3).
func TestABusyRunHoldsAcrossALongRetryAfter(t *testing.T) {
	busyAtCadence(t, time.Minute, 3600, func(k int) time.Duration { return time.Duration(k%2) * 100 * time.Millisecond }, 2*time.Hour+10*time.Minute)
}

// Who sends a busy row again is said only when it is true: Syndra by itself
// when the background drain runs and claims the row, otherwise the operator.
func TestBusyCopySaysWhoSendsItNext(t *testing.T) {
	busy := busyResp()
	if got, want := unreachedWhy("TrueNAS", addonRow("o1"), busy), "TrueNAS was busy; nothing was sent. Syndra sends it again by itself."; got != want {
		t.Fatalf("auto: %q, want %q", got, want)
	}
	const yours = "TrueNAS was busy; nothing was sent. Once TrueNAS is free, press Send on Pending changes to try again."
	for _, reason := range []string{db.WaitReasonRoleWaits, db.WaitReasonManual} {
		row := addonRow("o1")
		row.WaitReason = reason
		if got := unreachedWhy("TrueNAS", row, busy); got != yours {
			t.Fatalf("%s row: %q, want %q", reason, got, yours)
		}
	}
	SetDrainEvery(0)
	t.Cleanup(func() { SetDrainEvery(time.Minute) })
	if got := unreachedWhy("TrueNAS", addonRow("o1"), busy); got != yours {
		t.Fatalf("drain off: %q, want %q", got, yours)
	}
	if got := busyHaltWhy("TrueNAS", time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC), addonRow("o1")); !strings.HasSuffix(got, "; nothing was sent. Once TrueNAS is free, press Send on Pending changes to try again.") {
		t.Fatalf("halted, drain off: %q", got)
	}
}

// Who sends a held row once the add-on is updated is said only when it is
// true, by the same ending as busy (sendsAgain): Syndra by itself when the
// background drain runs and claims the row, otherwise the operator's Send.
func TestHeldCopySaysWhoSendsItNext(t *testing.T) {
	held := func(row models.PendingPropagation) string {
		return versionHeldWhy("TrueNAS", row, addons.VersionHold{}, addons.VersionCheck{})
	}
	const lede = "TrueNAS changed something this needs; nothing was sent. Update the add-on. "
	if got, want := held(addonRow("o1")), lede+"Syndra sends it again by itself."; got != want {
		t.Fatalf("drain on: %q, want %q", got, want)
	}
	const yours = lede + "Then press Send on Pending changes."
	for _, reason := range []string{db.WaitReasonRoleWaits, db.WaitReasonManual} {
		row := addonRow("o1")
		row.WaitReason = reason
		if got := held(row); got != yours {
			t.Fatalf("%s row: %q, want %q", reason, got, yours)
		}
	}
	SetDrainEvery(0)
	t.Cleanup(func() { SetDrainEvery(time.Minute) })
	if got := held(addonRow("o1")); got != yours {
		t.Fatalf("drain off: %q, want %q", got, yours)
	}
}

// A row a stopped function holds (the function's own record stands, §12.2)
// says to check the account and press Try again, never "Update the add-on",
// which a misbehaviour does not call for. A function changed by its schema,
// one the report does not list as stopped, or a hold naming none, keeps the
// update sentence; a row held by both asks for both, the update first. The
// verdict is the schema's alone, so a stopped function may be unchanged or
// changed. One function says it (versionHeldWhy), from the report it is
// given; the pass gives it the monitor's.
func TestAStoppedFunctionsHeldRowSaysTryAgain(t *testing.T) {
	stubAddonDrain(t)
	stoppedRec := []addons.ObservedRecord{{Subject: "kane", SeenAt: "2026-12-27T08:35:12Z"}}
	report := addons.VersionCheck{State: addons.CheckChanged, Functions: []addons.VersionFunction{
		{Name: "user.update", Verdict: "unchanged", Observed: stoppedRec},
		{Name: "user.delete", Verdict: "changed", Observed: stoppedRec},
		{Name: "user.create", Verdict: "unchanged", Observed: []addons.ObservedRecord{{Subject: "mankind", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}}},
		{Name: "group.update", Verdict: "changed"},
	}}
	const stopped = "Syndra's add-on stopped a function this needs after TrueNAS accepted a change twice and didn't make it; nothing was sent. Check the account in TrueNAS, then press Try again on the system's page. Syndra sends it again by itself."
	const update = "TrueNAS changed something this needs; nothing was sent. Update the add-on. Syndra sends it again by itself."
	const both = "TrueNAS changed something this needs, and Syndra's add-on stopped a function after TrueNAS accepted a change twice and didn't make it; nothing was sent. Check the account in TrueNAS. Update the add-on, then press Try again on the system's page. Syndra sends it again by itself."
	for held, want := range map[string]string{
		"user.update": stopped, "user.delete": both, "user.update,group.update": both, "user.update,user.create": both,
		"group.update": update, "user.create": update, "user.unlisted": update, "": update,
	} {
		var names []string
		if held != "" {
			names = strings.Split(held, ",")
		}
		if got := versionHeldWhy("TrueNAS", addonRow("o1"), addons.VersionHold{Functions: names}, report); got != want {
			t.Errorf("held by %q: %q, want %q", held, got, want)
		}
	}

	// The pass words a held row from the add-on's refusal, which decides
	// alone (holdNeeds): with no stop flag it asks for an update, though the
	// monitor's report holds a record for the function.
	h := stubAddonDrain(t, addonRow("o1"))
	var why string
	t.Cleanup(swap(&deferRow, func(_ context.Context, _, w string, _ time.Duration, _ []string) error { why = w; return nil }))
	t.Cleanup(swap(&addonState, func(string) addons.HealthState {
		return addons.HealthState{State: addons.StateAnswering, VersionCheck: report}
	}))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: addons.CodeTargetVersionUnsupported, Held: addons.VersionHold{Functions: []string{"user.update"}, Refused: true}}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil || why != update {
		t.Fatalf("the pass: %q %v, want %q", why, err, update)
	}

	// A refusal decides alone (design-version-check §12, "absent is no stop,
	// whatever the verdict"): a kept report's record, perhaps cleared by Try
	// again and not yet polled, never turns a refusal with no stop flag into
	// a stop. A schema change on a still-stopped function asks for both.
	for _, c := range []struct {
		verdict string
		flag    bool
		want    string
	}{
		{"unchanged", false, update}, {"changed", false, update}, {"", false, update},
		{"unchanged", true, stopped}, {"changed", true, both},
	} {
		h.resp.Held.Refused, h.resp.Held.Verdict, h.resp.Held.Stopped = true, c.verdict, c.flag
		if _, err := DrainAddon(context.Background(), "truenas"); err != nil || why != c.want {
			t.Errorf("verdict %q, stopped %v, report holding a record: %q %v, want %q", c.verdict, c.flag, why, err, c.want)
		}
	}

	// A stop stored after the last health poll: the kept report has no record
	// yet, but the refusal says it is a stop (details.stopped), so Try again,
	// never "Update the add-on"; a schema change beside it asks for both. A
	// refusal with no stop flag is never a stop, whatever its verdict: the
	// add-on also refuses unchanged when a reply fails its strict decode, and
	// asks for an update (design-version-check §12).
	t.Cleanup(swap(&addonState, func(string) addons.HealthState {
		return addons.HealthState{State: addons.StateAnswering, VersionCheck: addons.VersionCheck{State: addons.CheckUnchanged,
			Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged"}}}}
	}))
	for _, c := range []struct {
		verdict string
		flag    bool
		want    string
	}{
		{"unchanged", false, update}, {"changed", false, update}, {"missing", false, update}, {"", false, update},
		{"unchanged", true, stopped}, {"changed", true, both}, {"missing", true, both}, {"", true, both},
	} {
		h.resp.Held.Refused, h.resp.Held.Verdict, h.resp.Held.Stopped = true, c.verdict, c.flag
		if _, err := DrainAddon(context.Background(), "truenas"); err != nil || why != c.want {
			t.Errorf("verdict %q, stopped %v, before the poll: %q %v, want %q", c.verdict, c.flag, why, err, c.want)
		}
	}
	// The answer itself, not only its sentence: a refusal that is no stop asks
	// for an update, even when the report still holds a record.
	for _, r := range []addons.VersionCheck{{}, report} {
		for _, verdict := range []string{"unchanged", "changed", ""} {
			if stopped, update := holdNeeds(r, addons.VersionHold{Functions: []string{"user.update"}, Refused: true, Verdict: verdict}); stopped || !update {
				t.Errorf("a refusal with verdict %q and no stop flag, report %v: stopped %v update %v, want an update only", verdict, r.State, stopped, update)
			}
		}
	}
}

// A revocation the add-on held for its app's version (503
// TARGET_VERSION_UNSUPPORTED) sent nothing: the row is pending again with
// no attempt spent, due after the add-on's Retry-After, across as many
// passes as the hold lasts, so it never ends "out of retries" and lands by
// itself once the add-on is updated (design-version-check §7).
func TestAHeldRevocationSpendsNoAttemptAndWaits(t *testing.T) {
	row := addonRow("o1")
	row.Attempts = maxRetries
	h := stubAddonDrain(t, row)
	h.intent.WithdrawsOnly = true
	var why string
	t.Cleanup(swap(&deferRow, func(_ context.Context, id, w string, after time.Duration, _ []string) error {
		h.released, why = append(h.released, id), w
		h.deferredFor = append(h.deferredFor, after)
		return nil
	}))
	held := addons.CallResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: addons.CodeTargetVersionUnsupported, RetryAfter: 30,
		Body: []byte(`{"code":"TARGET_VERSION_UNSUPPORTED","details":{"functions":["user.update"],"verdict":"changed"}}`)}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: held.Code, Why: addons.Unread(held)}
	for range 3 {
		if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
			t.Fatal(err)
		}
	}
	if h.attempts != 0 || len(h.requeued) != 0 || len(h.failed) != 0 || len(h.released) != 3 || h.deferredFor[0] != 30*time.Second {
		t.Fatalf("a held revocation: attempts %d, requeued %v, failed %v, deferred %v; want pending again, nothing spent, due in 30 s",
			h.attempts, h.requeued, h.failed, h.deferredFor)
	}
	if want := "TrueNAS changed something this needs; nothing was sent. Update the add-on. Syndra sends it again by itself."; why != want {
		t.Fatalf("last_error %q, want %q", why, want)
	}
}
