package main

import (
	"encoding/json"
	"errors"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"syndra/addons/truenas/compat"
)

// 6.13–6.24 — the one-shot operations.
//
// Most of what is asserted here is a NEGATIVE: the value a member submitted
// must not appear in a store, a snapshot, a log line, a response, or an error.
// Those are the paths a secret escapes through in practice, and each of them is
// code somebody adds later for debugging.

const theSecret = "correct-horse-battery-staple"

func opServer(t *testing.T) (*server, *mutatingRPC) {
	t.Helper()
	s, m := applyServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42]}]`)
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}
	// Known, because a purge refuses while the add-on does not know its own
	// account.
	s.nas.selfName, s.nas.selfUID = "syndra", 3001
	return s, m
}

func postOperation(t *testing.T, s *server, name, body string) *httptest.ResponseRecorder {
	t.Helper()
	body = withContractVersion(t, body)
	rr := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/operations/"+name, strings.NewReader(body))
	r.SetPathValue("name", name)
	s.handleOperation(rr, r, []byte(body))
	return rr
}

// withContractVersion fills in the field every real caller sends.
//
// Every body-carrying route refuses a request that does not declare the wire
// version, absent included — an omitted field reads as version 0, which is
// exactly what a caller from before the field existed looks like. A test about
// anything else should not have to restate it, and a test about the version
// itself supplies its own and this leaves it alone.
// recordedEntry is the store's whole entry for a call id, as bytes, whatever
// its kind or identity: what a secret would have to be absent from.
func recordedEntry(t *testing.T, store *Store, callID string) []byte {
	t.Helper()
	var raw []byte
	if err := store.db.View(func(tx *bolt.Tx) error {
		raw = append([]byte(nil), tx.Bucket(bucketIdempotency).Get([]byte(callID))...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func withContractVersion(t *testing.T, body string) string {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal([]byte(body), &fields); err != nil {
		// A body this test means to be malformed. Handed through untouched, or
		// the assertion would be about a document the test did not write.
		return body
	}
	if _, present := fields["contract_version"]; present {
		return body
	}
	fields["contract_version"] = ContractVersion
	out, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("re-encode body: %v", err)
	}
	return string(out)
}

// 6.13/6.14 — the plaintext reaches the target and appears nowhere durable.
func TestASubmittedCredentialReachesTheTargetAndIsKeptNowhere(t *testing.T) {
	s, m := opServer(t)
	logDir := filepath.Dir(mutationLogPath(t, s))

	rr := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","actor":"sub-1","params":{"password":"`+theSecret+`"}}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}

	// It reached the target — a test that only checked the negatives would pass
	// for an operation that did nothing at all.
	if len(m.updates) != 1 || m.updates[0]["password"] != theSecret {
		t.Fatalf("the credential must reach the target: %v", m.updates)
	}
	// `user.update`, never `user.set_password`: the latter needs FULL_ADMIN
	// when the target is another user, which this add-on's identity is not.
	for _, method := range m.fakeRPC.calls {
		if method == "user.set_password" {
			t.Error("must use user.update({password}), which needs only ACCOUNT_WRITE")
		}
	}

	// And nowhere else. Each of these is a path a secret escapes through in
	// practice.
	if strings.Contains(rr.Body.String(), theSecret) {
		t.Error("the response carries the credential")
	}
	scanTreeForSecret(t, logDir, theSecret)
	snap, _, _ := s.store.GetSnapshot()
	encoded, _ := json.Marshal(snap)
	if strings.Contains(string(encoded), theSecret) {
		t.Error("the snapshot carries the credential")
	}
	cached := recordedEntry(t, s.store, "c1")
	if cached == nil {
		t.Fatal("the outcome must be recorded for replay")
	}
	if strings.Contains(string(cached), theSecret) {
		t.Error("the idempotency entry carries the credential")
	}

	// The mutation log records that a password was set.
	data, err := os.ReadFile(mutationLogPath(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"operation":"password.set"`) {
		t.Error("the log must record the event even though it records no value")
	}
}

// A failure is where an echoed payload lands. The target's response body must
// not become this add-on's error text.
func TestAFailedCredentialChangeDoesNotEchoTheTarget(t *testing.T) {
	s, m := opServer(t)
	m.fakeRPC.err = errors.New("update failed for password=" + theSecret)

	rr := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","params":{"password":"`+theSecret+`"}}`)
	if rr.Code == http.StatusOK {
		t.Fatal("a refused change must not report success")
	}
	if strings.Contains(rr.Body.String(), theSecret) {
		t.Fatalf("the failure echoed the credential: %s", rr.Body.String())
	}
}

