package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
)

// The operator's health read carries the confirmed answer beside the live one,
// on both paths: one failed read is not an outage, and the page must be able to
// say which it is looking at.
func TestTargetHealthCarriesTheConfirmedState(t *testing.T) {
	health, healthOf, anchor := addonsLastHealth, addonsHealthOf, dbGetLogAnchor
	t.Cleanup(func() { addonsLastHealth, addonsHealthOf, dbGetLogAnchor = health, healthOf, anchor })
	dbGetLogAnchor = func(context.Context, string) (db.LogAnchor, bool, error) { return db.LogAnchor{}, false, nil }
	since := time.Date(2026, 10, 14, 9, 40, 0, 0, time.UTC)

	creds := addonsTransportCredentials
	t.Cleanup(func() { addonsTransportCredentials = creds })
	addonsTransportCredentials = func() []addons.TransportCredential { return nil }

	for _, tc := range []struct {
		name   string
		live   addons.TargetHealth
		state  addons.HealthState
		status string
	}{
		{"answering", addons.TargetHealth{Reachable: true, Outcome: addons.OutcomeSucceeded},
			addons.HealthState{State: addons.StateAnswering, CheckedAt: since}, "answering"},
		{"down", addons.TargetHealth{Outcome: addons.OutcomeUnreached, Err: errors.New("no route")},
			addons.HealthState{State: addons.StateAddonUnreachable, Cause: addons.CauseNoAnswer, CheckedAt: since.Add(time.Minute), Since: &since}, "addon_unreachable"},
	} {
		addonsLastHealth = func(string) addons.TargetHealth { return tc.live }
		addonsHealthOf = func(string) addons.HealthState { return tc.state }

		r := httptest.NewRequest(http.MethodGet, "/api/v1/targets/truenas/health", nil)
		r.SetPathValue("target", "truenas")
		rr := httptest.NewRecorder()
		handleTargetHealth(rr, r)

		var body struct {
			Health addons.HealthState `json:"health"`
			Status string             `json:"status"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if body.Health.State != tc.state.State || body.Health.Cause != tc.state.Cause {
			t.Errorf("%s: want health %s, got %s (%s)", tc.name, tc.state.State, body.Health.State, rr.Body.String())
		}
		if body.Status != tc.status {
			t.Errorf("%s: the system page reads the same ranked status as the roster, want %s, got %q", tc.name, tc.status, body.Status)
		}
		if tc.state.Since != nil && (body.Health.Since == nil || !body.Health.Since.Equal(since)) {
			t.Errorf("%s: an outage carries when it began: %s", tc.name, rr.Body.String())
		}
	}
}

// The roster's status is the monitor's state and nothing ranks over it
// (design §13.2): a key that does not load is the monitor's no_key, an
// open breaker is the cause that opened it.
func TestTheRosterStatusIsTheMonitorsState(t *testing.T) {
	for _, st := range []addons.ReachState{addons.StateAnswering, addons.StateAddonUnreachable, addons.StateAppUnreachable, addons.StateChecking} {
		s := targetSummary{TransportStatus: "error", CircuitOpen: true, Health: addons.HealthState{State: st}}
		if got := targetStatus(s); got != string(st) {
			t.Errorf("want %s, got %s", st, got)
		}
	}
}

// The page's poll reads the monitor's last probe and never the add-on; only
// "Check now" (?fresh=true) reads live (design §13.2).
func TestThePagePollNeverReadsTheAddon(t *testing.T) {
	live, last, anchor := addonsHealth, addonsLastHealth, dbGetLogAnchor
	t.Cleanup(func() { addonsHealth, addonsLastHealth, dbGetLogAnchor = live, last, anchor })
	dbGetLogAnchor = func(context.Context, string) (db.LogAnchor, bool, error) { return db.LogAnchor{}, false, nil }
	reads := 0
	addonsHealth = func(context.Context, string) addons.TargetHealth {
		reads++
		return addons.TargetHealth{Reachable: true, Outcome: addons.OutcomeSucceeded}
	}
	addonsLastHealth = func(string) addons.TargetHealth {
		return addons.TargetHealth{Reachable: true, Outcome: addons.OutcomeSucceeded}
	}
	for _, url := range []string{"/api/v1/targets/truenas/health", "/api/v1/targets/truenas/health?fresh=true"} {
		r := httptest.NewRequest(http.MethodGet, url, nil)
		r.SetPathValue("target", "truenas")
		handleTargetHealth(httptest.NewRecorder(), r)
	}
	if reads != 1 {
		t.Fatalf("want one live read, for Check now only; got %d", reads)
	}
}

// A "Check now" answer says it is live, reachable or not, so a live reading
// that differs from the monitor's can be told apart; a poll's never does.
func TestALiveHealthReadSaysItIsLive(t *testing.T) {
	live, last, healthOf, anchor := addonsHealth, addonsLastHealth, addonsHealthOf, dbGetLogAnchor
	t.Cleanup(func() { addonsHealth, addonsLastHealth, addonsHealthOf, dbGetLogAnchor = live, last, healthOf, anchor })
	dbGetLogAnchor = func(context.Context, string) (db.LogAnchor, bool, error) { return db.LogAnchor{}, false, nil }
	addonsHealthOf = func(string) addons.HealthState { return addons.HealthState{State: addons.StateAddonUnreachable} }
	addonsLastHealth = func(string) addons.TargetHealth { return addons.TargetHealth{Outcome: addons.OutcomeUnreached} }
	for _, now := range []addons.TargetHealth{
		{Reachable: true, Outcome: addons.OutcomeSucceeded},
		{Outcome: addons.OutcomeUnreached, Err: errors.New("no route")},
	} {
		addonsHealth = func(context.Context, string) addons.TargetHealth { return now }
		for url, want := range map[string]bool{"/api/v1/targets/truenas/health": false, "/api/v1/targets/truenas/health?fresh=true": true} {
			r := httptest.NewRequest(http.MethodGet, url, nil)
			r.SetPathValue("target", "truenas")
			rr := httptest.NewRecorder()
			handleTargetHealth(rr, r)
			var body struct {
				Live   bool               `json:"live"`
				Health addons.HealthState `json:"health"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Live != want || body.Health.State != addons.StateAddonUnreachable {
				t.Errorf("%s (reachable %v): live %v want %v, health %s: %s", url, now.Reachable, body.Live, want, body.Health.State, rr.Body.String())
			}
		}
	}
}

