package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"syndra/internal/db"
	"syndra/internal/directory"
	"syndra/internal/models"
)

// resetGovernanceDeps captures and restores all governance/lineage injectable vars.
func resetGovernanceDeps(t *testing.T) {
	t.Helper()
	// The access view carries a third band now, so it makes a third read. Left
	// unstubbed it reaches a nil pool, which would make every test in this file
	// fail for a reason none of them is about.
	defer func() {
		svcAllowancesForSubject = func(context.Context, string) ([]db.Allowance, error) { return nil, nil }
	}()
	// And the revocation count, for the same reason: the indicators now carry
	// it, and left unstubbed it reaches a nil pool.
	origRevocations := svcCountUnconfirmedRevocations
	t.Cleanup(func() { svcCountUnconfirmedRevocations = origRevocations })
	svcCountUnconfirmedRevocations = func(context.Context, []string) (db.UnconfirmedRevocationSummary, error) {
		return db.UnconfirmedRevocationSummary{}, nil
	}
	// And the holds-due count, for the same reason again: the indicators grew a
	// sixth read and an unstubbed one reaches a nil pool, failing every test in
	// this file for a reason none of them is about.
	origHoldsDue := svcAllowancesDueForReview
	t.Cleanup(func() { svcAllowancesDueForReview = origHoldsDue })
	svcAllowancesDueForReview = func(context.Context) ([]db.Allowance, error) { return nil, nil }
	// And the unconfirmed add-on changes, the seventh read.
	origUnconfirmed := svcCountUnresolvedAddonOperations
	t.Cleanup(func() { svcCountUnresolvedAddonOperations = origUnconfirmed })
	svcCountUnresolvedAddonOperations = func(context.Context, time.Duration, db.Hold) (map[string]int, error) {
		return map[string]int{}, nil
	}
	// And the automatic retries, the eighth.
	origRetries := svcCountRetries
	t.Cleanup(func() { svcCountRetries = origRetries })
	svcCountRetries = func(context.Context, string) (map[string]int, map[string]int, error) { return nil, nil, nil }
	// And the observation store, same reason again: the access view now reports
	// what Zitadel holds beside what was decided. The default is the honest one
	// — nothing has ever been observed — so a test that says nothing about the
	// store gets "not checked yet" rather than a fabricated zero.
	origObs, origObsGrants := svcLatestOrgObservation, svcObservedGrantsFor
	t.Cleanup(func() { svcLatestOrgObservation, svcObservedGrantsFor = origObs, origObsGrants })
	svcLatestOrgObservation = func(context.Context) (db.Observation, error) {
		return db.Observation{}, db.ErrNoObservation
	}
	svcObservedGrantsFor = func(context.Context, string) ([]db.ObservedGrant, error) { return nil, nil }
	// And what has been recorded and not yet sent, same reason again: the
	// access view marks each source with whether its grant has actually been
	// delivered, and that read is one more nil pool away.
	origPending := svcPendingDeliveries
	t.Cleanup(func() { svcPendingDeliveries = origPending })
	svcPendingDeliveries = func(context.Context, string) ([]db.PendingDelivery, error) { return nil, nil }
	// And the merge-finding count, same reason again: the summary counts the
	// differences a reconciliation was not entitled to resolve, and an unstubbed
	// count reaches a nil pool.
	origFindings := svcCountMergeFindings
	t.Cleanup(func() { svcCountMergeFindings = origFindings })
	svcCountMergeFindings = func(context.Context) int { return 0 }
	// And the unreconciled-target read the summary grew, same reason again.
	origUnreconciled := svcGetUnreconciledTargets
	t.Cleanup(func() { svcGetUnreconciledTargets = origUnreconciled })
	svcGetUnreconciledTargets = func(context.Context) ([]models.UnreconciledTarget, error) { return nil, nil }
	// And the unconfirmed-write read the summary grew, same reason again.
	origUnconfirmedWrites := svcGetUnconfirmedWrites
	t.Cleanup(func() { svcGetUnconfirmedWrites = origUnconfirmedWrites })
	svcGetUnconfirmedWrites = func(context.Context) (models.UnconfirmedWriteSummary, error) {
		return models.UnconfirmedWriteSummary{}, nil
	}
	origGetRequests := svcGetAccessRequests
	origGetExpiring := svcGetExpiringDirectGrants
	origGetAllBundles := svcGetAllBundles
	origGetBundlesForUser := svcGetBundlesForUser
	origHolderCounts := svcGetBundleHolderCounts
	svcGetBundleHolderCounts = func(context.Context) (map[string]int, error) { return map[string]int{}, nil }
	t.Cleanup(func() { svcGetBundleHolderCounts = origHolderCounts })
	origGetRolesForBundle := svcGetRolesForBundle
	origGiven := svcGetBundleRolesGiven
	t.Cleanup(func() { svcGetBundleRolesGiven = origGiven })
	svcGetBundleRolesGiven = func(context.Context) (map[string][]models.BundleRole, error) { return nil, nil }
	origUserBundleRoles := svcGetUserBundleRolesGrouped
	origGetDirectGrants := svcGetDirectGrantsForUser
	origGetRules := svcGetActiveMappingRules
	origCount := svcCountPendingPropagations
	origReachable := svcZitadelReachable
	origCountDrift := svcCountPendingDrift
	origTopDrift := svcGetTopDrift
	origAllowances := svcAllowancesForSubject
	t.Cleanup(func() {
		svcAllowancesForSubject = origAllowances
		svcGetAccessRequests = origGetRequests
		svcGetExpiringDirectGrants = origGetExpiring
		svcGetAllBundles = origGetAllBundles
		svcGetBundlesForUser = origGetBundlesForUser
		svcGetRolesForBundle = origGetRolesForBundle
		svcGetUserBundleRolesGrouped = origUserBundleRoles
		svcGetDirectGrantsForUser = origGetDirectGrants
		svcGetActiveMappingRules = origGetRules
		svcCountPendingPropagations = origCount
		svcZitadelReachable = origReachable
		svcCountPendingDrift = origCountDrift
		svcGetTopDrift = origTopDrift
	})

	// Default: this person holds nothing through any bundle. Version-aware
	// resolution is the path every closure now takes, so a harness that left it
	// pointing at the real database would fail on the pool, not on the case.
	svcGetUserBundleRolesGrouped = func(context.Context, string) (map[string][]models.BundleRole, error) {
		return nil, nil
	}
	// Safe baseline so Governance() tests don't hit the nil PG pool / MgmtClient
	// via the pending-propagation/drift summary blocks. Tests override as needed.
	svcCountPendingPropagations = func(context.Context) (int, error) { return 0, nil }
	svcZitadelReachable = func(context.Context) bool { return false }
	svcCountPendingDrift = func(context.Context) (int, error) { return 0, nil }
	svcGetTopDrift = func(context.Context, int) ([]models.DriftItem, error) { return nil, nil }
}

