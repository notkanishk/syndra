package addons

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// After Try again, the card's poll (LastHealth, what GET health without
// fresh serves) shows Try again's own after-read, not the probe before it:
// a record the trial cleared is gone at once, and the changed report releases
// held changes as a probe's would (design-version-check §12.5, §14). A read
// that misses is not kept and counts toward nothing.
func TestARecheckIsWhatThePollServes(t *testing.T) {
	m, r := monitor, releaseVersionHolds
	monitor = newHealthMonitor()
	released := 0
	releaseVersionHolds = func(context.Context, string) error { released++; return nil }
	t.Cleanup(func() { monitor, releaseVersionHolds = m, r })
	var body atomic.Value
	body.Store(`{"state":"unchanged","version":"26.04","functions":[{"name":"user.update","effect":"write","verdict":"unchanged","observed":[{"subject":"kane","detail":"d","narrowed":false,"seen_at":"2026-12-27T08:35:12Z"}]}]}`)
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":` + body.Load().(string) + `}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-recheck-secret")

	_ = ProbeAll(context.Background())
	if got := LastHealth("truenas").VersionCheck.Functions; len(got) != 1 || len(got[0].Observed) != 1 {
		t.Fatalf("the probe keeps the record: %+v", got)
	}
	// The trial took: the record is gone.
	body.Store(`{"state":"unchanged","version":"26.04","functions":[{"name":"user.update","effect":"write","verdict":"unchanged"}]}`)
	after := Recheck(context.Background(), "truenas")
	if got := LastHealth("truenas").VersionCheck; len(got.Functions) != 1 || len(got.Functions[0].Observed) != 0 || len(after.VersionCheck.Functions[0].Observed) != 0 {
		t.Fatalf("the poll still serves the record the trial cleared: %+v", got)
	}
	if released != 2 {
		t.Fatalf("the changed report releases as a probe's does: released %d times", released)
	}

	down.Store(true)
	if h := Recheck(context.Background(), "truenas"); h.Outcome == OutcomeSucceeded {
		t.Fatalf("the add-on is down: %+v", h)
	}
	if misses := monitor.records["truenas"].misses; misses != 0 || LastHealth("truenas").Outcome != OutcomeSucceeded {
		t.Fatalf("a missed recheck is the probe's to count, and kept nowhere: %d misses", misses)
	}
}

// One writer per target: a probe's read that started before Try again's and
// answers after it never leaves the older answer stored. Recheck waits for the
// probe in flight, then reads, so the poll serves what Try again found.
func TestAProbeInFlightNeverOverwritesARecheck(t *testing.T) {
	m, r := monitor, releaseVersionHolds
	monitor = newHealthMonitor()
	releaseVersionHolds = func(context.Context, string) error { return nil }
	t.Cleanup(func() { monitor, releaseVersionHolds = m, r })
	const old = `{"state":"unchanged","version":"26.04","functions":[{"name":"user.update","effect":"write","verdict":"unchanged","observed":[{"subject":"kane","detail":"d","narrowed":false,"seen_at":"2026-12-27T08:35:12Z"}]}]}`
	const cleared = `{"state":"unchanged","version":"26.04","functions":[{"name":"user.update","effect":"write","verdict":"unchanged"}]}`
	var n atomic.Int32
	probing, finish := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		report := cleared
		if n.Add(1) == 1 { // the probe: read before the trial, answered after it
			close(probing)
			<-finish
			report = old
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":` + report + `}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-recheck-secret")

	probed := make(chan struct{})
	go func() { _ = ProbeAll(context.Background()); close(probed) }()
	<-probing
	rechecked := make(chan TargetHealth)
	go func() { rechecked <- Recheck(context.Background(), "truenas") }()
	time.Sleep(100 * time.Millisecond) // the recheck's read lands first unless it waits
	close(finish)
	<-probed
	after := <-rechecked
	if len(after.VersionCheck.Functions[0].Observed) != 0 {
		t.Fatalf("Try again read the cleared report: %+v", after.VersionCheck)
	}
	if got := LastHealth("truenas").VersionCheck.Functions; len(got) != 1 || len(got[0].Observed) != 0 {
		t.Fatalf("the probe's older answer overwrote Try again's: %+v", got)
	}
}
