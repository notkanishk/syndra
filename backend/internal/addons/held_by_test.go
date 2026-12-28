package addons

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// A held apply's details.functions reach the drain as named (ApplyResponse.
// HeldBy, the row's held_by: design-version-check §14), and nothing else does.
func TestAHeldApplyNamesTheFunctionsItNeeds(t *testing.T) {
	addonServingStatus(t, http.StatusServiceUnavailable, contractFixture(t, "error_target_version_unsupported.json"))
	out := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "s", CallID: "c", Fingerprint: "f", Desired: fixtureDesired})
	if out.Outcome != OutcomeUnreached || !slices.Equal(out.HeldBy, []string{"user.update"}) || out.HeldVerdict != "changed" {
		t.Fatalf("got %s held by %v (%q), want unreached held by [user.update] (changed)", out.Outcome, out.HeldBy, out.HeldVerdict)
	}
	addonServingStatus(t, http.StatusServiceUnavailable, []byte(`{"type":"urn:syndra:addon:error:TARGET_BUSY","title":"Target busy","status":503,"code":"TARGET_BUSY","retry":"retry_after","details":{"functions":["user.update"],"verdict":"changed"}}`))
	if out := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "s", CallID: "c2", Fingerprint: "f", Desired: fixtureDesired}); out.HeldBy != nil {
		t.Fatalf("only the version code holds by a function, got %v", out.HeldBy)
	}
}

// A plan refused for the app's version names its functions as a held apply
// does (PlanResult.HeldBy, filled where the refusal is decoded), so a held
// re-plan is released when the report changes (design-version-check §14).
func TestAHeldPlanNamesTheFunctionsItNeeds(t *testing.T) {
	addonServingStatus(t, http.StatusServiceUnavailable, contractFixture(t, "error_target_version_unsupported.json"))
	out := Plan(context.Background(), "truenas", []PlanSubject{{Subject: "s"}})
	if out.Outcome != OutcomeUnreached || !slices.Equal(out.HeldBy, []string{"user.update"}) || out.HeldVerdict != "changed" || out.Why.Reason != ReasonAddonOutdated ||
		out.Code != CodeTargetVersionUnsupported {
		t.Fatalf("got %s %q held by %v (%s), want unreached %s held by [user.update]", out.Outcome, out.Code, out.HeldBy, out.Why.Reason, CodeTargetVersionUnsupported)
	}
	addonServingStatus(t, http.StatusServiceUnavailable, []byte(`{"type":"urn:syndra:addon:error:TARGET_BUSY","title":"Target busy","status":503,"code":"TARGET_BUSY","retry":"retry_after","details":{"functions":["user.update"],"verdict":"changed"}}`))
	if out := Plan(context.Background(), "truenas", []PlanSubject{{Subject: "s"}}); out.HeldBy != nil {
		t.Fatalf("only the version code holds by a function, got %v", out.HeldBy)
	}
}

// A refusal is a stop only when it says so (details.stopped): the add-on
// also refuses unchanged when a reply fails its strict decode, which is no
// stop (design-version-check §12). Absent is not stopped.
func TestAHeldRefusalIsAStopOnlyWhenItSaysSo(t *testing.T) {
	for body, want := range map[string]bool{
		`{"code":"TARGET_VERSION_UNSUPPORTED","details":{"functions":["user.update"],"verdict":"unchanged","stopped":true}}`:  true,
		`{"code":"TARGET_VERSION_UNSUPPORTED","details":{"functions":["user.update"],"verdict":"unchanged"}}`:                 false,
		`{"code":"TARGET_VERSION_UNSUPPORTED","details":{"functions":["user.update"],"verdict":"unchanged","stopped":false}}`: false,
	} {
		if _, verdict, stopped := heldDetails([]byte(body)); stopped != want || verdict != "unchanged" {
			t.Errorf("%s: stopped %v (%q), want %v", body, stopped, verdict, want)
		}
	}
}

