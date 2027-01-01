package models

import (
	"encoding/json"
	"time"

	"syndra/internal/extcall"
)

// Project represents a downstream application in Zitadel
type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// Bundle represents a group of roles (e.g. "Student", "Lab Assistant")
type Bundle struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsWelcome   bool      `json:"is_welcome"`
	Roles       []string  `json:"roles"` // The underlying raw roles it applies
	CreatedAt   time.Time `json:"created_at"`

	// RetiredAt/RetiredBy: the bundle stopped being given and keeps its
	// history. nil is live. Only the single read and the retired list carry
	// them; every other read skips a retired bundle altogether.
	RetiredAt *time.Time `json:"retired_at,omitempty"`
	RetiredBy string     `json:"retired_by,omitempty"`

	// HolderCount is how many people the bundle is ASSIGNED to: recorded, so
	// it explains holding and is never shown as it. Computed on read, never
	// persisted. Publishing a version can change access for all of them at
	// once, so the number belongs next to the name rather than a click away.
	HolderCount int `json:"holder_count"`
	// ObservedHolderCount is how many of them Zitadel shows holding every role
	// their version gives: the holder number a screen shows. nil means Zitadel
	// has not been read ("not checked"), never zero.
	ObservedHolderCount *int `json:"observed_holder_count"`

	// LatestVersion is the highest published version number, and StaleHolders
	// how many people are pinned to something older than it. Both computed on
	// read.
	//
	// StaleHolders is the number the list exists to show. A bundle where
	// everybody is current and one where eleven people are two versions back
	// are different objects, and only one of them means "the edit you made
	// last term never reached anyone".
	LatestVersion int `json:"latest_version"`
	// RoleCount is how many distinct roles the latest version grants, its own
	// and each included bundle's. Computed on read for the list, whose `roles`
	// is never filled (that needs a query per bundle). Nil, and so absent, when
	// the count could not be read: a bundle with no count is not a bundle with
	// no roles.
	RoleCount *int `json:"role_count,omitempty"`
	// HasIncludes: it includes other bundles (B8), so it can't go inside
	// another. IncludedIn names the bundles that include it, so it can't take
	// others in.
	HasIncludes  bool     `json:"has_includes"`
	IncludedIn   []string `json:"included_in,omitempty"`
	StaleHolders int      `json:"stale_holders"`

	// UnpublishedChanges is how many role additions or removals sit in the
	// working copy and have not been published. Zero means the bundle and its
	// latest version agree.
	UnpublishedChanges int `json:"unpublished_changes"`

	// PinnedVersion is set only when the bundle was read for one person: which
	// version of it THEY hold. Zero elsewhere.
	//
	// It is on the person's copy of the bundle rather than looked up separately
	// because "Charlotte has Lab Tech" and "Charlotte has Lab Tech v2" are the same fact,
	// and the screens that say the first should not have to fetch again to say
	// the second.
	PinnedVersion int `json:"pinned_version,omitempty"`
}

// BundleVersion is one published snapshot of a bundle's roles.
//
// Immutable once written: an operator saying "they are on v2" has to be able to
// look up what v2 was, and a snapshot that can be edited afterwards answers a
// different question than the one they asked.
type BundleVersion struct {
	ID          string    `json:"id"`
	BundleID    string    `json:"bundle_id"`
	Version     int       `json:"version"`
	Note        string    `json:"note"`
	PublishedBy string    `json:"published_by"`
	PublishedAt time.Time `json:"published_at"`

	// HolderCount is how many people are pinned to THIS version. Computed on read.
	HolderCount int `json:"holder_count"`
	// LatestVersion is the bundle's highest version, so a reader can tell how
	// far behind this one is without a second lookup.
	LatestVersion int `json:"latest_version,omitempty"`
	// Roles is populated only where a caller asked for the contents.
	Roles []BundleRole `json:"roles,omitempty"`
}

// BundleHolder is one person's pin: which version of a bundle they hold.
type BundleHolder struct {
	BundleID   string    `json:"bundle_id"`
	UserID     string    `json:"user_id"`
	VersionID  string    `json:"version_id"`
	Version    int       `json:"version"`
	AssignedAt time.Time `json:"assigned_at"`
	// How they came to hold it. All three are absent for rows written before
	// they were recorded; AssignedBy is also absent for automatic assignments.
	AssignedBy       *string `json:"assigned_by,omitempty"`
	Source           *string `json:"source,omitempty"` // direct | request | moved | welcome
	MovedFromVersion *int    `json:"moved_from_version,omitempty"`
}

// BundleRole represents a specific Zitadel role mapped to a bundle
type BundleRole struct {
	BundleID  string `json:"bundle_id"`
	ProjectID string `json:"zitadel_project_id"`
	RoleKey   string `json:"zitadel_role_key"`
	// ViaBundleID is the included bundle this role comes through, when it
	// isn't the bundle's own (B8). A role both own and included is own.
	ViaBundleID string `json:"via_bundle_id,omitempty"`
}

// BundleInclude is one bundle included in another, pinned to a version (B8).
type BundleInclude struct {
	ChildBundleID  string `json:"child_bundle_id"`
	ChildName      string `json:"child_name"`
	ChildVersionID string `json:"child_version_id"`
	ChildVersion   int    `json:"child_version"`
	// ChildLatest is the child's newest published version, so a parent can
	// say "v4 is out" when it still includes v3.
	ChildLatest int `json:"child_latest_version"`
}

// MappingRule defines absolute policy logic
// IF SourceProject + SourceRole THEN ADD TargetProject + TargetRole
type MappingRule struct {
	ID            string    `json:"id"`
	SourceProject string    `json:"source_project"`
	SourceRole    string    `json:"source_role"`
	TargetProject string    `json:"target_project"`
	TargetRole    string    `json:"target_role"`
	CreatedAt     time.Time `json:"created_at"`

	// RetiredAt/RetiredBy: as on Bundle. nil is in force.
	RetiredAt *time.Time `json:"retired_at,omitempty"`
	RetiredBy string     `json:"retired_by,omitempty"`

	// HolderCount is how many people the rule applies to: they hold its
	// source in Syndra's records, so they should have its target. Recorded,
	// and the retire blast radius. Computed on read, never persisted — "this
	// affects 7 people" is the difference between editing a rule and gambling
	// with one.
	HolderCount int `json:"holder_count"`
	// ObservedHolderCount is how many of them Zitadel shows holding the
	// target: the "have it" number. nil means Zitadel has not been read.
	ObservedHolderCount *int `json:"observed_holder_count"`
}

// ClaimProfile defines how roles map to JWT output for a specific project
type ClaimProfile struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	ClaimName  string    `json:"claim_name"`  // e.g., "x-custom-group"
	FormatType string    `json:"format_type"` // e.g., "csv", "array"
	CreatedAt  time.Time `json:"created_at"`
}

// AuditLog tracks who granted what and when
type AuditLog struct {
	ID         string    `json:"id"`
	ActorID    string    `json:"actor_id"`
	TargetID   string    `json:"target_id"`
	Action     string    `json:"action"`
	ResourceID string    `json:"resource_id"`
	CreatedAt  time.Time `json:"created_at"`
	// CascadeID names the cascade this event set off, matching CascadeGroup.CascadeID. Empty for
	// events that cascaded to nobody and for every row written before migration 000023 — the
	// console renders those without a lineage link rather than guessing one.
	CascadeID string `json:"cascade_id,omitempty"`
	// Details is structured detail an entry carries when it has any (migration
	// 000064); today a propagation.cancelled_unsent's what-and-why. Operator-only.
	Details json.RawMessage `json:"details,omitempty"`
	// Said is the operator's reason in Details (`reason`, or a cancellation's
	// `cancelled.reason`) as they said it (db.Said: none for Syndra's own
	// labels): the only reason an audit line quotes.
	Said string `json:"said,omitempty"`
	// Operation is, on an add-on send's row, that change as one record: its
	// send, its one automatic resend, and what settled it. Read from the
	// record table, never stored in the audit row.
	Operation json.RawMessage `json:"operation,omitempty"`
}

