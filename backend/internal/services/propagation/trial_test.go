package propagation

import (
	"context"
	"testing"

	"syndra/internal/addons"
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
	res, err := SendAddonRow(context.Background(), "truenas", "trial")
	if err != nil || !res.Halted || res.Reason != addons.ReasonAddonUnreachable || len(h.dispatched) != 0 {
		t.Fatalf("got %+v %v, want halted addon_unreachable and nothing sent", res, err)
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
