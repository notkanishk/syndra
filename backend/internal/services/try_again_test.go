package services

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
	"syndra/internal/services/addonop"
	"syndra/internal/services/propagation"
)

// tryHarness answers Try again's reads and records what it did.
type tryHarness struct {
	unknown  bool                  // the target is not registered
	locked   bool                  // another send holds the drain lock
	halt     *addons.Why           // why the pass would halt
	reads    []addons.TargetHealth // the before read, then the after read
	read     int
	waiting  map[string]string // the first waiting row: id -> subject
	except   []string
	asked    bool // FirstWaitingRow was asked
	retry    addonop.Result
	retried  []addonop.Request
	queued   []db.SystemConvergence
	noMap    bool // no accepted manifest
	send     propagation.DrainResult
	sent     []string
	released bool
}

func stubTryAgain(t *testing.T) *tryHarness {
	t.Helper()
	h := &tryHarness{retry: addonop.Result{OperationID: "op-1", Outcome: addons.OutcomeSucceeded}}
	restore := []func(){}
	swapIn := func(f func()) { restore = append(restore, f) }
	origRegistered, origLock, origHealth, origFirst, origDispatch, origSend, origHalt := addonRegistered, tryDrainLock, readAddonHealth, firstWaitingRow, dispatchOperation, sendAddonRow, addonHaltWhy
	origTx, origResolve, origRecord := svcInTxLockingAccess, svcResolveEntitlements, dbRecordSystemConvergence
	swapIn(func() {
		addonRegistered, tryDrainLock, readAddonHealth, firstWaitingRow, dispatchOperation, sendAddonRow, addonHaltWhy = origRegistered, origLock, origHealth, origFirst, origDispatch, origSend, origHalt
		svcInTxLockingAccess, svcResolveEntitlements, dbRecordSystemConvergence = origTx, origResolve, origRecord
	})
	t.Cleanup(func() {
		for _, f := range restore {
			f()
		}
	})
	addonRegistered = func(string) (*addons.Addon, error) {
		if h.unknown {
			return nil, addons.ErrNotRegistered
		}
		return nil, nil
	}
	tryDrainLock = func(context.Context) (func(), bool, error) {
		if h.locked {
			return nil, false, nil
		}
		return func() { h.released = true }, true, nil
	}
	readAddonHealth = func(context.Context, string) addons.TargetHealth {
		if h.read >= len(h.reads) {
			t.Fatalf("read %d times; Try again reads before and after, no more", h.read+1)
		}
		h.read++
		return h.reads[h.read-1]
	}
	addonHaltWhy = func(string) *addons.Why { return h.halt }
	firstWaitingRow = func(_ context.Context, target string, except []string) (string, string, bool, error) {
		h.asked, h.except = true, except
		for id, subject := range h.waiting {
			return id, subject, true, nil
		}
		return "", "", false, nil
	}
	dispatchOperation = func(_ context.Context, req addonop.Request) (addonop.Result, error) {
		h.retried = append(h.retried, req)
		return h.retry, nil
	}
	sendAddonRow = func(_ context.Context, target, id string) (propagation.DrainResult, error) {
		h.sent = append(h.sent, id)
		return h.send, nil
	}
	svcInTxLockingAccess = func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	svcResolveEntitlements = func(context.Context, string, string) (EntitlementSet, error) {
		if h.noMap {
			return EntitlementSet{}, addons.ErrNoManifest
		}
		return EntitlementSet{Roles: truenasRoles}, nil
	}
	dbRecordSystemConvergence = func(_ context.Context, c db.SystemConvergence) (string, string, time.Time, error) {
		h.queued = append(h.queued, c)
		return "plan-q", "queued-row", time.Time{}, nil
	}
	return h
}

const seen = "2026-12-27T08:35:12Z"

// held is a health answer whose user.update carries these records: its
// schema unchanged, so the records alone say it is stopped (§12.2).
func held(version string, records ...addons.ObservedRecord) addons.TargetHealth {
	return addons.TargetHealth{Outcome: addons.OutcomeSucceeded, Reachable: true, VersionCheck: addons.VersionCheck{
		State: "unchanged", Version: version,
		Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: records}},
	}}
}

func own(subject, seenAt string) addons.ObservedRecord {
	return addons.ObservedRecord{Subject: subject, Detail: "user.update: asked locked: true, read locked: false", SeenAt: seenAt}
}