// The refusal names the parameter and says nothing about the value — not even
// about its shape. "Must be at least 8 characters" is a fact about a password
// somebody submitted, and an error string is logged, returned, and traced.
func TestAMissingSecretIsRefusedWithoutDescribingIt(t *testing.T) {
	s, m := opServer(t)

	rr := postOperation(t, s, "password.set", `{"call_id":"c1","subject":"sub-1","params":{}}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "password is required") {
		t.Errorf("the refusal must name the parameter: %s", rr.Body.String())
	}
	if len(m.updates) != 0 {
		t.Error("nothing may be sent")
	}
}

// 6.15/6.16 — rotation persists, caches and logs no value, and records that a
// rotation occurred.
func TestRotationMintsAValueNobodyEverSees(t *testing.T) {
	s, m := opServer(t)

	rr := postOperation(t, s, "password.rotate", `{"call_id":"c1","subject":"sub-1","actor":"op_1"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(m.updates) != 1 {
		t.Fatalf("want one update, got %d", len(m.updates))
	}
	minted, ok := m.updates[0]["password"].(string)
	if !ok || len(minted) < 32 {
		t.Fatalf("a rotation must set a substantial value, got %q", minted)
	}

	// The whole point: it is applied and never handed back.
	if strings.Contains(rr.Body.String(), minted) {
		t.Fatal("the response carries the minted credential — rotation as a revocation depends on it not being handed out")
	}
	cached := recordedEntry(t, s.store, "c1")
	if strings.Contains(string(cached), minted) {
		t.Fatal("the idempotency entry carries the minted credential")
	}
	scanTreeForSecret(t, filepath.Dir(mutationLogPath(t, s)), minted)

	// It says a rotation happened, with the surface's copy about sessions.
	var out OperationResult
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Rotated {
		t.Error("the result must record that a rotation occurred")
	}
	if !strings.Contains(out.Detail, "reconnect") {
		t.Error("the copy must say sessions end on reconnect, not immediately — TrueNAS has no session-close method")
	}
}

// Two rotations mint two different values, or the "new" credential is the old
// one and the revocation revoked nothing.
func TestTwoRotationsMintDifferentCredentials(t *testing.T) {
	s, m := opServer(t)
	postOperation(t, s, "password.rotate", `{"call_id":"c1","subject":"sub-1"}`)
	postOperation(t, s, "password.rotate", `{"call_id":"c2","subject":"sub-1"}`)

	if len(m.updates) != 2 {
		t.Fatalf("want two rotations, got %d", len(m.updates))
	}
	if m.updates[0]["password"] == m.updates[1]["password"] {
		t.Fatal("a rotation that mints the same value revokes nothing")
	}
}

// 6.19/6.20 — purge runs on a credential injected for that call alone. The
// add-on's own session must never become delete-capable.
func TestPurgeUsesTheInjectedCredentialAndKeepsItNowhere(t *testing.T) {
	s, m := opServer(t)
	const elevated = "elevated-delete-key"

	var elevatedCalls []string
	var closed bool
	var usedKey string
	s.elevated = func(apiKey string) (rpc, error) {
		usedKey = apiKey
		return &recordingRPC{onCall: func(method string) { elevatedCalls = append(elevatedCalls, method) },
			onClose: func() { closed = true }}, nil
	}

	rr := postOperation(t, s, "account.purge",
		`{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"elevated_key":"`+elevated+`"}}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	if usedKey != elevated {
		t.Fatalf("the injected key must be the one used, got %q", usedKey)
	}
	if !slices.Equal(elevatedCalls, []string{"core.get_methods", "user.delete"}) {
		t.Fatalf("the elevated session must be used for its own check and the delete, nothing else: %v", elevatedCalls)
	}
	if !closed {
		t.Fatal("the elevated session must be closed: it must not outlive the call it was injected for")
	}

	// The add-on's own long-lived session must never carry a delete.
	for _, method := range m.fakeRPC.calls {
		if method == "user.delete" {
			t.Fatal("the shared session must never be delete-capable")
		}
	}

	// And the key is nowhere durable.
	if strings.Contains(rr.Body.String(), elevated) {
		t.Error("the response carries the elevated key")
	}
	cached := recordedEntry(t, s.store, "c1")
	if strings.Contains(string(cached), elevated) {
		t.Error("the idempotency entry carries the elevated key")
	}
	scanTreeForSecret(t, filepath.Dir(mutationLogPath(t, s)), elevated)
}

// Purge without the injected credential is refused, not attempted on the
// add-on's own key — which the target would refuse for want of privilege, but
// only after a delete had been asked for.
func TestPurgeWithoutTheInjectedCredentialIsRefusedBeforeAnyCall(t *testing.T) {
	s, m := opServer(t)
	var elevatedOpened bool
	s.elevated = func(string) (rpc, error) { elevatedOpened = true; return nil, errors.New("should not be called") }

	rr := postOperation(t, s, "account.purge", `{"call_id":"c1","subject":"sub-1","params":{}}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", rr.Code, rr.Body.String())
	}
	if elevatedOpened {
		t.Error("no session may be opened without the credential")
	}
	for _, method := range m.fakeRPC.calls {
		if method == "user.delete" {
			t.Fatal("nothing may be deleted")
		}
	}
}

// 6.21/6.22 — an empty result names the unaudited shares rather than implying
// no activity. SMB auditing is per share, so a quiet answer means either
// nothing happened or nobody was watching.
func TestAnEmptyActivityResultNamesWhatWasNotWatched(t *testing.T) {
	s, m := opServer(t)
	m.fakeRPC.audit = `[]`
	m.fakeRPC.shares = `[{"name":"lab","audit":{"enable":false}},{"name":"archive","audit":{"enable":true}}]`

	rr := postOperation(t, s, "activity.get", `{"call_id":"c1","subject":"sub-1"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	var out struct {
		Result *ActivityReport `json:"result"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Result == nil {
		t.Fatal("want an activity report")
	}
	if len(out.Result.Events) != 0 {
		t.Fatalf("the fixture has no events: %+v", out.Result.Events)
	}
	if len(out.Result.Uncovered) != 1 || out.Result.Uncovered[0] != "lab" {
		t.Fatalf("an empty result must name the shares that were not being watched: %v", out.Result.Uncovered)
	}
}

// recordedConnect is one successful SMB CONNECT in the shape audit.query
// answers (the keys in addons/contract/truenas_observed.json): the share is
// service_data.service, and event_data carries none.
const recordedConnect = `[{"audit_id":"6f1d2c3b-0001","message_timestamp":1700000000,"timestamp":{"$date":1700000000000},` +
	`"address":"192.0.2.17","username":"rey_mysterio","session":"4bd1","service":"SMB",` +
	`"service_data":{"vers":{"major":3,"minor":1},"service":"lab","session_id":"3105648213","tcon_id":"2901"},` +
	`"event":"CONNECT","success":true,"event_data":{"host":"192.0.2.17","unix_token":{"uid":3051,"gid":3051,"groups":[]},` +
	`"result":{"type":"NTSTATUS","value_parsed":"NT_STATUS_OK","value_raw":0},"vers":{"major":3,"minor":1}}}]`

// An event names the share it happened on, read where the NAS puts it, and
// only a known enabled share: on a [homes]-style share Samba's service is the
// member's username, which is never passed on as a resource.
func TestAnActivityEventNamesOnlyAKnownShare(t *testing.T) {
	for _, tc := range []struct{ name, service, shares, want string }{
		{"a known share", "lab", `[{"name":"lab","path":"/mnt/tank/lab","enabled":true}]`, "lab"},
		{"a username", "rey_mysterio", `[{"name":"lab","path":"/mnt/tank/lab","enabled":true}]`, ""},
		{"a disabled share", "lab", `[{"name":"lab","path":"/mnt/tank/lab","enabled":false}]`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := opServer(t)
			m.fakeRPC.audit = strings.Replace(recordedConnect, `"service":"lab"`, `"service":"`+tc.service+`"`, 1)
			m.fakeRPC.shares = tc.shares
			rr := postOperation(t, s, "activity.get", `{"call_id":"c1","subject":"sub-1"}`)
			var out struct {
				Result *ActivityReport `json:"result"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusOK || err != nil || out.Result == nil {
				t.Fatalf("%d %s", rr.Code, rr.Body)
			}
			if ev := out.Result.Events; len(ev) != 1 || ev[0].Resource != tc.want || ev[0].Detail != "NT_STATUS_OK" {
				t.Errorf("events %+v, want one with resource %q and NT_STATUS_OK", ev, tc.want)
			}
		})
	}
}

// 6.23/6.24 — health composes four sources and degrades per source rather than
// failing whole.
func TestHealthComposesFourSourcesAndDegradesPerSource(t *testing.T) {
	s, m := opServer(t)
	m.fakeRPC.health = map[string]string{
		"system.info":   `{"version":"25.04.2"}`,
		"pool.query":    `[{"name":"tank"}]`,
		"service.query": `[{"service":"cifs"}]`,
		// alert.list deliberately absent: one source failing must not take the
		// other three with it.
	}

	rr := postOperation(t, s, "health.get", `{"call_id":"c1","subject":"-"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	var out struct {
		Result *TargetHealth `json:"result"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Result == nil || out.Result.System == nil || out.Result.Pools == nil {
		t.Fatalf("the sources that answered must be present: %+v", out.Result)
	}
	if len(out.Result.Degraded) != 1 || out.Result.Degraded[0] != "alerts" {
		t.Fatalf("the source that failed must be named: %v", out.Result.Degraded)
	}
}

// All four failing is an unreachable target, not a health report with four
// holes in it.
func TestHealthWithNoSourceAnsweringIsAnOutageNotAReport(t *testing.T) {
	s, m := opServer(t)
	m.fakeRPC.health = map[string]string{}

	rr := postOperation(t, s, "health.get", `{"call_id":"c1","subject":"-"}`)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d (%s)", rr.Code, rr.Body.String())
	}
}

// An operation naming a subject with no account refuses rather than falling
// back to derivation — derivation names an account that may not exist, and
// setting a password on the wrong one is the whole hazard.
func TestAnOperationOnAnUnboundSubjectRefusesRatherThanGuessing(t *testing.T) {
	s, m := opServer(t)

	rr := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-unknown","params":{"password":"`+theSecret+`"}}`)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(m.updates) != 0 {
		t.Fatal("nothing may be sent")
	}
}

// Replay returns the recorded outcome and mutates nothing a second time.
func TestAReplayedOperationDoesNotMutateTwice(t *testing.T) {
	s, m := opServer(t)
	const body = `{"call_id":"c1","subject":"sub-1","params":{"password":"` + theSecret + `"}}`

	first := postOperation(t, s, "password.set", body)
	second := postOperation(t, s, "password.set", body)
	if len(m.updates) != 1 {
		t.Fatalf("a replay must not set the credential twice, got %d", len(m.updates))
	}
	if first.Body.String() != second.Body.String() {
		t.Errorf("a replay must return the original outcome:\n%s\n%s", first.Body.String(), second.Body.String())
	}
}

// A read is never gated by lifecycle state; a mutation always is.
func TestMaintenanceGatesMutationsAndNotReads(t *testing.T) {
	s, m := opServer(t)
	m.fakeRPC.audit = `[]`
	m.fakeRPC.shares = `[]`
	_ = s.life.Set(LifecycleReadOnly, "maintenance")

	mutation := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","params":{"password":"`+theSecret+`"}}`)
	if mutation.Code != http.StatusServiceUnavailable || mutation.Header().Get("Retry-After") == "" {
		t.Fatalf("a mutation must be refused as retryable, got %d", mutation.Code)
	}
	if len(m.updates) != 0 {
		t.Fatal("nothing may be sent")
	}

	read := postOperation(t, s, "activity.get", `{"call_id":"c2","subject":"sub-1"}`)
	if read.Code != http.StatusOK {
		t.Fatalf("a read must still be served during maintenance, got %d (%s)", read.Code, read.Body.String())
	}
}

// Unknown ids fail closed. The backend's policy is the authority on what
// exists; this is the second gate.
func TestAnUnknownOperationFailsClosed(t *testing.T) {
	s, _ := opServer(t)
	rr := postOperation(t, s, "account.exfiltrate", `{"call_id":"c1","subject":"sub-1"}`)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d (%s)", rr.Code, rr.Body.String())
	}
}

// recordingRPC is the elevated session: it records what it was asked and
// whether it was closed.
type recordingRPC struct {
	onCall  func(string)
	onClose func()
}

func (r *recordingRPC) Call(method string, _ int64, params any) (json.RawMessage, error) {
	r.onCall(method)
	if method == "core.get_methods" {
		return envelope(listing(elevatedListing(), params)), nil
	}
	return envelope(`null`), nil
}
func (r *recordingRPC) Close() error { r.onClose(); return nil }

func mutationLogPath(t *testing.T, s *server) string {
	t.Helper()
	return filepath.Join(s.log.dir, logFileName)
}

// scanTreeForSecret walks every file under dir and fails if the value appears
// in any of them. Broader than checking the one file this code writes: the
// point is that the value is nowhere on the volume, including in whatever a
// future path starts writing there.
func scanTreeForSecret(t *testing.T, dir, secret string) {
	t.Helper()
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		if strings.Contains(string(data), secret) {
			t.Errorf("%s contains the secret", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The target's own text never leaves the client wrapper, which is where the
// guarantee actually lives — the operation's own message above it is defence in
// depth over this, not the thing doing the work.
//
// TrueNAS builds its errors from the middleware's text, and a failed
// `user.update({password})` is a call whose parameters include the password.
// Classifying rather than wrapping is what stops that reaching a log line.
func TestTheClientWrapperNeverSurfacesTheTargetsOwnText(t *testing.T) {
	m := &mutatingRPC{fakeRPC: fakeRPC{err: errors.New("update failed for password=" + theSecret)}}
	n := newNAS(func() (rpc, error) { return m, nil })

	err := n.sendWrite(t.Context(), "user.update", []any{1, map[string]any{"password": theSecret}}, nil)
	if err == nil {
		t.Fatal("the failure must be reported")
	}
	if strings.Contains(err.Error(), theSecret) {
		t.Fatalf("the target's text reached the caller: %v", err)
	}
	// It must still be actionable: the method, and a classification the caller
	// can branch on.
	if !strings.Contains(err.Error(), "user.update") {
		t.Errorf("the error must name the method: %v", err)
	}
	if !errors.Is(err, ErrTargetRefused) && !errors.Is(err, ErrTargetUnreachable) && !errors.Is(err, ErrRateLimited) {
		t.Errorf("the error must carry a classification: %v", err)
	}
}

// The injected delete key is declared secret, or every redaction rule that
// covers a member's password steps around the far more dangerous value.
func TestEveryValueThatIsASecretIsDeclaredOne(t *testing.T) {
	byID := map[string]Operation{}
	for _, op := range operationSet(alwaysAvailable{}) {
		byID[op.ID] = op
	}
	for _, want := range []struct{ id, param string }{
		{"password.set", "password"},
		{"account.purge", "elevated_key"},
	} {
		op, ok := byID[want.id]
		if !ok {
			t.Fatalf("%s is not in the manifest", want.id)
		}
		var declared bool
		for _, p := range op.SecretParams {
			if p == want.param {
				declared = true
			}
		}
		if !declared {
			t.Errorf("%s must declare %q as a secret parameter: %v", want.id, want.param, op.SecretParams)
		}
	}
	// And the manifest names a confirmation on the one irreversible operation.
	if !byID["account.purge"].Confirm {
		t.Error("account.purge is the one irreversible operation and must require confirmation")
	}
}

// alwaysAvailable is a probe that answers yes, so the manifest's declarations
// can be read without a target.
type alwaysAvailable struct{}

func (alwaysAvailable) availability(string) (bool, string) { return true, "" }

// A purge takes the binding with it. Leaving it behind leaves this add-on
// claiming an account that no longer exists, and the next apply reads
// bound-but-absent as an out-of-band deletion — which re-creates under the
// recorded name. That path is right for an account somebody else deleted and
// exactly wrong for one we deleted on purpose.
func TestAPurgeDoesNotLeaveTheSubjectBoundToADeletedAccount(t *testing.T) {
	s, _ := opServer(t)
	s.elevated = func(string) (rpc, error) {
		return &recordingRPC{onCall: func(string) {}, onClose: func() {}}, nil
	}

	rr := postOperation(t, s, "account.purge",
		`{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"elevated_key":"k"}}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	if _, bound, err := s.store.GetBinding("sub-1"); err != nil || bound {
		t.Fatalf("the binding must be gone: bound=%t err=%v", bound, err)
	}
}

// A refusal from the target is a failure, not a success. The elevated call
// wanted no result, and reading a refusal only when a result is wanted is how
// a delete that never happened gets reported as done.
func TestAPurgeTheTargetRefusesIsNotReportedAsDone(t *testing.T) {
	s, _ := opServer(t)
	s.elevated = func(string) (rpc, error) {
		return &refusingRPC{}, nil
	}

	rr := postOperation(t, s, "account.purge",
		`{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"elevated_key":"k"}}`)
	if rr.Code == http.StatusOK {
		t.Fatalf("a refused deletion must not answer 200: %s", rr.Body.String())
	}
	if _, bound, _ := s.store.GetBinding("sub-1"); !bound {
		t.Fatal("the binding must survive a deletion that did not happen")
	}
}

type refusingRPC struct{}

func (refusingRPC) Call(string, int64, any) (json.RawMessage, error) {
	return errorEnvelope("[EPERM] user.delete: not permitted"), nil
}
func (refusingRPC) Close() error { return nil }

// One namespace so a reused call id is always caught, and a type tag so a
// cached result is never decoded as the wrong shape — which is an all-zero
// success, the worst answer available.
func TestACallIdReplayedAtAnotherEndpointIsRefused(t *testing.T) {
	s, _ := opServer(t)

	if rr := postOperation(t, s, "password.set",
		`{"call_id":"shared","subject":"sub-1","params":{"password":"`+theSecret+`"}}`); rr.Code != http.StatusOK {
		t.Fatalf("setup: %s", rr.Body.String())
	}
	rr := postOperation(t, s, "password.rotate", `{"call_id":"shared","subject":"sub-1"}`)
	if rr.Code != http.StatusUnprocessableEntity || problemCode(t, rr) != CodeCallIDReused {
		t.Fatalf("want 422 CALL_ID_REUSED (contract 2: a call id reused for a different request), got %d (%s)", rr.Code, rr.Body.String())
	}
}

// The log promises who did what to whom. Recording the subject as their own
// actor answers "who" with "whom".
func TestTheRecordedActorIsTheOneWhoAsked(t *testing.T) {
	s, _ := opServer(t)
	postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","actor":"op_7","params":{"password":"`+theSecret+`"}}`)

	raw, err := os.ReadFile(mutationLogPath(t, s))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("want an intent and a result, got %d records:\n%s", len(lines), raw)
	}
	for _, line := range lines {
		var r Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		if r.Actor != "op_7" || r.Subject != "sub-1" {
			t.Fatalf("want actor op_7 on subject sub-1, got %+v", r)
		}
	}
}

// 6.9 built the apply path to follow a stable uid whose username moved out of
// band — a rename, not a missing account. The one-shot operations resolved by
// NAME instead, so a rename made every one of them fail until an apply happened
// to run and re-sync the binding. One rule for both paths (boundAccount): a uid
// in this add-on's range is followed to its new name; one outside it is a
// conflict (TestEveryCallerResolvesOneIdentity).
func TestAnOutOfBandRenameDoesNotBreakTheOperationPath(t *testing.T) {
	s, m := applyServer(t, `[{"username":"charlotte_renamed","id":11,"uid":300001,"locked":false,"smb":true,"groups":[42]}]`)
	// The binding still names the account as it was.
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 300001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}

	rr := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"password":"`+theSecret+`"}}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("a rename must not break the credential path: %d (%s)", rr.Code, rr.Body.String())
	}
	if len(m.updates) != 1 || m.updates[0]["password"] != theSecret {
		t.Fatalf("the credential must reach the target: %v", m.updates)
	}
	// And it landed on the renamed account's record id, not on a guess.
	args, _ := lastCallParams(m, "user.update").([]any)
	if len(args) != 2 {
		t.Fatalf("want two arguments to user.update, got %v", args)
	}
	if id, ok := args[0].(apiID); !ok || id.String() != "11" {
		t.Fatalf("want the record id of the renamed account, got %#v", args[0])
	}
}

// A binding recorded before uids were is still resolvable, and uid 0 is root —
// never a subject's account, so it must not be matched on.
func TestABindingWithNoUidFallsBackToTheName(t *testing.T) {
	s, m := applyServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42]}]`)
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte"}); err != nil {
		t.Fatal(err)
	}

	rr := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"password":"`+theSecret+`"}}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	for _, params := range m.fakeRPC.params {
		args, ok := params.([]any)
		if !ok || len(args) == 0 {
			continue
		}
		filters, ok := args[0].([]any)
		if !ok || len(filters) == 0 {
			continue
		}
		if one, ok := filters[0].([]any); ok && len(one) == 3 && one[0] == "uid" {
			t.Fatalf("a binding with no uid must not query uid 0 — that is root: %v", one)
		}
	}
}

// Two accounts sharing a uid is a question about which one, and the answer is
// never "whichever the next query returns": the binding's name is gone, and
// following its number would pick one of two on the path whose next call sets
// a credential.
func TestAnAmbiguousUidRefusesRatherThanResolvingByName(t *testing.T) {
	s, m := applyServer(t, `[
		{"username":"charlotte_a","id":11,"uid":300001,"locked":false,"smb":true,"groups":[42]},
		{"username":"charlotte_clone","id":12,"uid":300001,"locked":false,"smb":true,"groups":[42]}
	]`)
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 300001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}

	rr := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"password":"`+theSecret+`"}}`)
	if rr.Code == http.StatusOK {
		t.Fatalf("an ambiguous uid must not resolve: %s", rr.Body.String())
	}
	if len(m.updates) != 0 {
		t.Fatalf("nothing may be written when the account could not be named: %v", m.updates)
	}
}

