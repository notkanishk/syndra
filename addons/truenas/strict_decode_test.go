package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// Slice 9e (design-version-check §5): every reply is decoded strictly
// (compat.Require), so a key the add-on relies on that TrueNAS stopped sending
// fails the read instead of becoming a zero, and is answered as the add-on
// being behind its app, never as TrueNAS being down.

// charlotte is one user.query row with every key nasUser reads; renamed swaps
// one key for another name, as a TrueNAS release that renamed it would.
func charlotte(renamed string) string {
	row := `{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],` +
		`"password_disabled":false,"builtin":false,"home":"/var/empty","roles":[],"sudo_commands":[],"sudo_commands_nopasswd":[]}`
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
		if !strings.Contains(rr.Body.String(), "so nothing was sent") {
			t.Errorf("a write held before it went out does not say so: %s", rr.Body.String())
		}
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
// behind its app, a write's is errAnswerUnusable and no longer the unexpected
// reply, because the write went out (sendWrite). A write answered null is the
// same, through errNoAnswer.
func TestOnlyAReadsReplyIsHeldForItsForm(t *testing.T) {
	n := recordedNAS(`{"jsonrpc":"2.0","id":1,"result":"x"}`)
	var rows []uidRow
	if err := n.call(t.Context(), "user.query", []any{}, &rows); !errors.As(err, new(*unexpectedReply)) {
		t.Errorf("a read: %v, want an unexpected reply", err)
	}
	if err := n.sendWrite(t.Context(), "user.create", []any{}, &rows); !errors.Is(err, errAnswerUnusable) || errors.As(err, new(*unexpectedReply)) {
		t.Errorf("a write answered in an unknown form: %v, want errAnswerUnusable and no unexpected reply", err)
	}
	var id apiID
	n = recordedNAS(`{"jsonrpc":"2.0","id":1,"result":null}`)
	if err := n.sendWrite(t.Context(), "group.create", []any{}, &id); !errors.Is(err, errAnswerUnusable) || errors.As(err, new(*unexpectedReply)) {
		t.Errorf("a write answered null: %v, want errAnswerUnusable", err)
	}
}

// A write whose envelope cannot be read went out all the same: it may have
// landed (createMayHaveLanded), with or without a result wanted.
func TestAWritesUnreadableEnvelopeMayHaveLanded(t *testing.T) {
	n := recordedNAS(`[]`)
	var id apiID
	if err := n.sendWrite(t.Context(), "group.create", []any{}, &id); !errors.Is(err, errAnswerUnusable) {
		t.Errorf("a write with a result wanted: %v, want errAnswerUnusable", err)
	}
	if err := n.sendWrite(t.Context(), "user.update", []any{}, nil); !errors.Is(err, errAnswerUnusable) {
		t.Errorf("a write with none wanted: %v, want errAnswerUnusable", err)
	}
}

// A refusal with a readable code and message is a refusal, whatever form its
// data takes: never an unreadable answer, so never "may have landed".
func TestARefusalWithOddDataIsStillARefusal(t *testing.T) {
	for _, data := range []string{`{"extra":{"a":1}}`, `"text"`, `{"errname":7}`} {
		n := recordedNAS(`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"no","data":` + data + `}}`)
		var id apiID
		if err := n.sendWrite(t.Context(), "group.create", []any{}, &id); !errors.Is(err, ErrTargetRefused) || errors.Is(err, errAnswerUnusable) {
			t.Errorf("data %s: %v, want a refusal", data, err)
		}
	}
	n := recordedNAS(`[]`)
	if err := n.sendWrite(t.Context(), "user.update", []any{}, nil); err == nil || strings.Contains(err.Error(), errNoAnswer.Error()) {
		t.Errorf("an unreadable envelope: %v, want its own wording", err)
	}
}

// createWithHome is an apply that creates charlotte with a home folder, on a
// NAS whose filesystem.stat answers in a form the add-on does not know.
func createWithHome(t *testing.T) (*server, *mutatingRPC) {
	t.Helper()
	s, m := applyServer(t, `[]`)
	m.folders = []string{homePlace}
	m.fakeRPC.answers = map[string]string{"filesystem.stat": `{"uid":"3001"}`}
	if err := s.store.PutSetting(settingHomeRoot, Setting{Value: homePlace}); err != nil {
		t.Fatal(err)
	}
	keepCopy(s, "reach", reachRead{shareRead: shareRead{
		places:  []aclPlace{{path: homePlace, share: "main", folder: "home_dir"}},
		homeMap: homeMap{mounts: datasetMap{at: map[string]string{homePlace: "pool/main/home_dir"}}},
	}}, time.Now())
	return s, m
}

const createHomeBody = `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"group":["lab_makers"],"home":["true"]}}`

// nullCreate is a NAS whose group.create lands and answers null.
type nullCreate struct{ *mutatingRPC }

func (n nullCreate) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	raw, err := n.mutatingRPC.Call(method, timeout, params)
	if method == "group.create" && err == nil {
		return envelope(`null`), nil
	}
	return raw, err
}

