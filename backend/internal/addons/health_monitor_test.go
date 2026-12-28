package addons

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"syndra/internal/db"
)

// Probe results, as observe sees them.
var (
	probeOK     = TargetHealth{Outcome: OutcomeSucceeded, Reachable: true, Lifecycle: "active"}
	probeAppOff = TargetHealth{Outcome: OutcomeSucceeded, Reachable: false}
	probeNoAns  = TargetHealth{Outcome: OutcomeUnreached, Why: Why{Reason: ReasonAddonUnreachable, Cause: CauseNoAnswer}}
)

func observeSeq(m *healthMonitor, target string, start time.Time, probes ...TargetHealth) {
	for i, h := range probes {
		m.observe(target, h, start.Add(time.Duration(i)*30*time.Second))
	}
}

var t0 = time.Date(2026, 10, 14, 9, 40, 0, 0, time.UTC)

// Design §13.2, decision 28.5: three missed probes make it unreachable (about
// 90 s), one success recovers it.
func TestThreeMissesAreUnreachableOneSuccessRecovers(t *testing.T) {
	m := newHealthMonitor()
	observeSeq(m, "truenas", t0, probeOK, probeNoAns, probeNoAns)
	if st := m.state("truenas", t0); st.State != StateAnswering {
		t.Fatalf("two misses are not an outage, got %+v", st)
	}
	m.observe("truenas", probeNoAns, t0.Add(90*time.Second))
	st := m.state("truenas", t0.Add(90*time.Second))
	if st.State != StateAddonUnreachable || st.Cause != CauseNoAnswer {
		t.Fatalf("the third miss is addon_unreachable no_answer, got %+v", st)
	}
	if st.Since == nil || !st.Since.Equal(t0.Add(30*time.Second)) {
		t.Fatalf("unreachable since the FIRST miss of the run, got %v", st.Since)
	}
	if st.RetryAfter != 30 {
		t.Fatalf("retry_after is the next probe, got %d", st.RetryAfter)
	}
	m.observe("truenas", probeOK, t0.Add(2*time.Minute))
	st = m.state("truenas", t0.Add(2*time.Minute))
	if st.State != StateAnswering || st.Cause != "" || st.RetryAfter != 0 {
		t.Fatalf("one success recovers, got %+v", st)
	}
	if st.Since == nil || !st.Since.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("answering since the recovery, got %v", st.Since)
	}
}

// From checking one answer decides, and since is absent: the state was
// already so when Syndra first looked, so when it began is unknown. An outage
// takes three misses, as from answering (task #89): a restart whose first
// probe found the add-on not yet listening stays checking, then answers.
func TestFromCheckingOneAnswerDecidesAndThreeMissesMakeAnOutage(t *testing.T) {
	m := newHealthMonitor()
	if st := m.state("truenas", t0); st.State != StateChecking {
		t.Fatalf("never probed is checking, got %+v", st)
	}
	m.observe("truenas", probeNoAns, t0)
	if st := m.state("truenas", t0); st.State != StateChecking || st.MissedSince == nil {
		t.Fatalf("one miss from checking stays checking, the miss counted: %+v", st)
	}
	if st := m.state("truenas", t0); st.LastMiss != StateAddonUnreachable {
		t.Fatalf("a miss from checking carries its class: %+v", st)
	}
	m.observe("truenas", probeOK, t0.Add(30*time.Second))
	if st := m.state("truenas", t0); st.State != StateAnswering || st.Since != nil {
		t.Fatalf("an answer after a miss from checking is answering, since not observed: %+v", st)
	}

	for name, miss := range map[string]TargetHealth{"addon": probeNoAns, "app": probeAppOff} {
		m := newHealthMonitor()
		observeSeq(m, "truenas", t0, miss, miss)
		if st := m.state("truenas", t0); st.State != StateChecking {
			t.Fatalf("%s: two misses from checking are not an outage, got %+v", name, st)
		}
		m.observe("truenas", miss, t0.Add(time.Minute))
		want, _ := missOf(miss)
		if st := m.state("truenas", t0); st.State != want || st.Since != nil {
			t.Fatalf("%s: the third miss from checking is %s, since not observed: %+v", name, want, st)
		}
	}
}

