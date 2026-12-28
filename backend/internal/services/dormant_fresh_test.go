package services

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"syndra/internal/addons"
)

// Every dormant row is a candidate for removal, so the list and the removal's
// re-check read the target now (fresh), and inside the add-on's cooldown are
// NotRead cooldown with the wait, never answered from a copy (owner Q1).
func TestTheDormantListReadsFreshAndRefusesInsideTheCooldown(t *testing.T) {
	stubDormant(t)
	var asked []bool
	served := dormantSubjects
	dormantSubjects = func(ctx context.Context, target string, fresh bool) addons.SubjectsResult {
		asked = append(asked, fresh)
		return served(ctx, target, fresh)
	}
	if _, err := DormantAccounts(context.Background(), "truenas"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !asked[0] {
		t.Fatalf("the dormant list asked fresh %v, want [true]", asked)
	}

	retry := 20
	for name, read := range map[string]addons.SubjectsResult{
		"refused, nothing to serve": {Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown, RetryAfter: 7},
		"answered with the copy":    {Outcome: addons.OutcomeSucceeded, Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &retry}},
	} {
		dormantSubjects = func(context.Context, string, bool) addons.SubjectsResult { return read }
		_, err := DormantAccounts(context.Background(), "truenas")
		var nr addons.NotRead
		if !errors.As(err, &nr) || nr.Why.Reason != addons.ReasonCooldown || nr.Why.RetryAfter < 1 {
			t.Errorf("%s: %v, want NotRead cooldown with a wait", name, err)
		}
	}
}

// A read that is not a reading travels as NotRead with the read's own why,
// for the handler's 503; one cut at the cap is answered, and says so.
func TestTheDormantListSaysWhyItWasNotRead(t *testing.T) {
	stubDormant(t)
	down := addons.SubjectsResult{Outcome: addons.OutcomeUnreached, Err: errors.New("dial tcp: connection refused")}
	want := down.Read().Why()
	if want.Reason == "" {
		t.Fatal("the fixture is not a read with a why")
	}
	dormantSubjects = func(context.Context, string, bool) addons.SubjectsResult { return down }
	_, err := DormantAccounts(context.Background(), "truenas")
	var nr addons.NotRead
	if !errors.As(err, &nr) || nr.Why != want || errors.Is(err, ErrReadTruncated) {
		t.Errorf("down: %v, want NotRead %+v", err, want)
	}

	dormantSubjects = func(context.Context, string, bool) addons.SubjectsResult {
		return addons.SubjectsResult{Outcome: addons.OutcomeSucceeded, Current: true, TakenAt: time.Now(), Truncated: true}
	}
	_, err = DormantAccounts(context.Background(), "truenas")
	if !errors.Is(err, ErrReadTruncated) || !errors.As(err, &nr) {
		t.Errorf("cut at the cap: %v, want ErrReadTruncated with a NotRead", err)
	}
}

// A cooldown the add-on answers in its body is bounded as a Retry-After header
// is: a huge one is no years of countdown, a negative one is unknown: the declared cooldown.
func TestTheDormantListBoundsABodysRetryAfter(t *testing.T) {
	for sent, want := range map[int]int{math.MaxInt: 3600, -5: 30} {
		stubDormant(t)
		read := addons.SubjectsResult{Outcome: addons.OutcomeSucceeded, TakenAt: time.Now(),
			Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &sent}}
		dormantSubjects = func(context.Context, string, bool) addons.SubjectsResult { return read }
		_, err := DormantAccounts(context.Background(), "truenas")
		var nr addons.NotRead
		if !errors.As(err, &nr) || nr.Why.RetryAfter != want {
			t.Errorf("retry_after %d: %v (%+v), want a cooldown of %d s", sent, err, nr.Why, want)
		}
	}
}

// A cooldown that says no wait is told the add-on's declared one, never "1 s":
// that would be asked again inside the cooldown.
func TestTheDormantListTellsTheDeclaredCooldownForAnUnknownWait(t *testing.T) {
	t.Cleanup(addons.InstallForTesting(addons.Registration{Target: "truenas"},
		addons.Manifest{Limits: addons.Limits{FreshReadCooldown: "PT20.5S"}}))
	for name, read := range map[string]addons.SubjectsResult{
		"no retry_after": {Outcome: addons.OutcomeSucceeded, TakenAt: time.Now(), Stale: &addons.Stale{Reason: addons.StaleCooldown}},
		"429, no header": {Outcome: addons.OutcomeUnreached, Status: 429, Code: addons.CodeFreshReadCooldown},
	} {
		stubDormant(t)
		dormantSubjects = func(context.Context, string, bool) addons.SubjectsResult { return read }
		_, err := DormantAccounts(context.Background(), "truenas")
		var nr addons.NotRead
		if !errors.As(err, &nr) || nr.Why.Reason != addons.ReasonCooldown || nr.Why.RetryAfter != 21 {
			t.Errorf("%s: %v (%+v), want a cooldown of 21 s", name, err, nr.Why)
		}
	}
}

// An outdated add-on answering inside a cooldown is outdated: no wait helps.
func TestTheDormantListNeverAsksToWaitOnAnOutdatedAddOn(t *testing.T) {
	stubDormant(t)
	retry := 20
	dormantSubjects = func(context.Context, string, bool) addons.SubjectsResult {
		return addons.SubjectsResult{Outcome: addons.OutcomeSucceeded, TakenAt: time.Now(), Outdated: true, Truncated: true,
			Stale: &addons.Stale{Reason: addons.StaleCooldown, RetryAfter: &retry}}
	}
	_, err := DormantAccounts(context.Background(), "truenas")
	var nr addons.NotRead
	if !errors.As(err, &nr) || nr.Why.Reason != addons.ReasonAddonOutdated {
		t.Errorf("%v (%+v), want addon_outdated", err, nr.Why)
	}
}