// The name is asked first (identity_resolve.go): a name that finds the recorded uid names that
// account, even when another account shares the uid, and the credential lands on it, never on the
// other one.
func TestANameThatFindsTheRecordedUidWinsOverASharedUid(t *testing.T) {
	s, m := applyServer(t, `[
		{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42]},
		{"username":"charlotte_clone","id":12,"uid":3001,"locked":false,"smb":true,"groups":[42]}
	]`)
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}
	rr := postOperation(t, s, "password.set",
		`{"call_id":"c1","subject":"sub-1","actor":"op_1","params":{"password":"`+theSecret+`"}}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("name and number agree: %d %s", rr.Code, rr.Body.String())
	}
	args, _ := lastCallParams(m, "user.update").([]any)
	if len(m.updates) != 1 || len(args) != 2 {
		t.Fatalf("want one update, got %v", m.updates)
	}
	if id, ok := args[0].(apiID); !ok || id.String() != "11" {
		t.Fatalf("want charlotte's record 11, got %#v", args[0])
	}
}

// And the rename test above is only meaningful because the fake applies the
// query's filters: with the binding naming `charlotte` and the target holding
// `charlotte_renamed`, a name-first lookup matches nothing at all.
func TestTheFakeAppliesTheFiltersTheLookupSends(t *testing.T) {
	s, _ := applyServer(t, `[
		{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42]},
		{"username":"seth","id":12,"uid":3002,"locked":false,"smb":true,"groups":[42]}
	]`)

	found, _, err := s.subjectWhere(t.Context(), "uid", int64(3002))
	if err != nil || found == nil {
		t.Fatalf("a filtered lookup must find its row: %v", err)
	}
	if found.ID.String() != "12" {
		t.Fatalf("want seth's record id, got %s", found.ID.String())
	}
	if found, _, err := s.subjectWhere(t.Context(), "uid", int64(9999)); err != nil || found != nil {
		t.Fatalf("want no account, got %+v %v", found, err)
	}
}

// An account that is gone is a refusal, not a mystery.
//
// Found on the dev deployment: a revocation aimed at an account somebody had
// already deleted came back 502, which the backend reads as indeterminate — so
// it parked on the unconfirmed-revocations surface as "we do not know whether
// this happened" and stayed there. The truthful answer is that there was
// nothing to revoke and no retry will change it, and only a 4xx says that.
func TestAMissingBoundAccountIsRefusedRatherThanLeftUnknown(t *testing.T) {
	rpc := &fakeRPC{users: `[]`, groups: fixtureGroups}
	s := testServer(t, rpc)
	if err := s.store.PutBinding(Binding{SubjectID: "u1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}

	// `account.purge` is deliberately absent: it refuses earlier still, for
	// want of the elevated key, and never reaches the lookup.
	for _, op := range []string{"password.rotate", "password.set"} {
		t.Run(op, func(t *testing.T) {
			req := OperationRequest{
				Operation: op, Subject: "u1", Actor: "op1", CallID: "c-" + op,
				Params: map[string]any{"password": "Correct-Horse-Battery-9!"},
			}
			_, status, err := s.runOperation(t.Context(), op, req)
			if err == nil {
				t.Fatal("want a refusal")
			}
			if status < 400 || status >= 500 {
				t.Fatalf("want a deterministic 4xx, got %d (%v)", status, err)
			}
			if !strings.Contains(err.Error(), "is no longer on TrueNAS") {
				t.Errorf("the operator needs to know the account is gone: %v", err)
			}
		})
	}
}

// And two accounts matching one binding is a different refusal, because what an
// operator does next differs: one of them has to be renamed before anything
// touches either.
func TestAnAmbiguousBindingIsItsOwnRefusal(t *testing.T) {
	rpc := &fakeRPC{
		users: `[
			{"username":"charlotte-a","id":11,"uid":300001,"locked":false,"smb":true,"groups":[42]},
			{"username":"charlotte-old","id":12,"uid":300001,"locked":false,"smb":false,"groups":[42]}
		]`,
		groups: fixtureGroups,
	}
	s := testServer(t, rpc)
	if err := s.store.PutBinding(Binding{SubjectID: "u1", Username: "charlotte", UID: 300001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}

	_, status, err := s.rotatePassword(t.Context(), OperationRequest{
		Operation: "password.rotate", Subject: "u1", Actor: "op1", CallID: "c1",
	})
	if err == nil {
		t.Fatal("want a refusal")
	}
	if status != http.StatusConflict {
		t.Fatalf("want 409, got %d (%v)", status, err)
	}
}

// Syndra sends one call_id for every read it makes (read-<target>-<subject>),
// so an effect: read operation ignores it: two at once both answer, another
// read under it answers, and so does a read under a recorded write's call_id.
// Held or recorded, the second page load would be 409 CALL_IN_PROGRESS and the
// next read 422 CALL_ID_REUSED.
func TestAReadIgnoresItsCallID(t *testing.T) {
	s, m := opServer(t)
	m.fakeRPC.audit, m.fakeRPC.shares = `[]`, `[]`
	m.fakeRPC.health = map[string]string{"system.info": `{"version":"25.04.2"}`}
	const read = `{"call_id":"read-truenas-sub-1","subject":"sub-1"}`
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func() { defer wg.Done(); codes[i] = postOperation(t, s, "activity.get", read).Code }()
	}
	wg.Wait()
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Fatalf("two reads under one call_id answered %v", codes)
	}
	if rr := postOperation(t, s, "health.get", read); rr.Code != http.StatusOK {
		t.Fatalf("a read of another operation under the same call_id answered %d %s", rr.Code, problemCode(t, rr))
	}
	if rr := postOperation(t, s, "password.set", `{"call_id":"p1","operation":"password.set","subject":"sub-1","params":{"password":"correct horse battery staple"}}`); rr.Code != http.StatusOK {
		t.Fatalf("password.set: %d %s", rr.Code, rr.Body.String())
	}
	rr := postOperation(t, s, "activity.get", `{"call_id":"p1","subject":"sub-1"}`)
	var out struct {
		Result *ActivityReport `json:"result"`
	}
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &out) != nil || out.Result == nil {
		t.Fatalf("a read under a recorded write's call_id answered %d %s", rr.Code, rr.Body.String())
	}
}

// account.release changes what this add-on manages and is logged: a write,
// refused while read_only like every other.
func TestReleaseIsAWrite(t *testing.T) {
	s, _ := opServer(t)
	_ = s.life.Set(LifecycleReadOnly, "maintenance")
	rr := postOperation(t, s, "account.release", `{"call_id":"r1","operation":"account.release","subject":"sub-1"}`)
	if rr.Code != http.StatusServiceUnavailable || problemCode(t, rr) != CodeLifecycleRefusal {
		t.Fatalf("want 503 LIFECYCLE_REFUSAL, got %d %s", rr.Code, problemCode(t, rr))
	}
	if _, bound, _ := s.store.GetBinding("sub-1"); !bound {
		t.Fatal("the binding was released while read_only")
	}
}

// A release answers the account it let go of, by id, so Syndra settling one
// whose answer was lost forgets its copy only while the copy names that
// account. A legacy binding's uid may be the NAS record key (boundAccount),
// so one outside the add-on's range answers none and Syndra compares the
// name; so does a repeat, with nothing bound.
func TestAReleaseAnswersTheAccountItLetGoOf(t *testing.T) {
	for _, tc := range []struct {
		name string
		uid  int64
		want string
	}{
		{"an account of the add-on's range", 200001, "200001"},
		{"a legacy binding holding a record key", 19, ""},
		{"a legacy binding with no uid", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := opServer(t)
			if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: tc.uid}); err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{tc.want, ""} {
				rr := postOperation(t, s, "account.release", `{"call_id":"r`+strconv.Itoa(i)+`","operation":"account.release","subject":"sub-1"}`)
				var out OperationResult
				if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK || out.AccountID != want {
					t.Fatalf("release %d: want account_id %q, got %d %s", i, want, rr.Code, rr.Body.String())
				}
			}
		})
	}
}

// readOperation is the registry's effect: read, so the split between what is
// recorded and gated and what is not is the contract's, not a list kept here.
func TestReadOperationsAreTheRegistrysReads(t *testing.T) {
	var reg struct {
		Operations map[string]struct {
			Effect string `json:"effect"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(v2Read(t, "registry", "operations.json"), &reg); err != nil || len(reg.Operations) == 0 {
		t.Fatalf("registry/operations.json: %v", err)
	}
	for _, op := range operationSet(nil) {
		e, registered := reg.Operations[op.ID]
		if !registered {
			t.Errorf("%s is declared and not registered", op.ID)
			continue
		}
		if readOperation(op.ID) != (e.Effect == "read") {
			t.Errorf("%s: readOperation says %t, the registry's effect is %q", op.ID, readOperation(op.ID), e.Effect)
		}
	}
}