func narrowed(subject, seenAt string) addons.ObservedRecord {
	r := own(subject, seenAt)
	r.Narrowed = true
	return r
}

var applied = propagation.DrainResult{Answer: &addons.ApplyResponse{Outcome: addons.OutcomeSucceeded, Effect: "applied"}}

func tryAgain(t *testing.T) (TryAgainAnswer, error) {
	t.Helper()
	return TryAgain(context.Background(), "truenas", "user.update", "kane", seen, "operator-1")
}

// With the function's own record standing and a row waiting for an account no
// record names, that row is the trial: armed by its id, under its subject,
// and sent alone, one row and no second (§12.4 steps 1 to 3).
func TestTryAgainSendsTheFirstWaitingRowAlone(t *testing.T) {
	h := stubTryAgain(t)
	h.reads = []addons.TargetHealth{
		held("26.04", own("kane", seen), narrowed("edge", seen)),
		held("26.04", narrowed("edge", seen)),
	}
	h.waiting = map[string]string{"removal-1": "mankind"}
	h.send = applied

	got, err := tryAgain(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.except) != 2 || h.except[0] != "kane" || h.except[1] != "edge" {
		t.Fatalf("the pick passed over %v, want every account a record of the function names", h.except)
	}
	if len(h.retried) != 1 || h.retried[0].Operation != "function.retry" || h.retried[0].SubjectID != "mankind" ||
		h.retried[0].Params["function"] != "user.update" || h.retried[0].Params["trial_call_id"] != "removal-1" || !h.retried[0].Confirmed {
		t.Fatalf("armed %+v, want function.retry for removal-1 under mankind", h.retried)
	}
	if len(h.sent) != 1 || h.sent[0] != "removal-1" || len(h.queued) != 0 {
		t.Fatalf("sent %v and queued %d, want removal-1 alone", h.sent, len(h.queued))
	}
	if got != (TryAgainAnswer{Ending: EndingTook, Subject: "kane"}) || !h.released {
		t.Fatalf("got %+v (lock released %t), want took for kane", got, h.released)
	}
}

// A narrowed record's trial is its own account's row, queued through
// convergeOn with Try again's reason, armed by the queued id and sent; its
// matching read-back deletes the record (§12.4 step 1).
func TestTryAgainQueuesANarrowedAccountsOwnRow(t *testing.T) {
	h := stubTryAgain(t)
	h.reads = []addons.TargetHealth{held("26.04", narrowed("kane", seen)), held("26.04")}
	h.waiting = map[string]string{"other-row": "mankind"}
	h.send = applied

	got, err := tryAgain(t)
	if err != nil {
		t.Fatal(err)
	}
	if h.asked {
		t.Fatal("a narrowed record's trial is its own account's row, never another's")
	}
	if len(h.queued) != 1 || h.queued[0].SubjectID != "kane" || h.queued[0].Reason != tryAgainReason || h.queued[0].Actor != "operator-1" {
		t.Fatalf("queued %+v, want kane's row with Try again's reason", h.queued)
	}
	if len(h.retried) != 1 || h.retried[0].Params["trial_call_id"] != "queued-row" || h.retried[0].SubjectID != "kane" || len(h.sent) != 1 || h.sent[0] != "queued-row" {
		t.Fatalf("armed %+v, sent %v; want the queued row", h.retried, h.sent)
	}
	if got != (TryAgainAnswer{Ending: EndingTook, Narrowed: true, Subject: "kane"}) {
		t.Fatalf("got %+v, want took, narrowed, for kane", got)
	}
}

// With the function's own record and nothing else waiting, the trial is the
// record's own account's row.
func TestTryAgainWithNothingWaitingTriesTheRecordsAccount(t *testing.T) {
	h := stubTryAgain(t)
	h.reads = []addons.TargetHealth{held("26.04", own("kane", seen)), held("26.04")}
	h.send = applied
	if _, err := tryAgain(t); err != nil {
		t.Fatal(err)
	}
	if !h.asked || len(h.queued) != 1 || h.queued[0].SubjectID != "kane" || len(h.sent) != 1 || h.sent[0] != "queued-row" {
		t.Fatalf("queued %+v, sent %v; want kane's own row", h.queued, h.sent)
	}
}

