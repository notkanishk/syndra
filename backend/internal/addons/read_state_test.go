package addons

import (
	"context"
	"errors"
	"testing"
	"time"
)

// While the monitor holds the add-on unreachable, every read answers no copy
// with the monitor's why, and nothing is dialed (design §13.2); the probe
// alone still dials, so it is what finds the add-on back.
func TestAHeldAddonIsAnsweredWithoutDialing(t *testing.T) {
	m := monitor
	monitor = newHealthMonitor()
	t.Cleanup(func() { monitor = m })
	got := addonAnswering(t, "reach.json")

	t0 := time.Now().UTC()
	for i := range failureThreshold {
		monitor.observe("truenas", TargetHealth{Outcome: OutcomeUnreached, Why: Why{Reason: ReasonAddonUnreachable, Cause: CauseTimeout}}, t0.Add(time.Duration(i)*time.Second))
	}
	r := ReadReach(context.Background(), "truenas", false)
	if got.path != "" {
		t.Fatalf("a held add-on was dialed: %s %s", got.method, got.path)
	}
	if r.Read.State != ReadNone || r.Read.Reason != ReasonAddonUnreachable || r.Read.Cause != CauseTimeout || r.Groups != nil {
		t.Fatalf("want no copy with the monitor's why, got %+v", r)
	}
	if s, read := ReadSettings(context.Background(), "truenas"); s != nil || !read.None() || got.path != "" {
		t.Fatalf("settings too: %v %+v, dialed %q", s, read, got.path)
	}

	probe(context.Background(), "truenas")
	if got.path != "/health" {
		t.Fatalf("the probe must still dial, got %q", got.path)
	}
}

// ReadOf is the one writer of `read`: a zero or missing taken_at is no copy,
// current is now, and a stale copy is kept with Syndra's word for its reason.
func TestReadOfDatesOnlyAReading(t *testing.T) {
	at := time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	retry := 9
	for _, tc := range []struct {
		name       string
		o          *Observation
		state, why string
		retryAfter int
		dated      bool
	}{
		{"nothing", nil, ReadNone, ReasonAddonUnreachable, 0, false},
		{"zero date", &Observation{Current: true}, ReadNone, ReasonAddonUnreachable, 0, false},
		// An undated copy is no reading, but a body that says cooldown is
		// still a cooldown, with its wait: the read and the skip agree.
		{"undated cooldown", &Observation{Stale: &Stale{Reason: StaleCooldown, RetryAfter: &retry}}, ReadNone, ReasonCooldown, 9, false},
		{"undated busy", &Observation{Stale: &Stale{Reason: "busy", RetryAfter: &retry}}, ReadNone, ReasonAddonUnreachable, 0, false},
		{"now", &Observation{TakenAt: at, Current: true}, ReadNow, "", 0, true},
		{"app down", &Observation{TakenAt: at, Stale: &Stale{Reason: "unreachable"}}, ReadKept, ReasonAppUnreachable, 0, true},
		{"cooldown", &Observation{TakenAt: at, Stale: &Stale{Reason: StaleCooldown, RetryAfter: &retry}}, ReadKept, ReasonCooldown, 9, true},
		{"cached", &Observation{TakenAt: at, Stale: &Stale{Reason: "cached"}}, ReadKept, ReasonCached, 0, true},
		{"busy", &Observation{TakenAt: at, Stale: &Stale{Reason: "busy", RetryAfter: &retry}}, ReadKept, ReasonBusy, 9, true},
		{"unchecked", &Observation{TakenAt: at, Stale: &Stale{Reason: "unchecked"}}, ReadKept, ReasonUnchecked, 0, true},
		// A reply that says current and unchecked breaks the contract's
		// invariant; unchecked wins, because current cannot vouch for a read
		// through a function the add-on no longer knows.
		{"current but unchecked", &Observation{TakenAt: at, Current: true, Stale: &Stale{Reason: "unchecked"}}, ReadKept, ReasonUnchecked, 0, true},
	} {
		s := ReadOf(tc.o, Why{})
		if s.State != tc.state || s.Reason != tc.why || s.RetryAfter != tc.retryAfter || (s.TakenAt != nil) != tc.dated {
			t.Errorf("%s: %+v", tc.name, s)
		}
	}
}