// The manifest and the route answer from one source (unavailable): release
// touches nothing on the NAS, so the manifest offers it whatever the check
// says, and the route must then do it, not refuse it for the version.
// password.set writes through user.update, changed, and is refused for it,
// as offered.
func TestTheRouteRefusesExactlyWhatTheManifestWithdraws(t *testing.T) {
	for _, version := range []string{"TrueNAS-25.10.7", "TrueNAS-27.10.0"} {
		t.Run("version "+version, func(t *testing.T) {
			s, _ := opServer(t)
			s.nas.version = version
			changing(t, s, "user.update")
			offered := map[string]bool{}
			for _, op := range operationSet(s) {
				offered[op.ID] = op.Available
			}
			if !offered["account.release"] || offered["password.set"] {
				t.Fatalf("the manifest offers release %t, password.set %t", offered["account.release"], offered["password.set"])
			}
			rr := postOperation(t, s, "account.release", `{"call_id":"r1","operation":"account.release","subject":"sub-1"}`)
			if rr.Code != http.StatusOK {
				t.Fatalf("release, offered, answered %d %s", rr.Code, rr.Body.String())
			}
			if _, bound, _ := s.store.GetBinding("sub-1"); bound {
				t.Error("release answered 200 and left the binding")
			}
			rr = postOperation(t, s, "password.set", `{"call_id":"p1","operation":"password.set","subject":"sub-1","params":{"password":"`+theSecret+`"}}`)
			if rr.Code != http.StatusServiceUnavailable || problemCode(t, rr) != CodeTargetVersionUnsupported || rr.Header().Get("Retry-After") == "" {
				t.Fatalf("password.set, withdrawn, answered %d %s", rr.Code, problemCode(t, rr))
			}
		})
	}
}