// --- Governance tests ---

func TestGovernance_NilSafeCollections(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetAccessRequests = func(ctx context.Context, status string) ([]models.AccessRequest, error) {
		return nil, nil
	}
	svcGetExpiringDirectGrants = func(ctx context.Context, within time.Duration) ([]models.DirectGrant, error) {
		return nil, nil
	}
	svcGetAllBundles = func(ctx context.Context) ([]models.Bundle, error) {
		return []models.Bundle{}, nil
	}
	svcGetBundlesForUser = func(ctx context.Context, userID string) ([]models.Bundle, error) {
		return nil, nil
	}
	svcGetUserBundleRolesGrouped = func(ctx context.Context, userID string) (map[string][]models.BundleRole, error) {
		return nil, nil
	}
	svcGetRolesForBundle = func(ctx context.Context, bundleID string) ([]models.BundleRole, error) {
		return nil, nil
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify nil-safety by marshaling to JSON — nil slices serialize as "null"
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("failed to marshal summary: %v", err)
	}
	body := string(data)
	if strings.Contains(body, `"pending_requests":null`) {
		t.Fatalf("PendingRequests serialized as null: %s", body)
	}
	if strings.Contains(body, `"expiring_grants":null`) {
		t.Fatalf("ExpiringGrants serialized as null: %s", body)
	}
}

func TestGovernance_PendingCountMatchesSliceLength(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetAccessRequests = func(ctx context.Context, status string) ([]models.AccessRequest, error) {
		return []models.AccessRequest{
			{ID: "r1", Status: "pending"},
			{ID: "r2", Status: "pending"},
			{ID: "r3", Status: "pending"},
		}, nil
	}
	svcGetExpiringDirectGrants = func(ctx context.Context, within time.Duration) ([]models.DirectGrant, error) {
		return []models.DirectGrant{}, nil
	}
	svcGetAllBundles = func(ctx context.Context) ([]models.Bundle, error) {
		return []models.Bundle{}, nil
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(summary.PendingRequests) != 3 {
		t.Fatalf("expected 3 pending requests, got %d", len(summary.PendingRequests))
	}
}

func TestGovernance_PendingPropagationBlock(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetAccessRequests = func(context.Context, string) ([]models.AccessRequest, error) { return nil, nil }
	svcGetExpiringDirectGrants = func(context.Context, time.Duration) ([]models.DirectGrant, error) { return nil, nil }
	svcGetAllBundles = func(context.Context) ([]models.Bundle, error) { return []models.Bundle{}, nil }
	svcCountPendingPropagations = func(context.Context) (int, error) { return 4, nil }
	svcZitadelReachable = func(context.Context) bool { return true }

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if summary.PendingPropagation.Count != 4 || !summary.PendingPropagation.ZitadelReachable {
		t.Fatalf("unexpected pending_propagation block: %+v", summary.PendingPropagation)
	}
}

func TestGovernance_PendingPropagationCountErrorDegradesToZero(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetAccessRequests = func(context.Context, string) ([]models.AccessRequest, error) { return nil, nil }
	svcGetExpiringDirectGrants = func(context.Context, time.Duration) ([]models.DirectGrant, error) { return nil, nil }
	svcGetAllBundles = func(context.Context) ([]models.Bundle, error) { return []models.Bundle{}, nil }
	svcCountPendingPropagations = func(context.Context) (int, error) { return 0, context.DeadlineExceeded }
	svcZitadelReachable = func(context.Context) bool { return false }

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("a count error must NOT fail the whole summary: %v", err)
	}
	if summary.PendingPropagation.Count != 0 {
		t.Fatalf("count error must degrade to 0, got %d", summary.PendingPropagation.Count)
	}
}

