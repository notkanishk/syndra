package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"syndra/addons/truenas/compat"
)

// The version check's hold decides per change (design-version-check §14):
// an apply is held only when a function it will call is not unchanged.

// ungatedSeen is every call an apply's gate did not judge, across the whole
// suite: TestMain fails the run on any, so every apply scenario the suite has
// shows the functions it called are a subset of the ones its gate checked.
var ungatedSeen = struct {
	sync.Mutex
	methods map[string]bool
}{methods: map[string]bool{}}

func TestMain(m *testing.M) {
	check := ungated
	ungated = func(ctx context.Context, method string) error {
		err := check(ctx, method)
		if err != nil {
			ungatedSeen.Lock()
			ungatedSeen.methods[method] = true
			ungatedSeen.Unlock()
		}
		return err
	}
	code := m.Run()
	if len(ungatedSeen.methods) > 0 {
		var seen []string
		for f := range ungatedSeen.methods {
			seen = append(seen, f)
		}
		sort.Strings(seen)
		fmt.Printf("FAIL: an apply called %v, which its gate did not check (applyFunctions)\n", seen)
		code = 1
	}
	os.Exit(code)
}

// changing makes s's version check answer every function unchanged but
// method, which is changed: the capture with method's entry edited (its job
// flag flipped), checked by compat.Check, as 9d's report will hold it.
func changing(t *testing.T, s *server, method string) {
	t.Helper()
	v := checkEdited(t, deps, method, func(e map[string]any) { e["job"] = !e["job"].(bool) })
	if v.State != compat.Changed {
		t.Fatalf("%s edited is %s, want changed", method, v.State)
	}
	report := compat.Report{}
	for name := range deps {
		report[name] = compat.Verdict{State: compat.Unchanged}
	}
	report[method] = v
	s.nas.report = report
}

// held asserts a 503 TARGET_VERSION_UNSUPPORTED naming exactly functions,
// and that nothing was written: no NAS write and no mutation log record.
func held(t *testing.T, s *server, m *mutatingRPC, rr *httptest.ResponseRecorder, functions ...string) {
	t.Helper()
	versionUnsupportedNaming(t, rr, functions)
	for _, c := range m.fakeRPC.calls {
		if !readMethods[c] {
			t.Errorf("a held apply sent %s", c)
		}
	}
	if _, count := s.log.Head(); count != 0 {
		t.Errorf("a held apply logged %d records", count)
	}
}

func versionUnsupportedNaming(t *testing.T, rr *httptest.ResponseRecorder, functions []string) {
	t.Helper()
	if rr.Code != 503 || problemCode(t, rr) != CodeTargetVersionUnsupported || rr.Header().Get("Retry-After") == "" {
		t.Fatalf("want 503 %s with Retry-After, got %d (%s)", CodeTargetVersionUnsupported, rr.Code, rr.Body.String())
	}
	assertSchema(t, "error.json", rr.Body.Bytes(), "the reply")
	var body struct {
		Details struct {
			Functions []string `json:"functions"`
			Verdict   string   `json:"verdict"`
		} `json:"details"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(body.Details.Functions, functions) || body.Details.Verdict != "changed" {
		t.Fatalf("details %+v, want functions %v, changed", body.Details, functions)
	}
}

const (
	homeUser  = `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"` + homePlace + `/charlotte"}]`
	lockBody  = `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":false}}`
	quotaBody = `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"group":["lab_makers"],"home":["true"],"home_quota":["10737418240"]}}`
)

// With pool.dataset.set_quota changed, a lock of an existing account still
// lands (it calls user.update, unchanged), and a change that owes a limit is
// held, naming the quota function and sending nothing.
func TestAChangedQuotaFunctionHoldsOnlyTheChangesThatSetALimit(t *testing.T) {
	s, m := homeServer(t, homeUser, map[string]string{"pool.dataset.get_quota": `[]`}, nil)
	changing(t, s, "pool.dataset.set_quota")
	held(t, s, m, postApply(t, s, quotaBody), "pool.dataset.set_quota")

	rr := postApply(t, s, lockBody)
	if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 1 || m.updates[0]["locked"] != true {
		t.Fatalf("the lock must land: %d %s %v", rr.Code, rr.Body.String(), m.updates)
	}
}

