package propagation

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
	"syndra/internal/extcall"
	"syndra/internal/models"
)

// ReasonDrainInProgress is the one spelling of a pass that did nothing because
// another held the drain lock: every taker answers it, and the pages word it.
const ReasonDrainInProgress = "drain_in_progress"

// DrainResult summarizes one operator-triggered drain pass.
type DrainResult struct {
	Applied  int `json:"applied"`
	Failed   int `json:"failed"`
	Requeued int `json:"requeued"`
	// Deferred counts the requeued rows for which nothing went out (deferUnsent):
	// no try was spent, so their audit line says so instead of a try number.
	Deferred int `json:"-"`
	// Held counts the requeued rows the add-on held for its version check,
	// recorded with the functions it named (held_by, design-version-check
	// §14): the send summary says those wait for an add-on update, not for
	// the system to answer. A subset of Requeued.
	Held int `json:"held,omitempty"`
	// Abandoned counts rows that stopped being this drain's to settle while
	// their dispatch was out — today, because the target was deregistered
	// underneath them. Its own counter because it is neither of the others: the
	// call may well have reached the target, so it is not a failure, and
	// nothing confirmed it, so it is certainly not a success.
	Abandoned int `json:"abandoned"`
	// Awaiting names active targets holding unresolved rows this pass did not
	// dispatch, because a drain carries one target's dispatcher.
	Awaiting []string `json:"awaiting,omitempty"`
	// Errored counts rows whose Zitadel outcome was decided but whose state could
	// NOT be persisted (mark-applied/failed, requeue, or ledger reconcile failed).
	// Such a row is left non-terminal (in_flight) and is neither applied nor
	// failed for this pass — the next drain reclaims and re-drives it.
	Errored int `json:"errored"`
	// Exhausted counts rows this pass made terminal because their retry budget
	// ran out. A subset of Failed, reported apart from it because the reason
	// differs in what an operator does next: an ordinary failure names what the
	// target said, and this one says nobody will try again.
	Exhausted int    `json:"exhausted,omitempty"`
	Halted    bool   `json:"halted"`
	Reason    string `json:"reason,omitempty"`
	// Waiting is, on a pass that halted because its target did not answer,
	// how many of that target's own changes it left waiting. Zero (omitted)
	// when the count could not be read.
	Waiting int `json:"waiting,omitempty"`
	// Retry is where a change the caller just sent stands when the target
	// didn't take it: the next try and which try of how many. Set by
	// services.Deliver for the rows it sent; a pass over many rows leaves it
	// to each row (GetPendingPropagations).
	Retry *extcall.RetryState `json:"retry,omitempty"`
	// HaltedTarget names whose pass produced Reason. Its own field rather than a
	// prefix on Reason: the reason strings are matched by callers and read by
	// operators, and folding two facts into one string makes both harder to use.
	HaltedTarget string `json:"halted_target,omitempty"`
	// BusySince is, on a pass halted as busy, when its target began answering
	// busy without a break.
	BusySince *time.Time `json:"busy_since,omitempty"`
	// Passes reports what each target's own dispatcher did, because the summed
	// counters above cannot say WHICH target halted — and that is the whole of
	// what an operator does next. A drain that reported `halted: zitadel_offline`
	// while the NAS pass applied nine rows was telling them their change had not
	// gone through when it had.
	Passes []PassResult `json:"passes,omitempty"`
	// Refused names each row the target refused outright in this pass, with
	// the plain cause (RefusalCause). The counters say how many; this says
	// which, so services.Deliver can tell the act's own row from a rule's
	// (final verification N1: a refusal used to read as success).
	Refused map[string]string `json:"refused,omitempty"`
	// Answer is the add-on's answer to the last row this pass sent, and
	// Unsent why the last row went back with nothing sent: what Try again's
	// one-row pass (SendAddonRow) reads its ending from. Nil when neither.
	Answer *addons.ApplyResponse `json:"-"`
	Unsent *addons.Why           `json:"-"`
}

// zitadelStatus is the status zitadel.StatusError writes into its text
// ("zitadel api 403: ..."); the row's error is a string by the time it is
// classified here.
var zitadelStatus = regexp.MustCompile(`zitadel api (\d{3})`)

// RefusalCause is the plain cause of a refusal, from the error the drain
// recorded for it: one of db.Refusal*.
//
// ponytail: reads the status back out of StatusError's own text; carry the
// code beside errMsg from classifyDispatch if a second error shape appears.
func RefusalCause(errMsg string) string {
	m := zitadelStatus.FindStringSubmatch(errMsg)
	if m == nil {
		return db.RefusalOther
	}
	code, _ := strconv.Atoi(m[1])
	switch code {
	case 401, 403:
		return db.RefusalNotAllowed
	case 404, 410:
		return db.RefusalNotFound
	case 400, 412, 422:
		return db.RefusalInvalid
	default:
		return db.RefusalOther
	}
}

