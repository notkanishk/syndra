package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"syndra/addons/truenas/compat"
)

// The version check, enforced (design-version-check §3, §6, §8; slice 9d),
// against a fake NAS that serves the real 25.10.7 capture, edited.

// checked marks n's connection probed with every function the check judges
// unchanged, as a probe of the unedited capture leaves it: for a test that
// says nothing about the check. A version and the add-on's own account are
// set if none is, so no probe runs behind the test.
func checked(n *NAS) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.version == "" {
		n.version = "TrueNAS-25.10.7"
	}
	if n.selfName == "" {
		n.selfName = "syndra" // else a probe reads auth.me behind the test
	}
	n.methods = captured()
	n.report = compat.Check(baselines, deps, n.methods, n.observed)
	n.probeDue = n.now()
}

// changedAll makes every function the check judges changed, on n's session.
func changedAll(t *testing.T, n *NAS) {
	connect(t, n)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.report = compat.Report{}
	for name := range deps {
		n.report[name] = compat.Verdict{State: compat.Changed, Detail: "edited"}
	}
	n.probeDue = n.now()
}

// captured is the capture's entries the add-on's own key lists: every method
// of deps, never user.delete (elevatedDeps), which that key may not call.
func captured() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for name, raw := range baselines[0].Methods {
		if _, ok := deps[name]; ok {
			out[name] = raw
		}
	}
	return out
}

// elevatedListing is the capture as the purge's elevated key lists it: the
// add-on's own methods and user.delete.
func elevatedListing() map[string]json.RawMessage {
	m := captured()
	m["user.delete"] = baselines[0].Methods["user.delete"]
	return m
}