// With no accepted manifest convergeOn queues nothing: Try again arms
// nothing, sends nothing and answers no_row, an ending.
func TestTryAgainWithNoManifestIsNoRow(t *testing.T) {
	h := stubTryAgain(t)
	h.reads = []addons.TargetHealth{held("26.04", narrowed("kane", seen))}
	h.noMap = true
	got, err := tryAgain(t)
	if err != nil || got.Ending != EndingNoRow || got.Why == nil || got.Subject != "kane" || !got.Narrowed {
		t.Fatalf("got %+v %v, want no_row with its why", got, err)
	}
	if len(h.retried) != 0 || len(h.sent) != 0 {
		t.Fatalf("armed %d, sent %v; want nothing", len(h.retried), h.sent)
	}
}

// What was pressed is the record as the page read it: another seen_at, or no
// record for the subject, is refused, and nothing is armed or sent.
func TestTryAgainRefusesWhatChangedSinceThePageWasRead(t *testing.T) {
	for name, before := range map[string]addons.TargetHealth{
		"rewritten":   held("26.04", own("kane", "2026-12-28T04:10:47Z")),
		"gone":        held("26.04", own("mankind", seen)),
		"no function": {Outcome: addons.OutcomeSucceeded, Reachable: true, VersionCheck: addons.VersionCheck{State: "unchanged"}},
	} {
		h := stubTryAgain(t)
		h.reads = []addons.TargetHealth{before}
		_, err := tryAgain(t)
		var refused *RetryRefused
		if !errors.As(err, &refused) || refused.Detail != "" {
			t.Fatalf("%s: got %v, want RetryRefused in Syndra's words", name, err)
		}
		if len(h.retried) != 0 || len(h.sent) != 0 || len(h.queued) != 0 {
			t.Fatalf("%s: armed, queued or sent something", name)
		}
	}
}

// Another send holding the drain lock: unsent, drain_in_progress, and
// nothing read, armed or sent. Zero wait.
func TestTryAgainWhileASendRunsIsUnsent(t *testing.T) {
	h := stubTryAgain(t)
	h.locked = true
	got, err := tryAgain(t)
	if err != nil || got.Ending != EndingUnsent || got.Why == nil || got.Why.Reason != "drain_in_progress" || got.Subject != "kane" {
		t.Fatalf("got %+v %v, want unsent, drain_in_progress", got, err)
	}
	if h.read != 0 || len(h.retried) != 0 {
		t.Fatal("a held lock reads and arms nothing")
	}
}

// The before read failing is unsent with the read's why.
func TestTryAgainWhenTheBeforeReadFailsIsUnsent(t *testing.T) {
	h := stubTryAgain(t)
	down := addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseNoAnswer}
	h.reads = []addons.TargetHealth{{Outcome: addons.OutcomeUnreached, Why: down}}
	got, err := tryAgain(t)
	if err != nil || got.Ending != EndingUnsent || got.Why == nil || *got.Why != down || len(h.retried) != 0 {
		t.Fatalf("got %+v %v, want unsent with the read's why", got, err)
	}
}

// An answered before read that says the add-on cannot read its app
// (reachable false) is unsent with app_unreachable: nothing is picked,
// armed or sent.
func TestTryAgainWhenTheAddonCannotReadItsAppIsUnsent(t *testing.T) {
	h := stubTryAgain(t)
	r := held("26.04", own("kane", seen))
	r.Reachable, r.Why = false, addons.Why{Reason: addons.ReasonAppUnreachable}
	h.reads = []addons.TargetHealth{r}
	h.waiting = map[string]string{"row-1": "mankind"}
	got, err := tryAgain(t)
	if err != nil || got.Ending != EndingUnsent || got.Why == nil || got.Why.Reason != addons.ReasonAppUnreachable {
		t.Fatalf("got %+v %v, want unsent, app_unreachable", got, err)
	}
	if h.asked || len(h.queued) != 0 || len(h.retried) != 0 || len(h.sent) != 0 {
		t.Fatalf("asked %t, queued %d, armed %d, sent %v; want nothing", h.asked, len(h.queued), len(h.retried), h.sent)
	}
}