// refuse records that the target refused row id outright.
func (r *DrainResult) refuse(id, errMsg string) {
	if r.Refused == nil {
		r.Refused = map[string]string{}
	}
	r.Refused[id] = RefusalCause(errMsg)
}

// PassResult is one target's leg of a drain.
//
// A separate type rather than a nested DrainResult: a pass has no passes of its
// own, and a shape that allows one invites a reader to look for a second level
// that never exists.
type PassResult struct {
	Target    string `json:"target"`
	Applied   int    `json:"applied"`
	Failed    int    `json:"failed"`
	Requeued  int    `json:"requeued"`
	Abandoned int    `json:"abandoned"`
	Errored   int    `json:"errored"`
	Exhausted int    `json:"exhausted,omitempty"`
	Held      int    `json:"held,omitempty"`
	Halted    bool   `json:"halted"`
	Reason    string `json:"reason,omitempty"`
	Waiting   int    `json:"waiting,omitempty"`
	// BusySince as DrainResult's.
	BusySince *time.Time `json:"busy_since,omitempty"`
}

// merge folds one target's pass into the combined result.
//
// The combined `halted` is true when ANY pass halted, and the combined reason
// names that pass. Both are deliberately pessimistic: an operator who is told
// nothing halted must be able to believe it.
func (r *DrainResult) merge(target string, p DrainResult) {
	r.Applied += p.Applied
	r.Failed += p.Failed
	r.Requeued += p.Requeued
	r.Abandoned += p.Abandoned
	r.Errored += p.Errored
	r.Exhausted += p.Exhausted
	r.Held += p.Held
	r.Passes = append(r.Passes, PassResult{
		Target: target, Applied: p.Applied, Failed: p.Failed, Requeued: p.Requeued,
		Abandoned: p.Abandoned, Errored: p.Errored, Exhausted: p.Exhausted, Held: p.Held,
		Halted: p.Halted, Reason: p.Reason, Waiting: p.Waiting, BusySince: p.BusySince,
	})
	if p.Halted && !r.Halted {
		r.Halted, r.Reason, r.HaltedTarget, r.BusySince = true, p.Reason, target, p.BusySince
	}
	for id, cause := range p.Refused {
		if r.Refused == nil {
			r.Refused = map[string]string{}
		}
		r.Refused[id] = cause
	}
}

// persistErr records a row whose Zitadel outcome was decided but whose state
// could not be persisted. The row stays in_flight; the next drain reclaims it
// (ClaimPendingPropagations covers in_flight) and the idempotent already-exists
// check resolves it. Never counted as applied/failed/requeued — the summary must
// not claim success the database did not record.
func (r *DrainResult) persistErr(id, step string, err error) {
	r.Errored++
	log.Printf("[PROPAGATION] %s failed for row=%s: %v (left in_flight; next drain reclaims)", step, id, err)
}

const claimBatch = 100

// Drain processes pending outbox rows in created_at order, for EVERY
// registered target. Operator-triggered.
//
// One drain, several dispatchers. Zitadel's pass speaks the Management API and
// an add-on's speaks that add-on's contract, so the passes are separate code —
// but they are not separate operator actions. "Resume now" that resumed one
// target and silently left another's approved work queued is the defect this
// shape exists to prevent, and it was a real one: nothing called the add-on
// dispatcher at all, so an approved entitlement change queued forever with no
// error anywhere.
//
// The passes are independent in failure as well as in code. A Zitadel outage
// halts Zitadel's pass and no other — they are separate deployments with
// separate outages, and holding a reachable NAS's work behind an unreachable
// identity provider is the coupling the target column was introduced to remove.
//
// Within a pass: `applied` (synchronous 2xx, or idempotent 409) is terminal
// success — there is no webhook round-trip. A 4xx (non-429/408) fails its row
// without halting the pass; a transient error (5xx/timeout/429/408) requeues. A
// pass halts only when its target is unreachable up front, or a row exceeds the
// retry budget.
func Drain(ctx context.Context) (DrainResult, error) {
	// Serialize drains: a session-level advisory lock ensures only one drain runs
	// at a time, so the in_flight reclaim (ClaimPendingPropagations) can never
	// steal a row a concurrent drain is mid-dispatch on — only crash-orphaned
	// in_flight rows (whose drain session is gone) are ever reclaimed.
	//
	// Taken ONCE for all passes rather than per pass. Per pass, a second drain
	// could interleave between two targets and reclaim rows this one is holding.
	release, acquired, err := acquireDrainLock(ctx)
	if err != nil {
		return DrainResult{}, fmt.Errorf("acquire drain lock: %w", err)
	}
	if !acquired {
		return DrainResult{Halted: true, Reason: ReasonDrainInProgress}, nil
	}
	defer release()

	var res DrainResult
	zitadel, err := drainZitadelPass(ctx)
	if err != nil {
		return DrainResult{}, err
	}
	res.merge(db.TargetZitadel, zitadel)

	for _, target := range addonDrainTargets() {
		pass, err := drainAddonPass(ctx, target)
		if err != nil {
			// One target's failure must not abandon the rest: the remaining
			// passes are for other deployments, and returning here would leave
			// their approved work queued because a different NAS is broken.
			log.Printf("[ADDON-DRAIN] %s: %v", target, err)
			res.merge(target, DrainResult{Halted: true, Reason: "pass_error"})
			continue
		}
		res.merge(target, pass)
	}

	// Named after every pass has run, so it lists what is genuinely still
	// waiting rather than what this drain was about to pick up.
	if waiting, err := awaitingDispatch(ctx, ""); err != nil {
		log.Printf("[PROPAGATION] could not list targets awaiting dispatch: %v (non-fatal)", err)
	} else {
		res.Awaiting = waiting
	}

	pruneAfterDrain(ctx)
	return res, nil
}

