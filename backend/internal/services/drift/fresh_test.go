package drift

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
)

// Fresh reads (feature freshness, design §4): the sweep is the one scheduled
// sender, and a cooldown is a skipped pass, never an outage.

func TestTheSweepAlwaysAsksForAFreshRead(t *testing.T) {
	h := &addonReconcileHarness{read: currentRead()}
	stubAddonReconcile(t, h)
	if _, err := ReconcileAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.askedFresh, []bool{true}) {
		t.Errorf("the sweep's reads asked fresh %v, want [true]", h.askedFresh)
	}
}

func TestACooldownIsASkippedPassNeverAnOutage(t *testing.T) {
	retry := 12
	for name, read := range map[string]addons.SubjectsResult{
		"refused, nothing to serve": {Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown, RetryAfter: retry},
		"answered with the copy": {Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt,
			Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &retry}},
		// An undated copy is no reading, and still a cooldown: its read
		// names the same reason and wait as the skip.
		"answered with an undated copy": {Outcome: addons.OutcomeSucceeded,
			Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &retry}},
	} {
		h := &addonReconcileHarness{read: read}
		stubAddonReconcile(t, h)
		res, err := ReconcileAddon(context.Background(), "truenas")
		if err != nil {
			t.Fatal(err)
		}
		if !res.Halted || res.Reason != db.UnreconciledStaleRead || !slices.Equal(h.marked, []string{db.UnreconciledStaleRead}) {
			t.Errorf("%s: halted %t reason %q marked %v, want a skipped pass recorded as a stale read", name, res.Halted, res.Reason, h.marked)
		}
		if len(h.converged) != 0 || h.reconciled {
			t.Errorf("%s: a skipped pass concluded something", name)
		}
		if res.Read.Reason != addons.ReasonCooldown || res.Read.RetryAfter != retry {
			t.Errorf("%s: read %+v, want cooldown with retry_after %d", name, res.Read, retry)
		}
		// Skipped only after waiting the retry_after once and asking again.
		if !slices.Equal(h.waited, []time.Duration{12 * time.Second}) || !slices.Equal(h.askedFresh, []bool{true, true}) {
			t.Errorf("%s: waited %v, asked fresh %v, want one wait of 12 s and a second fresh read", name, h.waited, h.askedFresh)
		}
	}
}

// A cooldown answer is waited out once (RFC 9110 §10.2.3), and a current
// second read is a normal pass: one skipped read never leaves the target
// unreconciled until the next sweep.
func TestTheSweepWaitsOutOneCooldownAndReadsAgain(t *testing.T) {
	retry := 12
	h := &addonReconcileHarness{read: currentRead(), reads: []addons.SubjectsResult{
		{Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt, Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &retry}},
	}}
	stubAddonReconcile(t, h)
	res, err := ReconcileAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if res.Halted || res.Read.State != addons.ReadNow || !h.reconciled || len(h.marked) != 0 {
		t.Errorf("a current second read is a pass: halted %t read %+v reconciled %t marked %v", res.Halted, res.Read, h.reconciled, h.marked)
	}
	if !slices.Equal(h.waited, []time.Duration{12 * time.Second}) || !slices.Equal(h.askedFresh, []bool{true, true}) {
		t.Errorf("waited %v, asked fresh %v, want one 12 s wait, then a fresh read", h.waited, h.askedFresh)
	}
}

