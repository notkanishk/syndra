package propagation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"syndra/internal/addons"
	"syndra/internal/clock"
	"syndra/internal/db"
	"syndra/internal/models"
	"syndra/internal/services/merge"
)

// The add-on dispatcher (design §4, §15).
//
// A drain holds exactly one dispatcher, which is why the claim is scoped to one
// target: the Zitadel pass speaks the Management API and would mark an
// `op_type='apply'` row terminally failed as an unknown operation, with no way
// back from `failed`. This is the other pass.
//
// It applies the **recorded** snapshot rather than re-resolving. An
// operator-initiated change is an approval, and the diff that was approved is
// the diff that must land; re-resolving here would dispatch whatever policy
// says at drain time, which is a different decision wearing the approval's plan
// id. Periodic reconciliation is the other read path and deliberately does
// resolve current state — conflating the two is how a reconcile loop reverts an
// intentional edit.

// ErrBuiltInTarget is the add-on dispatcher being handed Zitadel. A sentinel
// rather than a message, so the HTTP layer can answer "wrong route" instead of
// reporting a downstream failure that did not happen.
var ErrBuiltInTarget = errors.New("zitadel is the built-in target and has its own dispatcher")

// DrainAddon dispatches one add-on target's queued entitlement work.
//
// Operator-triggered like the Zitadel pass, and for the same reason: these rows
// confer access, and the drain rule narrows to grants rather than disappearing.
// An `apply` carries a resolved set rather than a direction, so the one kind
// the background runner sends without an operator is a withdraw-only row
// (EntitlementSet.WithdrawsOnly: a departure or a denied account), whose
// desired state is the lifecycle switch alone and so cannot give anything.
// Every other add-on row waits for this pass.
func DrainAddon(ctx context.Context, target string) (DrainResult, error) {
	if target == db.TargetZitadel {
		// Refused rather than ignored. The Zitadel pass exists and is not this
		// one; a caller that reached here with the built-in target has a wrong
		// model of which dispatcher does what.
		return DrainResult{}, fmt.Errorf("drain add-on: %w", ErrBuiltInTarget)
	}

	release, acquired, err := acquireDrainLock(ctx)
	if err != nil {
		return DrainResult{}, fmt.Errorf("acquire drain lock: %w", err)
	}
	if !acquired {
		return DrainResult{Halted: true, Reason: ReasonDrainInProgress}, nil
	}
	defer release()

	res, err := drainAddonPass(ctx, target)
	if err != nil {
		return DrainResult{}, err
	}
	// The single-target entry prunes too. Retention is global work that any
	// drain may do, and an operator who only ever resumes one target would
	// otherwise never prune anything.
	pruneAfterDrain(ctx)
	return res, nil
}

// drainAddonPass is one add-on target's leg. Caller holds the drain lock.
func drainAddonPass(ctx context.Context, target string) (DrainResult, error) {
	// One probe, before any row is claimed, exactly as the Zitadel passes do.
	// A batch dispatched into an outage spends one retry per row to learn what
	// a single call establishes — and an exhausted budget is terminal, so the
	// rows an operator approved would be failed by the target being switched
	// off rather than left queued for it coming back.
	if why := HaltWhy(target); why != nil {
		return unanswered(ctx, target, why.Reason), nil
	}

	rows, err := claimPending(ctx, target, claimBatch)
	if err != nil {
		return DrainResult{}, fmt.Errorf("claim pending: %w", err)
	}

	var res DrainResult
	if waiting, err := awaitingDispatch(ctx, target); err != nil {
		log.Printf("[ADDON-DRAIN] could not list targets awaiting dispatch: %v (non-fatal)", err)
	} else {
		res.Awaiting = waiting
	}

	for _, row := range rows {
		if halt := res.dispatchEntitlement(ctx, row); halt {
			return res, nil
		}
	}
	return res, nil
}

// HaltWhy is why an add-on pass on target would halt before claiming
// anything, its wait kept: nil when it would not. The one computation
// (haltWhy), asked by drainAddonPass, SendAddonRow, the revocations pass
// and Try again before its pick (services.TryAgain).
func HaltWhy(target string) *addons.Why { return haltWhy(addonState(target)) }

// errNotSent is a one-row pass that sent nothing and could say why to no one:
// Syndra's own write or read failed before the apply (design-version-check
// §12.4 step 3). The row stays claimable, as the pass leaves it.
var errNotSent = errors.New("nothing was sent: Syndra could not prepare the row")

// ReasonRowSettled is a one-row pass whose row was no longer there to send:
// superseded by a newer plan (terminateSuperseded), settled outside the drain
// lock, or its target no longer active. No other send can be running, since
// the caller holds the drain lock, so it is never drain_in_progress.
const ReasonRowSettled = "row_settled"