// listing is core.get_methods' answer for one service from methods, as the
// NAS filters it (its `service` argument), or every method with none.
func listing(methods map[string]json.RawMessage, params any) string {
	out := map[string]json.RawMessage{}
	args, _ := params.([]any)
	for name, raw := range methods {
		if len(args) == 0 || name[:strings.LastIndex(name, ".")] == args[0] {
			out[name] = raw
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// edited is the capture with method's entry changed (its job flag flipped),
// or removed when remove is set.
func edited(t *testing.T, method string, remove bool) map[string]json.RawMessage {
	t.Helper()
	m := captured()
	raw, ok := baselines[0].Methods[method]
	if !ok {
		t.Fatalf("the capture has no %s", method)
	}
	if remove {
		delete(m, method)
		return m
	}
	var e map[string]any
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	e["job"] = !e["job"].(bool)
	m[method], _ = json.Marshal(e)
	return m
}

// probeAgain drops s's session, so the next call reconnects and the check
// runs on the fake NAS as it now answers, on a clock the test moves.
func probeAgain(s *server, at *time.Time) {
	s.nas.now = func() time.Time { return *at }
	s.nas.drop()
	s.nas.lastTry = time.Time{}
}

// count is how many times method went to the fake NAS.
func count(f *fakeRPC, method string) int {
	n := 0
	for _, c := range f.calls {
		if c == method {
			n++
		}
	}
	return n
}

// With user.update changed on the NAS, the writes through it are held:
// password.set (manifest and route) and the lock, each naming it, nothing
// sent; the reads stay declared. On a version no capture was recorded on.
func TestAChangedUpdateHoldsItsWritesAndLeavesReadsDeclared(t *testing.T) {
	at := time.Now()
	s, m := homeServer(t, homeUser, nil, nil)
	m.fakeRPC.version, m.fakeRPC.methods = "TrueNAS-26.04.0", edited(t, "user.update", false)
	probeAgain(s, &at)

	held(t, s, m, postApply(t, s, lockBody), "user.update")
	rr := postOperation(t, s, "password.set", `{"call_id":"p1","operation":"password.set","subject":"sub-1","params":{"password":"`+theSecret+`"}}`)
	versionUnsupportedNaming(t, rr, []string{"user.update"})
	if rr.Header().Get("Retry-After") != "600" {
		t.Errorf("a version hold's Retry-After is the check's cap, 600 s; got %q", rr.Header().Get("Retry-After"))
	}
	if count(&m.fakeRPC, "user.update") != 0 {
		t.Fatalf("a held write was sent: %v", m.fakeRPC.calls)
	}
	for _, op := range operationSet(s) {
		if op.Available == (!readOperation(op.ID) && slices.Contains(methodsFor(op.ID), "user.update")) {
			t.Errorf("%s: available %v (%q); want the reads declared and the writes through user.update held",
				op.ID, op.Available, op.UnavailableReason)
		}
	}
	v := s.versionCheck()
	if v.State != "changed" || !strings.Contains(v.Note, "user.update (changed)") {
		t.Fatalf("version_check %+v, want changed naming user.update", v)
	}
	for _, f := range v.Functions {
		if (f.Name == "user.update") != (f.Verdict == "changed") || f.Name == "user.update" && !slices.Equal(f.Holds, []string{"password.set", "password.rotate"}) {
			t.Errorf("function %+v", f)
		}
	}
}

// Every function unchanged on a version no capture was recorded on: the
// version proves nothing, so the apply is sent.
func TestEverythingUnchangedOnAnUnknownVersionSendsAnApply(t *testing.T) {
	at := time.Now()
	s, m := homeServer(t, homeUser, nil, nil)
	m.fakeRPC.version = "TrueNAS-27.04.0"
	probeAgain(s, &at)
	rr := postApply(t, s, lockBody)
	if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 1 {
		t.Fatalf("want the lock applied, got %d %s", rr.Code, rr.Body.String())
	}
	if v := s.versionCheck(); v.State != "unchanged" || v.Version != "TrueNAS-27.04.0" || len(v.Functions) != len(deps) {
		t.Fatalf("version_check %+v", v)
	}
}

// A core.get_methods the NAS fails leaves the report unread: every call
// answers busy with the wait until the next try, and no write goes out. The
// call after the wait checks again and the writes are released.
func TestAFailedCheckAnswersBusyUntilTheNextTryReleasesIt(t *testing.T) {
	at := time.Now()
	s, m := homeServer(t, homeUser, nil, map[string]string{"core.get_methods": "no"})
	probeAgain(s, &at)

	rr := postApply(t, s, lockBody)
	if rr.Code != 503 || problemCode(t, rr) != CodeTargetBusy || rr.Header().Get("Retry-After") != "30" {
		t.Fatalf("want 503 %s with Retry-After 30, got %d %s %q", CodeTargetBusy, rr.Code, rr.Body.String(), rr.Header().Get("Retry-After"))
	}
	at = at.Add(10 * time.Second)
	rr = postOperation(t, s, "health.get", `{"call_id":"h1","subject":""}`)
	if rr.Code != 503 || problemCode(t, rr) != CodeTargetBusy || rr.Header().Get("Retry-After") != "20" {
		t.Fatalf("a read: want 503 busy, Retry-After 20, got %d %s %q", rr.Code, rr.Body.String(), rr.Header().Get("Retry-After"))
	}
	if len(m.updates) != 0 || count(&m.fakeRPC, "user.query") != 0 {
		t.Fatalf("sent while unread: %v", m.fakeRPC.calls)
	}
	if v := s.versionCheck(); v.State != "unread" || len(v.Functions) != 0 {
		t.Fatalf("version_check %+v, want unread", v)
	}

	delete(m.fakeRPC.refuse, "core.get_methods")
	at = at.Add(20 * time.Second)
	rr = postApply(t, s, `{"call_id":"c2","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":false}}`)
	if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 1 {
		t.Fatalf("after the wait the check runs again and the lock goes: %d %s", rr.Code, rr.Body.String())
	}
}

// With auth.me and core.get_methods both failing, the next due call asks
// each exactly once (and the version, read already, not again), and the
// report is read while the add-on's own account is still unknown.
func TestTheRetryAsksEachMissingPartOnce(t *testing.T) {
	at := time.Now()
	f := &fakeRPC{users: fixtureUsers, groups: fixtureGroups, refuse: map[string]string{"auth.me": "no", "core.get_methods": "no"}}
	s := testServer(t, f)
	s.nas.selfName = ""
	probeAgain(s, &at)
	var rows []nasUser
	if err := s.nas.call(t.Context(), "user.query", []any{}, &rows); !errors.Is(err, ErrBusy) {
		t.Fatalf("unread: want busy, got %v", err)
	}
	if count(f, "system.version") != 1 || count(f, "auth.me") != 1 || count(f, "core.get_methods") != 1 {
		t.Fatalf("first probe: %v", f.calls)
	}

	delete(f.refuse, "core.get_methods")
	f.calls = nil
	at = at.Add(probeCooldown)
	if err := s.nas.call(t.Context(), "user.query", []any{}, &rows); err != nil {
		t.Fatalf("after the wait: %v", err)
	}
	if count(f, "system.version") != 0 || count(f, "auth.me") != 1 || count(f, "core.get_methods") != len(checkServices) {
		t.Fatalf("the retry asks what is missing, once each: %v", f.calls)
	}
	if _, _, known := s.nas.Self(); known || s.nas.verdictOf("user.update") != compat.Unchanged {
		t.Fatalf("want the report read with the self-account still unknown")
	}
}

// The wait between tries doubles, from probeCooldown to probeCap, and a new
// connection starts it again.
func TestTheWaitDoublesToItsCap(t *testing.T) {
	at := time.Now()
	f := &fakeRPC{users: fixtureUsers, groups: fixtureGroups, refuse: map[string]string{"core.get_methods": "no"}}
	s := testServer(t, f)
	probeAgain(s, &at)
	var waits []time.Duration
	for range 7 {
		_ = s.nas.call(t.Context(), "user.query", []any{}, nil)
		waits = append(waits, s.nas.probeDue.Sub(at))
		at = s.nas.probeDue
	}
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	if !slices.Equal(waits, want) {
		t.Fatalf("waits %v, want %v", waits, want)
	}
	probeAgain(s, &at)
	_ = s.nas.call(t.Context(), "user.query", []any{}, nil)
	if w := s.nas.probeDue.Sub(at); w != probeCooldown {
		t.Fatalf("a new connection starts the wait again: %v", w)
	}
}

// slowMethods answers core.get_methods late.
type slowMethods struct {
	*fakeRPC
	late time.Duration
}

func (r slowMethods) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	if method == "core.get_methods" {
		time.Sleep(r.late)
	}
	return r.fakeRPC.Call(method, timeout, params)
}

// A core.get_methods slower than the request's whole budget still lands its
// report: the check runs on its own bound, detached from the request.
func TestASlowCheckOutlivesTheRequestsBudget(t *testing.T) {
	f := &fakeRPC{users: fixtureUsers, groups: fixtureGroups}
	s := testServer(t, f)
	n := s.nas
	n.client, n.lastRead, n.report = slowMethods{f, 20 * time.Millisecond}, time.Now(), nil
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	var rows []nasUser
	if err := n.call(ctx, "user.query", []any{}, &rows); !errors.Is(err, ErrBusy) {
		t.Fatalf("the request's budget ran out first: want busy, got %v", err)
	}
	n.mu.Lock()
	probing := n.probing
	n.mu.Unlock()
	if probing == nil {
		t.Fatal("the check finished inside the request's budget: the test proves nothing")
	}
	<-probing
	if n.verdictOf("user.update") != compat.Unchanged {
		t.Fatal("the report did not land after the request's budget ran out")
	}
}

// heldVersion withholds system.version until released.
type heldVersion struct {
	*fakeRPC
	entered, release chan struct{}
}

func (r heldVersion) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	if method == "system.version" {
		close(r.entered)
		<-r.release
	}
	return r.fakeRPC.Call(method, timeout, params)
}

// After a reconnect onto a changed version, a second writer that comes while
// the NAS withholds system.version waits out its own time and sends nothing:
// the new connection is unread, never judged by the old one's report. Once the check lands, the
// write's own verdict holds it (sendWrite's backstop).
func TestASecondWriterDuringTheCheckSendsNothing(t *testing.T) {
	f := &fakeRPC{users: fixtureUsers, groups: fixtureGroups, methods: edited(t, "user.update", false)}
	r := heldVersion{f, make(chan struct{}), make(chan struct{})}
	s := testServer(t, f)
	s.nas.dial = func() (rpc, error) { return r, nil }
	s.nas.drop() // the old report, every function unchanged, stays until the reconnect

	done := make(chan struct{})
	go func() {
		defer close(done)
		var rows []nasUser
		_ = s.nas.call(t.Context(), "user.query", []any{}, &rows)
	}()
	<-r.entered
	write := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		return s.nas.sendWrite(ctx, "user.update", []any{11, map[string]any{"locked": true}}, nil)
	}
	if err := write(); !errors.Is(err, ErrBusy) || !errors.Is(err, ErrNotSent) {
		t.Fatalf("during the check: want busy, nothing sent, got %v", err)
	}
	close(r.release)
	<-done
	held := new(*versionHeld)
	if err := write(); !errors.As(err, held) || (*held).functions[0] != "user.update" {
		t.Fatalf("after the check: want held for user.update, got %v", err)
	}
	if count(f, "user.update") != 0 {
		t.Fatalf("user.update was sent: %v", f.calls)
	}
}

