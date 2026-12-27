package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
