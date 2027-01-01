package addons

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"syndra/internal/db"
)

// The read legs of the transport: `POST /plan` and `GET /subjects` (design §5).
//
// Neither mutates, so neither carries a call id, a durable record, or a
// one-shot token — those exist to stop a mutation happening twice, and a read
// that happens twice is a read. What they DO share with the mutating legs is
// `doAuthenticated`: the manifest a policy is intersected against, the diff an
// operator approves, and the inventory an operator adopts from are all decisions
// the backend makes from what the add-on says, so the channel carrying them has
// to be as trustworthy as the one carrying the write.
//
// They differ from each other in one way worth stating. A plan is a question
// about a proposed change and is only ever asked of a reachable target. A
// subjects read deliberately survives an outage: the add-on answers from its
// mirror and labels the answer stale, because the alternative — an empty list —
// is a statement that the target holds no accounts, and every consumer here
// would act on it.

// PlanSubject is one subject inside a proposed change.
//
// It carries no fingerprint: this call is where a fingerprint comes from. It
// carries no call id and no plan id for the same reason — the plan being asked
// for is what will get one.
type PlanSubject struct {
	Subject string
	// Email is what a username is derived from, for a subject with no account on
	// the target yet. Absent for a subject that already has one, where the
	// recorded binding is authoritative.
	Email string
	// Desired is the resolved set by field name, exactly as an apply would carry
	// it — a plan computed from a different set than the apply sends is a plan
	// of nothing.
	Desired map[string]json.RawMessage
}

// SubjectOutcome is what would happen to one subject, in the same shape the
// apply returns afterwards, so one renderer serves the diff and the result.
type SubjectOutcome struct {
	Subject     string `json:"subject"`
	Effect      string `json:"effect"`
	Detail      string `json:"detail"`
	Consequence string `json:"consequence,omitempty"`
	Username    string `json:"username,omitempty"`
	// AccountID and Standing name the account the outcome is about, and
	// whether it can be used yet; both present only when an account exists.
	AccountID string    `json:"account_id,omitempty"`
	Standing  *Standing `json:"standing,omitempty"`
	// Fingerprint is the state this outcome was computed against. The apply
	// carries it back and the add-on refuses if the subject moved since.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Conflict is set when an unbound account already holds the name this
	// subject's account would be created under. Reported rather than resolved:
	// that account may belong to somebody else entirely, and adopting it
	// silently would hand them this subject's entitlements.
	Conflict *BindingConflict `json:"conflict,omitempty"`
}

// BindingConflict is a binding that names no account because the account it
// would name is not the subject's alone to have (common/binding_conflict.json).
// Username and AccountID are the HOLDER's, never the subject's account; an
// ambiguous key has Holders instead, none of them named.
type BindingConflict struct {
	// Reason is name_held, number_held, ambiguous or claimed_twice.
	Reason    string           `json:"reason"`
	Username  string           `json:"username"`
	AccountID string           `json:"account_id"`
	Holders   []ConflictHolder `json:"holders,omitempty"`
	// Adoptable says account.adopt would bind the holder to this subject as
	// things stand. A conflict that is not adoptable must not be offered as a
	// one-click resolution.
	Adoptable bool `json:"adoptable"`
	// BoundTo names the subject already holding it, when one does.
	BoundTo string `json:"bound_to,omitempty"`
	// Detail and Next are the add-on's words: what the conflict is, and what
	// an operator does next. Shown as written.
	Detail string `json:"detail,omitempty"`
	Next   string `json:"next,omitempty"`
}

// ConflictNameHeld is the one conflict reason a create shares with a binding
// (common/binding_conflict.json: "the derived one, or the one the binding is
// recorded under"); every other reason is a recorded binding's.
const ConflictNameHeld = "name_held"

// Two of the other reasons (common/binding_conflict.json), each a recorded
// binding's, which a finding's resolution reads (resolutionFits).
const (
	ConflictNumberHeld   = "number_held"
	ConflictClaimedTwice = "claimed_twice"
)

// ConflictHolder is one account an ambiguous key names
// (common/binding_conflict.json#/$defs/Holder).
type ConflictHolder struct {
	Username  string `json:"username"`
	AccountID string `json:"account_id"`
}

// SubjectConflict is one entry of /subjects' conflicts: a subject whose
// binding names no account in that read (subjects.json#/$defs/Conflict).
type SubjectConflict struct {
	Subject string `json:"subject"`
	BindingConflict
}

// PlanResult is the whole answer, plus what the backend learned about the call.
type PlanResult struct {
	Outcomes []SubjectOutcome `json:"outcomes"`
	// Current says the add-on computed this against a live read. False means it
	// answered from its mirror because the target was unreachable, and the plan
	// the backend issues from it is provisional: recorded, labelled with the
	// age below, and gated by a re-fingerprint on the target's return rather
	// than by a clock (design §8).
	Current bool `json:"current"`
	// TakenAt is when the read behind these outcomes happened, which is the age
	// a provisional plan is labelled with.
	TakenAt time.Time `json:"taken_at"`
	// Truncated says the read hit the add-on's cap. The add-on already blocks
	// the outcomes that would have concluded an absence from it; this is carried
	// so the surface can say why a cohort came back mostly blocked.
	Truncated bool `json:"truncated"`
	// Stale is why the plan is not current, as the add-on said it; nil when
	// it is.
	Stale   *Stale  `json:"-"`
	Outcome Outcome `json:"-"`
	Status  int     `json:"-"`
	Err     error   `json:"-"`
	// LifecycleRefusal is the add-on declining while draining or read-only. A
	// plan is a read and is not gated by lifecycle state on this add-on, so it
	// is carried for completeness rather than expected.
	LifecycleRefusal bool `json:"-"`
	// Why is Unread of a plan that is not one: who is down, and why.
	Why Why `json:"-"`
	// Code is the add-on's own code on a refusal, as ApplyResponse.Code: a
	// re-plan is held for the app's version on TARGET_VERSION_UNSUPPORTED,
	// whatever functions it names.
	Code string `json:"-"`
	// Held is a TARGET_VERSION_UNSUPPORTED refusal's details, as
	// ApplyResponse.Held: what a held re-plan records (held_by,
	// design-version-check §14). Zero on any other reply.
	Held VersionHold `json:"-"`
}

// Read is the plan's `read`, or NotRead when no plan may be issued from it:
// none was answered (the add-on's why), or it was read through a function the
// add-on's app changed, shown and never concluded from (addon_outdated,
// design-version-check §6.1, task 9g).
func (r PlanResult) Read() (ReadState, error) {
	if r.Outcome != OutcomeSucceeded {
		return ReadOf(nil, r.Why), NotRead{Why: r.Why}
	}
	read := ReadOf(&Observation{TakenAt: r.TakenAt, Current: r.Current, Stale: r.Stale}, Why{})
	if read.State == ReadNone || read.Reason == ReasonUnchecked {
		return read, NotRead{Why: read.Why()}
	}
	return read, nil
}

// planEnvelope is the wire body. There is no acknowledgement on it: contract 2
// gives the cohort guard to the backend, which plans in chunks below the
// add-on's limits.subjects_per_plan (design §11).
type planEnvelope struct {
	ContractVersion int               `json:"contract_version"`
	Subjects        []planSubjectWire `json:"subjects"`
}

type planSubjectWire struct {
	Subject string                     `json:"subject"`
	Email   string                     `json:"email"`
	Desired map[string]json.RawMessage `json:"desired"`
}

// planWire is the reply as it travels (plan_response.json). Pointers where
// absence is never a value (design §2(b)): a plan that does not say it is
// current is not current, one that does not say it is complete is truncated,
// and an outcome that names no effect says nothing.
type planWire struct {
	Outcomes []struct {
		SubjectOutcome
		Effect *string `json:"effect"`
	} `json:"outcomes"`
	Current   *bool   `json:"current"`
	TakenAt   *string `json:"taken_at"`
	Truncated *bool   `json:"truncated"`
	Stale     *Stale  `json:"stale"`
}

// clockSkew is how far ahead of this backend's clock an add-on's taken_at may
// be and still be believed as sent: two NTP-synchronised hosts disagree by
// milliseconds; minutes is a clock that is wrong.
const clockSkew = 2 * time.Minute

// aheadLogged is every target whose taken_at has been read as now: logged
// once per target, never once per read.
var aheadLogged sync.Map

// takenAt reads a target's reply's taken_at: present, RFC 3339, and not the
// zero time, then held to this clock (ahead).
func takenAt(target string, raw *string, c Clock) (time.Time, bool) {
	if raw == nil {
		return time.Time{}, false
	}
	ts, err := time.Parse(time.RFC3339, *raw)
	if err != nil || ts.IsZero() {
		return time.Time{}, false
	}
	return ahead(target, ts, c), true
}

// tellOnce logs once per target and kind, never once per read.
func tellOnce(target, kind, format string, args ...any) {
	if _, logged := aheadLogged.LoadOrStore(target+"/"+kind, true); !logged {
		log.Printf(format, args...)
	}
}