func TestGovernance_UnusedBundleHintGenerated(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetAccessRequests = func(ctx context.Context, status string) ([]models.AccessRequest, error) {
		return []models.AccessRequest{}, nil
	}
	svcGetExpiringDirectGrants = func(ctx context.Context, within time.Duration) ([]models.DirectGrant, error) {
		return []models.DirectGrant{}, nil
	}
	svcGetAllBundles = func(ctx context.Context) ([]models.Bundle, error) {
		return []models.Bundle{{ID: "b1", Name: "Orphan Bundle"}}, nil
	}
	svcGetBundlesForUser = func(ctx context.Context, userID string) ([]models.Bundle, error) {
		// No users are assigned to any bundle.
		return []models.Bundle{}, nil
	}
	svcGetRolesForBundle = func(ctx context.Context, bundleID string) ([]models.BundleRole, error) {
		return []models.BundleRole{}, nil
	}
	svcGetUserBundleRolesGrouped = func(ctx context.Context, userID string) (map[string][]models.BundleRole, error) {
		grouped := map[string][]models.BundleRole{}
		for _, r := range []models.BundleRole{} {
			grouped[r.BundleID] = append(grouped[r.BundleID], r)
		}
		return grouped, nil
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	hasUnusedHint := false
	for _, hint := range summary.CleanupHints {
		if strings.Contains(hint, "Orphan Bundle") {
			hasUnusedHint = true
			break
		}
	}
	if !hasUnusedHint {
		t.Fatalf("expected cleanup hint for unused bundle, got hints: %v", summary.CleanupHints)
	}
}

// --- ExplainUserAccess / lineage tests ---

func TestExplainUserAccess_NilSafeCollections(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetDirectGrantsForUser = func(ctx context.Context, userID string, includeExpired bool) ([]models.DirectGrant, error) {
		return nil, nil
	}
	svcGetBundlesForUser = func(ctx context.Context, userID string) ([]models.Bundle, error) {
		return nil, nil
	}
	svcGetActiveMappingRules = func(ctx context.Context) ([]models.MappingRule, error) {
		return nil, nil
	}
	svcGetUserBundleRolesGrouped = func(ctx context.Context, userID string) (map[string][]models.BundleRole, error) {
		return nil, nil
	}
	svcGetRolesForBundle = func(ctx context.Context, bundleID string) ([]models.BundleRole, error) {
		return nil, nil
	}

	view, err := ExplainUserAccess(context.Background(), "dev_admin")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Bundles == nil {
		t.Fatalf("Bundles should not be nil")
	}
	for _, proj := range view.Projects {
		if proj.SourceRoles == nil {
			t.Fatalf("SourceRoles should not be nil for project %s", proj.ProjectID)
		}
		if proj.DerivedRoles == nil {
			t.Fatalf("DerivedRoles should not be nil for project %s", proj.ProjectID)
		}
	}
}

func TestExplainUserAccess_SourceVsDerivedLabeling(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetDirectGrantsForUser = func(ctx context.Context, userID string, includeExpired bool) ([]models.DirectGrant, error) {
		return []models.DirectGrant{
			{UserID: userID, ProjectID: "p1", RoleKey: "r1"},
		}, nil
	}
	svcGetBundlesForUser = func(ctx context.Context, userID string) ([]models.Bundle, error) {
		return []models.Bundle{}, nil
	}
	svcGetActiveMappingRules = func(ctx context.Context) ([]models.MappingRule, error) {
		return []models.MappingRule{
			{ID: "rule-1", SourceProject: "p1", SourceRole: "r1", TargetProject: "p2", TargetRole: "r2"},
		}, nil
	}
	svcGetUserBundleRolesGrouped = func(ctx context.Context, userID string) (map[string][]models.BundleRole, error) {
		return nil, nil
	}
	svcGetRolesForBundle = func(ctx context.Context, bundleID string) ([]models.BundleRole, error) {
		return nil, nil
	}

	view, err := ExplainUserAccess(context.Background(), "dev_admin")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var p1Bucket, p2Bucket *models.ProjectAccessView
	for i := range view.Projects {
		switch view.Projects[i].ProjectID {
		case "p1":
			p1Bucket = &view.Projects[i]
		case "p2":
			p2Bucket = &view.Projects[i]
		}
	}

	if p1Bucket == nil {
		t.Fatalf("expected project p1 in view")
	}
	if p2Bucket == nil {
		t.Fatalf("expected project p2 in view (from derived rule)")
	}

	if len(p1Bucket.SourceRoles) == 0 || p1Bucket.SourceRoles[0].RoleKey != "r1" {
		t.Fatalf("expected p1:r1 in SourceRoles, got %v", p1Bucket.SourceRoles)
	}
	if !p1Bucket.SourceRoles[0].IsSource {
		t.Fatalf("expected p1:r1 IsSource=true")
	}

	if len(p2Bucket.DerivedRoles) == 0 || p2Bucket.DerivedRoles[0].RoleKey != "r2" {
		t.Fatalf("expected p2:r2 in DerivedRoles, got %v", p2Bucket.DerivedRoles)
	}
	if p2Bucket.DerivedRoles[0].IsSource {
		t.Fatalf("expected p2:r2 IsSource=false")
	}
}

func TestExplainUserAccess_BundleGrantLabeled(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetDirectGrantsForUser = func(ctx context.Context, userID string, includeExpired bool) ([]models.DirectGrant, error) {
		return []models.DirectGrant{}, nil
	}
	svcGetBundlesForUser = func(ctx context.Context, userID string) ([]models.Bundle, error) {
		return []models.Bundle{{ID: "b1", Name: "Engineering", PinnedVersion: 2}}, nil
	}
	// What this person gets from b1 comes from the version they are pinned to,
	// not from the bundle's working copy.
	svcGetUserBundleRolesGrouped = func(ctx context.Context, userID string) (map[string][]models.BundleRole, error) {
		return map[string][]models.BundleRole{
			"b1": {{BundleID: "b1", ProjectID: "p1", RoleKey: "r1"}},
		}, nil
	}
	svcGetActiveMappingRules = func(ctx context.Context) ([]models.MappingRule, error) {
		return []models.MappingRule{}, nil
	}

	view, err := ExplainUserAccess(context.Background(), "dev_admin")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var p1Bucket *models.ProjectAccessView
	for i := range view.Projects {
		if view.Projects[i].ProjectID == "p1" {
			p1Bucket = &view.Projects[i]
			break
		}
	}
	if p1Bucket == nil {
		t.Fatalf("expected project p1 in view")
	}
	if len(p1Bucket.SourceRoles) == 0 {
		t.Fatalf("expected bundle-assigned role in SourceRoles")
	}
	role := p1Bucket.SourceRoles[0]
	if role.RoleKey != "r1" {
		t.Fatalf("expected r1, got %s", role.RoleKey)
	}
	if len(role.Reasons) == 0 || role.Reasons[0].Kind != "bundle" {
		t.Fatalf("expected reason kind=bundle, got %v", role.Reasons)
	}
}

func TestExplainUserAccess_UnknownUser_ReturnsError(t *testing.T) {
	resetGovernanceDeps(t)

	_, err := ExplainUserAccess(context.Background(), "user-does-not-exist-xyz")
	if err == nil {
		t.Fatalf("expected error for unknown user, got nil")
	}
}

func TestExplainUserAccess_MultiHopDerivation(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetDirectGrantsForUser = func(ctx context.Context, userID string, includeExpired bool) ([]models.DirectGrant, error) {
		return []models.DirectGrant{
			{UserID: userID, ProjectID: "p1", RoleKey: "r1"},
		}, nil
	}
	svcGetBundlesForUser = func(ctx context.Context, userID string) ([]models.Bundle, error) {
		return []models.Bundle{}, nil
	}
	svcGetActiveMappingRules = func(ctx context.Context) ([]models.MappingRule, error) {
		return []models.MappingRule{
			{ID: "rule-1", SourceProject: "p1", SourceRole: "r1", TargetProject: "p2", TargetRole: "r2"},
			{ID: "rule-2", SourceProject: "p2", SourceRole: "r2", TargetProject: "p3", TargetRole: "r3"},
		}, nil
	}
	svcGetRolesForBundle = func(ctx context.Context, bundleID string) ([]models.BundleRole, error) {
		return nil, nil
	}

	view, err := ExplainUserAccess(context.Background(), "dev_admin")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	foundP3 := false
	for _, proj := range view.Projects {
		if proj.ProjectID == "p3" {
			for _, role := range proj.DerivedRoles {
				if role.RoleKey == "r3" {
					foundP3 = true
				}
			}
		}
	}
	if !foundP3 {
		t.Fatalf("expected p3:r3 in derived roles after multi-hop, got projects: %v", view.Projects)
	}
}

func TestUpsertRoleDeduplicatesReason(t *testing.T) {
	roleMap := map[roleKey]*models.EffectiveRole{}
	key := roleKey{projectID: "p1", roleKey: "admin"}
	reason := models.RoleReason{
		Kind:        "bundle",
		Description: "Given by bundle Engineering",
		BundleID:    "b1",
		BundleName:  "Engineering",
	}

	ctx := context.Background()
	firstAdded := upsertRole(ctx, roleMap, key, true, reason)
	secondAdded := upsertRole(ctx, roleMap, key, true, reason)

	if !firstAdded {
		t.Fatalf("expected first insert to add role")
	}
	if secondAdded {
		t.Fatalf("expected duplicate reason to be ignored")
	}

	current := roleMap[key]
	if current == nil {
		t.Fatalf("expected role to exist after insert")
	}
	if len(current.Reasons) != 1 {
		t.Fatalf("expected exactly one reason, got %d", len(current.Reasons))
	}
	if !current.IsSource {
		t.Fatalf("expected source flag to remain true")
	}
}

// namedProjectDirectory resolves ProjectName to a real name rather than the
// snapshot fixture's always-echo-the-id behavior, so a test can exercise the
// "actually resolved" branch of upsertRole's honesty check.
type namedProjectDirectory struct {
	snapshotFixtureDirectory
	name string
}

func (d *namedProjectDirectory) ProjectName(context.Context, string) (string, bool, error) {
	return d.name, d.name != "", nil
}

// A project id the directory cannot name reads as a fallback, not a name —
// upsertRole must say so via ProjectNameResolved rather than only handing
// back a string indistinguishable from a real one.
func TestUpsertRoleHonestWhenProjectNameUnresolved(t *testing.T) {
	orig := directory.Default
	directory.Default = &snapshotFixtureDirectory{}
	t.Cleanup(func() { directory.Default = orig })

	roleMap := map[roleKey]*models.EffectiveRole{}
	key := roleKey{projectID: "382075332397630470", roleKey: "admin"}
	upsertRole(context.Background(), roleMap, key, true, models.RoleReason{Kind: "direct"})

	role := roleMap[key]
	if role == nil {
		t.Fatalf("expected role to be inserted")
	}
	if role.ProjectName != "" {
		t.Fatalf("an unresolved project has no name, never its id; got %q", role.ProjectName)
	}
	if role.ProjectNameResolved {
		t.Fatalf("expected ProjectNameResolved=false when the directory only echoed the id back")
	}
}

func TestUpsertRoleMarksProjectNameResolved(t *testing.T) {
	orig := directory.Default
	directory.Default = &namedProjectDirectory{name: "Laser Lab"}
	t.Cleanup(func() { directory.Default = orig })

	roleMap := map[roleKey]*models.EffectiveRole{}
	key := roleKey{projectID: "pLaser", roleKey: "admin"}
	upsertRole(context.Background(), roleMap, key, true, models.RoleReason{Kind: "direct"})

	role := roleMap[key]
	if role == nil {
		t.Fatalf("expected role to be inserted")
	}
	if role.ProjectName != "Laser Lab" {
		t.Fatalf("expected resolved name, got %q", role.ProjectName)
	}
	if !role.ProjectNameResolved {
		t.Fatalf("expected ProjectNameResolved=true when the directory names the project")
	}
}

// --- accessSnapshot tests (B3) -------------------------------------------
//
// snapshotFixtureDirectory is a Source implementation that returns a fixed
// number of users, applications, and projects (and minimal role/app metadata)
// so call-count assertions on collectUserRoles are deterministic regardless
// of the live or demo seed catalog.
type snapshotFixtureDirectory struct {
	users []models.UserProfile
	apps  []models.ApplicationCatalog
	projs []models.ProjectCatalog
}

func (d *snapshotFixtureDirectory) Users(context.Context) ([]models.UserProfile, error) {
	return d.users, nil
}
func (d *snapshotFixtureDirectory) FindUser(_ context.Context, id string) (models.UserProfile, bool, error) {
	for _, u := range d.users {
		if u.ID == id {
			return u, true, nil
		}
	}
	return models.UserProfile{}, false, nil
}
func (d *snapshotFixtureDirectory) Projects(context.Context) ([]models.ProjectCatalog, error) {
	return d.projs, nil
}
func (d *snapshotFixtureDirectory) FindProject(_ context.Context, id string) (models.ProjectCatalog, bool, error) {
	for _, p := range d.projs {
		if p.ID == id {
			return p, true, nil
		}
	}
	return models.ProjectCatalog{}, false, nil
}
func (d *snapshotFixtureDirectory) Applications(context.Context) ([]models.ApplicationCatalog, error) {
	return d.apps, nil
}
func (d *snapshotFixtureDirectory) FindApplication(_ context.Context, id string) (models.ApplicationCatalog, bool, error) {
	for _, a := range d.apps {
		if a.ID == id {
			return a, true, nil
		}
	}
	return models.ApplicationCatalog{}, false, nil
}
func (d *snapshotFixtureDirectory) RoleKeysForProject(context.Context, string) ([]string, error) {
	return nil, nil
}
func (d *snapshotFixtureDirectory) ProjectName(_ context.Context, id string) (string, bool, error) {
	return "", false, nil
}
func (d *snapshotFixtureDirectory) Tag() string              { return "snapshot-fixture" }
func (d *snapshotFixtureDirectory) InvalidateProject(string) {}

// setupSnapshotTestFixtures swaps directory.Default for a fixture source
// seeded with the requested number of users, apps, and projects; neutralises
// every service-layer DB injectable that views.go consults; and restores
// originals via t.Cleanup. Returns nothing — tests configure collectUserRolesHook
// themselves after calling this helper.
func setupSnapshotTestFixtures(t *testing.T, numUsers, numApps, numProjects int) {
	t.Helper()
	resetGovernanceDeps(t)

	users := make([]models.UserProfile, 0, numUsers)
	for i := 0; i < numUsers; i++ {
		users = append(users, models.UserProfile{ID: fmt.Sprintf("u%d", i), Name: fmt.Sprintf("User %d", i)})
	}
	projs := make([]models.ProjectCatalog, 0, numProjects)
	for i := 0; i < numProjects; i++ {
		projs = append(projs, models.ProjectCatalog{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("Project %d", i)})
	}
	apps := make([]models.ApplicationCatalog, 0, numApps)
	for i := 0; i < numApps; i++ {
		apps = append(apps, models.ApplicationCatalog{
			ID:        fmt.Sprintf("a%d", i),
			Name:      fmt.Sprintf("App %d", i),
			ProjectID: fmt.Sprintf("p%d", i%max1(numProjects)),
		})
	}

	origDir := directory.Default
	directory.Default = &snapshotFixtureDirectory{users: users, apps: apps, projs: projs}
	t.Cleanup(func() { directory.Default = origDir })

	// The apps list reads each project's claim shapes: none, so every app is
	// on the built-in default.
	origProfile, origShapes := svcGetClaimProfile, svcLatestClaimShapes
	t.Cleanup(func() { svcGetClaimProfile, svcLatestClaimShapes = origProfile, origShapes })
	svcGetClaimProfile = func(context.Context, string) (db.ClaimProfileRow, bool, error) {
		return db.ClaimProfileRow{}, false, nil
	}
	svcLatestClaimShapes = func(context.Context, string) ([]db.ClaimShapeVersion, error) { return nil, nil }

	svcGetDirectGrantsForUser = func(context.Context, string, bool) ([]models.DirectGrant, error) {
		return nil, nil
	}
	svcGetBundlesForUser = func(context.Context, string) ([]models.Bundle, error) {
		return nil, nil
	}
	svcGetRolesForBundle = func(context.Context, string) ([]models.BundleRole, error) {
		return nil, nil
	}
	svcGetActiveMappingRules = func(context.Context) ([]models.MappingRule, error) {
		return nil, nil
	}
	svcGetAllBundles = func(context.Context) ([]models.Bundle, error) {
		return nil, nil
	}
	svcGetAllDirectGrants = func(context.Context, bool) ([]models.DirectGrant, error) {
		return nil, nil
	}
	svcGetAccessRequests = func(context.Context, string) ([]models.AccessRequest, error) {
		return nil, nil
	}
	svcGetExpiringDirectGrants = func(context.Context, time.Duration) ([]models.DirectGrant, error) {
		return nil, nil
	}
	// ListProjects now counts roles that exist (catalog union), not roles with
	// holders — same two bulk reads GlobalRoleCatalog makes. Tests override
	// these when a case needs a project to have roles.
	svcDbGetAllLocalRoles = func(context.Context) ([]models.Role, error) {
		return nil, nil
	}
	svcDbGetAllReferencedRoleKeys = func(context.Context) ([][2]string, error) {
		return nil, nil
	}
	// Nothing has ever been observed by default — the "not checked yet" case,
	// not zero. Individual tests override these when a case needs a covering
	// sweep to exist.
	svcLatestOrgObservation = func(context.Context) (db.Observation, error) {
		return db.Observation{}, db.ErrNoObservation
	}
	svcObservedGrantsFor = func(context.Context, string) ([]db.ObservedGrant, error) {
		return nil, nil
	}
}

func max1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

func TestListApplications_CollectsUserRolesExactlyOncePerUser(t *testing.T) {
	setupSnapshotTestFixtures(t, 3, 5, 1)

	var calls int
	origCollect := collectUserRolesHook
	collectUserRolesHook = func(ctx context.Context, userID string) (map[roleKey]*models.EffectiveRole, []models.Bundle, error) {
		calls++
		return origCollect(ctx, userID)
	}
	t.Cleanup(func() { collectUserRolesHook = origCollect })

	if _, err := ListApplications(context.Background()); err != nil {
		t.Fatalf("ListApplications: %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected collectUserRoles called exactly 3 times (once per user); got %d", calls)
	}
}

// TestListProjects_RoleCountMatchesRoleCatalog pins the fix for the
// "0 roles" / "3 roles" contradiction: /projects and a project's own detail
// page (which reads GlobalRoleCatalog) must count the same roles for the
// same project, because both surfaces render the word "roles" as roles that
// exist, not roles somebody currently holds.
func TestListProjects_RoleCountMatchesRoleCatalog(t *testing.T) {
	setupSnapshotTestFixtures(t, 1, 0, 1)

	// Two roles exist on p0; nobody holds either — collectUserRolesHook sees
	// no grants, no bundles, no rules for this user, so HolderCounts is empty.
	svcDbGetAllLocalRoles = func(context.Context) ([]models.Role, error) {
		return []models.Role{
			{ProjectID: "p0", RoleKey: "trained"},
			{ProjectID: "p0", RoleKey: "lead"},
		}, nil
	}
	// Only GlobalRoleCatalog reads usage counts; ListProjects doesn't need
	// them for "does this role exist", so this stub is local to this test.
	origUsage := svcDbGetRoleUsageCounts
	t.Cleanup(func() { svcDbGetRoleUsageCounts = origUsage })
	svcDbGetRoleUsageCounts = func(context.Context) (map[string]db.RoleUsage, error) {
		return map[string]db.RoleUsage{}, nil
	}

	summaries, err := ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	catalog, err := GlobalRoleCatalog(context.Background())
	if err != nil {
		t.Fatalf("GlobalRoleCatalog: %v", err)
	}

	var listCount, catalogCount int
	for _, s := range summaries {
		if s.Project.ID == "p0" {
			listCount = len(s.RoleKeys)
		}
	}
	for _, r := range catalog {
		if r.ProjectID == "p0" {
			catalogCount++
		}
	}

	if listCount != 2 {
		t.Fatalf("ListProjects p0 role count = %d, want 2", listCount)
	}
	if listCount != catalogCount {
		t.Fatalf("ListProjects counted %d roles for p0, GlobalRoleCatalog counted %d — same project, same word, different answer", listCount, catalogCount)
	}
}

// TestListProjects_RolesWithNoHoldersAreStillGrantable pins the false empty
// state: a project whose roles exist but nobody holds yet is not the same
// fact as a project with nothing to grant, and must not render as one.
func TestListProjects_RolesWithNoHoldersAreStillGrantable(t *testing.T) {
	setupSnapshotTestFixtures(t, 1, 0, 1)

	svcDbGetAllLocalRoles = func(context.Context) ([]models.Role, error) {
		return []models.Role{{ProjectID: "p0", RoleKey: "trained"}}, nil
	}

	summaries, err := ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}

	var found bool
	for _, s := range summaries {
		if s.Project.ID != "p0" {
			continue
		}
		found = true
		if s.MemberCount != 0 {
			t.Fatalf("expected no holders for p0, got MemberCount=%d", s.MemberCount)
		}
		if len(s.RoleKeys) == 0 {
			t.Fatalf("p0 has a role nobody holds yet, but RoleKeys is empty — this is the false \"nothing here can be granted\" state")
		}
	}
	if !found {
		t.Fatalf("p0 not found in ListProjects result")
	}
}