// SendAddonRow is Try again's one-row pass (design-version-check §12.4 step
// 3): the row with that id on target, claimed and sent alone, never a batch.
// Every halt the pass applies still applies (HaltWhy). A version hold is no
// halt of Syndra's pass: the add-on holds each change that needs a held
// function (§14), and the armed trial is the one it lets through. The
// caller holds the drain lock (services.TryAgain), as for drainAddonPass.
//
// Sent or not is explicit: Unsent is set, with the reason the page words,
// whenever no apply went out (a halt, a row no longer claimable
// (ReasonRowSettled), a reply that sent nothing, a re-read that stopped it);
// Answer is the apply's answer otherwise. Neither, the row was settled
// before the send (refused by its plan, or citing nothing): an ending, not a
// fault. A Syndra fault before the send is errNotSent.
func SendAddonRow(ctx context.Context, target, id string) (DrainResult, error) {
	if why := HaltWhy(target); why != nil {
		return DrainResult{Halted: true, Reason: why.Reason, Unsent: why}, nil
	}
	row, found, err := claimOne(ctx, target, id)
	if err != nil {
		return DrainResult{}, fmt.Errorf("claim propagation %s: %w", id, err)
	}
	if !found {
		// Settled since the pick: nothing went out.
		return DrainResult{Unsent: &addons.Why{Reason: ReasonRowSettled}}, nil
	}
	var res DrainResult
	res.dispatchEntitlement(ctx, *row)
	if res.Answer == nil && res.Unsent == nil && res.Errored > 0 {
		return res, fmt.Errorf("propagation %s: %w", id, errNotSent)
	}
	return res, nil
}

