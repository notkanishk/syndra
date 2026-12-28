package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"syndra/addons/truenas/compat"
)

// The version check's hold decides per change (design-version-check §14):
// an apply is held only when a function it will call is not unchanged.

// unjudgedSeen is every call an apply's gate did not judge, across the whole
// suite: TestMain fails the run on any, so every apply scenario the suite has
// shows the functions it called are a subset of the ones its gate checked.
var unjudgedSeen = struct {
	sync.Mutex
	methods map[string]bool
}{methods: map[string]bool{}}

func TestMain(m *testing.M) {
	check := unjudged
	unjudged = func(ctx context.Context, method string) error {
		err := check(ctx, method)
		if err != nil {
			unjudgedSeen.Lock()
			unjudgedSeen.methods[method] = true
			unjudgedSeen.Unlock()
		}
		return err
	}
	code := m.Run()
	if len(unjudgedSeen.methods) > 0 {
		var seen []string
		for f := range unjudgedSeen.methods {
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
	connect(t, s.nas)
	s.nas.report, s.nas.probeDue = report, s.nas.now()
}

// connect gives n its session now, as a connection made before the test, so
// a report set on it is not one a reconnect starts over from.
func connect(t *testing.T, n *NAS) {
	t.Helper()
	if n.client == nil {
		if c, err := n.dial(); err == nil { // an unreachable NAS stays unconnected
			n.client, n.lastRead = c, n.now()
		}
	}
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

// version_check.checked_at is when the report was swapped in: absent while
// unread, set by the probe, and moved by a reconnect's probe.
func TestCheckedAtIsWhenTheReportLanded(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups})
	n := s.nas
	at := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	n.now = func() time.Time { return at }
	n.drop()
	n.report = nil
	if v := s.versionCheck(); v.State != "unread" || v.CheckedAt != nil || len(v.Functions) != 0 {
		t.Fatalf("unread: want no checked_at and no functions, got %+v", v)
	}
	var rows []nasUser
	if err := n.call(t.Context(), "user.query", []any{}, &rows); err != nil {
		t.Fatal(err)
	}
	if v := s.versionCheck(); v.State != "unchanged" || v.CheckedAt == nil || !v.CheckedAt.Equal(at) {
		t.Fatalf("want unchanged, checked_at %s, got %+v", at, v)
	}
	first := at
	at = at.Add(time.Hour)
	n.drop()
	if err := n.call(t.Context(), "user.query", []any{}, &rows); err != nil {
		t.Fatal(err)
	}
	if v := s.versionCheck(); v.CheckedAt == nil || !v.CheckedAt.Equal(at) || v.CheckedAt.Equal(first) {
		t.Fatalf("a reconnect checks again: want %s, got %+v", at, v)
	}
}

// A call the gate did not judge, to a function the check judges, is refused
// before anything is sent or logged; the check's own reads are not judged.
func TestACallTheGateDidNotJudgeIsRefusedUnsent(t *testing.T) {
	// Its refusals are deliberate: kept out of TestMain's.
	unjudgedSeen.Lock()
	seen := maps.Clone(unjudgedSeen.methods)
	unjudgedSeen.Unlock()
	t.Cleanup(func() { unjudgedSeen.Lock(); unjudgedSeen.methods = seen; unjudgedSeen.Unlock() })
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

// What locate settles is answered as itself, never as the version check's
// hold on a create it took the missing account for: a binding conflict over
// two accounts on one uid, a NAS that cannot be reached, a stale plan and an
// absence read out of a capped list. A reply this
// add-on could not read is the hold's, naming the read.
func TestLocateOutcomesComeBeforeTheHold(t *testing.T) {
	c := idCase{binding: Binding{Username: "bob", UID: 300001, UIDKind: uidKindAccount}, nas: `[
		{"username":"bob_a","id":11,"uid":300001,"locked":false,"smb":false,"groups":[]},
		{"username":"bob_b","id":12,"uid":300001,"locked":false,"smb":false,"groups":[]}]`}
	s, m := c.server(t)
	changing(t, s, "user.create")
	if rr := postApply(t, s, oneApply); rr.Code != 409 || problemCode(t, rr) != CodeBindingConflict || len(m.updates)+len(m.creates) != 0 {
		t.Fatalf("two accounts on one uid: want 409 %s, got %d %s", CodeBindingConflict, rr.Code, rr.Body.String())
	}

	s, _ = applyServer(t, `[]`)
	s.nas = newNAS(func() (rpc, error) { return nil, errors.New("connection refused") })
	s.nas.version = "25.04.2"
	checked(s.nas)
	changing(t, s, "user.create")
	if rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","fingerprint":"any","desired":{"enabled":true}}`); rr.Code != 503 || problemCode(t, rr) != CodeTargetUnreachable {
		t.Fatalf("unreachable: want 503 %s, got %d %s", CodeTargetUnreachable, rr.Code, rr.Body.String())
	}

	// A plan made before the account moved: PLAN_STALE, never held for the
	// update it would have sent.
	s, m = homeServer(t, homeUser, nil, nil)
	changing(t, s, "user.update")
	if rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","fingerprint":"stale","desired":{"enabled":false}}`); rr.Code != 409 || problemCode(t, rr) != CodePlanStale || len(m.updates) != 0 {
		t.Fatalf("a stale fingerprint: want 409 %s, got %d %s", CodePlanStale, rr.Code, rr.Body.String())
	}

	// An absence read out of a capped list: blocked, never held for the
	// create it would have made.
	s, m = applyServer(t, `[]`)
	m.fakeRPC.answers = map[string]string{"user.query": cappedUsers()}
	changing(t, s, "user.create")
	if rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"group":["lab_makers"]}}`); rr.Code != 422 || problemCode(t, rr) != CodeApplyBlocked || len(m.creates) != 0 {
		t.Fatalf("a capped list: want 422 %s, got %d %s", CodeApplyBlocked, rr.Code, rr.Body.String())
	}

	s, m = applyServer(t, `[]`)
	m.fakeRPC.answers = map[string]string{"user.query": `null`} // no answer: errNoAnswer, which writeUnsupported does not name
	changing(t, s, "user.query")
	held(t, s, m, postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"group":["lab_makers"]}}`), "user.query")
}