// A group.create that went out and answered something unusable may have
// made the very group the next read adopts: a later read that fails its
// decode is then after a write, never "nothing was sent".
func TestACreateWhoseGroupAnswerIsUnusableNeverAnswersNothingSent(t *testing.T) {
	s, m := createWithHome(t)
	s.nas = newNAS(func() (rpc, error) { return nullCreate{m}, nil })
	s.nas.version = "25.04.2"
	checked(s.nas)
	s.nas.selfName, s.nas.selfUID = "syndra", 3001
	rr := postApply(t, s, createHomeBody)
	if m.groupCreates != 1 || !slices.Contains(m.fakeRPC.calls, "filesystem.stat") {
		t.Fatalf("the group was not made and adopted: calls %v", m.fakeRPC.calls)
	}
	if rr.Code < 500 || problemCode(t, rr) == CodeTargetVersionUnsupported || problemCode(t, rr) == CodeTargetUnreachable {
		t.Fatalf("want a may-have-acted failure, got %d %s", rr.Code, rr.Body.String())
	}
	if m.groupDeletes != 0 {
		t.Error("an adopted group was deleted")
	}
}

// A group.create that was never sent wrote nothing: the adopted group is an
// earlier attempt's, and the same unusable read is the code, never acted's
// or "unreachable".
func TestACreateWhoseGroupWasNeverSentAnswersTheCode(t *testing.T) {
	s, m := createWithHome(t)
	m.editGroups(func(rows []map[string]any) []map[string]any {
		return append(rows, map[string]any{"id": 93, "gid": 250000, "group": "charlotte", "builtin": false, "users": []any{}})
	})
	failDial := false
	s.nas = newNAS(func() (rpc, error) {
		if failDial {
			failDial = false
			return nil, errors.New("dial tcp: connection refused")
		}
		return m, nil
	})
	s.nas.version = "25.04.2"
	checked(s.nas)
	s.nas.selfName, s.nas.selfUID = "syndra", 3001
	s.nas.floor = 0
	// After the read of the highest gid, the session goes, and the dial the
	// group.create needs fails: it is never sent.
	m.after = map[string]func(){"group.query": func() {
		if strings.Contains(fmt.Sprint(m.fakeRPC.params[len(m.fakeRPC.params)-1]), "-gid") {
			s.nas.drop()
			failDial = true
		}
	}}
	rr := postApply(t, s, createHomeBody)
	if m.groupCreates != 0 || !slices.Contains(m.fakeRPC.calls, "filesystem.stat") {
		t.Fatalf("want group.create unsent and the orphan adopted: calls %v %s", m.fakeRPC.calls, rr.Body.String())
	}
	versionUnsupported(t, rr, "filesystem.stat", "/uid", "unchanged")
}

