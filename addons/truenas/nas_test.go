package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"syndra/addons/truenas/compat"
)

// The contract with the client library, pinned against recorded traffic.
//
// This is the test the whole add-on was missing. Every other test drives a fake
// that returns whatever shape the code expects, so the code and the fake can
// agree with each other and both be wrong about the wire — which is what
// happened: `Call` hands back the WHOLE JSON-RPC message and the add-on decoded
// it as if it were the result, so `system.version` failed to decode, every
// mutation was refused by the version gate that failure left empty, and any
// refusal of a call wanting no result read as a success.
//
// The fixtures below are real middleware responses, kept verbatim.

const (
	// TrueNAS SCALE 25.04.2, `system.version`.
	recordedVersionResponse = `{"jsonrpc":"2.0","id":1,"result":"25.04.2.1"}`
	// A refusal. The message is the middleware's own, and it is here to be
	// asserted ABSENT from what this package returns.
	recordedRefusalResponse = `{"jsonrpc":"2.0","id":2,"error":{"code":-32001,` +
		`"message":"[EINVAL] user_update.password: Password must be at least 8 characters",` +
		`"data":{"error":22,"errname":"EINVAL","reason":"user_update.password"}}}`
)

// recordedRPC replays a fixture verbatim, with no envelope help of its own.
type recordedRPC struct {
	response string
	calls    int
}

func (r *recordedRPC) Call(string, int64, any) (json.RawMessage, error) {
	r.calls++
	return json.RawMessage(r.response), nil
}
func (r *recordedRPC) Close() error { return nil }

func recordedNAS(response string) *NAS {
	n := newNAS(func() (rpc, error) { return &recordedRPC{response: response}, nil })
	// Connected and checked already: each test wants the one call it makes
	// and nothing else.
	n.client, n.lastRead = &recordedRPC{response: response}, time.Now()
	checked(n)
	return n
}

// The result is inside the envelope, not the envelope itself.
func TestAResultIsReadFromInsideTheEnvelope(t *testing.T) {
	n := recordedNAS(recordedVersionResponse)

	v, err := n.SystemVersion(t.Context())
	if err != nil {
		t.Fatalf("a real response must decode: %v", err)
	}
	if v != "25.04.2.1" {
		t.Fatalf("want the result, got %q", v)
	}
}

// The one that mattered: every mutation this add-on issues passes out == nil,
// so a refusal noticed only when a result was wanted is a refusal never
// noticed. `Call` returns err == nil for a message carrying an error member.
func TestARefusalIsAFailureEvenWhenNoResultIsWanted(t *testing.T) {
	n := recordedNAS(recordedRefusalResponse)

	err := n.sendWrite(t.Context(), "user.update", []any{1, map[string]any{"password": "x"}}, nil)
	if err == nil {
		t.Fatal("a refused mutation must not be reported as applied")
	}
	if !errors.Is(err, ErrTargetRefused) {
		t.Fatalf("want a refusal, got %v", err)
	}
}

// The middleware echoes the parameter it objected to, and on this call the
// parameters are a member's password. What leaves this package is a
// classification and a numeric code.
func TestTheTargetsOwnErrorTextNeverLeavesTheClient(t *testing.T) {
	n := recordedNAS(recordedRefusalResponse)

	err := n.sendWrite(t.Context(), "user.update", []any{1, map[string]any{"password": "x"}}, nil)
	if err == nil {
		t.Fatal("the call must fail")
	}
	for _, leaked := range []string{"Password must be at least 8 characters", "user_update.password", "EINVAL"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("the target's own text must not reach the caller: %q", err.Error())
		}
	}
	if !strings.Contains(err.Error(), "-32001") {
		t.Errorf("the code is the handle an operator gets: %q", err.Error())
	}
}

// A refusal on the elevated purge session goes through the same reading. It is
// the one operation that cannot be undone, which makes "the target said no"
// the least optional thing to notice.
func TestTheElevatedCallReadsItsRefusalToo(t *testing.T) {
	c := &recordedRPC{response: recordedRefusalResponse}
	if err := callOnce(t.Context(), c, "user.delete", []any{1}, nil); !errors.Is(err, ErrTargetRefused) {
		t.Fatalf("want a refusal, got %v", err)
	}
}

// A check that never happened must not leave the gate open. The probe runs
// per connection, so an add-on that started before its NAS recovers on its
// own rather than refusing every mutation until it is restarted.
func TestTheCheckRunsOnANewConnection(t *testing.T) {
	answering := false
	fake := &fakeRPC{}
	n := newNAS(func() (rpc, error) {
		if !answering {
			return nil, errors.New("connection refused")
		}
		return fake, nil
	})
	at := time.Unix(1_700_000_000, 0)
	n.now = func() time.Time { return at }

	if v := n.verdictOf("user.update"); v != compat.Unread {
		t.Fatalf("before any connection: want unread, got %s", v)
	}
	answering = true
	at = at.Add(reconnectCooldown + time.Second)

	var rows []nasUser
	if err := n.call(t.Context(), "user.query", []any{}, &rows); err != nil {
		t.Fatalf("the call must succeed once the target answers: %v", err)
	}
	if v := n.verdictOf("user.update"); v != compat.Unchanged {
		t.Fatalf("the connection that worked must have been checked: %s", v)
	}
}