// heldService withholds core.get_methods for one service until released.
type heldService struct {
	*fakeRPC
	service          string
	entered, release chan struct{}
}

func (r heldService) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	if args, _ := params.([]any); method == "core.get_methods" && len(args) > 0 && args[0] == r.service {
		close(r.entered)
		<-r.release
	}
	return r.fakeRPC.Call(method, timeout, params)
}

// A report read on a connection that was replaced before it landed is not
// kept (probe): the add-on reconnects onto an upgraded NAS while the old
// connection's last core.get_methods is held, and the new connection stays
// unread, so no write is judged by the old NAS's answers and none goes out.
func TestAReportFromAReplacedConnectionIsNotKept(t *testing.T) {
	old := &fakeRPC{users: fixtureUsers, groups: fixtureGroups}
	r := heldService{old, checkServices[len(checkServices)-1], make(chan struct{}), make(chan struct{})}
	s := testServer(t, old)
	s.nas.dial = func() (rpc, error) { return r, nil }
	s.nas.drop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.nas.call(t.Context(), "user.query", []any{}, nil)
	}()
	<-r.entered

	upgraded := &fakeRPC{users: fixtureUsers, groups: fixtureGroups, methods: edited(t, "user.update", false)}
	s.nas.dial = func() (rpc, error) { return upgraded, nil }
	s.nas.drop()
	if _, _, err := s.nas.session(t.Context()); err != nil { // reconnected, not probed
		t.Fatal(err)
	}
	write := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		return s.nas.sendWrite(ctx, "user.update", []any{11, map[string]any{"locked": true}}, nil)
	}
	if err := write(); !errors.Is(err, ErrBusy) || !errors.Is(err, ErrNotSent) {
		t.Fatalf("while the old connection's check runs: want busy, nothing sent, got %v", err)
	}
	close(r.release)
	<-done
	if v := s.nas.verdictOf("user.update"); v != compat.Unread {
		t.Fatalf("the old connection's report was kept on the new one: %s", v)
	}
	if err := write(); !errors.Is(err, ErrNotSent) {
		t.Fatalf("after the old check landed: want nothing sent, got %v", err)
	}
	// That write started the new connection's check, detached; let it land
	// before reading the fakes, or it writes their calls as they are read.
	s.nas.mu.Lock()
	probing := s.nas.probing
	s.nas.mu.Unlock()
	if probing != nil {
		<-probing
	}
	if count(old, "user.update") != 0 || count(upgraded, "user.update") != 0 {
		t.Fatalf("user.update was sent: %v %v", old.calls, upgraded.calls)
	}
}