// function.retry refused is 409 in the add-on's words; not landed (sent and
// unanswered) is unsent with its why, and the row is not sent.
func TestTryAgainWhenTheArmDoesNotLand(t *testing.T) {
	h := stubTryAgain(t)
	h.reads = []addons.TargetHealth{held("26.04", own("kane", seen))}
	h.waiting = map[string]string{"row-1": "mankind"}
	h.retry = addonop.Result{OperationID: "op-1", Outcome: addons.OutcomeRejected,
		Why: addons.Why{Reason: addons.ReasonReadRefused, Detail: "The add-on has nothing stopped for this account, so there was nothing to try."}}
	_, err := tryAgain(t)
	var refused *RetryRefused
	if !errors.As(err, &refused) || refused.Detail == "" || len(h.sent) != 0 {
		t.Fatalf("got %v, sent %v; want RetryRefused in the add-on's words and nothing sent", err, h.sent)
	}

	h = stubTryAgain(t)
	h.reads = []addons.TargetHealth{held("26.04", own("kane", seen))}
	h.waiting = map[string]string{"row-1": "mankind"}
	lost := addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseTimeout}
	h.retry = addonop.Result{OperationID: "op-1", Outcome: addons.OutcomeIndeterminate, Why: lost}
	got, err := tryAgain(t)
	if err != nil || got.Ending != EndingUnsent || got.Why == nil || *got.Why != lost || len(h.sent) != 0 {
		t.Fatalf("got %+v %v, sent %v; want unsent with the call's why and no row sent", got, err, h.sent)
	}
}