// dispatchEntitlement sends one row and records what came back.
func (res *DrainResult) dispatchEntitlement(ctx context.Context, row models.PendingPropagation) (halt bool) {
	if row.OpType != "apply" {
		// The claim is target-scoped, not shape-scoped, so a Zitadel-shaped row
		// on an add-on target would arrive here. Failed terminally rather than
		// requeued: it names a project and roles this dispatcher cannot send,
		// and no number of retries changes that.
		if err := markFailed(ctx, row.ID, fmt.Sprintf("op_type %q is not an entitlement apply", row.OpType)); err != nil {
			res.settleFailure(row.ID, "mark failed", err)
		} else {
			res.Failed++
		}
		return false
	}

	// Its calls start now, whatever the claim stamped for the whole batch: the
	// drift sweep reads started_at as when this row's calls began
	// (db.AppliesInFlightSince), and a row sent minutes after its batch was
	// claimed must not fall outside that window while it can still land. Not
	// stamped, not sent: it stays in flight and the next pass claims it again.
	if err := markSending(ctx, row.ID); err != nil {
		res.settleFailure(row.ID, "mark sending", err)
		return false
	}

	intent, err := readIntent(ctx, row.ID)
	if err != nil {
		if !errors.Is(err, db.ErrNoApprovedIntent) {
			// The read failed, not the citation. A connection blip must not
			// permanently fail an approved entitlement change — `failed` has no
			// way back — so the row stays claimable and this pass records why.
			res.persistErr(row.ID, "read intent", err)
			return false
		}
		// A row with no approved snapshot must not be dispatched. Dispatching
		// an empty desired state would converge the subject to nothing, which
		// is the most destructive possible reading of a missing citation.
		if markErr := markFailed(ctx, row.ID, "this row cites no approved desired state"); markErr != nil {
			res.settleFailure(row.ID, "mark failed", markErr)
			return false
		}
		log.Printf("[ADDON-DRAIN] outbox=%s has no approved intent: %v", row.ID, err)
		res.Failed++
		return false
	}

	// The two ways a citation can be present and still say nothing. `Desired`
	// returns nil for an absent or unparseable snapshot precisely so this
	// decision is made here — and the decision is to refuse, because nil sent
	// as a desired state is zero managed fields, which the add-on answers with
	// `no_change` and this drain would record as converged. An approval that
	// did nothing, marked applied.
	//
	// A missing fingerprint is the same shape of nothing: the add-on's check
	// against live state has nothing to compare, and "the diff you approved is
	// the diff that lands" stops being a property of the system.
	switch {
	case intent.Desired() == nil:
		if markErr := markFailed(ctx, row.ID, "the approved desired state could not be read"); markErr != nil {
			res.settleFailure(row.ID, "mark failed", markErr)
			return false
		}
		res.Failed++
		return false
	case intent.Fingerprint == "":
		if markErr := markFailed(ctx, row.ID, "the cited plan subject carries no fingerprint to verify against"); markErr != nil {
			res.settleFailure(row.ID, "mark failed", markErr)
			return false
		}
		res.Failed++
		return false
	}

	fingerprint, halt := res.fingerprintFor(ctx, row, intent)
	if halt {
		return false
	}

	resp := applyEntitlement(ctx, addons.ApplyRequest{
		Target:  intent.Target,
		Subject: intent.SubjectID,
		// The identity a username is derived from, and only for a subject with
		// no account yet — an existing binding is authoritative and a later
		// email change must never rename an account. Resolved here rather than
		// recorded on the plan: the plan store deliberately holds no name or
		// email, and the directory is where identity lives.
		Email:       subjectEmail(ctx, intent.SubjectID),
		Fingerprint: fingerprint,
		PlanID:      intent.PlanID,
		// Who decided this, carried through to the add-on's mutation log. That
		// log promises who did what to whom, and the add-on knows only the whom.
		Actor: row.InitiatedBy,
		// The outbox row's id is the deduplication token. Reusing it rather
		// than minting one is what makes a re-drive safe: the add-on returns
		// the original outcome instead of converging twice, and the row that
		// authorised the work is the row that names it.
		CallID:  row.ID,
		Desired: intent.Desired(),
	})
	res.Answer = &resp
	busy := resp.Outcome == addons.OutcomeUnreached && resp.Why.Reason == addons.ReasonBusy
	run := noteBusy(intent.Target, busy, unsentDelay(resp.Why.RetryAfter))

	switch {
	case resp.Outcome == addons.OutcomeSucceeded:
		// Recorded before the row is settled, and non-fatal: the binding is the
		// backend's mirror of a decision the add-on already made and persisted,
		// so failing to copy it does not un-apply anything. It is never a
		// conflict either: the add-on's answer is the authority, so the mirror
		// follows it and clears another subject's stale row on the same account
		// (db.RecordTargetBinding). Two live claims on one account are the
		// add-on's to report (/subjects claimed_twice), and it refuses them.
		recordBinding(ctx, intent, resp, row.InitiatedBy)
		recordMergeBase(ctx, intent, resp)
		if err := markApplied(ctx, row.ID); err != nil {
			res.settleFailure(row.ID, "apply", err)
			return false
		}
		// A revocation's revocation.landed line is written by markApplied, in
		// the same statement (db.MarkPropagationApplied).
		res.Applied++

	case resp.LifecycleRefusal:
		// A deliberate maintenance window. Accounted as queued, never failed:
		// treating it as terminal would convert every pending change into a
		// failed row during exactly the window an operator is least able to
		// notice.
		//
		// DEFERRED rather than requeued, so it spends no retry. Nothing was
		// attempted — the add-on declined before doing anything — and a window
		// long enough to be worth having would otherwise exhaust the budget of
		// every queued row and halt the drain on rows that were never sent.
		res.deferUnsent(ctx, row, systemName(ctx, row.Target)+" is not taking changes right now", resp.Why, nil)

	case resp.Outcome == addons.OutcomeRejected:
		// The add-on validated the call and refused; it did not act. Terminal,
		// because retrying a deterministic refusal changes nothing.
		// A stale plan is not the target refusing the change: the subject moved
		// since the approval, and a fresh plan may well be accepted, so it holds
		// nobody's next withdrawal (db.WaitReasonPlanStale). A binding conflict
		// is a standing decision for an operator, not only this row's reason:
		// the same finding the sweep raises, now, and the row's own wait reason
		// (db.WaitReasonBindingConflict) is what sends every page that lists it
		// to Waiting on you. Any other refusal a retry would repeat holds the
		// person's next withdrawal (db.WaitReasonTargetRefused).
		settle := markTargetRefused
		switch {
		case resp.Code == addons.CodePlanStale:
			settle = markPlanStale
		case raiseConflict(ctx, intent.Target, intent.SubjectID, resp.Conflict):
			settle = markBindingConflict
		}
		if err := settle(ctx, row.ID, refusalReason(resp, intent.WithdrawsOnly)); err != nil {
			res.settleFailure(row.ID, "mark failed", err)
			return false
		}
		res.Failed++

	case busy:
		// Not an outage and not a failure: the add-on's queue or its app was
		// busy and nothing went out, so no attempt is spent (design §13.1). A
		// target busy without a break for longer than busyHaltAfter halts the
		// pass, as the maintenance switch does: one row asks each pass, and its
		// first other answer clears it.
		why := unreachedWhy(systemName(ctx, row.Target), row, resp)
		halt := run.halted()
		if halt {
			why = busyHaltWhy(systemName(ctx, row.Target), run.since, row)
		}
		res.deferUnsent(ctx, row, why, resp.Why, nil)
		if halt {
			res.Halted, res.Reason, res.BusySince = true, addons.ReasonBusy, &run.since
		}
		return halt

	case resp.Outcome == addons.OutcomeUnreached && (resp.Why.Unreachable() || resp.Code == addons.CodeTargetVersionUnsupported):
		// Nothing went out because a side was down (design §13.4), or because
		// the add-on is behind its app and held it (design-version-check §7):
		// no attempt is spent, so neither makes a row "out of retries". The
		// code, not addon_outdated, so a shape refusal still spends one. A
		// hold records the functions this change needs (held_by, §14); an
		// outage records none.
		system := systemName(ctx, row.Target)
		why := unreachedWhy(system, row, resp)
		if resp.Code == addons.CodeTargetVersionUnsupported {
			why = versionHeldWhy(system, row, resp.HeldBy, resp.HeldVerdict, resp.HeldStopped, addonState(row.Target).VersionCheck)
		}
		res.deferUnsent(ctx, row, why, resp.Why, resp.HeldBy)

	case resp.Outcome == addons.OutcomeUnreached:
		// Nothing went out, whatever the write below records.
		res.Unsent = &resp.Why
		if row.Attempts >= maxRetries {
			// Terminal, and the pass continues — the same rule the Zitadel
			// drain follows, and for the same reason: a row left non-terminal
			// at the head of the queue is one every later pass re-claims and
			// halts on, which stops everything behind it without saying so.
			reason := fmt.Sprintf("out of retries after %d attempts: %s", row.Attempts, unreachedWhy(systemName(ctx, row.Target), row, resp))
			if err := markFailed(ctx, row.ID, reason); err != nil {
				res.settleFailure(row.ID, "mark failed", err)
				return false
			}
			res.Failed++
			res.Exhausted++
			return false
		}
		if _, err := requeue(ctx, row.ID, unreachedWhy(systemName(ctx, row.Target), row, resp)); err != nil {
			res.settleFailure(row.ID, "requeue", err)
			return false
		}
		res.Requeued++

	default:
		// Indeterminate: sent, answer lost, may have applied. Neither success
		// nor failure, so it is left non-terminal and counted as errored — the
		// honest state, and the one the unresolved surface is built to show.
		//
		// Left CLAIMABLE, deliberately, and this is where an entitlement apply
		// parts company with a one-shot operation. An operation carries a secret
		// and cannot be re-sent, so an indeterminate one waits for a human. An
		// apply carries level-triggered desired state under a stable call id:
		// re-driving it either learns the original outcome from the add-on's
		// dedup or converges to the same state. The next pass is the resolution
		// path, not a duplicated mutation.
		res.persistErr(row.ID, "dispatch", errIndeterminate)
	}
	return false
}