// The two outages are named apart: the add-on answering reachable false is
// app_unreachable, after the same three misses.
func TestAnAnswerSayingTheAppIsDownIsAppUnreachable(t *testing.T) {
	m := newHealthMonitor()
	observeSeq(m, "truenas", t0, probeOK, probeAppOff, probeAppOff, probeAppOff)
	st := m.state("truenas", t0)
	if st.State != StateAppUnreachable || st.Cause != "" {
		t.Fatalf("want app_unreachable with no cause, got %+v", st)
	}
	// The add-on going too while the app is down switches the class at once:
	// it is already an outage, and the operator's next step changed.
	m.observe("truenas", probeNoAns, t0.Add(2*time.Minute))
	if st := m.state("truenas", t0); st.State != StateAddonUnreachable || st.Cause != CauseNoAnswer {
		t.Fatalf("want addon_unreachable no_answer, got %+v", st)
	}
}

// An open breaker is reported as the cause that opened it, with its time left.
func TestAProbeTheBreakerRefusedCarriesTheOpeningCause(t *testing.T) {
	m := newHealthMonitor()
	open := CallResponse{Outcome: OutcomeUnreached,
		Err: &CircuitOpenError{Target: "truenas", Opener: Why{Reason: ReasonAddonUnreachable, Cause: CauseWrongHost}, RetryAfter: 50 * time.Second}}
	h := TargetHealth{Outcome: OutcomeUnreached, Err: open.Err, Why: Unread(open)}
	observeSeq(m, "truenas", t0, h, h, h)
	st := m.state("truenas", t0.Add(time.Minute))
	if st.State != StateAddonUnreachable || st.Cause != CauseWrongHost || st.RetryAfter != 50 {
		t.Fatalf("want wrong_host, retry in 50 s, got %+v", st)
	}
}

// A-01: the last three checks, and when the run of misses began.
func TestTheMonitorRemembersTheLastThreeChecks(t *testing.T) {
	m := newHealthMonitor()
	observeSeq(m, "truenas", t0, probeOK, probeOK, probeOK, probeNoAns)
	st := m.state("truenas", t0)
	if got := strings.Join(st.Recent, ","); got != "answered,answered,missed" {
		t.Fatalf("want the last three, oldest first, got %s", got)
	}
	if st.MissedSince == nil || !st.MissedSince.Equal(t0.Add(90*time.Second)) {
		t.Fatalf("one miss carries when it began, got %+v", st)
	}
	m.observe("truenas", probeOK, t0.Add(2*time.Minute))
	if st := m.state("truenas", t0); st.MissedSince != nil {
		t.Fatalf("an answer ends the run, got %+v", st)
	}
	if st := newHealthMonitor().state("x", t0); st.StartedAt.IsZero() || st.Recent == nil {
		t.Fatalf("never checked still says when Syndra started, with an empty list: %+v", st)
	}
}

// "Last answered" is the last SUCCESSFUL probe; null when none.
func TestLastAnsweredAtStaysPutAcrossAMiss(t *testing.T) {
	m := newHealthMonitor()
	observeSeq(m, "truenas", t0, probeNoAns)
	if st := m.state("truenas", t0); st.LastAnsweredAt != nil {
		t.Fatalf("a miss is not an answer, got %v", st.LastAnsweredAt)
	}
	observeSeq(m, "truenas", t0.Add(time.Minute), probeOK, probeNoAns, probeNoAns)
	st := m.state("truenas", t0)
	if st.LastAnsweredAt == nil || !st.LastAnsweredAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("last_answered_at is the answered check, got %v", st.LastAnsweredAt)
	}
	if !st.CheckedAt.Equal(t0.Add(2 * time.Minute)) {
		t.Fatalf("checked_at moves with each check, got %v", st.CheckedAt)
	}
	b, _ := json.Marshal(m.state("never", t0))
	if !strings.Contains(string(b), `"last_answered_at":null`) || !strings.Contains(string(b), `"state":"checking"`) {
		t.Fatalf("null on the wire when never answered, got %s", b)
	}
}

// A zero time on the wire is a real-looking year-1 moment to a screen.
func TestZeroTimesAreOmittedFromTheWire(t *testing.T) {
	b, _ := json.Marshal(HealthState{State: StateChecking})
	for _, k := range []string{"checked_at", "started_at", "since", "retry_after", "cause"} {
		if strings.Contains(string(b), k) {
			t.Fatalf("%s must be omitted when unset, got %s", k, b)
		}
	}
}

