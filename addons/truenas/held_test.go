package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"syndra/addons/truenas/compat"
)

// A write TrueNAS accepted and did not make (design-version-check §12): the
// second try (9j.1), the hold (9j.2) and Try again (9j.3).

// unlockedCharlotte is an account that is on, bound to sub-1; switching it off
// writes the closed field locked: true.
const unlockedCharlotte = `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":false,"groups":[42]}]`

// ungroupedCharlotte is the same account in no group.
const ungroupedCharlotte = `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":false,"groups":[]}]`

const switchOff = `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":false}}`

func boundServer(t *testing.T, users string, bindings ...Binding) (*server, *mutatingRPC) {
	t.Helper()
	s, m := applyServer(t, users)
	if len(bindings) == 0 {
		bindings = []Binding{{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}}
	}
	for _, b := range bindings {
		if err := s.store.PutBinding(b); err != nil {
			t.Fatal(err)
		}
	}
	return s, m
}

// userUpdatesUnder is the user.update intents the log holds for callID.
func userUpdatesUnder(t *testing.T, s *server, callID string) int {
	t.Helper()
	n := 0
	for _, r := range records(t, s) {
		if r.Outcome == outcomeIntent && r.Write == "user.update" && r.CallID == callID {
			n++
		}
	}
	return n
}