// ahead dates a target's taken_at on this clock. It is the one place every
// taken_at a target sends is read through: the typed readers' through takenAt,
// every result shape's through ReadReply.decodeShape, /stats, and the health
// timestamps.
//
// With the reply's Date, the copy's age is the add-on's own (RFC 9111 §4.2.3,
// Calculating Age): age_value = Date - taken_at, both on the add-on's clock, so
// a skew between the clocks cancels out. The response delay is added, the
// RFC's conservative (older) bound, corrected_age = age_value + response_delay
// (response_delay = received - request_time), and the copy dates request_time -
// age_value on this clock, whatever the add-on's clock says. The RFC's
// apparent_age (response_time - Date) is left out on purpose: it compares the
// two clocks, which is the very error this removes.
//
// A Date more than a second before taken_at (Date has one-second resolution)
// is not from the clock that stamped taken_at, a proxy's or a bogus add-on's:
// it is ignored, and so is none. Without a usable Date, taken_at is taken as
// sent. Last, one later than now (beyond clockSkew) is read as now: no read
// happened in the future, and a reply dated ahead would pass for newer than the
// read that replaces it, and never age.
func ahead(target string, ts time.Time, c Clock) time.Time {
	now := timeNow().UTC()
	if !c.Date.IsZero() && !c.Sent.IsZero() {
		if skew := c.Date.Sub(c.Sent); skew > clockSkew || skew < -clockSkew {
			tellOnce(target, "skew", "[ADDON] %s's clock is %s from this one (its Date against this request); check the add-on host's clock",
				target, skew.Round(time.Second))
		}
		if ts.Sub(c.Date) > time.Second {
			tellOnce(target, "date", "[ADDON] %s sends a Date %s before the taken_at it dates; the Date is ignored (a proxy, or another clock)",
				target, ts.Sub(c.Date).Round(time.Second))
		} else {
			ts = c.Sent.Add(-c.age(ts))
		}
	}
	if ts.After(now.Add(clockSkew)) {
		tellOnce(target, "ahead", "[ADDON] %s dates a read %s ahead of this clock; read as now (said once per target: check the add-on host's clock)",
			target, ts.Sub(now).Round(time.Second))
		return now
	}
	return ts.UTC()
}

// dated is a health timestamp (snapshot_taken_at, last_read_at,
// version_check.checked_at) held to this
// clock like a taken_at; "" or one that is not RFC 3339 is served as sent.
func dated(target, raw string, c Clock) string {
	ts, err := time.Parse(time.RFC3339, raw)
	if err != nil || ts.IsZero() {
		return raw
	}
	return ahead(target, ts, c).Format(time.RFC3339)
}

// ErrNoSubjects refuses a plan for nobody.
//
// A plan with no subjects would be answered with an empty outcome list, stored
// as an approval, and applied cleanly while changing nothing — the most
// convincing possible way to do nothing.
var ErrNoSubjects = errors.New("addon: refusing to plan a change affecting no subjects")

// Plan asks what a proposed change would do, and mutates nothing.
//
// A cohort larger than the add-on's limits.subjects_per_plan is asked in
// chunks below it and answered as one plan: current only if every chunk was,
// truncated if any was, dated by the oldest read. The blast-radius guard is the
// backend's (the plan surfaces' acknowledgement), at the point the cohort
// exists; the add-on only refuses a plan above its limit (PLAN_TOO_LARGE).
func Plan(ctx context.Context, target string, subjects []PlanSubject) PlanResult {
	if len(subjects) == 0 {
		return PlanResult{Outcome: OutcomeUnreached, Err: ErrNoSubjects}
	}
	a, err := Get(target)
	if err != nil {
		return PlanResult{Outcome: OutcomeUnreached, Err: err}
	}
	size := len(subjects)
	if m, err := a.Manifest(); err == nil && m.Limits.SubjectsPerPlan > 0 {
		size = m.Limits.SubjectsPerPlan
	}
	var out PlanResult
	for start := 0; start < len(subjects); start += size {
		part := planChunk(ctx, a, target, subjects[start:min(start+size, len(subjects))])
		if part.Outcome != OutcomeSucceeded {
			return part
		}
		if start == 0 {
			out = part
			continue
		}
		out.Outcomes = append(out.Outcomes, part.Outcomes...)
		out.Current = out.Current && part.Current
		out.Truncated = out.Truncated || part.Truncated
		// Unchecked wins: one chunk read through a changed function makes the
		// whole plan one, naming every chunk's functions.
		if part.Stale != nil && (out.Stale == nil || part.Stale.Reason == ReasonUnchecked) {
			if out.Stale != nil && out.Stale.Reason == ReasonUnchecked {
				part.Stale.Functions = boundFunctions(append(slices.Clone(out.Stale.Functions), part.Stale.Functions...))
			}
			out.Stale = part.Stale
		}
		if part.TakenAt.Before(out.TakenAt) {
			out.TakenAt = part.TakenAt
		}
	}
	return out
}

func planChunk(ctx context.Context, a *Addon, target string, subjects []PlanSubject) PlanResult {
	wire := make([]planSubjectWire, 0, len(subjects))
	for _, s := range subjects {
		wire = append(wire, planSubjectWire{Subject: s.Subject, Email: s.Email, Desired: s.Desired})
	}
	body, err := json.Marshal(planEnvelope{ContractVersion: ContractVersion, Subjects: wire})
	if err != nil {
		return PlanResult{Outcome: OutcomeUnreached, Err: fmt.Errorf("addon %s: encode plan: %w", target, err)}
	}

	resp, err := a.read(ctx, sendSpec{Method: http.MethodPost, Path: "/plan", Body: body})
	if err != nil {
		return PlanResult{Outcome: OutcomeUnreached, Err: err, Why: Unread(resp)}
	}

	out := PlanResult{
		Outcome: resp.Outcome, Status: resp.Status, Err: resp.Err,
		LifecycleRefusal: resp.LifecycleRefusal, Code: resp.Code,
	}
	if resp.Code == CodeTargetVersionUnsupported {
		out.Held = heldDetails(resp.Body)
	}
	if resp.Outcome == OutcomeSucceeded {
		var decoded planWire
		if err := DecodeReply(resp.Body, &decoded); err != nil {
			// A 2xx whose body will not decode is not a plan. Reported as
			// indeterminate rather than as an empty plan, which would be an
			// approval of nothing that reads like an approval of something.
			out.Outcome, out.Err = OutcomeIndeterminate, fmt.Errorf("addon %s: decode plan: %w", target, err)
			return out
		}
		out.Current = decoded.Current != nil && *decoded.Current
		out.Truncated = decoded.Truncated == nil || *decoded.Truncated
		// functions travels only with unchecked, and is required with it
		// (common/stale.json): decoded as the schema reads it. An unchecked
		// plan naming no function is a broken reply, never a hold on nothing.
		out.Stale = decoded.Stale
		if s := out.Stale; s != nil && s.Reason != ReasonUnchecked {
			s.Functions = nil
		} else if s != nil {
			if s.Functions = boundFunctions(s.Functions); len(s.Functions) == 0 {
				out.Outcome, out.Err = OutcomeIndeterminate, fmt.Errorf("addon %s: an unchecked plan names no function", target)
				return out
			}
		}
		if err := staleInvariant(resp.Body); err != nil {
			// Two answers about one read, as on /subjects: never a live plan.
			log.Printf("[ADDON] %s/plan: %v; the plan is not current", target, err)
			out.Current, out.Truncated = false, true
		}
		for _, o := range decoded.Outcomes {
			if o.Effect == nil {
				out.Outcome, out.Err = OutcomeIndeterminate, fmt.Errorf("addon %s: a plan outcome for %s names no effect", target, o.Subject)
				return out
			}
			o.SubjectOutcome.Effect = *o.Effect
			out.Outcomes = append(out.Outcomes, o.SubjectOutcome)
		}
		// No readable taken_at is not current and not complete, and then
		// (below) not a plan at all: a chunk merge can never meet a zero date.
		if at, ok := takenAt(target, decoded.TakenAt, resp.Clock); ok {
			out.TakenAt = at
		} else {
			out.Current, out.Truncated = false, true
		}
		if !out.Current && out.TakenAt.IsZero() {
			// A provisional plan whose age cannot be read is refused rather than
			// issued with no age: "computed against last-known state" with no
			// number beside it is exactly the label an operator cannot act on,
			// and the plan store requires the read time for the same reason.
			out.Outcome = OutcomeIndeterminate
			out.Err = fmt.Errorf("addon %s: the plan is not current and carries no read time to date it by", target)
		}
	}
	if out.Outcome != OutcomeSucceeded {
		failed := resp
		failed.Outcome, failed.Err = out.Outcome, out.Err
		out.Why = Unread(failed)
		// The bodies are not logged. The request carries a resolved entitlement
		// set — a person's access — and the response carries whatever the least
		// trusted component chose to send back.
		log.Printf("[ADDON] %s/plan subjects=%d outcome=%s status=%d err=%v",
			target, len(subjects), out.Outcome, out.Status, out.Err)
	}
	return out
}

// TargetAccount is one account the target holds, as the backend understands it.
//
// Its name, its id and its standing, and nothing else of the target's. The
// backend does not know what any other field on a target account means — that
// is the whole point of the entitlement schema being declared rather than
// compiled in — and an inventory listing is answering one question: what else
// lives here that Syndra did not put there.
type TargetAccount struct {
	Username string `json:"username"`
	// AccountID is the app's own id for the account (contract 2's
	// account_id): unique within this read and kept across a rename, but not
	// an identity across reads. An app can hand a deleted account's id to a
	// new one, so it is never what attributes an account to a person; Subject
	// is (AUTHORING, chapter 2).
	AccountID string `json:"account_id"`
	// Subject is the subject the add-on's binding names this account for,
	// empty when it is bound to nobody: the add-on is the one that knows
	// (it holds the bindings), as a SCIM service provider says externalId
	// (RFC 7643 §3.1). The only thing that attributes an account to a
	// person here: the drift sweep matches bindings on it (slice 7t-3).
	Subject string `json:"subject,omitempty"`
	// Standing is whether the account can be used yet and who is waited on
	// (design §6): an account Syndra created has no password until its member
	// sets one, which is a legitimate pending state, not nothing having
	// happened. In the add-on's words, never a product word in the core.
	Standing *Standing `json:"standing,omitempty"`
	// Self marks the add-on's own service account on the target.
	//
	// It is a real, genuinely unmanaged account, and it is the one whose
	// deletion removes Syndra's access to the target altogether. The add-on
	// refuses to adopt or purge it whatever any caller asks; this is carried so
	// an operator surface can say so BEFORE somebody meets the refusal.
	Self bool `json:"self,omitempty"`
	// State is what the account currently holds, keyed by the field names the
	// target's own manifest declares — THEIRS, in the three-way comparison
	// reconciliation performs (change `reconciliation-as-merge`).
	//
	// Sent by the add-on in entitlement vocabulary rather than derived here from
	// the target's own words. Mapping `groups` to `group` or `locked` to
	// `enabled` in this package would put what TrueNAS calls things inside the
	// component that must not know, and the next add-on would need a second
	// mapping beside it.
	State map[string]json.RawMessage `json:"state,omitempty"`
}

