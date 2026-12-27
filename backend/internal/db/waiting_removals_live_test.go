package db

import "testing"

// The waiting-removals count is the people a target's version hold keeps
// access for (design-version-check §14): pending or in flight, withdraw-only,
// on that target, and held by a function (held_by). Not a row that gives, a
// removal held by nothing (an outage's deferral), one already sent, or another
// target's. A held removal that would also wait, for a staff press
// (role_waits) or under a manual bundle or rule (manual), is counted: that
// person still holds access (owner, Q10, 27 Dec 2026). Per function, every
// unresolved held row counts under each function it names.
func TestLiveTheCountIsThePeopleWithHeldRemovals(t *testing.T) {
	ctx := liveDB(t)
	seedAddonTarget(t, ctx)
	seed := func(user, target, status string, withdraws bool, wait string, heldBy ...string) {
		t.Helper()
		key, err := newOutboxIdempotencyKey()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := PG.Exec(ctx, `
			INSERT INTO propagation_outbox
				(op_type, user_id, payload_json, idempotency_key, initiated_by, source, target, status, withdraws_only, wait_reason, held_by)
			VALUES ('apply', $1, '{}', $2, 'tester', 'direct', $3, $4, $5, NULLIF($6, ''), COALESCE($7::text[], '{}'))`,
			user, key, target, status, withdraws, wait, heldBy); err != nil {
			t.Fatalf("seed %s: %v", user, err)
		}
	}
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

	n, err := CountWaitingRemovals(ctx, "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Fatalf("want the 5 people whose removals are held, got %d", n)
	}
	if n, err := CountWaitingRemovals(ctx, "zitadel"); err != nil || n != 0 {
		t.Fatalf("another target's removals are not counted: %d %v", n, err)
	}
	byFunction, err := CountWaitingByFunction(ctx, "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if len(byFunction) != 2 || byFunction[update] != 6 || byFunction[quota] != 2 {
		t.Fatalf("want user.update 6 and the quota 2, got %v", byFunction)
	}
}
