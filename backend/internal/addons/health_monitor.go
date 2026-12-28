package addons

import (
	"context"
	"log"
	"math"
	"reflect"
	"sync"
	"time"
)

// The health monitor is the one owner of "reachable" (design §13.2): the drain,
// the member view, the roster and the pages all read its State and nothing
// else computes it.
//
// failureThreshold is a Kubernetes probe's default (about 90 s at the 30 s
// probe); its successThreshold default, 1, is one answer clearing an outage.
// From checking, one answer decides, but an outage takes the same three misses
// as from answering: a restart that probes an add-on not yet listening, or a
// NAS busy for one probe, is not an outage, and checking is the honest word
// until it is one (task #89).
const failureThreshold = 3

// ReachState is what the monitor can say of one target.
type ReachState string

const (
	// StateChecking: no probe answered yet, and fewer than failureThreshold
	// missed in a row. The first ProbeAll runs before the listener serves, so
	// an add-on that answers it is never seen here.
	StateChecking ReachState = "checking"
	// StateAnswering: the add-on answered its last probe with reachable true
	// (or has missed fewer than failureThreshold in a row since).
	StateAnswering ReachState = "answering"
	// StateAddonUnreachable: Syndra holds no usable answer from the add-on.
	StateAddonUnreachable ReachState = ReasonAddonUnreachable
	// StateAppUnreachable: the add-on answers and says it cannot read its app.
	StateAppUnreachable ReachState = ReasonAppUnreachable
)

// HealthState is the monitor's account of one target: design §13.2's
// {state, cause, since, checked_at, retry_after}, and A-01's check pips.
type HealthState struct {
	State ReachState `json:"state"`
	// Cause is addon_unreachable's (Unread): no_answer, wrong_host, timeout,
	// fault. Empty otherwise.
	Cause string `json:"cause,omitempty"`
	// Since is when the current state began, absent when it was already so at
	// the first probe: not observed, so not stated.
	Since *time.Time `json:"since,omitempty"`
	// CheckedAt is the latest probe, zero when none has run.
	CheckedAt time.Time `json:"checked_at,omitzero"`
	// RetryAfter is seconds until Syndra tries again, while unreachable: the
	// breaker's time left or the next probe, whichever is later.
	RetryAfter int `json:"retry_after,omitempty"`
	// LastAnsweredAt is the last probe answered with reachable true; null when
	// none has been since Syndra started.
	LastAnsweredAt *time.Time `json:"last_answered_at"`
	// Lifecycle is the add-on's own lifecycle from its last answer.
	Lifecycle string `json:"lifecycle,omitempty"`
	// Recent is the last three checks, oldest first: "answered" or "missed".
	Recent []string `json:"recent"`
	// MissedSince is the first miss of the current run, before it is an outage
	// ("Missed 1 check, 09:40").
	MissedSince *time.Time `json:"missed_since,omitempty"`
	// StartedAt is when this Syndra process started.
	StartedAt time.Time `json:"started_at,omitzero"`
	// VersionCheck is the last answered probe's version_check: the report a
	// page counts held changes against while the add-on is not answering
	// (design-version-check §14). Never sent: health carries version_check.
	VersionCheck VersionCheck `json:"-"`
	// LastMiss is the class of the last probe when it missed (missOf), empty
	// when none has, and LastMissCause its cause. Never sent: the drain's
	// halt reads them.
	LastMiss      ReachState `json:"-"`
	LastMissCause string     `json:"-"`
}

// Answering says the target is reachable: the one test every reader makes.
func (s HealthState) Answering() bool { return s.State == StateAnswering }

type healthRecord struct {
	state       ReachState
	cause       string
	since       time.Time // zero: not observed
	checkedAt   time.Time
	retryAt     time.Time
	answeredAt  time.Time
	misses      int
	firstMissAt time.Time
	lifecycle   string
	checked     VersionCheck // the last answered probe's version_check
	unreleased  bool         // checked changed but its release failed (markUnreleased)
	recent      []string
	last        TargetHealth // the last probe's answer (LastHealth)
}

// healthMonitor holds every target's state in memory. Nothing is persisted: a
// restart probes once before it serves (ProbeAll in main), so it does not
// forget for longer than one probe.
type healthMonitor struct {
	mu        sync.Mutex
	records   map[string]*healthRecord
	writers   map[string]chan struct{} // writer's one slot per target
	startedAt time.Time
}

func newHealthMonitor() *healthMonitor {
	return &healthMonitor{records: map[string]*healthRecord{}, writers: map[string]chan struct{}{}, startedAt: time.Now().UTC()}
}

// monitor is fed by the probe (probe, from ProbeAll), by Try again's answered
// reads (Recheck), and by one write: SetLifecycle's answered switch
// (setLifecycle), so the switch is in force at once rather than after the
// next probe.
var monitor = newHealthMonitor()

// writer takes target's one writer: the read, observe and releaseIfChanged
// run under it as one step (lockedRead), in probe and Recheck alike, so an older read
// never lands after a newer one and what follows a changed report runs once
// per change. A one-slot channel, not a mutex, so the wait ends with ctx;
// false when it does.
func (m *healthMonitor) writer(ctx context.Context, target string) (unlock func(), ok bool) {
	m.mu.Lock()
	slot := m.writers[target]
	if slot == nil {
		slot = make(chan struct{}, 1)
		m.writers[target] = slot
	}
	m.mu.Unlock()
	select {
	case slot <- struct{}{}:
		return func() { <-slot }, true
	case <-ctx.Done():
		return nil, false
	}
}