// The endings decided after the row was sent (§12.5's table, rows 2 to 8).
func TestTryAgainEndings(t *testing.T) {
	later := "2026-12-28T09:00:00Z"
	unverified := propagation.DrainResult{Answer: &addons.ApplyResponse{Outcome: addons.OutcomeSucceeded, Effect: "applied", Unverified: true}}
	noChange := propagation.DrainResult{Answer: &addons.ApplyResponse{Outcome: addons.OutcomeSucceeded, Effect: "no_change"}}
	refused := propagation.DrainResult{Answer: &addons.ApplyResponse{Outcome: addons.OutcomeRejected, Effect: "blocked"}}
	busy := addons.Why{Reason: addons.ReasonBusy, RetryAfter: 30}
	for _, c := range []struct {
		name   string
		before addons.ObservedRecord
		after  addons.TargetHealth
		send   propagation.DrainResult
		want   TryAgainAnswer
	}{
		{"nothing sent", own("kane", seen), addons.TargetHealth{}, propagation.DrainResult{Unsent: &busy},
			TryAgainAnswer{Ending: EndingUnsent, Subject: "kane", Why: &busy}},
		{"row settled", own("kane", seen), addons.TargetHealth{}, propagation.DrainResult{Unsent: &addons.Why{Reason: propagation.ReasonRowSettled}},
			TryAgainAnswer{Ending: EndingUnsent, Subject: "kane", Why: &addons.Why{Reason: propagation.ReasonRowSettled}}},
		{"halted", own("kane", seen), addons.TargetHealth{}, propagation.DrainResult{Halted: true, Reason: "read_only", Unsent: &addons.Why{Reason: "read_only"}},
			TryAgainAnswer{Ending: EndingUnsent, Subject: "kane", Why: &addons.Why{Reason: "read_only"}}},
		{"took for another", own("kane", seen), held("26.04", narrowed("kane", seen)), applied,
			TryAgainAnswer{Ending: EndingOther, Subject: "kane"}},
		{"took", own("kane", seen), held("26.04"), applied,
			TryAgainAnswer{Ending: EndingTook, Subject: "kane"}},
		{"rewritten", own("kane", seen), held("26.04", own("mankind", later)), applied,
			TryAgainAnswer{Ending: EndingSame, Subject: "mankind"}},
		{"untested", own("kane", seen), held("26.04", own("kane", seen)), applied,
			TryAgainAnswer{Ending: EndingUntested, Subject: "kane"}},
		{"already", narrowed("kane", seen), held("26.04", narrowed("kane", seen)), noChange,
			TryAgainAnswer{Ending: EndingAlready, Narrowed: true, Subject: "kane"}},
		{"unverified", own("kane", seen), held("26.04", own("kane", seen)), unverified,
			TryAgainAnswer{Ending: EndingUnproved, Subject: "kane"}},
		{"refused", own("kane", seen), held("26.04", own("kane", seen)), refused,
			TryAgainAnswer{Ending: EndingUnproved, Subject: "kane"}},
		{"after read failed", own("kane", seen), addons.TargetHealth{Outcome: addons.OutcomeUnreached}, applied,
			TryAgainAnswer{Ending: EndingUnproved, Subject: "kane"}},
		{"after read cannot read its app", own("kane", seen), addons.TargetHealth{Outcome: addons.OutcomeSucceeded}, applied,
			TryAgainAnswer{Ending: EndingUnproved, Subject: "kane"}},
		{"version changed", own("kane", seen), held("27.04"), applied,
			TryAgainAnswer{Ending: EndingUnproved, Subject: "kane", VersionChanged: true}},
	} {
		h := stubTryAgain(t)
		h.reads = []addons.TargetHealth{held("26.04", c.before), c.after}
		h.waiting = map[string]string{"row-1": "mankind"}
		h.send = c.send
		got, err := tryAgain(t)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Ending != c.want.Ending || got.Narrowed != c.want.Narrowed || got.Subject != c.want.Subject ||
			got.VersionChanged != c.want.VersionChanged || (got.Why == nil) != (c.want.Why == nil) || (got.Why != nil && *got.Why != *c.want.Why) {
			t.Fatalf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A pass that would halt is unsent before the pick: nothing is queued, armed
// or sent (§12.4 step 3; HaltWhy, the pass's own), and its why is the
// pass's whole: cause and wait kept.
func TestTryAgainOnAHaltedTargetDoesNothing(t *testing.T) {
	h := stubTryAgain(t)
	halt := addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseTimeout, RetryAfter: 30}
	h.halt = &halt
	h.reads = []addons.TargetHealth{held("26.04", narrowed("kane", seen))}
	got, err := tryAgain(t)
	if err != nil || got.Ending != EndingUnsent || got.Why == nil || *got.Why != halt || !got.Narrowed {
		t.Fatalf("got %+v %v, want unsent with the halt's why %+v", got, err, halt)
	}
	if h.asked || len(h.queued) != 0 || len(h.retried) != 0 || len(h.sent) != 0 {
		t.Fatalf("asked %t, queued %d, armed %d, sent %v; want nothing", h.asked, len(h.queued), len(h.retried), h.sent)
	}
}

// A target not registered is the route's 404, not an ending, even while
// another send holds the drain lock: asked before the lock, nothing read.
func TestTryAgainOnAnUnregisteredTargetIsAnError(t *testing.T) {
	h := stubTryAgain(t)
	h.unknown, h.locked = true, true
	if _, err := tryAgain(t); !errors.Is(err, addons.ErrNotRegistered) || h.read != 0 {
		t.Fatalf("got %v after %d reads, want ErrNotRegistered and none", err, h.read)
	}
}

// Try again's reads are Recheck's, so the page's poll serves what it found
// (§12.5 step 5); the registry is the one every route asks.
func TestTryAgainReadsThroughRecheck(t *testing.T) {
	if reflect.ValueOf(readAddonHealth).Pointer() != reflect.ValueOf(addons.Recheck).Pointer() {
		t.Fatal("readAddonHealth is not addons.Recheck")
	}
	if reflect.ValueOf(addonRegistered).Pointer() != reflect.ValueOf(addons.Get).Pointer() {
		t.Fatal("addonRegistered is not addons.Get")
	}
}

// The arm's audit line says which function, which row and which TrueNAS
// version (§12.4 step 2): the generic dispatched line, with these details.
func TestTryAgainAuditsTheFunctionTheRowAndTheVersion(t *testing.T) {
	h := stubTryAgain(t)
	h.reads = []addons.TargetHealth{held("26.04", own("kane", seen)), held("26.04")}
	h.waiting = map[string]string{"row-1": "mankind"}
	h.send = applied
	if _, err := tryAgain(t); err != nil {
		t.Fatal(err)
	}
	if len(h.retried) != 1 || !reflect.DeepEqual(h.retried[0].Audit, map[string]any{"function": "user.update", "trial_call_id": "row-1", "version": "26.04"}) {
		t.Fatalf("audited %+v", h.retried)
	}
}

// A report that names no TrueNAS version audits none, never an empty one.
func TestTryAgainAuditsNoVersionItWasNotTold(t *testing.T) {
	h := stubTryAgain(t)
	h.reads = []addons.TargetHealth{held("", own("kane", seen)), held("")}
	h.waiting = map[string]string{"row-1": "mankind"}
	h.send = applied
	if _, err := tryAgain(t); err != nil {
		t.Fatal(err)
	}
	if len(h.retried) != 1 || !reflect.DeepEqual(h.retried[0].Audit, map[string]any{"function": "user.update", "trial_call_id": "row-1"}) {
		t.Fatalf("audited %+v", h.retried)
	}
}