// deferUnsent is the one path for a send where nothing went out: pending
// again with no attempt spent, due after the add-on's Retry-After or the
// monitor's next probe, whichever is later, so the background drain sends it
// by itself (design §13.4: "Syndra sends it later by itself").
//
// w is the reply's why: its Retry-After, and what the pass reports (Unsent).
func (res *DrainResult) deferUnsent(ctx context.Context, row models.PendingPropagation, why string, w addons.Why, heldBy []string) {
	res.Unsent = &w // nothing went out, whether or not the write below lands
	if err := deferRow(ctx, row.ID, why, unsentDelay(w.RetryAfter), heldBy); err != nil {
		res.settleFailure(row.ID, "defer", err)
		return
	}
	res.Requeued++
	res.Deferred++
	if len(heldBy) > 0 {
		res.Held++
	}
}

// unsentDelay is how long a send where nothing went out waits: the add-on's
// Retry-After (at most an hour, addons maxRetryAfter) or the monitor's next
// probe, whichever is later.
func unsentDelay(retryAfter int) time.Duration {
	return max(time.Duration(retryAfter)*time.Second, addons.ProbeInterval())
}

// busyHaltAfter is how long a target may answer busy without a break before
// its pass halts (busy).
const busyHaltAfter = 30 * time.Minute

// busyGap is the longest quiet after a busy answer that still counts as one
// run: the row comes due its deferral (unsentDelay) after the answer, and the
// background drain asks it at its first tick past that, so the next answer is
// at most a tick plus the deferral away, a little late by however long the
// calls take. Twice that is the slack. With the drain off it is twice the
// deferral. A longer quiet means nobody asked: the row was settled elsewhere
// or the queue emptied.
func busyGap(after time.Duration) time.Duration { return 2 * (DrainEvery() + after) }

// busyRun is one target's unbroken run of TARGET_BUSY answers: when it began,
// its latest answer, and when it ends unless another busy answer comes
// (busyGap past the latest).
type busyRun struct{ since, last, due time.Time }

// halted is whether the run's latest answer came past busyHaltAfter: the one
// rule DrainAddon halts by and BusyHalted reports, read from the answer's
// time, never a later clock.
func (r busyRun) halted() bool { return r.last.Sub(r.since) > busyHaltAfter }

// busySince holds each target's busy run, until its next other answer or its
// due time passes.
//
// ponytail: in memory, so a restart starts the half hour again; that only
// delays the halt. A column if the halt must survive restarts. Targets are
// removed only by configuration at startup (addons.Init), so a restart also
// clears a removed target's entry; the map holds at most one per target.
var busySince = struct {
	sync.Mutex
	at map[string]busyRun
}{at: map[string]busyRun{}}

// noteBusy records one answer from target, its row deferred by after, and
// returns its unbroken run of busy answers (zero when this answer was not
// busy).
func noteBusy(target string, busy bool, after time.Duration) busyRun {
	busySince.Lock()
	defer busySince.Unlock()
	if !busy {
		delete(busySince.at, target)
		return busyRun{}
	}
	now := busyClock()
	run, ok := busySince.at[target]
	if !ok || now.After(run.due) {
		run.since = now
	}
	run.last, run.due = now, now.Add(busyGap(after))
	busySince.at[target] = run
	return run
}

// BusyHalted is when target began answering busy, once its pass has halted:
// the run's latest answer came past busyHaltAfter, the moment DrainAddon
// halts, and the run is still going (not past its due time); nil otherwise.
// The target page says it. A run merely old by the clock has not halted: with
// a long Retry-After its next answer may be an hour away.
func BusyHalted(target string) *time.Time {
	busySince.Lock()
	defer busySince.Unlock()
	run, ok := busySince.at[target]
	now := busyClock()
	if !ok || now.After(run.due) || !run.halted() {
		return nil
	}
	return &run.since
}