func TestAWriteThatDidNotTakeTakesOnTheSecondTry(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	m.divergeOn = map[string]any{"locked": false}
	m.after = map[string]func(){"user.update": func() { m.divergeOn = nil }}

	rr := postApply(t, s, switchOff)
	out := decodeOutcome(t, rr)
	if rr.Code != http.StatusOK || out.Effect != EffectApplied || out.Unverified {
		t.Fatalf("want applied and verified, got %d %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(out.Detail, "didn't make this change the first time. It took on the second try. Nothing for you to do.") {
		t.Fatalf("want the second try's sentence, got %q", out.Detail)
	}
	after, err := s.readBack(t.Context(), "charlotte")
	if err != nil {
		t.Fatal(err)
	}
	if out.Fingerprint != fingerprintSubject(after) || after.Enabled {
		t.Fatalf("want the second read's fingerprint of a locked account, got %s", out.Fingerprint)
	}
	if n := userUpdatesUnder(t, s, "c1"); n != 2 {
		t.Fatalf("want two user.update intents under the call, got %d", n)
	}
}

func TestAWriteThatDidNotTakeTwiceIsBlocked(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	m.divergeOn = map[string]any{"locked": false}

	rr := postApply(t, s, switchOff)
	out := decodeOutcome(t, rr)
	if rr.Code != http.StatusUnprocessableEntity || out.Effect != EffectBlocked {
		t.Fatalf("want blocked, got %d %s", rr.Code, rr.Body.String())
	}
	if want := "TrueNAS accepted this change twice and didn't make it: asked locked: true, read locked: false."; out.Detail != want {
		t.Fatalf("want %q, got %q", want, out.Detail)
	}
	if len(m.updates) != 2 {
		t.Fatalf("want one write and one resend, got %d", len(m.updates))
	}
}

// Only the closed fields go again: groups (and the home fields) are
// normalised and resolved on write, and home_create is not idempotent.
func TestTheSecondTrySendsTheClosedFieldsOnly(t *testing.T) {
	s, m := boundServer(t, ungroupedCharlotte)
	m.divergeOn = map[string]any{"locked": false}
	m.after = map[string]func(){"user.update": func() { m.divergeOn = nil }}

	postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":false,"group":["lab_makers"]}}`)
	if len(m.updates) != 2 {
		t.Fatalf("want two writes, got %d", len(m.updates))
	}
	if _, groups := m.updates[0]["groups"]; !groups {
		t.Fatalf("the first write should carry the groups: %v", m.updates[0])
	}
	if got := slices.Sorted(maps.Keys(m.updates[1])); !slices.Equal(got, []string{"locked"}) || m.updates[1]["locked"] != true {
		t.Fatalf("want the resend to carry locked: true alone, got %v", m.updates[1])
	}
}

// A field TrueNAS resolves on write (groups here) reading back otherwise is
// not a fault: nothing is resent.
func TestAResolvedFieldIsNotResent(t *testing.T) {
	s, m := boundServer(t, ungroupedCharlotte)
	m.divergeOn = map[string]any{"groups": []any{}}

	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":true,"group":["lab_makers"]}}`)
	if out := decodeOutcome(t, rr); out.Effect != EffectApplied {
		t.Fatalf("want applied, got %s", rr.Body.String())
	}
	if len(m.updates) != 1 {
		t.Fatalf("want one write, got %d: %v", len(m.updates), m.updates)
	}
}

// A create is never sent twice: its mismatch is answered by the closed
// fields of the create, as user.update on the account's record.
func TestACreateThatDidNotTakeIsResentAsAnUpdate(t *testing.T) {
	s, m := applyServer(t, `[]`)
	m.divergeOn = map[string]any{"locked": true}
	m.after = map[string]func(){"user.create": func() { m.divergeOn = nil }}

	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-9","email":"becky@example.org","desired":{"enabled":true}}`)
	if out := decodeOutcome(t, rr); rr.Code != http.StatusOK || out.Effect != EffectApplied || out.Unverified {
		t.Fatalf("want applied, got %d %s", rr.Code, rr.Body.String())
	}
	if len(m.creates) != 1 || len(m.updates) != 1 {
		t.Fatalf("want one create and one update, got %d and %d", len(m.creates), len(m.updates))
	}
	want := map[string]any{"locked": false, "smb": false, "password_disabled": true}
	if !maps.Equal(m.updates[0], want) {
		t.Fatalf("want the create's closed fields, got %v", m.updates[0])
	}
}

// A resend that fails is still applied: something landed. Unverified, and
// never "nothing was sent".
func TestAResendThatFailsIsAppliedAndUnverified(t *testing.T) {
	for _, tc := range []struct {
		name   string
		break_ func(s *server, m *mutatingRPC, cancel context.CancelFunc)
	}{
		{"unreachable", func(s *server, _ *mutatingRPC, _ context.CancelFunc) {
			s.nas.drop()
			s.nas.dial = func() (rpc, error) { return nil, errors.New("dial tcp: connection refused") }
		}},
		{"refused", func(_ *server, m *mutatingRPC, _ context.CancelFunc) { m.rateLimitOn = "user.update" }},
		{"the budget spent", func(_ *server, _ *mutatingRPC, cancel context.CancelFunc) { cancel() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := boundServer(t, unlockedCharlotte)
			m.divergeOn = map[string]any{"locked": false}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			// After the first read-back's group read: the account was read, the
			// resend is next.
			m.after = map[string]func(){"group.query": func() {
				if len(m.updates) == 1 {
					if reads++; reads == 1 {
						tc.break_(s, m, cancel)
					}
				}
			}}
			body := withContractVersion(t, withFingerprint(t, s, switchOff))
			rr := httptest.NewRecorder()
			s.handleApply(rr, httptest.NewRequest(http.MethodPost, "/apply", strings.NewReader(body)).WithContext(ctx), []byte(body))
			out := decodeOutcome(t, rr)
			if rr.Code != http.StatusOK || out.Effect != EffectApplied || !out.Unverified || out.Fingerprint != "" {
				t.Fatalf("want 200 applied and unverified, got %d %s", rr.Code, rr.Body.String())
			}
			if !strings.Contains(out.Detail, "Syndra couldn't check it a second time") {
				t.Fatalf("want the not-confirmed sentence, got %q", out.Detail)
			}
		})
	}
}

// Guard: a purge is never resent (user.delete has no read-back to compare).
func TestAPurgeWhoseDeleteFailsSendsItOnce(t *testing.T) {
	s, _ := opServer(t)
	deletes := 0
	s.elevated = func(string) (rpc, error) { return &failingDelete{deletes: &deletes}, nil }
	if rr := postOperation(t, s, "account.purge", `{"call_id":"c1","subject":"sub-1","params":{"elevated_key":"k"}}`); rr.Code == http.StatusOK {
		t.Fatalf("a failed delete must not answer 200: %s", rr.Body.String())
	}
	if deletes != 1 {
		t.Fatalf("want one user.delete, got %d", deletes)
	}
}

type failingDelete struct{ deletes *int }

func (f *failingDelete) Call(method string, _ int64, params any) (json.RawMessage, error) {
	if method == "core.get_methods" {
		return envelope(listing(elevatedListing(), params)), nil
	}
	*f.deletes++
	return errorEnvelope("[EFAULT] user.delete: failed"), nil
}
func (*failingDelete) Close() error { return nil }

// health reads /health's version check, held to the schema.
func health(t *testing.T, s *server) VersionCheck {
	t.Helper()
	rr := httptest.NewRecorder()
	s.handleHealth(rr, httptest.NewRequest(http.MethodGet, "/health", nil), nil)
	assertSchema(t, "health.json", rr.Body.Bytes(), "health")
	var h Health
	if err := json.Unmarshal(rr.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	return h.VersionCheck
}

func function(t *testing.T, v VersionCheck, name string) VersionFunction {
	t.Helper()
	for _, f := range v.Functions {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no %s in %+v", name, v)
	return VersionFunction{}
}

// held stops sub-1's account on user.update: two mismatches.
func heldServer(t *testing.T, users string, bindings ...Binding) (*server, *mutatingRPC) {
	t.Helper()
	s, m := boundServer(t, users, bindings...)
	m.divergeOn = map[string]any{"locked": false}
	if rr := postApply(t, s, switchOff); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want the second mismatch blocked, got %d %s", rr.Code, rr.Body.String())
	}
	m.divergeOn, m.updates = nil, nil
	return s, m
}

func storedHolds(t *testing.T, s *server) []Hold {
	t.Helper()
	holds, err := s.store.Holds()
	if err != nil {
		t.Fatal(err)
	}
	return holds
}

func TestTwoMismatchesStopTheFunction(t *testing.T) {
	s, m := heldServer(t, unlockedCharlotte)

	v := health(t, s)
	f := function(t, v, "user.update")
	if v.State != "unchanged" || f.Verdict != "unchanged" || len(f.Observed) != 1 || !slices.Contains(f.Holds, "password.set") {
		t.Fatalf("want user.update stopped by one record, its schema's verdict unchanged, got %s %+v", v.State, f)
	}
	if r := f.Observed[0]; r.Subject != "sub-1" || r.Narrowed || r.Detail != "user.update: asked locked: true, read locked: false" {
		t.Fatalf("want sub-1's own record, got %+v", r)
	}
	if note := health(t, s).Note; !strings.HasSuffix(note, "press Try again on the system's page.") || strings.Contains(note, "Update the add-on") {
		t.Fatalf("want the note to end on Try again, got %q", note)
	}
	// The subject plans and applies as blocked, and nothing is sent for it.
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[{"subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":false}}]}`)
	if !strings.Contains(rr.Body.String(), `"effect":"blocked"`) {
		t.Fatalf("want the plan blocked, got %s", rr.Body.String())
	}
	if rr := postApply(t, s, strings.Replace(switchOff, "c1", "c2", 1)); decodeOutcome(t, rr).Effect != EffectBlocked || len(m.updates) != 0 {
		t.Fatalf("want blocked and nothing sent, got %s, %d writes", rr.Body.String(), len(m.updates))
	}
}

// Another account's write through the function waits: held, nothing sent.
func TestAnotherRowWaitsOnAStoppedFunction(t *testing.T) {
	s, m := heldServer(t, twoAccounts, charlotteAndBecky...)
	rr := postApply(t, s, `{"call_id":"b1","subject":"sub-2","email":"becky@example.org","desired":{"enabled":false}}`)
	versionUnsupportedNamingVerdict(t, rr, "user.update", "unchanged")
	if len(m.updates) != 0 {
		t.Fatalf("a write through a stopped function was sent: %v", m.updates)
	}
}

// Nothing but a second mismatch holds.
func TestOnlyASecondMismatchStopsAFunction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		break_ func(s *server, m *mutatingRPC)
	}{
		{"a refusal", func(_ *server, m *mutatingRPC) { m.rateLimitOn = "user.update" }},
		{"a read-back that failed", func(_ *server, m *mutatingRPC) { m.failReadAfterUpdate = true }},
		{"a resend that was not sent", func(s *server, m *mutatingRPC) {
			// After the first read-back: the account was read, the resend is next.
			m.after = map[string]func(){"group.query": func() {
				if len(m.updates) == 1 {
					s.nas.drop()
					s.nas.dial = func() (rpc, error) { return nil, errors.New("dial tcp: connection refused") }
				}
			}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := boundServer(t, unlockedCharlotte)
			m.divergeOn = map[string]any{"locked": false}
			tc.break_(s, m)
			postApply(t, s, switchOff)
			if holds := storedHolds(t, s); len(holds) != 0 {
				t.Fatalf("want nothing held, got %+v", holds)
			}
		})
	}
}

func TestAStoppedFunctionSurvivesARestart(t *testing.T) {
	s, _ := heldServer(t, unlockedCharlotte)
	path := s.store.db.Path()
	s.store.Close()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	s.store = store
	s.nas = newNAS(s.nas.dial)
	s.nas.version = "25.04.2"
	checked(s.nas)
	if err := s.startHolds(); err != nil {
		t.Fatal(err)
	}
	if v := s.nas.verdict("user.update"); v.State != compat.Unchanged || !v.Stopped {
		t.Fatalf("want user.update still stopped after a restart, got %+v", v)
	}
}

func TestAConnectOnAnotherVersionForgetsTheRecords(t *testing.T) {
	s, m := heldServer(t, unlockedCharlotte)
	at := time.Now()
	m.fakeRPC.version = "TrueNAS-25.10.8"
	probeAgain(s, &at)
	if err := s.nas.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	if holds := storedHolds(t, s); len(holds) != 0 {
		t.Fatalf("want the records gone on another version, got %+v", holds)
	}
	if f := function(t, health(t, s), "user.update"); f.Verdict != "unchanged" || f.Observed != nil {
		t.Fatalf("want user.update unchanged, got %+v", f)
	}
}

// Storing or deleting a record re-runs the check at once, with no connect
// between: the function's holds move with it, its verdict and checked_at do
// not (checked_at dates the schemas' read, §12.2).
func TestTheHoldsMoveWithTheRecords(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	at := time.Now().Add(-time.Hour)
	before := probedAt(t, s, &at)

	at = at.Add(time.Minute)
	m.divergeOn = map[string]any{"locked": false}
	postApply(t, s, switchOff)
	stored := health(t, s)
	if f := function(t, stored, "user.update"); stored.State != "unchanged" || len(f.Holds) == 0 || !stored.CheckedAt.Equal(before) {
		t.Fatalf("want user.update holding, unchanged, checked_at %v, got %s %+v at %v", before, stored.State, f, stored.CheckedAt)
	}

	at = at.Add(time.Minute)
	h := storedHolds(t, s)[0]
	if err := s.changeHolds(caller{operation: "test"}, func([]Hold) (_, del []Hold) { return nil, []Hold{h} }); err != nil {
		t.Fatal(err)
	}
	deleted := health(t, s)
	if f := function(t, deleted, "user.update"); len(f.Holds) != 0 || !deleted.CheckedAt.Equal(before) {
		t.Fatalf("want nothing held and checked_at %v, got %+v at %v", before, f, deleted.CheckedAt)
	}
}

// A narrowed record is listed on its function at once, stops no function
// and leaves checked_at.
func TestANarrowedRecordIsListedAndLeavesCheckedAt(t *testing.T) {
	s, _ := boundServer(t, unlockedCharlotte)
	at := time.Now().Add(-time.Hour)
	before := probedAt(t, s, &at)
	at = at.Add(time.Minute)
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Narrowed: true})
	v := health(t, s)
	f := function(t, v, "user.update")
	if len(f.Observed) != 1 || !f.Observed[0].Narrowed || len(f.Holds) != 0 || !v.CheckedAt.Equal(before) {
		t.Fatalf("want the narrowed record listed, nothing held, checked_at %v, got %+v at %v", before, f, v.CheckedAt)
	}
}

// A create's two mismatches went through two functions: the record is
// user.update's, for that account only, and the pass is not halted.
func TestACreatesTwoMismatchesStopOnlyThatAccount(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	m.divergeOn = map[string]any{"locked": true}
	rr := postApply(t, s, `{"call_id":"c9","subject":"sub-9","email":"becky@example.org","desired":{"enabled":true}}`)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want blocked, got %d %s", rr.Code, rr.Body.String())
	}
	holds := storedHolds(t, s)
	if len(holds) != 1 || holds[0].Function != "user.update" || !holds[0].Narrowed || holds[0].Subject != "sub-9" {
		t.Fatalf("want one record, user.update's, for sub-9 only, got %+v", holds)
	}
	if f := function(t, health(t, s), "user.update"); f.Verdict != "unchanged" || len(f.Holds) != 0 {
		t.Fatalf("want user.update unchanged and holding nothing, got %+v", f)
	}
	m.divergeOn, m.updates = nil, nil
	if rr := postApply(t, s, switchOff); rr.Code != http.StatusOK || len(m.updates) != 1 {
		t.Fatalf("want another account's write sent, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestASubjectHasOneRecordPerFunction(t *testing.T) {
	s, _ := applyServer(t, `[]`)
	put := func(h Hold) {
		t.Helper()
		if _, err := s.store.UpdateHolds(func(holds []Hold) (put, del []Hold) { return replacing(holds, h) }); err != nil {
			t.Fatal(err)
		}
	}
	put(Hold{Function: "user.update", Subject: "sub-1", Diff: "own"})
	put(Hold{Function: "user.update", Subject: "sub-1", Narrowed: true, Diff: "narrowed"})
	if holds := storedHolds(t, s); len(holds) != 1 || !holds[0].Narrowed {
		t.Fatalf("narrowing for sub-1 should delete sub-1's other record, got %+v", holds)
	}
	put(Hold{Function: "user.update", Subject: "sub-1", Diff: "own again"})
	if holds := storedHolds(t, s); len(holds) != 1 || holds[0].Narrowed {
		t.Fatalf("storing the function's record for sub-1 should delete sub-1's narrowed one, got %+v", holds)
	}
}

const twoAccounts = `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":false,"groups":[42]},` +
	`{"username":"becky","id":12,"uid":3002,"locked":false,"smb":false,"groups":[42]}]`

var charlotteAndBecky = []Binding{
	{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount},
	{SubjectID: "sub-2", Username: "becky", UID: 3002, UIDKind: uidKindAccount},
}

// retry is Try again's operation for subject, arming trialCallID.
func retry(t *testing.T, s *server, subject, trialCallID string) *httptest.ResponseRecorder {
	t.Helper()
	return postOperation(t, s, "function.retry", `{"call_id":"r-`+trialCallID+`","subject":"`+subject+`","params":{"function":"user.update","trial_call_id":"`+trialCallID+`"}}`)
}

func armed(t *testing.T, s *server, subject, trialCallID string) {
	t.Helper()
	rr := retry(t, s, subject, trialCallID)
	if rr.Code != http.StatusOK {
		t.Fatalf("want function.retry armed, got %d %s", rr.Code, rr.Body.String())
	}
	assertSchema(t, "operation_response.json", rr.Body.Bytes(), "function.retry's answer")
}

// putHold stores h as a record, as the apply would, and re-runs the verdict.
func putHold(t *testing.T, s *server, h Hold) {
	t.Helper()
	if h.Diff == "" {
		h.Diff = "asked locked: true, read locked: false"
	}
	h.Version = s.nas.Version()
	if err := s.changeHolds(caller{operation: "test"}, func(holds []Hold) (put, del []Hold) { return replacing(holds, h) }); err != nil {
		t.Fatal(err)
	}
}

func applyAs(t *testing.T, s *server, callID, subject, email, desired string) *httptest.ResponseRecorder {
	t.Helper()
	return postApply(t, s, `{"call_id":"`+callID+`","subject":"`+subject+`","email":"`+email+`","desired":`+desired+`}`)
}

// With the function's record armed for row A, nothing else writes through the
// function; row A's matching read-back clears the record.
func TestOnlyTheArmedTrialWritesThroughAStoppedFunction(t *testing.T) {
	s, m := heldServer(t, twoAccounts, charlotteAndBecky...)
	armed(t, s, "sub-1", "rowA")

	if rr := postOperation(t, s, "password.set", `{"call_id":"p1","subject":"sub-2","params":{"password":"`+theSecret+`"}}`); rr.Code == http.StatusOK {
		t.Fatalf("a password.set went through a stopped function: %s", rr.Body.String())
	}
	if rr := applyAs(t, s, "b1", "sub-2", "becky@example.org", `{"enabled":false}`); rr.Code == http.StatusOK {
		t.Fatalf("another account's apply went through a stopped function: %s", rr.Body.String())
	}
	if holds := storedHolds(t, s); len(m.updates) != 0 || len(holds) != 1 || holds[0].Trial == nil || holds[0].Trial.CallID != "rowA" {
		t.Fatalf("want nothing sent and the armed record standing, got %d writes, %+v", len(m.updates), holds)
	}

	if rr := applyAs(t, s, "rowA", "sub-1", "charlotte@example.org", `{"enabled":false}`); rr.Code != http.StatusOK {
		t.Fatalf("want the trial applied, got %d %s", rr.Code, rr.Body.String())
	}
	if holds := storedHolds(t, s); len(holds) != 0 {
		t.Fatalf("want the record cleared by the trial's read-back, got %+v", holds)
	}
	if v := s.nas.verdictOf("user.update"); v != "unchanged" {
		t.Fatalf("want user.update unchanged once cleared, got %s", v)
	}
}

// Admission is an apply's: another operation carrying the trial's call_id
// sends nothing.
func TestAnotherOperationWithTheTrialsCallIDSendsNothing(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Narrowed: true, Trial: &Trial{CallID: "rowA", Subject: "sub-1"}})
	if rr := postOperation(t, s, "password.set", `{"call_id":"rowA","subject":"sub-1","params":{"password":"`+theSecret+`"}}`); rr.Code == http.StatusOK {
		t.Fatalf("an operation with the trial's call_id went through: %s", rr.Body.String())
	}
	if len(m.updates) != 0 {
		t.Fatalf("want nothing sent, got %v", m.updates)
	}
}

