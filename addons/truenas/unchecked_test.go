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
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 9f (design-version-check §6.1): a read through a changed function is shown,
// never concluded from: current false, stale.reason unchecked, the function
// named in the note. changedAll stands for a report with every function
// changed.

// uncheckedCopy is design-version-check §9's operator row for a read marked
// unchecked, word for word: it names who acts and no function (the list is
// health's version_check).
const uncheckedCopy = "TrueNAS changed how it answers this. Syndra shows it but doesn't act on it or count it. Update the add-on."

func TestAReadThroughAChangedFunctionIsUnchecked(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups, version: "27.10.0"})
	changedAll(t, s.nas)

	// Read now, its copy, then a fresh ask inside the cooldown: the copy keeps its wait.
	for i, path := range []string{"/subjects?fresh=true", "/subjects", "/subjects?fresh=true"} {
		rr := httptest.NewRecorder()
		s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, path, nil), nil)
		var got SubjectsResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
		}
		if got.Current || got.Stale == nil || got.Stale.Reason != "unchecked" || got.Stale.Note != uncheckedCopy {
			t.Errorf("%s: current %v, stale %+v; want current false, unchecked, the operator's sentence", path, got.Current, got.Stale)
		}
		if i == 2 && (got.Stale == nil || got.Stale.RetryAfter < 1) {
			t.Errorf("inside the cooldown: stale %+v; an unchecked copy still says when to ask again", got.Stale)
		}
		if got.TakenAt == "" {
			t.Errorf("%s: an unchecked read keeps the moment it was taken", path)
		}
	}
}

func TestAReadThroughUnchangedFunctionsStaysCurrent(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups})
	rr := httptest.NewRecorder()
	s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, "/subjects?fresh=true", nil), nil)
	var got SubjectsResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if !got.Current || got.Stale != nil {
		t.Errorf("current %v, stale %+v; a tested version's read is current", got.Current, got.Stale)
	}
}

func TestAPlanThroughAChangedFunctionIsUnchecked(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups, version: "27.10.0"})
	changedAll(t, s.nas)
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	var got PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if got.Current || got.Stale == nil || got.Stale.Reason != "unchecked" || got.Stale.Note != uncheckedCopy {
		t.Errorf("current %v, stale %+v; want current false, unchecked, the operator's sentence", got.Current, got.Stale)
	}
}

// A plan through one changed function names it, and only it (stale.functions):
// the backend holds the change on what it names, as an apply's
// details.functions. Through two, both, sorted, each once.
func TestAnUncheckedPlanNamesTheChangedFunctions(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups})
	changing(t, s, "user.query")
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	var got PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if got.Stale == nil || got.Stale.Reason != "unchecked" || !slices.Equal(got.Stale.Functions, []string{"user.query"}) {
		t.Errorf("stale %+v; want unchecked naming user.query alone", got.Stale)
	}
	if err := v2Validate(t, "plan_response.json", json.RawMessage(rr.Body.Bytes())); err != nil {
		t.Errorf("the reply as sent is not a plan_response: %v\n%s", err, rr.Body)
	}

	s.nas.mu.Lock()
	s.nas.report["group.query"] = s.nas.report["user.query"]
	s.nas.mu.Unlock()
	rr = httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	got = PlanResponse{}
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if got.Stale == nil || !slices.Equal(got.Stale.Functions, []string{"group.query", "user.query"}) {
		t.Errorf("stale %+v; want both, sorted, each once", got.Stale)
	}
}

// An unchecked reply waits as long as a version hold (versionHoldRetryAfter):
// it ends on a new connection, so asking sooner reads the NAS again for the
// same answer.
func TestAnUncheckedReplyWaitsAsLongAsAHold(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups})
	changing(t, s, "user.query")
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	var got PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || got.Stale == nil || got.Stale.RetryAfter < versionHoldRetryAfter {
		t.Errorf("stale %+v (%v); want retry_after at least %d", got.Stale, err, versionHoldRetryAfter)
	}
}

// A read through no changed function names none: functions travels only
// with unchecked (common/stale.json).
func TestOnlyAnUncheckedReadNamesFunctions(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups})
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	if strings.Contains(rr.Body.String(), `"functions"`) {
		t.Errorf("a current plan names functions: %s", rr.Body)
	}
}

