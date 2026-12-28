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
	if out.Outcome != OutcomeUnreached || !slices.Equal(out.HeldBy, []string{"user.update"}) {
		t.Fatalf("got %s held by %v, want unreached held by [user.update]", out.Outcome, out.HeldBy)
	}
	addonServingStatus(t, http.StatusServiceUnavailable, []byte(`{"type":"urn:syndra:addon:error:TARGET_BUSY","title":"Target busy","status":503,"code":"TARGET_BUSY","retry":"retry_after","details":{"functions":["user.update"],"verdict":"changed"}}`))
	if out := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "s", CallID: "c2", Fingerprint: "f", Desired: fixtureDesired}); out.HeldBy != nil {
		t.Fatalf("only the version code holds by a function, got %v", out.HeldBy)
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
	got := heldFunctions(body)
	if len(got) != maxHeldFunctions || got[0] != "user.update" || got[1] != "f0" || slices.Contains(got, long) {
		t.Fatalf("got %d names starting %v", len(got), got[:min(3, len(got))])
	}
}