// Admission is the trial's subject's: another subject's apply carrying the trial's call_id sends
// nothing (security review, 29 Dec 2026).
func TestAnotherSubjectsApplyWithTheTrialsCallIDSendsNothing(t *testing.T) {
	s, m := heldServer(t, twoAccounts, charlotteAndBecky...)
	armed(t, s, "sub-1", "rowA")
	if rr := applyAs(t, s, "rowA", "sub-2", "becky@example.org", `{"enabled":false}`); rr.Code == http.StatusOK {
		t.Fatalf("another subject's apply with the trial's call_id went through: %s", rr.Body.String())
	}
	if len(m.updates) != 0 {
		t.Fatalf("want nothing sent, got %v", m.updates)
	}
}

func TestATrialThatMismatchesTwiceStopsAgainWithItsReason(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Diff: "asked smb: false, read smb: true", CallID: "c0"})
	first := storedHolds(t, s)[0]
	armed(t, s, "sub-1", "rowA")
	m.divergeOn = map[string]any{"locked": false}
	if rr := postApply(t, s, strings.Replace(switchOff, "c1", "rowA", 1)); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want blocked, got %d %s", rr.Code, rr.Body.String())
	}
	holds := storedHolds(t, s)
	if len(holds) != 1 || holds[0].Diff != "asked locked: true, read locked: false" || holds[0].CallID != "rowA" || holds[0].Trial != nil || !holds[0].SeenAt.After(first.SeenAt) {
		t.Fatalf("want the record rewritten from the trial, got %+v", holds)
	}
}

