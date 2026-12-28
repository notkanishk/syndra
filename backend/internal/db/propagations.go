package db

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"syndra/internal/extcall"
	"syndra/internal/models"
	"time"
)

// drainAdvisoryLockKey is the stable, arbitrary key for the session-level
// advisory lock that serializes propagation drains across the deployment.
const drainAdvisoryLockKey int64 = 771234501

// TryAcquireDrainLock takes the session-level advisory lock that serializes
// drains. It returns a release closure (unlock + return the connection to the
// pool), acquired=false if another drain already holds it, or an error on a
// connection/query failure. Serializing drains is what makes reclaiming
// in_flight rows (ClaimPendingPropagations) safe: because a live drain holds
// this lock for its whole run, the only in_flight rows a claiming drain ever
// sees are those orphaned by a crashed drain whose session (and lock) is gone.
func TryAcquireDrainLock(ctx context.Context) (func(), bool, error) {
	return tryAdvisoryLock(ctx, drainAdvisoryLockKey)
}

// tryAdvisoryLock takes a session-level advisory lock on its own pooled
// connection: released by the closure, or by Postgres when the session dies,
// so a crashed holder never leaves it taken.
func tryAdvisoryLock(ctx context.Context, key int64) (func(), bool, error) {
	conn, err := PG.Acquire(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("acquire advisory-lock conn: %w", err)
	}
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&got); err != nil {
		conn.Release()
		return nil, false, fmt.Errorf("pg_try_advisory_lock: %w", err)
	}
	if !got {
		conn.Release() // lock held elsewhere — the advisory lock itself was never taken
		return nil, false, nil
	}
	release := func() {
		// Unlock on the SAME connection that holds it, then return it to the pool.
		// Use a background context so cleanup runs even if the caller's ctx is done.
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key)
		conn.Release()
	}
	return release, true, nil
}

// GetPropagationStatus returns the current status of one outbox row, or "" if it
// no longer exists (e.g. pruned). The ?apply=true inline drain uses it to report
// THIS request's row outcome rather than the batch drain's aggregate.
func GetPropagationStatus(ctx context.Context, id string) (string, error) {
	const q = `SELECT status FROM propagation_outbox WHERE id=$1`
	var st string
	if err := querier(ctx).QueryRow(ctx, q, id).Scan(&st); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("get propagation status: %w", err)
	}
	return st, nil
}

// -------------------------------------------------------------
// ZITADEL PROPAGATION OUTBOX
// -------------------------------------------------------------
//
// propagation_outbox buffers every Syndra-mediated Zitadel grant
// mutation so the operator drains them explicitly (services/propagation).
// It is a claim-and-process pattern: rows move
// pending -> in_flight -> applied|failed. `applied` is terminal success; there
// is NO `confirmed` state (design Decision 1).

// newOutboxIdempotencyKey returns a random RFC-4122 v4 UUID string. The repo
// carries no uuid dependency, so we mint one from crypto/rand rather than
// pulling in a new module — the outbox column is `UUID NOT NULL UNIQUE`, so the
// format must be canonical 8-4-4-4-12 hex.
func newOutboxIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate idempotency key: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// NewOutboxIdempotencyKey is the exported entrypoint to the crypto/rand v4 minter
// for cross-package callers (services/drift). The repo has no uuid module.
func NewOutboxIdempotencyKey() (string, error) { return newOutboxIdempotencyKey() }