// SubjectsResult is a full state read.
type SubjectsResult struct {
	Accounts []TargetAccount
	// Conflicts are the bindings that name no account in this read because
	// another account holds their name or number, in the add-on's words. A
	// subject here is on no account: neither bound there nor absent.
	Conflicts []SubjectConflict
	// Current says the read is live rather than served from the add-on's mirror.
	// A stale read may be shown to an operator, labelled with its age; it must
	// never be diffed, because every change made during the outage would be
	// reported as drift.
	Current bool
	// Truncated says the read hit the add-on's cap. A truncated read is current
	// and still cannot support a conclusion about ABSENCE, which is what an
	// inventory listing and half a drift diff both are.
	Truncated bool
	TakenAt   time.Time
	// Stale is why the read is not current, as the add-on said it (present
	// exactly when Current is false on a reply that kept the invariant).
	Stale *Stale
	// RetryAfter is the add-on's Retry-After on a refusal, as ReadReply's (a
	// cooldown with no header carries the declared one); CooledDown returns it
	// when Unread says cooldown.
	RetryAfter int
	// Code and Detail are the add-on's own answer to a read it refused (a
	// problem's `code` and `detail`, RFC 9457 §3.1): STORE_UNREADABLE says the
	// add-on's records failed while the target may be fine. Detail is the
	// add-on's sentence with its next step, shown as written. Empty on a 2xx
	// and when the add-on did not answer at all.
	Code   string
	Detail string
	// Outdated says the add-on is older than attribution: its reply carries no
	// `conflicts`, so it says whose no account is (7t-3). Never concluded from
	// (Current false, Truncated true), and named apart, because waiting does
	// not end it: the add-on has to be updated.
	Outdated bool

	Outcome Outcome
	Status  int
	Err     error
}

// What an add-on's last /subjects reply said of attribution (Addon.attribution).
const (
	attributionUnknown int32 = iota
	attributionSaid
	attributionOutdated
)

// Halt is why a /subjects read concludes nothing at all, with the add-on's own
// sentence where it gave one; halted false when the read may be shown. Used by
// the reconcile pass, the inventory and /homes, and ahead of any cooldown or
// stale label: an outdated add-on stays outdated inside its cooldown.
//
// An add-on older than attribution (no `conflicts`) is addon_outdated, which
// waiting never ends. Everything else is Unread's (design §13.1), in the
// reconciliation row's words: read_refused, a cooldown's read_stale, and the
// two outages, addon_unreachable and app_unreachable, never one word for both.
func (r SubjectsResult) Halt() (reason, detail string, halted bool) {
	switch {
	case r.Outdated:
		return db.UnreconciledAddonOutdated, "", true
	case r.Outcome == OutcomeSucceeded && r.Stale != nil && r.Stale.Reason == ReasonUnchecked:
		// Read through a function the app changed: shown, never concluded
		// from, and waiting does not end it (design-version-check §6.1). Its
		// own word, so Home never calls a held add-on an old one.
		return db.UnreconciledAddonHeld, "", true
	case r.Outcome == OutcomeSucceeded:
		return "", "", false
	}
	why := Unread(r.reply())
	switch why.Reason {
	case ReasonReadRefused:
		return db.UnreconciledReadRefused, r.Detail, true
	case ReasonCooldown, ReasonBusy:
		// Busy is a wait, as a cooldown is: read_stale, never an outage.
		return db.UnreconciledStaleRead, "", true
	case ReasonAddonOutdated:
		if r.Code == CodeTargetVersionUnsupported {
			// The add-on's version check refused the read: a version hold.
			return db.UnreconciledAddonHeld, "", true
		}
		return db.UnreconciledAddonOutdated, "", true
	case ReasonAppUnreachable:
		return db.UnreconciledAppUnreachable, r.Detail, true
	}
	return db.UnreconciledAddonUnreachable, "", true
}

// reply is the CallResponse Unread reads, from what a SubjectsResult keeps of
// it.
func (r SubjectsResult) reply() CallResponse {
	return CallResponse{Outcome: r.Outcome, Status: r.Status, Err: r.Err, Code: r.Code, RetryAfter: r.RetryAfter}
}

// Read is this read's `read` (design §13.3): an outdated add-on has nothing
// to give whatever it sent, a reply that is not one is Unread's, and a read is
// now or the add-on's kept copy.
func (r SubjectsResult) Read() ReadState {
	switch {
	case r.Outdated:
		return ReadOf(nil, Why{Reason: ReasonAddonOutdated})
	case r.Outcome != OutcomeSucceeded:
		why := Unread(r.reply())
		if why.Detail == "" {
			why.Detail = r.Detail
		}
		return ReadOf(nil, why)
	}
	return ReadOf(&Observation{TakenAt: r.TakenAt, Current: r.Current, Stale: r.Stale}, Why{})
}

// Attribution says whether target's add-on is older than attribution (7t-3),
// by the one test Subjects makes on its /subjects reply, remembered per
// add-on: another read of the same add-on that cannot tell from its own rows
// (/homes: a row with no `subject` may simply be nobody's) asks here instead
// of guessing.
//
// Not yet known, it reads /subjects (the add-on's copy is enough), one caller
// at a time and at most once per the add-on's fresh-read cooldown, the
// interval the add-on itself sets for reading its app again, so a page loaded
// over and over never turns into a stream of reads at an add-on that does not
// answer. While it is still unknown, why is the reason that read could not
// say (Halt; the last one tried, or addon_unreachable before any), and the
// caller shows nothing as anybody's.
func Attribution(ctx context.Context, target string) (outdated bool, why string) {
	a, err := Get(target)
	if err != nil {
		return false, db.UnreconciledAddonUnreachable
	}
	if a.attribution.Load() == attributionUnknown && a.attributionAsk.TryLock() {
		if last := a.attributionAskedAt.Load(); last == 0 || time.Since(time.Unix(0, last)) >= FreshCooldown(target) {
			a.attributionAskedAt.Store(time.Now().UnixNano())
			if reason, _, halted := Subjects(ctx, target, false).Halt(); halted && reason != db.UnreconciledAddonOutdated {
				a.attributionWhy.Store(&reason)
			}
		}
		a.attributionAsk.Unlock()
	}
	switch a.attribution.Load() {
	case attributionOutdated:
		return true, db.UnreconciledAddonOutdated
	case attributionSaid:
		return false, ""
	}
	if last := a.attributionWhy.Load(); last != nil {
		return false, *last
	}
	return false, db.UnreconciledAddonUnreachable
}

// CooledDown reports a fresh read the add-on would not make yet, inside its
// cooldown: refused with nothing to serve, or answered with its last read
// (stale.reason cooldown). retryAfter is the seconds until it may, 0 only
// when a stale body has no retry_after (CooldownWait is what a person is told
// then; a refusal with no Retry-After already carries the declared cooldown,
// Addon.send). Never for
// an outdated add-on: no wait helps it.
func (r SubjectsResult) CooledDown() (retryAfter int, ok bool) {
	if r.Outdated {
		return 0, false
	}
	if Unread(r.reply()).Reason == ReasonCooldown {
		return r.RetryAfter, true
	}
	if r.Stale != nil && r.Stale.Reason == StaleCooldown {
		return r.Stale.retryAfter(), true
	}
	return 0, false
}

// Usable reports whether this read may be concluded from.
//
// Both conditions, and stated once here rather than re-derived at each consumer:
// a read that is not current describes a world that has moved, and a read that
// was truncated describes part of the world it did see. Either one turns "this
// account is not on the target" — the sentence every consumer of this read
// writes — into a guess.
func (r SubjectsResult) Usable() bool {
	return r.Outcome == OutcomeSucceeded && r.Current && !r.Truncated
}

// subjectsWire is the add-on's answer as it travels (subjects.json). Its
// `subjects` carry target-specific fields this backend deliberately does not
// decode. Pointers where absence is never a value (design §2(b)): a read that
// does not say it is current is not, and one that does not say it is complete
// is truncated, so neither can be concluded from.
type subjectsWire struct {
	Subjects  []TargetAccount `json:"subjects"`
	Current   *bool           `json:"current"`
	TakenAt   *string         `json:"taken_at"`
	Truncated *bool           `json:"truncated"`
	Stale     *Stale          `json:"stale"`
	// Conflicts is a pointer for the same reason: required since 7t-2, so a
	// reply without it is from an add-on that says no attribution at all.
	Conflicts *[]SubjectConflict `json:"conflicts"`
}