// The system page's health read carries the waiting-removals count while the
// version hold halts the send (slice 9g), whether or not the add-on answered
// this read: one missed probe leaves the monitor answering and the hold
// standing. It counts from the monitor's state the route already read, and
// carries no member when nobody waits.
func TestTargetHealthCarriesTheWaitingRemovals(t *testing.T) {
	health, healthOf, anchor, removals := addonsLastHealth, addonsHealthOf, dbGetLogAnchor, propagationWaitingRemovals
	t.Cleanup(func() {
		addonsLastHealth, addonsHealthOf, dbGetLogAnchor, propagationWaitingRemovals = health, healthOf, anchor, removals
	})
	held := addons.HealthState{State: addons.StateAnswering, HoldsApply: true}
	dbGetLogAnchor = func(context.Context, string) (db.LogAnchor, bool, error) { return db.LogAnchor{}, false, nil }
	monitorReads := 0
	addonsHealthOf = func(string) addons.HealthState { monitorReads++; return held }
	for _, answered := range []bool{true, false} {
		addonsLastHealth = func(string) addons.TargetHealth {
			if !answered {
				return addons.TargetHealth{Outcome: addons.OutcomeUnreached,
					Why: addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseNoAnswer}}
			}
			return addons.TargetHealth{Reachable: true, Outcome: addons.OutcomeSucceeded}
		}
		for _, n := range []int{2, 0} {
			propagationWaitingRemovals = func(_ context.Context, st addons.HealthState, _ string) (int, error) {
				if !st.HoldsApply {
					t.Errorf("counted from %+v, not the state the route read", st)
				}
				return n, nil
			}
			r := httptest.NewRequest(http.MethodGet, "/api/v1/targets/truenas/health", nil)
			r.SetPathValue("target", "truenas")
			rr := httptest.NewRecorder()
			monitorReads = 0
			handleTargetHealth(rr, r)
			if monitorReads != 1 {
				t.Errorf("answered %v: the monitor was read %d times; once, so the count and the health agree", answered, monitorReads)
			}
			var body map[string]any
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			got, present := body["waiting_removals"]
			if (n > 0) != present || (present && got != float64(n)) {
				t.Errorf("answered %v, %d waiting: waiting_removals %v (present %t): %s", answered, n, got, present, rr.Body)
			}
		}
	}
}