// An id this add-on does not declare is no operation at all: 404
// OPERATION_FAILED in every lifecycle state and on any version, never a write
// refused for the lifecycle or the version, and nothing recorded.
func TestAnUnknownOperationIsNotFoundBeforeAnyGate(t *testing.T) {
	s, _ := opServer(t)
	s.nas.version = ""
	_ = s.life.Set(LifecycleReadOnly, "maintenance")
	rr := postOperation(t, s, "door.open", `{"call_id":"u1","operation":"door.open","subject":"sub-1"}`)
	if rr.Code != http.StatusNotFound || problemCode(t, rr) != CodeOperationFailed {
		t.Fatalf("an unknown operation answered %d %s, want 404 OPERATION_FAILED", rr.Code, problemCode(t, rr))
	}
	if recordedEntry(t, s.store, "u1") != nil {
		t.Error("an unknown operation was recorded under its call_id")
	}
}

// A NAS that no longer lists the function an operation writes through: the
// manifest withdraws it, and the route refuses it the same way, with the same
// reason, 503 TARGET_VERSION_UNSUPPORTED naming the function, nothing sent.
func TestAMissingMethodRefusesWhatTheManifestWithdraws(t *testing.T) {
	s, _ := opServer(t)
	s.nas.report = compat.Check(baselines, deps, edited(t, "user.update", true), nil)
	ok, reason := s.availability("password.set")
	if ok {
		t.Fatal("password.set is offered on a NAS without user.update")
	}
	rr := postOperation(t, s, "password.set", `{"call_id":"p1","operation":"password.set","subject":"sub-1","params":{"password":"`+theSecret+`"}}`)
	if rr.Code != http.StatusServiceUnavailable || problemCode(t, rr) != CodeTargetVersionUnsupported || !strings.Contains(rr.Body.String(), reason) {
		t.Fatalf("want 503 %s %q, got %d %s", CodeTargetVersionUnsupported, reason, rr.Code, rr.Body.String())
	}
	assertSchema(t, "error.json", rr.Body.Bytes(), "the refusal")
}