// Only the monitor's own probe counts (Kubernetes: only the kubelet's periodic
// probe counts toward failureThreshold). Pages and "Check now" read Health, and
// however many of them there are, the monitor does not move; one probe does.
func TestOnlyTheProbeMovesTheMonitor(t *testing.T) {
	m := monitor
	monitor = newHealthMonitor()
	t.Cleanup(func() { monitor = m })
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close() // a closed port
	signedAddon(t, url, "a-poll-secret")
	for range failureThreshold + 1 {
		Health(context.Background(), "truenas")
	}
	if st := HealthOf("truenas"); st.State != StateChecking || len(st.Recent) != 0 {
		t.Fatalf("live reads moved the monitor: %+v", st)
	}
	for range failureThreshold {
		_ = ProbeAll(context.Background())
	}
	if st := HealthOf("truenas"); st.State != StateAddonUnreachable || LastHealth("truenas").Why.Cause != CauseNoAnswer {
		t.Fatalf("the probe decides from checking and keeps its answer: %+v %+v", st, LastHealth("truenas"))
	}
}

// A target not registered is never probed, so its last health says why, as a
// live read does, rather than an unreached answer with no detail.
func TestLastHealthOfAnUnregisteredTargetSaysItIsNotRegistered(t *testing.T) {
	if h := LastHealth("no-such-target"); h.Outcome != OutcomeUnreached || !errors.Is(h.Err, ErrNotRegistered) {
		t.Fatalf("LastHealth = %+v, want unreached with ErrNotRegistered", h)
	}
}

// An answered lifecycle switch is in force at once: a Send right after "Make
// active" reads the monitor (the drain's addonState is HealthOf), and must not
// halt on the read_only the last probe saw. The card reads LastHealth.
func TestAnAnsweredLifecycleSwitchMovesTheMonitorAtOnce(t *testing.T) {
	m := monitor
	monitor = newHealthMonitor()
	t.Cleanup(func() { monitor = m })
	recorder(t, http.StatusOK)
	traceEvents(t, &[]string{})
	readOnly := probeOK
	readOnly.Lifecycle = "read_only"
	monitor.observe("truenas", readOnly, t0)

	if _, err := SetLifecycle(context.Background(), "truenas", "active", "done", "op-1"); err != nil {
		t.Fatal(err)
	}
	if st := HealthOf("truenas"); st.Lifecycle != "active" || !st.Answering() {
		t.Fatalf("the drain would still halt for maintenance: %+v", st)
	}
	if h := LastHealth("truenas"); h.Lifecycle != "active" {
		t.Fatalf("the Maintenance card would show %q", h.Lifecycle)
	}
}

// The two halves of one bound. An add-on's /health answers within 3 s while
// its app hangs (AUTHORING.md, GET /health; the kit's outage.hang), under
// probeTimeout, so a hanging app is named app_unreachable; a /health that
// outlasts the probe is the add-on not answering, addon_unreachable timeout,
// which is what the 8g staging run saw when the TrueNAS add-on's /health
// waited on a blackholed NAS (22 Nov 2026).
func TestAHealthSlowedByTheAppIsTheAppWithinTheBound(t *testing.T) {
	const addonHealthWithin = 3 * time.Second // AUTHORING.md's bound at the kit
	for name, tc := range map[string]struct {
		took  time.Duration
		state ReachState
		cause string
	}{
		"within the add-on's bound": {addonHealthWithin - 100*time.Millisecond, StateAppUnreachable, ""},
		"past the probe":            {probeTimeout + time.Second, StateAddonUnreachable, CauseTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			m := monitor
			monitor = newHealthMonitor()
			t.Cleanup(func() { monitor = m })
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-time.After(tc.took):
				case <-r.Context().Done():
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"reachable":false,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none"}`))
			}))
			t.Cleanup(srv.Close)
			signedAddon(t, srv.URL, "a-probe-secret")
			_ = ProbeAll(context.Background())
			// One probe's miss, as the monitor names it (an outage takes
			// failureThreshold of them).
			if state, cause := missOf(LastHealth("truenas")); state != tc.state || cause != tc.cause {
				t.Fatalf("a /health that took %v: got %s %q, want %s %q (%+v)", tc.took, state, cause, tc.state, tc.cause, LastHealth("truenas"))
			}
		})
	}
}

