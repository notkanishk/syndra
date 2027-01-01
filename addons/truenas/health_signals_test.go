package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"syndra/addons/truenas/compat"
)

// The three states of a credential's expiry, and why an absent date is not one
// of them.
//
// A key that genuinely has no expiry and a key whose expiry nobody recorded are
// the same empty field, and only the second is a problem — one that surfaces as
// an outage nobody can explain, on a day nobody chose. So the add-on reports
// which of the three it is and never leaves the surface to guess.
func TestHealthDistinguishesNoExpiryFromAnUnrecordedOne(t *testing.T) {
	for name, tc := range map[string]struct {
		expiry  time.Time
		never   bool
		want    string
		hasDate bool
	}{
		"a date the operator recorded": {expiry: time.Now().Add(24 * time.Hour), want: "set", hasDate: true},
		"a key issued without one":     {never: true, want: "none"},
		"nobody said either way":       {want: "unrecorded"},
	} {
		t.Run(name, func(t *testing.T) {
			s := healthServer(t)
			s.keyExpiry, s.keyNeverExpires = tc.expiry, tc.never

			var h Health
			decodeHealth(t, s, &h)

			if h.CredentialExpiry != tc.want {
				t.Errorf("credential_expiry = %q, want %q", h.CredentialExpiry, tc.want)
			}
			if (h.CredentialExpiresAt != nil) != tc.hasDate {
				t.Errorf("credential_expires_at present = %v, want %v", h.CredentialExpiresAt != nil, tc.hasDate)
			}
		})
	}
}

// A share list that could not be read is reported as unreadable, never as
// "nothing is unaudited".
//
// The whole value of putting this on health is that an operator learns SMB
// auditing is off WITHOUT running an activity report — so the one thing it must
// never do is answer the question wrongly when it could not look. Both live
// shares on the deployment this was written against have auditing off, which
// means member activity reports there can only ever come back empty.
func TestHealthSaysWhetherTheShareListCouldBeRead(t *testing.T) {
	t.Run("a target that answers", func(t *testing.T) {
		s := healthServer(t)
		var h Health
		decodeHealth(t, s, &h)
		if !h.ResourcesReadable {
			t.Error("a reachable target's share list was reported unreadable")
		}
	})

	t.Run("a target that does not answer", func(t *testing.T) {
		s := healthServer(t)
		// A NAS that cannot connect at all: the read fails rather than
		// returning an empty list, and the two must not look the same.
		s.nas = newNAS(func() (rpc, error) { return nil, errors.New("dial: no route to host") })

		var h Health
		decodeHealth(t, s, &h)
		if h.ResourcesReadable {
			t.Error("an unreachable target reported its share list as readable")
		}
		if len(h.UnauditedResources) != 0 {
			t.Error("shares were listed from a target that never answered")
		}
	})
}

func healthServer(t *testing.T) *server {
	t.Helper()
	s, _ := applyServer(t, `[]`)
	return s
}

func decodeHealth(t *testing.T, s *server, into *Health) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleHealth(rec, httptest.NewRequest(http.MethodGet, "/health", nil), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
		t.Fatal(err)
	}
}

// hungRPC is a NAS that answers nothing until released: a blackholed address,
// where a dial or a call waits out its own timeout rather than failing.
type hungRPC struct{ release chan struct{} }

func (h hungRPC) Call(string, int64, any) (json.RawMessage, error) {
	<-h.release
	return nil, errors.New("read tcp: i/o timeout")
}
func (hungRPC) Close() error { return nil }

// healthInTime is decodeHealth with its own deadline: a /health that hangs
// fails here, with an assertion, rather than at the go test timeout.
func healthInTime(t *testing.T, s *server) Health {
	t.Helper()
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleHealth(rec, httptest.NewRequest(http.MethodGet, "/health", nil), nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(healthReachWithin + time.Second):
		t.Fatalf("/health took over %v", healthReachWithin+time.Second)
	}
	var h Health
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	return h
}