// Subjects reads every account the target holds.
//
// Unlike Plan this tolerates an unreachable target, because the add-on does: it
// answers from its mirror and says so. What it must not do is turn a failure
// into an empty list — every consumer reads absence from this list, and an
// empty one says the target holds nothing at all.
//
// fresh asks for a read of the app now (feature freshness): the drift sweep
// always, the dormant list and its removal always, the inventory when a
// person presses "Read again". Without it an add-on may answer its copy.
func Subjects(ctx context.Context, target string, fresh bool) SubjectsResult {
	a, err := Get(target)
	if err != nil {
		return SubjectsResult{Outcome: OutcomeUnreached, Err: err}
	}
	resp, err := a.read(ctx, sendSpec{Method: http.MethodGet, Path: "/subjects", Fresh: fresh})
	if err != nil {
		return SubjectsResult{Outcome: OutcomeUnreached, Err: err}
	}

	out := SubjectsResult{Outcome: resp.Outcome, Status: resp.Status, Err: resp.Err, RetryAfter: resp.RetryAfter}
	if resp.Outcome != OutcomeSucceeded {
		out.Code, out.Detail = resp.Code, problemDetail(resp.Body)
		log.Printf("[ADDON] %s/subjects outcome=%s status=%d err=%v", target, out.Outcome, out.Status, out.Err)
		return out
	}

	var decoded subjectsWire
	if err := DecodeReply(resp.Body, &decoded); err != nil {
		out.Outcome, out.Err = OutcomeIndeterminate, fmt.Errorf("addon %s: decode subjects: %w", target, err)
		return out
	}
	out.Accounts, out.Stale = decoded.Subjects, decoded.Stale
	out.Current = decoded.Current != nil && *decoded.Current
	out.Truncated = decoded.Truncated == nil || *decoded.Truncated
	if err := staleInvariant(resp.Body); err != nil {
		// Two answers about one read: served, labelled, never concluded from.
		log.Printf("[ADDON] %s/subjects: %v; the read is not usable", target, err)
		out.Current, out.Truncated = false, true
	}
	if decoded.Conflicts == nil {
		// An add-on from before attribution (contract before 7t-2, or a
		// rollback to contract 1): no row carries `subject`, so every binding
		// would read as on no row and in no conflict, which Syndra concludes
		// is a deleted account. Outdated, and never concluded from. This is
		// also what makes the add-on's deploy before this backend a matter of
		// order, not of safety.
		log.Printf("[ADDON] %s/subjects carries no conflicts: the add-on is older than attribution; the read is not usable", target)
		out.Outdated, out.Current, out.Truncated = true, false, true
		a.attribution.Store(attributionOutdated)
	} else {
		out.Conflicts = *decoded.Conflicts
		a.attribution.Store(attributionSaid)
	}
	// Every subject is an account, so every one carries standing.usable; one
	// that does not makes the read one nothing may be concluded from.
	var standing struct {
		Subjects []struct {
			Standing *struct {
				Usable *bool `json:"usable"`
			} `json:"standing"`
		} `json:"subjects"`
	}
	_ = DecodeReply(resp.Body, &standing)
	for _, s := range standing.Subjects {
		if s.Standing == nil || s.Standing.Usable == nil {
			log.Printf("[ADDON] %s/subjects lists an account with no standing.usable; the read is not usable", target)
			out.Current, out.Truncated = false, true
			break
		}
	}
	// A read that does not say, readably, when it happened is not one to
	// conclude from (design §2(b)): the accounts are still served, labelled
	// unusable, never dated by Go's zero time.
	if at, ok := takenAt(target, decoded.TakenAt, resp.Clock); ok {
		out.TakenAt = at
	} else {
		out.Current, out.Truncated = false, true
	}
	return out
}

// TargetHealth is what an add-on says about itself and its target: the view
// the target page reads, built from healthWire, never decoded into.
//
// Decoded field by field rather than passed through as a blob, because two of
// these are read by machinery and not only by people: `LogHead` and `LogRecords`
// are what the backend anchors, and a shape it does not understand is a shape it
// cannot anchor.
type TargetHealth struct {
	Reachable      bool   `json:"reachable"`
	Product        string `json:"product"`
	ProductVersion string `json:"product_version"`
	// VersionCheck is the add-on's check of the functions it uses on its app
	// (design-version-check §7): which changed, and what that holds.
	VersionCheck VersionCheck `json:"version_check"`
	// CircuitOpen is the ADD-ON's own breaker against its target, which is a
	// different thing from the backend's breaker against the add-on. Both exist
	// and an operator reading only one would look in the wrong place.
	CircuitOpen   bool   `json:"circuit_open"`
	Lifecycle     string `json:"lifecycle"`
	LifecycleNote string `json:"lifecycle_note,omitempty"`
	InFlight      int64  `json:"in_flight"`
	Drained       bool   `json:"drained"`
	// LogHead and LogRecords are the mutation log's chain head and length. The
	// backend anchors them: a chain verifies its own contents and cannot notice
	// its own truncation, so somebody outside has to remember where the head was.
	LogHead    string `json:"log_head"`
	LogRecords int64  `json:"log_records"`
	// SnapshotTakenAt dates the add-on's mirror, which is what it serves a read
	// from when its target is unreachable.
	SnapshotTakenAt string `json:"snapshot_taken_at,omitempty"`
	LastReadAt      string `json:"last_read_at,omitempty"`
	KeyExpiresAt    string `json:"key_expires_at,omitempty"`
	// KeyExpiry says which of three states the credential is in, so an absent
	// date is never read as a probe that failed: `set`, `none` (issued without
	// one, deliberately) or `unrecorded` (nobody told Syndra, and the key can
	// still expire — at which point the target simply stops answering and reads
	// as an outage).
	KeyExpiry string `json:"key_expiry,omitempty"`
	// UnauditedResources names the resources with auditing off (health.json's
	// unaudited_resources, named as activity names a resource), and
	// ResourcesReadable says whether the add-on could look at all. Without the
	// second, "none unaudited" and "could not look" are the same empty list —
	// and an activity report on an unaudited resource comes back empty whether
	// or not the member used it.
	UnauditedResources []string `json:"unaudited_resources,omitempty"`
	ResourcesReadable  bool     `json:"resources_readable"`

	Outcome Outcome `json:"-"`
	Status  int     `json:"-"`
	Err     error   `json:"-"`
	// Why is the probe's miss, which side and why: Unread of the reply, or
	// app_unreachable for an answer that says reachable false.
	Why Why `json:"-"`
}

// Health reads one add-on's own account of itself, live, for an operator's
// "Check now".
//
// Served by the add-on even when its target is unreachable, deliberately: a
// health endpoint that fails whole because one of five reads failed tells an
// operator nothing about the other four, which are the ones that would have
// explained it.
//
// It does not feed the monitor. Only the monitor's own probe (probe, from
// ProbeAll every probeInterval) counts toward failureThreshold, as only the
// kubelet's periodic probe counts toward a Kubernetes probe's: a person
// pressing Check now, or ten open tabs, never speeds up the three-miss rule.
// Try again's reads (Recheck) keep an answer, never a miss.
func Health(ctx context.Context, target string) TargetHealth { return readHealth(ctx, target) }

// probe is the monitor's read: Health, folded into the target's state and
// kept as its last answer (LastHealth), as the target's one writer
// (lockedRead). A probe is skipped only when ctx ends (shutdown): no other
// writer holds the target longer than lockedRead waits.
func probe(ctx context.Context, target string) {
	if _, err := Get(target); err != nil {
		return
	}
	_, _ = lockedRead(ctx, target, foldMisses)
}

// ReasonCheckInProgress is Try again's read that could not take the target's
// writer within its wait: another check was reading the add-on, so nothing
// was tested. The page says to press Try again in a moment.
const ReasonCheckInProgress = "check_in_progress"

// errWriterBusy is the wait's own budget spent (lockedRead): told apart from
// the caller giving up by the wait's cause (context.Cause).
var errWriterBusy = errors.New("another check holds the target's writer")

// Recheck is Health for a read every page must see at once: Try again's
// (design-version-check §12.5), after which the card's poll (LastHealth)
// would otherwise draw the record it cleared until the next probe. It feeds
// the monitor as the probe does, as the target's one writer (lockedRead), so
// a probe read begun before it never lands after it. An answered read is
// kept and folded exactly as the probe's (monitor.observe, then
// releaseIfChanged). A miss is not: it is the probe's alone to count toward
// failureThreshold, as Health says. A wait that ran out is
// ReasonCheckInProgress; the caller giving up is its ctx's error, which no
// one reads.
func Recheck(ctx context.Context, target string) TargetHealth {
	if _, err := Get(target); err != nil {
		return TargetHealth{Outcome: OutcomeUnreached, Err: err}
	}
	h, err := lockedRead(ctx, target, answersOnly)
	switch {
	case errors.Is(err, errWriterBusy):
		return TargetHealth{Outcome: OutcomeUnreached, Err: err, Why: Why{Reason: ReasonCheckInProgress}}
	case err != nil:
		return TargetHealth{Outcome: OutcomeUnreached, Err: err}
	}
	return h
}

// lockedRead's misses: the probe folds a miss into the monitor (foldMisses);
// Recheck keeps an answer only (answersOnly), as Health says.
const (
	foldMisses  = true
	answersOnly = false
)

// lockedRead is the probe's and Recheck's one step as the target's writer
// (healthMonitor.writer): take the writer, read with a fresh probeTimeout,
// then observe and releaseIfChanged an answered read, and a miss only when
// misses says so (the probe's), so an older read never lands after a newer
// one and what follows a changed report runs once per change. The wait has
// its own budget, probeTimeout + releaseTimeout + writerSlack: the longest
// another writer holds the target, and the hand-over, so the read's budget
// is never spent waiting. It assumes one other writer at most, which holds:
// ProbeAll probes each target once per round, and Recheck runs only under
// the drain lock (services.TryAgain), one at a time. A second Recheck
// caller would queue behind both and could run out of its wait. The error is
// the wait's cause: errWriterBusy when its budget ran out, ctx's otherwise.
func lockedRead(ctx context.Context, target string, misses bool) (TargetHealth, error) {
	wait, cancel := context.WithTimeoutCause(ctx, probeTimeout+releaseTimeout+writerSlack, errWriterBusy)
	defer cancel()
	unlock, ok := monitor.writer(wait, target)
	if !ok {
		return TargetHealth{}, context.Cause(wait)
	}
	defer unlock()
	read, cancelRead := context.WithTimeout(ctx, probeTimeout)
	defer cancelRead()
	h := readHealth(read, target)
	if misses || h.Answered() {
		releaseIfChanged(ctx, target, h.VersionCheck, monitor.observe(target, h, timeNow().UTC()))
	}
	return h, nil
}

// Answered is a read the add-on answered and that says it can read its app:
// what the monitor counts a success (observe) and Recheck keeps.
func (h TargetHealth) Answered() bool { return h.Outcome == OutcomeSucceeded && h.Reachable }

