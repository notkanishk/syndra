package db

import (
	"context"
	"testing"
)

// The waiting-removals count is the people a target's version hold keeps
// access for (design-version-check §14): pending or in flight, withdraw-only,
// on that target, and held by a function (held_by). Not a row that gives, a
// removal held by nothing (an outage's deferral), one already sent, or another
// target's. A held removal that would also wait, for a staff press
// (role_waits) or under a manual bundle or rule (manual), is counted: that
// person still holds access (owner, Q10, 27 Dec 2026). Per function, every
// unresolved held row counts under each function it names. The removals
// count only rows held by a function the report holds (functions); none
// given is the whole-version gate's report, which holds every function.
func TestLiveTheCountIsThePeopleWithHeldRemovals(t *testing.T) {
	ctx := liveDB(t)
	seedAddonTarget(t, ctx)
	seed := outboxSeeder(t, ctx)
	const update, quota = "user.update", "pool.dataset.set_quota"
	seed("the-undertaker", "truenas", "pending", true, "", update)
	seed("kane", "truenas", "in_flight", true, "", update, quota) // held by two: under both
	seed("mankind", "truenas", "pending", true, "", update)
	seed("mankind", "truenas", "pending", true, "", update)                   // one person, however many rows
	seed("triple-h", "truenas", "pending", true, WaitReasonRoleWaits, update) // waits for a staff press, still counted
	seed("chyna", "truenas", "pending", true, WaitReasonManual, update)       // waits under a manual bundle or rule, still counted
	seed("x-pac", "truenas", "pending", true, "")                             // deferred for an outage: held by nothing
	seed("edge", "truenas", "pending", false, "", quota)                      // gives: a change, not a removal
	seed("christian", "truenas", "applied", true, "", update)                 // settled: never counted
	seed("lita", "truenas", "failed", true, "", update)

	seed("bret-hart", "truenas", "pending", true, "", "user.query") // held by a function the report no longer holds

	n, err := CountWaitingRemovals(ctx, "truenas", true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 6 {
		t.Fatalf("the whole-version report: want the 6 people whose removals are held, got %d", n)
	}
	if n, err := CountWaitingRemovals(ctx, "truenas", false, []string{quota}, nil); err != nil || n != 1 {
		t.Fatalf("held by the quota function: want kane only, got %d %v", n, err)
	}
	if n, err := CountWaitingRemovals(ctx, "truenas", false, []string{update, quota}, nil); err != nil || n != 5 {
		t.Fatalf("held by the report's two functions: want 5, not bret-hart, got %d %v", n, err)
	}
	if n, err := CountWaitingRemovals(ctx, "truenas", false, []string{}, nil); err != nil || n != 0 {
		t.Fatalf("a report holding no function: want 0, got %d %v", n, err)
	}
	if n, err := CountWaitingRemovals(ctx, "zitadel", true, nil, nil); err != nil || n != 0 {
		t.Fatalf("another target's removals are not counted: %d %v", n, err)
	}
	byFunction, err := CountWaitingByFunction(ctx, "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(byFunction) != 3 || byFunction[update] != 6 || byFunction[quota] != 2 || byFunction["user.query"] != 1 {
		t.Fatalf("want user.update 6, the quota 2 and user.query 1, got %v", byFunction)
	}
}

// outboxSeeder inserts one add-on row per call, in intent order.
func outboxSeeder(t *testing.T, ctx context.Context) func(user, target, status string, withdraws bool, wait string, heldBy ...string) string {
	return func(user, target, status string, withdraws bool, wait string, heldBy ...string) string {
		t.Helper()
		key, err := newOutboxIdempotencyKey()
		if err != nil {
			t.Fatal(err)
		}
		var id string
		if err := PG.QueryRow(ctx, `
			INSERT INTO propagation_outbox
				(op_type, user_id, payload_json, idempotency_key, initiated_by, source, target, status, withdraws_only, wait_reason, held_by)
			VALUES ('apply', $1, '{}', $2, 'tester', 'direct', $3, $4, $5, NULLIF($6, ''), COALESCE($7::text[], '{}'))
			RETURNING id::text`,
			user, key, target, status, withdraws, wait, heldBy).Scan(&id); err != nil {
			t.Fatalf("seed %s: %v", user, err)
		}
		return id
	}
}

// A narrowed account's rows end at its plan's blocked (target_refused), so its
// removal waits on no one and the held count misses it. While the narrowed
// record stands, its latest removal ended there is counted too: someone who
// left still has access (design-version-check §12.4). Counted whatever the
// report's state, since narrowed records alone leave it unchanged.
func TestLiveANarrowedAccountsBlockedRemovalIsCounted(t *testing.T) {
	ctx := liveDB(t)
	seedAddonTarget(t, ctx)
	seed := outboxSeeder(t, ctx)
	seed("kane", "truenas", "failed", true, WaitReasonTargetRefused)    // narrowed, removal blocked: counted
	seed("mankind", "truenas", "failed", true, WaitReasonTargetRefused) // narrowed, then a later removal applied: not
	seed("mankind", "truenas", "applied", true, "")
	seed("edge", "truenas", "failed", false, WaitReasonTargetRefused)     // narrowed, a change blocked, not a removal
	seed("christian", "truenas", "failed", true, WaitReasonTargetRefused) // blocked, but no record names him
	seed("the-undertaker", "truenas", "pending", true, "", "user.update") // held, and narrowed too: one person
	seed("the-undertaker", "truenas", "failed", true, WaitReasonTargetRefused)
	narrowed := []string{"kane", "mankind", "edge", "the-undertaker"}

	if n, err := CountWaitingRemovals(ctx, "truenas", false, []string{}, narrowed); err != nil || n != 2 {
		t.Fatalf("narrowed only (no function held): want kane and the-undertaker, got %d %v", n, err)
	}
	if n, err := CountWaitingRemovals(ctx, "truenas", false, []string{"user.update"}, narrowed); err != nil || n != 2 {
		t.Fatalf("held and narrowed: the-undertaker once, got %d %v", n, err)
	}
	if n, err := CountWaitingRemovals(ctx, "truenas", false, []string{}, nil); err != nil || n != 0 {
		t.Fatalf("no record stands: the blocked removals are not counted, got %d %v", n, err)
	}
}

// Try again's trial is the first waiting row the pass itself would send
// (design-version-check §12.4 step 1): removals first, by subject, then intent
// order, for an account no record of the function names.
func TestLiveTheTrialIsTheFirstRowThePassWouldSend(t *testing.T) {
	ctx := liveDB(t)
	seedAddonTarget(t, ctx)
	seed := outboxSeeder(t, ctx)
	seed("edge", "truenas", "pending", false, "", "user.update") // older, gives
	removal := seed("kane", "truenas", "pending", true, "", "user.update")
	seed("lita", "truenas", "failed", true, WaitReasonTargetRefused) // ended: never the trial

	id, subject, found, err := FirstWaitingRow(ctx, "truenas", nil)
	if err != nil || !found || id != removal || subject != "kane" {
		t.Fatalf("want kane's removal before edge's older change, got %q %q %t %v", id, subject, found, err)
	}
	if _, subject, found, err := FirstWaitingRow(ctx, "truenas", []string{"kane"}); err != nil || !found || subject != "edge" {
		t.Fatalf("an account a record names is never the trial: got %q %t %v", subject, found, err)
	}
	if _, _, found, err := FirstWaitingRow(ctx, "truenas", []string{"kane", "edge"}); err != nil || found {
		t.Fatalf("nothing else waiting: want none, got %t %v", found, err)
	}
}