// The wait is the retry_after, never longer than the cooldown the target
// declares; and an interrupted wait reads nothing more.
func TestTheSweepsWaitIsBoundedByTheDeclaredCooldown(t *testing.T) {
	retry := 3600
	h := &addonReconcileHarness{read: addons.SubjectsResult{Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown, RetryAfter: retry}}
	stubAddonReconcile(t, h)
	if _, err := ReconcileAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.waited, []time.Duration{30 * time.Second}) {
		t.Errorf("waited %v, want the declared 30 s, not the hour asked", h.waited)
	}

	h = &addonReconcileHarness{read: addons.SubjectsResult{Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown, RetryAfter: 5}}
	stubAddonReconcile(t, h)
	waitOut = func(context.Context, time.Duration) bool { return false } // the sweep stopped
	res, _ := ReconcileAddon(context.Background(), "truenas")
	if !res.Halted || res.Reason != db.UnreconciledStaleRead || len(h.askedFresh) != 1 {
		t.Errorf("an interrupted wait: halted %t reason %q reads %d, want a skipped pass and no second read", res.Halted, res.Reason, len(h.askedFresh))
	}

	// A target declaring a day waits the ceiling, however the day is written:
	// twice constants.cooldown_default, the default an undeclared target reads.
	if sweepWaitCeiling != 2*addons.FreshCooldown("no-such-target") {
		t.Errorf("the ceiling is %v, want twice constants.cooldown_default (%v)", sweepWaitCeiling, addons.FreshCooldown("no-such-target"))
	}
	h = &addonReconcileHarness{read: addons.SubjectsResult{Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown, RetryAfter: 3600}}
	stubAddonReconcile(t, h)
	freshCooldown = func(string) time.Duration { return 24 * time.Hour }
	if _, err := ReconcileAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.waited, []time.Duration{sweepWaitCeiling}) {
		t.Errorf("a day declared, an hour asked: waited %v, want the ceiling %v", h.waited, sweepWaitCeiling)
	}
}

// A cooldown answer with no retry_after (or 0) is waited the declared
// cooldown, never no time at all: asking again at once would only be told
// the same.
func TestASweepToldNoRetryAfterWaitsTheDeclaredCooldown(t *testing.T) {
	h := &addonReconcileHarness{read: addons.SubjectsResult{Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt,
		Stale: &addons.Stale{Reason: addons.StaleCooldown}}}
	stubAddonReconcile(t, h)
	freshCooldown = func(string) time.Duration { return 20 * time.Second }
	if _, err := ReconcileAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.waited, []time.Duration{20 * time.Second}) {
		t.Errorf("waited %v, want the declared 20 s", h.waited)
	}
}

// "Check now" runs the pass inside a person's request: a cooldown answer is
// a skipped pass at once, saying when to ask again, never a wait.
func TestCheckNowNeverWaitsOutACooldown(t *testing.T) {
	retry := 12
	h := &addonReconcileHarness{read: currentRead(), reads: []addons.SubjectsResult{
		{Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt, Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &retry}},
	}}
	stubAddonReconcile(t, h)
	res, err := ReconcileAddonNow(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.waited) != 0 || !slices.Equal(h.askedFresh, []bool{true}) {
		t.Errorf("check now waited %v and asked fresh %v, want no wait and one fresh read", h.waited, h.askedFresh)
	}
	if !res.Halted || res.Reason != db.UnreconciledStaleRead || res.Read.RetryAfter != 12 || res.Read.State != addons.ReadKept {
		t.Errorf("check now inside the cooldown: halted %t reason %q read %+v, want a skipped pass on a kept copy saying when to ask again", res.Halted, res.Reason, res.Read)
	}
}