// A session lost while the check runs is an outage, not a busy NAS (ready):
// the call waiting on the check is not sent and is not busy, which the
// add-on answers TARGET_UNREACHABLE (classifyNASError).
func TestASessionLostDuringTheCheckIsUnreachable(t *testing.T) {
	f := &fakeRPC{users: fixtureUsers, groups: fixtureGroups}
	r := heldVersion{f, make(chan struct{}), make(chan struct{})}
	s := testServer(t, f)
	s.nas.dial = func() (rpc, error) { return r, nil }
	s.nas.drop()
	got := make(chan error)
	go func() { got <- s.nas.call(t.Context(), "user.query", []any{}, nil) }()
	<-r.entered
	sessionGone(s.nas)()
	close(r.release)
	err := <-got
	if !errors.Is(err, ErrNotSent) || errors.Is(err, ErrBusy) || classifyNASError(err) != ErrTargetUnreachable {
		t.Fatalf("want unreachable, nothing sent, not busy; got %v", err)
	}
	if count(f, "user.query") != 0 {
		t.Fatalf("user.query was sent: %v", f.calls)
	}
}

// The purge checks user.delete on its own elevated session: changed there,
// nothing is deleted; unchanged, it is sent, though the add-on's own key
// does not list it.
func TestThePurgeChecksUserDeleteOnItsElevatedSession(t *testing.T) {
	for _, tc := range []struct {
		name    string
		listing map[string]json.RawMessage
		sent    bool
	}{
		{"unchanged", elevatedListing(), true},
		{"changed", func() map[string]json.RawMessage {
			m := elevatedListing()
			var e map[string]any
			_ = json.Unmarshal(m["user.delete"], &e)
			e["job"] = !e["job"].(bool)
			m["user.delete"], _ = json.Marshal(e)
			return m
		}(), false},
		{"missing", captured(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := opServer(t)
			if count(&m.fakeRPC, "core.get_methods") != 0 || slices.Contains(slices.Collect(maps.Keys(captured())), "user.delete") {
				t.Fatal("the add-on's own key must not list user.delete")
			}
			del := &fakeRPC{methods: tc.listing}
			s.elevated = func(string) (rpc, error) { return del, nil }
			rr := postOperation(t, s, "account.purge", `{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"elevated_key":"k"}}`)
			if sent := count(del, "user.delete") == 1; sent != tc.sent {
				t.Fatalf("user.delete sent %v, want %v: %d %s", sent, tc.sent, rr.Code, rr.Body.String())
			}
			if !tc.sent {
				versionUnsupportedNamingVerdict(t, rr, "user.delete", map[string]string{"changed": "changed", "missing": "missing"}[tc.name])
			}
		})
	}
}