// ServiceAccount is one account made for a purpose rather than a person
// (A-07 §26-31): a Zitadel machine user, or a human-type user an operator
// marked. Kind, purpose and owner are Syndra's own record; a machine with no
// record reads as an Integration with no purpose and no owner.
type ServiceAccount struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	ZitadelType string `json:"zitadel_type"` // "machine" | "human"
	Purpose     string `json:"purpose"`
	OwnerID     string `json:"owner_id"`
	// RoleCount is what Zitadel shows the account holding when that has been
	// read, and Syndra's recorded count only before the first read — then
	// RoleCountObserved is false and the number explains, it does not state.
	RoleCount         int        `json:"role_count"`
	RoleCountObserved bool       `json:"role_count_observed"`
	MarkedBy          string     `json:"marked_by"`
	MarkedAt          *time.Time `json:"marked_at"`
}

// UserProfile.Kind values, as Zitadel's user search types them.
const (
	UserKindHuman   = "human"
	UserKindMachine = "machine"
)

type UserProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// GivenName, FamilyName and Username are Zitadel's profile fields, kept so a
	// claim may carry them (internal/claims).
	GivenName  string `json:"given_name,omitempty"`
	FamilyName string `json:"family_name,omitempty"`
	Username   string `json:"username,omitempty"`
	Email      string `json:"email"`
	Title      string `json:"title"`
	Team       string `json:"team"`
	Status     string `json:"status"`
	Avatar     string `json:"avatar"`
	// Kind is what Zitadel says the account is: UserKindHuman or UserKindMachine
	// (keys, no sign-in). Machine accounts leave the people flows (onboarding,
	// People counts) and stay wherever access is audited. Empty reads as human.
	Kind string `json:"kind"`
	// Joined is when Zitadel created the account; omitted when Zitadel gave none.
	Joined *time.Time `json:"joined,omitempty"`
	// ServiceAccount is the effective answer: a Zitadel machine user, or one an
	// operator marked. Filled by the services that serve users; it is never
	// read back as input.
	ServiceAccount bool `json:"service_account"`
}

// IsMachine is true for a Zitadel machine user: a service account, not a person.
func (u UserProfile) IsMachine() bool { return u.Kind == UserKindMachine }

type ProjectRole struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Group is the identity provider's own grouping for the role ("Safety-gated",
	// "Open bench"). It is what separates "can cut unsupervised" from "may enter
	// and watch" at a glance, so it is its own field rather than being folded
	// into Description — which it used to be, making every upstream role render
	// its group where its description belonged.
	Group       string `json:"group,omitempty"`
	Description string `json:"description"`
}

type ProjectCatalog struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Kind        string        `json:"kind"`
	Description string        `json:"description"`
	Roles       []ProjectRole `json:"roles"`
}

type ApplicationCatalog struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ProjectID   string `json:"project_id"`
	Description string `json:"description"`
	Consumer    string `json:"consumer"`
	ClaimName   string `json:"claim_name"`
	FormatType  string `json:"format_type"`
	// ClientID is the OIDC/API client id, which is what a token's events name
	// (the application id is a different string). Not part of any response; it is
	// here so a sign-in can be traced to the project its application belongs to.
	ClientID string `json:"-"`
	// Created is when Zitadel created the app; zero when unknown. The claims
	// seed uses it to tell apps that existed under Actions v1 from new ones.
	Created time.Time `json:"-"`
}

type RoleGrant struct {
	ProjectID string `json:"project_id"`
	RoleKey   string `json:"role_key"`
}

type RoleReason struct {
	Kind        string `json:"kind"`
	Description string `json:"description"`
	BundleID    string `json:"bundle_id,omitempty"`
	BundleName  string `json:"bundle_name,omitempty"`
	// ViaBundleID and ViaBundleName name the included bundle a bundle role
	// comes through (B8): "Via New members, from Safety basics".
	ViaBundleID    string `json:"via_bundle_id,omitempty"`
	ViaBundleName  string `json:"via_bundle_name,omitempty"`
	TriggerProject string `json:"trigger_project,omitempty"`
	TriggerRole    string `json:"trigger_role,omitempty"`
	// Queued says this source has been recorded and not yet sent: the change
	// is in the outbox, waiting for somebody to confirm it under Pending
	// changes.
	//
	// It is a fact about DELIVERY, not about the record. Syndra's own tables
	// say this person holds the role — that is what an assignment means — and
	// the page that shows it may not present a recorded intent and a delivered
	// grant as the same thing. A source with this set gives them nothing yet.
	Queued bool `json:"queued,omitempty"`
	// QueuedAt is when the outbox row was created — "Given 2h ago" for an
	// operator, "Given 15 Oct" for a member. Set only with Queued; the earliest
	// when several rows wait on the same source.
	QueuedAt *time.Time `json:"queued_at,omitempty"`
}

type EffectiveRole struct {
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	// ProjectNameResolved is false when the directory could not name this
	// project and ProjectName fell back to the raw id — the UI's cue to say
	// so instead of presenting the id as if it were the name.
	ProjectNameResolved bool         `json:"project_name_resolved"`
	RoleKey             string       `json:"role_key"`
	IsSource            bool         `json:"is_source"`
	Reasons             []RoleReason `json:"reasons"`
	// Ends is when the role ends for this person, from access.Ends: the latest
	// end among every source, a rule-derived role ending with its source. nil
	// means it never ends. The token's role_ends is the same answer.
	Ends *time.Time `json:"ends,omitempty"`
}

type ProjectAccessView struct {
	ProjectID           string          `json:"project_id"`
	ProjectName         string          `json:"project_name"`
	ProjectNameResolved bool            `json:"project_name_resolved"`
	SourceRoles         []EffectiveRole `json:"source_roles"`
	DerivedRoles        []EffectiveRole `json:"derived_roles"`
	EffectiveRoleKeys   []string        `json:"effective_role_keys"`
	// ObservedRoleKeys is what Zitadel shows this person holding on this
	// project — the roles they can actually use. The three lists above are
	// Syndra's records, which say what was DECIDED; this says what is true.
	//
	// nil, not empty, when nothing has ever been observed — or when the read
	// that happened was not complete enough to conclude an absence. A screen
	// may not render "holds nothing here" from a read that never happened.
	//
	// No `omitempty`: it omits a slice whenever len == 0, which collapses the
	// nil and the empty case into the same absent field and destroys the very
	// distinction this comment describes. null and [] must both reach the wire.
	ObservedRoleKeys []string `json:"observed_role_keys"`
	// Standings is whether the person holds each role on this page, keyed by
	// role key: every role in the lists above and every observed one. The one
	// answer the screens render (RoleStanding); null for a role whose absence
	// can't be concluded.
	Standings map[string]*RoleStanding `json:"standings"`
	// Holdings is what they already have of each of those roles for a give or
	// an ask (services.RequestHolding's rule, holdingFrom): the pickers read it
	// so they never offer what the backend refuses as "already has this".
	Holdings map[string]RequestHolding `json:"holdings"`
}

