package handlers

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"syndra/internal/addons"
	"syndra/internal/auth"
	"syndra/internal/cache"
	"syndra/internal/db"
	"syndra/internal/directory"
	"syndra/internal/models"
	"syndra/internal/observe"
	"syndra/internal/services"
	"syndra/internal/services/addonop"
	"syndra/internal/services/drift"
	"syndra/internal/services/planapply"
	"syndra/internal/services/propagation"
	"syndra/internal/zitadel"

	"syndra/internal/claimserve"

	"syndra/internal/services/periodic"
)

var (
	// jwtValidate is the test-injectable parse-and-validate entrypoint used by
	// withUserAuth. Tests substitute a counting wrapper to assert the C4
	// contract (parsed exactly once per request — no re-parse in
	// withOperatorAuth).
	jwtValidate = auth.Validate

	dbUpsertDirectGrant = db.UpsertDirectGrant
	dbGetAccessRequests = db.GetAccessRequests

	// Outbox: every Syndra-mediated Zitadel grant mutation flows through the
	// transactional enqueue (ledger+audit+outbox), drained explicitly by the
	// operator. The handlers no longer call Zitadel grant APIs directly (B4/D3).
	dbEnqueueDirectGrantPropagation = db.EnqueueDirectGrantPropagation
	dbApproveRequestAndEnqueue      = db.ApproveRequestAndEnqueue
	dbGetPendingPropagations        = db.GetPendingPropagations
	dbMarkGaveUpSeen                = db.MarkGaveUpSeen
	dbListGaveUp                    = db.ListGaveUp
	dbOutboxRowsWaitForRole         = db.OutboxRowsWaitForRole
	dbGetPropagationStatus          = db.GetPropagationStatus
	svcDrainPropagations            = propagation.Drain
	svcDrainPropagationRow          = propagation.DrainOne
	// svcDeliverChange sends what the planner decided, as it decided it: the
	// one delivery (whether a write waits for you is the plan's, task 1.9).
	svcDeliverChange = services.DeliverChange
	svcDrainAddon    = propagation.DrainAddon
	// propagationBusyHalted says on the target page that its send halted busy.
	propagationBusyHalted = propagation.BusyHalted
	// propagationWaiting counts, on the target page, what a version hold keeps
	// waiting: the people whose removals the add-on held, and per changed
	// function the changes it held naming it (design-version-check §14).
	propagationWaiting = propagation.Waiting

	dbCreateAccessRequestOfKind = db.CreateAccessRequestOfKind
	dbGetAccessRequestByID      = db.GetAccessRequestByID
	dbRequestHolding            = services.RequestHolding
	// Taking back your own ask. Scoped to the requester inside the statement, not just here.
	dbWithdrawAccessRequest = db.WithdrawAccessRequest
	dbResolveAccessRequest  = db.ResolveAccessRequest
	dbInsertAuditLog        = db.InsertAuditLog
	// A member's own recent changes (B10). Their own records only.
	dbListMyChanges = db.ListMyChanges

	// Bundle handler injectable vars. dbAddRoleToBundle/dbAssignBundleToUser were removed
	// (sub-phase 3, Task 20): the cascade OWNS the source mutation now — see
	// the planner (svcApplyAct) for one person's bundle, which calls the atomic
	// db.AssignBundleAndEnqueue / db.RemoveBundleFromUserAndEnqueue.
	dbCreateBundle      = db.CreateBundle
	dbUpdateBundle      = db.UpdateBundle
	dbGetBundleByID     = db.GetBundleByID
	dbGetAllBundles     = db.GetAllBundles
	dbGetRetiredBundles = db.GetRetiredBundles
	dbGetRolesForBundle = db.GetRolesForBundle
	// What the bundle GRANTS, as opposed to what its working copy contains.
	// Separate dep because they are separate questions — see handleGetBundleRoles.
	dbLatestVersionRoles    = db.LatestVersionRoles
	dbGetBundlesForUser     = db.GetBundlesForUser
	dbSetWelcomeBundle      = db.SetWelcomeBundle
	dbGetBundleHolderCounts = db.GetBundleHolderCounts
	// svcBundleHolding and svcRuleHolding are the observed holder numbers for
	// the bundle and rule lists, from the one snapshot (services/holding.go).
	svcBundleHolding      = services.BundleHolding
	svcRuleHolding        = services.RuleHolding
	dbGetBundleRoleCounts = db.GetBundleRoleCounts

	// svcCatalog is the person catalog, shaped by who reads it (operator or
	// member); a seam so a test can see which the handler asked for.
	svcCatalog = services.Catalog
	// svcApplications is the apps index, shaped the same way.
	svcApplications = services.Applications

	// Lookup handler injectable var (single-role accessor, used for UID→name resolution).
	dbGetRole = db.GetRole

	// Rules handler injectable vars. dbCreateMappingRule was removed (Task 20): the cascade
	// creates the rule via the atomic db.CreateMappingRuleAndEnqueue — see svcCascadeRuleCreated.
	dbGetActiveMappingRules = db.GetActiveMappingRules
	dbDetectCycleOnInsert   = db.DetectCycleOnInsert

	// Add-side cascade injectables (sub-phase 3, Task 20): the cascade OWNS the source
	// mutation (assign/add-role/create happen inside the atomic *AndEnqueue tx).
	// Working-copy edits. These reach nobody — adding or removing a role
	// changes what the bundle WILL grant when its next version is published,
	// which is the whole point of versioning.
	svcEditBundleWorkingCopy = services.EditBundleWorkingCopy // (ctx, actor, bundleID, projectID, roleKey, add)
	svcCascadeRuleCreated    = services.CascadeRuleCreated    // (ctx, actor, sp, sr, tp, tr, mode) → (ruleID, res, err)

	// Revoke-side + rule-update cascade injectables (sub-phase 3, Task 21): same ownership —
	// remove/update happen inside the atomic *AndEnqueue tx, no separate dbRemove*/dbUpdate*
	// injectable in the handler layer.
	// Retiring the bundle itself: the same revoke, computed once per holder.
	svcCascadeBundleRetired = services.CascadeBundleRetired // (ctx, actor, bundleID)
	svcCascadeRuleUpdated   = services.CascadeRuleUpdated   // (ctx, actor, old, sp, sr, tp, tr)
	// Retiring a rule is the revoke half of a retarget with no new edge: same closure diff,
	// same one transaction, so the rule and the access it was granting leave together.
	svcCascadeRuleRetired = services.CascadeRuleRetired // (ctx, actor, old)

	// Rules handler injectables for the 6th trigger (Task 21f): read the pre-update rule, then
	// validate the retarget against the graph WITHOUT the rule's own old edge.
	dbGetMappingRuleByID     = db.GetMappingRuleByID
	dbGetRetiredMappingRules = db.GetRetiredMappingRules
	dbDetectCycleOnUpdate    = db.DetectCycleOnUpdate

	// Bundle versioning: the draft diff, the version list, and the two rehearsed
	// applies (publish, move holders).
	svcBundleDraft        = services.BundleDraft
	svcListBundleVersions = db.ListBundleVersions
	svcGetRolesForVersion = db.GetRolesForVersion
	svcBundleHolders      = db.GetBundleHoldersByVersion
	svcDiscardBundleDraft = db.DiscardBundleDraft
	// Planned (services.planMove); the planner names the people from the
	// directory before the lock, never under it. The applies are the bulk
	// planner's (svcApplyPlannedBulk).
	svcRehearsePublish      = services.RehearseBundlePublish
	svcRehearseMoveHolders  = services.RehearseMoveHolders
	dbGetStaleHolderCounts  = db.GetStaleHolderCounts
	dbGetUserBundleVersions = db.GetUserBundleVersions

	// cacheRefresh is the one way this package refreshes the cache after a
	// write (cache.Refresh); the cache package's guard fails any other.
	cacheRefresh = cache.Refresh

	// Webhook handler injectable vars.
	webhookTriggerOnboarding               = services.TriggerOnboarding
	dbInsertWebhookEvent                   = db.InsertWebhookEvent
	dbCompleteWebhookEvent                 = db.CompleteWebhookEvent
	dbFailWebhookEvent                     = db.FailWebhookEvent
	dbGetWebhookEvents                     = db.GetWebhookEvents
	dbDropWebhookEventEnrichmentIncomplete = db.DropWebhookEventEnrichmentIncomplete

	// Missed-onboarding reconciler (services/onboarding_reconcile.go) — reads
	// state, not the trigger log.
	svcFindMissedOnboarding = services.FindMissedOnboarding

	// Zitadel grants index (event-listener enrichment cache). Read-only from
	// here on: a grant event no longer writes this table itself, it re-asks
	// Zitadel (observeUser below) and the observer writes what it saw.
	dbGetGrantIndex      = db.GetGrantIndex
	dbListUserGrantsLive = listUserGrantsViaZitadel

	// observeUser is the one act a grant event may still trigger: asking
	// Zitadel what this person now holds, sooner than the periodic sweep
	// would have. It records the answer itself — see internal/observe — so
	// this is a re-ask, never a re-record.
	observeUser = observe.User

	// The two grant-listing surfaces (discovery.go) observe rather than list
	// live: observeOrg/observeUser do the Zitadel read AND record it, then the
	// handler reads back what the store now holds so the response is the same
	// statement everything else reading zitadel_grants_index would make.
	observeOrg           = observe.Org
	dbObservedGrantsPage = db.ObservedGrantsPage
	dbObservedGrantsFor  = db.ObservedGrantsFor
	// dbObservationSnapshot is reconciliation's on-demand diff
	// (one-truth-many-checks, "The last two readers"): the operator's [Check
	// Zitadel again] calls observeOrg to force a fresh, recorded read, then
	// diffs whatever the store holds afterwards — the same store the drift
	// sweep and discovery.go read, so a fresh press does not open a second,
	// private pipe into Zitadel. Basis and rows come back from ONE snapshot,
	// so the completeness this reports belongs to the rows it diffed.
	dbObservationSnapshot = db.ObservationSnapshot
	// dbObservationPage serves the grant list's later pages: header, total and
	// rows from one snapshot.
	dbObservationPage = db.ObservationPage

	// Real-time webhook drift detection (C6): a surviving grant_added event
	// (already past the self-mutation guard) that Syndra neither expects nor
	// has excluded is out-of-band drift. See detectWebhookDrift in webhook.go.
	dbUpsertDriftItemWithEvidence = db.UpsertDriftItemWithEvidence
	dbHasExclusion                = func(ctx context.Context, target, u, p, r string) (bool, error) {
		ex, err := db.GetExclusions(ctx, target)
		if err != nil {
			return false, err
		}
		return services.IsExcluded(ex, target, u, p, r), nil
	}
	// svcUserExpectsRole reports whether Syndra already expects (project,role)
	// for the user — via direct grant, bundle, or mapping rule. Reuses the
	// existing per-user resolver so the webhook's "is this explained?" check is
	// one function, not a re-implementation.
	svcUserExpectsRole = services.UserExpectsRole

	// Role management injectable vars.
	svcCreateRole        = services.CreateRole
	svcGlobalRoleCatalog = services.GlobalRoleCatalog

	// Reconciliation injectable vars — let tests exercise drift computation
	// without a database or live Zitadel connection. The Zitadel side reads
	// observeOrg + dbAllObservedGrants above, so a mocked observation flows
	// through here too.
	svcAllDirectGrants = services.AllDirectGrants
	// Rule/exclusion lookups for reconciliation's expected-set filtering (B2).
	// Errors from these MUST propagate as 500s, not degrade to an empty set —
	// an empty set would misclassify rule-derived/excluded grants as drift.
	svcGetActiveMappingRulesRecon = db.GetActiveMappingRules
	// The third detector's bundle inventory. See filterExplained.
	svcAllBundleDerivedGrantsRecon = db.GetAllBundleDerivedGrants
	svcGetExclusions               = db.GetExclusions

	// Shadow Password Vault injectable vars.
	svcRecordCredentialSet = services.RecordCredentialSet
	svcClearShadowPassword = services.ClearShadowPassword
	dbHasShadowCredential  = db.HasShadowCredential
	// A member's own password change, as the record table tells it (A-13 §4):
	// the send a resend repeats, the change still unconfirmed, and the earlier
	// ones a confirmed change settles.
	dbResendableAddonOperation = db.ResendableAddonOperation
	dbUnconfirmedChangeAt      = db.UnconfirmedChangeAt
	dbSupersedeAddonOperations = db.SupersedeAddonOperations
	dbGetShadowCredentialAudit = db.GetShadowCredentialAudit

	// Zitadel discovery injectable vars.
	// Who created a grant, read from Zitadel's own event log. The sweep compares
	// grant SETS and therefore cannot name an actor; this is the only read that
	// can, and it is the reason the Zitadel side does NOT get a merge base — a
	// base infers an actor from a snapshot delta, and this one is recorded.
	zitadelGrantOrigin = func(ctx context.Context, grantID string) (*zitadel.GrantOrigin, error) {
		if zitadel.MgmtClient == nil {
			return nil, errNoClient
		}
		return zitadel.MgmtClient.GrantOriginByID(ctx, grantID)
	}

	// Each closure checks MgmtClient at call time (not definition time) so the
	// nil guard in discovery handlers and these closures are defense-in-depth.
	//
	// Worded for the operator reading it, not the developer debugging it: this
	// is the same "Management client is nil" fact /zitadel/health calls
	// "disabled", and it used to reach /zitadel/projects and /zitadel/users as
	// the bare Go error text, verbatim.
	errNoClient = fmt.Errorf("Zitadel is not set up — Syndra has no connection configured to it")

	zitadelListUsers = func(ctx context.Context, p zitadel.SearchParams) (*zitadel.SearchResult[zitadel.ZitadelUser], error) {
		if zitadel.MgmtClient == nil {
			return nil, errNoClient
		}
		return zitadel.MgmtClient.ListUsers(ctx, p)
	}
	zitadelGetUser = func(ctx context.Context, userID string) (*zitadel.ZitadelUser, error) {
		if zitadel.MgmtClient == nil {
			return nil, errNoClient
		}
		return zitadel.MgmtClient.GetUser(ctx, userID)
	}
	zitadelListProjects = func(ctx context.Context, p zitadel.SearchParams) (*zitadel.SearchResult[zitadel.ZitadelProject], error) {
		if zitadel.MgmtClient == nil {
			return nil, errNoClient
		}
		return zitadel.MgmtClient.ListProjects(ctx, p)
	}
	zitadelListProjectRoles = func(ctx context.Context, projectID string, p zitadel.SearchParams) (*zitadel.SearchResult[zitadel.ProjectRoleResult], error) {
		if zitadel.MgmtClient == nil {
			return nil, errNoClient
		}
		return zitadel.MgmtClient.ListProjectRoles(ctx, projectID, p)
	}
	// Role writes from the Zitadel › Projects screen go through the same one
	// pipe as Access › Roles (services/roles.go writeRole): trace, call,
	// read back, undo. No handler calls Zitadel's role API directly.
	svcUpdateRole         = services.UpdateRole
	svcDeleteRole         = services.DeleteRole
	zitadelListUserGrants = func(ctx context.Context, userID string, p zitadel.SearchParams) (*zitadel.SearchResult[zitadel.UserGrant], error) {
		if zitadel.MgmtClient == nil {
			return nil, errNoClient
		}
		return zitadel.MgmtClient.ListUserGrants(ctx, userID, p)
	}
	// Grant CRUD no longer calls Zitadel directly from the handler layer — all
	// add/replace/revoke mutations flow through dbEnqueueDirectGrantPropagation
	// and the operator-triggered drain (services/propagation), which owns the
	// Zitadel grant-API closures. Removing the handler-side closures makes the
	// B4/D3 single-mutation-authority boundary structural, not just conventional.

	// The write side of the claims snapshot (claimserve, ADR-004): what a save
	// resolves from Postgres and publishes through Redis. The data plane reads
	// none of these; it reads claimPlane.
	dbResolveProjectShapes = services.ResolveProjectShapes
	dbGetClaimMode         = db.GetClaimMode
	dbClaimConfigProjects  = db.ClaimConfigProjects
	dirProjectIDs          = func(ctx context.Context) ([]string, error) {
		projects, err := directory.Default.Projects(ctx)
		ids := make([]string, 0, len(projects))
		for _, p := range projects {
			ids = append(ids, p.ID)
		}
		return ids, err
	}
	claimConfigRedis = func() claimserve.Redis {
		if db.Redis == nil {
			return nil
		}
		return db.Redis
	}
	// The probes (S6). probeClient follows no redirect: a 3xx on the claims
	// target is a misroute, and a followed redirect turns the POST into a GET.
	probeClient = func() *http.Client { return defaultProbeClient }
	// canaryToken mints the L2 canary's token from its machine-user key.
	canaryToken = func(ctx context.Context, scope string) (string, error) {
		return zitadel.MintToken(ctx, os.Getenv("ZITADEL_DOMAIN"), canaryKeyPath(), scope)
	}
	canaryUserinfo    = fetchCanaryUserinfo
	canaryUserinfoURL = func() string { return "https://" + os.Getenv("ZITADEL_DOMAIN") + "/oidc/v1/userinfo" }

	// claimRelayRedis is the relay from the claims container (S7): its
	// counters, calls and signals.
	claimRelayRedis = func() claimserve.RelayRedis {
		if db.Redis == nil {
			return nil
		}
		return db.Redis
	}

	// Claim delivery telemetry (claims-delivery-integrity S1).
	dbWriteClaimDelivery       = db.WriteClaimDelivery
	dbClaimDeliveryWindow      = db.ClaimDeliveryWindow
	dbClaimDeliveryLast        = db.ClaimDeliveryLast
	dbClaimPayloadFingerprints = db.ClaimPayloadFingerprints

	// The detectors (claims-delivery-integrity S3-S5): findings, the reads the
	// reconciler and the keyring make, and the dead-man ping.
	dbApplyClaimFindings        = db.ApplyClaimFindings
	dbSettleUnseenClaimFindings = db.SettleUnseenClaimFindings
	dbClaimFindings             = db.ClaimFindings
	dbLastSignInPerApp          = db.LastSignInPerApp
	zitadelActions              = zitadel.Actions
	// Replacing the Actions signing keys (action-key-autorotation).
	zitadelKeyRotator           = zitadel.KeyRotator
	dbTryActionKeyRotationLock  = db.TryActionKeyRotationLock
	dbAbandonActionKeyRotations = db.AbandonActionKeyRotations
	dbStartActionKeyRotation    = db.StartActionKeyRotation
	dbMarkActionKeyReplaced     = db.MarkActionKeyReplaced
	dbFinishActionKeyRotation   = db.FinishActionKeyRotation
	dbActionKeyRotationNow      = db.ActionKeyRotationNow
	zitadelTokenSettings        = func(ctx context.Context, projectID, appID string) (*zitadel.TokenSettings, error) {
		if zitadel.MgmtClient == nil {
			return nil, errNoClient
		}
		return zitadel.MgmtClient.TokenSettings(ctx, projectID, appID)
	}
	dirRoleKeys = func(ctx context.Context, projectID string) ([]string, error) {
		return directory.Default.RoleKeysForProject(ctx, projectID)
	}
	resolveHost = func(ctx context.Context, host string) error {
		_, err := net.DefaultResolver.LookupHost(ctx, host)
		return err
	}
	deadmanPost      = postDeadman
	cacheLastWarm    = cache.LastWarm
	backgroundPanics = periodic.Panics
	redisPing        = func(ctx context.Context) error {
		if db.Redis == nil {
			return fmt.Errorf("redis is not connected")
		}
		return db.Redis.Ping(ctx).Err()
	}

	// Drift triage injectable vars (B2). The three action helpers are atomic
	// claim+side-effect transactions (db.*AndEnqueue / db.MarkDriftExternalTx) —
	// the drift handlers never resolve a drift row outside that transaction.
	dbGetDriftItems         = db.GetDriftItems
	dbGetDriftItem          = db.GetDriftItem
	dbRevokeDriftAndEnqueue = db.RevokeDriftAndEnqueue
	dbMarkDriftExternalTx   = db.MarkDriftExternalTx
	svcDriftSweep           = drift.Sweep
	svcDriftTriageQueue     = services.DriftTriageQueue
	svcDriftTriageRows      = services.DriftTriageRows

	// Config settings and Change history.
	dbGetConfigSetting = db.GetConfigSetting
	dbSetConfigSetting = db.SetConfigSetting
	dbGetCascadeGroups = db.GetCascadeGroups

	// Bulk access changes. Rehearsal is its own injectable so the handler's
	// central contract — apply never acts on a diff nobody approved — is
	// assertable without a database.
	svcRehearseBulk     = services.RehearseBulk
	svcApplyPlannedBulk = services.ApplyPlannedBulk
	svcUserDirectGrants = services.UserDirectGrants

	// Plan-then-apply. The rehearsal persists what it showed; the apply cites
	// it. Two seams rather than one because they are two halves of the
	// guarantee and a test has to be able to fail either: a rehearsal that
	// records nothing, and an apply that claims without verifying.
	dbCreatePlan        = db.CreatePlan
	dbClaimPlanVerified = db.ClaimPlanVerified

	// Role-to-target mappings (group 7). Validation is split — Syndra checks
	// structure, the add-on checks reference — so the two halves are two seams
	// and a test can fail either.
	dbListRoleMappings       = db.ListRoleMappings
	dbGetRoleMapping         = db.GetRoleMapping
	dbCreateRoleMapping      = db.CreateRoleMapping
	dbUpdateRoleMappingValue = db.UpdateRoleMappingValue
	dbDeleteRoleMapping      = db.DeleteRoleMapping
	dbMappingHolders         = services.MappingHolders
	dbPublishMappingVersion  = db.PublishMappingVersion
	dbRollbackMappingVersion = db.RollbackMappingVersion
	addonsEntitlementSchema  = addons.EntitlementSchema
	// A target's persisted role map (targets.field_roles): which field is the
	// account and which are its channels, readable with the add-on down.
	addonsFieldRoles = addons.FieldRoles

	// addonsResolvesValue is the add-on's half of mapping validation: whether
	// `lab_makers` names anything on its target. Syndra cannot answer it — it
	// does not know what the value means — so the add-on is asked, through the
	// `/values/{field}` read it now serves.
	//
	// It fails open on everything except a definite "no": the value is not in
	// the list, or the field is a membership the add-on cannot list. A target
	// that could not be read is the absence of an answer, and refusing a mapping
	// edit because a NAS was rebooting would make an outage look like a
	// validation failure. Structure is Syndra's own and is enforced regardless.
	addonsResolvesValue = addons.ResolvesValue

	// Allowances (group 8).
	dbCreateAllowance        = db.CreateAllowance
	dbLiftAllowance          = db.LiftAllowance
	dbAllowancesForSubject   = db.AllowancesForSubject
	dbAllowancesDueForReview = db.AllowancesDueForReview

	// Review › Expiring access reads its own window rather than a slice of the
	// governance summary, so a 30-day review and Today's 14-day queue can
	// differ without either lying about the other.
	dbGetExpiringDirectGrants = db.GetExpiringDirectGrants

	// The same window, plus the acknowledgement that currently applies to each row. Separate from
	// the read above because that one serves four callers with no use for one.
	dbGetExpiringWithAcks             = db.GetExpiringDirectGrantsWithAcknowledgements
	dbAcknowledgeGrantExpiry          = db.AcknowledgeGrantExpiry
	dbClearGrantExpiryAcknowledgement = db.ClearGrantExpiryAcknowledgement
)