// addonDrainTargets is the registered add-on targets, in a stable order.
//
// Sorted, because an operator reading two consecutive drains should not have to
// work out whether a reordered list means something changed.
func addonDrainTargets() []string {
	regs := registeredAddons()
	out := make([]string, 0, len(regs))
	for _, reg := range regs {
		if reg.Target == db.TargetZitadel {
			continue
		}
		out = append(out, reg.Target)
	}
	sort.Strings(out)
	return out
}

// drainZitadelPass is the Management API leg. Caller holds the drain lock.
func drainZitadelPass(ctx context.Context) (DrainResult, error) {
	if !zitadelReachable(ctx) {
		return unanswered(ctx, db.TargetZitadel, "zitadel_offline"), nil
	}
	rows, err := claimPending(ctx, db.TargetZitadel, claimBatch)
	if err != nil {
		return DrainResult{}, fmt.Errorf("claim pending: %w", err)
	}
	var res DrainResult
	for _, row := range rows {
		if halt := res.processRow(ctx, row); halt {
			return res, nil
		}
	}
	return res, nil
}

// unanswered is the pass for a target that did not answer the probe. A target
// with none of its own changes waiting was not skipped, there was nothing to
// send it, so its pass is empty rather than halted: a send that sent three
// changes to Zitadel once said "Not all sent. TrueNAS was skipped. Its changes
// are still waiting" with nothing of TrueNAS's queued (browser pass, 8 Nov).
// One with some says how many. A count that can't be read keeps the halt: an
// operator told nothing halted must be able to believe it.
func unanswered(ctx context.Context, target, reason string) DrainResult {
	n, err := countPendingFor(ctx, target)
	if err == nil && n == 0 {
		return DrainResult{}
	}
	return DrainResult{Halted: true, Reason: reason, Waiting: n}
}

// haltWhy is why an add-on pass does not send, nil when it may, first match
// wins: checking, as the last miss's class and cause (addon_unreachable
// before any probe, design §13.1); not answering, as the monitor's state, its
// wait kept; then the lifecycle switch, empty or active sends, draining, and
// any other word read_only. A version hold never halts a pass: the add-on
// holds each change that needs a held function, and every other is sent
// (design-version-check §14).
func haltWhy(st addons.HealthState) *addons.Why {
	switch {
	case st.State == addons.StateChecking && st.LastMiss != "":
		// The class the last probe saw, never one it did not.
		return &addons.Why{Reason: string(st.LastMiss), Cause: st.LastMissCause, RetryAfter: st.RetryAfter}
	case st.State == addons.StateChecking:
		return &addons.Why{Reason: addons.ReasonAddonUnreachable}
	case !st.Answering():
		return &addons.Why{Reason: string(st.State), Cause: st.Cause, RetryAfter: st.RetryAfter}
	case st.Lifecycle == "", st.Lifecycle == "active":
		return nil
	case st.Lifecycle == "draining":
		return &addons.Why{Reason: "draining"}
	}
	return &addons.Why{Reason: "read_only"}
}

// haltReason is haltWhy's reason, "" when the pass may send.
func haltReason(st addons.HealthState) string {
	if why := haltWhy(st); why != nil {
		return why.Reason
	}
	return ""
}

