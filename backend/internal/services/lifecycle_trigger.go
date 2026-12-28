package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"

	"syndra/internal/addons"
)

// The lifecycle trigger (design §4, §12; change `addon-platform` 7.9).
//
// A role change reaches a target when somebody has mapped that role to it. That
// is the whole rule, and it is deliberately symmetric: gaining a first mapped
// role creates the account as part of the convergence, and losing the last one
// resolves the lifecycle fields to disabled. Nothing here special-cases
// restoration, because nothing special-cased suspension — an earlier draft had
// locking as a one-shot operation, and regaining a role could not undo it.
//
// It hangs off `deltaParams`, which is the one place every closure delta in this
// package becomes outbox rows: bundle assign and remove, bundle delete, rule
// create, update and delete, publish, direct-grant removal, and expiry. Hooking
// each of those instead would be nine hooks and one that gets forgotten — and
// the forgotten one is a person whose access changed in Zitadel and nowhere else.
//
// What it does NOT do is call the add-on. It runs inside the access-mutation
// lock, and that lock is deliberately never held across a network call: one
// unreachable target would serialise every access change in the deployment
// behind it. So the convergence is queued with a recorded intent and no
// fingerprint, and the drain re-reads live state before dispatching it.

// The trigger resolves AFTER the source write, and that is a structural
// property rather than a discipline.
//
// `deltaParams` is the one chokepoint every closure delta passes through, and
// it necessarily runs BEFORE the write it is building params for. Resolving
// there resolves the world the change has not happened in yet, and the answer
// is inverted in both directions: gaining a first mapped role resolves to "no
// mapped role, disable the account", and losing the last one resolves to "still
// holds it, keep the access". A level-triggered apply then converges the target
// to the opposite of the intent.
//
// So the chokepoint DEFERS and `withLockedAccess` FLUSHES: the resolve runs
// after fn has finished writing, still inside fn's transaction and still under
// the access-mutation lock. Registering rather than calling keeps the single
// hook — a cascade added later reaches its mapped targets without anybody
// remembering to wire it — and moves only the moment.

type pendingKeyType struct{}

var pendingKey pendingKeyType

// errConvergenceOutsideLock is returned rather than silently skipped. A closure
// delta computed outside the access-mutation lock is not a convergence that
// merely runs late; it is a role change with no path to its mapped targets, and
// it must fail the change rather than commit half of it.
var errConvergenceOutsideLock = errors.New(
	"closure delta built outside withLockedAccess: the lifecycle trigger has nowhere to register")

type pendingConvergence struct {
	actor   string
	userID  string
	changed []roleKey
}

type pendingConvergences struct{ items []pendingConvergence }

// add merges into an existing entry for the same subject and actor. One
// cascade can produce several deltas for one person — a bundle move is a
// removal and an addition — and each would otherwise queue its own convergence
// carrying the identical resolved set.
func (p *pendingConvergences) add(actor, userID string, changed []roleKey) {
	for i := range p.items {
		if p.items[i].actor == actor && p.items[i].userID == userID {
			p.items[i].changed = append(p.items[i].changed, changed...)
			return
		}
	}
	p.items = append(p.items, pendingConvergence{actor: actor, userID: userID, changed: changed})
}

// withLockedAccess is svcInTxLockingAccess plus the deferred lifecycle trigger.
//
// Every cascade in this package uses it instead of the raw lock, so the flush
// cannot be forgotten at a call site: a cascade that took the lock directly
// would register convergences into a context with no pending list and fail
// loudly at the first delta rather than quietly converging nothing.
func withLockedAccess(ctx context.Context, fn func(context.Context) error) error {
	return svcInTxLockingAccess(ctx, func(ctx context.Context) error {
		pending := &pendingConvergences{}
		ctx = context.WithValue(ctx, pendingKey, pending)
		if err := fn(ctx); err != nil {
			return err
		}
		// Indexed rather than ranged: nothing registers during the flush today,
		// and if something ever does it must be flushed too rather than dropped.
		for i := 0; i < len(pending.items); i++ {
			it := pending.items[i]
			if err := triggerTargetConvergence(ctx, it.actor, it.userID, it.changed); err != nil {
				return err
			}
		}
		return nil
	})
}

// deferTargetConvergence records that a subject's roles changed, to be resolved
// once the caller's writes are in the transaction.
func deferTargetConvergence(ctx context.Context, actor, userID string, changed []roleKey) error {
	if len(changed) == 0 {
		return nil
	}
	pending, ok := ctx.Value(pendingKey).(*pendingConvergences)
	if !ok || pending == nil {
		return errConvergenceOutsideLock
	}
	pending.add(actor, userID, changed)
	return nil
}