// AllowanceBand is the third band beside Source and Derived (design §6).
//
// Rendered distinctly on purpose. A subject can hold a role whose access they
// do not have, and that is a trap unless it is visible — a role-holder list
// that shows somebody as holding access they are suspended from is worse than
// not showing the list at all. So "why does this person have access to X"
// answers with exactly one of: the role gives it, a rule derived it, or
// somebody explicitly decided — and this band carries the third, with actor and
// time attached to the person rather than erased into an absence.
type AllowanceBand struct {
	ID        string `json:"id"`
	Target    string `json:"target"`
	Field     string `json:"field"`
	Value     string `json:"value"`
	Direction string `json:"direction"`
	ActorID   string `json:"actor_id"`
	Reason    string `json:"reason"`
	// InForce and ReviewDue are derived at read time rather than stored, so
	// neither can go stale in a column while the date it depends on passes.
	InForce   bool   `json:"in_force"`
	ReviewDue bool   `json:"review_due"`
	CreatedAt string `json:"created_at"`
	// Ended says when and how it stopped applying: a date that arrived, or a
	// person who lifted it. Empty while it still applies. Lapsed, lifted and in
	// force are three states an operator asks about differently.
	Ended   string `json:"ended,omitempty"`
	EndedBy string `json:"ended_by,omitempty"`
}

type UserAccessView struct {
	User     UserProfile         `json:"user"`
	Bundles  []Bundle            `json:"bundles"`
	Projects []ProjectAccessView `json:"projects"`
	// Allowances is the third band. Present whether or not any is in force,
	// because a suspension that ended is part of the answer to "what has been
	// decided about this person" and erasing it would leave the band looking
	// like it had never been used.
	Allowances   []AllowanceBand `json:"allowances"`
	CleanupHints []string        `json:"cleanup_hints"`
	// ObservedRoleCount is how many roles Zitadel shows this person holding,
	// across every project. The headline number on any screen that answers
	// "what can I use" — nil while nothing has been observed, so that a page
	// says "checking" rather than "nothing".
	ObservedRoleCount *int `json:"observed_role_count,omitempty"`
	// Observation is what that count rests on: when the read happened, whether
	// it succeeded, and whether it saw everything.
	Observation ObservationBasis `json:"observation"`
}

// UserListItem is one row of the People index. Beyond the counts, it carries
// the "needs attention" trio — the one thing about this person that might need
// an operator today. The index exists to surface those; without them it is a
// plain directory, and a directory is not worth a top-level destination.
type UserListItem struct {
	User        UserProfile `json:"user"`
	BundleCount int         `json:"bundle_count"`
	BundleNames []string    `json:"bundle_names"`
	// BundleVersions maps bundle name → the version THIS person is pinned to.
	// Alongside BundleNames rather than replacing it: the chips render from the
	// names, and the People filter narrows "in the Lab Tech bundle" down to "on
	// v2 of it" from the same row without a second request.
	BundleVersions     map[string]int `json:"bundle_versions,omitempty"`
	EffectiveRoleCount int            `json:"effective_role_count"`
	ProjectCount       int            `json:"project_count"`
	KeyProjects        []string       `json:"key_projects"`
	// KeyProjectIDs is the same set addressed by id rather than display name.
	// Names are what an operator reads; ids are what a link can carry without
	// breaking when a project is renamed, and what a role-scoped filter needs
	// to be exact. Both are sent because the People filter shows one and
	// matches on the other.
	KeyProjectIDs []string `json:"key_project_ids"`

	// Needs attention. Each is a count so the UI can render the semantic
	// colour it belongs to: expiring is amber, open requests accent,
	// unexplained red.
	ExpiringCount    int `json:"expiring_count"`
	OpenRequestCount int `json:"open_request_count"`
	UnexplainedCount int `json:"unexplained_count"`
	// UnseenCount: writes Zitadel accepted for this person that no read has seen back yet
	// (A-19 P10.5, the People filter Home's "Sent, not seen back" opens).
	UnseenCount int `json:"unseen_count"`

	// SoonestExpiry is the nearest expiry among this person's direct grants
	// inside the watch window, so the row can say "1 expires in 2 days"
	// rather than only "1 expiring".
	SoonestExpiry *time.Time `json:"soonest_expiry,omitempty"`

	// ObservedRoleCount / ObservedProjectCount are what Zitadel shows this
	// person holding, whoever gave it — the only numbers a screen may call
	// "their access". Nil when Observation.ReadAt is nil: not checked, not zero.
	ObservedRoleCount    *int             `json:"observed_role_count,omitempty"`
	ObservedProjectCount *int             `json:"observed_project_count,omitempty"`
	Observation          ObservationBasis `json:"observation"`
}

type ApplicationView struct {
	Application   ApplicationCatalog `json:"application"`
	ConsumedRoles []string           `json:"consumed_roles"`
	// AssignedUserCount is what Syndra decided — Recorded. ObservedUserCount is
	// what Zitadel shows holding a role on this app's project — the headline.
	AssignedUserCount int `json:"assigned_user_count"`
	// ConfirmedUserCount is how many of AssignedUserCount's people the
	// observation store also shows holding a role here — the overlap, without
	// which a surface cannot tell "given and live" from "given, and separately
	// somebody else turned up".
	ConfirmedUserCount *int             `json:"confirmed_user_count,omitempty"`
	ObservedUserCount  *int             `json:"observed_user_count,omitempty"`
	Observation        ObservationBasis `json:"observation"`
	// Claims is the apps index's Claims column (A-14 §7): the app's own
	// shape, not its project's. Absent when the shapes couldn't be read.
	Claims *AppClaimsLine `json:"claims,omitempty"`
}

// MemberApplicationView is an app as a member's apps read carries it: the app,
// and nothing counted from other people's access.
type MemberApplicationView struct {
	Application ApplicationCatalog `json:"application"`
}

// AppClaimsLine is what one app is told, in a line: its top-level keys, where
// they land, where the shape comes from, and whether its claims reach where
// its template says the app reads them.
type AppClaimsLine struct {
	Source          string   `json:"source"` // app | project_default | builtin
	Keys            []string `json:"keys"`
	Lands           string   `json:"lands"`
	TemplateID      string   `json:"template_id,omitempty"`
	TemplateChanged bool     `json:"template_changed,omitempty"`
	CopiedFrom      string   `json:"copied_from_application_id,omitempty"`
	// Reaches is check 1's verdict from Zitadel's last answer this process
	// saw; absent when it was never read, or the template names no read.
	Reaches *bool `json:"reaches,omitempty"`
}

// ApplicationSimulation is the dry run of a real token. CustomClaims is the
// exact map the Actions v2 path would append for this (user, project) pair —
// same profile resolution, same shaper, nothing invented for display.
//
// A project's token carries every claim key configured on that project, since
// Zitadel's function trigger does not say which application the token is for.
// OwnedClaims narrows that to the keys THIS application reads; ClaimOwners
// attributes the rest, so a sibling app's key is never mistaken for a bug.
type ApplicationSimulation struct {
	Application  ApplicationCatalog `json:"application"`
	User         UserProfile        `json:"user"`
	RawRoles     []string           `json:"raw_roles"`
	CustomClaims any                `json:"custom_claims"`
	OwnedClaims  []string           `json:"owned_claims"`
	ClaimOwners  []ClaimKeyOwner    `json:"claim_owners"`
}