// pruneAfterDrain is the retention work, run once per drain rather than once
// per pass: it is global, and repeating it per target would do the same scan
// once for every registered add-on.
func pruneAfterDrain(ctx context.Context) {
	// Opportunistic retention prune (design §3.1). Non-fatal; canonical intent
	// lives in direct_role_grants, so a failed prune never loses real data.
	if n, err := pruneTerminal(ctx, retentionDays); err != nil {
		log.Printf("[PROPAGATION] retention prune failed: %v (non-fatal)", err)
	} else if n > 0 {
		log.Printf("[PROPAGATION] pruned %d terminal outbox rows older than %dd", n, retentionDays)
	}
	// And the approvals behind them. Plans accumulate one per rehearsal — an
	// operator may rehearse ten times and apply once — and until this existed
	// nothing removed any of them. Same retention, same non-fatal handling, and
	// deliberately after the outbox prune: a plan still cited by a queued row is
	// refused by the foreign key, and pruning the rows first is what makes the
	// spent ones prunable.
	if n, err := prunePlans(ctx, retentionDays); err != nil {
		log.Printf("[PROPAGATION] plan retention prune failed: %v (non-fatal)", err)
	} else if n > 0 {
		log.Printf("[PROPAGATION] pruned %d spent plans older than %dd", n, retentionDays)
	}
}

// DrainOne is the targeted counterpart to Drain: it processes ONLY the outbox row
// with the given id, not the global oldest-first batch. This is the inline "apply
// now" path (operator point grant with ?apply=true, access-request approval) —
// applying one mutation must never project unrelated mutations an operator left
// queued. It shares Drain's serialization (advisory lock), reachability
// pre-flight, and per-row processing; a row that is already terminal or gone is a
// no-op (found=false).
func DrainOne(ctx context.Context, outboxID string) (DrainResult, error) {
	release, acquired, err := acquireDrainLock(ctx)
	if err != nil {
		return DrainResult{}, fmt.Errorf("acquire drain lock: %w", err)
	}
	if !acquired {
		return DrainResult{Halted: true, Reason: ReasonDrainInProgress}, nil
	}
	defer release()

	if !zitadelReachable(ctx) {
		return DrainResult{Halted: true, Reason: "zitadel_offline"}, nil
	}
	row, found, err := claimOne(ctx, db.TargetZitadel, outboxID)
	if err != nil {
		return DrainResult{}, fmt.Errorf("claim propagation %s: %w", outboxID, err)
	}
	var res DrainResult
	if !found {
		// Already terminal, gone, on a deregistered target, or on a target this
		// drain cannot dispatch. Nothing was claimed, so nothing has to be put
		// back — which is the point of scoping the claim rather than claiming
		// first and releasing after. Only the last of those is worth saying.
		res.Awaiting = undispatchableTargets(ctx, outboxID)
		return res, nil
	}
	res.processRow(ctx, *row)
	return res, nil
}

// processRow processes one already-claimed (in_flight) row, updating res. It
// returns true when the drain must halt (retry budget exceeded). Shared by the
// batch Drain and the targeted DrainOne so both classify, apply, and record
// identically. A state-write failure is recorded via persistErr (never counted
// as success) and leaves the row in_flight for a later reclaim.
// abandoned reports whether the row stopped being this drain's to settle, and
// records it if so. A settle that finds no in-flight row is not a persistence
// failure to retry — the row reached a terminal state legitimately, under us —
// but it is not the outcome the drain was about to claim either.
func (res *DrainResult) abandoned(id, step string, err error) bool {
	if !errors.Is(err, db.ErrPropagationNotInFlight) {
		return false
	}
	log.Printf("[PROPAGATION] outbox=%s %s: the row was terminated while its dispatch was out; leaving it terminal", id, step)
	res.Abandoned++
	return true
}

// undispatchableTargets names the target of a row a claim declined because this
// drain does not dispatch it. Diagnostic only: a failure to explain must not
// become a failure to drain.
func undispatchableTargets(ctx context.Context, id string) []string {
	target, err := undispatchable(ctx, db.TargetZitadel, id)
	if err != nil {
		log.Printf("[PROPAGATION] could not identify the target of row=%s: %v (non-fatal)", id, err)
		return nil
	}
	if target == "" {
		return nil
	}
	return []string{target}
}