// releaseIfChanged is what follows an observed read: a changed version report
// releases the changes it no longer holds (design-version-check §14). report
// is the one observe just stored, so what follows a change reads that report,
// never the monitor's state again. The caller holds the target's writer.
//
// Everything here runs on the release's own context, never the read's: what
// the read left of its budget is no deadline for a database write. Work
// added after a changed report goes here, on release.
func releaseIfChanged(ctx context.Context, target string, report VersionCheck, changed bool) {
	if !changed {
		return
	}
	release, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	if err := releaseVersionHolds(release, target); err != nil {
		// Flagged, so the next probe sees a change again and releases them then.
		monitor.markUnreleased(target)
		log.Printf("[ADDON-HEALTH] %s's version report (%s, version %s) changed but its held changes could not be released: %v (tried again at the next probe)", target, report.State, report.Version, err)
	}
	recordStopped(release, target, report)
}

// recordStopped is the one emitter of a stopped function's events
// (design-version-check §12.2): report, the one observe just stored, handed
// to the store that tells each hold once. Only after an answered report
// changed, and only a read one (VersionCheck.Read): any other lists no record
// it can vouch for, and handed it would clear every hold. A failure is flagged
// as a failed release is, so the next probe hands it again.
func recordStopped(ctx context.Context, target string, report VersionCheck) {
	if !report.Read() {
		return
	}
	if err := recordFunctionHolds(ctx, target, report.Version, report.records()); err != nil {
		monitor.markUnreleased(target)
		log.Printf("[ADDON-HEALTH] %s's stopped functions could not be recorded: %v (tried again at the next probe)", target, err)
	}
}

// LastHealth is the monitor's last probe of a target: what a page shows
// between probes, so no page read reaches the add-on. Unreached with no error
// before the first probe (HealthOf says checking). A target not registered is
// never probed, so it says why, as a live read (Health) does.
func LastHealth(target string) TargetHealth {
	if _, err := Get(target); err != nil {
		return TargetHealth{Outcome: OutcomeUnreached, Err: err}
	}
	return monitor.last(target)
}

func readHealth(ctx context.Context, target string) TargetHealth {
	a, err := Get(target)
	if err != nil {
		return TargetHealth{Outcome: OutcomeUnreached, Err: err}
	}
	// The breaker is consulted, and a health read does NOT clear it on success
	// any differently from another call — it goes through the same record. An
	// operator watching a target come back reads this; letting it bypass the
	// breaker would make the surface disagree with what every other call gets.
	// An open breaker is a miss with the cause that opened it (Unread).
	resp, _ := a.send(ctx, sendSpec{Method: http.MethodGet, Path: "/health"})
	out := TargetHealth{Outcome: resp.Outcome, Status: resp.Status, Err: resp.Err, Why: Unread(resp)}
	if resp.Outcome != OutcomeSucceeded {
		return out
	}
	var wire healthWire
	if err := DecodeReply(resp.Body, &wire); err != nil {
		resp.Outcome, resp.Err = OutcomeIndeterminate, fmt.Errorf("addon %s: decode health: %w: %w", target, ErrUnreadableReply, err)
		out.Outcome, out.Err, out.Why = resp.Outcome, resp.Err, Unread(resp)
		return out
	}
	return wire.view(target, resp.Status, resp.Clock)
}

// VersionCheck is health.json's version_check: unchanged, changed or unread,
// when the add-on checked (one moment for the whole report, held to this
// clock), and per function its verdict and the operations it holds (never an
// apply, which the add-on judges per change: design-version-check §14).
type VersionCheck struct {
	State     string            `json:"state"`
	Version   string            `json:"version,omitempty"`
	Note      string            `json:"note,omitempty"`
	CheckedAt string            `json:"checked_at,omitempty"`
	Functions []VersionFunction `json:"functions"`
}

// VerdictUnchanged is a function the add-on's app answers as it was built
// for; CheckUnchanged and CheckChanged are the two states of a report the
// add-on read (changed: at least one function's verdict changed or missing);
// unread is one it could not. All are the schema's alone: a function the
// add-on stopped says so in its observed records, never in its verdict
// (design-version-check §12.2).
const (
	VerdictUnchanged = "unchanged"
	CheckUnchanged   = "unchanged"
	CheckChanged     = "changed"
)

// Read says the add-on read its app for this report: a state it names as
// read. Unread, absent and any state this Syndra does not know are not, so
// nothing is concluded from their functions (fail closed).
func (c VersionCheck) Read() bool { return c.State == CheckUnchanged || c.State == CheckChanged }

// Halts says the add-on holds changes (design-version-check §12.2, "the pass
// halts on holds"): a function's schema changed or went missing (State), or
// the add-on stopped a function after it misbehaved (OwnRecord). The one
// test of it. A narrowed record stops one account, never the function, so it
// never halts. Syndra's own pass never halts for it: the add-on holds each
// change that needs a held function (§14).
func (c VersionCheck) Halts() bool {
	return c.State == CheckChanged || slices.ContainsFunc(c.Functions, VersionFunction.OwnRecord)
}

// VersionFunction is one app function the add-on checked.
type VersionFunction struct {
	Name    string   `json:"name"`
	Effect  string   `json:"effect"`
	Verdict string   `json:"verdict"`
	Detail  string   `json:"detail,omitempty"`
	Holds   []string `json:"holds,omitempty"`
	// Observed is every record the add-on stored of this function seen
	// misbehaving in use (design-version-check §12.3, §12.5): absent when none.
	Observed []ObservedRecord `json:"observed,omitempty"`
}

// OwnRecord says the function's own record stands (narrowed false): the
// add-on stopped the function, whatever its verdict.
func (f VersionFunction) OwnRecord() bool {
	for _, r := range f.Observed {
		if !r.Narrowed {
			return true
		}
	}
	return false
}

// Held says the add-on holds changes needing this function while its
// report halts: its schema changed or went missing (a verdict not unchanged),
// or it stopped the function (OwnRecord).
func (f VersionFunction) Held() bool { return f.Verdict != VerdictUnchanged || f.OwnRecord() }

// ObservedRecord is one such record, carried to the page field for field.
// SeenAt stays the add-on's exact string: Try again sends it back as its
// If-Match, compared as written, never re-marshalled.
type ObservedRecord struct {
	Subject  string `json:"subject"`
	Detail   string `json:"detail"`
	Narrowed bool   `json:"narrowed"`
	SeenAt   string `json:"seen_at"`
}

// healthWire is health.json as it travels. Contract 2 names the credential's
// expiry credential_expiry and credential_expires_at; the view keeps the
// names the UI reads (key_expiry, key_expires_at).
type healthWire struct {
	Reachable           bool         `json:"reachable"`
	Product             string       `json:"product"`
	ProductVersion      string       `json:"product_version"`
	VersionCheck        VersionCheck `json:"version_check"`
	CircuitOpen         bool         `json:"circuit_open"`
	Lifecycle           string       `json:"lifecycle"`
	LifecycleNote       string       `json:"lifecycle_note"`
	InFlight            int64        `json:"in_flight"`
	Drained             bool         `json:"drained"`
	LogHead             string       `json:"log_head"`
	LogRecords          int64        `json:"log_records"`
	SnapshotTakenAt     string       `json:"snapshot_taken_at"`
	LastReadAt          string       `json:"last_read_at"`
	CredentialExpiresAt string       `json:"credential_expires_at"`
	CredentialExpiry    string       `json:"credential_expiry"`
	UnauditedResources  []string     `json:"unaudited_resources"`
	ResourcesReadable   bool         `json:"resources_readable"`
}

func (w healthWire) view(target string, status int, c Clock) TargetHealth {
	w.VersionCheck.CheckedAt = dated(target, w.VersionCheck.CheckedAt, c)
	// A record with no subject or no seen_at breaks the contract and is never
	// a real stop: dropped here, once, so every reader of the report agrees.
	for i := range w.VersionCheck.Functions {
		f := &w.VersionCheck.Functions[i]
		f.Observed = slices.DeleteFunc(f.Observed, func(r ObservedRecord) bool { return r.Subject == "" || r.SeenAt == "" })
	}
	var why Why
	if !w.Reachable {
		// Answered, and a miss all the same: the add-on cannot read its app.
		why = Why{Reason: ReasonAppUnreachable}
	}
	return TargetHealth{Why: why,
		Reachable: w.Reachable, Product: w.Product, ProductVersion: w.ProductVersion,
		VersionCheck: w.VersionCheck, CircuitOpen: w.CircuitOpen,
		Lifecycle: w.Lifecycle, LifecycleNote: w.LifecycleNote, InFlight: w.InFlight, Drained: w.Drained,
		LogHead: w.LogHead, LogRecords: w.LogRecords, SnapshotTakenAt: dated(target, w.SnapshotTakenAt, c),
		LastReadAt: dated(target, w.LastReadAt, c), KeyExpiresAt: w.CredentialExpiresAt, KeyExpiry: w.CredentialExpiry,
		UnauditedResources: w.UnauditedResources, ResourcesReadable: w.ResourcesReadable,
		Outcome: OutcomeSucceeded, Status: status,
	}
}

// Stopped says the add-on stopped a function, or a function for one account,
// after it misbehaved in use (design-version-check §12.2): any observed
// record. The one test of the fact; a narrowed record alone leaves State
// unchanged, so State never says it.
func (c VersionCheck) Stopped() bool {
	return slices.ContainsFunc(c.Functions, func(f VersionFunction) bool { return len(f.Observed) > 0 })
}

// records is every observed record of the report, as the emitter keys them.
// Malformed ones never got this far (healthWire.view drops them).
func (c VersionCheck) records() []db.FunctionHold {
	var out []db.FunctionHold
	for _, f := range c.Functions {
		for _, r := range f.Observed {
			out = append(out, db.FunctionHold{Function: f.Name, Subject: r.Subject, SeenAt: r.SeenAt, Detail: r.Detail, Narrowed: r.Narrowed})
		}
	}
	return out
}

