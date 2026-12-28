package propagation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
	"syndra/internal/models"
)

// Try again's one-row pass (design-version-check §12.4 step 3) claims the one
// row it names and sends it, and never claims a batch: the pass stays halted
// on what is held, and no second row goes out.
func TestSendAddonRowSendsOnlyThatRow(t *testing.T) {
	h := stubAddonDrain(t, addonRow("other-1"), addonRow("other-2"))
	t.Cleanup(swap(&claimPending, func(context.Context, string, int) ([]models.PendingPropagation, error) {
		t.Fatal("the one-row pass claims no batch")
		return nil, nil
	}))
	var claimed []string
	t.Cleanup(swap(&claimOne, func(_ context.Context, target, id string) (*models.PendingPropagation, bool, error) {
		claimed = append(claimed, target+"/"+id)
		row := addonRow(id)
		return &row, true, nil
	}))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeSucceeded, Effect: "applied"}

	res, err := SendAddonRow(context.Background(), "truenas", "trial")
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || claimed[0] != "truenas/trial" || len(h.dispatched) != 1 || h.dispatched[0].CallID != "trial" {
		t.Fatalf("claimed %v, sent %d; want the trial alone, under its own id", claimed, len(h.dispatched))
	}
	if res.Answer == nil || res.Answer.Effect != "applied" || res.Unsent != nil {
		t.Fatalf("the row's answer is the pass's: %+v", res)
	}
}

// Every halt but a hold still applies: a target not answering claims nothing.
func TestSendAddonRowHaltsAsThePassDoes(t *testing.T) {
	h := stubAddonDrain(t)
	h.reachable = false
	t.Cleanup(swap(&claimOne, func(context.Context, string, string) (*models.PendingPropagation, bool, error) {
		t.Fatal("a halted pass claims nothing")
		return nil, false, nil
	}))
	t.Cleanup(swap(&addonState, func(string) addons.HealthState {
		return addons.HealthState{State: addons.StateAddonUnreachable, Cause: addons.CauseNoAnswer, RetryAfter: 25}
	}))
	res, err := SendAddonRow(context.Background(), "truenas", "trial")
	if err != nil || !res.Halted || res.Reason != addons.ReasonAddonUnreachable || len(h.dispatched) != 0 {
		t.Fatalf("got %+v %v, want halted addon_unreachable and nothing sent", res, err)
	}
	// The state's why, its wait kept, is what the page words.
	if want := (addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseNoAnswer, RetryAfter: 25}); res.Unsent == nil || *res.Unsent != want {
		t.Fatalf("unsent %+v, want %+v", res.Unsent, want)
	}
}

// A row put back with nothing sent says why, for Try again's unsent ending.
func TestSendAddonRowSaysWhyNothingWasSent(t *testing.T) {
	h := stubAddonDrain(t)
	t.Cleanup(swap(&claimOne, func(_ context.Context, _, id string) (*models.PendingPropagation, bool, error) {
		row := addonRow(id)
		return &row, true, nil
	}))
	busy := addons.Why{Reason: addons.ReasonBusy, RetryAfter: 30}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Why: busy}
	res, err := SendAddonRow(context.Background(), "truenas", "trial")
	if err != nil || res.Unsent == nil || *res.Unsent != busy {
		t.Fatalf("got %+v %v, want the busy why", res, err)
	}
}

// trialRow makes claimOne answer the trial with attempts spent, or not at all.
func trialRow(t *testing.T, found bool, attempts int) {
	t.Helper()
	t.Cleanup(swap(&claimOne, func(_ context.Context, _, id string) (*models.PendingPropagation, bool, error) {
		if !found {
			return nil, false, nil
		}
		row := addonRow(id)
		row.Attempts = attempts
		return &row, true, nil
	}))
}

