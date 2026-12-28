package services

import (
	"context"
	"fmt"

	"syndra/internal/addons"
	"syndra/internal/db"
	"syndra/internal/services/addonop"
	"syndra/internal/services/propagation"
)

// Try again's seams: the registry, the drain lock, the add-on's /health, the
// pick, the arm and the one-row pass (design-version-check §12.4, §12.5).
var (
	addonRegistered   = addons.Get
	tryDrainLock      = db.TryAcquireDrainLock
	readAddonHealth   = addons.Recheck
	addonHaltWhy      = propagation.HaltWhy
	firstWaitingRow   = db.FirstWaitingRow
	dispatchOperation = addonop.Dispatch
	sendAddonRow      = propagation.SendAddonRow
)

// tryAgainReason is the trial row's reason. It names no function (§12.5).
const tryAgainReason = "Sent to see if it works now (Try again)."

// Try again's endings (§12.5's table).
const (
	EndingTook     = "took"
	EndingOther    = "other"
	EndingSame     = "same"
	EndingUntested = "untested"
	EndingAlready  = "already"
	EndingUnsent   = "unsent"
	EndingNoRow    = "no_row"
	EndingUnproved = "unproved"
)

// TryAgainAnswer is Try again's 200: the ending, R's narrowed, the account
// the sentence names, why nothing went out (unsent, no_row), and whether
// TrueNAS changed version meanwhile (unproved only).
type TryAgainAnswer struct {
	Ending         string      `json:"ending"`
	Narrowed       bool        `json:"narrowed"`
	Subject        string      `json:"subject"`
	Why            *addons.Why `json:"why,omitempty"`
	VersionChanged bool        `json:"version_changed,omitempty"`
}

// RetryRefused is the pressed record not standing as the page read it, or
// the add-on refusing to arm it. Detail is the add-on's sentence when it gave
// one; empty, the caller says Syndra's.
type RetryRefused struct{ Detail string }

func (e *RetryRefused) Error() string { return "try again refused: " + e.Detail }

// TryAgain sends one waiting change through a function the add-on stopped,
// to see if it works now (design-version-check §12.4, §12.5), under the drain
// lock, taken once with no wait: the before read, the pick, function.retry,
// that one row, the after read. Every ending is an answer; the only errors
// are a target not registered (addons.ErrNotRegistered), a RetryRefused and
// a fault. The caller has the person's confirmation.
func TryAgain(ctx context.Context, target, function, subject, seenAt, actor string) (TryAgainAnswer, error) {
	// 404 as every add-on route answers it, whoever holds the lock.
	if _, err := addonRegistered(target); err != nil {
		return TryAgainAnswer{}, err
	}
	release, acquired, err := tryDrainLock(ctx)
	if err != nil {
		return TryAgainAnswer{}, fmt.Errorf("acquire drain lock: %w", err)
	}
	if !acquired {
		return TryAgainAnswer{Ending: EndingUnsent, Subject: subject, Why: &addons.Why{Reason: propagation.ReasonDrainInProgress}}, nil
	}
	defer release()

	// Answered, or nothing is picked, armed or sent: an add-on that cannot
	// read its app (reachable false) answers app_unreachable.
	before := readAddonHealth(ctx, target)
	if !before.Answered() {
		return TryAgainAnswer{Ending: EndingUnsent, Subject: subject, Why: &before.Why}, nil
	}
	records := observedOf(before.VersionCheck, function)
	r, ok := recordOf(records, subject)
	if !ok || r.SeenAt != seenAt {
		return TryAgainAnswer{}, &RetryRefused{}
	}
	answer := TryAgainAnswer{Narrowed: r.Narrowed, Subject: r.Subject}
	// A pass that would halt sends nothing, so nothing is queued or armed.
	if why := addonHaltWhy(target); why != nil {
		answer.Ending, answer.Why = EndingUnsent, why
		return answer, nil
	}

	id, trialSubject, err := pickTrial(ctx, target, actor, r, records)
	if err != nil {
		return TryAgainAnswer{}, err
	}
	if id == "" {
		answer.Ending, answer.Why = EndingNoRow, new(addons.WhyNoManifest(target))
		return answer, nil
	}

	// The generic dispatch line's details: which function, which row, which
	// TrueNAS version when the report names one (design-version-check §12.4
	// step 2).
	audit := map[string]any{"function": function, "trial_call_id": id}
	if v := before.VersionCheck.Version; v != "" {
		audit["version"] = v
	}
	armed, err := dispatchOperation(ctx, addonop.Request{
		Target: target, Operation: "function.retry", ActorID: actor, SubjectID: trialSubject, Confirmed: true,
		Params: map[string]any{"function": function, "trial_call_id": id}, Audit: audit,
	})
	switch {
	case err != nil && armed.OperationID == "":
		return TryAgainAnswer{}, err // nothing sent
	case err == nil && armed.Outcome == addons.OutcomeRejected:
		return TryAgainAnswer{}, &RetryRefused{Detail: armed.Why.Detail}
	case err != nil || armed.Outcome != addons.OutcomeSucceeded:
		// Not landed, unreached or unanswered, or sent and its outcome not
		// recorded: the arm is unknown, so the row is not sent.
		answer.Ending, answer.Why = EndingUnsent, &armed.Why
		return answer, nil
	}

	sent, err := sendAddonRow(ctx, target, id)
	if err != nil {
		return TryAgainAnswer{}, err
	}
	if sent.Unsent != nil {
		answer.Ending, answer.Why = EndingUnsent, sent.Unsent
		return answer, nil
	}
	return endingOf(answer, r, before, readAddonHealth(ctx, target), function, sent.Answer), nil
}