// Waiting is what target's version hold keeps waiting, from the add-on's own
// refusals recorded on the rows (held_by, design-version-check §14): how many
// people's removals it held, and per function the report holds (a verdict
// not unchanged, or its own record: the add-on stopped it, §12.2), how many
// unresolved changes it held naming that function; the removals only of rows
// held naming one of those (all, under a report naming none). Nothing, and no
// read, unless the report halts (VersionCheck.Halts): a row held before the
// add-on was updated, or before Try again cleared its record, is not waiting
// on it, only not yet asked again. A name the report does not hold is not
// counted; nor is any zero.
//
// The removals also take the accounts a narrowed record stands for, whatever
// the report's state (narrowed records alone never halt it): their rows end
// at the plan's blocked, so their removals wait on no function
// (design-version-check §12.4).
func Waiting(ctx context.Context, target string, report addons.VersionCheck) (removals int, byFunction map[string]int, err error) {
	narrowed := narrowedSubjects(report)
	halts := report.Halts()
	if !halts && narrowed == nil {
		return 0, nil, nil
	}
	held, all := heldFunctions(report, halts)
	if removals, err = countRemovals(ctx, target, all, held, narrowed); err != nil {
		return 0, nil, err
	}
	if !halts {
		return removals, nil, nil
	}
	counts, err := countByFunction(ctx, target)
	if err != nil {
		return 0, nil, err
	}
	for _, name := range held {
		if n := counts[name]; n > 0 {
			if byFunction == nil {
				byFunction = map[string]int{}
			}
			byFunction[name] = n
		}
	}
	return removals, byFunction, nil
}

// busyHaltWhy is a row's last_error once its target has been busy past
// busyHaltAfter, the time in the deployment's zone.
func busyHaltWhy(system string, since time.Time, row models.PendingPropagation) string {
	return system + " has been busy since " + since.In(clock.Loc).Format("15:04 on 2 Jan 2006") +
		"; nothing was sent. " + busyNext(system, row)
}

var errIndeterminate = errors.New("the call was sent and the answer was lost; whether it applied is unknown")

// settleFailure records a state write that did not land, distinguishing a row
// somebody else terminated from one this drain simply could not settle.
func (res *DrainResult) settleFailure(id, step string, err error) {
	if !res.abandoned(id, step, err) {
		res.persistErr(id, step, err)
	}
}

// unreachedWhy is why an unreached row waits, in words true of its code and in the copy
// guide's voice: the system by its name (system, addons.SystemNameOf), never "the target".
// TARGET_CHANGED is unreached like TARGET_UNREACHABLE (addons.classifyStatus, one path); only
// the reason differs. It lands in last_error, which the pages show. A version hold
// (TARGET_VERSION_UNSUPPORTED) has its own sentence, versionHeldWhy.
func unreachedWhy(system string, row models.PendingPropagation, resp addons.ApplyResponse) string {
	if resp.Why.Reason == addons.ReasonBusy {
		// The add-on's queue or its app was busy: reached, not down, nothing sent.
		return system + " was busy; nothing was sent. " + busyNext(system, row)
	}
	if resp.Code == addons.CodeTargetChanged {
		// The add-on read the target and it changed underneath: reached, and still nothing sent.
		return system + " changed while Syndra was reading it"
	}
	return system + " could not be reached"
}

// versionHeldWhy is a held row's sentence (its last_error), by what holds it:
// held, the functions the add-on named, read against report, the add-on's
// version report as Syndra last kept it. A function the add-on stopped (its
// own record stands, §12.2) asks for the account to be checked and Try
// again; one whose schema changed, one the report does not list as stopped,
// or a hold naming none (the whole-version gate), for the add-on to be
// updated. A row needing both asks for both, the update first: Try again
// tests nothing through a function the add-on still holds for its schema.
// Either way Syndra sends it again by itself once the hold is gone, or the
// operator does (sendsAgain). verdict and stopFlag are the refusal's own
// (holdNeeds): "" and false when none came with it.
func versionHeldWhy(system string, row models.PendingPropagation, held []string, verdict string, stopFlag bool, report addons.VersionCheck) string {
	then := sendsAgain(row, "Then press Send on Pending changes.")
	stopped, update := holdNeeds(report, held, verdict, stopFlag)
	switch {
	case stopped && update:
		return system + " changed something this needs, and Syndra's add-on stopped a function after " + system +
			" accepted a change twice and didn't make it; nothing was sent. Check the account in " + system +
			". Update the add-on, then press Try again on the system's page. " + then
	case stopped:
		return "Syndra's add-on stopped a function this needs after " + system + " accepted a change twice and didn't make it; nothing was sent. Check the account in " +
			system + ", then press Try again on the system's page. " + then
	}
	return system + " changed something this needs; nothing was sent. Update the add-on. " + then
}

// holdNeeds is what a hold on the functions held asks for, read against
// report: stopped, some held function the add-on stopped (its own record
// stands, §12.2), so Try again; update, some held function changed, missing
// or not listed as stopped, or a hold naming none (the whole-version gate),
// so an update. The one reading of it: a held row's sentence
// (versionHeldWhy) and a removal not yet sent (RemovalNeeds) say the same.
//
// verdict and stopFlag are a TARGET_VERSION_UNSUPPORTED refusal's
// details.verdict and details.stopped, newer than report, which may predate
// a stop the add-on stored since its last poll. stopped is stopFlag, else
// report's own record; an absent flag is no stop, since the add-on also
// refuses unchanged when a reply fails its strict decode (§12). A refusal
// asks for an update when its verdict is changed or missing (the schema's
// alone, §12.2), or when it is no stop. "" (no refusal, or none said) leaves
// report the only reading.
func holdNeeds(report addons.VersionCheck, held []string, verdict string, stopFlag bool) (stopped, update bool) {
	update = len(held) == 0
	for _, name := range held {
		f := functionOf(report, name)
		stopped = stopped || f.OwnRecord()
		update = update || !f.OwnRecord() || f.Verdict != addons.VerdictUnchanged
	}
	if verdict == "" {
		return stopped, update
	}
	stopped = stopped || stopFlag
	return stopped, verdict != addons.VerdictUnchanged || !stopped
}