// A leaver's lock with the home limit managed and none given still lands
// while a read only its read-back makes is changed: that read is skipped, so
// the limit reads as unknown (left out), never held, never sent unjudged. On
// an unchanged version the same lock reads it back.
func TestALockIsNotHeldByAnOptionalRead(t *testing.T) {
	const body = `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":false,"home_quota":[]}}`
	for _, f := range []string{"", "sharing.smb.query", "pool.dataset.query", "pool.dataset.get_quota"} {
		s, m := homeServer(t, homeUser, map[string]string{
			"sharing.smb.query":      `[{"name":"main","path":"/mnt/pool/main","enabled":true}]`,
			"pool.dataset.get_quota": `[{"id":3001,"quota":10737418240,"used_bytes":10}]`,
		}, nil)
		if f != "" {
			changing(t, s, f)
		}
		rr := postApply(t, s, body)
		out := decodeOutcome(t, rr)
		if rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 1 || m.updates[0]["locked"] != true {
			t.Fatalf("%q changed: the lock must land: %d %s", f, rr.Code, rr.Body.String())
		}
		if _, read := out.Observed[FieldHomeQuota]; read != (f == "") {
			t.Fatalf("%q changed: observed %v, want the limit read only on an unchanged version", f, out.Observed)
		}
	}
}