// A page load accepts the copy; "Read again" asks for a fresh read.
func TestTheInventoryAsksFreshOnlyWhenAPersonDoes(t *testing.T) {
	h := &addonReconcileHarness{read: currentRead()}
	stubAddonReconcile(t, h)
	for _, fresh := range []bool{false, true} {
		if _, err := Inventory(context.Background(), "truenas", fresh); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(h.askedFresh, []bool{false, true}) {
		t.Errorf("the inventory asked fresh %v, want [false true]", h.askedFresh)
	}
}

func TestTheInventorySaysHowFreshItsReadIs(t *testing.T) {
	cached := &addons.Stale{Reason: "cached"}
	h := &addonReconcileHarness{read: addons.SubjectsResult{Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt, Stale: cached}}
	stubAddonReconcile(t, h)
	res, _ := Inventory(context.Background(), "truenas", false)
	if res.Halted || res.Read.State != addons.ReadKept || res.Read.Reason != addons.ReasonCached ||
		res.Read.TakenAt == nil || !res.Read.TakenAt.Equal(currentRead().TakenAt) || res.Reason != "" {
		t.Errorf("a copy is shown, dated by its read and said kept: %+v", res)
	}

	// Read through a function the add-on's app changed: shown, kept, and
	// marked unchecked, never concluded from (task 9g).
	h.read = addons.SubjectsResult{Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt,
		Accounts: []addons.TargetAccount{{Username: "charlotte", AccountID: "3001"}},
		Stale:    &addons.Stale{Reason: addons.ReasonUnchecked}}
	res, _ = Inventory(context.Background(), "truenas", false)
	if res.Halted || res.Read.State != addons.ReadKept || res.Read.Reason != addons.ReasonUnchecked ||
		res.Read.TakenAt == nil || len(res.Unmanaged) != 1 {
		t.Errorf("an unchecked read is shown, kept and said unchecked: %+v", res)
	}

	h.read = addons.SubjectsResult{Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown, RetryAfter: 9}
	_, err := Inventory(context.Background(), "truenas", true)
	var nr addons.NotRead
	if !errors.As(err, &nr) || nr.Why.Reason != addons.ReasonCooldown || nr.Why.RetryAfter != 9 {
		t.Errorf("a cooldown with nothing to serve is no copy, with its countdown: %v", err)
	}
	if len(h.marked) != 0 {
		t.Error("a listing recorded a reconciliation state")
	}
}

// A body's retry_after is bounded before the sweep waits it or a person is told
// it: unbounded, a huge one overflows time.Duration into no wait at all.
func TestTheSweepBoundsABodysRetryAfter(t *testing.T) {
	for sent, want := range map[int]struct {
		wait time.Duration
		told int
	}{math.MaxInt: {sweepWaitCeiling, 3600}, -5: {24 * time.Hour, 30}} {
		h := &addonReconcileHarness{read: addons.SubjectsResult{Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt,
			Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &sent}}}
		stubAddonReconcile(t, h)
		freshCooldown = func(string) time.Duration { return 24 * time.Hour }
		res, err := ReconcileAddon(context.Background(), "truenas")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(h.waited, []time.Duration{min(want.wait, sweepWaitCeiling)}) || res.Read.RetryAfter != want.told {
			t.Errorf("retry_after %d: waited %v, told %d, want %v and %d", sent, h.waited, res.Read.RetryAfter, min(want.wait, sweepWaitCeiling), want.told)
		}
	}
}

// A cooldown that says no wait is told the add-on's declared one, never "1 s",
// whether it came with a copy or as a bare 429.
func TestCheckNowTellsTheDeclaredCooldownForAnUnknownWait(t *testing.T) {
	t.Cleanup(addons.InstallForTesting(addons.Registration{Target: "truenas"},
		addons.Manifest{Limits: addons.Limits{FreshReadCooldown: "PT20.5S"}}))
	for name, read := range map[string]addons.SubjectsResult{
		"no retry_after": {Outcome: addons.OutcomeSucceeded, TakenAt: currentRead().TakenAt, Stale: &addons.Stale{Reason: addons.StaleCooldown}},
		"429, no header": {Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown},
	} {
		stubAddonReconcile(t, &addonReconcileHarness{read: read})
		res, err := ReconcileAddonNow(context.Background(), "truenas")
		if err != nil {
			t.Fatal(err)
		}
		if res.Reason != db.UnreconciledStaleRead || res.Read.RetryAfter != 21 {
			t.Errorf("%s: reason %q read %+v, want a skipped pass, again in 21 s", name, res.Reason, res.Read)
		}
	}
}