// A bare null is no answer (§5): TARGET_UNREADABLE's plain failure, never
// an empty list and never the add-on being behind.
func TestABareNullReplyIsNoAnswer(t *testing.T) {
	n := recordedNAS(`{"jsonrpc":"2.0","id":1,"result":null}`)
	var rows []uidRow
	err := n.call(t.Context(), "user.query", []any{}, &rows)
	if err == nil || errors.As(err, new(*unexpectedReply)) {
		t.Errorf("a bare null: %v, want a plain failure", err)
	}
}

// A plain read is not a write: its TARGET_VERSION_UNSUPPORTED never says
// "so nothing was sent".
func TestAReadsVersionUnsupportedSaysNothingOfSending(t *testing.T) {
	s := testServer(t, &fakeRPC{users: charlotte("username"), groups: wholeGroups, verbatim: true})
	rr := httptest.NewRecorder()
	s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, "/subjects", nil), nil)
	if strings.Contains(rr.Body.String(), "nothing was sent") {
		t.Errorf("a read said it sent nothing: %s", rr.Body.String())
	}
}

// The home-root setting sends nothing to the NAS: a check read in an unknown
// form never says "so nothing was sent", and the setting is not saved.
func TestAHomeRootCheckReadInAnUnknownFormSaysNothingOfSending(t *testing.T) {
	f := reachFake()
	f.answers["pool.dataset.query"] = `[{"name":"tank/main","mountpoint":5}]`
	s := testServer(t, f)
	rr := putHomeRootKeyed(t, s, "/mnt/tank/main/home_dir", "op-row-1")
	versionUnsupported(t, rr, "pool.dataset.query", "/0/mountpoint", "unchanged")
	if strings.Contains(rr.Body.String(), "nothing was sent") {
		t.Errorf("the setting said it sent nothing: %s", rr.Body.String())
	}
	if root, _ := s.homeRoot(); root != "" {
		t.Errorf("the setting was saved: %q", root)
	}
}

// A record id is a number or a string, or null (unknown, known()); anything
// else is not an id, and handed back to the NAS would be written as one.
func TestAnAPIIDIsANumberAStringOrNull(t *testing.T) {
	if err := new(apiID).UnmarshalJSON(nil); err == nil {
		t.Error("nothing was taken as an id")
	}
	for _, in := range []string{`{}`, `[]`, `true`, `false`} {
		if err := json.Unmarshal([]byte(in), new(apiID)); err == nil {
			t.Errorf("%s was taken as an id", in)
		}
	}
	for _, in := range []string{`17`, `-1`, `"4"`, `null`} {
		if err := json.Unmarshal([]byte(in), new(apiID)); err != nil {
			t.Errorf("%s was refused: %v", in, err)
		}
	}
}

// badUserCreate is a NAS whose user.create lands and answers something that
// is no record.
type badUserCreate struct{ *mutatingRPC }

func (n badUserCreate) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	raw, err := n.mutatingRPC.Call(method, timeout, params)
	if method == "user.create" && err == nil {
		return envelope(`true`), nil
	}
	return raw, err
}

// An adopted orphan group is no write of this attempt, so the user.create is
// its first: answered with something that is no record, it went out and may
// have landed, never the code and never "nothing was sent".
func TestAUserCreateAnsweredWithANonIDMayHaveLanded(t *testing.T) {
	s, m := applyServer(t, `[]`)
	m.refuseGroupCreate = true
	m.fakeRPC.groups = `[{"id":93,"gid":250000,"group":"charlotte","builtin":false,"users":[]}]`
	s.nas = newNAS(func() (rpc, error) { return badUserCreate{m}, nil })
	s.nas.version = "25.04.2"
	checked(s.nas)
	s.nas.selfName, s.nas.selfUID = "syndra", 3001
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":true}}`)
	if len(m.creates) != 1 {
		t.Fatalf("want exactly one user.create, got %d: calls %v", len(m.creates), m.fakeRPC.calls)
	}
	if rr.Code < 500 || problemCode(t, rr) == CodeTargetVersionUnsupported || strings.Contains(rr.Body.String(), "nothing was sent") {
		t.Fatalf("want a may-have-landed failure, got %d %s", rr.Code, rr.Body.String())
	}
}