func TestListProjects_CollectsUserRolesExactlyOncePerUser(t *testing.T) {
	setupSnapshotTestFixtures(t, 3, 5, 4)

	var calls int
	origCollect := collectUserRolesHook
	collectUserRolesHook = func(ctx context.Context, userID string) (map[roleKey]*models.EffectiveRole, []models.Bundle, error) {
		calls++
		return origCollect(ctx, userID)
	}
	t.Cleanup(func() { collectUserRolesHook = origCollect })

	if _, err := ListProjects(context.Background()); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 calls (once per user); got %d", calls)
	}
}

// 8.12 — an unread band must not look like "no carve-outs". Empty and unread
// are identical to a surface, and one of them means this person is suspended
// from something the view cannot show.
func TestAnUnreadableAllowanceBandIsSaidOutLoudInTheView(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetDirectGrantsForUser = func(context.Context, string, bool) ([]models.DirectGrant, error) { return nil, nil }
	svcGetBundlesForUser = func(context.Context, string) ([]models.Bundle, error) { return nil, nil }
	svcGetActiveMappingRules = func(context.Context) ([]models.MappingRule, error) { return nil, nil }
	svcGetUserBundleRolesGrouped = func(context.Context, string) (map[string][]models.BundleRole, error) { return nil, nil }
	svcAllowancesForSubject = func(context.Context, string) ([]db.Allowance, error) {
		return nil, fmt.Errorf("db down")
	}

	svcGetRolesForBundle = func(context.Context, string) ([]models.BundleRole, error) { return nil, nil }

	view, err := ExplainUserAccess(context.Background(), "dev_admin")
	if err != nil {
		// The view still renders: one unreadable band must not deny an operator
		// the rest of somebody's access.
		t.Fatalf("the view must still be produced: %v", err)
	}
	var said bool
	for _, hint := range view.CleanupHints {
		if strings.Contains(hint, "Carve-outs could not be read") {
			said = true
		}
	}
	if !said {
		t.Fatalf("the view must say the band is incomplete: %v", view.CleanupHints)
	}
	if view.Allowances == nil {
		t.Error("and the band must be a list rather than nil, so a surface renders empty rather than crashing")
	}
}