// A trial that took for another account narrows the function's record to its
// own account: the function works, and not for that account.
func TestATrialThatTookForAnotherAccountNarrowsTheRecord(t *testing.T) {
	s, m := heldServer(t, twoAccounts, charlotteAndBecky...)
	armed(t, s, "sub-2", "rowB")
	if rr := applyAs(t, s, "rowB", "sub-2", "becky@example.org", `{"enabled":false}`); rr.Code != http.StatusOK {
		t.Fatalf("want the trial applied, got %d %s", rr.Code, rr.Body.String())
	}
	holds := storedHolds(t, s)
	if len(holds) != 1 || !holds[0].Narrowed || holds[0].Subject != "sub-1" || holds[0].Trial != nil {
		t.Fatalf("want the record narrowed to sub-1, got %+v", holds)
	}
	if v := s.nas.verdictOf("user.update"); v != "unchanged" {
		t.Fatalf("want user.update unchanged once narrowed, got %s", v)
	}
	m.updates = nil
	if rr := applyAs(t, s, "c2", "sub-1", "charlotte@example.org", `{"enabled":false}`); rr.Code != http.StatusUnprocessableEntity || len(m.updates) != 0 {
		t.Fatalf("want sub-1's write blocked and not sent, got %d %s", rr.Code, rr.Body.String())
	}
}