func (res *DrainResult) processRow(ctx context.Context, row models.PendingPropagation) (halt bool) {
	if exists, _ := alreadyExists(ctx, row); exists {
		// Already in the desired Zitadel state — but a revoke/replace still owes
		// the ledger a cleanup, so route through the same apply path.
		if err := applyRow(ctx, row); err != nil {
			if !res.abandoned(row.ID, "apply (short-circuit)", err) {
				res.persistErr(row.ID, "apply (short-circuit)", err)
			}
			return false
		}
		res.Applied++
		return false
	}
	class, errMsg := classifyDispatch(ctx, row)
	switch class {
	case ackApplied:
		if err := applyRow(ctx, row); err != nil {
			if !res.abandoned(row.ID, "apply", err) {
				res.persistErr(row.ID, "apply", err)
			}
			return false
		}
		res.Applied++
	case ackFailed:
		if err := markRefused(ctx, row.ID, errMsg, RefusalCause(errMsg)); err != nil {
			if !res.abandoned(row.ID, "mark failed", err) {
				res.persistErr(row.ID, "mark failed", err)
			}
			return false
		}
		res.Failed++
		res.refuse(row.ID, errMsg)
		refreshAfterRow(ctx, row, "failed")
	case ackTransient:
		if row.Attempts >= maxRetries {
			// The budget is spent. TERMINAL, and the pass continues.
			//
			// Halting without terminating was a poison pill. The row goes back
			// to pending, the claim orders it first, and every pass re-claims
			// it, requeues it and halts in the same place — so everything
			// behind it never drains, silently and for ever. In the operator
			// drain that is a visible stall; in the background revocation
			// runner it is retained access nobody is told about, which is the
			// one case §7 built the runner to prevent.
			//
			// Escalation (task 2.51) is where this row goes next. Until that
			// exists it is a failed row with a reason, which an operator can
			// see and re-enqueue — unlike a row that quietly blocks a queue.
			reason := fmt.Sprintf("out of retries after %d attempts: %s", row.Attempts, errMsg)
			if err := markFailed(ctx, row.ID, reason); err != nil {
				if !res.abandoned(row.ID, "mark failed", err) {
					res.persistErr(row.ID, "mark failed", err)
				}
				return false
			}
			res.Failed++
			res.Exhausted++
			refreshAfterRow(ctx, row, "ran out of retries")
			return false
		}
		if _, err := requeue(ctx, row.ID, errMsg); err != nil {
			// The requeue is the dangerous one: unguarded it would return an
			// abandoned row to `pending` on a deregistered target, recreating
			// the undrainable row the deregistration had just resolved.
			if !res.abandoned(row.ID, "requeue", err) {
				res.persistErr(row.ID, "requeue", err)
			}
			return false
		}
		res.Requeued++
	}
	return false
}

// applyRow finalizes a row that reached (or already sat in) the desired Zitadel
// state: it reconciles the intent ledger first, then marks the outbox row
// applied. Ordering matters — the ledger delete runs BEFORE the terminal
// markApplied, so if the delete fails the outbox row stays in_flight and the
// next drain reclaims it and retries, rather than being stranded terminal with a
// stale ledger. add is a ledger no-op; only revoke/replace prune rows.
// observedAfterWrite asks Zitadel whether the change this row made is visible.
//
// Reports only what was SEEN. Every uncertainty — a read that errored, an op
// type with nothing to look for — answers false, because "not confirmed" is the
// honest reading of "could not check" and the cost of that answer is a row that
// waits for a later look rather than a claim nobody verified.
func observedAfterWrite(ctx context.Context, row models.PendingPropagation) bool {
	if row.ProjectID == "" || len(row.RoleKeys) == 0 {
		return false
	}
	// Through the OBSERVER, not the cheap single-page read the pre-flight uses.
	//
	// Two reasons, and the second is a correctness hole the first version had.
	//
	// The observer records what it saw, so the store stays honest without the
	// drain writing to it directly — which made the drain a second writer to a
	// store whose whole design is that only observations write it.
	//
	// And it reports whether the answer was COMPLETE. The pre-flight read is
	// capped at one page and that is fine there: it only concludes PRESENCE,
	// and a truncated page that misses a grant merely means the call proceeds,
	// which 409 absorbs. Confirming a REVOKE is the opposite direction — it
	// concludes ABSENCE — and a capped read that happened not to include the
	// grant would have confirmed a revocation that may never have happened.
	// Absence may only be concluded from a whole answer.
	obs, err := observeUser(ctx, row.UserID)
	if err != nil {
		return false
	}
	live := map[string]bool{}
	for _, g := range obs.Grants {
		if g.ProjectID != row.ProjectID {
			continue
		}
		for _, rk := range g.RoleKeys {
			live[rk] = true
		}
	}
	switch row.OpType {
	case "add", "replace":
		// Every role asked for is there. A superset is fine for `add` and would
		// be wrong to require otherwise; `replace` sets an exact state, and the
		// roles it named being present is what this write was for.
		for _, role := range row.RoleKeys {
			if !live[role] {
				return false
			}
		}
		return true
	case "revoke":
		// None of them is left, AND the answer was whole. A truncated read is
		// real about what it saw and silent about the rest, so it can never
		// establish that something is gone.
		if !obs.Complete {
			return false
		}
		// A grant removed outright lists nothing for the project, which reads
		// the same way.
		for _, role := range row.RoleKeys {
			if live[role] {
				return false
			}
		}
		return true
	}
	return false
}