// A target Syndra has not been able to read reaches the governance summary.
//
// The whole point is that its absence is indistinguishable from good news. A
// nightly sweep that has not reached a target for a week produces no drift
// findings for it, and a drift count of zero beside a silent target reads as "a
// quiet week" on every surface an operator opens. The record existed and was
// written correctly; nothing read it back.
func TestGovernanceReportsTargetsItCannotVouchFor(t *testing.T) {
	resetGovernanceDeps(t)
	stubGovernanceReads(t)

	since := time.Now().Add(-7 * 24 * time.Hour)
	seen := since.Add(-time.Hour)
	svcGetUnreconciledTargets = func(context.Context) ([]models.UnreconciledTarget, error) {
		return []models.UnreconciledTarget{{
			Target: "truenas", Since: since, LastSeen: &seen,
			Reason: "addon truenas: dial tcp: connect: connection refused",
		}}, nil
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.UnreconciledTargets) != 1 {
		t.Fatalf("expected the unreadable target to be reported, got %+v", summary.UnreconciledTargets)
	}
	got := summary.UnreconciledTargets[0]
	if got.Target != "truenas" || !got.Since.Equal(since) {
		t.Errorf("row does not carry the target and the age it is owed: %+v", got)
	}
	// The reason travels, because "unreachable" and "answered but refused the
	// read" send an operator to different machines.
	if got.Reason == "" {
		t.Error("the reason for the outage was dropped")
	}
}

