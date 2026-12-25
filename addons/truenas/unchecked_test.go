package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 9f (design-version-check §6.1): a read through a changed function is shown,
// never concluded from: current false, stale.reason unchecked, the function
// named in the note. Until 9d the verdict is the release gate's (verdictOf),
// so an untested major makes every function changed.

func TestAReadThroughAChangedFunctionIsUnchecked(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups, version: "27.10.0"})
	s.nas.version = "27.10.0"

	// Read now, its copy, then a fresh ask inside the cooldown: the copy keeps its wait.
	for i, path := range []string{"/subjects?fresh=true", "/subjects", "/subjects?fresh=true"} {
		rr := httptest.NewRecorder()
		s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, path, nil), nil)
		var got SubjectsResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
		}
		if got.Current || got.Stale == nil || got.Stale.Reason != "unchecked" || !strings.Contains(got.Stale.Note, "user.query") {
			t.Errorf("%s: current %v, stale %+v; want current false, unchecked, naming user.query", path, got.Current, got.Stale)
		}
		if i == 2 && (got.Stale == nil || got.Stale.RetryAfter < 1) {
			t.Errorf("inside the cooldown: stale %+v; an unchecked copy still says when to ask again", got.Stale)
		}
		// The check's own reads (system.version, auth.me, on the reconnect) are not functions it judges.
		if got.Stale != nil && (strings.Contains(got.Stale.Note, "system.version") || strings.Contains(got.Stale.Note, "auth.me")) {
			t.Errorf("%s: %q names a read of the check's own", path, got.Stale.Note)
		}
		if got.TakenAt == "" {
			t.Errorf("%s: an unchecked read keeps the moment it was taken", path)
		}
	}
}

func TestAReadThroughUnchangedFunctionsStaysCurrent(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups})
	rr := httptest.NewRecorder()
	s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, "/subjects?fresh=true", nil), nil)
	var got SubjectsResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if !got.Current || got.Stale != nil {
		t.Errorf("current %v, stale %+v; a tested version's read is current", got.Current, got.Stale)
	}
}

// A version not read yet is unread, not changed: 9d answers it busy; until
// then its reads stay as they were.
func TestAReadOnAVersionNotReadIsNotUnchecked(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups, refuse: map[string]string{"system.version": "no"}})
	s.nas.version, s.nas.probed = "", false
	rr := httptest.NewRecorder()
	s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, "/subjects?fresh=true", nil), nil)
	var got SubjectsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK || s.nas.Version() != "" {
		t.Fatalf("%d %s, version %q", rr.Code, rr.Body, s.nas.Version())
	}
	if got.Stale != nil && got.Stale.Reason == "unchecked" {
		t.Errorf("stale %+v; a version not read marks nothing unchecked", got.Stale)
	}
}

func TestAPlanThroughAChangedFunctionIsUnchecked(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups, version: "27.10.0"})
	s.nas.version = "27.10.0"
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	var got PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if got.Current || got.Stale == nil || got.Stale.Reason != "unchecked" || !strings.Contains(got.Stale.Note, "user.query") {
		t.Errorf("current %v, stale %+v; want current false, unchecked, naming user.query", got.Current, got.Stale)
	}
}

func TestACollectorRunOverAChangedFunctionWritesNoPointAndHoldsTheWatermark(t *testing.T) {
	s, nas, at := statsServer(t)
	s.collectStatsOnce(t.Context()) // 9 Nov, tested: collected
	since := day0.Add(-time.Hour)
	before := map[string]int{}
	for _, m := range []string{metricSessions, metricUsedBytes, metricHomeBytes} {
		_, points, _ := allStats(t, s, m, since)
		before[m] = len(points)
	}

	nas.mu.Lock()
	nas.version = "27.10.0" // every function changed, as the reconnect reads it
	nas.mu.Unlock()
	s.nas.mu.Lock()
	s.nas.version = "27.10.0"
	s.nas.mu.Unlock()
	nas.connect(day0.Add(24*time.Hour), "rey_mysterio", "main", "unchecked")
	*at = day0.Add(26 * time.Hour) // 10 Nov
	s.collectStatsOnce(t.Context())

	for _, m := range []string{metricSessions, metricUsedBytes, metricHomeBytes} {
		page, points, _ := allStats(t, s, m, since)
		if page.Watermark != "2026-11-09T00:00:00+05:30" {
			t.Errorf("%s: over a changed function the watermark moved to %s", m, page.Watermark)
		}
		if len(points) != before[m] {
			t.Errorf("%s: %d points, was %d; an unchecked run writes none", m, len(points), before[m])
		}
	}
}

// The copy served when the NAS cannot be read now is still the unchecked read.
func TestAnUncheckedCopyServedInAnOutageStaysUnchecked(t *testing.T) {
	f := &fresher{cooldown: time.Nanosecond}
	_, _, _ = f.read(t.Context(), "k", true, func(ctx context.Context) (any, time.Time, error) {
		noteUnchecked(ctx, "user.query")
		return "accounts", time.Now(), nil
	})
	time.Sleep(time.Millisecond)
	_, obs, err := f.read(t.Context(), "k", true, func(context.Context) (any, time.Time, error) {
		return nil, time.Time{}, ErrTargetUnreachable
	})
	if err != nil || obs.Current || obs.Stale == nil || obs.Stale.Reason != "unchecked" {
		t.Errorf("err %v, observed %+v; the outage's copy is the unchecked read", err, obs)
	}
}