func TestACollectorRunOverAChangedFunctionWritesNoPointAndHoldsTheWatermark(t *testing.T) {
	s, nas, at := statsServer(t)
	s.collectStatsOnce(t.Context()) // 9 Nov, tested: collected
	since := day0.Add(-time.Hour)
	before := map[string]int{}
	for _, m := range []string{metricSessions, metricUsedBytes, metricHomeBytes} {
		_, points, _ := allStats(t, s, m, since)
		before[m] = len(points)
	}

	nas.mu.Lock()
	nas.version = "27.10.0"
	nas.mu.Unlock()
	changedAll(t, s.nas)
	nas.connect(day0.Add(24*time.Hour), "rey_mysterio", "main", "unchecked")
	*at = day0.Add(26 * time.Hour) // 10 Nov
	s.collectStatsOnce(t.Context())

	for _, m := range []string{metricSessions, metricUsedBytes, metricHomeBytes} {
		page, points, _ := allStats(t, s, m, since)
		if page.Watermark != "2026-11-09T00:00:00+05:30" {
			t.Errorf("%s: over a changed function the watermark moved to %s", m, page.Watermark)
		}
		if len(points) != before[m] {
			t.Errorf("%s: %d points, was %d; an unchecked run writes none", m, len(points), before[m])
		}
	}
}

// The copy served when the NAS cannot be read now is still the unchecked read.
func TestAnUncheckedCopyServedInAnOutageStaysUnchecked(t *testing.T) {
	f := &fresher{cooldown: time.Nanosecond}
	_, _, _ = f.read(t.Context(), "k", true, func(ctx context.Context) (any, time.Time, error) {
		noteUnchecked(ctx, "user.query")
		return "accounts", time.Now(), nil
	})
	time.Sleep(time.Millisecond)
	_, obs, err := f.read(t.Context(), "k", true, func(context.Context) (any, time.Time, error) {
		return nil, time.Time{}, ErrTargetUnreachable
	})
	if err != nil || obs.Current || obs.Stale == nil || obs.Stale.Reason != "unchecked" {
		t.Errorf("err %v, observed %+v; the outage's copy is the unchecked read", err, obs)
	}
}

// An unchecked run judges no share: the settings it read through a changed
// function leave the sessions chain as it was, even when they say auditing
// is off, so the held days are not gaps with a reason they never had.
func TestAnUncheckedRunLeavesTheSessionsChainAsItWas(t *testing.T) {
	off := strings.Replace(statsShares, `"name":"main","path":"/mnt/tank/main","enabled":true,"audit":{"enable":true`,
		`"name":"main","path":"/mnt/tank/main","enabled":true,"audit":{"enable":false`, 1)
	for name, shares := range map[string]string{"as they were": statsShares, "auditing off": off} {
		t.Run(name, func(t *testing.T) {
			s, nas, at := statsServer(t)
			s.collectStatsOnce(t.Context()) // 9 Nov, tested: main seen recording
			before, _, err := s.store.StatsMeta(metricSessions)
			if err != nil || before.Recording["main"].IsZero() {
				t.Fatalf("meta %+v, %v; main is recorded before the change", before, err)
			}
			nas.mu.Lock()
			nas.version, nas.shares = "27.10.0", shares
			nas.mu.Unlock()
			changedAll(t, s.nas)
			*at = day0.Add(26 * time.Hour)
			s.collectStatsOnce(t.Context())

			after, _, err := s.store.StatsMeta(metricSessions)
			if err != nil || !maps.EqualFunc(before.Recording, after.Recording, time.Time.Equal) ||
				!maps.EqualFunc(before.LastSeen, after.LastSeen, time.Time.Equal) {
				t.Errorf("recording %v, last seen %v; was %v, %v (%v)", after.Recording, after.LastSeen, before.Recording, before.LastSeen, err)
			}
		})
	}
}