// A value the add-on could not be asked about is refused, never saved
// unchecked (design §13.3, owner Q2): ResolvesValue fails closed with the why.
func TestAValueThatCannotBeCheckedIsRefused(t *testing.T) {
	addonServingStatus(t, 503, []byte(`{"type":"urn:syndra:addon:error:TARGET_UNREADABLE","title":"x","status":503,"code":"TARGET_UNREADABLE","retry":"backoff"}`))
	_, err := ResolvesValue(context.Background(), "truenas", "group", "lab_makers")
	var nr NotRead
	if !errors.As(err, &nr) || nr.Why.Reason != ReasonAppUnreachable {
		t.Fatalf("want NotRead app_unreachable, got %v", err)
	}
}

// A system that may not be asked, with no manifest, the monitor silent and
// its breaker open, is answered as what opened the breaker with the time
// left (WhyNoManifest); with the breaker closed, the add-on unreachable.
func TestWhyNoManifestNamesAnOpenBreaker(t *testing.T) {
	m := monitor
	monitor = newHealthMonitor()
	t.Cleanup(func() { monitor = m })
	addonAnswering(t, "reach.json")
	withBreaker(t, 1, time.Hour)

	if got := WhyNoManifest("truenas"); got != (Why{Reason: ReasonAddonUnreachable}) {
		t.Fatalf("closed breaker, silent monitor: got %+v", got)
	}
	a, _ := Get("truenas")
	a.br.record(timeNow(), CallResponse{Outcome: OutcomeIndeterminate})
	got := WhyNoManifest("truenas")
	if got.Reason != ReasonAddonUnreachable || got.Cause != CauseTimeout || got.RetryAfter < 3500 {
		t.Fatalf("open breaker: want its opener with the time left, got %+v", got)
	}
}

// A read through a function the add-on's app changed is shown, dated, as a
// kept copy marked unchecked (design-version-check §6.1); asked why it is not
// a reading, it is addon_outdated, never its note as a function list.
func TestAnUncheckedReadIsKeptAndOutdated(t *testing.T) {
	at := time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	s := ReadOf(&Observation{TakenAt: at, Stale: &Stale{Reason: "unchecked", Note: "TrueNAS changed user.query."}}, Why{})
	if s.State != ReadKept || s.Reason != ReasonUnchecked || s.TakenAt == nil || s.Detail != "TrueNAS changed user.query." {
		t.Fatalf("want kept, unchecked, dated, the add-on's note: %+v", s)
	}
	if why := s.Why(); why.Reason != ReasonAddonOutdated || why.Cause != CauseUnchecked || why.Detail != "" {
		t.Fatalf("an unchecked copy is not a reading because the add-on is behind, said as unchecked (9h): %+v", why)
	}
}

// A body's retry_after is kept as a Retry-After header is: at most an hour
// (maxRetryAfter), so no add-on's word holds a change for longer.
func TestAStaleRetryAfterIsBounded(t *testing.T) {
	at := time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	for given, want := range map[int]int{600: 600, maxRetryAfter + 1: maxRetryAfter, -5: 0} {
		if s := ReadOf(&Observation{TakenAt: at, Stale: &Stale{Reason: ReasonUnchecked, RetryAfter: &given}}, Why{}); s.RetryAfter != want {
			t.Errorf("retry_after %d kept as %d, want %d", given, s.RetryAfter, want)
		}
	}
}

// A plan that says current and carries an unchecked stale is refused: nothing
// may be concluded from it, whatever `current` claims (task 9g).
func TestACurrentPlanMarkedUncheckedIsRefused(t *testing.T) {
	at := time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	r := PlanResult{Outcome: OutcomeSucceeded, Current: true, TakenAt: at, Stale: &Stale{Reason: ReasonUnchecked}}
	read, err := r.Read()
	var nr NotRead
	if !errors.As(err, &nr) || nr.Why.Reason != ReasonAddonOutdated || read.Reason != ReasonUnchecked {
		t.Fatalf("want NotRead addon_outdated from a current-but-unchecked plan, got %+v, %v", read, err)
	}
}
