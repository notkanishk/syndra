package services

import (
	"context"
	"errors"
	"log"
	"time"

	"syndra/internal/addons"
	"syndra/internal/cache"
	"syndra/internal/db"
	"syndra/internal/directory"
	"syndra/internal/models"
	"syndra/internal/services/propagation"
	"syndra/internal/zitadel"
)

// unconfirmedWriteThreshold is how long an accepted write may go unobserved
// before the gap is a finding rather than Zitadel's read projection catching
// up.
//
// 20 minutes: in practice Zitadel's eventstore projection catches up within
// seconds of an accepted write, so anything still unconfirmed this much later
// is not projection lag — it is a write nobody has been able to substantiate.
// Long enough that a burst of ordinary writes (a bundle cascade landing
// mid-lecture-hall-rush) does not page anybody for lag alone; short enough
// that no operator surface can call a write "In force" on the strength of an
// hour-old acknowledgement (`one-truth-many-checks`: accepted is not
// confirmed).
const unconfirmedWriteThreshold = 20 * time.Minute

// unconfirmedWriteTopN caps the dashboard preview, mirroring the drift
// callout's top-3 — the count is exact regardless of this cap.
const unconfirmedWriteTopN = 5

// Injectable function vars — tests swap these to exercise services without a
// live database. Direct references to the db funcs; only vars that add logic
// carry a closure.
var (
	// Onboarding
	svcInsertOnboardingTrigger   = db.InsertOnboardingTrigger
	svcGetWelcomeBundle          = db.GetWelcomeBundle
	svcCascadeWelcomeBundle      = CascadeBundleAssignedToUser
	svcInsertAuditLog            = db.InsertAuditLog
	svcCompleteOnboardingTrigger = db.CompleteOnboardingTrigger
	svcFailOnboardingTrigger     = db.FailOnboardingTrigger
	// A missing welcome bundle is not a fault (migration 000046) — see
	// TriggerOnboarding's use of this seam.
	svcMarkOnboardingTriggerUnconfigured = db.MarkOnboardingTriggerUnconfigured
	// Who holds any bundle at all: the reconciler's "has something" set.
	svcGetBundleHolders = db.GetAllBundleHolderIDs

	// The missed-onboarding reconciler's other read (onboarding_reconcile.go):
	// everybody Zitadel confirms exists. svcGetBundleHolders (above) answers
	// "who was actually handed a bundle". Neither is the onboarding_triggers log: that log is
	// only what a webhook told Syndra, and the whole point of the reconciler
	// is to answer from state instead.
	//
	// A closure, never the method value `directory.Default.Users`: that binds
	// whichever source Default is at package init (the demo one), and Init()
	// swaps it afterwards, so production would read five invented people.
	svcDirectoryUsers = func(ctx context.Context) ([]models.UserProfile, error) {
		return directory.Default.Users(ctx)
	}

	// Governance and lineage (Governance, ExplainUserAccess, BundleImpact,
	// collectUserRoles)
	svcGetAccessRequests       = db.GetAccessRequests
	svcGetExpiringDirectGrants = db.GetExpiringDirectGrants
	svcGetAllBundles           = db.GetAllBundles
	svcGetBundleHolderCounts   = db.GetBundleHolderCounts

	// Pending-propagation summary. Reachability is intentionally the cheap
	// "client configured" signal (MgmtClient != nil) rather than a live ping —
	// the governance summary is fetched on every dashboard load, so a per-load
	// round-trip to Zitadel would be wasteful. In local-policy-only mode the
	// client is nil → reachable=false, which correctly disables "Resume now".
	svcCountPendingPropagations = db.CountPendingPropagations
	// The standing merge findings, as a count for the landing page.
	//
	// Swallows its own error and answers zero, deliberately: the governance
	// summary is a page of several independent readings, and one unreadable
	// count must not blank the rest. The count being wrong is visible on the
	// target's own page, which is where the findings themselves live.
	svcCountMergeFindings = func(ctx context.Context) int {
		n, err := db.CountStandingMergeFindings(ctx)
		if err != nil {
			log.Printf("[GOVERNANCE] could not count standing merge findings: %v", err)
			return 0
		}
		return n
	}

	// A real question, memoised. See zitadel_probe.go for why the obvious
	// `MgmtClient != nil` was the wrong one.
	svcZitadelReachable = zitadelAnswering

	// Drift summary (B2): pending-triage count + a top-N preview for the
	// dashboard callout. svcGetTopDrift reuses GetDriftItems' default
	// pending_triage filter rather than a dedicated top-N query — the operator's
	// drift queue is expected to stay small enough that fetching-then-slicing is
	// cheap; revisit if the pending queue routinely grows large.
	svcCountPendingDrift = db.CountPendingDrift
	// Whole pending queue, unfiltered. Shared by the triage view and the
	// People index's "1 unexplained" column so the two can never disagree.
	svcGetPendingDriftItems = func(ctx context.Context) ([]models.DriftItem, error) {
		return db.GetDriftItems(ctx, db.DriftFilter{})
	}
	svcGetTopDrift = func(ctx context.Context, n int) ([]models.DriftItem, error) {
		items, err := db.GetDriftItems(ctx, db.DriftFilter{})
		if err != nil || len(items) <= n {
			return items, err
		}
		return items[:n], nil
	}
	// The targets Syndra cannot currently vouch for, mapped out of db's row
	// type at the seam because models must not import db.
	//
	// This read had no consumer at all until now: the scheduled sweep wrote the
	// record and every operator surface read the drift count beside it, which
	// says nothing when the sweep could not reach the target in the first place.
	svcGetUnreconciledTargets = func(ctx context.Context) ([]models.UnreconciledTarget, error) {
		rows, err := db.GetUnreconciledTargets(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]models.UnreconciledTarget, 0, len(rows))
		for _, r := range rows {
			if r.UnreconciledSince == nil {
				// The query filters these out; a row here would mean the filter
				// changed underneath, and rendering "unreconciled since nothing"
				// is worse than omitting it.
				continue
			}
			out = append(out, models.UnreconciledTarget{
				Target:   r.Target,
				Since:    *r.UnreconciledSince,
				LastSeen: r.LastCurrentReadAt,
				Reason:   r.UnreconciledReason,
			})
		}
		return out, nil
	}
	// The monitor's last answered version report of a target, and what its
	// stop keeps waiting: seams, so svcStoppedSystems is tested without a
	// probe or a database.
	svcVersionReport = func(target string) addons.VersionCheck { return addons.HealthOf(target).VersionCheck }
	svcWaiting       = propagation.Waiting
	// The systems whose add-on stopped a function (VersionCheck.Stopped, the
	// one test), from the monitor's last answered report, with the removals
	// it keeps waiting as the system page counts them (propagation.Waiting).
	// A count that fails is said as none, and logged.
	svcStoppedSystems = func(ctx context.Context) []models.StoppedSystem {
		out := []models.StoppedSystem{}
		for _, reg := range addons.Registered() {
			report := svcVersionReport(reg.Target)
			if !report.Stopped() {
				continue
			}
			s := models.StoppedSystem{Target: reg.Target}
			if a, err := addons.Get(reg.Target); err == nil {
				if m, err := a.Manifest(); err == nil {
					s.Product = m.Product
				}
			}
			removals, _, err := svcWaiting(ctx, reg.Target, report)
			if err != nil {
				log.Printf("[GOVERNANCE] could not count what %s's stopped function keeps waiting: %v (said as none)", reg.Target, err)
			}
			s.Removals = removals
			out = append(out, s)
		}
		return out
	}
	// Accepted writes no read has since observed, old enough to be a finding
	// rather than Zitadel's read projection catching up
	// (`one-truth-many-checks`: accepted is not confirmed). Mapped out of db's
	// row type at the seam because models must not import db — same rule as
	// svcGetUnreconciledTargets above.
	svcGetUnconfirmedWrites = func(ctx context.Context) (models.UnconfirmedWriteSummary, error) {
		rows, err := db.AppliedButUnobserved(ctx, unconfirmedWriteThreshold)
		if err != nil {
			return models.UnconfirmedWriteSummary{}, err
		}
		out := models.UnconfirmedWriteSummary{Count: len(rows), Users: map[string]int{}}
		for _, r := range rows {
			out.Users[r.UserID]++
		}
		top := rows
		if len(top) > unconfirmedWriteTopN {
			top = top[:unconfirmedWriteTopN]
		}
		out.Top = make([]models.UnconfirmedWrite, 0, len(top))
		for _, r := range top {
			out.Top = append(out.Top, models.UnconfirmedWrite{
				ID:        r.ID,
				OpType:    r.OpType,
				UserID:    r.UserID,
				ProjectID: r.ProjectID,
				RoleKeys:  r.RoleKeys,
				AppliedAt: r.AppliedAt,
			})
		}
		return out, nil
	}
	svcGetBundlesForUser = db.GetBundlesForUser
	svcGetRolesForBundle = db.GetRolesForBundle
	// svcGetBundleRolesGiven is what every live bundle gives (working copy,
	// includes, latest and held versions): the reader for counts and the map,
	// never the working copy alone.
	svcGetBundleRolesGiven = db.GetBundleRolesGiven
	// What a bundle grants TODAY: the latest published version, which is what a
	// new assignment pins to.
	svcLatestVersionRoles = db.LatestVersionRoles

	svcVersionBelongsTo       = db.VersionBelongsTo
	svcGetDirectGrantsForUser = db.GetDirectGrantsForUser

	// Entitlement resolution (design §4, §6). Three seams, because the
	// resolver's whole content is how the three answers combine and a test has
	// to be able to move each one independently.
	svcEffectiveRoleRefs  = effectiveRoleRefs
	dbMappingsForRoles    = db.MappingsForRoles
	dbAllowancesInForce   = db.AllowancesInForce
	dbAllowancesOnTargets = db.AllowancesInForceOnTargets
	// Which field is the account, its channels, what a mapping binds: the
	// role map persisted at registration (targets.field_roles), never the
	// live manifest (design §3).
	svcFieldRoles = addons.FieldRoles
	// The lineage band reads the WHOLE history, not only what is in force: a
	// suspension that ended is part of the answer to what has been decided.
	svcAllowancesForSubject = db.AllowancesForSubject
	svcGetAllDirectGrants   = db.GetAllDirectGrants
	// What each target was last seen holding, for the drift queue's provenance.
	// A seam because the assertion that matters is what a row looks like WITHOUT
	// it: a finding with no history is still a finding worth triaging.
	svcMergeBases = db.MergeBasesFor
	// The memory that a write landed, for the half of a removal's history that
	// no read can supply.
	svcPropagations = db.PropagationsFor
	// Direct-grant removal: ledger delete + audit + the caller-computed
	// effective-access delta, in one transaction.
	svcDeleteDirectGrantAndEnqueue        = db.DeleteDirectGrantAndEnqueue
	svcDeleteExpiredDirectGrantAndEnqueue = db.DeleteExpiredDirectGrantAndEnqueue
	svcInTxLockingAccess                  = db.InTxLockingAccess
	// One immutable read-only view for answers assembled from many queries
	// (Insights what-if). Never takes the access-mutation lock.
	svcInReadSnapshot        = db.InReadSnapshot
	svcGetActiveMappingRules = db.GetActiveMappingRules
	// What this person has been given and Syndra has not yet sent. Read on the
	// access view so a recorded change is never rendered as a delivered one.
	svcPendingDeliveries = db.PendingDeliveriesForUser
	// Queued revocations are decisions already taken; every effective-access
	// read subtracts them so a delta cannot be computed from a ledger row that
	// is on its way out.
	svcQueuedRevocations = db.QueuedRevocations

	// Role management
	svcDbCreateRole         = db.CreateRole
	svcDbGetRole            = db.GetRole
	svcDbDeleteRole         = db.DeleteRole
	svcDbGetAllLocalRoles   = db.GetAllLocalRoles
	svcDbGetRoleUsageCounts = db.GetRoleUsageCounts
	svcListRoleWaits        = db.ListRoleWaits
	// What the observation store confirms of a recorded count, and how
	// current that confirmation is. Separate seams (not folded into
	// svcRoleHolderCounts) so a test can exercise the recorded count without
	// standing up an observation fixture, and vice versa.
	svcLatestOrgObservation = db.LatestOrgObservation
	svcObservedGrantsFor    = db.ObservedGrantsFor
	// One person's dated spans for access over time (A-24 §9).
	svcAccessHistorySpans = db.AccessHistory
	// A person's own latest read, beside the org sweep: their basis.
	svcLatestUserObservations = db.LatestUserObservations
	svcRoleHolderFacts        = RoleHolderFacts
	// Whether the directory still counts this person as a member. Read on the
	// entitlement path so a deactivation reaches the accounts Syndra manages,
	// which it did not before.
	svcFindUser = func(ctx context.Context, id string) (models.UserProfile, bool, error) {
		return directory.Default.FindUser(ctx, id)
	}
	svcDbGetAllReferencedRoleKeys = db.GetAllReferencedRoleKeys

	// Claim shaping: the project default (flat, claim_profiles), per-app shape
	// versions, and the old per-project overrides, read only by the v1 seed.
	svcGetClaimProfile      = db.GetClaimProfile
	svcUpsertClaimProfile   = db.UpsertClaimProfile
	svcLatestClaimShapes    = db.LatestClaimShapes
	svcClaimShapeAt         = db.ClaimShapeAt
	svcClaimShapeHistory    = db.ClaimShapeHistory
	svcInsertClaimShape     = db.InsertClaimShapeVersion
	svcClaimShapeSeedCutoff = db.ClaimShapeSeedCutoff
	// The explain step's reads: what the token path stores, a fresh compile
	// when it stores nothing, and Zitadel's settings for check 1 (read-only).
	svcStoredFacts   = cache.StoredFacts
	svcCompileFacts  = cache.CompileFacts
	svcTokenSettings = func(ctx context.Context, projectID, appID string) (*zitadel.TokenSettings, error) {
		if zitadel.MgmtClient == nil {
			return nil, directory.ErrUnreachable
		}
		return zitadel.MgmtClient.TokenSettings(ctx, projectID, appID)
	}
	svcApplications = func(ctx context.Context) ([]models.ApplicationCatalog, error) {
		return directory.Default.Applications(ctx)
	}
	// Check 6's reads: each app's last call (the data plane's telemetry) and
	// last sign-in. Unread without Postgres.
	svcClaimDeliveryLast = func(ctx context.Context) ([]db.ClaimDeliveryLastRow, error) {
		if db.PG == nil {
			return nil, errors.New("postgres is not connected")
		}
		return db.ClaimDeliveryLast(ctx)
	}
	svcLastSignInPerApp = func(ctx context.Context) (map[string]time.Time, error) {
		if db.PG == nil {
			return nil, errors.New("postgres is not connected")
		}
		return db.LastSignInPerApp(ctx)
	}

	// Directory lookup used by drift triage to tell a departed alumnus from an
	// active member and a person from a service account.
	directoryFindUser = func(ctx context.Context, id string) (models.UserProfile, bool, error) {
		return directory.Default.FindUser(ctx, id)
	}

	// Shadow Password Vault
	svcRecordCredentialSet         = db.RecordCredentialSet
	svcDeleteShadowCredential      = db.DeleteShadowCredential
	svcHasShadowCredential         = db.HasShadowCredential
	svcInsertShadowCredentialAudit = db.InsertShadowCredentialAudit
)

