package db

import "testing"

// The waiting-removals count is the people a target's unsent removal rows are
// for (slice 9g): pending or in flight, withdraw-only, on that target. Not a
// row that gives, a removal already sent, or another target's.
func TestLiveTheCountIsThePeopleWithWaitingRemovals(t *testing.T) {
	ctx := liveDB(t)
	seedAddonTarget(t, ctx)
	seed := func(user, target, status string, withdraws bool) {
		t.Helper()
		key, err := newOutboxIdempotencyKey()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := PG.Exec(ctx, `
			INSERT INTO propagation_outbox
				(op_type, user_id, payload_json, idempotency_key, initiated_by, source, target, status, withdraws_only)
			VALUES ('apply', $1, '{}', $2, 'tester', 'direct', $3, $4, $5)`,
			user, key, target, status, withdraws); err != nil {
			t.Fatalf("seed %s: %v", user, err)
		}
	}
	seed("the-undertaker", "truenas", "pending", true)
	seed("kane", "truenas", "in_flight", true)
	seed("mankind", "truenas", "pending", true)
	seed("mankind", "truenas", "pending", true) // one person, however many rows
	seed("edge", "truenas", "pending", false)   // gives
	seed("christian", "truenas", "applied", true)
	seed("lita", "truenas", "failed", true)

	n, err := CountWaitingRemovals(ctx, "truenas")
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("want the 3 people whose removals wait, got %d", n)
	}
	if n, err := CountWaitingRemovals(ctx, "zitadel"); err != nil || n != 0 {
		t.Fatalf("another target's removals are not counted: %d %v", n, err)
	}
}