// A second account narrowed is a second record; the first stays as it was.
func TestASecondAccountsRecordLeavesTheFirst(t *testing.T) {
	s, m := boundServer(t, twoAccounts, charlotteAndBecky...)
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Narrowed: true})
	first := storedHolds(t, s)[0]
	m.divergeOn = map[string]any{"locked": true}
	if rr := applyAs(t, s, "c9", "sub-9", "bayley@example.org", `{"enabled":true}`); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want the create blocked, got %d %s", rr.Code, rr.Body.String())
	}
	holds := storedHolds(t, s)
	i := slices.IndexFunc(holds, func(h Hold) bool { return h.Subject == "sub-1" })
	if len(holds) != 2 || i < 0 || holds[i] != first {
		t.Fatalf("want sub-1's record as it was beside sub-9's, got %+v", holds)
	}
}

// A trial that sent nothing keeps its arm: the backend sends the same row
// again, and it is still the trial.
func TestATrialThatSentNothingKeepsItsArm(t *testing.T) {
	s, _ := heldServer(t, unlockedCharlotte)
	armed(t, s, "sub-1", "rowA")
	dial := s.nas.dial
	s.nas.drop()
	s.nas.dial = func() (rpc, error) { return nil, errors.New("dial tcp: connection refused") }
	if rr := applyAs(t, s, "rowA", "sub-1", "charlotte@example.org", `{"enabled":false}`); rr.Code == http.StatusOK {
		t.Fatalf("want nothing sent, got %s", rr.Body.String())
	}
	if holds := storedHolds(t, s); len(holds) != 1 || holds[0].Trial == nil {
		t.Fatalf("want the arm kept, got %+v", holds)
	}
	s.nas.dial, s.nas.lastTry = dial, time.Time{}
	if rr := applyAs(t, s, "rowA", "sub-1", "charlotte@example.org", `{"enabled":false}`); rr.Code != http.StatusOK {
		t.Fatalf("want the same row to be the trial, got %d %s", rr.Code, rr.Body.String())
	}
	if holds := storedHolds(t, s); len(holds) != 0 {
		t.Fatalf("want the record cleared, got %+v", holds)
	}
}