// An operator adopting the same account twice (two screens, two call_ids) is
// told it is done both times, with the account's id both times: the repeat
// is not a replay, so the call record does not answer it. And the id is the
// account as read now: a binding kept by contract 1 holds a record key, not
// the uid, and answering that would overwrite Syndra's correct one.
func TestAdoptingTheSameAccountTwiceAnswersItsIDBothTimes(t *testing.T) {
	s, _ := applyServer(t, `[{"username":"becky_lynch","id":11,"uid":200123,"locked":false,"smb":true,"groups":[42]}]`)
	for _, callID := range []string{"adopt-1", "adopt-2"} {
		rr := postOperation(t, s, "account.adopt", `{"call_id":"`+callID+`","operation":"account.adopt","subject":"sub-1","actor":"op1","params":{"username":"becky_lynch"}}`)
		var got OperationResult
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK || got.AccountID != "200123" {
			t.Fatalf("%s: want 200 with account 200123, got %d %s", callID, rr.Code, rr.Body.String())
		}
	}

	// A contract-1 binding: the record key where the uid belongs.
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "becky_lynch", UID: 11}); err != nil {
		t.Fatal(err)
	}
	rr := postOperation(t, s, "account.adopt", `{"call_id":"adopt-3","operation":"account.adopt","subject":"sub-1","actor":"op1","params":{"username":"becky_lynch"}}`)
	var got OperationResult
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK || got.AccountID != "200123" {
		t.Fatalf("a legacy binding: want the account's uid 200123, got %d %s", rr.Code, rr.Body.String())
	}

	// Out of the add-on's range (adopted, not made here): the name finds the account, as apply's,
	// and the answer is the account found.
	s, _ = applyServer(t, `[{"username":"becky_lynch","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42]}]`)
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "becky_lynch", UID: 11}); err != nil {
		t.Fatal(err)
	}
	rr = postOperation(t, s, "account.adopt", `{"call_id":"adopt-4","operation":"account.adopt","subject":"sub-1","actor":"op1","params":{"username":"becky_lynch"}}`)
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK || got.AccountID != "3001" {
		t.Fatalf("an adopted legacy binding: want the account's uid 3001, got %d %s", rr.Code, rr.Body.String())
	}

	// Bound, and the account is gone: the miss any adopt is, never "already bound".
	s, _ = applyServer(t, `[]`)
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "becky_lynch", UID: 11}); err != nil {
		t.Fatal(err)
	}
	rr = postOperation(t, s, "account.adopt", `{"call_id":"adopt-5","operation":"account.adopt","subject":"sub-1","actor":"op1","params":{"username":"becky_lynch"}}`)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("a bound account that is gone: want 404, got %d %s", rr.Code, rr.Body.String())
	}
}

