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

	"github.com/gorilla/websocket"
	truenas "github.com/truenas/api_client_golang/truenas_api"

	"syndra/addons/truenas/compat"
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
		// The limit as the apply's only write: nothing for user.update (converge's !c.writes()).
		{"pool.dataset.set_quota", func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder) {
			s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`,
				map[string]string{"pool.dataset.get_quota": `[]`}, nil)
			watched(t, s, dropsOn{rpc: m, method: "pool.dataset.set_quota", wire: wire})
			s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
			return s, postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"home":["true"],"home_quota":["10737418240"]}}`)
		}},
		{"user.delete", func(t *testing.T, wire rpc) (*server, *httptest.ResponseRecorder) {
			s, _ := opServer(t)
			s.elevated = func(string) (rpc, error) {
				return dropsOn{rpc: &deleteRecorder{}, method: "user.delete", wire: oneSecond{wire.(*truenas.Client)}}, nil
			}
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
			if tc.write == "pool.dataset.set_quota" && slices.ContainsFunc(records(t, s), func(r Record) bool { return r.Write == "user.update" }) {
				t.Fatalf("the limit's row must skip user.update: %+v", records(t, s))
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

// postWriteServer is charlotte on the reach fixture's home place.
func postWriteServer(t *testing.T, users string, refuse map[string]string) (*server, *mutatingRPC) {
	t.Helper()
	fake := reachFake()
	fake.users, fake.refuse = users, refuse
	m := &mutatingRPC{fakeRPC: *fake, folders: []string{kitHomeRoot}}
	s := testServer(t, &m.fakeRPC)
	s.nas = newNAS(func() (rpc, error) { return m, nil })
	s.nas.version = "25.04.2"
	checked(s.nas)
	s.nas.selfName, s.nas.selfUID = "syndra", 3001
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3051, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.PutSetting(settingHomeRoot, Setting{Value: kitHomeRoot}); err != nil {
		t.Fatal(err)
	}
	return s, m
}

// A limit that fails after a write keeps its cause in the applied outcome's
// detail, never "nothing was sent": the write before it was sent, and the
// words would read as if the change was not made. Both writes that come
// before a limit (an update and a create), and every way the limit can fail:
// its read dropped on the wire, no session (the circuit open), and the
// reconnect cooldown, the last two of which send nothing.
func TestALimitFailureAfterAWriteNeverSaysNothingWasSent(t *testing.T) {
	// after runs cause once the write's own read back is done: the limit's
	// read is the next call.
	after := func(cause func(*NAS)) func(*testing.T, *server, *mutatingRPC, string) {
		return func(_ *testing.T, s *server, m *mutatingRPC, write string) {
			m.after = map[string]func(){"group.query": func() {
				if slices.Contains(m.calls, write) {
					s.nas.mu.Lock()
					defer s.nas.mu.Unlock()
					cause(s.nas)
				}
			}}
		}
	}
	causes := []struct {
		name string
		rig  func(*testing.T, *server, *mutatingRPC, string)
	}{
		{"dropped", func(t *testing.T, s *server, m *mutatingRPC, _ string) {
			watched(t, s, dropsOn{rpc: m, method: "pool.dataset.get_quota", wire: droppingNAS(t)})
			s.nas.callWithin = time.Second // the real timeout path: Call waits its whole bound, then core.ping
		}},
		{"no session", after(func(n *NAS) { n.client, n.openUntil = nil, n.now().Add(time.Hour) })},
		{"cooldown", after(func(n *NAS) { n.client, n.lastTry = nil, n.now() })},
	}
	for _, tc := range []struct{ write, users, body string }{
		{"user.update", `[{"username":"charlotte","id":11,"uid":3051,"locked":true,"smb":true,"groups":[51],"home":"` + kitHomeRoot + `/charlotte"}]`,
			`{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":true,"home":["true"],"home_quota":["10737418240"]}}`},
		{"user.create", `[]`,
			`{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true,"home":["true"],"home_quota":["10737418240"]}}`},
	} {
		for _, cause := range causes {
			t.Run(tc.write+", "+cause.name, func(t *testing.T) {
				s, m := postWriteServer(t, tc.users, noSuchPath)
				cause.rig(t, s, m, tc.write)
				rr := postApply(t, s, tc.body)
				if rr.Code != http.StatusOK || !slices.Contains(m.calls, tc.write) {
					t.Fatalf("want the %s, then the limit's failed read, got %d %v %s", tc.write, rr.Code, m.calls, rr.Body.String())
				}
				out := decodeOutcome(t, rr)
				if !strings.Contains(out.Detail, limitLine) || strings.Contains(out.Detail, "nothing was sent") {
					t.Fatalf("want %q and never nothing was sent, got %q", limitLine, out.Detail)
				}
			})
		}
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

// Every read a create or an adoption makes before its first NAS write is a
// read before a write: a dropped one is TARGET_UNREACHABLE, nothing was sent,
// no account is written and nothing is bound. The adoption's group table
// (before its binding); the create's group table (groupIDsFor), its highest
// uid and gid (nextIdentity), and its home folder's stat after a personal
// group it adopted rather than made.
func TestAReadDroppedBeforeACreateOrAdoptionIsNothingSent(t *testing.T) {
	createBody := `{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"group":["lab_makers"],"enabled":true}}`
	create := func(t *testing.T) (*server, *mutatingRPC) { return applyServer(t, `[]`) }
	for _, tc := range []struct {
		name, read    string
		n             int
		subject, body string
		rig           func(t *testing.T) (*server, *mutatingRPC)
	}{
		{"adoption, its groups", "group.query", 3, "sub-1", applyCall("c1"), func(t *testing.T) (*server, *mutatingRPC) {
			s, m := applyServer(t, `[{"username":"charlotte","id":19,"uid":200001,"locked":false,"smb":false,"password_disabled":true,"groups":[]}]`)
			logWrite(t, s, "sub-1", "user.create", "200001", outcomeUnknown)
			return s, m
		}},
		{"create, its groups", "group.query", 1, "sub-9", createBody, create},
		{"create, its highest uid", "user.query", 3, "sub-9", createBody, create},
		{"create, its highest gid", "group.query", 2, "sub-9", createBody, create},
		{"create, its home after an adopted group", "filesystem.stat", 1, "sub-9",
			`{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true,"home":["true"]}}`,
			func(t *testing.T) (*server, *mutatingRPC) {
				s, m := homeServer(t, `[]`, nil, noSuchPath)
				m.refuseGroupCreate = true
				m.fakeRPC.groups = `[{"id":93,"gid":250000,"group":"zoe","builtin":false,"users":[]}]`
				return s, m
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := tc.rig(t)
			var seen int
			watched(t, s, dropsNth{rpc: m, method: tc.read, n: tc.n, seen: &seen, wire: droppingNAS(t)})
			s.nas.callWithin = time.Second
			rr := postApply(t, s, tc.body)
			if problemCode(t, rr) != CodeTargetUnreachable || !strings.Contains(rr.Body.String(), "nothing was sent") {
				t.Fatalf("want TARGET_UNREACHABLE, nothing was sent; got %d %s (calls %v)", rr.Code, rr.Body.String(), m.calls)
			}
			if seen < tc.n || slices.Contains(m.calls, "user.create") || len(m.updates) != 0 {
				t.Fatalf("want the %s dropped and no account write after it, calls %v", tc.read, m.calls)
			}
			if _, bound, _ := s.store.GetBinding(tc.subject); bound {
				t.Fatal("nothing may be bound")
			}
		})
	}
}

const limitLine = "Home folder limit not set: TrueNAS could not be reached, so the limit was not sent. The account change above was made. The next apply sets the limit."

// deadWire is a session that dies under whatever is asked of it.
type deadWire struct{}

func (deadWire) Call(string, int64, any) (json.RawMessage, error) {
	return nil, errors.New("websocket: close 1006")
}
func (deadWire) Close() error { return nil }

// A home stat that dropped after the create made its personal group: a read,
// so the rest of the change was not sent, said in the plain line, never the
// raw read error.
func TestAStatDroppedAfterTheCreatesGroupSaysTheRestWasNotSent(t *testing.T) {
	s, m := homeServer(t, `[]`, nil, noSuchPath)
	var seen int
	watched(t, s, dropsNth{rpc: m, method: "filesystem.stat", n: 1, seen: &seen, wire: deadWire{}})
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true,"home":["true"]}}`)
	if rr.Code != http.StatusServiceUnavailable || problemCode(t, rr) != CodeApplyFailed || !slices.Contains(m.calls, "group.create") || seen < 1 {
		t.Fatalf("want a 503 APPLY_FAILED after group.create, got %d %s (calls %v)", rr.Code, rr.Body.String(), m.calls)
	}
	if want := `"detail":"TrueNAS could not be reached, so the rest of this change was not sent."`; !strings.Contains(rr.Body.String(), want) {
		t.Fatalf("want %s, got %s", want, rr.Body.String())
	}
}

// A later call that never went out, after a write, is said in plain words.
func TestACallNotSentAfterAWriteSaysTheRestWasNotSent(t *testing.T) {
	s, m := applyServer(t, `[]`)
	m.after = map[string]func(){"group.create": func() {
		s.nas.mu.Lock()
		defer s.nas.mu.Unlock()
		s.nas.client, s.nas.openUntil = nil, s.nas.now().Add(time.Hour)
	}}
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true}}`)
	want := `"detail":"TrueNAS could not be reached, so the rest of this change was not sent."`
	if rr.Code != http.StatusServiceUnavailable || !strings.Contains(rr.Body.String(), want) {
		t.Fatalf("want 503 with %s, got %d %s (calls %v)", want, rr.Code, rr.Body.String(), m.calls)
	}
}

// A limit set that went out and got no answer may have landed: it is never
// said to be not sent.
func TestALimitSetDroppedAfterAWriteNeverSaysNotSent(t *testing.T) {
	s, m := postWriteServer(t, `[]`, noSuchPath)
	var seen int
	watched(t, s, dropsNth{rpc: m, method: "pool.dataset.set_quota", n: 1, seen: &seen, wire: deadWire{}})
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true,"home":["true"],"home_quota":["10737418240"]}}`)
	out := decodeOutcome(t, rr)
	if seen < 1 || !strings.Contains(out.Detail, "Home folder limit may not be set: it was sent") || strings.Contains(out.Detail, "not sent") {
		t.Fatalf("got %d %q (calls %v)", seen, out.Detail, m.calls)
	}
}

// A function the version check holds is not an unreachable NAS.
func TestAHeldFunctionIsNeverSaidAsUnreachable(t *testing.T) {
	held := &versionHeld{version: "25.10.7", functions: []string{"pool.dataset.set_quota"}, verdict: compat.Changed}
	_, _, err := acted(held)
	for _, got := range []string{err.Error(), limitNotSet(held)} {
		if strings.Contains(got, "could not be reached") {
			t.Fatalf("got %q", got)
		}
	}
}