// RemovalNeeds is what subject's removal, not yet sent, waits on, read
// against report: holdNeeds for every function the report holds
// (heldFunctions), and stopped too when a narrowed record names subject.
// certain is that narrowed record: the add-on stopped a function for this
// very account, so its row ends at the plan's blocked until Try again
// (§12.4). Otherwise a stop is function-wide and only may hold this removal:
// Syndra cannot know before sending which functions it uses (§14). A
// narrowed record for anyone else holds nothing of subject's. None when the
// report does not halt (VersionCheck.Halts) and names no narrowed subject.
//
// ponytail: every held function counts, since a removal not yet sent has no
// held_by and Syndra forecasts no change's functions (§14, "nothing
// forecast"); exact per removal only once the add-on names them.
func RemovalNeeds(report addons.VersionCheck, subject string) (certain, stopped, update bool) {
	if report.Halts() {
		held, _ := heldFunctions(report, true)
		stopped, update = holdNeeds(report, held, "", false)
	}
	certain = slices.Contains(narrowedSubjects(report), subject)
	return certain, stopped || certain, update
}

// heldFunctions is what report holds, given halts (VersionCheck.Halts, read
// once by the caller): all, under the whole-version gate's report, which
// halts naming no function; otherwise held, the functions it names held
// (VersionFunction.Held). Neither when it does not halt. The one reading for
// Waiting and RemovalNeeds.
func heldFunctions(report addons.VersionCheck, halts bool) (held []string, all bool) {
	if !halts {
		return nil, false
	}
	if len(report.Functions) == 0 {
		return nil, true
	}
	for _, f := range report.Functions {
		if f.Held() {
			held = append(held, f.Name)
		}
	}
	return held, false
}

// narrowedSubjects is every account a narrowed record of report stands for:
// the add-on stopped a function for that account only (§12.2).
func narrowedSubjects(report addons.VersionCheck) []string {
	var out []string
	for _, f := range report.Functions {
		for _, r := range f.Observed {
			if r.Narrowed {
				out = append(out, r.Subject)
			}
		}
	}
	return out
}

// functionOf is the report's entry for name; zero when it lists none.
func functionOf(report addons.VersionCheck, name string) addons.VersionFunction {
	for _, f := range report.Functions {
		if f.Name == name {
			return f
		}
	}
	return addons.VersionFunction{}
}

// refusalReason is the add-on's own answer, never its response body.
//
// The body is whatever the least trusted component chose to send back, and this
// string lands in `last_error`, which an operator reads and a surface renders
// after "{system} refused it:". So it is the add-on's words as written: what
// happened (detail) and what to do next (consequence), the next step a blocked
// apply carries (apply_response.json), never lost.
func refusalReason(resp addons.ApplyResponse, withdraws bool) string {
	if resp.Code == addons.CodePlanStale {
		// The one refusal nobody has to fix or repeat: the person's desired
		// state still says the change, so the drift sweep's next pass queues it
		// again (a fast-forward, merge.Convergeable) unless the target changed
		// the same field, which it raises as a finding. A withdrawal it queues
		// sends on its own (db.sendsOnItsOwn); anything else waits in Pending
		// changes. Plain words, no code (the row's wait_reason,
		// db.WaitReasonPlanStale, is what a page switches on), and no system
		// name, so a renamed system cannot make it wrong.
		if withdraws {
			return planStaleWithdrawal
		}
		return planStaleChange
	}
	if words := addonWords(resp.Detail, resp.Consequence); words != "" {
		return words
	}
	// No words: stored as none (never the HTTP status, copy guide §8). The row's
	// wait_reason says it was the system's refusal; the page words the absence.
	return ""
}

// A PLAN_STALE row's last_error (copy guide §16): a withdrawal's, and any
// other change's.
const (
	planStaleWithdrawal = "Their account changed after this change was approved, so it was not sent. " +
		"Syndra sends it again on its own after its next check, or asks you under Waiting on you if the change there touched the same thing."
	planStaleChange = "Their account changed after this change was approved, so it was not sent. " +
		"Syndra's next check puts it back in Pending changes, or asks you under Waiting on you if the change there touched the same thing."
)

// addonWords is an add-on's refusal as it said it: what happened, then what to
// do next, each shown as written.
func addonWords(detail, next string) string {
	return strings.TrimSpace(detail + " " + next)
}

// raiseConflict records an add-on's binding conflict from a blocked apply or
// plan as the standing finding the drift sweep raises from /subjects: the same
// outcome, the same (target, subject, "") slot, the same report as theirs
// (merge.Conflicted), so the operator sees it under Waiting on you now rather
// than at the next sweep, and the sweep then refreshes this one row rather than
// adding a second. Nil is no conflict. Non-fatal: the row still settles with the
// add-on's words, and the next sweep raises it again.
//
// It reports whether the conflict is a binding's, which is what makes the row a
// binding conflict (db.WaitReasonBindingConflict) rather than a plain refusal.
func raiseConflict(ctx context.Context, target, subject string, conflict *addons.BindingConflict) bool {
	if conflict == nil || !bindingsConflict(ctx, target, subject, conflict) {
		return false
	}
	report, err := json.Marshal(addons.SubjectConflict{Subject: subject, BindingConflict: *conflict})
	if err != nil {
		log.Printf("[ADDON-DRAIN] the conflict for %s on %s could not be encoded: %v (the next sweep raises it)", subject, target, err)
		return true
	}
	for _, f := range merge.Conflicted(subject, report).Findings() {
		if err := saveMergeFinding(ctx, db.MergeFinding{
			Target: target, SubjectID: f.SubjectID, Field: f.Field, Outcome: string(f.Outcome), Theirs: f.Theirs,
		}); err != nil {
			log.Printf("[ADDON-DRAIN] the conflict for %s on %s could not be recorded: %v (the next sweep raises it)",
				subject, target, err)
		}
	}
	return true
}

