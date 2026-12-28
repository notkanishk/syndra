package services

import (
	"context"
	"testing"

	"syndra/internal/addons"
)

// The dashboard's stopped systems are those whose add-on stopped a function,
// for everyone or for one account (VersionCheck.Stopped): a narrowed record
// alone counts; a changed schema alone, or a clean report, does not.
func TestStoppedSystemsAreThoseWithAnObservedRecord(t *testing.T) {
	report, waiting := svcVersionReport, svcWaiting
	t.Cleanup(func() { svcVersionReport, svcWaiting = report, waiting })
	svcWaiting = func(context.Context, string, addons.VersionCheck) (int, map[string]int, error) { return 2, nil, nil }
	record := func(narrowed bool) []addons.ObservedRecord {
		return []addons.ObservedRecord{{Subject: "undertaker", SeenAt: "2026-12-28T08:35:12Z", Narrowed: narrowed}}
	}
	for name, tc := range map[string]struct {
		report addons.VersionCheck
		want   bool
	}{
		"stopped": {addons.VersionCheck{State: addons.CheckUnchanged, Functions: []addons.VersionFunction{
			{Name: "user.update", Verdict: addons.VerdictUnchanged, Observed: record(false)}}}, true},
		"narrowed only": {addons.VersionCheck{State: addons.CheckUnchanged, Functions: []addons.VersionFunction{
			{Name: "user.update", Verdict: addons.VerdictUnchanged, Observed: record(true)}}}, true},
		"schema changed only": {addons.VersionCheck{State: addons.CheckChanged, Functions: []addons.VersionFunction{
			{Name: "user.update", Verdict: "changed"}}}, false},
		"clean": {addons.VersionCheck{State: addons.CheckUnchanged, Functions: []addons.VersionFunction{
			{Name: "user.update", Verdict: addons.VerdictUnchanged}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(addons.InstallForTesting(addons.Registration{Target: "truenas"}, addons.Manifest{Product: "TrueNAS"}))
			svcVersionReport = func(string) addons.VersionCheck { return tc.report }
			got := svcStoppedSystems(context.Background())
			if !tc.want {
				if len(got) != 0 {
					t.Fatalf("listed: %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Target != "truenas" || got[0].Product != "TrueNAS" || got[0].Removals != 2 {
				t.Fatalf("want truenas with its 2 removals: %+v", got)
			}
		})
	}
}