// The entitlement convergence surface (change `addon-platform` groups 7 and 9).
//
// Two seams, not one, because they answer different questions and a test has to
// be able to fail either: what the rehearsal computed, and what the gate did
// with the approval it was cited under.
var (
	svcRehearseEntitlements = services.RehearseEntitlements
	svcApplyEntitlements    = planapply.Apply
)

// The mapping-edit plan path (7.11). `svcInTxLockingAccess` is here rather than
// called directly so a test can assert the edit and its convergences share one
// transaction — the property, not the call.
var (
	svcInTxLockingAccess      = db.InTxLockingAccess
	dbRecordSystemConvergence = db.RecordSystemConvergence
	// A retried revocation asks before queuing a second convergence.
	dbUnfinishedConvergence = db.UnfinishedConvergence
	// A revocation's one recorded time: its outbox row's.
)

// The unmanaged inventory and its one action (1.18/1.19, 6.8).
var (
	svcTargetInventory = drift.Inventory
	// On-demand add-on reconciliation. The scheduler has driven this since it
	// was written; an operator had no way to ask. [Reconcile now] existed for
	// Zitadel and for nothing else, so the answer to "is this target in step?"
	// was "wait up to six hours and read a log line".
	svcReconcileAddon = drift.ReconcileAddonNow
	// The one read path for every effect: read operation (storage.status,
	// holdings.list): never dispatched, so a page view writes no row.
	addonsRead           = addons.Read
	addonsMemberReads    = addons.MemberReads
	addonsReadReach      = addons.ReadReach
	addonsReadValues     = addons.ReadValues
	addonsReadSettings   = addons.ReadSettings
	addonsPutSetting     = addons.PutSetting
	addonsReadHomes      = addons.ReadHomes
	dbListTargetBindings = db.ListTargetBindings
	dbAllowancesInForce  = db.AllowancesInForce
	// How an account came to be a person's: an account.adopt that bound it.
	dbLastSucceededAddonOperation = db.LastSucceededAddonOperation
	// What the TARGET's own audit log says about a subject. Also a read: an
	// operator opening somebody's record must not append to the operation log
	// for having looked.
	addonsActivity        = addons.Activity
	addonsSystemHealth    = addons.SystemHealth
	svcDispatchOperation  = addonop.Dispatch
	dbRecordTargetBinding = db.RecordTargetBinding
)