// read_refused's not_configured is Syndra's configuration, not what the pipe
// saw: a miss that carries it is the monitor's fault, never a cause it shows.
func TestAMissNamesOnlyThePipesCause(t *testing.T) {
	if st, cause := missOf(TargetHealth{Outcome: OutcomeUnreached, Why: Why{Reason: ReasonReadRefused, Cause: CauseNotConfigured}}); st != StateAddonUnreachable || cause != CauseFault {
		t.Fatalf("missOf = %s/%s, want addon_unreachable/fault", st, cause)
	}
	if _, cause := missOf(TargetHealth{Outcome: OutcomeUnreached, Why: Why{Reason: ReasonAddonUnreachable, Cause: CauseNoKey}}); cause != CauseNoKey {
		t.Fatalf("missOf dropped the pipe's cause: %s", cause)
	}
}

// The monitor keeps the last answered probe's version_check through a miss:
// the report a page counts held changes against while the add-on is not
// answering (design-version-check §14). The next answer replaces it.
func TestTheMonitorKeepsTheLastAnsweredVersionCheck(t *testing.T) {
	changed := probeOK
	changed.VersionCheck = VersionCheck{State: "changed", Functions: []VersionFunction{
		{Name: "user.update", Effect: "write", Verdict: "changed"},
	}}
	m := newHealthMonitor()
	observeSeq(m, "truenas", t0, changed, probeNoAns)
	if st := m.state("truenas", t0); st.VersionCheck.State != "changed" || len(st.VersionCheck.Functions) != 1 {
		t.Fatalf("a miss keeps the last answered report: %+v", st.VersionCheck)
	}
	m.observe("truenas", probeOK, t0.Add(time.Minute))
	if st := m.state("truenas", t0); st.VersionCheck.State == "changed" {
		t.Fatalf("the next answer replaces it: %+v", st.VersionCheck)
	}
}