// A fresher read inside another's live read keeps its mark on the outer one,
// however the inner read is served: the outer read and its copy were served
// through the same changed function.
func TestANestedReadsUncheckedReachesTheOuterRead(t *testing.T) {
	marked := func(ctx context.Context) (any, time.Time, error) {
		noteUnchecked(ctx, "pool.dataset.get_quota")
		return "quota", time.Now(), nil
	}
	unread := func(context.Context) (any, time.Time, error) {
		t.Error("the inner read was read again")
		return nil, time.Time{}, nil
	}
	quota := func(f *fresher, fresh bool, live func(context.Context) (any, time.Time, error)) func(context.Context) error {
		return func(ctx context.Context) error {
			_, _, err := f.read(ctx, "quota", fresh, live)
			return err
		}
	}
	// primed has an unchecked copy of quota, taken at *at.
	primed := func(at *time.Time) *fresher {
		f := &fresher{now: func() time.Time { return *at }}
		if _, _, err := f.read(t.Context(), "quota", true, marked); err != nil {
			t.Fatal(err)
		}
		return f
	}
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) (*fresher, func(context.Context) error)
	}{
		{"read now", func(*testing.T) (*fresher, func(context.Context) error) {
			f := &fresher{}
			return f, quota(f, true, marked)
		}},
		{"from its cached copy", func(*testing.T) (*fresher, func(context.Context) error) {
			at := time.Now()
			f := primed(&at)
			return f, quota(f, false, unread)
		}},
		{"inside its cooldown", func(*testing.T) (*fresher, func(context.Context) error) {
			at := time.Now()
			f := primed(&at)
			return f, quota(f, true, unread)
		}},
		{"through fallback after a failed read", func(*testing.T) (*fresher, func(context.Context) error) {
			at := time.Now()
			f := primed(&at)
			at = at.Add(f.cooldownOr() + time.Second)
			return f, quota(f, true, func(context.Context) (any, time.Time, error) {
				return nil, time.Time{}, errors.New("the NAS did not answer")
			})
		}},
		{"by joining a flight", func(t *testing.T) (*fresher, func(context.Context) error) {
			// The flight is held open until the joiner is in read: the clock is
			// asked a third time (flight, outer read, inner read) under the
			// lock, before the joiner looks for the flight. No sleeps.
			var asked atomic.Int32
			started, in := make(chan struct{}), make(chan struct{})
			f := &fresher{now: func() time.Time {
				if asked.Add(1) == 3 {
					close(in)
				}
				return time.Now()
			}}
			var wg sync.WaitGroup
			t.Cleanup(wg.Wait)
			wg.Go(func() {
				_, _, _ = f.read(t.Context(), "quota", false, func(ctx context.Context) (any, time.Time, error) {
					close(started)
					<-in
					return marked(ctx)
				})
			})
			<-started
			return f, quota(f, false, unread)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, inner := tc.setup(t)
			_, obs, err := f.read(t.Context(), "subjects", true, func(ctx context.Context) (any, time.Time, error) {
				return "accounts", time.Now(), inner(ctx)
			})
			if err != nil || obs.Current || obs.Stale == nil || obs.Stale.Reason != "unchecked" {
				t.Errorf("the read now: err %v, observed %+v; want unchecked", err, obs)
			}
			_, obs, err = f.read(t.Context(), "subjects", false, unread)
			if err != nil || obs.Current || obs.Stale == nil || obs.Stale.Reason != "unchecked" {
				t.Errorf("its copy: err %v, observed %+v; want unchecked", err, obs)
			}
		})
	}
}

// Every caller that joined the flight of an unchecked read is told so. The
// flight is held open until the others are in read (the clock is asked under
// the lock, after the flight is registered), so each joins; no sleeps.
func TestEveryCallerJoinedToAnUncheckedReadIsTold(t *testing.T) {
	const callers = 3
	var asked atomic.Int32
	in := make(chan struct{})
	f := &fresher{now: func() time.Time {
		if asked.Add(1) == callers {
			close(in)
		}
		return time.Now()
	}}
	got := make([]Observed, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			_, got[i], _ = f.read(t.Context(), "subjects", false, func(ctx context.Context) (any, time.Time, error) {
				<-in
				noteUnchecked(ctx, "user.query")
				return "accounts", time.Now(), nil
			})
		})
	}
	wg.Wait()
	for i, o := range got {
		if o.Stale == nil || o.Stale.Reason != "unchecked" {
			t.Errorf("caller %d: %+v; a joined caller gets the flight's mark", i, o)
		}
	}
}

