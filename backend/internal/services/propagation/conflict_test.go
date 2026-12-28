package propagation

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
	"syndra/internal/models"
)

// 7t-3: a blocked apply carrying the add-on's binding conflict, for a subject
// with a binding on the target, raises the same standing finding the drift
// sweep raises from /subjects (same outcome, same (target, subject, "") slot,
// the add-on's report as theirs), so the operator sees it now rather than up
// to six hours later. A blocked create (no binding: the name it would be made
// under is taken) raises none: it is in no /subjects conflicts, nothing would
// close it, and `unbound` would release nothing. Both rows keep the add-on's
// words and next step.

// numberHeld is a bound subject's conflict: its recorded account is gone and
// the number is held by another.
func numberHeld() *addons.BindingConflict {
	return &addons.BindingConflict{
		Reason: "number_held", Username: "kofi_kingston", AccountID: "3001",
		Detail: "The account charlotte, recorded for this person, is gone, and its number is now held by a different account, kofi_kingston.",
		Next:   "Stop tracking this person's old account; the next change creates a new one for them. Adopt kofi_kingston instead only if it is theirs.",
	}
}

// nameTaken is a create's conflict: the name the new account would get is
// already an account's (unboundConflict in the TrueNAS add-on).
func nameTaken() *addons.BindingConflict {
	return &addons.BindingConflict{
		Reason: "name_held", Username: "seth_rollins", AccountID: "3077", Adoptable: true,
		Detail: "An account named seth_rollins already exists on TrueNAS and nobody in Syndra has it.",
		Next:   "Adopt it, or rename it on TrueNAS, then apply again.",
	}
}

func boundSub1(h *addonHarness) {
	h.bound = map[string]db.TargetBinding{"sub-1": {Target: "truenas", SubjectID: "sub-1", Username: "charlotte"}}
}

func assertConflictFinding(t *testing.T, findings []db.MergeFinding) {
	t.Helper()
	if len(findings) != 1 {
		t.Fatalf("want exactly one finding, got %+v", findings)
	}
	f := findings[0]
	if f.Target != "truenas" || f.SubjectID != "sub-1" || f.Field != "" || f.Outcome != "binding_conflict" {
		t.Fatalf("want binding_conflict in (truenas, sub-1, \"\"), got %+v", f)
	}
	var theirs addons.SubjectConflict
	if err := json.Unmarshal(f.Theirs, &theirs); err != nil || theirs.Subject != "sub-1" || theirs.Reason != "number_held" ||
		theirs.Username != "kofi_kingston" || theirs.Detail == "" || theirs.Next == "" {
		t.Fatalf("theirs must be the add-on's report, as /subjects carries it: %s (%v)", f.Theirs, err)
	}
}

func TestABlockedApplyWithAConflictRaisesTheSweepsFinding(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	boundSub1(h)
	c := numberHeld()
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 409, Code: "BINDING_CONFLICT",
		Effect: "blocked", Detail: c.Detail, Consequence: c.Next, Conflict: c}

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.conflicted) != 1 || h.conflicted[0] != "o1" || len(h.refused) != 0 {
		t.Fatalf("a binding's conflict settles as one, so the pages send it to Waiting on you: conflicted %v refused %v", h.conflicted, h.refused)
	}
	assertConflictFinding(t, h.findings)
	if got := h.failed["o1"]; got != c.Detail+" "+c.Next {
		t.Fatalf("the row must carry the add-on's words and next step as written, got %q", got)
	}
}

// A create blocked because its name is taken is no binding's conflict: no
// finding, and the row keeps the add-on's sentence and next step.
func TestABlockedCreateRaisesNoFindingAndKeepsItsWords(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	c := nameTaken()
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 409, Code: "BINDING_CONFLICT",
		Effect: "blocked", Detail: c.Detail, Consequence: c.Next, Conflict: c}

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.findings) != 0 || len(h.conflicted) != 0 {
		t.Fatalf("a create's conflict must raise no finding and is no binding conflict: %+v %v", h.findings, h.conflicted)
	}
	if len(h.refused) != 1 || h.failed["o1"] != c.Detail+" "+c.Next {
		t.Fatalf("the create is refused with the add-on's words and next step: %v %q", h.refused, h.failed["o1"])
	}
}