// bindingsConflict says whether a conflict is a recorded binding's, rather than
// a create's (the name a new account would be made under is taken). Only a
// binding's is in /subjects' conflicts, so only it is a finding: a create's
// would never be listed, and `unbound` would release nothing. That refusal
// keeps its own path: the refused row and the add-on's words.
//
// The contract says which (common/binding_conflict.json): number_held is a
// recorded number, ambiguous the key a binding is looked up by, claimed_twice
// two bindings on one account, so each is a binding's whatever the mirror
// holds (the mirror may already have cleared the row, db.RecordTargetBinding,
// when another person's account took the number). Only name_held is also a
// create's, and for it the mirror answers; a subject it lacks, or cannot be
// read for, the next sweep raises from /subjects if it is a binding's.
func bindingsConflict(ctx context.Context, target, subject string, c *addons.BindingConflict) bool {
	if c.Reason != addons.ConflictNameHeld {
		return true
	}
	_, bound, err := getBinding(ctx, target, subject)
	if err != nil {
		log.Printf("[ADDON-DRAIN] could not read %s's binding on %s; the next sweep raises its conflict: %v",
			subject, target, err)
	}
	return err == nil && bound
}

// fingerprintFor decides what this row verifies against.
//
// An operator-approved row carries the fingerprint of the state the operator
// reviewed, and the add-on refuses if the subject moved since. That is the whole
// guarantee: the diff you approved is the diff that lands.
//
// A system-initiated row has no such review behind it. Its "plan" was minted by
// a cascade at the moment a role changed, and the target may legitimately have
// moved between then and the drain — which is not an operator's mistake and not
// a diff anybody agreed to. Carrying the trigger-time fingerprint would make an
// ordinary access change fail terminally because somebody edited an account on
// the NAS in the meantime, and a member's account creation would stall until a
// human noticed. So it re-reads and converges against what is there now.
//
// The re-read is a `/plan` for one subject: the same call the rehearsal makes,
// so the fingerprint is produced by the same code that verifies it. A value the
// two sides computed differently verifies nothing.
func (res *DrainResult) fingerprintFor(ctx context.Context, row models.PendingPropagation, intent db.EntitlementIntent) (string, bool) {
	if intent.Surface != db.SystemConvergenceSurface {
		return intent.Fingerprint, false
	}

	answer := planOne(ctx, intent.Target, []addons.PlanSubject{{
		Subject: intent.SubjectID,
		Email:   subjectEmail(ctx, intent.SubjectID),
		Desired: intent.Desired(),
	}})
	// No fresh fingerprint, and no licence to send the stale one: the apply
	// would be verified against a moment nobody chose. A 200 is not the same
	// as a usable answer, either. The add-on answers from its mirror when the
	// target is unreachable and says so in `current`; it caps a large read and
	// says so in `truncated`. A fingerprint from either describes something
	// other than the target's live state, and dispatching against it converges
	// a subject onto a set computed from a read that could not see them.
	// A plan Read refuses as unchecked is read through a function the add-on's
	// app changed: not the mirror, and named apart from it, whatever `current`
	// says (9g); Read is the one judge of a plan, as the drift sweep asks it.
	// It is a version hold, as an apply's: held by the functions the plan
	// named (stale.functions), waiting the add-on's retry_after
	// (stale.retry_after), as an apply hold its Retry-After, since each ask
	// sooner is a full read of the target for the same answer. A /plan the
	// add-on refused for the same cause (503 TARGET_VERSION_UNSUPPORTED, read
	// by its code) is the same hold, by the functions the refusal names
	// (HeldBy), none when it names none.
	//
	// Any other plan that was not answered says why as an apply's outage or
	// busy app does (unreachedWhy, one rule). A refusal or a broken reply,
	// a wrong outcome count among them, has no sentence of Syndra's: errored
	// in flight by decision, and the next pass asks again.
	//
	// Each deferral is a send where nothing went out, so it goes through
	// deferUnsent: pending, no attempt spent, the hold's line set or cleared
	// (design-version-check §14).
	read, unread := answer.Read()
	system := systemName(ctx, row.Target)
	var why string
	var held []string
	w := read.Why() // the reason the page words when nothing goes out
	w.RetryAfter = read.RetryAfter
	switch {
	case read.Reason == addons.ReasonUnchecked:
		if answer.Stale != nil {
			held = answer.Stale.Functions
		}
		why = versionHeldWhy(system, row, held, "", false, addonState(row.Target).VersionCheck)
	case answer.Code == addons.CodeTargetVersionUnsupported:
		why, held = versionHeldWhy(system, row, answer.HeldBy, answer.HeldVerdict, answer.HeldStopped, addonState(row.Target).VersionCheck), answer.HeldBy
	case unread != nil:
		if answer.Outcome == addons.OutcomeIndeterminate || !(w.Unreachable() || w.Reason == addons.ReasonBusy) {
			res.Unsent = &w
			res.persistErr(intent.OutboxID, "re-read state", unread)
			return "", true
		}
		// The plan's reply carries no code an apply's sentence turns on: only
		// its why.
		why = unreachedWhy(system, row, addons.ApplyResponse{Why: w})
	case !answer.Current:
		// A kept copy: the add-on could not read its app live.
		why, w = system+" could not be reached", addons.Why{Reason: addons.ReasonAppUnreachable, Detail: w.Detail, RetryAfter: w.RetryAfter}
	case len(answer.Outcomes) != 1:
		res.Unsent = &addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseFault}
		res.persistErr(intent.OutboxID, "re-read state",
			fmt.Errorf("the re-read answered %d outcomes for one subject", len(answer.Outcomes)))
		return "", true
	case answer.Truncated:
		why = system + " could not be read in full, so nothing was sent."
		w = addons.Why{Reason: addons.ReasonReadRefused, Detail: system + " could not be read in full"}
	case answer.Outcomes[0].Effect == db.PlanEffectBlocked:
		// The plan itself says this subject cannot be applied — a name held by
		// an account nobody has bound, most often. Dispatching it anyway is the
		// one case where the apply might succeed and be wrong: it would write
		// into somebody else's account. Terminal, because no retry resolves a
		// conflict; an operator does.
		out := answer.Outcomes[0]
		settle := markTargetRefused
		if raiseConflict(ctx, intent.Target, intent.SubjectID, out.Conflict) {
			settle = markBindingConflict
		}
		if err := settle(ctx, intent.OutboxID, addonWords(out.Detail, out.Consequence)); err != nil {
			res.settleFailure(intent.OutboxID, "mark failed", err)
		} else {
			res.Failed++
		}
		return "", true
	}
	if why != "" {
		res.deferUnsent(ctx, row, why, w, held)
		return "", true
	}
	return answer.Outcomes[0].Fingerprint, false
}