// A leaver's lock that also carries a limit is never held by the limit's
// functions (owner, Q14: revocations land): with any of them changed the lock
// is sent and the limit is not, read or written, so it stays unknown.
func TestALockIsNotHeldByItsLimit(t *testing.T) {
	const body = `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":false,"home_quota":["10737418240"]}}`
	for _, f := range []string{"", "pool.dataset.get_quota", "pool.dataset.set_quota", "sharing.smb.query", "pool.dataset.query"} {
		s, m := homeServer(t, homeUser, map[string]string{"pool.dataset.get_quota": `[]`}, nil)
		if f != "" {
			changing(t, s, f)
		}
		rr := postApply(t, s, body)
		if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 1 || m.updates[0]["locked"] != true {
			t.Fatalf("%q changed: the lock must land: %d %s", f, rr.Code, rr.Body.String())
		}
		if sent := lastCallParams(m, "pool.dataset.set_quota") != nil; sent && f != "" {
			t.Fatalf("%q changed: limit sent %v, want it sent only on an unchanged version: %s %v", f, sent, rr.Body.String(), m.fakeRPC.calls)
		}
	}
	// Already locked, smb off: nothing for user.update, so only the limit is
	// owed, and a changed limit read skips it; the lock still answers no
	// change, never a failure.
	locked := strings.Replace(strings.Replace(homeUser, `"locked":false`, `"locked":true`, 1), `"smb":true`, `"smb":false`, 1)
	for _, f := range []string{"sharing.smb.query", "pool.dataset.get_quota"} {
		s, m := homeServer(t, locked, map[string]string{"pool.dataset.get_quota": `[]`}, nil)
		changing(t, s, f)
		rr := postApply(t, s, body)
		if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectNoChange || lastCallParams(m, "pool.dataset.set_quota") != nil {
			t.Fatalf("already locked, %q changed: want 200 no_change, no limit sent: %d %s", f, rr.Code, rr.Body.String())
		}
	}
}

// A lock that really owes a limit: its home is in a home place TrueNAS
// serves (the share read for real, since the lock's write drops every kept
// copy) and its limit table holds another value. On an unchanged version the
// limit is sent; with its read or its write changed it is skipped, never tried
// (convergeQuota's judgedAll); with the lock's own write changed nothing is.
func TestALockThatOwesALimitSendsItOnlyOnAnUnchangedVersion(t *testing.T) {
	const body = `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":false,"home_quota":["10737418240"]}}`
	for _, f := range []string{"", "pool.dataset.get_quota", "pool.dataset.set_quota", "user.update"} {
		s, m := homeServer(t, homeUser, map[string]string{
			"pool.dataset.get_quota": `[{"id":3001,"quota":5368709120}]`,
			"pool.dataset.query": `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
				{"name":"pool/main/home_dir","mountpoint":"` + homePlace + `"}]`,
			"filesystem.listdir /mnt/pool/main": `[{"name":"home_dir","path":"` + homePlace + `"}]`,
			"filesystem.getacl /mnt/pool/main":  aclJSON(0),
			"filesystem.getacl " + homePlace:    aclJSON(0),
		}, nil)
		m.fakeRPC.shares = `[{"name":"main","path":"/mnt/pool/main","enabled":true}]`
		if f == "" {
			report := compat.Report{}
			for name := range deps {
				report[name] = compat.Verdict{State: compat.Unchanged}
			}
			connect(t, s.nas)
			s.nas.report, s.nas.probeDue = report, s.nas.now()
		} else {
			changing(t, s, f)
		}
		rr := postApply(t, s, body)
		sent := lastCallParams(m, "pool.dataset.set_quota") != nil
		if sent != (f == "") {
			t.Fatalf("%q changed: limit sent %v, want it sent only on an unchanged version: %d %s %v", f, sent, rr.Code, rr.Body.String(), m.fakeRPC.calls)
		}
		if lands := len(m.updates) == 1 && m.updates[0]["locked"] == true; lands != (f != "user.update") {
			t.Fatalf("%q changed: lock landed %v, want it held only by its own write: %d %s", f, lands, rr.Code, rr.Body.String())
		}
		if f == "" && !strings.Contains(decodeOutcome(t, rr).Detail, "Home folder limit set to 10 GiB.") {
			t.Fatalf("unchanged: the outcome does not say the limit was set: %s", rr.Body.String())
		}
		// Skipped, not tried: a changed limit function leaves the limit as
		// TrueNAS holds it and the outcome says nothing about it.
		if f != "" && f != "user.update" && strings.Contains(decodeOutcome(t, rr).Detail, "limit") {
			t.Fatalf("%q changed: the limit was tried: %s", f, rr.Body.String())
		}
	}
}

// A home folder wanted reads only whether its folder is free (decideHome:
// filesystem.stat), never where homes may go: those reads are a limit's
// (limitFunctions), so with one of them changed an apply that makes a home and
// sets no limit is sent, and makes the home.
func TestAWantedHomeIsNotHeldByWhereHomesMayGo(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`, nil, noSuchPath)
	changing(t, s, "sharing.smb.query")
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"group":["lab_makers"],"home":["true"]}}`)
	if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 1 || m.updates[0]["home_create"] != true {
		t.Fatalf("want sent with the home made: %d %s %v", rr.Code, rr.Body.String(), m.updates)
	}
}