// Q12, the purge: the account it would delete, read through a changed
// function, is held naming it before any elevated session opens: the hold is
// the read's own note (heldUnchecked), not the operation's verdicts asked
// again. Called past the route's gate, which holds it first on any one
// connection, to pin the purge's own.
func TestAPurgeOfAnAccountReadThroughAChangedFunctionIsHeld(t *testing.T) {
	s, _ := opServer(t)
	changing(t, s, "user.query")
	opened := false
	s.elevated = func(string) (rpc, error) { opened = true; return nil, errors.New("must not open") }
	req := OperationRequest{CallID: "c1", Operation: "account.purge", Subject: "sub-1", Actor: "op_1",
		Params: map[string]any{"elevated_key": "k"}}
	_, status, err := s.purgeAccount(t.Context(), req)
	held := new(*versionHeld)
	if status != 503 || !errors.As(err, held) || !slices.Equal((*held).functions, []string{"user.query"}) || opened {
		t.Fatalf("want held naming user.query, no elevated session: %d %v opened=%v", status, err, opened)
	}
}

func versionUnsupportedNamingVerdict(t *testing.T, rr *httptest.ResponseRecorder, function, verdict string) {
	t.Helper()
	assertSchema(t, "error.json", rr.Body.Bytes(), "the refusal")
	var body struct {
		Code    string `json:"code"`
		Details struct {
			Functions []string `json:"functions"`
			Verdict   string   `json:"verdict"`
		} `json:"details"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if rr.Code != 503 || body.Code != CodeTargetVersionUnsupported || !slices.Equal(body.Details.Functions, []string{function}) || body.Details.Verdict != verdict {
		t.Fatalf("want 503 %s naming %s %s, got %d %s", CodeTargetVersionUnsupported, function, verdict, rr.Code, rr.Body.String())
	}
}

// Q12: a mapping's values and the home folder's places read through a
// changed function are refused, 503 TARGET_VERSION_UNSUPPORTED naming it,
// never offered; a PUT that would check its place through one stores nothing.
func TestValuesAndSettingsThroughAChangedFunctionAreRefused(t *testing.T) {
	s := testServer(t, &fakeRPC{users: `[]`, groups: groupsWithAdmin})
	changing(t, s, "group.query")
	rr, _ := valuesOf(t, s, FieldGroup)
	versionUnsupportedNaming(t, rr, []string{"group.query"})

	s = testServer(t, reachFake())
	changing(t, s, "sharing.smb.query")
	rr = httptest.NewRecorder()
	s.handleSettings(rr, httptest.NewRequest("GET", "/settings", nil), nil)
	versionUnsupportedNaming(t, rr, []string{"sharing.smb.query"})

	rr = putHomeRoot(t, s, "/mnt/tank/main/home_dir")
	versionUnsupportedNaming(t, rr, []string{"sharing.smb.query"})
	if root, _ := s.homeRoot(); root != "" {
		t.Fatalf("a refused PUT stored %q", root)
	}
}

// A version the NAS failed to answer is asked again at the next try, before
// the rest is judged: the report is never read against an unknown version.
func TestAFailedVersionReadIsAskedAgain(t *testing.T) {
	at := time.Now()
	f := &fakeRPC{users: fixtureUsers, groups: fixtureGroups, refuse: map[string]string{"system.version": "no"}}
	s := testServer(t, f)
	probeAgain(s, &at)
	if err := s.nas.call(t.Context(), "user.query", []any{}, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("no version: want busy, got %v", err)
	}
	if count(f, "core.get_methods") != 0 {
		t.Fatalf("the report was read without a version: %v", f.calls)
	}

	delete(f.refuse, "system.version")
	f.calls = nil
	at = at.Add(probeCooldown)
	if err := s.nas.call(t.Context(), "user.query", []any{}, nil); err != nil {
		t.Fatalf("after the wait: %v", err)
	}
	if count(f, "system.version") != 1 || s.nas.Version() == "" {
		t.Fatalf("the version is asked again: %v, version %q", f.calls, s.nas.Version())
	}
}

// reconnectOnReply answers method, then reconnects the session, and the new
// connection's check finds every function unchanged, all before the reply is
// back with its caller: the gap where call used to judge the read on the new
// connection's report instead of the one it was made on.
type reconnectOnReply struct {
	rpc
	n      *NAS
	method string
	once   sync.Once
}

func (r *reconnectOnReply) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	out, err := r.rpc.Call(method, timeout, params)
	if method == r.method {
		r.once.Do(func() {
			r.n.drop()
			if _, _, err := r.n.session(context.Background()); err != nil {
				panic(err)
			}
			r.n.mu.Lock()
			r.n.report = compat.Report{}
			for name := range deps {
				r.n.report[name] = compat.Verdict{State: compat.Unchanged}
			}
			r.n.mu.Unlock()
		})
	}
	return out, err
}

// Q12, the purge, across a reconnect: the account read through a changed
// function on one connection stays unchecked when the session reconnects
// before the read is marked, so the purge is still held (fails closed).
func TestAPurgeReadAcrossAReconnectIsStillHeld(t *testing.T) {
	s, _ := opServer(t)
	changing(t, s, "user.query")
	inner := s.nas.client
	s.nas.dial = func() (rpc, error) { return inner, nil }
	s.nas.client = &reconnectOnReply{rpc: inner, n: s.nas, method: "user.query"}
	opened := false
	s.elevated = func(string) (rpc, error) { opened = true; return nil, errors.New("must not open") }
	req := OperationRequest{CallID: "c1", Operation: "account.purge", Subject: "sub-1", Actor: "op_1",
		Params: map[string]any{"elevated_key": "k"}}
	_, status, err := s.purgeAccount(t.Context(), req)
	held := new(*versionHeld)
	if status != 503 || !errors.As(err, held) || !slices.Equal((*held).functions, []string{"user.query"}) || opened {
		t.Fatalf("want held naming user.query, no elevated session: %d %v opened=%v", status, err, opened)
	}
}

// health's version_check is one snapshot: each function's verdict, records
// and holds are from the report and records it was given, never a later read
// (versionCheckOf has no server to read one from).
func TestTheVersionCheckIsOneSnapshot(t *testing.T) {
	report := compat.Report{
		"user.update": {State: compat.Unchanged, Stopped: true},
		"user.create": {State: compat.Changed},
		"user.query":  {State: compat.Unchanged},
	}
	holds := []Hold{{Function: "user.update", Subject: "sub-1", Diff: "asked locked: true, read locked: false"}}
	v := versionCheckOf(report, time.Now(), "TrueNAS-25.10.7", holds)
	for _, f := range v.Functions {
		want := report[f.Name]
		if f.Verdict != string(want.State) || (len(f.Observed) > 0) != want.Stopped || len(f.Holds) > 0 && !want.Stopped && want.State == compat.Unchanged {
			t.Fatalf("%s: want %+v from the snapshot, got %+v", f.Name, want, f)
		}
	}
	if !slices.Contains(function(t, v, "user.update").Holds, "password.set") {
		t.Fatalf("want password.set held by the snapshot's stopped user.update, got %+v", v.Functions)
	}
}
