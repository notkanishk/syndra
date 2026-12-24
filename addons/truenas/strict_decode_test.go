package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Slice 9e (design-version-check §5): every reply is decoded strictly
// (compat.Require), so a key the add-on relies on that TrueNAS stopped sending
// fails the read instead of becoming a zero, and is answered as the add-on
// being behind its app, never as TrueNAS being down.

// charlotte is one user.query row with every key nasUser reads; renamed swaps
// one key for another name, as a TrueNAS release that renamed it would.
func charlotte(renamed string) string {
	row := `{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],` +
		`"password_disabled":false,"builtin":false,"home":"/var/empty"}`
	if renamed != "" {
		row = strings.Replace(row, `"`+renamed+`":`, `"`+renamed+`_renamed":`, 1)
	}
	return "[" + row + "]"
}

// wholeGroups is fixtureGroups with every key groupMembers reads.
const wholeGroups = `[{"id":41,"gid":545,"group":"builtin_users","builtin":true,"users":[]},` +
	`{"id":42,"gid":900,"group":"lab_makers","builtin":false,"users":[]}]`

// versionUnsupported asserts rr is 503 TARGET_VERSION_UNSUPPORTED, valid
// against error.json, whose details name the function, the field and the
// verdict.
func versionUnsupported(t *testing.T, rr *httptest.ResponseRecorder, function, field, verdict string) {
	t.Helper()
	if rr.Code != http.StatusServiceUnavailable || problemCode(t, rr) != CodeTargetVersionUnsupported {
		t.Fatalf("want 503 %s, got %d (%s)", CodeTargetVersionUnsupported, rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After: the code is retry_after")
	}
	assertSchema(t, "error.json", rr.Body.Bytes(), "the reply")
	var body struct {
		Details struct {
			Functions []string `json:"functions"`
			Field     string   `json:"field"`
			Verdict   string   `json:"verdict"`
		} `json:"details"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if d := body.Details; !slices.Equal(d.Functions, []string{function}) || d.Field != field || d.Verdict != verdict {
		t.Errorf("details %+v, want functions [%s], field %s, verdict %s", d, function, field, verdict)
	}
}

// Today json.Unmarshal reads the missing key as "": an account with no name.
func TestAReplyWithAReliedOnKeyRenamedFailsTheReadAsVersionUnsupported(t *testing.T) {
	s := testServer(t, &fakeRPC{users: charlotte("username"), groups: wholeGroups, verbatim: true})
	rr := httptest.NewRecorder()
	s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, "/subjects", nil), nil)
	// 25.04 is a tested release (testServer), so the verdict is unchanged:
	// the schema did not move, the reply did.
	versionUnsupported(t, rr, "user.query", "/0/username", "unchanged")
}

// A write's own reads come first; one that fails its decode leaves nothing
// sent, so the write waits for the add-on update without spending an attempt.
func TestAWriteWhosePreReadFailsItsDecodeSendsNothing(t *testing.T) {
	t.Run("apply", func(t *testing.T) {
		s, m := applyServer(t, charlotte("locked"))
		m.fakeRPC.groups, m.fakeRPC.verbatim = wholeGroups, true
		if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
			t.Fatal(err)
		}
		rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu",
			"desired":{"group":["lab_makers"],"enabled":false}}`)
		versionUnsupported(t, rr, "user.query", "/0/locked", "unchanged")
		if len(m.updates)+len(m.creates)+m.groupCreates > 0 {
			t.Errorf("a write was sent: %v", m.fakeRPC.calls)
		}
	})
	t.Run("password.set", func(t *testing.T) {
		s, m := applyServer(t, charlotte("locked"))
		m.fakeRPC.groups, m.fakeRPC.verbatim = wholeGroups, true
		if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
			t.Fatal(err)
		}
		rr := postOperation(t, s, "password.set",
			`{"call_id":"c1","subject":"sub-1","actor":"sub-1","params":{"password":"`+theSecret+`"}}`)
		// Never "the account is not on the target": it is, in a form the
		// add-on does not know.
		versionUnsupported(t, rr, "user.query", "/0/locked", "unchanged")
		if len(m.updates) > 0 {
			t.Errorf("a write was sent: %v", m.fakeRPC.calls)
		}
	})
}