// A lock with a home wanted and a read of where homes may go changed: the
// lock is sent, with no home in it.
func TestALockIsNotHeldByWhereHomesMayGo(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`, nil, nil)
	changing(t, s, "sharing.smb.query")
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"enabled":false,"home":["true"]}}`)
	if out := decodeOutcome(t, rr); rr.Code != 200 || out.Effect != EffectApplied || len(m.updates) != 1 || m.updates[0]["locked"] != true {
		t.Fatalf("the lock must land: %d %s", rr.Code, rr.Body.String())
	}
	if _, home := m.updates[0]["home"]; home {
		t.Fatalf("a lock wrote a home: %v", m.updates[0])
	}
}

// A gate that finds the check unread, which only a reconnect since locate's
// reads leaves, answers busy, nothing sent: never held, which would read an
// unread NAS as one that changed.
func TestAGateOnAnUnreadCheckIsBusy(t *testing.T) {
	s, _ := homeServer(t, homeUser, nil, nil)
	connect(t, s.nas)
	s.nas.report, s.nas.probeDue = nil, s.nas.now().Add(time.Minute)
	_, err := s.gate(t.Context(), caller{}, nil, desiredState{})
	if !errors.Is(err, ErrBusy) || !errors.Is(err, ErrNotSent) || errors.As(err, new(*versionHeld)) {
		t.Fatalf("want busy, nothing sent, never held; got %v", err)
	}
}

// A store that fails under the gate changes nothing it answers: a function its
// own record stops is still held, never answered as the store's failure
// (errStoreUnreadable). That the records come from the snapshot is
// TestAGateTakesTheArmedTrialFromTheSnapshot's.
func TestAGateHoldsAStoppedFunctionFromTheSnapshot(t *testing.T) {
	s, _ := boundServer(t, unlockedCharlotte)
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1"})
	s.store.db.Close()
	_, err := s.gate(t.Context(), caller{operation: "apply", subject: "sub-1", callID: "c1"}, nil, desiredState{})
	held := new(*versionHeld)
	if !errors.As(err, held) || !slices.Equal((*held).stopped, []string{"user.update"}) || errors.Is(err, errStoreUnreadable) {
		t.Fatalf("want user.update held from the snapshot, the store unread; got %v", err)
	}
}

// The gate takes its records from the snapshot the check was run with, never
// the store (admit reads that before each write): where the two disagree on
// Try again's armed trial, the gate follows the snapshot both ways.
func TestAGateTakesTheArmedTrialFromTheSnapshot(t *testing.T) {
	who := caller{operation: "apply", subject: "sub-1", callID: "c1"}
	for _, c := range []struct {
		name            string
		store, snapshot *Trial
		wantHeld        bool
	}{
		{"armed in the snapshot only", nil, &Trial{CallID: "c1", Subject: "sub-1"}, false},
		{"armed in the store only", &Trial{CallID: "c1", Subject: "sub-1"}, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := boundServer(t, unlockedCharlotte)
			putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Trial: c.store})
			s.nas.mu.Lock()
			snapshot := slices.Clone(s.nas.holds)
			snapshot[0].Trial = c.snapshot
			s.nas.holds = snapshot
			s.nas.mu.Unlock()
			_, err := s.gate(t.Context(), who, nil, desiredState{})
			if held := errors.As(err, new(*versionHeld)); held != c.wantHeld || (!held && err != nil) {
				t.Fatalf("held %v, want %v: %v", held, c.wantHeld, err)
			}
		})
	}
}

// A gate whose check lost the session before it answered is the NAS down,
// nothing sent, as ready answers it: never busy, never held.
func TestAGateOnALostCheckIsNotReached(t *testing.T) {
	s, _ := homeServer(t, homeUser, nil, nil)
	connect(t, s.nas)
	s.nas.report, s.nas.client = nil, nil
	_, err := s.gate(t.Context(), caller{}, nil, desiredState{})
	if !errors.Is(err, ErrNotSent) || errors.Is(err, ErrBusy) || errors.As(err, new(*versionHeld)) {
		t.Fatalf("want not reached, nothing sent; got %v", err)
	}
}