// The add-on read leg the entitlement rehearsal asks its question through.
//
// A seam because every test of that rehearsal is a test about what the backend
// does with an answer — provisional when the read was the mirror, blocked when
// a subject went unanswered — and none of them should need an add-on process to
// produce one.
var addonsPlan = addons.Plan

// The lifecycle trigger's two reads and its one write (7.9).
//
// Seams because the trigger's whole content is a decision — does this role reach
// a target, and what should the subject hold there — and a test of that decision
// must not need a database or an add-on to make it.
var (
	dbTargetsMappedToRole     = db.TargetsMappedToRole
	dbRecordSystemConvergence = db.RecordSystemConvergence
	dbTargetServingProject    = db.TargetServingProject
	svcResolveEntitlements    = ResolveEntitlements
)

// The unconfirmed-revocation count behind the governance badge (2.51, 9.16).
var svcCountUnconfirmedRevocations = db.CountUnconfirmedRevocations

// Holds past their review date. Counted for the badge beside expiring access,
// and deliberately not merged with it — see Indicators.HoldsDue.
var svcAllowancesDueForReview = db.AllowancesDueForReview

// Changes a connected system never answered, per target (A-09 §3): the
// system page's Waiting on you chip and lede, and Home's Not confirmed block.
var svcCountUnresolvedAddonOperations = db.CountUnresolvedAddonOperations