// ErrLifecycleRefused is the add-on answering a lifecycle change with no: it
// did not change.
var ErrLifecycleRefused = errors.New("lifecycle change refused")

// SetLifecycle moves an add-on between active, draining and read-only at
// runtime (design §18).
//
// A mutation, so it leaves what every other mutation leaves: an
// `addon_operations` row and its audit line (who flipped it, to which state),
// committed before the call. The subject is the add-on itself, the id is the
// idempotency key, and `reason` stays in the request — the row has no free-text
// column by design.
func SetLifecycle(ctx context.Context, target, state, reason, actor string) (map[string]any, error) {
	a, err := Get(target)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{
		"contract_version": ContractVersion, "state": state, "reason": reason,
	})
	if err != nil {
		return nil, fmt.Errorf("addon %s: encode lifecycle: %w", target, err)
	}

	// SkipBreaker: neither consulted nor fed. The breaker is a health signal
	// about the add-on's ability to serve work, and this is the call an operator
	// makes to stop it serving work — letting a refusal here count towards
	// opening the circuit would conflate "we told it to stop" with "it stopped
	// answering", and an open circuit must not stop the operator's stop.
	resp, err := a.operate(ctx, db.AddonOperationParams{
		Target: target, Operation: "lifecycle.set", ActorID: actor, SubjectID: target, About: state,
	}, sendSpec{Method: http.MethodPost, Path: "/lifecycle", Body: body, SkipBreaker: true})
	switch {
	case errors.Is(err, ErrOwnFault):
		return nil, err
	case resp.Outcome == OutcomeSucceeded:
	case resp.Outcome == OutcomeRejected:
		return nil, fmt.Errorf("addon %s: %w (%d): %v", target, ErrLifecycleRefused, resp.Status, resp.Err)
	default:
		// Unreached or indeterminate: the handler says which (design §13.4).
		return nil, &NotLandedError{Target: target, Outcome: resp.Outcome, Why: Unread(resp), Err: errors.Join(err, resp.Err)}
	}
	monitor.setLifecycle(target, state)
	var out map[string]any
	if err := DecodeReply(resp.Body, &out); err != nil {
		return nil, fmt.Errorf("addon %s: decode lifecycle: %w", target, err)
	}
	return out, nil
}

// ErrValueNotResolvable is a mapping value the target does not recognise.
//
// Its own error because its operator action is a correction, not a retry: the
// value is a typo or a group somebody has not created yet, and nothing about
// waiting changes it.
var ErrValueNotResolvable = errors.New("addon: the target does not recognise that value")

// ErrFieldNotListable is the second refusal, and a member of the same family:
// the field is a membership the add-on cannot list, so no value can be named.
// It is told apart because the operator's step is not a correction of the
// value — nothing they type can fix it.
var ErrFieldNotListable = fmt.Errorf("%w: the target cannot list that field", ErrValueNotResolvable)

// ErrRolesUnread is Syndra's own record of a target's field roles failing to
// read: its fault, not the add-on's, said apart from NotRead.
var ErrRolesUnread = errors.New("addon: Syndra's record of the target's fields could not be read")

// ResolvesValue checks that a mapping value names something on the target.
//
// It FAILS CLOSED (design §13.3, owner Q2): a value the add-on could not be
// asked about is refused with NotRead, never saved unchecked. Waiting is the
// operator's next step, and the refusal says so. Two other refusals are the
// add-on's own answer: the value was not in the set it returned
// (ErrValueNotResolvable), or the field is a membership it answered is not
// enumerable (ErrFieldNotListable).
//
// Structure (is this a field the schema declares, a lifecycle field) is
// Syndra's own and checked before this; resolution is the add-on's.
//
// `Checked` says the add-on enumerated the field: a limit it answered it can
// serve and cannot bound (a quota) is accepted on structure alone, and a
// surface can say so.
type Resolution struct {
	// The add-on answered and could enumerate this field.
	Checked bool
	// What it enumerated. Present only when Checked, and used to name near
	// misses on a refusal — a typo is answered by seeing the two names it might
	// have been, not by being told to try again.
	Known []string
}

func ResolvesValue(ctx context.Context, target, field, value string) (Resolution, error) {
	got := ReadValues(ctx, target, field)
	if got.Read.None() {
		return Resolution{}, fmt.Errorf("%s's %s could not be checked: %w", target, field, NotRead{Why: got.Read.Why()})
	}
	if !got.Enumerable {
		// A membership is a set Syndra manages, so it must be listable (guide,
		// GET /values; SCIM, RFC 7644 §3.4.2): a mapping cannot name a value
		// the add-on cannot list. The role is read from the persisted role
		// map, since /values does not carry it.
		// A role map that cannot be read fails closed: an unlistable
		// membership is never accepted as a limit.
		roles, err := FieldRoles(ctx, target)
		if errors.Is(err, ErrNoManifest) {
			return Resolution{}, fmt.Errorf("%s's %s could not be checked: %w", target, field, NotRead{Why: WhyNoManifest(target)})
		}
		if err != nil {
			return Resolution{}, fmt.Errorf("%s's %s could not be checked: %w: %w", target, field, ErrRolesUnread, err)
		}
		if roles[field] == RoleMembership {
			return Resolution{}, fmt.Errorf("%w: %s can't list the values of %s, so a mapping can't name one", ErrFieldNotListable, target, field)
		}
		// A limit the add-on can serve and cannot bound — a path, a quota.
		// Structure only, and never "no value is valid".
		return Resolution{}, nil
	}

	checked := Resolution{Checked: true, Known: got.Values}
	for _, candidate := range got.Values {
		if candidate == value {
			return checked, nil
		}
	}
	// The value is echoed, and this is the one place in the add-on layer that
	// does it deliberately: a mapping value is a group name an operator typed,
	// not a secret, and showing them what they typed is most of what makes the
	// refusal actionable (16.8).
	return checked, fmt.Errorf("%w: %s has no %s named %q", ErrValueNotResolvable, target, field, value)
}

// StorageStatus is one member's own account on a target, as the target sees it
// right now: storage.status read into Syndra's own view, from the storage
// profile's result. How much room is used
// travels once, as the result's meters (ReadView); this view is what the
// storage card decides on.
type StorageStatus struct {
	// Usable is whether they can connect. NOT the same as the account
	// existing: Syndra creates it before any password exists — it has none to
	// set — and the target disables password authentication until the member
	// sets one, so the account is present, correct, and refuses them.
	Usable bool `json:"usable"`
	// NeedsPassword is that state, named as the action that fixes it.
	NeedsPassword bool `json:"needs_password"`
	// NeedsNewPassword is access given back after it was taken away: the
	// account has had a password, and SMB waits for a new one. Distinct from a
	// first password (NeedsPassword) and from re-enrolment.
	NeedsNewPassword bool `json:"needs_new_password"`
	// Places is everywhere the account can connect, read by the target from
	// its own folder permissions for the groups the account is actually in,
	// home folder first. PlacesReadable false is "not read", never "none".
	Places         []Place `json:"places"`
	PlacesReadable bool    `json:"places_readable"`
	// QuotaRead is the storage profile's quota_read: every quota table was
	// read. False is "the usage couldn't be read", in part or in full, never
	// "nothing used".
	QuotaRead bool `json:"quota_read"`
	// Administers is the account able to administer the target itself
	// (common/status.json's administers): the card says it can do
	// more than the card shows (owner, 29 Dec 2026).
	Administers bool `json:"administers"`
	// Standing is the account's standing as the add-on reports it in this
	// reply (contract 2).
	Standing *Standing `json:"standing,omitempty"`
	// Observation is when the add-on read it, and whether this is that read or
	// its copy (design §4); nil only on a status that was not read. Served as
	// the view's `read` (ReadOf), the one date.
	*Observation `json:"-"`

	Outcome Outcome `json:"-"`
	Err     error   `json:"-"`
}

// Values is what a target says one entitlement field's values may be, for a
// picker and for ResolvesValue. Read says whether it was answered: the add-on
// keeps no copy of /values, so it is now or none.
type Values struct {
	valuesWire
	Read ReadState `json:"read"`
}

// valuesWire is values.json as it travels: Read is never the add-on's to set.
type valuesWire struct {
	Values     []string          `json:"values"`
	Labels     map[string]string `json:"labels,omitempty"`
	Enumerable bool              `json:"enumerable"`
	// BuiltinCount and BuiltinExamples are what the target left out of a group
	// list: "It lists 34 groups, all of them built in, like …".
	BuiltinCount    int      `json:"builtin_count,omitempty"`
	BuiltinExamples []string `json:"builtin_examples,omitempty"`
}

// ReadValues asks a target for one field's values.
func ReadValues(ctx context.Context, target, field string) Values {
	a, err := Get(target)
	if err != nil {
		return Values{Read: ReadOf(nil, Unread(CallResponse{Outcome: OutcomeUnreached, Err: err}))}
	}
	resp, _ := a.read(ctx, sendSpec{Method: http.MethodGet, Path: "/values/" + url.PathEscape(field)})
	if resp.Outcome != OutcomeSucceeded {
		return Values{Read: ReadOf(nil, Unread(resp))}
	}
	var wire valuesWire
	if err := DecodeReply(resp.Body, &wire); err != nil {
		return Values{Read: ReadOf(nil, unreadable(resp, err))}
	}
	if wire.Values == nil {
		wire.Values = []string{}
	}
	return Values{valuesWire: wire, Read: ReadOf(answeredNow(resp.Clock), Why{})}
}

// TargetSetting is one system-wide choice a target's add-on keeps, such as
// where home folders go, with what it may be.
type TargetSetting struct {
	Name       string            `json:"name"`
	Label      string            `json:"label"`
	Value      string            `json:"value"`
	SetBy      string            `json:"set_by,omitempty"`
	SetAt      *time.Time        `json:"set_at,omitempty"`
	Values     []string          `json:"values"`
	Labels     map[string]string `json:"labels,omitempty"`
	ValuesRead bool              `json:"values_read"`
}