// With user.update changed, the reverse: the lock is held naming it, and a
// change that only sets a limit lands.
func TestAChangedUpdateFunctionHoldsTheLockAndSendsTheLimit(t *testing.T) {
	s, m := homeServer(t, homeUser, map[string]string{"pool.dataset.get_quota": `[]`}, nil)
	changing(t, s, "user.update")
	held(t, s, m, postApply(t, s, lockBody), "user.update")

	rr := postApply(t, s, quotaBody)
	if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 0 ||
		lastCallParams(m, "pool.dataset.set_quota") == nil {
		t.Fatalf("the limit must land and nothing else: %d %s %v", rr.Code, rr.Body.String(), m.updates)
	}
}

// A create held for user.create writes nothing at all: not even the personal
// group it would have made first.
func TestAHeldCreateMakesNoGroupFirst(t *testing.T) {
	s, m := applyServer(t, `[]`)
	changing(t, s, "user.create")
	held(t, s, m, postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"group":["lab_makers"]}}`),
		"user.create")
	if m.groupCreates != 0 || len(m.creates) != 0 {
		t.Fatalf("held: %d groups and %d accounts made", m.groupCreates, len(m.creates))
	}
}

// version_check.checked_at is when the check's input landed: absent while
// unread, set when the version is read, and moved by a reconnect's probe.
func TestCheckedAtIsWhenTheVersionWasRead(t *testing.T) {
	fake := &fakeRPC{users: fixtureUsers, groups: fixtureGroups}
	n := newNAS(func() (rpc, error) { return fake, nil }, []string{"25.04"})
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	n.now = func() time.Time { return at }
	if v := n.versionCheck(); v.State != "unread" || v.CheckedAt != nil {
		t.Fatalf("unread: want no checked_at, got %+v", v)
	}
	var rows []nasUser
	if err := n.call(t.Context(), "user.query", []any{}, &rows); err != nil {
		t.Fatal(err)
	}
	if v := n.versionCheck(); v.CheckedAt == nil || !v.CheckedAt.Equal(at) {
		t.Fatalf("want checked_at %s, got %+v", at, v)
	}
	first := at
	at = at.Add(time.Hour)
	n.drop()
	if err := n.call(t.Context(), "user.query", []any{}, &rows); err != nil {
		t.Fatal(err)
	}
	if v := n.versionCheck(); v.CheckedAt == nil || !v.CheckedAt.Equal(at) || v.CheckedAt.Equal(first) {
		t.Fatalf("a reconnect checks again: want %s, got %+v", at, v)
	}
}

// A call the gate did not judge, to a function the check judges, is refused
// before anything is sent or logged; the check's own reads are not judged.
func TestACallTheGateDidNotJudgeIsRefusedUnsent(t *testing.T) {
	// Its refusals are deliberate: kept out of TestMain's.
	ungatedSeen.Lock()
	seen := maps.Clone(ungatedSeen.methods)
	ungatedSeen.Unlock()
	t.Cleanup(func() { ungatedSeen.Lock(); ungatedSeen.methods = seen; ungatedSeen.Unlock() })
	s, m := applyServer(t, fixtureUsers)
	ctx := context.WithValue(t.Context(), gatedKey{}, map[string]bool{"user.query": true})
	var rows []nasUser
	if err := s.nas.call(ctx, "user.query", []any{}, &rows); err != nil {
		t.Fatalf("a judged read goes out: %v", err)
	}
	var v string
	if err := s.nas.call(ctx, "system.version", []any{}, &v); err != nil {
		t.Fatalf("the check's own read is never judged: %v", err)
	}
	before := len(m.fakeRPC.calls)
	if err := s.nas.call(ctx, "group.query", []any{}, &rows); err == nil {
		t.Fatal("a read the gate did not judge went out")
	}
	if err := s.send(ctx, applyCaller(ApplyRequest{CallID: "c1", Subject: "sub-1"}), "user.update", []any{11, map[string]any{"locked": true}}, nil); err == nil {
		t.Fatal("a write the gate did not judge went out")
	}
	if len(m.fakeRPC.calls) != before {
		t.Fatalf("sent %v", m.fakeRPC.calls[before:])
	}
	if _, count := s.log.Head(); count != 0 {
		t.Fatalf("logged %d records for a write never sent", count)
	}
}
