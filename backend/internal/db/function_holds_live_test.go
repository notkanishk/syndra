package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	pgx5 "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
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
	if _, ok := details["system"]; ok {
		t.Fatalf("the target is resource_id, never repeated in details: %v", details)
	}
	if _, ok := details["subject"]; ok {
		t.Fatalf("the subject is target_zitadel_user_id, never repeated in details: %v", details)
	}
	if details["function"] != "user.update" || details["narrowed"] != false || details["seen_at"] != first.SeenAt || details["version"] != "25.10.7" ||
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

// A function-wide stop later narrowed to its account is logged (owner, 28 Dec
// 2026): cleared for the function, held for the account, though the subject
// and seen_at are the same.
func TestLiveANarrowedHoldIsLogged(t *testing.T) {
	ctx := liveDB(t)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	target := "truenas-holds-" + hex.EncodeToString(b)
	wide := FunctionHold{Function: "user.update", Subject: "the-miz", SeenAt: "2026-12-28T08:35:12Z", Detail: "d"}
	t.Cleanup(func() {
		_, _ = PG.Exec(context.Background(), `DELETE FROM audit_logs WHERE resource_id = $1`, target)
	})
	narrowed := wide
	narrowed.Narrowed = true
	for _, holds := range [][]FunctionHold{{wide}, {narrowed}, {narrowed}} {
		if err := RecordFunctionHolds(ctx, target, "25.10.7", holds); err != nil {
			t.Fatal(err)
		}
	}
	count := func(action string, narrowed bool) (n int) {
		if err := PG.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action = $1 AND resource_id = $2
			AND (details->>'narrowed')::boolean = $3`, action, target, narrowed).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if h, c := count(AuditFunctionHeld, false), count(AuditFunctionCleared, false); h != 1 || c != 1 {
		t.Fatalf("the function-wide hold: held %d, cleared %d, want 1 and 1", h, c)
	}
	if h, c := count(AuditFunctionHeld, true), count(AuditFunctionCleared, true); h != 1 || c != 0 {
		t.Fatalf("the narrowed hold: held %d, cleared %d, want 1 and 0", h, c)
	}
}

// Two writers at once (a probe and a Recheck) tell a hold once, and clear it
// once: once is the database's (000105), not a check before the insert.
func TestLiveTwoWritersTellAHoldOnce(t *testing.T) {
	ctx := liveDB(t)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	target := "truenas-holds-" + hex.EncodeToString(b)
	hold := FunctionHold{Function: "user.update", Subject: "kane", SeenAt: "2026-12-28T08:35:12Z", Detail: "d"}
	t.Cleanup(func() {
		_, _ = PG.Exec(context.Background(), `DELETE FROM audit_logs WHERE resource_id = $1`, target)
	})
	race := func(holds []FunctionHold) {
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := RecordFunctionHolds(ctx, target, "25.10.7", holds); err != nil {
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
	}
	race([]FunctionHold{hold})
	if n := holdEvents(t, ctx, target, AuditFunctionHeld, hold.Subject, hold.SeenAt); n != 1 {
		t.Fatalf("held once under concurrent writers: %d events", n)
	}
	race(nil)
	if n := holdEvents(t, ctx, target, AuditFunctionCleared, hold.Subject, hold.SeenAt); n != 1 {
		t.Fatalf("cleared once under concurrent writers: %d events", n)
	}
}

// 000105 runs down and up on the real engine: down drops the index, up puts it back.
func TestLiveMigration105RunsDownAndUp(t *testing.T) {
	ctx := liveDB(t)
	var version int64
	var dirty bool
	if err := PG.QueryRow(ctx, `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatal(err)
	}
	if version < 105 || dirty {
		t.Skipf("the test database is at %d (dirty %t), before this branch's 105", version, dirty)
	}
	config, err := pgxpool.ParseConfig(os.Getenv("SYNDRA_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	driver, err := pgx5.WithInstance(stdlib.OpenDB(*config.ConnConfig), &pgx5.Config{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithDatabaseInstance("file://../../db/migrations", "postgres", driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if v, _, _ := m.Version(); v != uint(version) {
			_ = m.Migrate(uint(version))
		}
	})
	present := func() (yes bool) {
		if err := PG.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE indexname = 'idx_audit_logs_function_hold_once')`).Scan(&yes); err != nil {
			t.Fatal(err)
		}
		return yes
	}
	if err := m.Migrate(104); err != nil || present() {
		t.Fatalf("000105 down: %v, index left %t", err, present())
	}
	if err := m.Migrate(105); err != nil || !present() {
		t.Fatalf("000105 up: %v, index there %t", err, present())
	}
}

// 000105 only adds an index, and its down drops exactly that.
func TestMigration105IsExpandOnly(t *testing.T) {
	up, down := readMigrationPair(t, "000105_function_hold_events_once")
	if u := strings.ToUpper(stripSQLComments(up)); strings.Contains(u, "DROP ") || strings.Contains(u, " TYPE ") || strings.Contains(u, "DELETE") {
		t.Error("000105 up must be additive")
	}
	if !strings.Contains(up, "CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_logs_function_hold_once") {
		t.Error("000105 up must add the index")
	}
	if strings.TrimSpace(stripSQLComments(down)) != "DROP INDEX IF EXISTS idx_audit_logs_function_hold_once;" {
		t.Errorf("000105 down must drop exactly the index: %q", down)
	}
}
