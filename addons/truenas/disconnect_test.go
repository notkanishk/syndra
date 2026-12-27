package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	truenas "github.com/truenas/api_client_golang/truenas_api"
)

// droppingNAS is a WebSocket endpoint that reads one request and drops the
// connection without answering, as TrueNAS 27 does when the socket goes
// mid-call: it cancels the connection's pending calls and sends nothing
// (middleware TS-27.0.1, api/base/server/ws_handler/rpc.py, pending_tasks).
// The real client against it reports the call however it reports a lost one.
func droppingNAS(t *testing.T) *truenas.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = conn.ReadMessage() // the request arrived
		_ = conn.Close()             // and the connection went before any answer
	}))
	t.Cleanup(srv.Close)
	c, err := truenas.NewClient("ws"+strings.TrimPrefix(srv.URL, "http"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// dropsOn sends one write, and the ping that asks about it, down the wire;
// everything else is the fake's.
type dropsOn struct {
	rpc
	method string
	wire   rpc
}

func (d dropsOn) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	if method == d.method || method == "core.ping" {
		return d.wire.Call(method, timeout, params)
	}
	return d.rpc.Call(method, timeout, params)
}

// A write whose connection drops after the request went out may have landed:
// its result is unknown and its reply never says nothing was sent, on every
// write path: an update, an account create, a personal group create, a quota
// set, and the elevated delete on its own session.
func TestAWriteWhoseConnectionDropsIsUnknownNeverNotSent(t *testing.T) {
	createBody := `{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"group":["lab_makers"],"enabled":true}}`
	for _, tc := range []struct {
		write string
		run   func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder)
	}{
		{"user.update", func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder) {
			s, m := opServer(t)
			watched(t, s, dropsOn{rpc: m, method: "user.update", wire: wire})
			s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
			return s, postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":false}}`)
		}},
		{"user.create", func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder) {
			s, m := applyServer(t, `[]`)
			watched(t, s, dropsOn{rpc: m, method: "user.create", wire: wire})
			s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
			return s, postApply(t, s, createBody)
		}},
		{"group.create", func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder) {
			s, m := applyServer(t, `[]`)
			watched(t, s, dropsOn{rpc: m, method: "group.create", wire: wire})
			s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
			return s, postApply(t, s, createBody)
		}},
		{"pool.dataset.set_quota", func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder) {
			s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`,
				map[string]string{"pool.dataset.get_quota": `[]`}, nil)
			watched(t, s, dropsOn{rpc: m, method: "pool.dataset.set_quota", wire: wire})
			s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
			return s, postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"home":["true"],"home_quota":["10737418240"]}}`)
		}},
		{"user.delete", func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder) {
			s, _ := opServer(t)
			s.elevated = func(string) (rpc, error) { return oneSecond{wire.(*truenas.Client)}, nil }
			return s, postOperation(t, s, "account.purge", `{"call_id":"c1","subject":"sub-1","params":{"elevated_key":"k"}}`)
		}},
	} {
		t.Run(tc.write, func(t *testing.T) {
			s, rr := tc.run(t, droppingNAS(t))
			if rr.Code < 500 || problemCode(t, rr) == CodeTargetUnreachable {
				t.Fatalf("want a 5xx that says the write may have acted, got %d %s", rr.Code, rr.Body.String())
			}
			var seen bool
			for _, r := range records(t, s) {
				if r.Write == tc.write && r.Outcome != outcomeIntent {
					seen = true
					if r.Outcome != outcomeUnknown {
						t.Errorf("a write whose connection dropped must be recorded unknown, got %+v", r)
					}
				}
			}
			if !seen {
				t.Fatalf("no result recorded for %s: %+v", tc.write, records(t, s))
			}
		})
	}
}

// The limit's own read, on an apply with nothing for user.update, is a read
// before any write: when its connection drops, nothing was sent.
func TestADroppedQuotaReadBeforeAnyWriteIsNothingSent(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`, nil, nil)
	watched(t, s, dropsOn{rpc: m, method: "pool.dataset.get_quota", wire: droppingNAS(t)})
	s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"home":["true"],"home_quota":["10737418240"]}}`)
	if problemCode(t, rr) != CodeTargetUnreachable || !strings.Contains(rr.Body.String(), "nothing was sent") {
		t.Fatalf("want TARGET_UNREACHABLE, nothing was sent; got %d %s", rr.Code, rr.Body.String())
	}
	for _, c := range m.calls {
		if c == "user.update" || c == "pool.dataset.set_quota" {
			t.Fatalf("no write may precede or follow the failed read, saw %v", m.calls)
		}
	}
	if r := records(t, s); len(r) != 0 {
		t.Fatalf("nothing was written, so nothing is recorded: %+v", r)
	}
}