func applyRow(ctx context.Context, row models.PendingPropagation) error {
	if row.OpType == "revoke" || row.OpType == "replace" {
		if err := reconcileLedger(ctx, row.ID); err != nil {
			return err
		}
	}
	// BEFORE the terminal markApplied, and its error is returned — the same
	// ordering, and the same reason, as the ledger reconcile above: a row whose
	// durable side-effects did not all land must stay in_flight and be reclaimed
	// rather than be stranded terminal with a store that disagrees with it.
	if err := rememberPropagation(ctx, row); err != nil {
		return err
	}
	// The precompiled claim envelope this change invalidates.
	//
	// Actions v2 serves tokens from a Redis envelope with a 24-hour TTL, and
	// the ONLY things that cleared it were the three webhook paths and the
	// expiry sweep. Syndra's own drain — the thing that actually changes what a
	// person holds — never did. It went unnoticed because a Zitadel-side
	// `grant_removed` webhook usually arrived a moment later and cleared it as
	// a side effect, so the gap was covered by an event nobody had made
	// load-bearing on purpose.
	//
	// When those events stopped, revoking a role stopped removing it from newly
	// issued tokens for up to a day. A cache is a projection of state, so it is
	// invalidated by whatever changes the state, never by a notification that
	// the state changed.
	//
	// Best-effort and last: it is a cache, and failing to clear it must not
	// strand a row that has already been applied. A failure is logged loudly
	// because the window it leaves is measured in hours.
	// Terminal FIRST, then the two annotations that follow it.
	//
	// The ordering rule above is about durable side-effects: a row whose ledger
	// or store write did not land must stay in_flight and be reclaimed. Neither
	// of the two below is one of those. The confirmation is an annotation ON
	// this row, and the claim cache is a cache — losing either leaves a state
	// that is honest and self-correcting, while losing a ledger write does not.
	//
	// It was written the other way round, and the confirmation silently did
	// nothing for it: `MarkPropagationConfirmed` is guarded on `status='applied'`
	// so that it can never resurrect a failed or superseded row, and at that
	// point the row was still `in_flight`. Zero rows updated, no error, no
	// confirmation ever recorded. Both test layers missed it — the unit tests
	// stub the seam so the guard never runs, and the live tests seeded a row
	// that was already applied — which is two halves each correct about itself.
	if err := markApplied(ctx, row.ID); err != nil {
		return err
	}

	// Read Zitadel back and record whether it can SEE the change.
	//
	// A 2xx is an acknowledgement of receipt. It is not evidence of state, and
	// this product spent a day proving what happens when the two are treated as
	// one thing. So the write is now followed by a question, and the answer is
	// recorded rather than assumed.
	//
	// A read that does NOT see it is not a failure and must never be treated as
	// one. Zitadel's read path is a projection over its eventstore, so a read
	// issued a millisecond after an accepted write can legitimately not see it
	// yet — and a read-back that failed the row would retry a good write and
	// turn a lagging projection into duplicate work. The row stays applied and
	// simply unconfirmed, which is an ordinary state with a name and a surface.
	if observedAfterWrite(ctx, row) {
		if err := markConfirmed(ctx, row.ID); err != nil {
			log.Printf("[PROPAGATION] %s was observed in Zitadel and the confirmation did not record: %v",
				row.ID, err)
		}
	}
	refreshAfterRow(ctx, row, "applied")
	return nil
}

// refreshAfterRow is the one refresh every outcome of a row goes through:
// applied, failed and out of retries alike. A failed row still changed the
// ledger in the transaction that queued it (a retire deletes the assignments),
// so the facts lag it until this runs.
func refreshAfterRow(ctx context.Context, row models.PendingPropagation, outcome string) {
	if err := refreshClaims(ctx, []string{row.UserID}, row.ProjectID); err != nil {
		log.Printf("[PROPAGATION] %s %s but could not refresh %s's cached claims: %v "+
			"— tokens issued before the cache expires may still carry the old facts",
			row.ID, outcome, row.UserID, err)
	}
}