// The add-on's names are held to a bound before they are recorded: distinct,
// trimmed, non-empty, no longer than maxFunctionName, at most maxHeldFunctions.
func TestHeldFunctionsAreBounded(t *testing.T) {
	long := strings.Repeat("x", maxFunctionName+1)
	names := []string{" user.update ", "", "user.update", long}
	for i := range maxHeldFunctions + 5 {
		names = append(names, fmt.Sprintf("f%d", i))
	}
	body, err := json.Marshal(map[string]any{"code": CodeTargetVersionUnsupported, "details": map[string]any{"functions": names}})
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ := heldDetails(body)
	if len(got) != maxHeldFunctions || got[0] != "user.update" || got[1] != "f0" || slices.Contains(got, long) {
		t.Fatalf("got %d names starting %v", len(got), got[:min(3, len(got))])
	}
}

// An unchecked plan's stale.functions reach the drain bounded, as a held
// apply's do; decoded strictly: a name twice in one object is no plan, and a
// case variant of "functions" is skipped, never read as it.
func TestAnUncheckedPlanNamesItsFunctions(t *testing.T) {
	plan := func(stale string) PlanResult {
		addonServing(t, []byte(`{"outcomes":[],"current":false,"taken_at":"2026-11-10T09:30:00Z","truncated":false,"stale":`+stale+`}`))
		return Plan(context.Background(), "truenas", []PlanSubject{{Subject: "s"}})
	}
	long := strings.Repeat("x", maxFunctionName+1)
	r := plan(`{"reason":"unchecked","functions":["user.query"," user.query ","","` + long + `","group.query"]}`)
	if r.Outcome != OutcomeSucceeded || r.Stale == nil || !slices.Equal(r.Stale.Functions, []string{"user.query", "group.query"}) {
		t.Fatalf("got %s, stale %+v; want the names, bounded", r.Outcome, r.Stale)
	}
	if r := plan(`{"reason":"unchecked","functions":["user.query"],"functions":["group.query"]}`); r.Outcome != OutcomeIndeterminate {
		t.Fatalf("a name twice is no plan, got %s %+v", r.Outcome, r.Stale)
	}
	if r := plan(`{"reason":"cached","Functions":["user.query"]}`); r.Stale == nil || r.Stale.Functions != nil {
		t.Fatalf("a case variant is not functions, got %+v", r.Stale)
	}
}

// functions is required with unchecked (common/stale.json): an unchecked plan
// naming none, or none left once bounded, is a broken reply, as one that
// will not decode, never a hold on nothing.
func TestAnUncheckedPlanNamingNoFunctionIsBroken(t *testing.T) {
	for _, stale := range []string{`{"reason":"unchecked"}`, `{"reason":"unchecked","functions":[" ",""]}`, `{"reason":"unchecked","Functions":["user.query"]}`} {
		addonServing(t, []byte(`{"outcomes":[],"current":false,"taken_at":"2026-11-10T09:30:00Z","truncated":false,"stale":`+stale+`}`))
		if r := Plan(context.Background(), "truenas", []PlanSubject{{Subject: "s"}}); r.Outcome != OutcomeIndeterminate {
			t.Errorf("%s: got %s; want a broken reply", stale, r.Outcome)
		}
	}
}

// functions is absent with any other reason (the schema's else): decoded as
// the schema reads it, so no other stale carries names.
func TestOnlyAnUncheckedPlanKeepsFunctions(t *testing.T) {
	addonServing(t, []byte(`{"outcomes":[],"current":false,"taken_at":"2026-11-10T09:30:00Z","truncated":false,"stale":{"reason":"cached","functions":["user.query"]}}`))
	if r := Plan(context.Background(), "truenas", []PlanSubject{{Subject: "s"}}); r.Outcome != OutcomeSucceeded || r.Stale == nil || r.Stale.Functions != nil {
		t.Fatalf("got %s, stale %+v; want a cached plan naming nothing", r.Outcome, r.Stale)
	}
}