// postWriteServer is charlotte on the reach fixture's home place, with her
// limit's read on a wire that drops.
func postWriteServer(t *testing.T, users string, refuse map[string]string) (*server, *mutatingRPC) {
	t.Helper()
	fake := reachFake()
	fake.users, fake.refuse = users, refuse
	m := &mutatingRPC{fakeRPC: *fake, folders: []string{kitHomeRoot}}
	s := testServer(t, &m.fakeRPC)
	s.nas = newNAS(func() (rpc, error) { return m, nil }, []string{"25.04"})
	s.nas.version, s.nas.probed = "25.04.2", true
	s.nas.selfName, s.nas.selfUID = "syndra", 3001
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3051, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.PutSetting(settingHomeRoot, Setting{Value: kitHomeRoot}); err != nil {
		t.Fatal(err)
	}
	watched(t, s, dropsOn{rpc: m, method: "pool.dataset.get_quota", wire: droppingNAS(t)})
	s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
	return s, m
}

// A limit that fails after a write keeps its raw cause in the applied
// outcome's detail: the write before it was sent, so "nothing was sent" would
// be false there. Both writes that come before a limit: an update and a create.
func TestALimitFailureAfterAWriteNeverSaysNothingWasSent(t *testing.T) {
	for _, tc := range []struct{ write, users, body string }{
		{"user.update", `[{"username":"charlotte","id":11,"uid":3051,"locked":true,"smb":true,"groups":[51],"home":"` + kitHomeRoot + `/charlotte"}]`,
			`{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":true,"home":["true"],"home_quota":["10737418240"]}}`},
		{"user.create", `[]`,
			`{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true,"home":["true"],"home_quota":["10737418240"]}}`},
	} {
		t.Run(tc.write, func(t *testing.T) {
			s, m := postWriteServer(t, tc.users, noSuchPath)
			rr := postApply(t, s, tc.body)
			if rr.Code != http.StatusOK || !slices.Contains(m.calls, tc.write) {
				t.Fatalf("want the %s, then the limit's failed read, got %d %v %s", tc.write, rr.Code, m.calls, rr.Body.String())
			}
			out := decodeOutcome(t, rr)
			if !strings.Contains(out.Detail, "could not be set yet") || strings.Contains(out.Detail, "nothing was sent") {
				t.Fatalf("the limit's failure after a write keeps its raw cause, got %q", out.Detail)
			}
		})
	}
}

// dropsNth drops only the nth call of method (and the ping that asks about it).
type dropsNth struct {
	rpc
	method string
	n      int
	seen   *int
	wire   rpc
}

func (d dropsNth) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	if method == d.method {
		*d.seen++
		if *d.seen == d.n {
			return d.wire.Call(method, timeout, params)
		}
	}
	if method == "core.ping" && *d.seen >= d.n {
		return d.wire.Call(method, timeout, params)
	}
	return d.rpc.Call(method, timeout, params)
}

// Every read converge makes before its first write is answered as a read
// before a write: a dropped one is TARGET_UNREACHABLE, nothing was sent, and no
// write follows. The home folder's stat, and the group table groupIDsFor reads.
func TestAReadDroppedBeforeConvergesFirstWriteIsNothingSent(t *testing.T) {
	for _, tc := range []struct {
		read  string
		users string
		body  string
	}{
		{"filesystem.stat", `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":""}]`,
			`{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"home":["true"]}}`},
		{"group.query", `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[],"home":""}]`,
			`{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"group":["lab_makers"]}}`},
	} {
		t.Run(tc.read, func(t *testing.T) {
			s, m := homeServer(t, tc.users, nil, nil)
			var seen int
			// The last read of its kind before the write: the first ones are locate's.
			n := 1
			if tc.read == "group.query" {
				n = groupReadsBeforeConverge(t, tc.users, tc.body)
			}
			watched(t, s, dropsNth{rpc: m, method: tc.read, n: n, seen: &seen, wire: droppingNAS(t)})
			s.nas.callWithin = time.Second
			rr := postApply(t, s, tc.body)
			if problemCode(t, rr) != CodeTargetUnreachable || !strings.Contains(rr.Body.String(), "nothing was sent") {
				t.Fatalf("want TARGET_UNREACHABLE, nothing was sent; got %d %s (calls %v)", rr.Code, rr.Body.String(), m.calls)
			}
			if seen < n {
				t.Fatalf("the %s under test was never made: %v", tc.read, m.calls)
			}
			for _, c := range m.calls {
				if c == "user.update" || c == "pool.dataset.set_quota" {
					t.Fatalf("no write may follow the failed read, saw %v", m.calls)
				}
			}
			if r := records(t, s); len(r) != 0 {
				t.Fatalf("nothing was written, so nothing is recorded: %+v", r)
			}
		})
	}
}

// groupReadsBeforeConverge counts the group table reads an undisturbed apply
// makes up to its update: the last of them is groupIDsFor's.
func groupReadsBeforeConverge(t *testing.T, users, body string) int {
	t.Helper()
	s, m := homeServer(t, users, nil, nil)
	if rr := postApply(t, s, body); rr.Code != http.StatusOK {
		t.Fatalf("the undisturbed apply: %d %s", rr.Code, rr.Body.String())
	}
	n := 0
	for _, c := range m.calls {
		if c == "user.update" {
			return n
		}
		if c == "group.query" {
			n++
		}
	}
	t.Fatalf("the undisturbed apply made no update: %v", m.calls)
	return 0
}
