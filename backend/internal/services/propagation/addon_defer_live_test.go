package propagation

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	pgx5 "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"syndra/internal/addons"
	"syndra/internal/db"
)

// liveOutbox points db.PG at the throwaway _test database
// (SYNDRA_TEST_DATABASE_URL), migrated, holding the live-db lock for the test.
func liveOutbox(t *testing.T) (*pgxpool.Pool, context.Context) {
	t.Helper()
	dsn := os.Getenv("SYNDRA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SYNDRA_TEST_DATABASE_URL is not set; live-database tests skipped")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || !strings.HasSuffix(cfg.ConnConfig.Database, "_test") {
		t.Fatalf("refusing %q: SYNDRA_TEST_DATABASE_URL must name a database ending in _test (%v)", cfg.ConnConfig.Database, err)
	}
	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	pg := db.PG
	db.PG = pool
	t.Cleanup(func() { db.PG = pg; pool.Close() })

	// The db package's live harness truncates propagation_outbox around every
	// case, and `go test ./...` runs it in parallel with this package: wait
	// for its lock (internal/db/livedb_test.go), held until that run ends, and
	// hold it here so it cannot start mid-test. Migrate under it, as that
	// harness does, so this test does not depend on which package ran first.
	lock, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Exec(ctx, `SELECT pg_advisory_lock(hashtext('syndra live-db tests'))`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = lock.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('syndra live-db tests'))`)
		lock.Release()
	})
	driver, err := pgx5.WithInstance(stdlib.OpenDB(*cfg.ConnConfig), &pgx5.Config{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithDatabaseInstance("file://../../../db/migrations", "postgres", driver)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate: %v", err)
	}
	return pool, ctx
}

// Live, against a throwaway _test database (SYNDRA_TEST_DATABASE_URL): a
// drain into an outage, with the real claim, stamp and defer, leaves the row with no attempt spent and the background
// drain's (ClaimDueRetries) once due. The unit tests stub the defer; this is
// the one that would have seen a release with no not_before.
func TestAnOutageLeavesTheRowToTheBackgroundDrainLive(t *testing.T) {
	pool, ctx := liveOutbox(t)

	// A target of its own, so the real claim takes this row and nothing else.
	const target = "defer-live"
	if _, err := pool.Exec(ctx, `INSERT INTO targets (target) VALUES ($1) ON CONFLICT DO NOTHING`, target); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	var id string
	if err := pool.QueryRow(ctx, `
		INSERT INTO propagation_outbox (op_type, user_id, payload_json, idempotency_key, initiated_by, source, target)
		VALUES ('apply', 'u-defer-live', '{}', gen_random_uuid(), 'tester', 'direct', $1) RETURNING id`,
		target).Scan(&id); err != nil {
		t.Fatalf("seed row: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM propagation_outbox WHERE target = $1`, target)
		_, _ = pool.Exec(ctx, `DELETE FROM targets WHERE target = $1`, target)
	})

	h := stubAddonDrain(t)
	t.Cleanup(swap(&claimPending, db.ClaimPendingPropagations))
	t.Cleanup(swap(&markSending, db.MarkPropagationSending))
	t.Cleanup(swap(&deferRow, db.DeferPropagation))
	closed := addons.CallResponse{Outcome: addons.OutcomeUnreached,
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}
	h.resp = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Err: closed.Err, Why: addons.Unread(closed)}

	if res, err := DrainAddon(ctx, target); err != nil || res.Requeued != 1 {
		t.Fatalf("drain: %+v %v", res, err)
	}
	var attempts int
	var wait float64
	if err := pool.QueryRow(ctx, `SELECT attempts, EXTRACT(EPOCH FROM not_before - NOW()) FROM propagation_outbox
		WHERE id = $1 AND status = 'pending'`, id).Scan(&attempts, &wait); err != nil {
		t.Fatalf("the row must be pending with a next try: %v", err)
	}
	if attempts != 0 || wait < addons.ProbeInterval().Seconds()-5 {
		t.Fatalf("attempts %d (want 0), due in %.0f s (want about %v)", attempts, wait, addons.ProbeInterval())
	}
	if _, err := pool.Exec(ctx, `UPDATE propagation_outbox SET not_before = NOW() - interval '1 second' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	got, err := db.ClaimDueRetries(ctx, target, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got {
		if r.ID == id {
			return
		}
	}
	t.Fatalf("the background drain must claim the deferred row once due, got %d rows", len(got))
}

// Live: the hold decides per change (design-version-check §14). Three of the
// Undertaker's removals are held, two by user.update, one by it and the quota
// function, and Kane's change behind them is sent in the same pass; each held
// row is pending with no attempt spent and held_by as answered. The counts
// are per function (a row held by two counts under both) and per person (the
// Undertaker once). Next pass, one held row answers an outage and one a
// refusal that spends an attempt, and neither carries a hold; the third
// lands; nothing is counted.
func TestAVersionHoldHoldsOnlyTheChangesThatNeedItLive(t *testing.T) {
	pool, ctx := liveOutbox(t)
	const target = "hold-live"
	if _, err := pool.Exec(ctx, `INSERT INTO targets (target) VALUES ($1) ON CONFLICT DO NOTHING`, target); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	seed := func(user string, removal bool) string {
		var id string
		if err := pool.QueryRow(ctx, `
			INSERT INTO propagation_outbox (op_type, user_id, payload_json, idempotency_key, initiated_by, source, target, withdraws_only)
			VALUES ('apply', $2, '{}', gen_random_uuid(), 'tester', 'direct', $1, $3) RETURNING id`,
			target, user, removal).Scan(&id); err != nil {
			t.Fatalf("seed row: %v", err)
		}
		return id
	}
	lock, lockQuota, retry, give := seed("the-undertaker", true), seed("the-undertaker", true), seed("the-undertaker", true), seed("kane", false)
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM propagation_outbox WHERE target = $1`, target)
		_, _ = pool.Exec(ctx, `DELETE FROM targets WHERE target = $1`, target)
	})

	stubAddonDrain(t)
	t.Cleanup(swap(&claimPending, db.ClaimPendingPropagations))
	t.Cleanup(swap(&markSending, db.MarkPropagationSending))
	t.Cleanup(swap(&deferRow, db.DeferPropagation))
	t.Cleanup(swap(&markApplied, db.MarkPropagationApplied))
	t.Cleanup(swap(&requeue, db.RequeuePropagation))
	heldBy := func(fns ...string) addons.ApplyResponse {
		return addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 503, Code: addons.CodeTargetVersionUnsupported,
			Why: addons.Why{Reason: addons.ReasonAddonOutdated}, Held: addons.VersionHold{Functions: fns, Refused: true}}
	}
	answers := map[string]addons.ApplyResponse{
		lock:      heldBy("user.update"),
		lockQuota: heldBy("pool.dataset.set_quota", "user.update"),
		retry:     heldBy("user.update"),
		give:      {Outcome: addons.OutcomeSucceeded},
	}
	t.Cleanup(swap(&applyEntitlement, func(_ context.Context, req addons.ApplyRequest) addons.ApplyResponse {
		return answers[req.CallID]
	}))
	row := func(id string) (status string, attempts int, held []string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT status, attempts, held_by FROM propagation_outbox WHERE id = $1`, id).
			Scan(&status, &attempts, &held); err != nil {
			t.Fatal(err)
		}
		return
	}
	counts := func() (int, map[string]int) {
		t.Helper()
		removals, err := db.CountWaitingRemovals(ctx, target, true, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		byFunction, err := db.CountWaitingByFunction(ctx, target)
		if err != nil {
			t.Fatal(err)
		}
		return removals, byFunction
	}

	if res, err := DrainAddon(ctx, target); err != nil || res.Halted {
		t.Fatalf("a version hold never halts the pass: %+v %v", res, err)
	}
	for id, want := range map[string][]string{lock: {"user.update"}, lockQuota: {"pool.dataset.set_quota", "user.update"}, retry: {"user.update"}} {
		if status, attempts, held := row(id); status != "pending" || attempts != 0 || !slices.Equal(held, want) {
			t.Fatalf("held row %s: %s, %d attempts, held by %v; want pending, 0, %v", id, status, attempts, held, want)
		}
	}
	if status, _, _ := row(give); status != "applied" {
		t.Fatalf("the change behind the held ones is sent: %s", status)
	}
	if removals, byFunction := counts(); removals != 1 ||
		!maps.Equal(byFunction, map[string]int{"user.update": 3, "pool.dataset.set_quota": 1}) {
		t.Fatalf("want the Undertaker once, user.update 3 and the quota 1; got %d %v", removals, byFunction)
	}

	closed := addons.CallResponse{Outcome: addons.OutcomeUnreached, Err: errors.New("dial tcp: connection refused")}
	answers[lock] = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Err: closed.Err, Why: addons.Unread(closed)}
	answers[lockQuota] = addons.ApplyResponse{Outcome: addons.OutcomeSucceeded}
	answers[retry] = addons.ApplyResponse{Outcome: addons.OutcomeUnreached, Status: 502, Why: addons.Why{Reason: addons.ReasonReadRefused}}
	if res, err := DrainAddon(ctx, target); err != nil || res.Halted {
		t.Fatalf("second pass: %+v %v", res, err)
	}
	if status, attempts, held := row(lock); status != "pending" || attempts != 0 || len(held) != 0 {
		t.Fatalf("an outage after a hold: %s, %d attempts, held by %v; want pending, 0, none", status, attempts, held)
	}
	if status, attempts, held := row(retry); status != "pending" || attempts != 1 || len(held) != 0 {
		t.Fatalf("a requeue after a hold: %s, %d attempts, held by %v; want pending, 1, none", status, attempts, held)
	}
	if status, _, _ := row(lockQuota); status != "applied" {
		t.Fatalf("the held row lands once answered: %s", status)
	}
	if removals, byFunction := counts(); removals != 0 || len(byFunction) != 0 {
		t.Fatalf("nothing held, nothing counted: %d %v", removals, byFunction)
	}
}