// Every way the one-row pass sends nothing says so with a reason the page
// words: never an empty why, never read as a trial that went out (§12.5 row 2).
func TestSendAddonRowNamesWhyNothingWentOut(t *testing.T) {
	// Unreached for a reason that spends an attempt (not an outage, not busy).
	shape := addons.Why{Reason: addons.ReasonAddonOutdated, Detail: "the reply had another shape"}
	plan := func(r addons.PlanResult) func(*testing.T, *addonHarness) {
		return func(t *testing.T, h *addonHarness) {
			h.intent.Surface = db.SystemConvergenceSurface
			t.Cleanup(swap(&subjectEmail, func(context.Context, string) string { return "" }))
			t.Cleanup(swap(&planOne, func(context.Context, string, []addons.PlanSubject) addons.PlanResult { return r }))
		}
	}
	for _, c := range []struct {
		name     string
		found    bool
		attempts int
		set      func(*testing.T, *addonHarness)
		want     string
	}{
		{"halted", true, 0, func(_ *testing.T, h *addonHarness) { h.reachable = false }, addons.ReasonAddonUnreachable},
		{"not claimable", false, 0, nil, ReasonRowSettled},
		{"at the retry limit", true, maxRetries, func(_ *testing.T, h *addonHarness) {
			h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Why: shape}
		}, addons.ReasonAddonOutdated},
		{"requeue not written", true, 0, func(t *testing.T, h *addonHarness) {
			h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Why: shape}
			t.Cleanup(swap(&requeue, func(context.Context, string, string) (int, error) { return 0, errors.New("connection reset") }))
		}, addons.ReasonAddonOutdated},
		{"plan re-read failed", true, 0, plan(addons.PlanResult{Outcome: addons.OutcomeRejected, Why: addons.Why{Reason: addons.ReasonReadRefused}}),
			addons.ReasonReadRefused},
		{"defer not written", true, 0, func(t *testing.T, h *addonHarness) {
			h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Why: addons.Why{Reason: addons.ReasonBusy, RetryAfter: 30}}
			t.Cleanup(swap(&deferRow, func(context.Context, string, string, time.Duration, []string) error {
				return errors.New("connection reset")
			}))
		}, addons.ReasonBusy},
		{"plan answered two outcomes", true, 0, plan(addons.PlanResult{Outcome: addons.OutcomeSucceeded, Current: true, TakenAt: time.Now().UTC(),
			Outcomes: []addons.SubjectOutcome{{Subject: "sub-1", Effect: "apply", Fingerprint: "fp"}, {Subject: "sub-2", Effect: "apply", Fingerprint: "fp2"}}}),
			addons.ReasonAddonUnreachable + "/" + addons.CauseFault},
		{"plan cut at the cap", true, 0, plan(addons.PlanResult{Outcome: addons.OutcomeSucceeded, Current: true, Truncated: true, TakenAt: time.Now().UTC(),
			Outcomes: []addons.SubjectOutcome{{Subject: "sub-1", Effect: "apply", Fingerprint: "fp"}}}), addons.ReasonReadRefused},
		{"plan not current", true, 0, plan(addons.PlanResult{Outcome: addons.OutcomeSucceeded, TakenAt: time.Now().UTC(),
			Outcomes: []addons.SubjectOutcome{{Subject: "sub-1", Effect: "apply", Fingerprint: "fp"}}}), addons.ReasonAppUnreachable},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := stubAddonDrain(t)
			trialRow(t, c.found, c.attempts)
			if c.set != nil {
				c.set(t, h)
			}
			res, err := SendAddonRow(context.Background(), "truenas", "trial")
			want, cause, _ := strings.Cut(c.want, "/")
			if err != nil || res.Unsent == nil || res.Unsent.Reason != want || (cause != "" && res.Unsent.Cause != cause) {
				t.Fatalf("got %+v (unsent %+v) %v, want unsent %s", res, res.Unsent, err, c.want)
			}
		})
	}
}

// Syndra's own fault before the send has no reason for the page: an error, so
// the route answers 500, never an ending that claims a trial went out.
func TestSendAddonRowFaultBeforeTheSendIsAnError(t *testing.T) {
	h := stubAddonDrain(t)
	trialRow(t, true, 0)
	h.intentErr = errors.New("connection reset")
	if _, err := SendAddonRow(context.Background(), "truenas", "trial"); !errors.Is(err, errNotSent) {
		t.Fatalf("got %v, want errNotSent", err)
	}
	if len(h.dispatched) != 0 {
		t.Fatal("nothing is sent")
	}
}