// After the write, the same failure is the read-back's: the write happened,
// so the apply answers applied and Unverified, never the code (which says
// nothing was sent, and would have it sent again).
func TestAReadBackThatFailsItsDecodeIsAppliedAndUnverified(t *testing.T) {
	s, m := applyServer(t, charlotte(""))
	m.fakeRPC.groups, m.fakeRPC.verbatim = wholeGroups, true
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}
	m.after = map[string]func(){"user.update": func() { m.fakeRPC.users = charlotte("locked") }}
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu",
		"desired":{"group":["lab_makers"],"enabled":false}}`)
	if rr.Code == http.StatusServiceUnavailable {
		t.Fatalf("a read-back after a write must never answer as nothing sent: %s", rr.Body.String())
	}
	if out := decodeOutcome(t, rr); out.Effect != EffectApplied || !out.Unverified {
		t.Fatalf("want applied and unverified: %s", rr.Body.String())
	}
	if len(m.updates) != 1 {
		t.Errorf("want exactly one write, got %d", len(m.updates))
	}
}

// A create's read-back is the same: the account was made, so a failure
// after it is acted's (may have acted), never the code.
func TestACreatesReadBackThatFailsItsDecodeIsNeverTheCode(t *testing.T) {
	s, m := applyServer(t, `[]`)
	m.fakeRPC.groups, m.fakeRPC.verbatim = wholeGroups, true
	m.after = map[string]func(){"user.create": func() { m.fakeRPC.users = charlotte("locked") }}
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu",
		"desired":{"group":["lab_makers"],"enabled":true}}`)
	if rr.Code < 500 || problemCode(t, rr) == CodeTargetVersionUnsupported {
		t.Fatalf("want a may-have-acted failure, never the code: %d %s", rr.Code, rr.Body.String())
	}
	if len(m.creates) != 1 {
		t.Errorf("want exactly one create, got %d", len(m.creates))
	}
}

// The health sources take the same strict decode (decodeAnswer): a pool row
// without its status is that source unread, never a pool reported with none.
func TestAHealthSourceMissingAReliedOnKeyIsDegraded(t *testing.T) {
	s, m := opServer(t)
	m.fakeRPC.verbatim = true
	m.fakeRPC.health = map[string]string{
		"system.info": `{"hostname":"titan","version":"25.04.2","uptime_seconds":1}`,
		"pool.query":  `[{"name":"tank","healthy":true,"warning":false,"free":1,"allocated":1,"size":2}]`,
	}
	rr := postOperation(t, s, "health.get", `{"call_id":"c1","subject":"-"}`)
	var out struct {
		Result *TargetHealth `json:"result"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out.Result == nil {
		t.Fatalf("%v: %s", err, rr.Body.String())
	}
	if out.Result.Pools != nil || !slices.Contains(out.Result.Degraded, "pools") {
		t.Errorf("a pool row without its status: pools %v, degraded %v", out.Result.Pools, out.Result.Degraded)
	}
}

// The same reply form, read and written: a read's is held as the add-on being
// behind its app, a write's is a plain failure, because the write went out
// (sendWrite).
func TestOnlyAReadsReplyIsHeldForItsForm(t *testing.T) {
	n := recordedNAS(`{"jsonrpc":"2.0","id":1,"result":[{}]}`)
	var rows []uidRow
	if err := n.call(t.Context(), "user.query", []any{}, &rows); !errors.As(err, new(*unexpectedReply)) {
		t.Errorf("a read: %v, want an unexpected reply", err)
	}
	var id apiID
	n = recordedNAS(`{"jsonrpc":"2.0","id":1,"result":null}`)
	if err := n.sendWrite(t.Context(), "group.create", []any{}, &id); err == nil || errors.As(err, new(*unexpectedReply)) {
		t.Errorf("a write: %v, want a plain failure", err)
	}
}