// A trial that writes no closed field tested nothing: the arm is spent and the
// record stays.
func TestATrialThatChangesNothingSpendsItsArm(t *testing.T) {
	s, _ := heldServer(t, unlockedCharlotte)
	armed(t, s, "sub-1", "rowA")
	if rr := applyAs(t, s, "rowA", "sub-1", "charlotte@example.org", `{"enabled":true}`); rr.Code != http.StatusOK {
		t.Fatalf("want no change, got %d %s", rr.Code, rr.Body.String())
	}
	if holds := storedHolds(t, s); len(holds) != 1 || holds[0].Trial != nil {
		t.Fatalf("want the record kept and its arm spent, got %+v", holds)
	}
}

// Only an observed record can be tried again: with none, or on a function
// whose shape changed, Try again is refused and nothing is armed.
func TestTryAgainWithNothingToTryIsRefused(t *testing.T) {
	refused := func(t *testing.T, rr *httptest.ResponseRecorder) {
		t.Helper()
		assertSchema(t, "error.json", rr.Body.Bytes(), "the refusal")
		var p struct{ Code, Detail string }
		if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if rr.Code != http.StatusConflict || p.Code != CodeOperationFailed || p.Detail != retryRefused {
			t.Fatalf("want 409 %s %q, got %d %s", CodeOperationFailed, retryRefused, rr.Code, rr.Body.String())
		}
	}
	t.Run("no record", func(t *testing.T) {
		s, _ := boundServer(t, unlockedCharlotte)
		refused(t, retry(t, s, "sub-1", "rowA"))
		if holds := storedHolds(t, s); len(holds) != 0 {
			t.Fatalf("want nothing armed, got %+v", holds)
		}
	})
	for name, remove := range map[string]bool{"a function whose shape changed": false, "a function TrueNAS no longer offers": true} {
		t.Run(name, func(t *testing.T) {
			s, _ := boundServer(t, unlockedCharlotte)
			s.nas.methods = edited(t, "user.update", remove)
			putHold(t, s, Hold{Function: "user.update", Subject: "sub-1"})
			refused(t, retry(t, s, "sub-1", "rowA"))
			if holds := storedHolds(t, s); holds[0].Trial != nil {
				t.Fatalf("want nothing armed, got %+v", holds)
			}
		})
	}
}

// An armed subject plans as any account; the first other apply for it spends
// the arm, and it is blocked again.
func TestAnArmedSubjectIsBlockedAgainAfterAnotherApply(t *testing.T) {
	s, _ := heldServer(t, unlockedCharlotte)
	armed(t, s, "sub-1", "rowA")
	plan := func() string {
		rr := httptest.NewRecorder()
		planInto(t, s, rr, `{"subjects":[{"subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":false}}]}`)
		return rr.Body.String()
	}
	if got := plan(); !strings.Contains(got, `"effect":"apply"`) {
		t.Fatalf("want the armed subject planned as apply, got %s", got)
	}
	if rr := applyAs(t, s, "c5", "sub-1", "charlotte@example.org", `{"enabled":false}`); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want another apply for it blocked, got %d %s", rr.Code, rr.Body.String())
	}
	if got := plan(); !strings.Contains(got, `"effect":"blocked"`) {
		t.Fatalf("want it planned as blocked again, got %s", got)
	}
}

// Health reads the records and the holds they made as one snapshot: a record
// stored and not yet observed is not listed beside a function it does not
// yet hold (§12.2, health.json VersionFunction).
func TestHealthShowsTheRecordsItsVerdictWasCheckedWith(t *testing.T) {
	s, _ := boundServer(t, unlockedCharlotte)
	h := Hold{Function: "user.update", Subject: "sub-1", Diff: "asked locked: true, read locked: false", SeenAt: time.Now().UTC()}
	if _, err := s.store.UpdateHolds(func([]Hold) (put, _ []Hold) { return []Hold{h}, nil }); err != nil {
		t.Fatal(err)
	}
	if f := function(t, health(t, s), "user.update"); len(f.Observed) > 0 {
		t.Fatalf("a record not yet observed was listed before it holds anything: %+v", f)
	}
	if _, err := s.store.UpdateHolds(func([]Hold) (_, del []Hold) { return nil, []Hold{h} }); err != nil {
		t.Fatal(err)
	}
	putHold(t, s, h)
	if f := function(t, health(t, s), "user.update"); f.Verdict != "unchanged" || len(f.Observed) != 1 || len(f.Holds) == 0 {
		t.Fatalf("want the observed record and what it holds together, got %+v", f)
	}
}

// A rewrite's seen_at is strictly later than the record it rewrites, even on
// a clock that has not moved (§12.5).
func TestARewrittenRecordIsSeenStrictlyLater(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	at := time.Date(2026, 12, 28, 9, 30, 0, 123456789, time.UTC)
	s.store.now = func() time.Time { return at }
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", SeenAt: at})
	armed(t, s, "sub-1", "rowA")
	m.divergeOn = map[string]any{"locked": false}
	postApply(t, s, strings.Replace(switchOff, "c1", "rowA", 1))
	if holds := storedHolds(t, s); len(holds) != 1 || !holds[0].SeenAt.After(at) {
		t.Fatalf("want seen_at after %v, got %+v", at, holds)
	}
}