// svcCountRetries counts automatic retries under way and the give-ups one person has not marked seen.
var svcCountRetries = db.CountRetries

// The dormant listing's four reads (change `addon-platform` 9.11; design §29).
//
// Separate seams rather than one, because each answers a different question and
// a test of this surface has to be able to make one of them lie: an account on
// the target, a binding for it, what the subject resolves to, and whether the
// subject is still a member at all. The last one is what separates housekeeping
// from a lockout, and it is the only field the surface refuses to act on.
var (
	dormantSubjects = addons.Subjects
	dormantBindings = db.ListTargetBindings
	dormantResolve  = ResolveEntitlements

	// dormantSubjectStatus is the display name and whether they are still a
	// member. A miss is NOT an error: somebody who has left the makerspace
	// resolves to nothing, and that is the answer rather than a failure.
	dormantSubjectStatus = func(ctx context.Context, subjectID string) (name string, stillMember bool) {
		profile, found, err := directory.Default.FindUser(ctx, subjectID)
		if err != nil || !found {
			return "", false
		}
		return profile.Name, true
	}

	// dormantSubjectRoles is what they hold anywhere, to tell "no roles at all"
	// from "roles that no longer reach here".
	dormantSubjectRoles = func(ctx context.Context, subjectID string) ([]models.DirectGrant, error) {
		return db.GetDirectGrantsForUser(ctx, subjectID, false)
	}

	// dormantTargetMapped reports whether anything maps to this target at all.
	dormantTargetMapped = func(ctx context.Context, target string) (bool, error) {
		mappings, err := db.ListRoleMappings(ctx, target)
		return len(mappings) > 0, err
	}
)