// observe folds one probe into the target's state. A probe answered with
// reachable true is a success; answered with false is app_unreachable; any
// other is addon_unreachable with Unread's cause (an open breaker's is the
// cause that opened it).
//
// It reports whether a success's version report differs from the last one
// kept, or a change whose release failed is still owed (markUnreleased): the
// one place a change of report is seen (design-version-check §14). checked_at
// is left out: it is re-dated to this clock on every probe (dated).
func (m *healthMonitor) observe(target string, h TargetHealth, at time.Time) (reportChanged bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.records[target]
	if r == nil {
		r = &healthRecord{state: StateChecking}
		m.records[target] = r
	}
	r.checkedAt, r.last = at, h
	ok := h.Answered()
	result := "missed"
	if ok {
		result = "answered"
	}
	r.recent = append(r.recent, result)
	if len(r.recent) > failureThreshold {
		r.recent = r.recent[len(r.recent)-failureThreshold:]
	}

	next, cause := StateAnswering, ""
	if ok {
		r.misses, r.firstMissAt, r.answeredAt, r.lifecycle = 0, time.Time{}, at, h.Lifecycle
		before, now := r.checked, h.VersionCheck
		before.CheckedAt, now.CheckedAt = "", ""
		reportChanged = !reflect.DeepEqual(before, now) || r.unreleased
		r.checked, r.unreleased = h.VersionCheck, false
	} else {
		if r.misses == 0 {
			r.firstMissAt = at
		}
		r.misses++
		next, cause = missOf(h)
		r.retryAt = at.Add(max(probeInterval, time.Duration(h.Why.RetryAfter)*time.Second))
		if (r.state == StateAnswering || r.state == StateChecking) && r.misses < failureThreshold {
			next, cause = r.state, ""
		}
	}
	if next == r.state && cause == r.cause {
		return reportChanged
	}
	switch {
	case r.state == StateChecking:
		r.since = time.Time{}
	case r.state == StateAnswering:
		r.since = r.firstMissAt
	case next == StateAnswering, next != r.state:
		r.since = at
	}
	errorType := cause
	if errorType == "" && next != StateAnswering {
		errorType = string(next)
	}
	// One line per change, OpenTelemetry's error.type the cause.
	log.Printf("[ADDON-HEALTH] %s: %s -> %s error.type=%s", target, r.state, next, errorType)
	r.state, r.cause = next, cause
	return reportChanged
}

// markUnreleased flags a changed report whose release failed, so the next
// answered probe is a change again while the new report is still the one
// served: what probe does when the release the change asks for fails.
func (m *healthMonitor) markUnreleased(target string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.records[target]; r != nil {
		r.unreleased = true
	}
}

// setLifecycle records a lifecycle the add-on has just accepted. Without it a
// Send right after "Make active" still halted on the old state, for up to one
// probe interval. Reach is the probe's alone, so only the lifecycle moves, and
// a target never probed has nothing to correct.
func (m *healthMonitor) setLifecycle(target, state string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.records[target]; r != nil {
		r.lifecycle, r.last.Lifecycle = state, state
	}
}

// missOf is a failed probe's state and cause.
func missOf(h TargetHealth) (ReachState, string) {
	switch {
	case h.Outcome == OutcomeSucceeded, h.Why.Reason == ReasonAppUnreachable:
		return StateAppUnreachable, ""
	case h.Why.Reason == ReasonAddonUnreachable && h.Why.Cause != "":
		// Only addon_unreachable's causes are the pipe's; read_refused's
		// not_configured is not one of the monitor's.
		return StateAddonUnreachable, h.Why.Cause
	}
	return StateAddonUnreachable, CauseFault
}

func (m *healthMonitor) state(target string, now time.Time) HealthState {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.records[target]
	if r == nil {
		return HealthState{State: StateChecking, Recent: []string{}, StartedAt: m.startedAt}
	}
	st := HealthState{State: r.state, Cause: r.cause, CheckedAt: r.checkedAt, Lifecycle: r.lifecycle, VersionCheck: r.checked,
		StartedAt: m.startedAt, Recent: append([]string{}, r.recent...)}
	if !r.since.IsZero() {
		since := r.since
		st.Since = &since
	}
	if !r.answeredAt.IsZero() {
		answered := r.answeredAt
		st.LastAnsweredAt = &answered
	}
	if r.misses > 0 {
		missed := r.firstMissAt
		st.MissedSince = &missed
		st.LastMiss, st.LastMissCause = missOf(r.last)
	}
	if !st.Answering() && r.retryAt.After(now) {
		st.RetryAfter = int(math.Ceil(r.retryAt.Sub(now).Seconds()))
	}
	return st
}

func (m *healthMonitor) last(target string) TargetHealth {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.records[target]; r != nil {
		return r.last
	}
	return TargetHealth{Outcome: OutcomeUnreached}
}

// HealthOf is the monitor's State of a target (design §13.2).
func HealthOf(target string) HealthState { return monitor.state(target, timeNow().UTC()) }

// ProbeAll reads every registered target's health once, in parallel, each
// read bounded by probeTimeout (lockedRead): one dead add-on costs its own
// 5 s, not everyone's. main runs it once before the listener serves, then
// every probeInterval.
func ProbeAll(ctx context.Context) error {
	var wg sync.WaitGroup
	for _, reg := range Registered() {
		wg.Go(func() { probe(ctx, reg.Target) })
	}
	wg.Wait()
	return nil
}

// ProbeInterval is the monitor's period, for main's runner.
func ProbeInterval() time.Duration { return probeInterval }