// ClaimKeyOwner is one key present in an issued token and the profile that put
// it there. Kind is roles | attribute | static; Source names the attribute
// when Kind is attribute.
type ClaimKeyOwner struct {
	Key           string `json:"key"`
	OwnerLabel    string `json:"owner_label"`
	ApplicationID string `json:"application_id,omitempty"`
	Kind          string `json:"kind"`
	Source        string `json:"source,omitempty"`
}

// RoleKeys is "roles that exist" for the project — the same question the
// project detail page answers from the role catalog. It used to be roles
// with at least one current holder, which let a project with three
// grantable-but-unassigned roles render as having none.
type ProjectSummary struct {
	Project ProjectCatalog `json:"project"`
	// MemberCount is what Syndra decided — a Recorded fact. See
	// ConfirmedMemberCount for what the observation store confirms of it.
	MemberCount  int `json:"member_count"`
	BundleCount  int `json:"bundle_count"`
	RuleInCount  int `json:"rule_in_count"`
	RuleOutCount int `json:"rule_out_count"`
	// ConfirmedMemberCount is how many of MemberCount's people the observation
	// store also shows holding a role here — nil when Observation.ReadAt is nil.
	ConfirmedMemberCount *int `json:"confirmed_member_count,omitempty"`
	// ObservedMemberCount is how many people Zitadel shows holding any role
	// here, whoever gave it — the headline number. Nil when never observed.
	ObservedMemberCount *int             `json:"observed_member_count,omitempty"`
	Observation         ObservationBasis `json:"observation"`
	RoleKeys            []string         `json:"role_keys"`
	SampleMembers       []string         `json:"sample_members"`
}

// CatalogName is an account as a member's catalog carries it: enough to put a
// name to an id, and nothing else of the directory.
type CatalogName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type CatalogResponse struct {
	// Users is []UserProfile for an operator and []CatalogName for a member;
	// services.Catalog alone decides which.
	Users        any                  `json:"users"`
	Projects     []ProjectCatalog     `json:"projects"`
	Applications []ApplicationCatalog `json:"applications"`
}

type BundleImpact struct {
	BundleID  string        `json:"bundle_id"`
	RoleCount int           `json:"role_count"`
	Users     []UserProfile `json:"users"`
}

type DirectGrant struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	ProjectID string     `json:"project_id"`
	RoleKey   string     `json:"role_key"`
	GrantedBy string     `json:"granted_by"`
	Reason    string     `json:"reason"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	Source    string     `json:"source"`               // direct | bundle | rule | external_backfill | lifecycle_cascade
	SourceRef string     `json:"source_ref,omitempty"` // bundle_id / rule_id when source ∈ {bundle, rule}
}

// GrantExpiryAcknowledgement is an operator's recorded decision to let a grant lapse on its date.
//
// It changes nothing about the access: the expiry sweep still removes the grant when the date
// arrives. What it changes is the queue — "nobody has looked at this" and "somebody looked and
// decided" stop being indistinguishable.
type GrantExpiryAcknowledgement struct {
	By   string    `json:"by"`
	At   time.Time `json:"at"`
	Note string    `json:"note,omitempty"`
}

// ExpiringGrant is a direct grant approaching its expiry, with the acknowledgement that currently
// applies to it, if any.
type ExpiringGrant struct {
	DirectGrant
	// Acknowledged is set only while the acknowledgement is still ABOUT this grant — it was made
	// against a specific expiry date, and a grant whose date has since moved is a different
	// question that nobody has answered yet. Nothing invalidates the stored row; the read
	// compares, so a stale acknowledgement simply stops being one.
	Acknowledged *GrantExpiryAcknowledgement `json:"acknowledged,omitempty"`
}

// PendingPropagation is one buffered Syndra-mediated Zitadel grant mutation.
// `applied` is terminal success (synchronous 2xx); there is no `confirmed` state
// (design Decision 1: the self-mutation guard drops Syndra's own grant events,
// so no webhook round-trip can confirm a propagation).
type PendingPropagation struct {
	ID string `json:"id"`
	// Target is which system this row converges. Carried on the row itself
	// because the drain that dispatches it must know: a TrueNAS row pushed
	// through the Zitadel path has no project and no roles to send.
	Target         string     `json:"target"`
	OpType         string     `json:"op_type"` // add | revoke | replace | apply
	UserID         string     `json:"user_id"`
	ProjectID      string     `json:"project_id"`
	RoleKeys       []string   `json:"role_keys"`
	Source         string     `json:"source"`               // direct | bundle | rule | external_backfill | lifecycle_cascade
	SourceRef      string     `json:"source_ref,omitempty"` // bundle/rule id for cascade rows; drives worklist attribution
	RuleFrom       *RuleFrom  `json:"rule_from,omitempty"`  // a rule's row: the role that set it off
	CascadeID      string     `json:"cascade_id,omitempty"` // shared by every write one triggering event produced
	ZitadelGrantID string     `json:"zitadel_grant_id,omitempty"`
	Status         string     `json:"status"` // pending | in_flight | applied | failed | superseded | abandoned
	Attempts       int        `json:"attempts"`
	LastError      string     `json:"last_error,omitempty"`
	InitiatedBy    string     `json:"initiated_by"`
	CreatedAt      time.Time  `json:"created_at"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	// Reason is why it was queued, for a row whose project and roles say
	// nothing: an add-on convergence. Empty on rows queued before it was kept.
	Reason string `json:"reason,omitempty"`
	// Said is, on a Zitadel row, Reason as a person said it (db.Said: none
	// for Syndra's own labels): the only reason Pending changes quotes.
	Said string `json:"said,omitempty"`
	// WaitReason is why it waits for the operator: role_waits (the role
	// always waits), halted:<reason> (meant to go, and the send stopped), or
	// manual (a bundle or rule set to wait, before the switch over). Empty for
	// rows from before roles that wait.
	WaitReason string `json:"wait_reason,omitempty"`
	// SendsOnItsOwn says the background runner sends this row without an
	// operator (db.sendsOnItsOwn: a revoke, or a withdraw-only row). The one
	// answer a screen gives to "does this wait for Send?".
	SendsOnItsOwn bool `json:"sends_on_its_own"`
	// HeldBy is the functions the add-on last named when it held this change
	// for its version check (propagation_outbox.held_by, design-version-check
	// §14): non-empty is the version hold's wait reason. Function names are
	// the app's own words, for Advanced only; Basic says only that it waits.
	HeldBy []string `json:"held_by,omitempty"`
	// NotBefore is when a row Zitadel didn't take is tried again: set by a
	// requeue, nil on a row never tried. The background drain sends it then,
	// unless it waits for the operator.
	NotBefore *time.Time `json:"not_before,omitempty"`
	// Retry is where it stands under the one retry model (extcall): filled by
	// the Pending changes read for a row Syndra sends again on its own.
	Retry *extcall.RetryState `json:"retry,omitempty"`
}

// RuleFrom is the role that set off a rule's outbox row: the first role of the
// rule that reaches the row's role, the step before it in a chain. Kept on the
// row when it is written (payload_json.rule_from), so a later edit to the rule
// doesn't rename what set the row off (task 1.6a). Absent on rows written
// before it was kept.
type RuleFrom struct {
	ProjectID string `json:"project_id"`
	RoleKey   string `json:"role_key"`
}