// InsertPendingPropagation inserts one outbox row and returns its id. Used by
// the drift re-enqueue path (sub-phase 2); the transactional enqueue uses its
// own tx-scoped insert (propagation_enqueue.go). idempotencyKey must be a fresh
// canonical UUID string.
func InsertPendingPropagation(ctx context.Context, opType, userID, projectID string,
	roleKeys []string, zitadelGrantID, payloadJSON, idempotencyKey, initiatedBy string) (string, error) {
	// This is the Zitadel enqueue and the statement says so. Its columns are the
	// Zitadel shape — a project, role keys, a grant id — so the target is not a
	// parameter; there is no other target it could name. Add-on entitlement work
	// goes through EnqueueEntitlementApplyTx, which derives its target from the
	// approved plan.
	//
	// The row is subordinate to an unresolved revocation of the same roles, and
	// that is a condition of the write rather than a check its caller performs.
	// The drift sweep's replay is the reason: it decides a grant is missing by
	// comparing the intent ledger against the target, and the ledger keeps a
	// row until the revocation is confirmed. So a revoke that has been
	// dispatched and not yet settled looks exactly like a grant the target lost
	// — Syndra expects it, Zitadel does not have it — and replaying it would
	// queue an add whose intent order is newer than the revocation's. The
	// reconciliation would then preserve the ledger row on the strength of that
	// add, the drain would re-apply the access, and a revocation an operator
	// asked for would be undone by a sweep that thought it was repairing drift.
	//
	// Deciding it in the caller would leave the read authoritative and the
	// window open: a revocation queued between the look and the insert would
	// still be overtaken. Under the access lock the NOT EXISTS is evaluated
	// against a state no other access mutation can change before this commits.
	const q = `
		INSERT INTO propagation_outbox
			(op_type, user_id, project_id, role_keys, zitadel_grant_id, payload_json, idempotency_key, initiated_by, target)
		SELECT $1,$2,$3,$4,NULLIF($5,''),$6,$7,$8,'zitadel'
		WHERE NOT EXISTS (
		    SELECT 1 FROM propagation_outbox o
		    WHERE o.user_id = $2 AND o.project_id = $3
		      AND o.status IN ('pending', 'in_flight')
		      AND (
		          (o.op_type = 'revoke' AND o.role_keys && $4)
		          -- A replace removes what its new set omits, so a role absent
		          -- from that set is on its way out just as surely.
		          OR (o.op_type = 'replace'
		              AND EXISTS (SELECT 1 FROM unnest($4::text[]) rk
		                          WHERE NOT (rk = ANY(o.role_keys))))
		      ))
		RETURNING id`
	var id string
	err := InTxLockingAccess(ctx, func(ctx context.Context) error {
		tx, ok := ctx.Value(txKey).(pgx.Tx)
		if !ok || tx == nil {
			return fmt.Errorf("insert propagation: no transaction")
		}
		if err := tx.QueryRow(ctx, q, opType, userID, projectID, roleKeys, zitadelGrantID,
			payloadJSON, idempotencyKey, initiatedBy).Scan(&id); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrSupersededByRevocation
			}
			return fmt.Errorf("insert propagation: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// ErrSupersededByRevocation refuses a replay that would undo a revocation still
// in flight. Not a failure: the grant is absent because somebody asked for it to
// be, and the sweep that noticed has nothing to repair.
var ErrSupersededByRevocation = errors.New("an unresolved revocation covers these roles")

// PendingOutboxAddExists reports whether an undrained add is already queued for
// the (target, user, project, role) tuple, so the drift sweep's syndra_only
// replay does not pile a fresh duplicate every tick for a grant that stays
// missing on the target.
//
// The target belongs in the predicate, not in the caller's head. The question
// this answers is "is something already queued that will fix this drift", and
// queued work on another target fixes nothing here: without the scope, a row
// waiting on an unreachable add-on would suppress the replay of a genuinely
// missing Zitadel grant, and the sweep would report itself satisfied.
func PendingOutboxAddExists(ctx context.Context, target, userID, projectID, roleKey string) (bool, error) {
	const q = `SELECT EXISTS(
		SELECT 1 FROM propagation_outbox
		WHERE op_type='add' AND target=$1 AND user_id=$2 AND project_id=$3
		  AND $4 = ANY(role_keys) AND status IN ('pending','in_flight'))`
	var exists bool
	if err := querier(ctx).QueryRow(ctx, q, target, userID, projectID, roleKey).Scan(&exists); err != nil {
		return false, fmt.Errorf("pending outbox add exists (%s %s/%s/%s): %w", target, userID, projectID, roleKey, err)
	}
	return exists, nil
}

// supersededByLaterVersion decides that a queued convergence has been overtaken.
//
// Desired state is snapshotted per (subject, target) with a monotonic version
// (design §15), and an apply carrying a version older than the one the target
// has already settled must not execute: applying it would walk the subject back
// to a state a later decision replaced. The hazard is not hypothetical once
// revocations drain on their own — a withdrawal can settle while the grant it
// supersedes still waits for an operator to resume — and it is precisely the
// case the deleted sync service carried `internal/worker/ordering.go` for.
//
// It reads the version off the row's own approval chain (outbox -> plan subject
// -> snapshot) rather than taking it as an argument, for the reason
// ReconcileLedgerOnApplied reads its tuple the same way: a version supplied
// beside a row can describe a decision that never existed.
//
// Zitadel rows are naturally out of scope. Their plan subject carries no
// snapshot, so the join drops them, and their ordering is held by the claim
// below never inverting a subject's own intent order.
const supersededByLaterVersion = `
	EXISTS (
	    SELECT 1
	      FROM plan_subjects ps
	      JOIN desired_state_snapshots s ON s.id = ps.snapshot_id
	     WHERE ps.id = p.plan_subject_id
	       AND EXISTS (
	           SELECT 1
	             FROM propagation_outbox q
	             JOIN plan_subjects qps ON qps.id = q.plan_subject_id
	             JOIN desired_state_snapshots qs ON qs.id = qps.snapshot_id
	            WHERE q.status = 'applied'
	              AND qs.subject_id = s.subject_id
	              AND qs.target     = s.target
	              AND qs.version    > s.version))`

// supersededReason is what an operator reads on the row. It states the decision,
// not a failure: nothing was attempted and nothing went wrong.
const supersededReason = "a newer desired state for this subject has already been applied"

// terminateSuperseded settles the overtaken rows of one target before the claim
// runs, so a stale version is rejected WITHOUT dispatch. `onlyID` narrows it to
// a single row for the targeted claim; empty means the whole target.
//
// It lives inside the claim rather than beside it. Both claim paths call it, so
// no drain can reach an overtaken row, and there is no ordering for a future
// caller to get wrong — the same reason the active-target join is a condition of
// the claim rather than a check its caller performs.
//
// `superseded` is deliberately not `failed`. Revocation-first dispatch makes
// this ordinary rather than exceptional, and labelling a deliberately discarded
// row as failed shows the operator a phantom failure on the row class where real
// failures matter most (design §15).
//
// ponytail: one sweep per claim over the target's unresolved rows. At makerspace
// volume that queue is tens of rows; if it ever is not, scope the UPDATE to the
// ids the claim is about to consider.
func terminateSuperseded(ctx context.Context, target, onlyID string) error {
	// One statement, so the audit row cannot come apart from the discard — the
	// same reason deregistration abandons and records in one write. This is a
	// change an operator approved being thrown away; the outbox row explaining
	// it is pruned after the retention window, and the person's own timeline is
	// where the explanation has to survive. A data-modifying CTE runs whether or
	// not anything reads it, so "superseded" and "recorded as superseded" are
	// the same write.
	const q = `
		WITH discarded AS (
			UPDATE propagation_outbox p
			   SET status = 'superseded', completed_at = NOW(), last_error = $2
			 WHERE p.target = $1
			   AND p.status IN ('pending', 'in_flight')
			   AND p.plan_subject_id IS NOT NULL
			   AND ($3::text = '' OR p.id::text = $3::text)
			   AND ` + supersededByLaterVersion + `
			RETURNING p.id, p.user_id
		)
		INSERT INTO audit_logs (actor_zitadel_user_id, target_zitadel_user_id, action, resource_id)
		SELECT 'system', d.user_id, $4, d.id FROM discarded d`
	if _, err := querier(ctx).Exec(ctx, q, target, supersededReason, onlyID, "entitlement."+target+".superseded"); err != nil {
		return fmt.Errorf("terminate superseded propagations for %s: %w", target, err)
	}
	return nil
}

// revocationFirst orders subjects holding an unresolved revocation ahead of
// everyone else, while leaving each subject's own rows in intent order. On an
// add-on target a revocation is an apply that only withdraws (withdraws_only,
// as sendsOnItsOwn reads it), so that counts too: Try again's trial is the
// pass's first row by this order (design-version-check §12.4).
//
// A delayed grant is an inconvenience; a delayed revoke is retained access, so a
// revocation must not sit behind ninety unrelated grants when the batch or the
// retry budget runs out. What it must ALSO not do is overtake an older grant for
// the same subject: dispatching the withdrawal first and the grant afterwards
// restores exactly the access being withdrawn. Prioritising the subject rather
// than the row buys the first property without ever costing the second.
//
// ponytail: a correlated EXISTS per candidate row, served by
// idx_propagation_outbox_intent_seq. Fine for a queue of tens; a queue of
// thousands wants the revocation subjects hoisted into a CTE.
var revocationFirst = `
	(EXISTS (SELECT 1 FROM propagation_outbox r
	          WHERE r.target   = p.target
	            AND r.user_id  = p.user_id
	            AND ` + withdrawsOn("r") + `
	            AND r.status IN ('pending', 'in_flight'))) DESC,
	p.intent_seq`

// notBeforeDue is the backoff gate the background claims share: a requeued
// row is not claimable by them until its not_before has passed. The operator's
// claims (ClaimPendingPropagations, ClaimPropagationByID) do not apply it:
// pressing Send is an explicit request, a deliberate retry, and the retry
// budget still bounds it.
const notBeforeDue = `(p.not_before IS NULL OR p.not_before <= NOW())`

// sendsOnItsOwn is the one statement of which queued rows the background
// runner sends without an operator: a revoke, or an add-on apply whose
// snapshot is withdraw-only (it can only take access away,
// EntitlementSet.WithdrawsOnly; the row copies the flag from the snapshot). The claims read it, and every outbox row
// carries it (outboxRowColumns), so a screen says "goes on its own" from the same
// rule rather than its own copy.
var sendsOnItsOwn = withdrawsOn("p")

// withdrawsOn is that rule on the row aliased row: a revoke, or an add-on
// apply that only withdraws. sendsOnItsOwn, revocationFirst and
// CountWaitingRemovals read it, so none spells it twice.
func withdrawsOn(row string) string {
	return "(" + row + ".op_type = 'revoke' OR " + row + ".withdraws_only)"
}

// runnerSends is everything the background runner asks of a row before it
// sends one with nobody pressing Send (ClaimPendingRevocations), beyond its
// target, its status and its backoff: it is a withdrawal (sendsOnItsOwn), no
// role on it waits for the operator, nothing queued earlier for the same
// person could confer, and no add-on withdrawal for them was refused by the
// target with nothing applied since. Every outbox row carries it
// (outboxRowColumns), so Pending changes says "sends on its own" only of a row
// the runner will take.
var runnerSends = `(` + sendsOnItsOwn + `
			  -- A role that always waits waits for the operator on the way
			  -- out too, however the loss came about (an expiry, a removal):
			  -- losing it is theirs to send (N14 B). Read from role_waits
			  -- itself, not only the row's stamp, so a row written without
			  -- one (expiry, an unreadable flag) is held all the same; and a
			  -- row held because its role waited stays held after unmarking.
			  AND p.wait_reason IS DISTINCT FROM 'role_waits'
			  AND NOT EXISTS (SELECT 1 FROM role_waits w
			                  WHERE w.project_id = p.project_id AND w.role_key = ANY(p.role_keys))
			  AND NOT EXISTS (
			      SELECT 1 FROM propagation_outbox e
			       WHERE e.target     = p.target
			         AND e.user_id    = p.user_id
			         AND e.project_id IS NOT DISTINCT FROM p.project_id
			         -- Anything queued earlier that could confer. On the add-on
			         -- side that is an apply which did not declare itself a
			         -- withdrawal: it carries a whole resolved set, so draining
			         -- it after this one would restore exactly what is being
			         -- withdrawn, silently, with neither row having failed.
			         AND (e.op_type IN ('add', 'replace')
			              OR (e.op_type = 'apply' AND NOT e.withdraws_only))
			         AND e.status     IN ('pending', 'in_flight')
			         AND e.intent_seq < p.intent_seq)
			  -- One try on its own per person and target. A withdrawal the
			  -- target refused (not one that ran out of retries against an
			  -- unreachable target), with nothing applied for them since,
			  -- means the next one waits for an operator: the drift sweep
			  -- re-queues a failed row, and without this a lock the target
			  -- always refuses would fail again on every pass, unattended.
			  AND NOT (p.op_type = 'apply' AND EXISTS (
			      SELECT 1 FROM propagation_outbox f
			       WHERE f.target = p.target AND f.user_id = p.user_id
			         AND f.op_type = 'apply' AND f.withdraws_only
			         AND f.status = 'failed' AND f.wait_reason IN ('` + WaitReasonTargetRefused + `', '` + WaitReasonBindingConflict + `')
			         AND f.intent_seq < p.intent_seq
			         AND NOT EXISTS (
			             SELECT 1 FROM propagation_outbox a
			              WHERE a.target = p.target AND a.user_id = p.user_id
			                AND a.op_type = 'apply' AND a.status = 'applied'
			                AND a.intent_seq > f.intent_seq)))
			  )`

// outboxRowColumns is the column list scanPropagations reads, in its order, over the
// alias p. Every query that returns outbox rows selects exactly this, so a
// column is added in one place.
var outboxRowColumns = `p.id, p.target, p.op_type, p.user_id, COALESCE(p.project_id,''), COALESCE(p.role_keys,'{}'),
		       p.source, COALESCE(p.source_ref,''), p.payload_json->'rule_from',
		       COALESCE(p.cascade_id::text,''), COALESCE(p.zitadel_grant_id,''),
		       p.status, p.attempts, COALESCE(p.last_error,''), p.initiated_by,
		       p.created_at, p.started_at, p.completed_at, COALESCE(p.reason,''), COALESCE(p.wait_reason,''),
		       p.not_before, ` + runnerSends + `, COALESCE(p.held_by,'{}')`

// ClaimPendingPropagations atomically transitions up to `limit` claimable rows
// to in_flight and returns them in dispatch order. FOR UPDATE SKIP LOCKED makes
// concurrent drains safe (mirrors ClaimPendingIntents).
//
// It claims BOTH 'pending' AND 'in_flight' rows (design.md §Drain: "status in
// (pending,in_flight)→in_flight"). Claiming in_flight is the crash-recovery path:
// a drain that dies after claiming but before recording a terminal state leaves
// orphaned in_flight rows that the worklist/count still surface (GetPending /
// CountPending use the same status set); reclaiming them lets the next drain
// re-drive each one, where the idempotent already-exists check (409→applied)
// resolves any operation that actually reached Zitadel. `started_at` is reset so
// the row's clock reflects the reclaim.
func ClaimPendingPropagations(ctx context.Context, target string, limit int) ([]models.PendingPropagation, error) {
	if limit <= 0 {
		limit = 100
	}
	// Rejected on version before anything is claimed, so an overtaken row never
	// reaches a dispatcher.
	if err := terminateSuperseded(ctx, target, ""); err != nil {
		return nil, err
	}
	// Scoped to one target, and to a target that is still registered. A drain
	// holds exactly one dispatcher, so claiming another target's rows would
	// push them through machinery shaped for a system they are not for — a
	// TrueNAS row has no project and no roles for the Zitadel path to send.
	//
	// The active-target join is in the claim rather than in the caller for the
	// usual reason: this is exported, and an invariant a caller enforces is one
	// the next caller can skip.
	q := `
		WITH claimed AS (
			SELECT p.id FROM propagation_outbox p
			JOIN targets t ON t.target = p.target AND t.state = 'active'
			WHERE p.status IN ('pending','in_flight') AND p.target = $2
			-- No backoff gate: Send is the operator asking for it now.
			-- Revocations first, by subject; then intent order, not
			-- transaction-start order — created_at is fixed at BEGIN and the
			-- access lock is taken after it, so a serially-older add can carry
			-- the earlier timestamp and be dispatched after the revoke that
			-- overtook it.
			ORDER BY ` + revocationFirst + `
			LIMIT $1
			FOR UPDATE OF p SKIP LOCKED
		)
		UPDATE propagation_outbox p
		SET status = 'in_flight', started_at = NOW()
		FROM claimed
		WHERE p.id = claimed.id
		RETURNING ` + outboxRowColumns
	rows, err := querier(ctx).Query(ctx, q, limit, target)
	if err != nil {
		return nil, fmt.Errorf("claim propagations: %w", err)
	}
	defer rows.Close()
	return scanPropagations(rows)
}

// ClaimPropagationByID atomically transitions ONE row (pending or in_flight) to
// in_flight and returns it — the targeted inline-apply claim behind DrainOne.
// found=false when the row no longer exists, is already terminal
// (applied/failed), belongs to a target that is no longer registered, or
// belongs to a target other than the one the caller can dispatch. Every one of
// those is a no-op for the caller.
//
// Target-scoped for the same reason the batch claim is, and it matters more
// here: a row claimed and then found undispatchable has to be put back, and
// every way of putting it back costs something. A requeue spends a retry and
// records a dispatch failure for a dispatch that never happened, so a handful
// of targeted applies would exhaust an add-on row's budget before its
// dispatcher exists — and its first real transient response would halt it. Not
// claiming it costs nothing.
//
// It mirrors ClaimPendingPropagations' claimable status set and started_at
// reset but is scoped to a single id; no FOR UPDATE SKIP LOCKED is needed
// because the drain advisory lock already serializes drains.
func ClaimPropagationByID(ctx context.Context, target, id string) (*models.PendingPropagation, bool, error) {
	// Same rejection-before-dispatch as the batch claim, narrowed to this row.
	// An overtaken row is settled here and then not found, which is exactly what
	// found=false already means to the caller: nothing to do.
	if err := terminateSuperseded(ctx, target, id); err != nil {
		return nil, false, err
	}
	q := `
		UPDATE propagation_outbox p
		SET status='in_flight', started_at=NOW()
		FROM targets t
		WHERE p.id=$1 AND p.status IN ('pending','in_flight') AND p.target = $2
		  AND t.target = p.target AND t.state = 'active'
		RETURNING ` + outboxRowColumns
	rows, err := querier(ctx).Query(ctx, q, id, target)
	if err != nil {
		return nil, false, fmt.Errorf("claim propagation %s: %w", id, err)
	}
	defer rows.Close()
	out, err := scanPropagations(rows)
	if err != nil {
		return nil, false, err
	}
	if len(out) == 0 {
		return nil, false, nil
	}
	return &out[0], true, nil
}

// ClaimPendingRevocations is the background revocation drain's claim: the same
// transition as ClaimPendingPropagations, restricted to rows that only withdraw
// access.
//
// Two restrictions, and both are the point of the function.
//
// Withdrawal rows only. `add` confers, and `replace` confers and withdraws in
// one call — a background runner that dispatched either would hand somebody
// access with no operator in the loop, which is the consent property the
// operator-only drain rule exists to protect (design §7).
//
// Two shapes qualify. `op_type = 'revoke'` is Zitadel's, where the row itself
// names the direction. An add-on revocation is an `apply` carrying a resolved
// set, and the row cannot be read to find out which way it moves — so its
// snapshot records it, and `withdraws_only` is the row's copy of that record. This used to be
// excluded outright, and the exclusion was worse than it looked: a target
// revocation queued a lock nothing would claim, on a response that told the
// operator it drains on its own, appearing on no surface. `apply` rows whose
// snapshot is not withdraw-only are still excluded, which is the same rule, now
// answered rather than assumed.
//
// And never ahead of older conferring intent for the same subject. A grant
// queued BEFORE this revocation is the earlier decision and must land first; if
// the runner dispatched the withdrawal now, the operator draining that grant
// later would restore precisely the access being withdrawn — silently, because
// both rows applied and neither failed. Waiting is the safe direction: the
// revocation stays queued, visible, and ageing on the unconfirmed-revocation
// surface, where a delay is something an operator can see rather than something
// the system silently undid.
func ClaimPendingRevocations(ctx context.Context, target string, limit int) ([]models.PendingPropagation, error) {
	if limit <= 0 {
		limit = 100
	}
	if err := terminateSuperseded(ctx, target, ""); err != nil {
		return nil, err
	}
	q := `
		WITH claimed AS (
			SELECT p.id FROM propagation_outbox p
			JOIN targets t ON t.target = p.target AND t.state = 'active'
			WHERE p.status IN ('pending','in_flight') AND p.target = $2
			  AND ` + notBeforeDue + `
			  AND ` + runnerSends + `
			ORDER BY p.intent_seq
			LIMIT $1
			FOR UPDATE OF p SKIP LOCKED
		)
		UPDATE propagation_outbox p
		SET status = 'in_flight', started_at = NOW()
		FROM claimed
		WHERE p.id = claimed.id
		RETURNING ` + outboxRowColumns
	rows, err := querier(ctx).Query(ctx, q, limit, target)
	if err != nil {
		return nil, fmt.Errorf("claim pending revocations: %w", err)
	}
	defer rows.Close()
	return scanPropagations(rows)
}

// ClaimDueRetries is the background drain's second claim: rows that were
// already sent once (straight away, or by the operator's Send), that Zitadel
// didn't take (503, no answer, 429), and whose backoff has passed. The
// operator consented to them going when they were first sent, so trying again
// on schedule asks nothing new of them — gives included (owner, 5 Nov 2026).
//
// What it never takes: a row that waits for the operator, by its stamp
// (role_waits, or manual from before the switch over) or by its role being
// marked to wait now. And never a withdrawal: ClaimPendingRevocations already
// owns those, with its own rule against overtaking older conferring intent.
//
// in_flight counts as tried: under the drain lock it is a row a drain claimed
// and could not settle (a crash, or a state write that failed), and the
// idempotent already-exists check resolves it as the operator's claim would.
//
// ponytail: no older-intent guard on conferring rows. Deliver already sent
// this row once ahead of anything older, so the retry overtakes nothing the
// first try did not. Add one if Deliver ever learns to wait its turn.
func ClaimDueRetries(ctx context.Context, target string, limit int) ([]models.PendingPropagation, error) {
	if limit <= 0 {
		limit = 100
	}
	if err := terminateSuperseded(ctx, target, ""); err != nil {
		return nil, err
	}
	q := `
		WITH claimed AS (
			SELECT p.id FROM propagation_outbox p
			JOIN targets t ON t.target = p.target AND t.state = 'active'
			WHERE p.target = $2
			  AND (p.status = 'in_flight' OR (p.status = 'pending' AND p.not_before IS NOT NULL))
			  AND ` + notBeforeDue + `
			  AND NOT ` + sendsOnItsOwn + `
			  AND p.wait_reason IS DISTINCT FROM 'role_waits'
			  AND p.wait_reason IS DISTINCT FROM 'manual'
			  AND NOT EXISTS (SELECT 1 FROM role_waits w
			                  WHERE w.project_id = p.project_id AND w.role_key = ANY(p.role_keys))
			ORDER BY ` + revocationFirst + `
			LIMIT $1
			FOR UPDATE OF p SKIP LOCKED
		)
		UPDATE propagation_outbox p
		SET status = 'in_flight', started_at = NOW()
		FROM claimed
		WHERE p.id = claimed.id
		RETURNING ` + outboxRowColumns
	rows, err := querier(ctx).Query(ctx, q, limit, target)
	if err != nil {
		return nil, fmt.Errorf("claim due retries: %w", err)
	}
	defer rows.Close()
	return scanPropagations(rows)
}

// CountPendingForTarget counts one target's unresolved rows (pending or
// in_flight). A drain asks it of a target that did not answer, so a target
// with nothing of its own to send is not reported as skipped, and one that
// has some says how many it left waiting (browser pass, 8 Nov).
func CountPendingForTarget(ctx context.Context, target string) (int, error) {
	const q = `SELECT COUNT(*) FROM propagation_outbox WHERE status IN ('pending','in_flight') AND target = $1`
	var n int
	if err := querier(ctx).QueryRow(ctx, q, target).Scan(&n); err != nil {
		return 0, fmt.Errorf("count pending for %s: %w", target, err)
	}
	return n, nil
}

// CountWaitingRemovals counts the people one target's version hold keeps
// access for: unresolved rows that only take access away (sendsOnItsOwn) and
// that the add-on last held for its version check (held_by), one per person
// however many of theirs wait. Only rows held by one of functions, the ones
// the report holds, as CountWaitingByFunction's counts are read; all is the
// whole-version gate's report, which names none and holds every function.
// The notice a version hold shows reads it (design-version-check §9, §14).
//
// narrowed names the accounts a narrowed record stands for (design-version-check
// §12.4): their rows end at the plan's blocked (target_refused), so a removal
// for one waits on nothing and the held count misses it. Each counts too when
// their latest removal ended there: someone who left still has access.
func CountWaitingRemovals(ctx context.Context, target string, all bool, functions, narrowed []string) (int, error) {
	q := `SELECT COUNT(DISTINCT w.user_id) FROM (
		SELECT p.user_id FROM propagation_outbox p
		 WHERE p.status IN ('pending','in_flight') AND p.target = $1 AND cardinality(p.held_by) > 0
		   AND ($2::bool OR p.held_by && COALESCE($3::text[], '{}')) AND ` + sendsOnItsOwn + `
		UNION
		SELECT p.user_id FROM propagation_outbox p
		 WHERE p.target = $1 AND p.user_id = ANY($4::text[]) AND ` + sendsOnItsOwn + `
		   AND p.status = 'failed' AND p.wait_reason = '` + WaitReasonTargetRefused + `'
		   AND NOT EXISTS (SELECT 1 FROM propagation_outbox l
		                    WHERE l.target = p.target AND l.user_id = p.user_id
		                      AND ` + withdrawsOn("l") + `
		                      AND l.intent_seq > p.intent_seq)) w`
	var n int
	if err := querier(ctx).QueryRow(ctx, q, target, all, functions, narrowed).Scan(&n); err != nil {
		return 0, fmt.Errorf("count waiting removals for %s: %w", target, err)
	}
	return n, nil
}

// FirstWaitingRow is Try again's trial (design-version-check §12.4 step 1):
// the first unresolved row of target the operator's pass would send, in its
// own order (revocationFirst), for an account except does not name. found is
// false when there is none. Read under the drain lock, so the claim that
// follows finds it as read.
func FirstWaitingRow(ctx context.Context, target string, except []string) (id, subject string, found bool, err error) {
	q := `SELECT p.id::text, p.user_id FROM propagation_outbox p
		JOIN targets t ON t.target = p.target AND t.state = 'active'
		WHERE p.status IN ('pending','in_flight') AND p.target = $1
		  AND p.user_id <> ALL(COALESCE($2::text[], '{}'))
		  AND NOT (p.plan_subject_id IS NOT NULL AND ` + supersededByLaterVersion + `)
		ORDER BY ` + revocationFirst + `
		LIMIT 1`
	err = querier(ctx).QueryRow(ctx, q, target, except).Scan(&id, &subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("first waiting row for %s: %w", target, err)
	}
	return id, subject, true, nil
}

// CountWaitingByFunction counts one target's unresolved rows per app function
// the add-on last held them for (held_by): a row held by two counts under
// both. Nothing forecast: a row is counted once the add-on has answered it.
func CountWaitingByFunction(ctx context.Context, target string) (map[string]int, error) {
	const q = `SELECT f, COUNT(DISTINCT p.id) FROM propagation_outbox p, unnest(p.held_by) AS f
		WHERE p.status IN ('pending','in_flight') AND p.target = $1 GROUP BY f`
	rows, err := querier(ctx).Query(ctx, q, target)
	if err != nil {
		return nil, fmt.Errorf("count waiting by function for %s: %w", target, err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var f string
		var n int
		if err := rows.Scan(&f, &n); err != nil {
			return nil, fmt.Errorf("count waiting by function for %s: %w", target, err)
		}
		out[f] = n
	}
	return out, rows.Err()
}

// TargetsAwaitingDispatch lists active targets holding unresolved outbox rows,
// excluding the one just drained.
//
// It exists so a drain can SAY what it did not touch. A pass that silently
// dispatches one target's work while another's waits is indistinguishable, from
// the outside, from a system with nothing left to do.
func TargetsAwaitingDispatch(ctx context.Context, drained string) ([]string, error) {
	const q = `
		SELECT DISTINCT p.target
		  FROM propagation_outbox p
		  JOIN targets t ON t.target = p.target AND t.state = 'active'
		 WHERE p.status IN ('pending','in_flight') AND p.target <> $1
		 ORDER BY p.target`
	rows, err := querier(ctx).Query(ctx, q, drained)
	if err != nil {
		return nil, fmt.Errorf("list targets awaiting dispatch: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("scan target awaiting dispatch: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UndispatchableTarget reports the target of an unresolved row that a drain for
// `dispatcher` may not dispatch, or "" when there is nothing to say.
//
// Used only after a claim declined a row, and only to explain it. A targeted
// apply that quietly did nothing is worse than one that says which target it
// could not reach — and the read is the cheapest way to say it, because the
// alternative is claiming the row to find out and then paying to put it back.
func UndispatchableTarget(ctx context.Context, dispatcher, id string) (string, error) {
	const q = `
		SELECT p.target
		  FROM propagation_outbox p
		  JOIN targets t ON t.target = p.target AND t.state = 'active'
		 WHERE p.id = $1 AND p.target <> $2 AND p.status IN ('pending','in_flight')`
	var target string
	if err := querier(ctx).QueryRow(ctx, q, id, dispatcher).Scan(&target); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("read undispatchable target for %s: %w", id, err)
	}
	return target, nil
}

// ErrPropagationNotInFlight means the row this drain was settling is no longer
// the drain's to settle: something terminated it while the dispatch was out.
//
// Today that something is deregistration, which abandons a target's unresolved
// rows. It is not an error — the row reached a terminal state legitimately —
// but it is emphatically not success either, and a settle that quietly did
// nothing would be counted as one.
var ErrPropagationNotInFlight = errors.New("db: the propagation row is no longer in flight")

// Every finalizer below is guarded by `status='in_flight'`, which is the status
// the claim set and the only status a settle may act on.
//
// Unguarded, they overwrite whatever the row became while the dispatch was out.
// The worst is the requeue: it would return an abandoned row to `pending` on a
// deregistered target, recreating the undrainable row the deregistration had
// just resolved — and invisibly, because the sweep that would have caught it
// has already run.
// settleOne runs a guarded finalizer and turns "matched nothing" into the
// sentinel.
//
// One place, because the mapping is the whole safety property and three copies
// of it are three chances to write `return nil` instead. A settle that affected
// no rows did not settle: the caller is about to count an outcome it never
// recorded.
func settleOne(ctx context.Context, what, id, q string, args ...any) error {
	tag, err := querier(ctx).Exec(ctx, q, append([]any{id}, args...)...)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: %s", ErrPropagationNotInFlight, id)
	}
	return nil
}

// MarkPropagationSending stamps a claimed row's started_at with the database's
// now(), immediately before its calls go out.
//
// A claim stamps a whole batch at once and the drain then sends its rows one
// by one, so the claim's started_at says when the row was taken, not when it
// was sent: row k of a batch goes out about k calls later. What reads
// started_at as "its calls began here" (AppliesInFlightSince's window) needs
// the send, so every add-on dispatch stamps it here first. Only a row still
// in flight: one settled or abandoned meanwhile is not sent.
func MarkPropagationSending(ctx context.Context, id string) error {
	return settleOne(ctx, "mark propagation sending", id,
		`UPDATE propagation_outbox SET started_at = now() WHERE id=$1 AND status='in_flight'`)
}

// MarkPropagationApplied marks a row as terminal success and clears any prior
// transient error message.
//
// A revocation (the unconfirmed surface's own direction, withdrawal) also
// writes its revocation.landed audit line here, in the same transaction: the
// row leaves the unconfirmed list and its landing is on record together, or
// neither is. Both of its times in one line (design §13.4), so the log answers
// "how long did the account still work" without a join; recorded is the row's
// creation, the same time the list and the revoke reply show.
func MarkPropagationApplied(ctx context.Context, id string) error {
	tx, owned, err := beginOrJoin(ctx)
	if err != nil {
		return fmt.Errorf("mark propagation applied: %w", err)
	}
	if owned {
		defer tx.Rollback(ctx) // no-op after Commit
	}
	joined := context.WithValue(ctx, txKey, tx)
	if err := settleOne(joined, "mark propagation applied", id,
		`UPDATE propagation_outbox SET status='applied', completed_at=NOW(), last_error=NULL
		 WHERE id=$1 AND status='in_flight'`); err != nil {
		return err
	}
	var revocation bool
	var user, target string
	var recorded, landed time.Time
	if err := tx.QueryRow(ctx, `SELECT `+withdrawal+`, p.user_id, p.target, p.created_at, p.completed_at
		FROM propagation_outbox p WHERE p.id=$1`, id).Scan(&revocation, &user, &target, &recorded, &landed); err != nil {
		return fmt.Errorf("mark propagation applied: read back: %w", err)
	}
	if revocation {
		details := map[string]any{"target": target, "recorded_at": recorded.UTC(), "landed_at": landed.UTC()}
		if err := InsertAuditLogDetails(joined, "system", user, "revocation.landed", id, details); err != nil {
			return fmt.Errorf("mark propagation applied: %w", err)
		}
	}
	if owned {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("mark propagation applied: commit: %w", err)
		}
	}
	return nil
}

// MarkPropagationConfirmed records that a read of Zitadel OBSERVED this write.
//
// Separate from MarkPropagationApplied, and deliberately so. Applied means
// Zitadel accepted the call; confirmed means somebody has since looked and seen
// it. Between them is an ordinary state, not a half-written one: Zitadel's read
// path is a projection over its eventstore, so an immediate read-back can
// legitimately not see an accepted write yet.
//
// Guarded on `status='applied'` so a confirmation can never resurrect a row
// that failed, was superseded, or was abandoned after it was observed.
// Not settleOne: that reports zero rows as ErrPropagationNotInFlight, and zero
// rows here means the row was already confirmed — which is a success, not a
// fault. A confirmation is idempotent by nature; two reads observing the same
// write must not produce an error the second time.
func MarkPropagationConfirmed(ctx context.Context, id string) error {
	_, err := querier(ctx).Exec(ctx,
		`UPDATE propagation_outbox SET confirmed_at=NOW()
		  WHERE id=$1 AND status='applied' AND confirmed_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("mark propagation confirmed: %w", err)
	}
	return nil
}

// AppliedButUnobserved lists writes Zitadel accepted and no read has since
// seen, older than `olderThan`.
//
// Age is what makes one of these a finding. A write accepted a second ago and
// not yet visible is Zitadel's read projection catching up; the same write
// still unobserved an hour later is a claim nobody has been able to
// substantiate, and the operator who acted on it deserves to know.
func AppliedButUnobserved(ctx context.Context, olderThan time.Duration) ([]PendingPropagationRow, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT id, op_type, user_id, COALESCE(project_id,''), role_keys, completed_at
		  FROM propagation_outbox
		 WHERE status = 'applied' AND confirmed_at IS NULL
		   -- Only Zitadel writes are ever seen back (ConfirmFromObservation
		   -- reads Zitadel alone). An add-on's write is checked by its own
		   -- reconciliation, so listing it here kept it on Home forever, named
		   -- as something Zitadel accepted.
		   AND target = 'zitadel'
		   AND completed_at < NOW() - $1::interval
		 ORDER BY completed_at
		 LIMIT 200`, olderThan.String())
	if err != nil {
		return nil, fmt.Errorf("list unobserved writes: %w", err)
	}
	defer rows.Close()

	var out []PendingPropagationRow
	for rows.Next() {
		var r PendingPropagationRow
		if err := rows.Scan(&r.ID, &r.OpType, &r.UserID, &r.ProjectID, &r.RoleKeys, &r.AppliedAt); err != nil {
			return nil, fmt.Errorf("list unobserved writes: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PendingPropagationRow is one accepted-but-unobserved write, for the surface
// that has to name it.
type PendingPropagationRow struct {
	ID        string    `json:"id"`
	OpType    string    `json:"op_type"`
	UserID    string    `json:"user_id"`
	ProjectID string    `json:"project_id"`
	RoleKeys  []string  `json:"role_keys"`
	AppliedAt time.Time `json:"applied_at"`
}

// MarkPropagationFailed marks a row terminal-failed with the operator-facing
// error. Failed rows survive the retention window as the attention-needed audit
// trail.
func MarkPropagationFailed(ctx context.Context, id, errMsg string) error {
	return settleOne(ctx, "mark propagation failed", id,
		`UPDATE propagation_outbox SET status='failed', completed_at=NOW(), last_error=$2
		 WHERE id=$1 AND status='in_flight'`, errMsg)
}

// MarkPropagationRefused is MarkPropagationFailed for a row the target refused
// outright: it also keeps the plain cause (Refusal*) as wait_reason
// "refused:<cause>", so Pending changes and Home can say why Syndra stopped
// sending it. No new column: wait_reason already carries this vocabulary
// (WaitReasonRefused) and nothing reads it on a failed row for anything else.
func MarkPropagationRefused(ctx context.Context, id, errMsg, cause string) error {
	return settleOne(ctx, "mark propagation refused", id,
		`UPDATE propagation_outbox SET status='failed', completed_at=NOW(), last_error=$2, wait_reason=$3
		 WHERE id=$1 AND status='in_flight'`, errMsg, WaitReasonRefused(cause))
}

// SendsOnTheirOwnTx says, for rows just written on tx, which the background
// runner will send with nobody pressing Send: runnerSends, the same statement
// the claim and every pending row read, so an apply's result and Pending
// changes cannot disagree about a row.
func SendsOnTheirOwnTx(ctx context.Context, tx pgx.Tx, ids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT p.id::text, `+runnerSends+`
		  FROM propagation_outbox p WHERE p.id::text = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("read whether rows send on their own: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var sends bool
		if err := rows.Scan(&id, &sends); err != nil {
			return nil, fmt.Errorf("read whether rows send on their own: %w", err)
		}
		out[id] = sends
	}
	return out, rows.Err()
}

// MarkPropagationBindingConflict is MarkPropagationTargetRefused for an add-on
// row refused or blocked on the person's binding conflict
// (WaitReasonBindingConflict).
func MarkPropagationBindingConflict(ctx context.Context, id, errMsg string) error {
	return settleOne(ctx, "mark propagation stopped on a binding conflict", id,
		`UPDATE propagation_outbox SET status='failed', completed_at=NOW(), last_error=$2, wait_reason='`+WaitReasonBindingConflict+`'
		 WHERE id=$1 AND status='in_flight'`, errMsg)
}

// MarkPropagationPlanStale is MarkPropagationFailed for an add-on row the
// add-on refused because the subject moved since the approval
// (WaitReasonPlanStale).
func MarkPropagationPlanStale(ctx context.Context, id, errMsg string) error {
	return settleOne(ctx, "mark propagation stale", id,
		`UPDATE propagation_outbox SET status='failed', completed_at=NOW(), last_error=$2, wait_reason='`+WaitReasonPlanStale+`'
		 WHERE id=$1 AND status='in_flight'`, errMsg)
}

// MarkPropagationTargetRefused is MarkPropagationFailed for an add-on row the
// target refused deterministically (WaitReasonTargetRefused).
func MarkPropagationTargetRefused(ctx context.Context, id, errMsg string) error {
	return settleOne(ctx, "mark propagation refused by its target", id,
		`UPDATE propagation_outbox SET status='failed', completed_at=NOW(), last_error=$2, wait_reason='`+WaitReasonTargetRefused+`'
		 WHERE id=$1 AND status='in_flight'`, errMsg)
}

// outboxBackoff spaces a row's tries: 1m doubling to a 30m cap, jittered. With
// the default budget of five that is roughly 1+2+4+8+16 minutes before a row
// lands in failed, long enough to outlast a Zitadel blip, which an unspaced
// budget did not (one row could spend every try inside a second).
var outboxBackoff = extcall.OutboxRetry

// RequeuePropagation returns a row to pending after a transient error, bumps
// attempts, and sets not_before so the batch claims leave it alone until its
// backoff has passed. Caller decides (via attempts vs OUTBOX_MAX_RETRIES)
// whether to halt; a spent budget is MarkPropagationFailed, the state the UI
// already lists.
//
// The wait is extcall.Backoff for the row's own attempt count, chosen in the
// same statement that increments it: the schedule goes in as an array and the
// row indexes it, so the count and the wait cannot disagree.
func RequeuePropagation(ctx context.Context, id, errMsg string) (int, error) {
	const q = `UPDATE propagation_outbox
		SET status='pending', attempts=attempts+1, last_error=$2, started_at=NULL, held_by='{}',
		    not_before = NOW() + make_interval(secs => ($3::float8[])[LEAST(attempts+1, cardinality($3::float8[]))])
		WHERE id=$1 AND status='in_flight' RETURNING attempts`
	var attempts int
	err := querier(ctx).QueryRow(ctx, q, id, errMsg, backoffSchedule()).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("%w: %s", ErrPropagationNotInFlight, id)
	}
	if err != nil {
		return 0, fmt.Errorf("requeue propagation: %w", err)
	}
	return attempts, nil
}

// ScheduleRetry gives rows a straight-away send left pending, because the send
// halted before they went (Zitadel unreachable, a drain error), the same
// schedule a 503 after a send gets: the halted send counts as try 1, the next
// try is one backoff away, and the background drain (ClaimDueRetries) sends it
// on its own from then (owner, 5 Nov 2026: any straight-away send that hit a
// transient failure is retried automatically). It returns the ids it scheduled.
//
// Never a row that waits for the operator (stamped role_waits or manual), and
// never one already scheduled (not_before set): a row the drain requeued after
// a 503 already counted its try. The background drain probes Zitadel before it
// claims, so an outage does not spend the budget.
func ScheduleRetry(ctx context.Context, ids []string, errMsg string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	const q = `UPDATE propagation_outbox
		SET attempts = attempts + 1, last_error = $2, wait_reason = $3,
		    not_before = NOW() + make_interval(secs => ($4::float8[])[LEAST(attempts+1, cardinality($4::float8[]))])
		WHERE id::text = ANY($1) AND status = 'pending' AND not_before IS NULL
		  AND wait_reason IS DISTINCT FROM 'role_waits' AND wait_reason IS DISTINCT FROM 'manual'
		RETURNING id::text`
	rows, err := querier(ctx).Query(ctx, q, ids, errMsg, WaitReasonHalted(HaltRetrying), backoffSchedule())
	if err != nil {
		return nil, fmt.Errorf("schedule retry: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("schedule retry: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// backoffSchedule is outboxBackoff's wait, in seconds, after 0..15 spent tries
// (SQL index n+1). Sixteen reaches the cap many times over.
func backoffSchedule() []float64 {
	out := make([]float64, 16)
	for n := range out {
		out[n] = extcall.Backoff(outboxBackoff, n).Seconds()
	}
	return out
}

// DeferPropagation returns a row to pending WITHOUT spending a retry, due
// again after `after`: the one path for every send where nothing went out
// (design §13.4), a side being down or an operator's maintenance window. A
// requeue would spend an attempt for a dispatch that never happened, and a
// long outage would exhaust every queued row's budget. not_before is what
// makes it the background drain's (ClaimDueRetries, retryingRow): Syndra sends
// it later by itself, and Pending changes counts it as retrying.
//
// Guarded by `status='in_flight'` like every other settle, so a row terminated
// while its dispatch was out is not returned to pending on a target that no
// longer exists.
//
// heldBy is the app functions an add-on's version check held it for
// (TARGET_VERSION_UNSUPPORTED details.functions), empty for any other reason:
// the row's held_by, its version hold's wait reason, replaced on every
// deferral and emptied by a requeue (design-version-check §14). Its own
// column, never wait_reason, which a held row that waits for staff keeps.
func DeferPropagation(ctx context.Context, id, reason string, after time.Duration, heldBy []string) error {
	return settleOne(ctx, "defer propagation", id,
		`UPDATE propagation_outbox SET status='pending', last_error=$2, started_at=NULL,
		 not_before = NOW() + make_interval(secs => $3), held_by = COALESCE($4::text[], '{}')
		 WHERE id=$1 AND status='in_flight'`, reason, after.Seconds(), heldBy)
}

// ReleaseVersionHolds makes every change the target's version check held due
// now, in one statement: the add-on's report changed, so the wait a hold set
// (its Retry-After, design-version-check §14) no longer guards anything, and
// the background drain asks each again at its next tick.
func ReleaseVersionHolds(ctx context.Context, target string) error {
	if _, err := querier(ctx).Exec(ctx, `UPDATE propagation_outbox SET not_before = NOW()
		WHERE target=$1 AND status='pending' AND cardinality(held_by) > 0 AND not_before > NOW()`, target); err != nil {
		return fmt.Errorf("release version holds: %w", err)
	}
	return nil
}

// GetPendingPropagations returns rows still in flight (pending or in_flight),
// oldest first — the operator's "awaiting Zitadel" worklist. Each row carries
// attempts and not_before, so a row Zitadel didn't take can say when it is
// tried next.
func GetPendingPropagations(ctx context.Context) ([]models.PendingPropagation, error) {
	q := `
		SELECT ` + outboxRowColumns + `
		FROM propagation_outbox p
		WHERE status IN ('pending','in_flight')
		ORDER BY cascade_id NULLS LAST, created_at`
	rows, err := querier(ctx).Query(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("get pending propagations: %w", err)
	}
	defer rows.Close()
	return scanPropagations(rows)
}

// HaltRetrying is the halt reason (halted:retrying) of a change Zitadel didn't
// take when it was sent: requeued with a backoff, and sent again on its own by
// the background drain (ClaimDueRetries).
const HaltRetrying = "retrying"

// retryingRow is a pending row the background drain will send again on its
// own: given a next try (a requeue after a send, or a deferral when nothing
// went out, so attempts may be 0), and not waiting for the operator. It is the
// same rule as ClaimDueRetries plus the revocations the revocation claim
// retries, which is every withdrawal that does not wait.
//
// ponytail: RowRetry (the per-row words) reads only the stamp, not role_waits,
// so a role marked to wait AFTER its change was sent still shows a next try
// on its Pending changes row, while this count and the claim hold it. Stamp
// such rows when a role is marked, if that corner ever matters.
const retryingRow = `status = 'pending' AND not_before IS NOT NULL
	AND wait_reason IS DISTINCT FROM 'role_waits' AND wait_reason IS DISTINCT FROM 'manual'
	AND NOT EXISTS (SELECT 1 FROM role_waits w WHERE w.project_id = propagation_outbox.project_id
	                AND w.role_key = ANY(propagation_outbox.role_keys))`

// gaveUpBefore is how far back an unseen give-up counts before a person has
// ever marked one seen: a week, so the first deploy does not raise every
// give-up the outbox ever recorded.
const gaveUpBefore = "7 days"

// MarkGaveUpSeen records that actor has seen every change Syndra gave up on
// so far; CountRetries stops counting them for that person only (owner,
// 6 Nov 2026: each operator sees a give-up until they themselves mark it
// seen). Stamped by the database clock, so it compares with completed_at on
// the same clock. Table gave_up_seen, migration 000082.
func MarkGaveUpSeen(ctx context.Context, actor string) error {
	_, err := querier(ctx).Exec(ctx, `
		INSERT INTO gave_up_seen (actor, seen_at) VALUES ($1, NOW())
		ON CONFLICT (actor) DO UPDATE SET seen_at = NOW()`, actor)
	if err != nil {
		return fmt.Errorf("mark gave-up seen: %w", err)
	}
	return nil
}

// gaveUpRow is a change Syndra stopped sending that actor ($1) has not marked
// seen: any row that ended without being applied, whether out of retries,
// refused by the target on a later try, or refused on its first (re-audit
// R11: a refused retry used to leave "retrying" and never reach "gave up", so
// Home went quiet; and a refused row leaves Pending changes, so it is listed
// here rather than nowhere). Failed rows are terminal and rare.
const gaveUpRow = `status = 'failed'
	AND completed_at > COALESCE((SELECT seen_at FROM gave_up_seen WHERE actor = $1),
	                            NOW() - INTERVAL '` + gaveUpBefore + `')`

// CountRetries counts, per target, the changes Syndra is sending again on its
// own and the ones it stopped sending that actor has not marked seen, so
// neither goes unnoticed, and each is said under the system it was for.
func CountRetries(ctx context.Context, actor string) (retrying, gaveUp map[string]int, err error) {
	q := `SELECT target,
		COUNT(*) FILTER (WHERE ` + retryingRow + `),
		COUNT(*) FILTER (WHERE ` + gaveUpRow + `)
		FROM propagation_outbox
		WHERE status IN ('pending','failed')
		GROUP BY target`
	rows, err := querier(ctx).Query(ctx, q, actor)
	if err != nil {
		return nil, nil, fmt.Errorf("count retries: %w", err)
	}
	defer rows.Close()
	retrying, gaveUp = map[string]int{}, map[string]int{}
	for rows.Next() {
		var target string
		var r, g int
		if err := rows.Scan(&target, &r, &g); err != nil {
			return nil, nil, fmt.Errorf("count retries: %w", err)
		}
		if r > 0 {
			retrying[target] = r
		}
		if g > 0 {
			gaveUp[target] = g
		}
	}
	return retrying, gaveUp, rows.Err()
}

// ListGaveUp is the changes CountRetries counts as given up for actor, newest
// first: what Home's "Syndra stopped sending" points at, on Pending changes.
func ListGaveUp(ctx context.Context, actor string) ([]models.PendingPropagation, error) {
	q := `
		SELECT ` + outboxRowColumns + `
		FROM propagation_outbox p
		WHERE ` + gaveUpRow + `
		ORDER BY completed_at DESC
		LIMIT 200`
	rows, err := querier(ctx).Query(ctx, q, actor)
	if err != nil {
		return nil, fmt.Errorf("list gave up: %w", err)
	}
	defer rows.Close()
	return scanPropagations(rows)
}

// CountPendingPropagations counts rows still in flight (pending or in_flight) —
// the badge/callout depth. Terminal rows (applied/failed) are excluded.
func CountPendingPropagations(ctx context.Context) (int, error) {
	const q = `SELECT COUNT(*) FROM propagation_outbox WHERE status IN ('pending','in_flight')`
	var n int
	if err := querier(ctx).QueryRow(ctx, q).Scan(&n); err != nil {
		return 0, fmt.Errorf("count pending propagations: %w", err)
	}
	return n, nil
}

// PruneTerminalPropagations deletes terminal rows older than retentionDays.
// The outbox is ephemeral workflow state — canonical intent lives in
// direct_role_grants — so terminal rows are safe to drop after the window.
// `failed` rows are kept the full window as the audit trail of attention-needing
// mutations; `superseded` and `abandoned` rows likewise, and their durable
// record is the audit log, which the window does not touch. Returns the number
// of rows pruned.
func PruneTerminalPropagations(ctx context.Context, retentionDays int) (int64, error) {
	const q = `DELETE FROM propagation_outbox
		WHERE status IN ('applied','failed','superseded','abandoned')
		  AND completed_at IS NOT NULL
		  -- make_interval rather than a parameter concatenated with a unit
		  -- word and cast to interval. The
		  -- concatenation makes $1 a TEXT parameter, and pgx has no plan for
		  -- encoding a Go int as text — so every call failed with "unable to
		  -- encode 30 into text format", was logged as non-fatal, and the
		  -- outbox has never been pruned once. The typed form takes the int the
		  -- caller actually has. (PruneSpentPlans, six hundred lines down, does
		  -- the string conversion by hand; either works and neither had a test.)
		  AND completed_at < NOW() - make_interval(days => $1::int)`
	tag, err := querier(ctx).Exec(ctx, q, retentionDays)
	if err != nil {
		return 0, fmt.Errorf("prune terminal propagations: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ReconcileLedgerOnApplied prunes direct_role_grants so the intent ledger matches
// the desired state a just-applied revoke/replace established in Zitadel. It is
// the "cleaned up on the applied drain" path the transactional enqueue defers to
// (propagation_enqueue.go): the enqueue writes/keeps grant rows for add/replace
// but cannot know, at enqueue time, which old rows a revoke/replace supersedes —
// that is only settled once the Zitadel mutation applies.
//
//   - revoke:  delete the named (user, project, role) rows scoped to the outbox row's own
//     source. Cascades (source='bundle'|'rule') write no ledger rows, so a cascade revoke
//     deletes nothing here; an operator revoke (source='direct') deletes exactly its own row,
//     identical to pre-sub-phase-3 behavior (every row was source='direct' then). Without this
//     scoping an unscoped delete could strip an operator's direct grant that happens to share
//     the (user, project, role) triple with a cascade-sourced revoke (review P1).
//   - replace: delete any direct-sourced row on (user, project) whose role is NOT
//     in the new set; the new roles were already upserted at enqueue. Scoped to
//     source='direct' so it never prunes a bundle/rule projection sharing the
//     project (sub-phase 3).
//   - add:     no-op — the enqueue already upserted the rows.
//
// Called only AFTER the Zitadel mutation is confirmed applied, so the ledger can
// never drop a grant Zitadel still holds.
// It takes the access-mutation lock, because deleting a ledger row changes what
// somebody effectively holds and every delta is computed from those rows. The
// drain is not a cascade, but its effect on the closure is the same: a cascade
// can lock, read a direct grant that is still present, conclude the role it was
// about to add is already covered, and commit that empty delta — while this
// deletion lands in between and takes the cover away. Nobody adds it back,
// because nobody thought it was missing.
//
// The lock is taken HERE and not around the dispatch. The Zitadel call has
// already happened by the time this runs, so nothing holds the lock across the
// network, and the window this closes is between the call returning and the
// ledger catching up.
func ReconcileLedgerOnApplied(ctx context.Context, outboxID string) error {
	return InTxLockingAccess(ctx, func(ctx context.Context) error {
		tx, ok := ctx.Value(txKey).(pgx.Tx)
		if !ok || tx == nil {
			return fmt.Errorf("reconcile ledger: no transaction")
		}
		// Everything is read from the row being reconciled rather than passed
		// alongside it. What has to hold is that the tuple, the source and the
		// moment all describe THE SAME decision — a caller assembling them by
		// hand can pass a set that never existed together, and the ordering
		// comparison below is meaningless unless the timestamp is this row's.
		var opType, userID, projectID, source string
		var roleKeys []string
		var intentSeq int64
		err := tx.QueryRow(ctx, `
			SELECT op_type, user_id, COALESCE(project_id,''), COALESCE(role_keys,'{}'),
			       COALESCE(source,'direct'), intent_seq
			FROM propagation_outbox WHERE id = $1`, outboxID).Scan(
			&opType, &userID, &projectID, &roleKeys, &source, &intentSeq)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("reconcile ledger: read %s: %w", outboxID, err)
		}
		if opType != "revoke" && opType != "replace" {
			return nil
		}

		// A ledger row is protected only from an add that would ESTABLISH it.
		//
		// Cascade adds deliberately write no direct_role_grants row — bundle and
		// rule intent lives in their own tables — so treating any queued add as
		// proof the ledger row is newer keeps a direct grant alive that nothing
		// is maintaining. It then reads as coverage forever: removing the bundle
		// later sees it, concludes the role is still held, and queues no revoke.
		// Matching the source is what distinguishes an add that writes this row
		// from one that writes nothing.
		//
		// And it must be NEWER than the decision being reconciled. An add queued
		// before this revocation and still waiting is older intent; the
		// revocation is the later word, and the row goes.
		const newerAddExists = `
			NOT EXISTS (
			    SELECT 1 FROM propagation_outbox o
			    WHERE o.op_type = 'add'
			      AND o.status IN ('pending', 'in_flight')
			      AND o.user_id = d.user_id
			      AND o.project_id = d.zitadel_project_id
			      AND d.zitadel_role_key = ANY(o.role_keys)
			      AND o.source = d.source
			      AND o.intent_seq > $5)`

		switch opType {
		case "revoke":
			if _, err := tx.Exec(ctx, `DELETE FROM direct_role_grants d
				WHERE d.user_id=$1 AND d.zitadel_project_id=$2
				  AND d.zitadel_role_key = ANY($3) AND d.source=$4
				  AND `+newerAddExists, userID, projectID, roleKeys, source, intentSeq); err != nil {
				return fmt.Errorf("reconcile ledger (revoke): %w", err)
			}
		case "replace":
			// The same protection, because the same thing can happen: a replace
			// narrowing A→B while a later direct add re-establishes A would
			// otherwise delete A's freshly written row, and the add would reach
			// the target with no durable record behind it.
			if _, err := tx.Exec(ctx, `DELETE FROM direct_role_grants d
				WHERE d.user_id=$1 AND d.zitadel_project_id=$2 AND d.source='direct'
				  AND NOT (d.zitadel_role_key = ANY($3))
				  AND `+newerAddExists, userID, projectID, roleKeys, "direct", intentSeq); err != nil {
				return fmt.Errorf("reconcile ledger (replace): %w", err)
			}
		}
		return nil
	})
}

func scanPropagations(rows pgx.Rows) ([]models.PendingPropagation, error) {
	var out []models.PendingPropagation
	for rows.Next() {
		var p models.PendingPropagation
		if err := rows.Scan(&p.ID, &p.Target, &p.OpType, &p.UserID, &p.ProjectID, &p.RoleKeys,
			&p.Source, &p.SourceRef, &p.RuleFrom, &p.CascadeID,
			&p.ZitadelGrantID, &p.Status, &p.Attempts, &p.LastError, &p.InitiatedBy,
			&p.CreatedAt, &p.StartedAt, &p.CompletedAt, &p.Reason, &p.WaitReason, &p.NotBefore, &p.SendsOnItsOwn, &p.HeldBy); err != nil {
			return nil, fmt.Errorf("scan propagation: %w", err)
		}
		if p.OpType != "apply" {
			// A connected system's row says its reason as its change.
			p.Said = Said(p.Reason)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// RoleRef is a (project, role) pair the outbox names.
type RoleRef struct {
	ProjectID string
	RoleKey   string
}

// QueuedRevocations lists the roles a subject has an unresolved revocation for.
//
// A queued revocation is a decision already taken. Until the drain reaches it
// the intent ledger still carries the grant — it is deleted only after the
// target confirms, so that a failed dispatch never leaves Syndra believing
// access is gone while the target still has it. That makes the ledger, on its
// own, a wrong answer to "what does this person effectively hold" for exactly
// as long as the row waits.
//
// A closure computed from that wrong answer decides nothing is missing and
// queues nothing, and the revocation then lands anyway: the subject ends up
// holding the source and not the access, with no queued row disagreeing. So the
// effective-access reads subtract these, which makes the transition visible to
// every delta from the moment it is queued rather than from the moment it is
// confirmed.
func QueuedRevocations(ctx context.Context, userID string) ([]RoleRef, error) {
	byUser, err := queuedRevocationsFor(ctx, []string{userID})
	if err != nil {
		return nil, fmt.Errorf("queued revocations for %s: %w", userID, err)
	}
	return byUser[userID], nil
}

// queuedRevocationsFor is QueuedRevocations for several people in one read:
// the one statement of it, which the planner's snapshot reads too.
//
// A role is being revoked when its latest QUEUED Zitadel row takes it
// (Deliveries.Taking, the rule a role's standing reads): an add queued behind a
// revoke, which a cascade does when it wants the role back, means it is no
// longer on its way out; a newer row already sent never hides an older revoke
// still waiting, since that revoke will still go. The roles asked about are the ones a revoke
// names, and the direct-sourced ledger roles on a project with a replace:
// `replace` names the roles that SURVIVE, and its removals are the direct
// roles its set omits, the same predicate ReconcileLedgerOnApplied deletes by.
// Sorted, so every reader sees the same order.
func queuedRevocationsFor(ctx context.Context, userIDs []string) (map[string][]RoleRef, error) {
	latest, err := latestDeliveries(ctx, querier(ctx), "zitadel", userIDs, Live)
	if err != nil {
		return nil, err
	}
	direct, err := directGrantsFor(ctx, userIDs, true)
	if err != nil {
		return nil, err
	}
	out := map[string][]RoleRef{}
	for user, ds := range latest {
		asked := map[RoleRef]bool{}
		for _, ref := range ds.QueuedRevokes() {
			asked[ref] = true
		}
		for _, g := range direct[user] {
			if ds.HasQueuedReplace(g.ProjectID) && g.Source == "direct" {
				asked[RoleRef{ProjectID: g.ProjectID, RoleKey: g.RoleKey}] = true
			}
		}
		for ref := range asked {
			if ds.Taking(ref.ProjectID, ref.RoleKey) {
				out[user] = append(out[user], ref)
			}
		}
		slices.SortFunc(out[user], func(a, b RoleRef) int {
			return cmp.Or(cmp.Compare(a.ProjectID, b.ProjectID), cmp.Compare(a.RoleKey, b.RoleKey))
		})
	}
	return out, nil
}
