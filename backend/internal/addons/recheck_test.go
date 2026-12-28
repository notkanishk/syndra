package addons

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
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
// probe in flight, then reads, so the poll serves what Try again found. The
// probe's answer is held until Try again's request arrives, or a bound
// passes: without the wait, Try again's read lands first and the probe's
// older answer after it.
func TestAProbeInFlightNeverOverwritesARecheck(t *testing.T) {
	m, r := monitor, releaseVersionHolds
	monitor = newHealthMonitor()
	releaseVersionHolds = func(context.Context, string) error { return nil }
	t.Cleanup(func() { monitor, releaseVersionHolds = m, r })
	// The function's own record, its schema unchanged: the records alone say it is stopped.
	const old = `{"state":"unchanged","version":"26.04","functions":[{"name":"user.update","effect":"write","verdict":"unchanged","observed":[{"subject":"kane","detail":"d","narrowed":false,"seen_at":"2026-12-27T08:35:12Z"}]}]}`
	const cleared = `{"state":"unchanged","version":"26.04","functions":[{"name":"user.update","effect":"write","verdict":"unchanged"}]}`
	var n atomic.Int32
	probing, second := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		report := cleared
		switch n.Add(1) {
		case 1: // the probe: read before the trial, answered after Try again's request
			close(probing)
			select {
			case <-second:
			case <-time.After(time.Second):
			}
			report = old
		case 2:
			close(second)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":` + report + `}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-recheck-secret")

	probed := make(chan struct{})
	go func() { _ = ProbeAll(context.Background()); close(probed) }()
	<-probing
	after := Recheck(context.Background(), "truenas")
	<-probed
	if len(after.VersionCheck.Functions[0].Observed) != 0 {
		t.Fatalf("Try again read the cleared report: %+v", after.VersionCheck)
	}
	if got := LastHealth("truenas").VersionCheck.Functions; len(got) != 1 || len(got[0].Observed) != 0 {
		t.Fatalf("the probe's older answer overwrote Try again's: %+v", got)
	}
}

// A probe that waits for Try again's read spends none of its own read's
// budget waiting: an add-on answering inside probeTimeout is answered, never
// a miss, however long the wait was.
func TestAProbeWaitingForARecheckKeepsItsWholeBudget(t *testing.T) {
	m, r, pt := monitor, releaseVersionHolds, probeTimeout
	monitor = newHealthMonitor()
	releaseVersionHolds = func(context.Context, string) error { return nil }
	probeTimeout = time.Second
	t.Cleanup(func() { monitor, releaseVersionHolds, probeTimeout = m, r, pt })
	const answers = 700 * time.Millisecond // inside probeTimeout once, not twice
	var n atomic.Int32
	first := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 1 {
			close(first)
		}
		time.Sleep(answers)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":{"state":"unchanged","functions":[]}}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-recheck-secret")

	rechecked := make(chan TargetHealth)
	go func() { rechecked <- Recheck(context.Background(), "truenas") }()
	<-first // Try again holds the writer, reading
	_ = ProbeAll(context.Background())
	if h := <-rechecked; !h.Answered() {
		t.Fatalf("Try again's read: %+v", h)
	}
	if rec := monitor.records["truenas"]; rec.misses != 0 || !slices.Equal(rec.recent, []string{"answered", "answered"}) {
		t.Fatalf("the probe that waited was counted a miss: %d misses, recent %v", rec.misses, rec.recent)
	}
}

// Try again's read that cannot take the writer within its wait says another
// check was running (check_in_progress), never that the add-on timed out; the
// caller giving up says only that.
func TestARecheckThatCannotTakeTheWriterSaysAnotherCheckRan(t *testing.T) {
	m, pt, rt, ws := monitor, probeTimeout, releaseTimeout, writerSlack
	monitor = newHealthMonitor()
	probeTimeout, releaseTimeout, writerSlack = 20*time.Millisecond, 20*time.Millisecond, 0
	t.Cleanup(func() { monitor, probeTimeout, releaseTimeout, writerSlack = m, pt, rt, ws })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("a read that never took the writer reached the add-on")
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-recheck-secret")
	unlock, _ := monitor.writer(context.Background(), "truenas")
	defer unlock()

	if h := Recheck(context.Background(), "truenas"); h.Answered() || h.Why.Reason != ReasonCheckInProgress {
		t.Fatalf("a wait that ran out: %+v, want check_in_progress", h.Why)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if h := Recheck(ctx, "truenas"); h.Why.Reason != "" || !errors.Is(h.Err, context.Canceled) {
		t.Fatalf("the caller gave up: %+v %v, want its own error and no reason", h.Why, h.Err)
	}
}

// An answer that says the add-on cannot read its app is a miss with its
// reason, app_unreachable, so whoever stops on it says why.
func TestAnAnswerThatCannotReadItsAppSaysAppUnreachable(t *testing.T) {
	h := healthWire{Reachable: false}.view("truenas", 200, Clock{})
	if h.Answered() || h.Why.Reason != ReasonAppUnreachable {
		t.Fatalf("reachable false: %+v", h.Why)
	}
	if h := (healthWire{Reachable: true}).view("truenas", 200, Clock{}); h.Why != (Why{}) {
		t.Fatalf("reachable true carries no why: %+v", h.Why)
	}
}

// One field, one fact (design-version-check §12.2): the verdict is the
// schema's, and observed alone says stopped. The add-on holds changes while
// the schema changed or a function's own record stands; a narrowed record
// stops one account and holds nothing of the function's.
func TestAReportHaltsOnASchemaChangeOrAStoppedFunction(t *testing.T) {
	own := []ObservedRecord{{Subject: "kane", SeenAt: "2026-12-28T08:35:12Z"}}
	narrowed := []ObservedRecord{{Subject: "edge", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}}
	for name, tc := range map[string]struct {
		report VersionCheck
		want   bool
	}{
		"unchanged":            {VersionCheck{State: "unchanged", Functions: []VersionFunction{{Name: "user.update", Verdict: "unchanged"}}}, false},
		"changed":              {VersionCheck{State: "changed", Functions: []VersionFunction{{Name: "user.update", Verdict: "changed"}}}, true},
		"whole-version gate":   {VersionCheck{State: "changed"}, true},
		"stopped":              {VersionCheck{State: "unchanged", Functions: []VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: own}}}, true},
		"narrowed only":        {VersionCheck{State: "unchanged", Functions: []VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: narrowed}}}, false},
		"stopped and narrowed": {VersionCheck{State: "unchanged", Functions: []VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: append(narrowed, own...)}}}, true},
		"unread":               {VersionCheck{State: "unread"}, false},
	} {
		if got := tc.report.Halts(); got != tc.want {
			t.Errorf("%s: Halts() = %t, want %t", name, got, tc.want)
		}
	}
}