// A failed read of that record degrades to empty rather than failing the
// summary — but it must not be silent, because empty here MEANS "nothing is
// unreadable", which is the exact false quiet this field exists to break.
func TestGovernanceSurvivesAFailedUnreconciledRead(t *testing.T) {
	resetGovernanceDeps(t)
	stubGovernanceReads(t)

	svcGetUnreconciledTargets = func(context.Context) ([]models.UnreconciledTarget, error) {
		return nil, errors.New("the reconciliation table is unavailable")
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("a failed read must not take the summary down: %v", err)
	}
	if summary.UnreconciledTargets == nil {
		t.Fatal("the field must serialise as [] rather than null")
	}
}

// A write Zitadel accepted that no read has since observed, old enough to be a
// finding, must reach the summary with its count agreeing with the list —
// exactly the property `one-truth-many-checks` requires: nothing computes the
// count from anything but the same rows the surface renders.
func TestGovernanceReportsUnconfirmedWrites(t *testing.T) {
	resetGovernanceDeps(t)
	stubGovernanceReads(t)

	appliedAt := time.Now().Add(-45 * time.Minute)
	svcGetUnconfirmedWrites = func(context.Context) (models.UnconfirmedWriteSummary, error) {
		row := models.UnconfirmedWrite{
			ID: "outbox-1", OpType: "grant", UserID: "u1", ProjectID: "p1",
			RoleKeys: []string{"member"}, AppliedAt: appliedAt,
		}
		return models.UnconfirmedWriteSummary{Count: 1, Top: []models.UnconfirmedWrite{row}}, nil
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if summary.UnconfirmedWrites.Count != 1 {
		t.Fatalf("expected count 1, got %d", summary.UnconfirmedWrites.Count)
	}
	if len(summary.UnconfirmedWrites.Top) != summary.UnconfirmedWrites.Count {
		t.Fatalf("count %d disagrees with the list it is supposed to describe: %+v",
			summary.UnconfirmedWrites.Count, summary.UnconfirmedWrites.Top)
	}
	got := summary.UnconfirmedWrites.Top[0]
	if got.ID != "outbox-1" || !got.AppliedAt.Equal(appliedAt) {
		t.Errorf("row does not carry the write it is reporting on: %+v", got)
	}
}

// A failed read degrades to empty rather than failing the whole summary —
// mirrors TestGovernanceSurvivesAFailedUnreconciledRead. An empty result here
// must read as "nothing is old enough to be a finding", never as a fault.
func TestGovernanceSurvivesAFailedUnconfirmedWriteRead(t *testing.T) {
	resetGovernanceDeps(t)
	stubGovernanceReads(t)

	svcGetUnconfirmedWrites = func(context.Context) (models.UnconfirmedWriteSummary, error) {
		return models.UnconfirmedWriteSummary{}, errors.New("the outbox table is unavailable")
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("a failed read must not take the summary down: %v", err)
	}
	if summary.UnconfirmedWrites.Count != 0 {
		t.Fatalf("a failed read must degrade to zero, got %d", summary.UnconfirmedWrites.Count)
	}
	if summary.UnconfirmedWrites.Top == nil {
		t.Fatal("the field must serialise as [] rather than null")
	}
}

// stubGovernanceReads fills in the reads Governance makes that these two tests
// are not about.
func stubGovernanceReads(t *testing.T) {
	t.Helper()
	svcGetAccessRequests = func(context.Context, string) ([]models.AccessRequest, error) { return nil, nil }
	svcGetExpiringDirectGrants = func(context.Context, time.Duration) ([]models.DirectGrant, error) {
		return nil, nil
	}
	svcGetAllBundles = func(context.Context) ([]models.Bundle, error) { return []models.Bundle{}, nil }
	svcGetBundlesForUser = func(context.Context, string) ([]models.Bundle, error) { return nil, nil }
	svcGetUserBundleRolesGrouped = func(context.Context, string) (map[string][]models.BundleRole, error) {
		return nil, nil
	}
	svcGetRolesForBundle = func(context.Context, string) ([]models.BundleRole, error) { return nil, nil }
}

// The count that keeps a finding from sitting behind a page saying nothing
// needs a person.
//
// Beside the drift count and not inside it: drift is access nobody can explain,
// and a merge finding is a disagreement everybody can explain and nobody has
// decided. Summing them would make one number that answers neither question.
func TestGovernance_CountsStandingMergeFindings(t *testing.T) {
	resetGovernanceDeps(t)
	svcCountMergeFindings = func(context.Context) int { return 3 }
	svcGetAccessRequests = func(context.Context, string) ([]models.AccessRequest, error) { return nil, nil }
	svcGetExpiringDirectGrants = func(context.Context, time.Duration) ([]models.DirectGrant, error) { return nil, nil }
	svcGetAllBundles = func(context.Context) ([]models.Bundle, error) { return []models.Bundle{}, nil }
	svcGetBundlesForUser = func(context.Context, string) ([]models.Bundle, error) { return nil, nil }
	svcGetUserBundleRolesGrouped = func(context.Context, string) (map[string][]models.BundleRole, error) { return nil, nil }
	svcGetRolesForBundle = func(context.Context, string) ([]models.BundleRole, error) { return nil, nil }

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if summary.MergeFindings != 3 {
		t.Fatalf("want 3 standing findings, got %d", summary.MergeFindings)
	}
	if summary.Drift.Count == 3 {
		t.Error("findings must not be folded into the drift count")
	}
}

// "Given 2h ago" needs the queue time on the reason itself, and when two rows
// wait on one source the oldest one dates the wait.
func TestMarkQueuedDeliveriesCarriesTheEarliestQueueTime(t *testing.T) {
	orig := svcPendingDeliveries
	t.Cleanup(func() { svcPendingDeliveries = orig })
	early := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC)
	svcPendingDeliveries = func(context.Context, string) ([]db.PendingDelivery, error) {
		return []db.PendingDelivery{
			{ProjectID: "p1", RoleKey: "r1", Source: "direct", QueuedAt: early.Add(time.Hour)},
			{ProjectID: "p1", RoleKey: "r1", Source: "direct", QueuedAt: early},
			{ProjectID: "p1", RoleKey: "r2", Source: "bundle", SourceRef: "b1", QueuedAt: early},
		}, nil
	}
	roleMap := map[roleKey]*models.EffectiveRole{
		{"p1", "r1"}: {Reasons: []models.RoleReason{{Kind: "direct"}}},
		{"p1", "r2"}: {Reasons: []models.RoleReason{{Kind: "bundle", BundleID: "b1"}, {Kind: "bundle", BundleID: "b2"}}},
		{"p1", "r3"}: {Reasons: []models.RoleReason{{Kind: "direct"}}},
	}
	if err := markQueuedDeliveries(context.Background(), "u1", roleMap, func(string, string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if r := roleMap[roleKey{"p1", "r1"}].Reasons[0]; !r.Queued || r.QueuedAt == nil || !r.QueuedAt.Equal(early) {
		t.Errorf("direct reason = %+v, want queued at the earlier row's time", r)
	}
	b := roleMap[roleKey{"p1", "r2"}].Reasons
	if !b[0].Queued || b[0].QueuedAt == nil || b[1].Queued || b[1].QueuedAt != nil {
		t.Errorf("only the bundle whose row waits is queued: %+v", b)
	}
	if r := roleMap[roleKey{"p1", "r3"}].Reasons[0]; r.Queued || r.QueuedAt != nil {
		t.Errorf("a delivered role carries no queue time: %+v", r)
	}
	raw, _ := json.Marshal(roleMap[roleKey{"p1", "r3"}].Reasons[0])
	if strings.Contains(string(raw), "queued") {
		t.Errorf("an unqueued reason omits both fields: %s", raw)
	}
	raw, _ = json.Marshal(roleMap[roleKey{"p1", "r1"}].Reasons[0])
	if !strings.Contains(string(raw), `"queued_at":"2026-10-15T09:00:00Z"`) {
		t.Errorf("queued_at is RFC3339: %s", raw)
	}
}

// The summary asks "does this bundle have a holder?" once, in aggregate. A
// bundle with holders gets no hint, one without does, and the per-user lookup
// that made this bundles x users queries is never touched.
func TestGovernance_UnusedBundleHintUsesOneHolderCount(t *testing.T) {
	resetGovernanceDeps(t)

	svcGetAccessRequests = func(context.Context, string) ([]models.AccessRequest, error) { return nil, nil }
	svcGetExpiringDirectGrants = func(context.Context, time.Duration) ([]models.DirectGrant, error) { return nil, nil }
	svcGetAllBundles = func(context.Context) ([]models.Bundle, error) {
		return []models.Bundle{{ID: "b1", Name: "Busy Bundle"}, {ID: "b2", Name: "Orphan Bundle"}}, nil
	}
	calls := 0
	svcGetBundleHolderCounts = func(context.Context) (map[string]int, error) {
		calls++
		return map[string]int{"b1": 3}, nil
	}
	svcGetBundlesForUser = func(context.Context, string) ([]models.Bundle, error) {
		t.Fatal("governance must not resolve bundles per user")
		return nil, nil
	}

	summary, err := Governance(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Fatalf("holder counts read %d times, want 1", calls)
	}
	joined := strings.Join(summary.CleanupHints, "|")
	if !strings.Contains(joined, "Orphan Bundle") || strings.Contains(joined, "Busy Bundle") {
		t.Fatalf("hints should name only the unheld bundle, got %v", summary.CleanupHints)
	}
}

// "No bundle yet: everything they hold was given directly." is about what a
// person holds, so a person who holds nothing gets no such hint.
func TestNoBundleHintIsSaidOnlyOfSomebodyWhoHoldsDirectRoles(t *testing.T) {
	hintFor := func(grants []models.DirectGrant) string {
		resetGovernanceDeps(t)
		svcGetDirectGrantsForUser = func(context.Context, string, bool) ([]models.DirectGrant, error) { return grants, nil }
		svcGetBundlesForUser = func(context.Context, string) ([]models.Bundle, error) { return nil, nil }
		svcGetActiveMappingRules = func(context.Context) ([]models.MappingRule, error) { return nil, nil }
		svcGetUserBundleRolesGrouped = func(context.Context, string) (map[string][]models.BundleRole, error) { return nil, nil }
		svcGetRolesForBundle = func(context.Context, string) ([]models.BundleRole, error) { return nil, nil }
		view, err := ExplainUserAccess(context.Background(), "dev_admin")
		if err != nil {
			t.Fatalf("ExplainUserAccess: %v", err)
		}
		return strings.Join(view.CleanupHints, "|")
	}
	if got := hintFor(nil); strings.Contains(got, "No bundle yet") {
		t.Fatalf("a person who holds nothing must not be told what they hold: %q", got)
	}
	got := hintFor([]models.DirectGrant{{UserID: "dev_admin", ProjectID: "p1", RoleKey: "r1"}})
	if !strings.Contains(got, "No bundle yet") {
		t.Fatalf("a person with direct roles and no bundle should still get the hint: %q", got)
	}
}

// A member's catalog names people and tells nothing else of the directory; an
// operator's keeps the full profile (backend-invariants-guarded 4.3).
func TestCatalog_MembersGetNamesOnly(t *testing.T) {
	origDir := directory.Default
	t.Cleanup(func() { directory.Default = origDir })
	directory.Default = &snapshotFixtureDirectory{users: []models.UserProfile{{
		ID: "u-taker", Name: "The Undertaker", Username: "deadman", Email: "taker@example.test",
		Title: "Phenom", Team: "Ministry", Status: "active", Kind: models.UserKindHuman,
	}}}
	stubServiceMarks(t)

	keysOf := func(operator bool) map[string]any {
		t.Helper()
		got, err := Catalog(context.Background(), operator)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(got)
		var reply struct {
			Users []map[string]any `json:"users"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil || len(reply.Users) != 1 {
			t.Fatalf("users: %s (%v)", raw, err)
		}
		return reply.Users[0]
	}

	member := keysOf(false)
	if len(member) != 3 || member["id"] != "u-taker" || member["name"] != "The Undertaker" || member["kind"] != models.UserKindHuman {
		t.Errorf("a member gets id, name and kind only, got %v", member)
	}
	operator := keysOf(true)
	for _, k := range []string{"email", "username", "title", "team", "status"} {
		if operator[k] == nil || operator[k] == "" {
			t.Errorf("an operator keeps %s, got %v", k, operator)
		}
	}
	if _, ok := operator["joined"]; ok {
		t.Errorf("joined is the People list's, got %v", operator)
	}
}

// A member's apps read names the apps and counts nobody (backend-invariants-guarded
// 4.8): the backend port is published, so what the reply carries is the guard, not
// the proxy. An operator's reply is the apps index as it was.
func TestApplications_MembersGetTheAppsNotTheCounts(t *testing.T) {
	setupSnapshotTestFixtures(t, 2, 1, 1)

	keysOf := func(operator bool) map[string]any {
		t.Helper()
		got, err := Applications(context.Background(), operator)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(got)
		var rows []map[string]any
		if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 1 {
			t.Fatalf("rows: %s (%v)", raw, err)
		}
		return rows[0]
	}

	var reads int
	origCollect := collectUserRolesHook
	collectUserRolesHook = func(ctx context.Context, userID string) (map[roleKey]*models.EffectiveRole, []models.Bundle, error) {
		reads++
		return origCollect(ctx, userID)
	}
	t.Cleanup(func() { collectUserRolesHook = origCollect })

	member := keysOf(false)
	if len(member) != 1 || member["application"] == nil {
		t.Errorf("a member gets the app and nothing counted, got %v", member)
	}
	if reads != 0 {
		t.Errorf("a member's read reads nobody's access, read %d", reads)
	}
	operator := keysOf(true)
	for _, k := range []string{"application", "consumed_roles", "assigned_user_count", "observation"} {
		if _, ok := operator[k]; !ok {
			t.Errorf("an operator keeps %s, got %v", k, operator)
		}
	}
}