// 7t-6: a revocation blocked because the person's recorded number now belongs
// to somebody else. The mirror has already cleared their row (another person's
// apply took the number, db.RecordTargetBinding), so the mirror cannot say they
// have a binding; the conflict's own reason does (number_held is a recorded
// number, common/binding_conflict.json). The finding is raised and the row
// settles as a binding conflict, so Withdrawn access and Pending changes send
// it to Waiting on you.
func TestARevocationBlockedOnANumberHeldConflictIsABindingConflictWithNoMirrorRow(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intent.WithdrawsOnly = true
	c := numberHeld()
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 409, Code: "BINDING_CONFLICT",
		Effect: "blocked", Detail: c.Detail, Consequence: c.Next, Conflict: c}

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.conflicted) != 1 || h.conflicted[0] != "o1" || len(h.refused) != 0 {
		t.Fatalf("want o1 settled as a binding conflict: conflicted %v refused %v", h.conflicted, h.refused)
	}
	assertConflictFinding(t, h.findings)
}

// name_held is the one reason a create shares with a binding: for it the
// mirror answers, and one that cannot be read answers "not a binding's" (the
// sweep raises it if it is).
func TestANameHeldConflictIsABindingsOnlyWhenTheMirrorSaysSo(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	boundSub1(h)
	c := nameTaken()
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 409, Code: "BINDING_CONFLICT",
		Effect: "blocked", Detail: c.Detail, Consequence: c.Next, Conflict: c}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.conflicted) != 1 || len(h.findings) != 1 {
		t.Fatalf("a bound subject's name_held is a binding's: conflicted %v findings %+v", h.conflicted, h.findings)
	}

	h = stubAddonDrain(t, addonRow("o2"))
	t.Cleanup(swap(&getBinding, func(context.Context, string, string) (db.TargetBinding, bool, error) {
		return db.TargetBinding{}, false, errors.New("connection reset")
	}))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 409, Code: "BINDING_CONFLICT",
		Effect: "blocked", Detail: c.Detail, Consequence: c.Next, Conflict: c}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.conflicted) != 0 || len(h.findings) != 0 || len(h.refused) != 1 {
		t.Fatalf("an unreadable mirror is no binding's conflict: conflicted %v findings %+v refused %v", h.conflicted, h.findings, h.refused)
	}
}

// A refusal with no conflict raises nothing: only the add-on's conflict is a
// standing decision; any other refusal is this row's reason alone.
func TestARefusalWithoutAConflictRaisesNoFinding(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	boundSub1(h)
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 422, Code: "APPLY_BLOCKED",
		Detail: "lab_makers does not exist.", Consequence: "Create the group on TrueNAS, then apply again."}

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.findings) != 0 {
		t.Fatalf("no conflict, no finding: %+v", h.findings)
	}
	if got := h.failed["o1"]; got != "lab_makers does not exist. Create the group on TrueNAS, then apply again." {
		t.Fatalf("the consequence is the next step and must not be lost: %q", got)
	}
}

// A refusal with no words says so, by the system's name and never a status
// (copy guide §8).
func TestARefusalWithNoWordsNamesNoStatus(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeRejected, Status: 422}
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	// Stored as none, as a refusal by the system: the page words the absence with the
	// system's current name, and no text is read to tell it from anything else.
	if got, ok := h.failed["o1"]; !ok || got != "" || len(h.refused) != 1 {
		t.Fatalf("want an empty reason on a refused row, got %q refused %v", got, h.refused)
	}
}

// A system-initiated row is re-planned before it is sent; a plan that blocks on
// a bound subject's conflict raises the same finding and never sends.
func TestAReplanBlockedOnAConflictRaisesTheSameFinding(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	boundSub1(h)
	h.intent.OutboxID, h.intent.Surface = "o1", db.SystemConvergenceSurface
	c := numberHeld()
	t.Cleanup(swap(&subjectEmail, func(context.Context, string) string { return "" }))
	t.Cleanup(swap(&planOne, func(context.Context, string, []addons.PlanSubject) addons.PlanResult {
		return addons.PlanResult{Outcome: addons.OutcomeSucceeded, Current: true, TakenAt: time.Now().UTC(), Outcomes: []addons.SubjectOutcome{{
			Subject: "sub-1", Effect: db.PlanEffectBlocked, Detail: c.Detail, Consequence: c.Next, Conflict: c,
		}}}
	}))

	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 0 {
		t.Fatalf("a blocked plan must never be sent: %+v", h.dispatched)
	}
	assertConflictFinding(t, h.findings)
	if len(h.conflicted) != 1 || len(h.refused) != 0 {
		t.Fatalf("a blocked re-plan on a binding's conflict settles as one: conflicted %v refused %v", h.conflicted, h.refused)
	}
	if got := h.failed["o1"]; !strings.HasPrefix(got, c.Detail) || !strings.HasSuffix(got, c.Next) {
		t.Fatalf("the row must carry the add-on's words and next step: %q", got)
	}
}