// rememberPropagation records that the target ACCEPTED this write.
//
// The strongest evidence Syndra ever has about a target was being discarded:
// the outbox has no `confirmed` state by design and its terminal rows are
// pruned, and the grant index is deleted by the very event that removes a grant.
// So a grant applied and removed between two sweeps had nothing behind it, and
// the next reconciliation read its absence as a write that never landed — and
// replayed it, restoring access somebody had removed on purpose.
//
// Only what ADDS access. A revoke landing is Syndra removing something, and
// remembering that as "this was applied" would make the next pass argue that the
// target should still hold it.
//
// The two halves fail differently, and the asymmetry is the whole of this
// function's error handling.
//
// FAILING TO RECORD a landing is non-fatal. The write happened either way, and
// the missing memory costs one pass of attribution: a later absence reads as a
// write that never landed, which is the conservative reading — the change is
// replayed rather than reported, and nobody's decision is quietly reverted.
//
// FAILING TO REMOVE one is not. Stale memory does not merely say less, it says
// the OPPOSITE of what is true: the target was holding this. Grant the role
// again, have the new write fail to reach the target, and the pass reads that
// stale evidence as somebody's hand removal and suppresses the replay that would
// have restored the access. So the error is returned, the outbox row stays
// in_flight, and the next drain reclaims it — safe, because the revoke it
// re-attempts is idempotent and the deletion it retries is too.
func rememberPropagation(ctx context.Context, row models.PendingPropagation) error {
	switch row.OpType {
	case "revoke":
		// A removal Syndra made FORGETS what it removed, and this is not
		// bookkeeping tidiness. The memory exists so a later absence reads as
		// somebody's removal rather than as a write that never landed; kept past
		// Syndra's own revoke, it becomes a lie about the future. Grant the role
		// again, have that new write fail to reach the target, and the stale
		// memory says the target was holding it — so the pass reports a hand
		// removal and suppresses the replay that would have restored the access
		// somebody just asked for.
		fields := make([]string, 0, len(row.RoleKeys))
		for _, role := range row.RoleKeys {
			fields = append(fields, row.ProjectID+"/"+role)
		}
		if err := forgetPropagatedFields(ctx, row.Target, row.UserID, fields); err != nil {
			return fmt.Errorf("revoke %s landed and its memory could not be cleared: %w", row.ID, err)
		}
		return nil
	case "add", "replace":
	default:
		return nil
	}

	for _, role := range row.RoleKeys {
		if err := savePropagation(ctx, db.Propagation{
			Target: row.Target, SubjectID: row.UserID,
			Field:    row.ProjectID + "/" + role,
			OutboxID: row.ID, Actor: row.InitiatedBy,
		}); err != nil {
			log.Printf("[PROPAGATION] %s landed and could not be remembered: %v (non-fatal)", row.ID, err)
		}
	}

	if row.OpType == "replace" {
		// A replace states the WHOLE desired set for one grant, so anything
		// remembered under that project and absent from it was just removed.
		// Same reasoning as the revoke above, reached by the operation that
		// removes without saying so.
		keep := make([]string, 0, len(row.RoleKeys))
		for _, role := range row.RoleKeys {
			keep = append(keep, row.ProjectID+"/"+role)
		}
		if err := forgetPropagatedFieldsExcept(ctx, row.Target, row.UserID, row.ProjectID, keep); err != nil {
			return fmt.Errorf("replace %s landed and stale memory could not be pruned: %w", row.ID, err)
		}
	}
	return nil
}

// alreadyExists is a latency optimization, NOT a correctness gate — Zitadel's
// 409 AlreadyExists (classified ackApplied) is the real safety net, so a false
// "no" here is harmless (we call, Zitadel absorbs the dup idempotently). It uses
// the webhook index first; on any miss it does ONE live grant list per row.
// The store is written by the observer and by nothing else.
//
// This used to keep the grant index itself after a revocation, because the
// index was a webhook-fed cache and Syndra's own changes never reached it. It
// is not a cache any more: it holds what a read of Zitadel returned, and the
// read-back below records that. A drain that also wrote to it would be a second
// writer to a store whose entire design is that only observations write it.

func alreadyExists(ctx context.Context, row models.PendingPropagation) (bool, error) {
	switch row.OpType {
	case "add":
		// add only needs the desired roles PRESENT (superset is fine), and the
		// question is asked of ZITADEL, never of the local grant index.
		//
		// It used to accept the index as proof and skip the call entirely. The
		// index is a cache maintained by Zitadel's `grant.removed` webhook, so
		// a deployment whose webhooks are not arriving — and every revocation
		// Syndra itself dispatches, which never wrote to it at all — leaves it
		// claiming grants that are gone. The drain then read its own stale
		// cache, concluded the work was already done, and marked the row
		// `applied` with `attempts = 0`: a grant reported as delivered that no
		// call was ever made for. The person's page said the change had been
		// sent and Zitadel had never heard of it.
		//
		// Skipping the call was only ever an optimisation — the comment beside
		// it said so, "409 absorbs any dup" — and an optimisation is not
		// permitted to decide that a mutation need not happen. One live list
		// per row is the price of the answer being true.
		_, live, err := liveUserGrant(ctx, row.UserID, row.ProjectID) // one list, not per-role
		if err != nil {
			return false, nil // can't confirm → proceed; 409 absorbs any dup
		}
		for _, role := range row.RoleKeys {
			if !live[role] {
				return false, nil
			}
		}
		return true, nil
	case "replace":
		// replace targets an EXACT role set, so a superset must NOT short-circuit:
		// a superseded role still present in Zitadel means UpdateUserGrant must run
		// to remove it. The presence-only grant index cannot prove the absence of
		// extras, so replace always uses the live list and requires an exact match.
		_, live, err := liveUserGrant(ctx, row.UserID, row.ProjectID)
		if err != nil {
			return false, nil // can't confirm → proceed; UpdateUserGrant sets exact state
		}
		if len(live) != len(row.RoleKeys) {
			return false, nil // extra or missing role → not yet in desired state
		}
		for _, role := range row.RoleKeys {
			if !live[role] {
				return false, nil
			}
		}
		return true, nil
	case "revoke":
		_, live, err := liveUserGrant(ctx, row.UserID, row.ProjectID)
		if err != nil {
			return false, nil // can't confirm absence → let the revoke run
		}
		for _, role := range row.RoleKeys {
			if live[role] {
				return false, nil // still present → revoke must run
			}
		}
		return true, nil // nothing left to revoke → already in desired state
	}
	return false, nil
}