// An answered probe whose version report differs from the last one releases
// the target's held changes at once (design-version-check §14): the add-on
// was updated, so the wait a hold sets no longer guards anything. The same
// report again, re-dated, releases nothing.
func TestAChangedVersionReportReleasesTheTargetsHolds(t *testing.T) {
	m, r := monitor, releaseVersionHolds
	monitor = newHealthMonitor()
	var released []string
	releaseVersionHolds = func(_ context.Context, target string) error {
		released = append(released, target)
		return nil
	}
	t.Cleanup(func() { monitor, releaseVersionHolds = m, r })
	var report atomic.Value // the add-on's version_check, as it answers it now
	report.Store(`{"state":"changed","checked_at":"2026-12-28T09:00:00Z","functions":[{"name":"user.update","effect":"write","verdict":"changed"}]}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":` + report.Load().(string) + `}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-release-secret")

	_ = ProbeAll(context.Background())
	if len(released) != 1 {
		t.Fatalf("the first answered report is a change: released %v", released)
	}
	report.Store(strings.Replace(report.Load().(string), "09:00:00", "09:00:30", 1))
	_ = ProbeAll(context.Background())
	if len(released) != 1 {
		t.Fatalf("the same report, re-dated, released %v", released)
	}
	report.Store(strings.Replace(report.Load().(string), `"verdict":"changed"`, `"verdict":"unchanged"`, 1))
	_ = ProbeAll(context.Background())
	if len(released) != 2 || released[1] != "truenas" {
		t.Fatalf("a changed report releases the target's holds: released %v", released)
	}
}

// A release that fails is tried again at the next probe: the monitor serves
// the new report but flags it unreleased, so the next answer is still a change. The release runs
// on its own budget, never what is left of the probe's.
func TestAFailedReleaseIsRetriedAtTheNextProbe(t *testing.T) {
	m, r := monitor, releaseVersionHolds
	monitor = newHealthMonitor()
	calls, fail := 0, true
	var budget time.Duration
	releaseVersionHolds = func(ctx context.Context, _ string) error {
		calls++
		if dl, ok := ctx.Deadline(); ok {
			budget = time.Until(dl)
		}
		if fail {
			return errors.New("the database is away")
		}
		return nil
	}
	t.Cleanup(func() { monitor, releaseVersionHolds = m, r })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":{"state":"changed","checked_at":"2026-12-28T09:00:00Z","functions":[{"name":"user.update","effect":"write","verdict":"changed"}]}}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-retry-secret")

	_ = ProbeAll(context.Background())
	if calls != 1 || budget <= probeTimeout {
		t.Fatalf("a changed report releases on its own budget: %d calls, %s left (probe %s)", calls, budget, probeTimeout)
	}
	if st := monitor.state("truenas", timeNow()); st.VersionCheck.State != "changed" || len(st.VersionCheck.Functions) != 1 {
		t.Fatalf("a failed release still serves the new report: %+v", st.VersionCheck)
	}
	fail = false
	_ = ProbeAll(context.Background())
	if calls != 2 {
		t.Fatalf("the same report after a failed release is still a change: %d calls", calls)
	}
	_ = ProbeAll(context.Background())
	if calls != 2 {
		t.Fatalf("released, the same report again releases nothing: %d calls", calls)
	}
}

// A stopped function is told once per hold (design-version-check §12.2, 9j.4):
// the monitor hands every observed record to the one emitter when an answered
// report changed, and only then. The emitter's store (audit_logs) says which
// records it has told already, so a restart's first probe hands them again.
// A failed read and an unread report hand nothing: an unread report clears
// nothing.
func TestAStoppedFunctionIsHandedToTheEmitterOncePerChangedReport(t *testing.T) {
	m, r, rec := monitor, releaseVersionHolds, recordFunctionHolds
	monitor = newHealthMonitor()
	releaseVersionHolds = func(context.Context, string) error { return nil }
	var told [][]db.FunctionHold
	var versions []string
	recordFunctionHolds = func(_ context.Context, target, version string, holds []db.FunctionHold) error {
		if target != "truenas" {
			t.Errorf("recorded for %q", target)
		}
		told, versions = append(told, holds), append(versions, version)
		return nil
	}
	t.Cleanup(func() { monitor, releaseVersionHolds, recordFunctionHolds = m, r, rec })
	// One field, one fact: a stopped function's schema is unchanged; observed alone says stopped.
	held := `{"state":"unchanged","version":"25.10.7","checked_at":"2026-12-28T09:00:00Z","functions":[{"name":"user.update","effect":"write","verdict":"unchanged",` +
		`"observed":[{"subject":"undertaker","detail":"user.update: asked locked: true, read locked: false","narrowed":false,"seen_at":"2026-12-28T08:35:12Z"},` +
		`{"subject":"kane","detail":"user.update: asked locked: true, read locked: false","narrowed":true,"seen_at":"2026-12-28T08:40:00Z"}]}]}`
	var report, answer atomic.Value
	report.Store(held)
	answer.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !answer.Load().(bool) {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":` + report.Load().(string) + `}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "a-held-secret")

	want := []db.FunctionHold{{Function: "user.update", Subject: "undertaker", SeenAt: "2026-12-28T08:35:12Z",
		Detail: "user.update: asked locked: true, read locked: false"},
		{Function: "user.update", Subject: "kane", SeenAt: "2026-12-28T08:40:00Z",
			Detail: "user.update: asked locked: true, read locked: false", Narrowed: true}}
	_ = ProbeAll(context.Background())
	if len(told) != 1 || !reflect.DeepEqual(told[0], want) || versions[0] != "25.10.7" {
		t.Fatalf("the first answered report hands its records: %+v %v", told, versions)
	}
	_ = ProbeAll(context.Background())
	if len(told) != 1 {
		t.Fatalf("the same report again hands nothing: %d", len(told))
	}
	answer.Store(false)
	_ = ProbeAll(context.Background())
	if len(told) != 1 {
		t.Fatalf("a failed read hands nothing: %d", len(told))
	}
	answer.Store(true)
	report.Store(`{"state":"unread","functions":[]}`)
	_ = ProbeAll(context.Background())
	if len(told) != 1 {
		t.Fatalf("an unread report hands nothing, so it clears nothing: %d", len(told))
	}
	// Fail closed (fix round 1, P2-c): a state absent or unknown is no read either.
	for _, r := range []string{`{"state":""}`, `{"functions":[]}`, `{"state":"later","functions":[]}`} {
		report.Store(r)
		_ = ProbeAll(context.Background())
		if len(told) != 1 {
			t.Fatalf("a report of no known state hands nothing, so it clears nothing (%s): %d", r, len(told))
		}
	}
	report.Store(held)
	monitor = newHealthMonitor() // a restart
	_ = ProbeAll(context.Background())
	if len(told) != 2 || !reflect.DeepEqual(told[1], want) {
		t.Fatalf("a fresh monitor hands the records again, for the store to dedupe: %+v", told)
	}
	// A schema changed is no stop: the verdict and state never make a hold.
	report.Store(`{"state":"changed","version":"25.10.7","functions":[{"name":"user.update","effect":"write","verdict":"changed"}]}`)
	_ = ProbeAll(context.Background())
	if len(told) != 3 || len(told[2]) != 0 {
		t.Fatalf("a changed schema with no record hands none, which clears the hold: %+v", told)
	}
}

// An emitter that fails is handed the records again at the next probe, as a
// failed release is: nothing told is lost to one database error.
func TestAFailedEmitIsRetriedAtTheNextProbe(t *testing.T) {
	m, r, rec := monitor, releaseVersionHolds, recordFunctionHolds
	monitor = newHealthMonitor()
	releaseVersionHolds = func(context.Context, string) error { return nil }
	calls, fail := 0, true
	recordFunctionHolds = func(context.Context, string, string, []db.FunctionHold) error {
		calls++
		if fail {
			return errors.New("the database is away")
		}
		return nil
	}
	t.Cleanup(func() { monitor, releaseVersionHolds, recordFunctionHolds = m, r, rec })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reachable":true,"product":"TrueNAS","lifecycle":"active","log_head":"h","credential_expiry":"none","version_check":{"state":"unchanged","functions":[{"name":"user.update","effect":"write","verdict":"unchanged","observed":[{"subject":"kane","detail":"d","narrowed":true,"seen_at":"2026-12-28T08:35:12Z"}]}]}}`))
	}))
	t.Cleanup(srv.Close)
	signedAddon(t, srv.URL, "an-emit-secret")

	_ = ProbeAll(context.Background())
	fail = false
	_ = ProbeAll(context.Background())
	_ = ProbeAll(context.Background())
	if calls != 2 {
		t.Fatalf("a failed emit is handed again once, then not: %d calls", calls)
	}
}