// pickTrial is §12.4 step 1: a function's record tries the first waiting row
// the pass would send for an account no record of the function names; a
// narrowed record, or a function's record with no such row, the record's own
// account, queued through convergeSubjectOn as a role change is. Empty: no row.
func pickTrial(ctx context.Context, target, actor string, r addons.ObservedRecord, records []addons.ObservedRecord) (id, subject string, err error) {
	if !r.Narrowed {
		named := make([]string, 0, len(records))
		for _, o := range records {
			named = append(named, o.Subject)
		}
		id, subject, found, err := firstWaitingRow(ctx, target, named)
		if err != nil || found {
			return id, subject, err
		}
	}
	id, err = convergeSubjectOn(ctx, actor, r.Subject, target, tryAgainReason)
	return id, r.Subject, err
}

// endingOf is §12.5's table from row 3: by the two reads, then the apply's
// answer. A record gone proves the trial only on the same TrueNAS version.
func endingOf(answer TryAgainAnswer, r addons.ObservedRecord, before, after addons.TargetHealth, function string, applied *addons.ApplyResponse) TryAgainAnswer {
	answer.Ending = EndingUnproved
	if after.Outcome != addons.OutcomeSucceeded {
		return answer
	}
	records := observedOf(after.VersionCheck, function)
	now, stands := keyOf(records, r)
	switch {
	case !stands && after.VersionCheck.Version != before.VersionCheck.Version:
		answer.VersionChanged = true
	case !stands && !r.Narrowed && narrowedTo(records, r):
		answer.Ending = EndingOther
	case !stands:
		answer.Ending = EndingTook
	case now.SeenAt != r.SeenAt:
		answer.Ending, answer.Subject = EndingSame, now.Subject
	case applied == nil || applied.Outcome != addons.OutcomeSucceeded:
	case applied.Effect == db.PlanEffectNoChange:
		answer.Ending = EndingAlready
	case !applied.Unverified:
		answer.Ending = EndingUntested
	}
	return answer
}

// observedOf is the function's records in a report.
func observedOf(report addons.VersionCheck, function string) []addons.ObservedRecord {
	for _, f := range report.Functions {
		if f.Name == function {
			return f.Observed
		}
	}
	return nil
}

// recordOf is the subject's record: at most one per function (§12.3).
func recordOf(records []addons.ObservedRecord, subject string) (addons.ObservedRecord, bool) {
	for _, o := range records {
		if o.Subject == subject {
			return o, true
		}
	}
	return addons.ObservedRecord{}, false
}

// keyOf is the record standing under r's key: the function's own, or the
// narrowed one for r's account.
func keyOf(records []addons.ObservedRecord, r addons.ObservedRecord) (addons.ObservedRecord, bool) {
	for _, o := range records {
		if o.Narrowed == r.Narrowed && (!r.Narrowed || o.Subject == r.Subject) {
			return o, true
		}
	}
	return addons.ObservedRecord{}, false
}

// narrowedTo says the function's record r was narrowed to its own account:
// a narrowed record for r's subject, keeping r's seen_at.
func narrowedTo(records []addons.ObservedRecord, r addons.ObservedRecord) bool {
	o, ok := recordOf(records, r.Subject)
	return ok && o.Narrowed && o.SeenAt == r.SeenAt
}