// A change to the records is decided from them as they stand in its own
// transaction: a trial armed between the first read and the write is not
// disarmed by a spend that matched the trial it replaced.
func TestAChangeToTheRecordsReadsThemInItsOwnTransaction(t *testing.T) {
	s, _ := heldServer(t, unlockedCharlotte)
	armed(t, s, "sub-1", "rowA")
	raced := false
	s.spendTrials(caller{operation: "apply", subject: "sub-1"}, func(tr Trial) bool {
		if !raced {
			raced = true
			armed(t, s, "sub-1", "rowB")
		}
		return tr.CallID == "rowA"
	})
	if holds := storedHolds(t, s); len(holds) != 1 || holds[0].Trial == nil || holds[0].Trial.CallID != "rowB" {
		t.Fatalf("want rowB's trial kept, got %+v", holds)
	}
}

// A narrowed record's trial that mismatches twice again answers as the
// record says: for that account only.
func TestANarrowedTrialStopsAgainForThatAccountOnly(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Narrowed: true})
	armed(t, s, "sub-1", "rowA")
	m.divergeOn = map[string]any{"locked": false}
	out := decodeOutcome(t, postApply(t, s, strings.Replace(switchOff, "c1", "rowA", 1)))
	if out.Effect != EffectBlocked || !strings.Contains(out.Consequence, "user.update for charlotte only") {
		t.Fatalf("want blocked for charlotte only, got %+v", out)
	}
	if holds := storedHolds(t, s); len(holds) != 1 || !holds[0].Narrowed {
		t.Fatalf("want the record still narrowed, got %+v", holds)
	}
}

// Records that cannot be read stop a write as the store's failure, not the
// NAS's, and the log says it was not sent: a record that does not decode, and
// a store that fails under it (Store.Holds wraps only the first).
func TestAWriteWhoseRecordsCannotBeReadIsAStoreFailure(t *testing.T) {
	for name, break_ := range map[string]func(*server, *mutatingRPC){
		"a record that does not decode": func(s *server, _ *mutatingRPC) { corrupt(t, s, bucketHolds, "user.update") },
		// After the account's read, so only the write's own records read fails.
		"the store closed": func(s *server, m *mutatingRPC) {
			m.after = map[string]func(){"user.query": func() { s.store.db.Close() }}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, m := boundServer(t, unlockedCharlotte)
			break_(s, m)
			rr := postOperation(t, s, "password.set", `{"call_id":"p1","subject":"sub-1","params":{"password":"`+theSecret+`"}}`)
			if rr.Code != http.StatusInternalServerError || problemCode(t, rr) != CodeStoreUnreadable || len(m.updates) != 0 {
				t.Fatalf("want 500 STORE_UNREADABLE and nothing sent, got %d %s", rr.Code, rr.Body.String())
			}
			for _, r := range records(t, s) {
				if r.Write == "user.update" && r.Outcome != outcomeIntent && r.Outcome != outcomeNotSent {
					t.Fatalf("want the write logged not_sent, got %+v", r)
				}
			}
		})
	}
}

// A create needs user.update for its second try: while user.update's own
// record stands, a create answers held, naming it, and sends nothing.
func TestACreateWaitsOnUserUpdatesOwnRecord(t *testing.T) {
	s, m := heldServer(t, unlockedCharlotte)
	rr := postApply(t, s, `{"call_id":"c9","subject":"sub-9","email":"becky@example.org","desired":{"enabled":true}}`)
	versionUnsupportedNamingVerdict(t, rr, "user.update", "unchanged")
	if m.groupCreates != 0 || len(m.creates) != 0 {
		t.Fatalf("want nothing sent, got %d group creates, %d creates", m.groupCreates, len(m.creates))
	}
}

// A narrowed record, armed, stops only its own account: another account's
// removal goes out.
func TestAnotherAccountsRemovalGoesOutWhileANarrowedRecordIsArmed(t *testing.T) {
	s, m := boundServer(t, twoAccounts, charlotteAndBecky...)
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Narrowed: true})
	armed(t, s, "sub-1", "rowA")
	if rr := applyAs(t, s, "b1", "sub-2", "becky@example.org", `{"enabled":false}`); rr.Code != http.StatusOK || len(m.updates) != 1 {
		t.Fatalf("want becky's removal sent, got %d %s", rr.Code, rr.Body.String())
	}
}

// A live health answer with a record holds to health.json, the record listed
// on its function.
func TestALiveHealthWithARecordHoldsToTheSchema(t *testing.T) {
	s, _ := heldServer(t, unlockedCharlotte)
	f := function(t, health(t, s), "user.update") // health asserts health.json
	if len(f.Observed) != 1 || f.Observed[0].SeenAt.IsZero() {
		t.Fatalf("want one record with its seen_at, got %+v", f)
	}
}

// The gate judges a stopped function for its armed trial only while its
// schema is unchanged: a changed schema holds the trial too, nothing sent.
func TestAnArmedTrialThroughAChangedFunctionIsHeld(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	schemaChanged(t, s, "user.update")
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1", Trial: &Trial{CallID: "rowA", Subject: "sub-1"}})
	rr := applyAs(t, s, "rowA", "sub-1", "charlotte@example.org", `{"enabled":false}`)
	versionUnsupportedNamingVerdict(t, rr, "user.update", "changed")
	// Held at the gate, before any intent: not only by the send's backstop.
	if len(m.updates) != 0 || userUpdatesUnder(t, s, "rowA") != 0 {
		t.Fatalf("a trial through a changed function got past the gate: %v", m.updates)
	}
}