// A session the target closed while nobody was using it.
//
// Measured against the live NAS before this was fixed: after 60 seconds idle
// the next call failed, `/health` reported `reachable: false` and
// `resources_readable: false`, and the call after that succeeded — because the
// failure had dropped the dead socket. Nothing was ever wrong with the NAS. The
// add-on was holding a connection that had already gone, and reporting the
// target down because of it.
type idleDyingRPC struct {
	now      func() time.Time
	lastUsed time.Time
	dead     bool
	calls    int
	pings    int
}

func (r *idleDyingRPC) Call(method string, _ int64, _ any) (json.RawMessage, error) {
	// The target closes it silently. Neither end is told, so the first write
	// after the close is where it surfaces.
	if r.dead || r.now().Sub(r.lastUsed) >= 60*time.Second {
		r.dead = true
		return nil, errors.New("websocket: close 1006 (abnormal closure): unexpected EOF")
	}
	r.lastUsed = r.now()
	r.calls++
	switch method {
	case "core.ping":
		r.pings++
		return json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":"pong"}`), nil
	case "system.version":
		return json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":"25.10.5"}`), nil
	case "core.get_methods":
		return json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":{"system.version":{}}}`), nil
	default:
		return json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":null}`), nil
	}
}
func (r *idleDyingRPC) Close() error { return nil }

func TestAnIdleSessionIsProvenBeforeItIsUsed(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0).UTC()
	dials := 0
	n := newNAS(func() (rpc, error) {
		dials++
		return &idleDyingRPC{now: func() time.Time { return clock }, lastUsed: clock}, nil
	})
	n.now = func() time.Time { return clock }

	var v string
	if err := n.call(t.Context(), "system.version", []any{}, &v); err != nil {
		t.Fatalf("the first call must work: %v", err)
	}

	// Long enough that the target closed it. This is the gap an operator opens
	// a target page in, and the gap between two scheduled sweeps.
	clock = clock.Add(5 * time.Minute)

	if err := n.call(t.Context(), "system.version", []any{}, &v); err != nil {
		t.Fatalf("a target that is answering must not read as unreachable: %v", err)
	}
	if v != "25.10.5" {
		t.Fatalf("the replaced session must return the target's answer, got %q", v)
	}
	if dials != 2 {
		t.Fatalf("the dead session must be replaced, not reported: dials=%d", dials)
	}
}

// The probe is not paid on a session that is in use. A liveness check in front
// of every call would double the round trips on the busy path, which is the
// path that matters.
func TestALiveSessionIsNotProbed(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0).UTC()
	var live *idleDyingRPC
	n := newNAS(func() (rpc, error) {
		live = &idleDyingRPC{now: func() time.Time { return clock }, lastUsed: clock}
		return live, nil
	})
	n.now = func() time.Time { return clock }

	var v string
	for i := 0; i < 3; i++ {
		clock = clock.Add(time.Second)
		if err := n.call(t.Context(), "system.version", []any{}, &v); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if live.pings != 0 {
		t.Fatalf("a session in constant use must never be probed, got %d probes", live.pings)
	}
}

// proofDroppedRPC answers the idle proof, but a call that failed meanwhile has
// dropped (and closed) it, as one running while session() has the lock off.
type proofDroppedRPC struct {
	onPing func()
	closed bool
}

func (r *proofDroppedRPC) Call(method string, _ int64, _ any) (json.RawMessage, error) {
	if method == "core.ping" && r.onPing != nil {
		r.onPing()
	}
	return json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":"pong"}`), nil
}
func (r *proofDroppedRPC) Close() error { r.closed = true; return nil }

// A session proven live while a concurrent failure dropped it is not handed
// back: session() dials a fresh one rather than return the closed client.
func TestAProvenSessionDroppedMeanwhileIsNotReturned(t *testing.T) {
	clock := time.Unix(1_700_000_000, 0).UTC()
	var n *NAS
	first := &proofDroppedRPC{}
	first.onPing = func() { n.drop() }
	second := &proofDroppedRPC{}
	dials := []rpc{first, second}
	n = newNAS(func() (rpc, error) { c := dials[0]; dials = dials[1:]; return c, nil })
	n.now = func() time.Time { return clock }

	if _, _, err := n.session(t.Context()); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(5 * time.Minute) // idle: the next session() proves it
	got, _, err := n.session(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got != second || !first.closed {
		t.Fatalf("session() returned the dropped client (closed %v) rather than a fresh one", first.closed)
	}
}
