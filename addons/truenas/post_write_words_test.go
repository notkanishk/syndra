package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"syndra/addons/truenas/compat"
)

var (
	heldCreate    = &versionHeld{version: "TrueNAS-25.10.7", functions: []string{"user.create"}, verdict: compat.Changed}
	stoppedUpdate = &versionHeld{version: "TrueNAS-25.10.7", verdict: compat.Unchanged, stopped: []string{"user.update"}}
	bothHeld      = &versionHeld{version: "TrueNAS-25.10.7", functions: []string{"user.create"}, verdict: compat.Changed, stopped: []string{"user.update"}}
)

// What acted says of a later call that was not sent, after a write: a held
// function, a busy NAS (one the check has not answered yet among them), and a
// NAS that could not be reached, each in its own words.
func TestActedSaysWhyTheRestWasNotSent(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"held", fmt.Errorf("make the account: %w", heldCreate),
			"TrueNAS 25.10.7 changed user.create, which this add-on needs, so the rest of this change was not sent. Update the add-on."},
		{"busy", fmt.Errorf("%w: %w: no time left to ask user.create", ErrNotSent, ErrBusy),
			"TrueNAS was busy, so the rest of this change was not sent. The next try sends it."},
		{"not checked yet", notReady{30},
			"TrueNAS was busy, so the rest of this change was not sent. The next try sends it."},
		{"not reached", readBeforeWrite(fmt.Errorf("read: %w", ErrTargetUnreachable)),
			"TrueNAS could not be reached, so the rest of this change was not sent."},
		{"stopped", fmt.Errorf("make the account: %w", stoppedUpdate),
			"Syndra's add-on stopped user.update after TrueNAS accepted a change twice and didn't make it, so the rest of this change was not sent. Check the account in TrueNAS, then press Try again on the system's page."},
		{"both", fmt.Errorf("make the account: %w", bothHeld),
			"TrueNAS 25.10.7 changed user.create, which this add-on needs, and Syndra's add-on stopped user.update after TrueNAS accepted a change twice and didn't make it, so the rest of this change was not sent. Check the account in TrueNAS. Update the add-on, then press Try again on the system's page."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := acted(tc.err); err.Error() != tc.want {
				t.Fatalf("got %q, want %q", err.Error(), tc.want)
			}
			if got := notReached(tc.err); got != (tc.name == "not reached") {
				t.Fatalf("notReached = %v", got)
			}
		})
	}
}

// What an applied outcome says of a home folder limit that failed after the
// account's write: the first that matches, in the owner's order.
func TestALimitNotSetSaysWhy(t *testing.T) {
	const notKnown = "Home folder limit may not be set: it was sent and no answer this add-on could read came back, so whether TrueNAS set it is not known. The account change above was made. The next apply reads the limit and sets it if it is still not set."
	held := &versionHeld{version: "TrueNAS-25.10.7", functions: []string{"pool.dataset.set_quota"}, verdict: compat.Changed}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"held", fmt.Errorf("set the home folder limit: %w", held),
			"Home folder limit not set: TrueNAS 25.10.7 changed pool.dataset.set_quota, which this add-on needs, so the limit was not sent. The account change above was made. Update the add-on; the next apply after that sets the limit."},
		{"busy", fmt.Errorf("%w: %w: no session within the request's time", ErrNotSent, ErrBusy),
			"Home folder limit not set: TrueNAS was busy, so the limit was not sent. The account change above was made. The next apply sets the limit."},
		{"not reached", fmt.Errorf("set the home folder limit: %w", ErrNotSent), limitLine},
		{"its read failed", limitUnread{fmt.Errorf("read the home folder limit: %w", ErrTargetRefused)},
			"Home folder limit not set: its current value could not be read from TrueNAS, so the limit was not sent. The account change above was made. The next apply tries again."},
		{"refused", fmt.Errorf("set the home folder limit: %w", ErrTargetRefused),
			"Home folder limit not set: TrueNAS refused it. The account change above was made. Check the home folders' dataset on TrueNAS, then apply again."},
		{"held, missing", fmt.Errorf("set the home folder limit: %w", &versionHeld{version: "TrueNAS-25.10.7", functions: []string{"pool.dataset.set_quota"}, verdict: compat.Missing}),
			"Home folder limit not set: TrueNAS 25.10.7 does not offer pool.dataset.set_quota, which this add-on needs, so the limit was not sent. The account change above was made. Update the add-on; the next apply after that sets the limit."},
		{"stopped", fmt.Errorf("set the home folder limit: %w", stoppedUpdate),
			"Home folder limit not set: Syndra's add-on stopped user.update after TrueNAS accepted a change twice and didn't make it, so the limit was not sent. The account change above was made. Check the account in TrueNAS, then press Try again on the system's page; the next apply after that sets the limit."},
		{"not logged", fmt.Errorf("set the home folder limit: %w", errNotLogged),
			"Home folder limit not set: the add-on could not write it to its mutation log, so it was not sent. The account change above was made. Check the add-on's log volume, then apply again."},
		{"rate limited", fmt.Errorf("set the home folder limit: %w", ErrRateLimited),
			fmt.Sprintf("Home folder limit not set: TrueNAS turned it away because it was asked too often. The account change above was made. Apply again in %d minutes.", int(breakerCooldown/time.Minute))},
		{"own dataset", limitUnread{fmt.Errorf("read: %w", homeOwnDataset{held: 5 << 30})}, limitOwnDataset(5 << 30)},
		{"sent, dropped", fmt.Errorf("set the home folder limit: %w", ErrTargetUnreachable), notKnown},
		{"sent, answered busy", fmt.Errorf("%w: %w", ErrTargetUnreachable, ErrBusy), notKnown},
		{"sent, answer unreadable", fmt.Errorf("%w: bad", errAnswerUnusable), notKnown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := limitNotSet(tc.err); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The limit's own read failing after the account's write, and its set
// refused, each reach the outcome in their words: convergeQuota marks its
// read failures.
func TestALimitReadFailureOrRefusalAfterAWriteSaysWhich(t *testing.T) {
	const body = `{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true,"home":["true"],"home_quota":["10737418240"]}}`
	for method, want := range map[string]string{
		"pool.dataset.get_quota": "its current value could not be read from TrueNAS",
		"pool.dataset.set_quota": "TrueNAS refused it.",
	} {
		t.Run(method, func(t *testing.T) {
			refuse := maps.Clone(noSuchPath)
			refuse[method] = "[EFAULT] the dataset is locked"
			s, m := postWriteServer(t, `[]`, refuse)
			if method == "pool.dataset.set_quota" { // a write: the fake answers its own
				watched(t, s, refusing{rpc: m, method: method})
			}
			rr := postApply(t, s, body)
			if out := decodeOutcome(t, rr); rr.Code != http.StatusOK || !strings.Contains(out.Detail, want) {
				t.Fatalf("want 200 with %q, got %d %s (calls %v)", want, rr.Code, rr.Body.String(), m.calls)
			}
		})
	}
}

// refusing answers method with TrueNAS's refusal.
type refusing struct {
	rpc
	method string
}

func (r refusing) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	if method == r.method {
		return errorEnvelope("[EFAULT] the dataset is locked"), nil
	}
	return r.rpc.Call(method, timeout, params)
}