// A NAS that hangs is unreachable, and /health says so within its bound,
// however long the dial or the call would wait (the 8g staging run, 22 Nov
// 2026: a blackholed NAS made /health outlast the backend's 5 s probe, which
// then blamed the add-on). Twice in a row: the second /health must not wait
// behind the first's dial, still hanging. Its clock is a minute behind, so
// the login is no recent answer (recentReadCounts).
func TestHealthAnswersInTimeWhenTheNASHangs(t *testing.T) {
	for name, hangDial := range map[string]bool{"the dial hangs": true, "the session's call hangs": false} {
		t.Run(name, func(t *testing.T) {
			s := healthServer(t)
			hung := hungRPC{make(chan struct{})}
			t.Cleanup(func() { close(hung.release) })
			s.nas = newNAS(func() (rpc, error) {
				if hangDial {
					<-hung.release
					return nil, errors.New("dial tcp: i/o timeout")
				}
				return hung, nil
			})
			s.nas.now = func() time.Time { return time.Now().Add(-time.Minute) }
			for i := range 2 {
				h := healthInTime(t, s)
				if h.Reachable || h.ResourcesReadable {
					t.Errorf("/health %d said reachable %v, shares readable %v with the NAS hanging", i+1, h.Reachable, h.ResourcesReadable)
				}
			}
		})
	}
}

// The session is one socket, its calls one at a time, so /health's ping can
// queue behind a long call (an audit.query page, a get_quota) while the NAS is
// busy and fine. An answer within recentReadCounts counts (§13.2); an older
// one does not, so a NAS that hangs still reads false.
func TestHealthCountsARecentAnswerWhileTheSessionIsBusy(t *testing.T) {
	for name, tc := range map[string]struct {
		age  time.Duration
		want bool
	}{
		"answered a moment ago":           {age: time.Second, want: true},
		"answered longer ago than counts": {age: recentReadCounts + time.Second, want: false},
	} {
		t.Run(name, func(t *testing.T) {
			s := healthServer(t)
			hung := hungRPC{make(chan struct{})}
			s.nas = newNAS(func() (rpc, error) { return hung, nil })
			s.nas.client, s.nas.lastRead = hung, time.Now().Add(-tc.age)
			checked(s.nas)
			s.nas.line <- struct{}{} // a long call in flight
			t.Cleanup(func() { s.nas.leave(); close(hung.release) })
			if h := healthInTime(t, s); h.Reachable != tc.want {
				t.Errorf("reachable %v with the session busy and the last answer %v old; want %v", h.Reachable, tc.age, tc.want)
			}
		})
	}
}

// /health serves the report (design-version-check §7): unread with no
// function before the check answers; every function the check judges, each
// with its effect and verdict, once it has; changed, naming the functions and
// what they hold, when any is not unchanged. Never apply in holds (§14).
func TestHealthServesTheVersionCheck(t *testing.T) {
	for _, tc := range []struct {
		name, state, changed string
	}{{"unread", "unread", ""}, {"unchanged", "unchanged", ""}, {"changed", "changed", "user.update"}} {
		s := healthServer(t)
		switch tc.name {
		case "unread":
			s.nas.report = nil
		case "changed":
			s.nas.report = compat.Check(baselines, deps, edited(t, "user.update", false), nil)
		}
		var h Health
		decodeHealth(t, s, &h)
		v := h.VersionCheck
		if v.State != tc.state || (tc.state == "unread") != (len(v.Functions) == 0) || (tc.state == "unread") != (v.CheckedAt == nil) {
			t.Fatalf("%s: version_check %+v", tc.name, v)
		}
		for _, f := range v.Functions {
			if f.Effect != map[bool]string{true: "read", false: "write"}[readMethods[f.Name]] || (f.Name == tc.changed) != (f.Verdict == "changed") ||
				slices.Contains(f.Holds, "apply") || (f.Name == tc.changed) != (len(f.Holds) > 0) {
				t.Errorf("%s: function %+v", tc.name, f)
			}
		}
		if (tc.changed != "") != strings.Contains(v.Note, tc.changed+" (changed)") {
			t.Errorf("%s: note %q", tc.name, v.Note)
		}
	}
}