// A hold for both reasons names every function once, keeps the schema's
// verdict, and says both in the copy guide's order (design §9).
func TestAHoldForBothReasonsSaysBoth(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	schemaChanged(t, s, "user.create")
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1"})
	rr := postApply(t, s, `{"call_id":"c9","subject":"sub-9","email":"becky@example.org","desired":{"enabled":true}}`)
	assertSchema(t, "error.json", rr.Body.Bytes(), "the refusal")
	var body struct {
		Detail  string
		Details struct {
			Functions []string
			Verdict   string
		}
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := "TrueNAS 25.04.2 changed user.create, and the add-on stopped user.update after a change didn't take. " +
		"Nothing was sent. Check the account in TrueNAS, update the add-on, then press Try again on the system's page."
	if rr.Code != 503 || body.Detail != want || !slices.Equal(body.Details.Functions, []string{"user.create", "user.update"}) || body.Details.Verdict != "changed" {
		t.Fatalf("want 503 naming both, verdict changed, %q; got %d %s", want, rr.Code, rr.Body.String())
	}
	if len(m.creates) != 0 {
		t.Fatalf("want nothing sent, got %d creates", len(m.creates))
	}
}

// Health: a stopped function's schema verdict stays unchanged and the state
// with it; a function changed and stopped is changed, and the note's update
// part names it.
func TestHealthReadsStoppedApartFromChanged(t *testing.T) {
	s, _ := heldServer(t, unlockedCharlotte)
	if v := health(t, s); v.State != "unchanged" || strings.Contains(v.Note, "Update the add-on") {
		t.Fatalf("want a stopped function to leave the state unchanged and the note on Try again, got %s %q", v.State, v.Note)
	}
	s, _ = boundServer(t, unlockedCharlotte)
	schemaChanged(t, s, "user.update")
	putHold(t, s, Hold{Function: "user.update", Subject: "sub-1"})
	v := health(t, s)
	if f := function(t, v, "user.update"); v.State != "changed" || f.Verdict != "changed" || len(f.Observed) != 1 ||
		!strings.Contains(v.Note, "user.update (changed)") || !strings.HasSuffix(v.Note, "press Try again on the system's page.") {
		t.Fatalf("want changed, the update part naming user.update, then Try again; got %s %+v %q", v.State, f, v.Note)
	}
}

// seen_at is the store's clock as it was, to the nanosecond.
func TestARecordIsSeenAtTheStoresClock(t *testing.T) {
	s, m := boundServer(t, unlockedCharlotte)
	at := time.Date(2026, 12, 28, 9, 30, 0, 5*int(time.Millisecond), time.UTC)
	s.store.now = func() time.Time { return at }
	m.divergeOn = map[string]any{"locked": false}
	postApply(t, s, switchOff)
	if f := function(t, health(t, s), "user.update"); len(f.Observed) != 1 || !f.Observed[0].SeenAt.Equal(at) {
		t.Fatalf("want seen_at %v, got %+v", at, f.Observed)
	}
}

// A second mismatch whose record cannot be stored fails the apply (500
// APPLY_FAILED), never blocked on a record that is not there, in the owner's
// one sentence whatever the cause: the change went out twice, so neither "did
// not send it" nor the store's words are true. The cause stays in the log.
func TestASecondMismatchThatCannotBeStoredFailsTheApply(t *testing.T) {
	const want = "TrueNAS accepted this change twice and didn't make it. The add-on couldn't record that, so it didn't stop the function. " +
		"Check the add-on's log, then the account in TrueNAS."
	for name, break_ := range map[string]func(*server){
		"records unreadable": func(s *server) { corrupt(t, s, bucketHolds, "user.update") },
		"store closed":       func(s *server) { s.store.db.Close() },
		"log refused":        func(s *server) { s.log.sync = func() error { return errors.New("disk gone") } },
	} {
		t.Run(name, func(t *testing.T) {
			s, m := boundServer(t, unlockedCharlotte)
			m.divergeOn = map[string]any{"locked": false}
			// The second read-back's: the resend was sent and read back.
			m.after = map[string]func(){"group.query": func() {
				if len(m.updates) == 2 {
					break_(s)
				}
			}}
			rr := postApply(t, s, switchOff)
			var p struct{ Code, Detail string }
			if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			if rr.Code != http.StatusInternalServerError || p.Code != CodeApplyFailed || p.Detail != want {
				t.Fatalf("want 500 %s %q, got %d %s", CodeApplyFailed, want, rr.Code, rr.Body.String())
			}
		})
	}
}

// schemaChanged connects s and checks method's schema as changed (edited), so
// no reconnect starts the check over from the fake's unchanged capture.
func schemaChanged(t *testing.T, s *server, method string) {
	t.Helper()
	connect(t, s.nas)
	s.nas.mu.Lock()
	defer s.nas.mu.Unlock()
	s.nas.methods = edited(t, method, false)
	s.nas.report = compat.Check(baselines, deps, s.nas.methods, s.nas.observed)
}

// probedAt probes s on a clock at *at, so its checked_at is that moment, and
// answers it.
func probedAt(t *testing.T, s *server, at *time.Time) time.Time {
	t.Helper()
	s.nas.now = func() time.Time { return *at }
	s.nas.drop()
	if err := s.nas.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := *health(t, s).CheckedAt
	if !before.Equal(at.UTC()) {
		t.Fatalf("want checked_at %v after the probe, got %v", *at, before)
	}
	return before
}
