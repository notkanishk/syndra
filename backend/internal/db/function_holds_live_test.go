package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
)

// holdEvents counts one target's held and cleared events for a subject and seen_at.
func holdEvents(t *testing.T, ctx context.Context, target, action, subject, seenAt string) int {
	t.Helper()
	var n int
	if err := PG.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action = $1 AND resource_id = $2
		AND target_zitadel_user_id = $3 AND details->>'seen_at' = $4`, action, target, subject, seenAt).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A stopped function is told once per hold and cleared once
// (design-version-check §12.2, 9j.4): two probes, or two processes (a
// restart), with the same record write one held event; the record gone
// writes one cleared event, however often it is said; a rewritten record (a
// new seen_at) is a new hold. Each case on its own target, since audit_logs
// is never truncated.
func TestLiveAFunctionHoldIsToldOncePerHold(t *testing.T) {
	ctx := liveDB(t)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	target := "truenas-holds-" + hex.EncodeToString(b)
	first := FunctionHold{Function: "user.update", Subject: "the-undertaker", SeenAt: "2026-12-28T08:35:12Z",
		Detail: "user.update: asked locked: true, read locked: false"}
	t.Cleanup(func() {
		_, _ = PG.Exec(context.Background(), `DELETE FROM audit_logs WHERE resource_id = $1`, target)
	})

	for range 2 { // two probes, or a restart: the store is the same
		if err := RecordFunctionHolds(ctx, target, "25.10.7", []FunctionHold{first}); err != nil {
			t.Fatal(err)
		}
	}
	if n := holdEvents(t, ctx, target, AuditFunctionHeld, first.Subject, first.SeenAt); n != 1 {
		t.Fatalf("held once per hold: %d events", n)
	}
	if n := holdEvents(t, ctx, target, AuditFunctionCleared, first.Subject, first.SeenAt); n != 0 {
		t.Fatalf("a record still reported is not cleared: %d events", n)
	}
	var details map[string]any
	if err := PG.QueryRow(ctx, `SELECT details FROM audit_logs WHERE action = $1 AND resource_id = $2`,
		AuditFunctionHeld, target).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if details["system"] != target || details["function"] != "user.update" || details["subject"] != first.Subject ||
		details["narrowed"] != false || details["seen_at"] != first.SeenAt || details["version"] != "25.10.7" ||
		details["reason"] != first.Detail {
		t.Fatalf("the held event's details: %v", details)
	}

	// A trial mismatching twice rewrites the record: a new seen_at, a new hold,
	// and the old one is cleared.
	rewritten := first
	rewritten.SeenAt = "2026-12-28T10:00:00Z"
	if err := RecordFunctionHolds(ctx, target, "25.10.7", []FunctionHold{rewritten}); err != nil {
		t.Fatal(err)
	}
	if n := holdEvents(t, ctx, target, AuditFunctionHeld, first.Subject, rewritten.SeenAt); n != 1 {
		t.Fatalf("a rewritten record is a new hold: %d events", n)
	}
	if n := holdEvents(t, ctx, target, AuditFunctionCleared, first.Subject, first.SeenAt); n != 1 {
		t.Fatalf("the record it replaced is cleared: %d events", n)
	}

	for range 2 {
		if err := RecordFunctionHolds(ctx, target, "25.10.7", nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := holdEvents(t, ctx, target, AuditFunctionCleared, first.Subject, rewritten.SeenAt); n != 1 {
		t.Fatalf("cleared once: %d events", n)
	}
	if n := holdEvents(t, ctx, target, AuditFunctionCleared, first.Subject, first.SeenAt); n != 1 {
		t.Fatalf("an old hold is never cleared twice: %d events", n)
	}
	if n := holdEvents(t, ctx, target, AuditFunctionHeld, first.Subject, rewritten.SeenAt); n != 1 {
		t.Fatalf("clearing writes no held event: %d", n)
	}
}