// A write operation with no subject is 400 BAD_REQUEST before once, for every
// declared write: a subject is what once gates a write by (lifecycle, subject
// lock), so none can reach it unjudged.
func TestAWriteOperationWithoutASubjectIsABadRequest(t *testing.T) {
	s, m := opServer(t)
	for _, op := range operationSet(nil) {
		if readOperation(op.ID) {
			continue
		}
		for _, subject := range []string{``, `"subject":"  ",`} {
			rr := postOperation(t, s, op.ID, `{"call_id":"blank-`+op.ID+`","operation":"`+op.ID+`",`+subject+`"params":{}}`)
			if rr.Code != http.StatusBadRequest || problemCode(t, rr) != CodeBadRequest {
				t.Errorf("%s %q: want 400 BAD_REQUEST, got %d %s", op.ID, subject, rr.Code, rr.Body.String())
			}
		}
	}
	if len(m.updates) != 0 || len(m.creates) != 0 {
		t.Fatal("a write with no subject touched the NAS")
	}
}

// A binding the add-on's own store cannot read is the add-on's fault, read
// before anything is sent to the NAS: 500 STORE_UNREADABLE on every operation
// that resolves one (reads through the fresher and writes alike), never the
// 422 that means "no account", which a subject with no binding still answers.
func TestAnUnreadableBindingIsTheAddOnsFaultNotNoAccount(t *testing.T) {
	for _, tc := range []struct{ op, params string }{
		{"storage.status", `{}`},
		{"activity.get", `{}`},
		{"password.set", `{"password":"` + theSecret + `"}`},
		{"password.rotate", `{}`},
		{"account.purge", `{"elevated_key":"` + theSecret + `"}`},
	} {
		s, m := opServer(t)
		corrupt(t, s, bucketBindings, "sub-1")
		before := len(m.fakeRPC.calls)
		rr := postOperation(t, s, tc.op, `{"call_id":"c-`+tc.op+`","subject":"sub-1","params":`+tc.params+`}`)
		if rr.Code != http.StatusInternalServerError || problemCode(t, rr) != CodeStoreUnreadable {
			t.Errorf("%s with its binding unreadable: %d %s, want 500 %s", tc.op, rr.Code, rr.Body.String(), CodeStoreUnreadable)
		}
		if sent := m.fakeRPC.calls[before:]; len(sent) != 0 || len(m.updates) != 0 {
			t.Errorf("%s with its binding unreadable sent %v to the NAS: the store is read first, so nothing happened", tc.op, sent)
		}
		rr = postOperation(t, s, tc.op, `{"call_id":"c2-`+tc.op+`","subject":"sub-nobody","params":`+tc.params+`}`)
		if rr.Code != http.StatusUnprocessableEntity || problemCode(t, rr) != CodeOperationFailed {
			t.Errorf("%s for a subject with no binding: %d %s, want 422 %s", tc.op, rr.Code, rr.Body.String(), CodeOperationFailed)
		}
	}
}