// ReadSettings asks a target for its settings. The add-on keeps no copy of
// them, so the read is now or none: never "it has none".
func ReadSettings(ctx context.Context, target string) ([]TargetSetting, ReadState) {
	a, err := Get(target)
	if err != nil {
		return nil, ReadOf(nil, Unread(CallResponse{Outcome: OutcomeUnreached, Err: err}))
	}
	resp, _ := a.read(ctx, sendSpec{Method: http.MethodGet, Path: "/settings"})
	if resp.Outcome != OutcomeSucceeded {
		return nil, ReadOf(nil, Unread(resp))
	}
	var out struct {
		Settings []TargetSetting `json:"settings"`
	}
	if err := DecodeReply(resp.Body, &out); err != nil {
		return nil, ReadOf(nil, unreadable(resp, err))
	}
	if out.Settings == nil {
		out.Settings = []TargetSetting{}
	}
	return out.Settings, ReadOf(answeredNow(resp.Clock), Why{})
}

// PutSetting asks a target to change one setting. The add-on is the judge of
// what the value may be; its status and body come back for the handler to
// relay. ok is false when no answer came back, and then Outcome says whether
// the request never left (unreached) or may have been applied (indeterminate).
//
// A write, so it leaves the same trace as every other add-on mutation: an
// addon_operations row and its audit line committed before the call, claimed as
// the request goes out, and settled with how it ended. The row's id is the
// call_id in the body: a replay is answered from the first call and writes
// nothing.
func PutSetting(ctx context.Context, target, name, value, actor string) (CallResponse, bool) {
	a, err := Get(target)
	if err != nil {
		// Nothing to record against: the row's target is a foreign key.
		return CallResponse{Outcome: OutcomeUnreached, Err: err}, false
	}
	// The row's id joins the body as call_id in operate (contract 2: in the
	// body, inside the signature; contract 1 sent it as Idempotency-Key).
	body, _ := json.Marshal(map[string]any{"contract_version": ContractVersion, "value": value, "actor": actor})
	resp, _ := a.operate(ctx, db.AddonOperationParams{
		Target: target, Operation: "setting.put", ActorID: actor, SubjectID: name,
		// The value is not a secret: it is a dataset path, shown back on the
		// system page, and it is how a later read settles this record.
		About: value,
	}, sendSpec{Method: http.MethodPut, Path: "/settings/" + url.PathEscape(name), Body: body})
	return resp, resp.Status != 0
}

// HomeUsage is one account's home folder on a target, as the target read it.
type HomeUsage struct {
	Username  string `json:"username"`
	AccountID string `json:"account_id"`
	// Subject is whose home it is, by the add-on's attribution (as on
	// /subjects): what a home is matched to a person by, never the name.
	Subject    string `json:"subject,omitempty"`
	Home       string `json:"home"`
	UsedBytes  int64  `json:"used_bytes"`
	QuotaBytes int64  `json:"quota_bytes,omitempty"`
	// NotCounted is "locked" for a home the add-on could not count (its
	// dataset encrypted, its key not loaded): UsedBytes is then not a
	// reading, and the other homes are still whole.
	NotCounted string `json:"not_counted,omitempty"`
}

// Homes is every home folder on a target: a view built from homesWire. Read
// is the backend's own account of the reply (design §13.3), never the
// add-on's to set (task 1.0).
type Homes struct {
	Read ReadState `json:"read"`
	// UsageRead is the add-on's quota_read: every quota table was read. Not
	// served: a usage not read whole is absent from each row, never a state.
	UsageRead bool        `json:"-"`
	Homes     []HomeUsage `json:"homes,omitempty"`
}

// homesWire is profiles/storage/homes.json as it travels.
type homesWire struct {
	Homes     []HomeUsage `json:"homes"`
	QuotaRead *bool       `json:"quota_read"`
	TakenAt   *string     `json:"taken_at"`
	Current   *bool       `json:"current"`
	Stale     *Stale      `json:"stale"`
}

// ReadHomes asks a target for every home folder and its use; fresh asks for a
// read of the app now (a person pressing "Read again").
func ReadHomes(ctx context.Context, target string, fresh bool) Homes {
	a, err := Get(target)
	if err != nil {
		return Homes{Read: ReadOf(nil, Unread(CallResponse{Outcome: OutcomeUnreached, Err: err}))}
	}
	resp, _ := a.read(ctx, sendSpec{Method: http.MethodGet, Path: "/homes", Fresh: fresh})
	if resp.Outcome != OutcomeSucceeded {
		return Homes{Read: ReadOf(nil, Unread(resp))}
	}
	var wire homesWire
	if err := DecodeReply(resp.Body, &wire); err != nil {
		return Homes{Read: ReadOf(nil, unreadable(resp, err))}
	}
	if err := staleInvariant(resp.Body); err != nil || wire.Current == nil {
		// A reply that does not say whether its read is current, or says it
		// two ways, is not one to show as a reading (design §2(b), §4).
		return Homes{Read: ReadOf(nil, unreadable(resp, errors.New("current is missing or contradicts stale")))}
	}
	at, ok := takenAt(target, wire.TakenAt, resp.Clock)
	if !ok {
		return Homes{Read: ReadOf(nil, unreadable(resp, errors.New("taken_at does not read")))}
	}
	if _, why := Attribution(ctx, target); why != "" {
		// Outdated: its rows carry no subject because it predates
		// attribution, not because they are nobody's. Unknown: whose they
		// are could not be learned. Either way, not a reading of anybody's
		// home, and the reason says which.
		return Homes{Read: ReadOf(nil, whyOfUnreconciled(why))}
	}
	// A reply that does not say the usage was read whole did not read it.
	return Homes{UsageRead: wire.QuotaRead != nil && *wire.QuotaRead, Homes: wire.Homes,
		Read: ReadOf(&Observation{TakenAt: at, Current: *wire.Current, Stale: wire.Stale}, Why{})}
}

// Reach is what each of a target's own groups opens, as the target last read
// its folder permissions. Read none is "not read from the target": no data,
// and no date.
//
// A view built from reachWire: Read is the backend's own, never the add-on's.
type Reach struct {
	Read ReadState `json:"read"`
	// Groups is every group of the makerspace's own; an empty list is "opens
	// nothing yet". Each list is what holding the group ADDS to what every
	// account opens.
	Groups   map[string][]Place `json:"groups,omitempty"`
	Everyone []Place            `json:"everyone,omitempty"`
}

// ReadReach asks a target what its groups open; fresh asks for a read of the
// app now (a person pressing "Read again").
func ReadReach(ctx context.Context, target string, fresh bool) Reach {
	a, err := Get(target)
	if err != nil {
		return Reach{Read: ReadOf(nil, Unread(CallResponse{Outcome: OutcomeUnreached, Err: err}))}
	}
	resp, _ := a.read(ctx, sendSpec{Method: http.MethodGet, Path: "/reach", Fresh: fresh})
	if resp.Outcome != OutcomeSucceeded {
		return Reach{Read: ReadOf(nil, Unread(resp))}
	}
	var wire reachWire
	if err := DecodeReply(resp.Body, &wire); err != nil {
		return Reach{Read: ReadOf(nil, unreadable(resp, err))}
	}
	if err := staleInvariant(resp.Body); err != nil {
		return Reach{Read: ReadOf(nil, unreadable(resp, err))}
	}
	at, ok := takenAt(target, wire.TakenAt, resp.Clock)
	if !ok {
		return Reach{Read: ReadOf(nil, unreadable(resp, errors.New("taken_at does not read")))}
	}
	out := Reach{Read: ReadOf(&Observation{TakenAt: at, Current: wire.Current != nil && *wire.Current, Stale: wire.Stale}, Why{}),
		Groups: map[string][]Place{}, Everyone: placesOf(wire.Everyone)}
	for g, ps := range wire.Groups {
		out.Groups[g] = placesOf(ps)
	}
	return out
}

// reachWire is profiles/storage/reach.json as it travels (contract 1's read_at
// is taken_at). A reply that does not say it is current is not.
type reachWire struct {
	TakenAt  *string                `json:"taken_at"`
	Current  *bool                  `json:"current"`
	Stale    *Stale                 `json:"stale"`
	Groups   map[string][]placeWire `json:"groups"`
	Everyone []placeWire            `json:"everyone"`
}

// placeWire is a place as an add-on sends it (reach.json $defs/Place): no
// addresses and no roles, which Syndra fills (Place.Address, the role
// attribution) and an add-on must never be able to set (task 1.0).
type placeWire struct {
	Share   string `json:"share"`
	Folder  string `json:"folder"`
	Path    string `json:"path"`
	Access  string `json:"access"`
	Dataset string `json:"dataset"`
	Home    bool   `json:"home"`
	Usage   *struct {
		UsedBytes  int64 `json:"used_bytes"`
		QuotaBytes int64 `json:"quota_bytes,omitempty"`
	} `json:"usage"`
	NotCounted string `json:"not_counted"`
}

func placesOf(ws []placeWire) []Place {
	out := make([]Place, 0, len(ws))
	for _, w := range ws {
		out = append(out, Place{Share: w.Share, Folder: w.Folder, Path: w.Path, Access: w.Access,
			Dataset: w.Dataset, Home: w.Home, Usage: w.Usage, NotCounted: w.NotCounted})
	}
	return out
}