// The disk mirror is a checked read: an unchecked one is never saved over it,
// so /subjects and /plan, with the NAS down and nothing in memory, serve and
// plan from the older checked read, as unreachable.
func TestTheMirrorKeepsTheLastCheckedRead(t *testing.T) {
	fake := &fakeRPC{users: fixtureUsers, groups: fixtureGroups}
	s := testServer(t, fake)
	s.handleSubjects(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/subjects?fresh=true", nil), nil)
	checked, _, _ := s.store.GetSnapshot()
	checked.TakenAt = day0.UTC() // older, so every answer below says which read it is
	if err := s.store.PutSnapshot(checked); err != nil {
		t.Fatal(err)
	}

	fake.version, fake.users = "27.10.0", fixtureUsers[:strings.Index(fixtureUsers, "},")+1]+"]" // one account fewer
	changedAll(t, s.nas)
	s.fresh.forget()
	s.handleSubjects(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/subjects?fresh=true", nil), nil)

	fake.err = errReadAfterWrite
	s.fresh.forget() // as after a restart
	rr := httptest.NewRecorder()
	s.handleSubjects(rr, httptest.NewRequest(http.MethodGet, "/subjects", nil), nil)
	var got SubjectsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || len(got.Subjects) != len(checked.Subjects) || got.TakenAt != rfc3339(day0) ||
		got.Stale == nil || got.Stale.Reason != "unreachable" {
		t.Errorf("%d subjects, stale %+v; want the checked mirror's %d, unreachable", len(got.Subjects), got.Stale, len(checked.Subjects))
	}
	rr = httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	var plan PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &plan); err != nil || plan.TakenAt != rfc3339(day0) {
		t.Errorf("plan taken at %q, want the checked mirror's %s: %s", plan.TakenAt, rfc3339(day0), rr.Body)
	}
}

// A plan built from the mirror after the live read failed part way is not
// marked by what that failed read was served through: it was not planned
// from it.
func TestAPlanFromTheMirrorIsNotMarkedByTheFailedRead(t *testing.T) {
	fake := &fakeRPC{users: fixtureUsers, groups: fixtureGroups}
	s := testServer(t, fake)
	s.handleSubjects(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/subjects?fresh=true", nil), nil)

	fake.version, s.nas.version = "27.10.0", "27.10.0"
	fake.refuse = map[string]string{"group.query": "[EFAULT] the groups could not be read"} // user.query answered, then this
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[]}`)
	var plan PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &plan); err != nil || rr.Code != http.StatusOK || plan.Current ||
		plan.Stale == nil || plan.Stale.Reason == "unchecked" {
		t.Errorf("%d, stale %+v; a plan from the mirror says why it is not current, not unchecked: %s", rr.Code, plan.Stale, rr.Body)
	}
}

// The check's own reads are never marked (NAS.call's checksOwn): they are
// answered while the report is unread, which marks every other read.
func TestTheChecksOwnReadsAreNeverUnchecked(t *testing.T) {
	s := testServer(t, &fakeRPC{users: fixtureUsers, groups: fixtureGroups})
	s.nas.drop()
	if _, _, err := s.nas.session(t.Context()); err != nil { // unread, not probed
		t.Fatal(err)
	}
	ctx, cancel := s.nas.checkCtx()
	defer cancel()
	ctx = withUnchecked(ctx)
	var v string
	if err := s.nas.call(ctx, "system.version", []any{}, &v); err != nil {
		t.Fatal(err)
	}
	if err := unchecked(ctx); err != nil {
		t.Errorf("the check's own read on an unread session was marked: %v", err)
	}
}

// A read is judged by the connection it went out on (session returns the
// client and its count together): a reconnect while the read waits on the
// old connection's check marks it, though the new connection is unchanged.
func TestAReadOnAReplacedConnectionIsUnchecked(t *testing.T) {
	old := &fakeRPC{users: fixtureUsers, groups: fixtureGroups}
	r := heldService{old, checkServices[len(checkServices)-1], make(chan struct{}), make(chan struct{})}
	s := testServer(t, old)
	s.nas.dial = func() (rpc, error) { return r, nil }
	s.nas.drop()
	ctx := withUnchecked(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.nas.call(ctx, "user.query", []any{}, nil) }()
	<-r.entered

	s.nas.dial = func() (rpc, error) { return &fakeRPC{users: fixtureUsers, groups: fixtureGroups}, nil }
	s.nas.drop()
	if _, _, err := s.nas.session(t.Context()); err != nil {
		t.Fatal(err)
	}
	checked(s.nas) // the new connection: every function unchanged
	close(r.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := unchecked(ctx); err == nil {
		t.Error("a read sent on the replaced connection was judged by the new connection's report")
	}
}