// nullGroup answers group.create with null, a reply this add-on cannot read:
// the group may have been made.
type nullGroup struct{ rpc }

func (n nullGroup) Call(method string, timeout int64, params any) (json.RawMessage, error) {
	if method == "group.create" {
		return json.RawMessage(`null`), nil
	}
	return n.rpc.Call(method, timeout, params)
}

// A personal group adopted after this attempt's own group.create got no usable
// answer may be this attempt's write: a home check dropped after it is acted's
// (APPLY_FAILED, the rest not sent), never TARGET_UNREACHABLE, nothing sent.
func TestAnAdoptedGroupThisCreateMayHaveMadeIsActedOn(t *testing.T) {
	s, m := homeServer(t, `[]`, nil, noSuchPath)
	m.fakeRPC.groups = `[{"id":93,"gid":250000,"group":"zoe","builtin":false,"users":[]}]`
	var seen int
	watched(t, s, nullGroup{dropsNth{rpc: m, method: "filesystem.stat", n: 1, seen: &seen, wire: deadWire{}}})
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-9","email":"zoe@example.org","desired":{"enabled":true,"home":["true"]}}`)
	want := `"detail":"TrueNAS could not be reached, so the rest of this change was not sent."`
	if problemCode(t, rr) != CodeApplyFailed || !strings.Contains(rr.Body.String(), want) || seen < 1 {
		t.Fatalf("want APPLY_FAILED with %s, got %d %s (calls %v)", want, rr.Code, rr.Body.String(), m.calls)
	}
}

// A call the version check holds before any write says so in one wording, the
// contract's own: writeUnsupported's 503 detail is the fixture's, and a
// missing function reads "does not offer".
func TestAHeldCallBeforeAnyWriteSaysItInTheContractsWords(t *testing.T) {
	for _, tc := range []struct {
		verdict compat.State
		want    string
	}{
		{compat.Changed, v2JSON(t, "fixtures", "error_target_version_unsupported.json")["detail"].(string)},
		{compat.Missing, "TrueNAS 26.04.0 does not offer user.update, which this add-on needs, so nothing was sent. Update the add-on."},
	} {
		rr := httptest.NewRecorder()
		writeUnsupported(rr, &versionHeld{version: "TrueNAS-26.04.0", functions: []string{"user.update"}, verdict: tc.verdict}, true)
		var got struct{ Detail string }
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusServiceUnavailable || got.Detail != tc.want {
			t.Fatalf("%s: got %d %q, want 503 %q", tc.verdict, rr.Code, got.Detail, tc.want)
		}
	}
}

// The rate-limited wait is said in whole minutes, rounded up, plural-correct.
func TestWholeMinutes(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Minute: "1 minute", 30 * time.Second: "1 minute", 61 * time.Second: "2 minutes", breakerCooldown: "11 minutes",
	} {
		if got := wholeMinutes(d); got != want {
			t.Fatalf("wholeMinutes(%v) = %q, want %q", d, got, want)
		}
	}
}