// recordBinding copies what the add-on reported into the backend's own record.
//
// Downstream of the add-on's answer, never a guess: the apply resolves a subject
// to an account through the add-on's store, and this follows that decision. Two
// stores deciding it would be two answers to the one question where being wrong
// hands somebody else's home directory to a member.
//
// Non-fatal, and logged rather than returned. The convergence happened; refusing
// to record it as applied because a mirror write failed would leave the row
// claimable and re-drive a mutation that already landed.
func recordBinding(ctx context.Context, intent db.EntitlementIntent, resp addons.ApplyResponse, actor string) {
	if resp.Username == "" {
		// An outcome that reported no account name. Nothing to record, and
		// nothing wrong: a `no_change` on a subject the add-on could not name is
		// already an outcome the surface shows.
		return
	}
	binding := db.TargetBinding{
		Target: intent.Target, SubjectID: intent.SubjectID,
		Username: resp.Username, BoundBy: actor,
	}
	if resp.AccountID != "" {
		id := resp.AccountID
		binding.AccountID = &id
	}
	if err := saveBinding(ctx, binding); err != nil {
		log.Printf("[ADDON-DRAIN] converged %s on %s but could not record the binding: %v",
			intent.SubjectID, intent.Target, err)
	}
}

// recordMergeBase stores what the target reported after this write.
//
// The merge base is what lets the next reconciliation say WHO changed a value.
// Without it every difference is a two-way diff, which produces no conflict —
// only a winner, always Syndra, so a hand edit on the target is silently
// reverted.
//
// Two things it must never do, and both are refusals rather than conventions:
//
// It records nothing when the add-on reported no observation. `unverified`
// means the write landed and could not be read back, and `observed` is then
// absent by construction — recording anything for that subject would mean
// recording what Syndra ASKED for, which is the exact failure the base exists to
// prevent, arriving through the error path. The subject stays baseless, which
// the classifier already handles as "no cause can be determined".
//
// And it is non-fatal. The convergence happened; failing to write the base does
// not un-apply it, and settling the row as failed would re-drive a mutation that
// already landed. What a missing base costs is one pass of attribution, which
// the next successful apply restores.
func recordMergeBase(ctx context.Context, intent db.EntitlementIntent, resp addons.ApplyResponse) {
	if resp.Unverified || len(resp.Observed) == 0 {
		// Logged, because a target that never reports observations leaves every
		// subject baseless and every difference unattributable — a silent
		// degradation of the whole mechanism, visible nowhere else.
		log.Printf("[ADDON-DRAIN] %s on %s reported no observed state (unverified=%t); no merge base recorded",
			intent.SubjectID, intent.Target, resp.Unverified)
		return
	}
	if err := saveMergeBase(ctx, db.MergeBase{
		Target: intent.Target, SubjectID: intent.SubjectID, Base: resp.Observed,
		Partial: intent.WithdrawsOnly,
	}); err != nil {
		log.Printf("[ADDON-DRAIN] converged %s on %s and could not record its merge base: %v (non-fatal)",
			intent.SubjectID, intent.Target, err)
	}
}