// A write whose lookup died on its socket sent no write: the apply and a
// write operation answer TARGET_UNREACHABLE with Retry-After, which Syndra
// reads as nothing sent (design §13.4), never APPLY_FAILED or
// OPERATION_FAILED, read as "may have acted" (kit outage.write, 8g).
func TestAWriteWhoseLookupDiedSentNothing(t *testing.T) {
	for _, name := range []string{"apply", "password.set"} {
		t.Run(name, func(t *testing.T) {
			s, m := opServer(t)
			apply := withContractVersion(t, withFingerprint(t, s,
				`{"call_id":"c1","subject":"sub-1","email":"charlotte@example.org","desired":{"enabled":false}}`))
			_, records := s.log.Head()
			m.fakeRPC.err = errors.New("websocket: close 1006 (abnormal closure): unexpected EOF")
			rr := httptest.NewRecorder()
			if name == "apply" {
				s.handleApply(rr, httptest.NewRequest(http.MethodPost, "/apply", strings.NewReader(apply)), []byte(apply))
			} else {
				rr = postOperation(t, s, name, `{"call_id":"c1","subject":"sub-1","actor":"sub-1","params":{"password":"`+theSecret+`"}}`)
			}
			var p struct{ Code string }
			_ = json.Unmarshal(rr.Body.Bytes(), &p)
			if rr.Code != http.StatusServiceUnavailable || p.Code != CodeTargetUnreachable || rr.Header().Get("Retry-After") == "" {
				t.Fatalf("want 503 TARGET_UNREACHABLE with Retry-After, got %d %q %s", rr.Code, rr.Header().Get("Retry-After"), rr.Body)
			}
			if _, now := s.log.Head(); now != records || len(m.updates)+len(m.creates) != 0 {
				t.Errorf("a write went out: log %d -> %d records, %d updates, %d creates", records, now, len(m.updates), len(m.creates))
			}
		})
	}
}