// classifyDispatch issues the Zitadel call and classifies the result, returning
// the ACK class and the error message to record (empty on success).
func classifyDispatch(ctx context.Context, row models.PendingPropagation) (ackClass, string) {
	var err error
	switch row.OpType {
	case "add":
		// Zitadel holds ONE grant per (user, project). Adding a role to a
		// person who already has a grant there is an update carrying the union
		// of roles — a second AddUserGrant answers 409, which this drain treats
		// as idempotent success, and the role is never written. That is how a
		// direct grant on production came back "applied" and "Not in Zitadel".
		grantID, live, lerr := liveUserGrant(ctx, row.UserID, row.ProjectID)
		if lerr != nil {
			return classifyZitadelError(lerr), fmt.Sprintf("add: could not read live grant: %v", lerr)
		}
		if grantID == "" {
			err = zitadelAddUserGrant(ctx, row.UserID, row.ProjectID, row.RoleKeys)
		} else {
			merged := make([]string, 0, len(live)+len(row.RoleKeys))
			for rk := range live {
				merged = append(merged, rk)
			}
			for _, rk := range row.RoleKeys {
				if !live[rk] {
					merged = append(merged, rk)
				}
			}
			sort.Strings(merged)
			err = zitadelUpdateUserGrant(ctx, row.UserID, grantID, merged)
		}
	case "replace":
		// row.ZitadelGrantID was read from the grant index when this row was
		// enqueued, which in manual mode can be days before it is sent. The id
		// that matters is the one Zitadel holds now.
		grantID, _, lerr := liveUserGrant(ctx, row.UserID, row.ProjectID)
		if lerr != nil {
			return classifyZitadelError(lerr), fmt.Sprintf("replace: could not read live grant: %v", lerr)
		}
		if grantID == "" {
			if len(row.RoleKeys) == 0 {
				return ackApplied, ""
			}
			err = zitadelAddUserGrant(ctx, row.UserID, row.ProjectID, row.RoleKeys)
		} else {
			err = zitadelUpdateUserGrant(ctx, row.UserID, grantID, row.RoleKeys)
		}
	case "revoke":
		// A Zitadel grant is ONE aggregate per (user, project) holding ALL of that
		// project's roles in role_keys[] — but the cascade enqueues PER-ROLE
		// revokes (row.RoleKeys is typically one role). Removing the whole grant
		// unconditionally would silently strip the user's OTHER roles on this
		// project that came from a different bundle/rule/operator grant. Mirror
		// zitadel/orchestrator.go's sole-vs-multi logic: read the grant's live
		// roles, subtract what this row revokes, and only remove the whole grant
		// when nothing survives.
		grantID, live, liveErr := liveUserGrant(ctx, row.UserID, row.ProjectID)
		if liveErr != nil {
			// Can't confirm what would survive. Removing/updating blind here is
			// the exact data-loss path this fix exists to close, so the
			// least-destructive choice is never to guess and never to fall
			// through to an unconditional Remove.
			//
			// Classified like every other Zitadel error rather than assumed
			// transient: a user deleted in Zitadel answers 404 for ever, and
			// retrying that until the budget runs out is how the revocation
			// queue acquires a row that can never settle.
			return classifyZitadelError(liveErr), fmt.Sprintf("revoke: could not read live grant roles: %v", liveErr)
		}
		// No grant to revoke, and the read that says so is a complete one
		// (liveUserGrant refuses a truncated page). The end state this row
		// asks for is already the live one — retrying a remembered id that
		// Zitadel no longer knows is how a revoke queue acquires a row that
		// can never settle.
		if grantID == "" {
			return ackApplied, ""
		}
		revoked := make(map[string]bool, len(row.RoleKeys))
		for _, rk := range row.RoleKeys {
			revoked[rk] = true
		}
		remaining := make([]string, 0, len(live))
		for rk := range live {
			if !revoked[rk] {
				remaining = append(remaining, rk)
			}
		}
		if len(remaining) == 0 {
			err = zitadelRemoveUserGrant(ctx, row.UserID, grantID)
		} else {
			err = zitadelUpdateUserGrant(ctx, row.UserID, grantID, remaining)
		}
	default:
		log.Printf("[PROPAGATION] unknown op_type=%s row=%s", row.OpType, row.ID)
		return ackFailed, fmt.Sprintf("unknown op_type %q", row.OpType)
	}
	if err == nil {
		return ackApplied, ""
	}
	return classifyZitadelError(err), err.Error()
}