// CascadeSummary is one cascade-originated outbox write, as it appears inside
// the CascadeGroup that Change history renders. `Status` is the row's own —
// applied, waiting or failed — because a group is only readable as a group when
// each write in it says which it was.
//
// It once backed a second, flat feed of its own (GET /propagations/cascades).
// That endpoint is gone: one entry per cascade is the readable unit, and one
// row per write was the same data with the causation removed.
type CascadeSummary struct {
	ID          string     `json:"id"`
	OpType      string     `json:"op_type"` // add | revoke | replace
	UserID      string     `json:"user_id"`
	ProjectID   string     `json:"project_id"`
	RoleKeys    []string   `json:"role_keys"`
	Source      string     `json:"source"`               // bundle | rule | lifecycle_cascade
	SourceRef   string     `json:"source_ref,omitempty"` // originating bundle/rule id
	RuleFrom    *RuleFrom  `json:"rule_from,omitempty"`  // a rule's row: the role that set it off
	CascadeID   string     `json:"cascade_id,omitempty"`
	Status      string     `json:"status"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	// ConfirmedAt is when a post-write read of Zitadel showed this write actually
	// landed — set only after `status` is already "applied", never before. An
	// applied write with no ConfirmedAt is one Syndra sent but has not yet
	// verified; the two must never be collapsed into one "went through" fact.
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
}

// CascadeGroup is Change history's unit: every write one triggering event
// produced, collapsed into one entry. An operator reads consequence, not a
// diff — "8 applied", "2 waiting", "no writes" is the whole vocabulary, and a
// half-applied cascade has to be visible AS a half-applied cascade.
type CascadeGroup struct {
	CascadeID string `json:"cascade_id"`
	Source    string `json:"source"`               // bundle | rule | lifecycle_cascade
	SourceRef string `json:"source_ref,omitempty"` // originating bundle/rule id
	// Said is the operator's words for the change, when they gave some (a
	// bulk bundle assign or remove asks for them), as db.Said leaves them.
	Said    string `json:"said,omitempty"`
	Applied int    `json:"applied"`
	Waiting int    `json:"waiting"`
	Failed  int    `json:"failed"`
	// Confirmed counts the Applied writes that also have a ConfirmedAt — read
	// back from Zitadel and found actually there, not just sent. Always <=
	// Applied; the gap is what "sent" and "confirmed" disagree about.
	Confirmed int              `json:"confirmed"`
	UserIDs   []string         `json:"user_ids"`
	Writes    []CascadeSummary `json:"writes"`
	StartedAt time.Time        `json:"started_at"`
	SettledAt *time.Time       `json:"settled_at,omitempty"`
}

// DriftItem is one out-of-band grant discrepancy awaiting operator triage.
// target_only: exists on the target, no Syndra intent. syndra_only: Syndra
// expects it (direct grant), the target lacks it. No item resolves
// automatically. Which target drifted is the row's `target` column, not part of
// the drift type — `zitadel_only` was the pre-add-on name and would be a false
// statement on any target that is not Zitadel.
type DriftItem struct {
	ID string `json:"id"`

	// Target names what drifted. Every other field on this row is a statement
	// about that target — a role key means nothing without knowing whose role
	// catalogue it belongs to, and "unexplained access" is unexplained
	// somewhere in particular.
	Target string `json:"target"`

	UserID            string     `json:"user_id"`
	ProjectID         string     `json:"project_id"`
	RoleKeys          []string   `json:"role_keys"`
	ZitadelGrantID    string     `json:"zitadel_grant_id,omitempty"`
	DetectedAt        time.Time  `json:"detected_at"`
	DetectionSource   string     `json:"detection_source"` // webhook | reconciliation_sweep
	DriftType         string     `json:"drift_type"`       // target_only | syndra_only
	Status            string     `json:"status"`           // pending_triage | attributed | revoked | marked_external
	ResolvedAt        *time.Time `json:"resolved_at,omitempty"`
	ResolvedBy        string     `json:"resolved_by,omitempty"`
	ResolutionPayload string     `json:"resolution_payload_json,omitempty"`

	// Evidence — who made this upstream and when. Nullable by design: the
	// reconciliation sweep compares grant sets and genuinely cannot know the
	// actor, and an invented one is worse than an absent one. The triage row
	// says "we don't know who" rather than guessing.
	UpstreamActor     string     `json:"upstream_actor,omitempty"`
	UpstreamCreatedAt *time.Time `json:"upstream_created_at,omitempty"`
	LastSeenAt        *time.Time `json:"last_seen_at,omitempty"`

	// ObservedAt cites the org observation this finding was read from — what
	// Zitadel returned, and when, in the complete-or-not read the sweep
	// consumed. Nil for a webhook detection, which observed nothing itself.
	ObservedAt *time.Time `json:"observed_at,omitempty"`

	// AttributionUnavailable and EventPossiblyMissed are DERIVED AT READ TIME
	// (db.GetDriftItems / db.GetDriftItem), never stored — see the comment on
	// db.driftItemSelect. The first says Syndra cannot name who made this
	// change; the second is a separate, narrower claim that the usual way it
	// would have found out — an event from Zitadel — probably did not arrive.
	// Say them separately on screen: one is a fact about the evidence, the
	// other is a fault report about Syndra's own plumbing.
	AttributionUnavailable bool `json:"attribution_unavailable,omitempty"`
	EventPossiblyMissed    bool `json:"event_possibly_missed,omitempty"`
}

// GrantProvenance is where an entitlement came from, and when the target was
// last seen holding it.
//
// It answers one question: is this the same thing Syndra applied? A drift row
// that cannot answer it makes every removal look like a stranger.
type GrantProvenance struct {
	// GrantedBy, GrantedAt and Reason are the decision Syndra recorded when the
	// access was given. Empty when the ledger no longer holds it — which is
	// itself an answer, and a different one.
	GrantedBy string     `json:"granted_by,omitempty"`
	GrantedAt *time.Time `json:"granted_at,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	// Source says whether a person granted this directly or a bundle or rule
	// derived it, with SourceRef naming which. "The rule that gives every
	// member the workshop role" and "somebody granted this by hand" are
	// different findings wearing the same row.
	Source    string `json:"source,omitempty"`
	SourceRef string `json:"source_ref,omitempty"`
	// AppliedAt is when the TARGET ACCEPTED Syndra's write, with AppliedBy the
	// actor the propagation was attributed to.
	//
	// The strongest thing Syndra can say about a removed entitlement, and the
	// only one available when no read ever saw it: a grant applied at noon and
	// removed at one is invisible to every observation and plain here. "Syndra
	// applied this at 12:04 on Mandy's approval, and it is not there now" is a
	// different row from "expected, missing".
	AppliedAt *time.Time `json:"applied_at,omitempty"`
	AppliedBy string     `json:"applied_by,omitempty"`
	// LastObservedAt is when a complete read last saw the TARGET holding it.
	// The pair (granted, last observed) is what makes a removal legible: it
	// existed, it was live this morning, it is gone now.
	LastObservedAt *time.Time `json:"last_observed_at,omitempty"`
	// ExpiresAt is when the grant was due to lapse anyway. A removal three days
	// before an expiry is a different conversation from one with none.
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// DriftTriageItem is a DriftItem enriched for the triage queue: enough context
// on the row to answer "what is this, and what happens if I revoke it" without
// a click. Computed on read; nothing here is persisted.
type DriftTriageItem struct {
	DriftItem

	// RoleGroup is the catalogue group of the drifting role ("Safety-gated",
	// "Open bench"). Empty when the role is not in the catalogue at all —
	// see RoleInCatalogue, which is its own kind of finding.
	RoleGroup string `json:"role_group,omitempty"`

	// RoleInCatalogue is false when the role no longer exists in Syndra.
	// Adopting such a row would recreate a retired role, so the UI says so.
	// Read it only together with RoleCatalogueApplies.
	RoleInCatalogue bool `json:"role_in_catalogue"`

	// RoleCatalogueApplies is false on a target that has no role catalogue at
	// all. RoleInCatalogue is then meaningless rather than false: nothing was
	// retired, because there was never a catalogue to retire it from. Without
	// this the UI would report every add-on drift row as a retired role.
	RoleCatalogueApplies bool `json:"role_catalogue_applies"`

	// UserStatus mirrors the directory ("active", "departed", …) and
	// UserIsServiceAccount marks machine accounts, for which "adopt" is the
	// wrong verb and "owned elsewhere" is almost always the right one.
	UserStatus           string `json:"user_status,omitempty"`
	UserIsServiceAccount bool   `json:"user_is_service_account"`

	// Provenance is the history of the grant this row is about, for a
	// `syndra_only` row: the same entitlement Syndra applied, not an
	// independent finding that appeared from nowhere.
	//
	// A removal detected by comparing two sets reads, on the row, exactly like
	// an unexplained absence — and an operator triaging it has no way to know
	// that Syndra granted this deliberately, who did, why, and that the target
	// was holding it as recently as this morning. Every one of those changes
	// what they should do about it.
	//
	// Computed on read from the ledger and the last observation, never stored:
	// a copy would be a second account of the same history, free to disagree
	// with the row it came from.
	Provenance *GrantProvenance `json:"provenance,omitempty"`

	// OtherItemsForUser is how many OTHER pending items this same person has.
	// "Mandy has 2 more items" is the context that changes a revoke decision.
	OtherItemsForUser int `json:"other_items_for_user"`
}

// DriftSummary feeds the red dashboard callout + sidebar dot: pending count
// plus a top-N preview for the "top-3 + Triage all →" callout.
type DriftSummary struct {
	Count int         `json:"count"`
	Top   []DriftItem `json:"top,omitempty"`
}

// ExternalGrantExclusion is an operator "this is legitimately external" marker
// keyed by (user, project, role) — future detections for the triple are filtered.
type ExternalGrantExclusion struct {
	// Target scopes the exclusion. "This grant is legitimately external" is
	// true of one target at a time: the same triple on another target is a
	// different grant, made by different hands, and silencing it here would
	// silence a finding nobody looked at.
	Target    string    `json:"target"`
	UserID    string    `json:"user_id"`
	ProjectID string    `json:"project_id"`
	RoleKey   string    `json:"role_key"`
	MarkedBy  string    `json:"marked_by"`
	MarkedAt  time.Time `json:"marked_at"`
	Reason    string    `json:"reason,omitempty"`
}

type AccessRequest struct {
	// Kind is "access" (a role they don't have) or "extend" (keep one that
	// ends for longer: the grant's end moves, the role is never given twice).
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	RequesterID   string `json:"requester_id"`
	ProjectID     string `json:"project_id"`
	RoleKey       string `json:"role_key"`
	Justification string `json:"justification"`
	DurationDays  *int   `json:"duration_days,omitempty"`
	// AskedUntil is the end date the ask named ("until the end of term"). When
	// set, approving gives the grant that end, however late it is decided;
	// DurationDays is then only what it was worth when asked.
	AskedUntil *time.Time `json:"asked_until,omitempty"`
	Status     string     `json:"status"`
	ReviewerID string     `json:"reviewer_id,omitempty"`
	ReviewNote string     `json:"review_note,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	// Holding is what the requester has of the role now, read for a waiting
	// request so the person deciding sees what approving would change.
	Holding *RequestHolding `json:"holding,omitempty"`
	// CurrentUntil and Until are set on a waiting extension only: the end the
	// requester has now (absent when it has none or has lapsed) and the end
	// approving would set, so the queue shows what Approve will do.
	CurrentUntil *time.Time `json:"current_until,omitempty"`
	Until        *time.Time `json:"until,omitempty"`
	// EndedBefore and EndsAfter are what a settled extension remembers: the
	// end the person had when it was decided, and the end approval set (null
	// for no end date on an approved one). A declined one has EndedBefore only.
	EndedBefore *time.Time `json:"ended_before,omitempty"`
	EndsAfter   *time.Time `json:"ends_after,omitempty"`
}

// The three things a person can already have of a role they ask for.
const (
	HoldingNone    = "none"
	HoldingUntil   = "until"
	HoldingForGood = "for_good"
)

// QueuedChange is a change Syndra queued and hasn't sent, which an action
// would cancel. Said to the operator before they confirm (owner, 15 Oct).
type QueuedChange struct {
	ID        string   `json:"id"`
	OpType    string   `json:"op_type"`
	UserID    string   `json:"user_id"`
	ProjectID string   `json:"project_id"`
	RoleKeys  []string `json:"role_keys"`
	Source    string   `json:"source"`
	// SourceRef is the bundle or rule the change came from: a revoke answers
	// only an add from the same one (db.Answers). Not said to anyone.
	SourceRef   string `json:"-"`
	InitiatedBy string `json:"initiated_by"`
	// Reason is the row's reason column as stored; Said is it as a person
	// said it (db.Said: none for Syndra's own labels), the only one quoted.
	Reason   string    `json:"-"`
	Said     string    `json:"said,omitempty"`
	QueuedAt time.Time `json:"queued_at"`
}

// RequestHolding is what a requester already has of the role they ask for.
type RequestHolding struct {
	Kind  string     `json:"kind"`
	Until *time.Time `json:"until,omitempty"`
	// Waiting: given, and not yet sent to Zitadel.
	Waiting bool `json:"waiting,omitempty"`
}

type GovernanceSummary struct {
	PendingRequests    []AccessRequest           `json:"pending_requests"`
	ExpiringGrants     []DirectGrant             `json:"expiring_grants"`
	CleanupHints       []string                  `json:"cleanup_hints"`
	PendingPropagation PendingPropagationSummary `json:"pending_propagation"`
	Drift              DriftSummary              `json:"drift"`
	// UnreconciledTargets are the targets Syndra currently cannot vouch for.
	//
	// It belongs beside the drift count and not inside it, because it is the
	// reason a drift count may be wrong: a nightly sweep that has been unable to
	// reach a target for a week looks, on every surface an operator opens, like
	// a week with no drift. The absence of findings and the absence of readings
	// are the same silence, and only one of them is good news.
	UnreconciledTargets []UnreconciledTarget `json:"unreconciled_targets"`
	// MergeFindings is how many differences a reconciliation found and was not
	// entitled to resolve — a value the target moved and Syndra did not, a value
	// both moved differently, or an account that is gone.
	//
	// Counted here beside the drift count and not inside it, because they are
	// different questions: drift is access nobody can explain, and this is a
	// disagreement about access everybody can explain and nobody has decided.
	// A finding that cannot be counted on this page sits behind a landing screen
	// saying nothing needs a person — which is the one thing it must never say
	// while one does.
	MergeFindings int `json:"merge_findings"`
	// UnconfirmedWrites are writes Zitadel accepted that no read has since
	// observed, old enough that the gap is a finding rather than Zitadel's read
	// projection catching up (`one-truth-many-checks`: accepted is not
	// confirmed).
	//
	// Beside PendingPropagation and not inside it, because the two sit at
	// opposite ends of the write path and mean opposite things: pending is
	// "Syndra has not sent this yet", this is "Syndra sent it, Zitadel said
	// yes, and nobody has since seen it land." Folding them together would
	// hide which one an operator is looking at.
	UnconfirmedWrites UnconfirmedWriteSummary `json:"unconfirmed_writes"`
	// StoppedSystems are the systems whose add-on stopped a function, or a
	// function for one account, after their app accepted a change twice and
	// didn't make it (design-version-check §12.2, §12.5): Home's item. From
	// the health monitor's last answered report, so no page read reaches the
	// add-on.
	StoppedSystems []StoppedSystem `json:"stopped_systems"`
}

// StoppedSystem is one system Home names for a stopped function: its product,
// for "{product} didn't do what Syndra asked on {system}", and the people who
// left that it keeps access for (the waiting-removals count, §9).
type StoppedSystem struct {
	Target   string `json:"target"`
	Product  string `json:"product,omitempty"`
	Removals int    `json:"removals"`
}

// UnconfirmedWrite is one accepted write no read has since observed.
//
// Restated here rather than reusing `db.PendingPropagationRow` because
// `models` must not import `db` — the mapping happens at the service seam,
// same as `UnreconciledTarget`.
type UnconfirmedWrite struct {
	ID        string    `json:"id"`
	OpType    string    `json:"op_type"`
	UserID    string    `json:"user_id"`
	ProjectID string    `json:"project_id,omitempty"`
	RoleKeys  []string  `json:"role_keys,omitempty"`
	AppliedAt time.Time `json:"applied_at"`
}

// UnconfirmedWriteSummary is the counted form for the dashboard, plus a
// preview of the oldest rows — mirrors DriftSummary's Count+Top shape.
type UnconfirmedWriteSummary struct {
	Count int                `json:"count"`
	Top   []UnconfirmedWrite `json:"top,omitempty"`
	// Users counts the unconfirmed writes per person, over every row read rather than
	// the preview. Not sent: the People index uses it for its "not seen back" filter.
	Users map[string]int `json:"-"`
}

// UnreconciledTarget is one target Syndra has not read for itself, and since
// when.
//
// Restated here rather than reusing `db.TargetReconciliation` because `models`
// must not import `db`; the mapping happens at the service seam. Only the
// unreconciled rows reach this type, so `Since` is never nil — the "reconciled
// fine" case is an absence from the list rather than a row saying so.
type UnreconciledTarget struct {
	Target string `json:"target"`
	// Since is when Syndra stopped being able to vouch for it. Preserved across
	// repeated failed sweeps, so the age grows rather than resetting every tick.
	Since time.Time `json:"since"`
	// LastSeen is the last time Syndra read the target for itself, which may be
	// long before Since or absent entirely for a target never read.
	LastSeen *time.Time `json:"last_seen,omitempty"`
	// Reason is the first failure of the outage, not the latest — the one that
	// started it is the one that explains it.
	Reason string `json:"reason,omitempty"`
}

// PendingPropagationSummary surfaces the outbox depth + reachability so the UI
// can render the amber "N changes awaiting Zitadel" callout and gate the
// operator's "Resume now" action on whether Zitadel is reachable at all.
type PendingPropagationSummary struct {
	Count            int  `json:"count"`
	ZitadelReachable bool `json:"zitadel_reachable"`
}

type TopologyNode struct {
	ID          string            `json:"id"`
	Label       string            `json:"label"`
	Kind        string            `json:"kind"`
	ProjectID   string            `json:"project_id,omitempty"`
	Description string            `json:"description,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

type TopologyEdge struct {
	ID     string            `json:"id"`
	Source string            `json:"source"`
	Target string            `json:"target"`
	Kind   string            `json:"kind"`
	Label  string            `json:"label"`
	Meta   map[string]string `json:"meta,omitempty"`
}

type TopologyGraph struct {
	Nodes []TopologyNode `json:"nodes"`
	Edges []TopologyEdge `json:"edges"`
}

// Role represents a role created/managed through Syndra, stored locally.
type Role struct {
	ID                string    `json:"id"`
	ProjectID         string    `json:"project_id"`
	RoleKey           string    `json:"role_key"`
	DisplayName       string    `json:"display_name"`
	Description       string    `json:"description"`
	Group             string    `json:"group"`
	ClonedFromProject string    `json:"cloned_from_project,omitempty"`
	ClonedFromRole    string    `json:"cloned_from_role,omitempty"`
	CreatedBy         string    `json:"created_by"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ShadowCredential is the record that a member has set a credential on a
// target, and when. It holds no credential: the value is forwarded to the
// target and kept nowhere (change `addon-platform` group 11).
type ShadowCredential struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	RotatedAt *time.Time `json:"rotated_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// ShadowCredentialAudit records credential lifecycle events.
type ShadowCredentialAudit struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Action    string    `json:"action"`
	ActorID   string    `json:"actor_id"`
	IPAddress string    `json:"ip_address"`
	CreatedAt time.Time `json:"created_at"`
}

// ShadowCredentialStatus is the user-facing view (no hash exposed).
type ShadowCredentialStatus struct {
	HasCredential bool `json:"has_credential"`
	// NeedsReEnrolment is a member who enrolled before the bridge was retired.
	// Their hash is gone and the system it was for does not exist, so they have
	// to set a new one — and "you enrolled before the change" is a different
	// sentence from "you have never set one" to somebody who remembers doing it.
	NeedsReEnrolment bool       `json:"needs_re_enrolment,omitempty"`
	CreatedAt        *time.Time `json:"created_at,omitempty"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
	RotatedAt        *time.Time `json:"rotated_at,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
}

// ObservationBasis is what a Recorded count rests on: whether Zitadel has
// ever been asked, when the covering read last happened, and whether it saw
// everything or only part of it.
//
// One basis covers a whole response, not a row — every CatalogRole or
// ProjectSummary in the same answer carries an identical copy, so a surface
// can read `[0].observation` and state the freshness once rather than once
// per row. Shaped to match `ReadState` in ui/src/components/ui/ReadFreshness.tsx
// (`read_at`/`current`/`truncated`) so a surface renders it with that
// component instead of inventing its own wording.
type ObservationBasis struct {
	// ReadAt is nil when nothing has ever been observed — db.ErrNoObservation.
	// That must render as "not checked yet", never as an age of zero.
	ReadAt *time.Time `json:"read_at,omitempty"`
	// Current is false when the last attempt to observe failed outright —
	// "Zitadel did not answer" — as opposed to succeeding but stopping at a
	// cap. A confirmed count under a non-current basis is the store's last
	// known answer, not a fresh one.
	Current bool `json:"current"`
	// Truncated is true when the covering read stopped at its cap. Orthogonal
	// to Current: a capped read is still a real, current read, just not a
	// complete one, and absence can never be concluded from it.
	Truncated bool `json:"truncated"`
}

// ConcludesAbsence is the one footing for "Zitadel does not show it": a read
// happened, it was current, and it was complete. Anything less can only say
// what it saw, never what is missing.
func (b ObservationBasis) ConcludesAbsence() bool {
	return b.ReadAt != nil && b.Current && !b.Truncated
}

// RoleStanding is the one answer to "does this person hold this role": five
// values, worked out once by the backend (services.standingOf), only rendered
// by the UI. Holding is observed: held means Zitadel shows it. On the wire it
// is null when Zitadel has not been read completely and no outbox row settles
// it, because absence can't be concluded then.
type RoleStanding string

const (
	// StandingHeld: Zitadel shows it. No reasons means Syndra didn't give it.
	StandingHeld RoleStanding = "held"
	// StandingSent: Zitadel accepted the give and hasn't shown it back yet.
	StandingSent RoleStanding = "sent"
	// StandingWaiting: the give is recorded and waits to be sent.
	StandingWaiting RoleStanding = "waiting"
	// StandingRemoving: a removal is queued or sent and Zitadel still shows
	// it, so the person still holds it.
	StandingRemoving RoleStanding = "removing"
	// StandingNotHeld: a complete read doesn't show it. With reasons, it was
	// given and isn't in Zitadel.
	StandingNotHeld RoleStanding = "not_held"
)

// AccessHistory is one person's roles over a window (A-24 §9, access over
// time; GET /users/{id}/access-history). The runs are Syndra's records; whether
// a role is held today is its Standing, from the same read as the person page.
type AccessHistory struct {
	// Since is the window's first makerspace day, as asked.
	Since string `json:"since"`
	// Truncated says the row cap left the oldest endings off: whole spans,
	// not drawn at all, so the card says earlier ones this year are left off.
	Truncated bool          `json:"truncated"`
	Roles     []RoleHistory `json:"roles"`
}

// RoleHistory is one role's runs in the window, oldest first.
type RoleHistory struct {
	ProjectID           string        `json:"project_id"`
	ProjectName         string        `json:"project_name"`
	ProjectNameResolved bool          `json:"project_name_resolved"`
	RoleKey             string        `json:"role_key"`
	Standing            *RoleStanding `json:"standing"`
	// Ends is when a role the records still give ends (EffectiveRole.Ends);
	// nil for one that never ends or is no longer given.
	Ends *time.Time `json:"ends,omitempty"`
	Runs []RoleRun  `json:"runs"`
}

// RoleRun is one unbroken hold on a role. From nil: no record says when it
// began. To nil: the records give it today (or Zitadel shows it).
type RoleRun struct {
	From *time.Time `json:"from"`
	To   *time.Time `json:"to"`
}

// CatalogRole is the computed view for the global role inventory.
//
// Group and the ClonedFrom pair come from the local roles table when Syndra
// created the role. Both are load-bearing on screen: Group is what separates
// "Safety-gated" from "Open bench" at a glance, and clone provenance is how an
// operator knows two similar roles are deliberately related rather than an
// accidental duplicate.
type CatalogRole struct {
	// WaitsForSend: anyone gaining or losing this role waits in Pending
	// changes until the operator sends it (Roles that wait, N14 B).
	WaitsForSend bool `json:"waits_for_send"`

	ProjectID         string `json:"project_id"`
	ProjectName       string `json:"project_name"`
	RoleKey           string `json:"role_key"`
	DisplayName       string `json:"display_name"`
	Description       string `json:"description"`
	Group             string `json:"group,omitempty"`
	ClonedFromProject string `json:"cloned_from_project,omitempty"`
	ClonedFromRole    string `json:"cloned_from_role,omitempty"`
	BundleCount       int    `json:"bundle_count"`
	RuleCount         int    `json:"rule_count"`
	// AssignedUserCount is what Syndra decided — a Recorded fact, never
	// presentable as somebody having access. See ConfirmedUserCount.
	AssignedUserCount int    `json:"assigned_user_count"`
	IsUnused          bool   `json:"is_unused"`
	Source            string `json:"source"` // "syndra" | "demo" | "referenced"
	// ConfirmedUserCount is how many of AssignedUserCount's holders the
	// observation store also shows holding the role — nil when Observation.ReadAt
	// is nil, because "not checked yet" must never render as a confirmed zero.
	ConfirmedUserCount *int `json:"confirmed_user_count,omitempty"`
	// ObservedUserCount is how many people Zitadel shows holding the role,
	// whoever gave it — the headline number. Nil when never observed.
	ObservedUserCount *int             `json:"observed_user_count,omitempty"`
	Observation       ObservationBasis `json:"observation"`
}

// InsightsFindings is the read-only "what is odd about how access is arranged"
// report (Insights I2). Everything in it derives from the one access snapshot,
// so it can never disagree with the holder counts elsewhere.
type InsightsFindings struct {
	// ReadAt is when Zitadel was last observed; nil when it never has been.
	ReadAt       *time.Time           `json:"read_at,omitempty"`
	SingleRoutes []InsightSingleRoute `json:"single_routes"`
	Unused       InsightUnused        `json:"unused"`
	Overlaps     []InsightOverlap     `json:"overlaps"`
}

// InsightSource is the one bundle or rule a role mostly arrives through.
type InsightSource struct {
	Kind string `json:"kind"` // "bundle" | "rule"
	ID   string `json:"id"`
	Name string `json:"name"`
}

// InsightSingleRoute: of Holders people holding a role, OnlyThatWay hold it
// through Source and nothing else.
type InsightSingleRoute struct {
	ProjectID   string        `json:"project_id"`
	RoleKey     string        `json:"role_key"`
	Source      InsightSource `json:"source"`
	OnlyThatWay int           `json:"only_that_way"`
	Holders     int           `json:"holders"`
}

type InsightUnused struct {
	Roles    []RoleGrant           `json:"roles"`
	Bundles  []InsightUnusedBundle `json:"bundles"`
	Projects []InsightProjectRef   `json:"projects"`
}

// InsightUnusedBundle gives every holder nothing they do not already have.
type InsightUnusedBundle struct {
	BundleID string `json:"bundle_id"`
	Name     string `json:"name"`
	Holders  int    `json:"holders"`
}

type InsightProjectRef struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
}

type InsightBundleRef struct {
	BundleID string `json:"bundle_id"`
	Name     string `json:"name"`
}

// InsightOverlap is two bundles whose latest versions share roles.
type InsightOverlap struct {
	A      InsightBundleRef `json:"a"`
	B      InsightBundleRef `json:"b"`
	Shared []RoleGrant      `json:"shared"`
	AOnly  []RoleGrant      `json:"a_only"`
	BOnly  []RoleGrant      `json:"b_only"`
}

// InsightsWho answers "who has this and not that".
type InsightsWho struct {
	People []InsightPerson `json:"people"`
}

// InsightPerson carries how they hold the `has` side — the reasons straight from
// the snapshot, so the answer explains itself the way every other surface does.
type InsightPerson struct {
	UserID string       `json:"user_id"`
	Name   string       `json:"name"`
	Email  string       `json:"email"`
	How    []RoleReason `json:"how"`
}

// InsightsWhatIf is the answer to "if this changed, who would gain and lose
// what" (Insights I3). Nothing was changed to produce it.
type InsightsWhatIf struct {
	Change    InsightsWhatIfChange  `json:"change"`
	Gains     []InsightWhatIfPerson `json:"gains"`
	Losses    []InsightWhatIfPerson `json:"losses"`
	Unchanged int                   `json:"unchanged"`
	// ReadAt is when Zitadel was last observed; nil when it never has been.
	ReadAt *time.Time `json:"read_at,omitempty"`
}

// InsightsWhatIfChange is the hypothetical, and also the request body's
// "change". Which fields apply depends on Kind.
type InsightsWhatIfChange struct {
	Kind      string `json:"kind"`
	BundleID  string `json:"bundle_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	RoleKey   string `json:"role_key,omitempty"`
	RuleID    string `json:"rule_id,omitempty"`
	// rule_added: ProjectID/RoleKey are the rule's source and these its
	// target; RuleID, when set, is the rule the new one replaces (an edit).
	TargetProjectID string `json:"target_project_id,omitempty"`
	TargetRoleKey   string `json:"target_role_key,omitempty"`
	// bundle_assigned / bundle_unassigned: the one person it is about.
	UserID string `json:"user_id,omitempty"`
}

type InsightWhatIfPerson struct {
	UserID string      `json:"user_id"`
	Name   string      `json:"name"`
	Roles  []RoleGrant `json:"roles"`
}