// Place is somewhere a member can connect, and what they can do there.
type Place struct {
	Share string `json:"share"`
	// Folder is the path inside the share, empty for the share's root.
	Folder  string `json:"folder,omitempty"`
	Path    string `json:"path"`
	Access  string `json:"access"` // "read" or "change"
	Dataset string `json:"dataset,omitempty"`
	Home    bool   `json:"home,omitempty"`
	// Usage is only on places the member can change, when it could be read.
	// UsedBytes 0 is "nothing saved here yet".
	Usage *struct {
		UsedBytes  int64 `json:"used_bytes"`
		QuotaBytes int64 `json:"quota_bytes,omitempty"`
	} `json:"usage,omitempty"`
	// NotCounted is why a place they can change has no usage when the target
	// itself is why (profiles/storage/reach.json): "folder" or "locked".
	NotCounted string `json:"not_counted,omitempty"`
	// SMBAddress and UNCAddress are filled by Syndra, never by an add-on:
	// the storage kind's view builds them from the connection
	// (handlers/kinds.Address), the one place an address is built.
	SMBAddress string `json:"smb_address,omitempty"`
	UNCAddress string `json:"unc_address,omitempty"`
	// Roles are the member's own roles whose groups open this place, filled
	// by Syndra: "from your Fabrication lead role". Empty for a home folder.
	Roles []PlaceRole `json:"roles,omitempty"`
}

// PlaceRole is one role, as a project and key.
type PlaceRole struct {
	ProjectID string `json:"project_id"`
	RoleKey   string `json:"role_key"`
}

// Storage is a storage.status reply read into Syndra's view.
func (r ReadReply) Storage() StorageStatus {
	// The storage profile (profiles/storage/status.json): the common status,
	// its credential keys required, plus the storage card's own three.
	var w storageWire
	raw, err := r.answer()
	if err == nil {
		err = r.decodeShape(storageNeed, raw, &w)
	}
	if err != nil {
		out := StorageStatus{}
		out.Outcome, out.Err = r.failed(err)
		return out
	}
	return StorageStatus{Usable: w.Usable, NeedsPassword: w.NeedsPassword, NeedsNewPassword: w.NeedsNewPassword,
		Places: placesOf(w.Places), PlacesReadable: w.PlacesReadable, QuotaRead: w.QuotaRead, Administers: w.Administers, Standing: w.Standing,
		Observation: &w.Observation, Outcome: OutcomeSucceeded}
}

// storageWire is what Storage reads of the profile's result, with places as
// the add-on sends them, never the view's.
type storageWire struct {
	Usable           bool        `json:"usable"`
	NeedsPassword    bool        `json:"needs_password"`
	NeedsNewPassword bool        `json:"needs_new_password"`
	Places           []placeWire `json:"places"`
	PlacesReadable   bool        `json:"places_readable"`
	QuotaRead        bool        `json:"quota_read"`
	Administers      bool        `json:"administers"`
	Standing         *Standing   `json:"standing"`
	Observation
}

// ActivityReport is what a target's own audit log says about one subject, and
// what that log could not see (common/activity.json).
//
// Deliberately NOT merged into Syndra's audit feed by the surface that renders
// it. Syndra's ledger records what Syndra did; this records what the account
// did on the target, including everything that happened without Syndra's
// involvement. Rendering the two as one feed would make the second look like
// the first, which is the whole reason the target is reconciled rather than
// trusted.
type ActivityReport struct {
	Events []ActivityEvent `json:"events"`
	// Uncovered names the resources that were not recording this member —
	// switched off, or scoped past them by a watch or ignore list. Without it
	// an empty result reads as "no activity", which is a different and far more
	// reassuring statement than "nobody was watching".
	Uncovered []string `json:"uncovered"`
	// Truncated says older events exist than the newest ones returned.
	Truncated bool `json:"truncated"`
	// Observation is when the log was read; nil only on a report that was
	// not read.
	*Observation
	// Read is the route's `read`, from Observation (ReadOf); a shape's
	// result never carries it.
	Read ReadState `json:"-"`

	Outcome Outcome `json:"-"`
	// Status is the add-on's raw HTTP status, carried so a caller can tell a
	// specific rejection (422: no bound account) from every other one without
	// string-matching Err's text.
	Status int   `json:"-"`
	Err    error `json:"-"`
}

// ActivityEvent is one entry from the target's audit log.
type ActivityEvent struct {
	At      string `json:"at"`
	Event   string `json:"event"`
	Success bool   `json:"success"`
	// Resource is where on the target it happened (a share, a door), named as
	// Uncovered names them.
	Resource string `json:"resource,omitempty"`
	// Address and Detail are what make a refusal actionable. Measured against
	// the live NAS: a week of SMB events was 553 rows, every one an
	// AUTHENTICATION failure, and without these two the whole week renders as
	// 553 identical lines saying nothing.
	Address string `json:"address,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// Activity reads the target's audit log for one subject.
//
// The add-on has implemented `activity.get` since the platform landed and the
// backend's policy table has always declared it, but nothing ever called it —
// so the two TrueNAS roles it needs, `audit.query` and `sharing.smb.query`,
// were configured on the deployment's API key and exercised by nothing. The
// same shape as every other defect this branch found: two halves that agree
// with each other and never meet.
//
// The subject is the person whose log it is and the actor whoever asked (the
// operator on the person page): the guide's subject/actor split, never the
// member named as their own reader.
func Activity(ctx context.Context, target, subject, actor, since string, fresh bool) ActivityReport {
	params := map[string]any{}
	if since != "" {
		params["since"] = since
	}
	return Read(ctx, target, "activity.get", subject, actor, params, fresh).Activity()
}

// Activity is an activity.get reply read into Syndra's view.
func (r ReadReply) Activity() ActivityReport {
	var out ActivityReport
	raw, err := r.answer()
	if err == nil {
		err = r.decodeShape(activityNeed, raw, &out)
	}
	if err != nil {
		read := ReadOf(nil, r.notRead(err))
		if r.Status == http.StatusUnprocessableEntity {
			// No bound account: an answer, not a log, dated when Syndra asked
			// (answeredNow), so no reader dates it by its own clock.
			read = ReadOf(answeredNow(r.Clock), Why{})
		}
		out = ActivityReport{Status: r.Status, Read: read}
		out.Outcome, out.Err = r.failed(err)
		return out
	}
	out.Read = ReadOf(out.Observation, Why{})
	// Never nil to a caller: a JSON `null` and an empty list render as
	// different things, and "no events" is the answer this read most often
	// gives.
	if out.Events == nil {
		out.Events = []ActivityEvent{}
	}
	if out.Uncovered == nil {
		out.Uncovered = []string{}
	}
	out.Outcome, out.Status = OutcomeSucceeded, r.Status
	return out
}

// SystemReport is the NAS's own account of itself: what it is, what is wrong
// with it, how full it is, and which of its services are running.
//
// Separate from `TargetHealth`, which is the ADD-ON's account of the target — is it
// answering, is the version tested, has the mutation log been rewritten. That
// one is cheap and polled; this one costs four calls to the target and is read
// when somebody opens the page. Merging them would make every poll four times
// heavier to carry something nobody is watching change.
type SystemReport struct {
	System   *SystemInfo    `json:"system,omitempty"`
	Alerts   []TargetAlert  `json:"alerts,omitempty"`
	Pools    []PoolStatus   `json:"pools,omitempty"`
	Services []ServiceState `json:"services,omitempty"`
	// Degraded names the sources that could not be read. A partial answer that
	// does not say which part is missing is a whole answer that is wrong.
	Degraded []string `json:"degraded,omitempty"`
	// Read is the route's `read`: health.get keeps no copy, so now or none.
	// Never decoded: what the add-on sends is not its to set.
	Read ReadState `json:"-"`

	Outcome Outcome `json:"-"`
	Err     error   `json:"-"`
}

// SystemInfo is the target identifying itself. The add-on drops the chassis
// serial, the license and the manufacturer before they reach here.
type SystemInfo struct {
	Hostname      string  `json:"hostname,omitempty"`
	Version       string  `json:"version,omitempty"`
	UptimeSeconds float64 `json:"uptime_seconds,omitempty"`
}

// TargetAlert is one alert the NAS raised about itself. Text arrives with the
// target's markup already stripped by the add-on.
type TargetAlert struct {
	Level     string `json:"level"`
	Class     string `json:"klass,omitempty"`
	Text      string `json:"text"`
	At        string `json:"at,omitempty"`
	Dismissed bool   `json:"dismissed"`
}

// PoolStatus is one pool's health and how full it is.
type PoolStatus struct {
	Name           string `json:"name"`
	Status         string `json:"status"`
	Healthy        bool   `json:"healthy"`
	Warning        bool   `json:"warning"`
	FreeBytes      int64  `json:"free_bytes"`
	AllocatedBytes int64  `json:"allocated_bytes"`
	SizeBytes      int64  `json:"size_bytes"`
}

// ServiceState is one service and whether it is running.
type ServiceState struct {
	Service string `json:"service"`
	State   string `json:"state"`
	Enabled bool   `json:"enable"`
}

// SystemHealth reads what the target says about itself.
//
// `health.get` was declared in the manifest, implemented by the add-on,
// dispatched by it and given a policy entry from the day the platform landed,
// and no line of backend code ever called it — so the surface that lists what a
// target can do advertised a capability with nothing behind it. The four reads
// it makes are the ones an operator wants first when a NAS misbehaves: a failing
// disk, a degraded pool, a stopped `cifs`.
//
// It is about the target, so it has no subject; actor is the operator who
// opened the page.
func SystemHealth(ctx context.Context, target, actor string) SystemReport {
	return Read(ctx, target, "health.get", "", actor, nil, false).Health()
}

// Health is a health.get reply's `result` read into Syndra's view.
//
// ponytail: SystemReport is TrueNAS-shaped; at major 3 it goes and the raw
// renderer serves health.get (it declares no registry result).
func (r ReadReply) Health() SystemReport {
	raw, err := r.answer()
	var out SystemReport
	if err == nil {
		err = DecodeReply(raw, &out)
	}
	if err != nil {
		out = SystemReport{Read: ReadOf(nil, r.notRead(err))}
		out.Outcome, out.Err = r.failed(err)
		return out
	}
	out.Outcome, out.Read = OutcomeSucceeded, ReadOf(answeredNow(r.Clock), Why{})
	return out
}