// The unconfirmed-revocation surface (2.51, 9.9).
var (
	dbListUnconfirmedRevocations  = db.ListUnconfirmedRevocations
	dbCountUnconfirmedRevocations = db.CountUnconfirmedRevocations
)

// The add-on's runtime lifecycle setter (§18, 15.6).
var addonsSetLifecycle = addons.SetLifecycle

// The target roster (9.13). Seams because the roster is deployment
// configuration and a test of the surface must be able to state a deployment.
var (
	addonsRegistered = addons.Registered
	// Whether each registered target's transport secret still loads, read at
	// request time rather than trusted from start-up.
	addonsTransportCredentials = addons.TransportCredentials
	addonsGet                  = addons.Get
	// addonsHealth is the live read, for "Check now" (?fresh=true) only;
	// addonsLastHealth is the monitor's last probe, what every poll reads.
	addonsHealth     = addons.Health
	addonsLastHealth = addons.LastHealth
	addonsHealthOf   = addons.HealthOf
	addonsHeld       = addons.Held
	// The held set the unconfirmed-revocation count exempts from escalation.
	addonsHeldTargets = addons.HeldTargets
	// How a member reaches a target, for the instructions on their own page.
	addonsConnection = addons.ConnectionFor
	// A target's kind, product and entitlement schema as last accepted, read
	// from the store, for the pages that render fields by role.
	addonsAcceptedShape = addons.AcceptedShape
	// The backend's memory of an add-on's mutation log, read beside that add-on's
	// own account of itself. Two authorities on purpose.
	svcDormantAccounts = services.DormantAccounts
	// Insights (I2): read-only findings and the who-has-without question.
	svcInsightsFindings   = services.InsightsFindings
	svcInsightsWho        = services.InsightsWho
	svcInsightsWhatIf     = services.InsightsWhatIf
	svcInsightsTrends     = services.InsightsTrends
	svcInsightsAsOf       = services.InsightsAsOf
	svcInsightsTimeline   = services.InsightsTimeline
	svcInsightsUsage      = services.InsightsUsage
	svcInsightsLensEnding = services.InsightsLensEnding
	svcInsightsLensGroup  = services.InsightsLensGroup
	svcLoadTerms          = services.LoadTerms
	// Service accounts (services/service_accounts.go).
	svcListServiceAccounts  = services.ListServiceAccounts
	svcGetServiceAccount    = services.GetServiceAccount
	svcSaveServiceAccount   = services.SaveServiceAccount
	svcUnmarkServiceAccount = services.UnmarkServiceAccount
	dbGetUserUsage          = db.GetUserUsage
	// Sign-ins per app (A-10 Part 2): the reads, and the audited lookup of
	// Zitadel's own log.
	dbUsageLatestByKind = db.UsageLatestByKind
	dbSignInsSince      = db.SignInsSince
	dbGetAppUsage       = db.GetAppUsage
	// The one-off recount of daily sign-in totals onto the makerspace's day (000079).
	dbSignInRecountPending  = db.SignInRecountPending
	dbReplaceSignInDays     = db.ReplaceSignInDays
	dbInsertAuditLogDetails = db.InsertAuditLogDetails
	zitadelSearchEvents     = func(ctx context.Context, q zitadel.EventSearch) ([]zitadel.LoggedEvent, bool, error) {
		if zitadel.MgmtClient == nil {
			return nil, false, errNoClient
		}
		return zitadel.MgmtClient.SearchEvents(ctx, q)
	}
	// Sign-in usage (I6): the webhook records, and resolves an application to
	// its project through the directory.
	dbRecordUsage         = db.RecordUsage
	directoryApplications = func(ctx context.Context) ([]models.ApplicationCatalog, error) {
		return directory.Default.Applications(ctx)
	}
	dbListMappingHistory = func(ctx context.Context, target string) (db.MappingHistory, error) {
		return db.ListMappingHistory(ctx, target, services.MappingHolders)
	}
	dbForgetTargetBinding = db.ForgetTargetBinding
	// The merge base goes with the binding, always. One left behind is a claim
	// about an account nobody manages any more — and if that subject is later
	// bound to a DIFFERENT account, it would be compared against a person it
	// was never about.
	dbForgetMergeBase    = db.ForgetMergeBase
	dbForgetPropagations = db.ForgetPropagations

	// The findings a reconciliation could not resolve, and the operator's answer
	// to one. Separate seams because the assertion that matters spans them: the
	// resolution must be WRITTEN before the finding is closed, and a test proving
	// that has to be able to fail the first and watch the second not happen.
	dbStandingMergeFindings   = db.StandingMergeFindings
	dbGetStandingMergeFinding = db.GetStandingMergeFinding
	dbResolveMergeFinding     = db.ResolveMergeFinding
	dbRecordMergeDecision     = db.RecordMergeDecision
	dbReleaseMergeDecision    = db.ReleaseMergeDecision
	// The roles a subject actually holds, for scoping a policy hint to the
	// mappings that produce THEIR value rather than every mapping on the field.
	svcHeldRoles           = services.HeldRoles
	dbCountMergeFindings   = db.CountStandingMergeFindings
	dbGetLogAnchor         = db.GetLogAnchor
	dbTargetProject        = db.TargetProject
	dbTargetProjects       = db.TargetProjects
	dbRequireTargetProject = db.RequireTargetProject
	dbSetTargetProject     = db.SetTargetProject
	dbTargetName           = db.TargetName
	dbSetTargetName        = db.SetTargetName
	// Statistics (feature stats): stored meanings, points, gaps, retention.
	dbStatsMetrics           = db.StatsMetrics
	dbStatsDays              = db.StatsDays
	dbStatsMonths            = db.StatsMonths
	dbStatsGaps              = db.StatsGaps
	dbStatsDistributions     = db.StatsDistributions
	dbStatsRetention         = db.StatsRetention
	dbStatsKeptFrom          = db.StatsKeptFrom
	dbSetStatsRetention      = db.SetStatsRetention
	resolveMappingProject    = mappingProject
	svcConvergeProjectChange = services.ConvergeProjectChange
	svcConvergeSubjectOn     = services.ConvergeSubjectOn
	// svcTryAgain is Try again on a stopped function (design-version-check §12.4).
	svcTryAgain = services.TryAgain

	directoryUsers        = func(ctx context.Context) ([]models.UserProfile, error) { return directory.Default.Users(ctx) }
	directoryProjects     = func(ctx context.Context) ([]models.ProjectCatalog, error) { return directory.Default.Projects(ctx) }
	dbResolveLogViolation = db.ResolveLogViolation
	// When a member's access to a target was written down, for the one sentence
	// on their own page that would otherwise be a promise about a person.
	dbEntitlementRecordedAt = db.EntitlementRecordedAt
)

// A member's own view of a target (group 10).
var (
	svcResolveEntitlementSet = services.ResolveEntitlements
	dbGetTargetBinding       = db.GetTargetBinding

	// addonsCallable is "has this add-on published a manifest we understand" —
	// registration is a deployment fact and callability is a runtime one, and a
	// member's credential form must be gated on the second.
	addonsCallable = func(target string) bool {
		a, err := addons.Get(target)
		if err != nil {
			return false
		}
		return !a.FetchedAt().IsZero() && !a.CircuitOpen()
	}
)

var defaultProbeClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}