// Home's item for a stopped function reads one fact (design-version-check
// §12.2): any observed record. A record narrowed to one account leaves the
// report unchanged, and still counts: someone who left may keep access.
func TestAReportWithAnyRecordIsStopped(t *testing.T) {
	narrowed := VersionCheck{State: VerdictUnchanged, Functions: []VersionFunction{{Name: "user.update", Verdict: VerdictUnchanged,
		Observed: []ObservedRecord{{Subject: "kane", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}}}}}
	if !narrowed.Stopped() {
		t.Fatal("a narrowed record alone is a stopped function")
	}
	schema := VersionCheck{State: CheckChanged, Functions: []VersionFunction{{Name: "user.update", Verdict: "changed"}}}
	if schema.Stopped() {
		t.Fatal("a schema change with no record is not one: it has no Try again")
	}
}

// A record with no subject or no seen_at breaks the contract: never a real
// stop. It is dropped once, where health is decoded, so every reader agrees:
// the emitter, Stopped, Halts and the narrowed subjects.
func TestARecordWithNoSubjectOrSeenAtIsNoStop(t *testing.T) {
	bad := []ObservedRecord{{Subject: "", SeenAt: "2026-12-28T08:35:12Z"}, {Subject: "undertaker", SeenAt: ""}}
	only := healthWire{VersionCheck: VersionCheck{State: CheckUnchanged, Functions: []VersionFunction{
		{Name: "user.update", Verdict: VerdictUnchanged, Observed: bad},
	}}}.view("truenas", 200, Clock{}).VersionCheck
	if only.Stopped() || only.Halts() {
		t.Fatalf("malformed records alone stop nothing: %+v", only)
	}
	report := healthWire{VersionCheck: VersionCheck{Functions: []VersionFunction{{Name: "user.update", Observed: append(bad,
		ObservedRecord{Subject: "kane", SeenAt: "2026-12-28T08:40:00Z"})}}}}.view("truenas", 200, Clock{}).VersionCheck
	want := []db.FunctionHold{{Function: "user.update", Subject: "kane", SeenAt: "2026-12-28T08:40:00Z"}}
	if got := report.records(); !reflect.DeepEqual(got, want) {
		t.Fatalf("records: %+v", got)
	}
}