// triggerTargetConvergence queues a convergence on every target the changed
// roles reach.
//
// Errors are returned rather than logged-and-swallowed: this runs inside the
// caller's transaction, and a convergence that failed to queue beside a role
// change that committed is precisely the silent divergence the outbox exists to
// prevent. The caller rolls both back.
func triggerTargetConvergence(ctx context.Context, actor, userID string, changed []roleKey) error {
	if len(changed) == 0 {
		return nil
	}

	targets, err := targetsReachedBy(ctx, changed)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if _, err := convergeOn(ctx, actor, userID, target, rolesChanged); err != nil {
			return err
		}
	}
	return nil
}

// rolesChanged is the reason a role change's convergence carries, and every
// ConvergeSubjectOn's.
const rolesChanged = "Their roles changed."

// convergeOn queues one subject's convergence on one target, with reason,
// and answers the queued row's id: empty when nothing was queued.
func convergeOn(ctx context.Context, actor, userID, target, reason string) (string, error) {
	// Resolved fresh, inside the lock, after the source write — which is what
	// the deferral above buys, and the whole reason the flush is not at the
	// chokepoint. What the target needs is the state that follows from the
	// change, which is the whole resolved set and not the delta: the apply is
	// level-triggered, so a set built from the delta would remove everything
	// that did not move.
	set, err := svcResolveEntitlements(ctx, userID, target)
	if errors.Is(err, addons.ErrNoManifest) {
		// No role map yet: nothing says which field is the account, so there is
		// nothing to queue, and failing would roll back a role change over a
		// target that has not spoken. The drift sweep converges this person once
		// the target's manifest is accepted.
		log.Printf("[CASCADE] %s on %s skipped: %v; the drift sweep converges it once the manifest is accepted", userID, target, err)
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve %s on %s: %w", userID, target, err)
	}
	_, id, _, err := dbRecordSystemConvergence(ctx, set.Convergence(target, userID, actor, reason))
	if err != nil {
		return "", fmt.Errorf("queue convergence for %s on %s: %w", userID, target, err)
	}
	return id, nil
}

// targetsReachedBy is the union of the targets each changed role is mapped to.
//
// A role mapped to nothing reaches nothing, which is the case that must stay
// free: most role changes in this deployment touch no target at all, and the
// trigger has to cost one indexed read rather than a convergence per person.
func targetsReachedBy(ctx context.Context, changed []roleKey) ([]string, error) {
	seen := map[string]struct{}{}
	for _, k := range changed {
		targets, err := dbTargetsMappedToRole(ctx, k.projectID, k.roleKey)
		if err != nil {
			return nil, fmt.Errorf("read targets mapped to %s/%s: %w", k.projectID, k.roleKey, err)
		}
		for _, t := range targets {
			seen[t] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	// Sorted so a cascade touching two targets queues them in one order rather
	// than in map order, which makes a failure reproducible.
	sort.Strings(out)
	return out, nil
}

// ConvergeProjectChange queues the convergence a role change outside a cascade
// needs: a request approved, a direct grant added, replaced or revoked. Those
// write through the ledger and the outbox and never pass `deltaParams`, so a
// member whose first storage role came from an approved request got no account
// until an operator ran "apply entitlements" by hand.
//
// Keyed on the project rather than the roles, because a project serves exactly
// one target (migration 000051): whatever moved in it — a role gained, one
// replaced, one revoked — the one target it serves is the one to re-resolve,
// and a project serving none costs one indexed read and queues nothing.
//
// A grant made in Zitadel's own console never comes here. A Zitadel change with
// no Syndra trace is drift to triage, never a decision to act on, and the
// resolver does not count it as held.
func ConvergeProjectChange(ctx context.Context, actor, userID, projectID string) error {
	target, ok, err := dbTargetServingProject(ctx, projectID)
	if err != nil || !ok {
		return err
	}
	return ConvergeSubjectOn(ctx, actor, userID, target)
}

// ConvergeSubjectOn queues one person's convergence on one target, under the
// access lock: a hold created or lifted takes effect on the next send rather
// than at the next reconcile, up to six hours later.
func ConvergeSubjectOn(ctx context.Context, actor, userID, target string) error {
	_, err := convergeSubjectOn(ctx, actor, userID, target, rolesChanged)
	return err
}

// convergeSubjectOn is ConvergeSubjectOn with the row's reason, answering the
// queued row's id (empty: none queued). Try again's pick queues its trial
// through it (pickTrial), so there is one way to make a row.
func convergeSubjectOn(ctx context.Context, actor, userID, target, reason string) (id string, err error) {
	err = withLockedAccess(ctx, func(ctx context.Context) (err error) {
		id, err = convergeOn(ctx, actor, userID, target, reason)
		return err
	})
	return id, err
}