// Each row of a claimed batch is stamped as sent immediately before its own
// call, never only when the batch was claimed: the drift sweep's in-flight
// window measures from started_at, and row k goes out k calls after the claim.
// A row the stamp could not mark (settled meanwhile) is not sent.
func TestEachRowIsStampedAsItIsSent(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"), addonRow("o2"), addonRow("o3"))
	var events []string
	t.Cleanup(swap(&markSending, func(_ context.Context, id string) error {
		events = append(events, "stamp "+id)
		if id == "o3" {
			return db.ErrPropagationNotInFlight
		}
		return nil
	}))
	t.Cleanup(swap(&applyEntitlement, func(_ context.Context, req addons.ApplyRequest) addons.ApplyResponse {
		events = append(events, "send "+req.CallID)
		return h.resp
	}))
	if _, err := DrainAddon(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	want := "stamp o1,send o1,stamp o2,send o2,stamp o3"
	if got := strings.Join(events, ","); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// The requeue reasons reach last_error, which the pages show: in the copy
// guide's voice, the system by its name, never "the target".
func TestUnreachedReasonsNameTheSystem(t *testing.T) {
	for code, want := range map[string]string{
		"":                       "TrueNAS could not be reached",
		addons.CodeTargetChanged: "TrueNAS changed while Syndra was reading it",
	} {
		if got := unreachedWhy("TrueNAS", models.PendingPropagation{}, addons.ApplyResponse{Code: code}); got != want {
			t.Errorf("%q: got %q, want %q", code, got, want)
		}
	}
}

// A re-read through a function the add-on's app changed is not sent and says
// so in its own words, whatever `current` claims: it is not the add-on's
// mirror, and calling it that sends the operator after the wrong cause (9g).
func TestAnUncheckedReplanIsHeldOnTheFunctionsItNames(t *testing.T) {
	for name, current := range map[string]bool{"kept": false, "current but unchecked": true} {
		t.Run(name, func(t *testing.T) {
			h := stubAddonDrain(t, addonRow("o1"))
			h.intent.OutboxID, h.intent.Surface = "o1", db.SystemConvergenceSurface
			var why string
			var delay time.Duration
			t.Cleanup(swap(&deferRow, func(_ context.Context, id, w string, d time.Duration, heldBy []string) error {
				h.released, h.heldBy, why, delay = append(h.released, id), append(h.heldBy, heldBy), w, d
				return nil
			}))
			wait := int(2 * addons.ProbeInterval() / time.Second) // the add-on's, past the monitor's probe
			t.Cleanup(swap(&subjectEmail, func(context.Context, string) string { return "" }))
			t.Cleanup(swap(&planOne, func(context.Context, string, []addons.PlanSubject) addons.PlanResult {
				return addons.PlanResult{Outcome: addons.OutcomeSucceeded, Current: current, TakenAt: time.Now().UTC(),
					Stale:    &addons.Stale{Reason: addons.ReasonUnchecked, RetryAfter: &wait, Functions: []string{"group.query", "user.query"}},
					Outcomes: []addons.SubjectOutcome{{Subject: "sub-1", Effect: db.PlanEffectApply, Fingerprint: "fp-now"}}}
			}))

			res, err := DrainAddon(context.Background(), "truenas")
			if err != nil {
				t.Fatal(err)
			}
			if len(h.dispatched) != 0 || res.Errored != 0 || res.Deferred != 1 || res.Held != 1 || h.attempts != 0 {
				t.Fatalf("an unchecked re-read is held, unsent, no attempt spent: sent %d, %+v, attempts %d", len(h.dispatched), res, h.attempts)
			}
			if !slices.Equal(h.released, []string{"o1"}) || len(h.heldBy) != 1 || !slices.Equal(h.heldBy[0], []string{"group.query", "user.query"}) {
				t.Fatalf("held by what the plan named, as an apply's hold: released %v, held by %v", h.released, h.heldBy)
			}
			if !strings.HasPrefix(why, "TrueNAS changed something this needs; nothing was sent. Update the add-on.") {
				t.Fatalf("an apply hold's sentence, not the mirror's: %q", why)
			}
			if delay != time.Duration(wait)*time.Second {
				t.Fatalf("deferred %s; want the add-on's retry_after, %d s, as an apply hold's", delay, wait)
			}
		})
	}
}

// A re-read the add-on answered from its mirror (the NAS is down) is a send
// where nothing went out, as an apply's outage is: deferred once, no attempt
// spent, a version hold's line cleared, and not asked again before the
// monitor's next probe. Left in flight it was asked every tick and kept the
// last hold's sentence (design-version-check §14).
func TestAReplanFromTheMirrorIsDeferredAndClearsTheHold(t *testing.T) {
	h := stubAddonDrain(t, addonRow("o1"))
	h.intent.OutboxID, h.intent.Surface = "o1", db.SystemConvergenceSurface
	var why string
	var delay time.Duration
	heldBy := []string{"a hold's functions"}
	t.Cleanup(swap(&deferRow, func(_ context.Context, id, w string, d time.Duration, held []string) error {
		h.released, why, delay, heldBy = append(h.released, id), w, d, held
		return nil
	}))
	t.Cleanup(swap(&subjectEmail, func(context.Context, string) string { return "" }))
	t.Cleanup(swap(&planOne, func(context.Context, string, []addons.PlanSubject) addons.PlanResult {
		return addons.PlanResult{Outcome: addons.OutcomeSucceeded, Current: false, TakenAt: time.Now().UTC(),
			Outcomes: []addons.SubjectOutcome{{Subject: "sub-1", Effect: db.PlanEffectApply, Fingerprint: "fp-kept"}}}
	}))

	res, err := DrainAddon(context.Background(), "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.dispatched) != 0 || res.Errored != 0 || res.Deferred != 1 || res.Held != 0 || h.attempts != 0 {
		t.Fatalf("a re-read from the mirror is deferred, unsent, no attempt spent: sent %d, %+v, attempts %d", len(h.dispatched), res, h.attempts)
	}
	if !slices.Equal(h.released, []string{"o1"}) || heldBy != nil || delay != addons.ProbeInterval() {
		t.Fatalf("deferred once, hold cleared, at the next probe: released %v, held by %v, after %s", h.released, heldBy, delay)
	}
	if !strings.HasPrefix(why, "TrueNAS could not be reached") {
		t.Fatalf("an outage's sentence: %q", why)
	}
}

// Every re-plan that yields no fingerprint sends nothing, and says why in the
// words of what happened (design-version-check §14): a version refusal holds
// the row on the functions it names, as an apply's; an outage or a busy app
// defers it with an apply's sentence, the hold's line cleared; a capped read
// defers it as capped, the refusal's code the test, not the functions it
// names. A refusal or a broken reply (a wrong outcome count among them) has
// no sentence of Syndra's: errored in flight by decision, and the next pass
// asks again.
func TestAReplanThatGivesNoFingerprintSaysWhy(t *testing.T) {
	now := time.Now().UTC()
	one := []addons.SubjectOutcome{{Subject: "sub-1", Effect: db.PlanEffectApply, Fingerprint: "fp"}}
	const deferred, errored = "deferred", "errored"
	for name, c := range map[string]struct {
		plan   addons.PlanResult
		settle string
		why    string
		held   []string
		delay  time.Duration
	}{
		"refused for the app's version": {
			plan: addons.PlanResult{Outcome: addons.OutcomeUnreached, Status: 503,
				Code: addons.CodeTargetVersionUnsupported,
				Why:  addons.Why{Reason: addons.ReasonAddonOutdated, Detail: "user.update", RetryAfter: 3600}, Held: addons.VersionHold{Functions: []string{"user.update"}, Refused: true}},
			settle: deferred, why: "TrueNAS changed something this needs; nothing was sent. Update the add-on.",
			held: []string{"user.update"}, delay: time.Hour,
		},
		"refused for a function the add-on stopped": {
			plan: addons.PlanResult{Outcome: addons.OutcomeUnreached, Status: 503, Code: addons.CodeTargetVersionUnsupported,
				Why:  addons.Why{Reason: addons.ReasonAddonOutdated, Detail: "user.update", RetryAfter: 3600},
				Held: addons.VersionHold{Functions: []string{"user.update"}, Refused: true, Verdict: "unchanged", Stopped: true}},
			settle: deferred, why: "Syndra's add-on stopped a function this needs after TrueNAS accepted a change twice and didn't make it; nothing was sent. Check the account in TrueNAS, then press Try again",
			held: []string{"user.update"}, delay: time.Hour,
		},
		"refused for the app's version, naming no function": {
			plan: addons.PlanResult{Outcome: addons.OutcomeUnreached, Status: 503, Code: addons.CodeTargetVersionUnsupported,
				Why: addons.Why{Reason: addons.ReasonAddonOutdated, RetryAfter: 3600}},
			settle: deferred, why: "TrueNAS changed something this needs; nothing was sent. Update the add-on.",
			delay: time.Hour,
		},
		"the app unreachable": {
			plan:   addons.PlanResult{Outcome: addons.OutcomeUnreached, Status: 503, Why: addons.Why{Reason: addons.ReasonAppUnreachable}},
			settle: deferred, why: "TrueNAS could not be reached", delay: addons.ProbeInterval(),
		},
		"busy": {
			plan:   addons.PlanResult{Outcome: addons.OutcomeUnreached, Status: 503, Why: addons.Why{Reason: addons.ReasonBusy, RetryAfter: 1}},
			settle: deferred, why: "TrueNAS was busy; nothing was sent.", delay: addons.ProbeInterval(),
		},
		"capped": {
			plan:   addons.PlanResult{Outcome: addons.OutcomeSucceeded, Current: true, Truncated: true, TakenAt: now, Outcomes: one},
			settle: deferred, why: "TrueNAS could not be read in full, so nothing was sent.", delay: addons.ProbeInterval(),
		},
		"refused": {
			plan:   addons.PlanResult{Outcome: addons.OutcomeRejected, Status: 400, Why: addons.Why{Reason: addons.ReasonReadRefused, Detail: "No."}},
			settle: errored,
		},
		"a broken reply": {
			plan:   addons.PlanResult{Outcome: addons.OutcomeIndeterminate, Status: 200, Why: addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseFault}},
			settle: errored,
		},
		"a wrong outcome count": {
			plan:   addons.PlanResult{Outcome: addons.OutcomeSucceeded, Current: true, TakenAt: now, Outcomes: append(slices.Clone(one), one...)},
			settle: errored,
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := stubAddonDrain(t, addonRow("o1"))
			h.intent.OutboxID, h.intent.Surface = "o1", db.SystemConvergenceSurface
			var why string
			var delay time.Duration
			held := []string{"a hold's functions"}
			t.Cleanup(swap(&deferRow, func(_ context.Context, id, w string, d time.Duration, heldBy []string) error {
				h.released, why, delay, held = append(h.released, id), w, d, heldBy
				return nil
			}))
			t.Cleanup(swap(&subjectEmail, func(context.Context, string) string { return "" }))
			t.Cleanup(swap(&planOne, func(context.Context, string, []addons.PlanSubject) addons.PlanResult { return c.plan }))

			res, err := DrainAddon(context.Background(), "truenas")
			if err != nil {
				t.Fatal(err)
			}
			if len(h.dispatched) != 0 || h.attempts != 0 {
				t.Fatalf("nothing is sent and no attempt spent: sent %d, attempts %d", len(h.dispatched), h.attempts)
			}
			if c.settle == errored {
				if res.Errored != 1 || res.Deferred != 0 || len(h.released) != 0 {
					t.Fatalf("left in flight and errored, never deferred: %+v released %v", res, h.released)
				}
				return
			}
			if res.Errored != 0 || res.Deferred != 1 || !slices.Equal(h.released, []string{"o1"}) {
				t.Fatalf("deferred once: %+v released %v", res, h.released)
			}
			if !strings.HasPrefix(why, c.why) {
				t.Fatalf("got %q, want it to begin %q", why, c.why)
			}
			if !slices.Equal(held, c.held) || (res.Held == 1) != (c.held != nil) {
				t.Fatalf("held by %v (Held %d), want %v", held, res.Held, c.held)
			}
			if delay != c.delay {
				t.Fatalf("deferred %s, want %s", delay, c.delay)
			}
		})
	}
}
