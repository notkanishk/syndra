package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The entitlement plane (design §4).
//
// Level-triggered: the request carries a resolved desired state and this
// converges the account onto it. Not a delta — `user.update({groups})` is a
// full replace, which is what makes retry safe by construction and makes
// "revoke partial" the same call as "grant partial" with a different set.
//
// Account existence is part of that convergence rather than a separate
// operation, and that dissolves an ordering problem instead of answering it.
// Keeping `account.ensure` as its own call meant the apply — a versioned
// snapshot on the outbox — and the creation — a one-shot on another path — had
// nothing sequencing them, so an apply could reach a subject whose account did
// not exist yet.

// ApplyRequest is one subject's resolved desired state.
type ApplyRequest struct {
	// ContractVersion is the wire version the caller speaks. Declared here
	// because `decodeStrict` refuses what it does not understand, so a field the
	// backend sends and this struct omits is not a tolerated extra — it is a
	// 400 on every call, which is precisely how this arrived: both sides were
	// tested against their own fake and the two fakes agreed with each other.
	ContractVersion int    `json:"contract_version"`
	CallID          string `json:"call_id"`
	Subject         string `json:"subject"`
	// Email is what a username is derived from, and only when an account has to
	// be created. An existing binding is authoritative: a later email change
	// MUST NOT rename an account, because renaming disturbs its home directory,
	// its ACL entries and its SMB identity.
	Email string `json:"email"`
	// Fingerprint is the target state the plan was computed against, echoed
	// back so this call can refuse if the subject moved in between. Required:
	// an absent one verifies vacuously, and "the diff you approved is the diff
	// that lands" is not a property a caller gets to opt out of.
	Fingerprint string `json:"fingerprint,omitempty"`
	// PlanID is the approval this apply executes, recorded rather than checked:
	// the add-on holds no plans, and what it can do is name in its own log what
	// authorised the write. In signed mode it is inside the MAC, so a call
	// re-aimed at another approval fails verification.
	PlanID string `json:"plan_id,omitempty"`
	// Actor is who the backend recorded as deciding this. The mutation log
	// promises who did what to whom, and a record naming only the subject
	// answers two thirds of that.
	Actor string `json:"actor,omitempty"`
	// Desired is the whole set, by field. Absent and empty are different: one
	// says "do not manage this", the other says "make it empty".
	Desired map[string]json.RawMessage `json:"desired"`
}

// ApplyOutcome is what happened, in the BulkOutcome shape the operator surface
// already renders.
type ApplyOutcome struct {
	Subject string `json:"subject"`
	Effect  string `json:"effect"`
	Detail  string `json:"detail"`
	// Consequence is what the subject is left holding — the part a count never
	// tells you.
	Consequence string `json:"consequence,omitempty"`
	// Username is the derived or bound account name, reported so no separate
	// creation call has to be sequenced before this one to learn it.
	Username string `json:"username,omitempty"`
	// AccountID is that account's uid, as contract 2's string account_id.
	// Reported beside the name because the name can move out of band and this
	// cannot. It is a key within this reply's read, not an identity across
	// reads: TrueNAS can hand a deleted account's uid outside this add-on's
	// range to a new one (identity_resolve.go).
	AccountID string `json:"account_id,omitempty"`
	// Standing is whether that account can be used yet, and who is waited on
	// (design §6). It travels with AccountID, and only when an account exists.
	Standing *Standing `json:"standing,omitempty"`
	// Fingerprint is the subject's state AFTER this call, so the next plan
	// starts from something current.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Observed is the managed fields as the TARGET reported them after the
	// write, never as this add-on asked for them.
	//
	// The distinction is the whole point of the field. A value assembled from
	// the request agrees with the request by construction, so it can confirm
	// nothing and, recorded as a merge base, would make every later difference
	// resolve as "the target is wrong" — which is the state this add-on was in.
	// Absent when the read after the write did not happen; see Unverified.
	Observed map[string]any `json:"observed,omitempty"`
	// Unverified says the mutation landed and its result could not be read.
	//
	// A separate axis from the effect, deliberately. "Did the write happen" and
	// "do we know what it produced" are different questions, and collapsing
	// them either reports a completed write as failed — inviting a retry of
	// something already done — or reports an unverified state as confirmed,
	// which is the lie this whole change is about. Fingerprint and Observed are
	// both omitted whenever this is set, so nothing downstream can mistake an
	// assumption for a reading.
	Unverified bool `json:"unverified,omitempty"`
	// Conflict is set when an unbound account already holds the derived name.
	// The operation stops and this carries what an operator needs to decide.
	Conflict *BindingConflict `json:"conflict,omitempty"`
}

// smbWaiting is what an account wanting SMB on says while it waits for the
// member's next password, the only call TrueNAS switches it on in. The plan
// says it too, so the two never disagree about a change only a password makes.
func smbWaiting(current *Subject) string {
	if current.PasswordSet {
		return "Waiting for " + current.Username + " to set their password again: TrueNAS switches SMB on only together with a new password."
	}
	return "Waiting for " + current.Username + " to set a password before SMB can be enabled."
}

// observedFields is the managed half of a subject as the target reports it.
//
// Managed fields only, matching what the merge compares: an unmanaged field is
// not "unchanged", it is out of scope, and carrying it would invite a base that
// claims authority over something Syndra never set.
//
// A managed limit is the effective limit the target now holds, read back from
// its quota table exactly as /subjects state reports it (homeLimits), so the
// backend's merge base has the limit straight after an apply; left out when
// the table could not be read, or the gate skipped its reads (judgedAll):
// unknown, never "no limit".
func (srv *server) observedFields(ctx context.Context, where homeRead, desired desiredState, s *Subject) map[string]any {
	state := entitlementState(s)
	if state == nil {
		return nil
	}
	out := map[string]any{}
	for field, value := range state {
		if desired.managed[field] {
			out[field] = value
		}
	}
	if desired.managed[FieldHomeQuota] && judgedAll(ctx, homeLimitReads...) {
		if limit, read := srv.homeLimits(ctx, where, []Subject{*s})[s.UID]; read {
			out[FieldHomeQuota] = []string{limit}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// entitlementState is a subject in the vocabulary the manifest declares, rather
// than the vocabulary the NAS uses.
//
// One definition, used by both directions: the observed values an apply reports
// after a write, and the current values `/subjects` serves for a reconciliation
// to compare against. Two functions producing this map would be two answers to
// "what does this account hold", and the pair would disagree the first time a
// field was added to one of them.
//
// Groups are sorted because membership is a SET, and a target that returns them
// in its own order would otherwise read as a change on every pass.
func entitlementState(s *Subject) map[string]any {
	if s == nil {
		return nil
	}
	// [], never null, for no groups (contract 2, task 1.0a): a list field is
	// a list.
	groups := append([]string{}, s.Groups...)
	sort.Strings(groups)
	// The home in the mapping's own vocabulary: whether the account has one,
	// wherever it is, so a home made before the location changed still reads
	// as agreeing with the role. The limit is not reported: a failed quota read
	// would then read as drift, and the limit is set on every apply instead.
	home := []string{}
	if s.Home != "" {
		home = []string{"true"}
	}
	return map[string]any{
		FieldGroup:      groups,
		FieldEnabled:    s.Enabled,
		FieldSMBEnabled: s.SMBEnabled,
		FieldHome:       home,
	}
}

// Effects, matching the backend's vocabulary so one renderer serves both.
const (
	EffectApplied  = "applied"
	EffectNoChange = "no_change"
	EffectBlocked  = "blocked"
	EffectApply    = "apply"
)

// BindingConflict is a binding that names no account because the account it would name is not
// this subject's alone to have (common/binding_conflict.json): another account holds the name or
// the number, two accounts hold the key, or another subject's binding names the same account.
//
// Silently adopting it is the dangerous outcome: that account may belong to
// somebody else entirely, and adopting it hands them a subject's entitlements
// along with whatever is already in its home directory. So the operation stops
// and an operator chooses (BindingConflict.words).
type BindingConflict struct {
	// Reason is which of the four it is; set by worded from the flags below.
	Reason string `json:"reason"`
	// Username and AccountID are the holder's; Holders instead when the key is ambiguous.
	Username  string   `json:"username,omitempty"`
	AccountID string   `json:"account_id,omitempty"`
	Holders   []Holder `json:"holders,omitempty"`
	// Adoptable says the account exists, no other subject is bound to it and
	// it is known not to be the add-on's own, which is the only case the
	// adoption action can act on.
	Adoptable bool   `json:"adoptable"`
	BoundTo   string `json:"bound_to,omitempty"`
	// Detail and Next are words(), carried with the conflict wherever it travels (an outcome, a
	// BINDING_CONFLICT problem, /subjects' conflicts: common/binding_conflict.json). Set once, by
	// worded, where a conflict is made.
	Detail string `json:"detail"`
	Next   string `json:"next"`
	// claimedTwice is another subject's binding naming the same account (attribute): not on the
	// wire, which says it as the reason.
	claimedTwice bool
	// serviceAccount is the add-on's own account holding the name, which
	// account.adopt refuses (refuseSelfAccount). Not on the wire: adoptable
	// false already says the one thing Syndra acts on, and words says why.
	serviceAccount bool
	// numberHeld is the recorded name gone and its uid (outside the add-on's range, which can be
	// handed out again) now held by another name, which was: not on the wire.
	numberHeld bool
	was        string
	// recorded is a recorded binding's conflict (boundAccount: its name or its number is held),
	// never a create's. Only then can adoption move the binding to the holder (attributeOver sets
	// Adoptable, adoptAccount moves it). Not on the wire: reason and adoptable already say it.
	recorded bool
	// sharedHolder is a recorded conflict whose holder another person's conflict names too: adoptable
	// for neither (attributeOver), since which of them it belongs to is the operator's to decide.
	sharedHolder bool
	// selfUnknown is the add-on not yet knowing its own account (auth.me),
	// while account.adopt refuses everything; not on the wire either.
	selfUnknown bool
}

// unboundConflict is an account already holding the name an unbound subject
// derives, built here once for plan and apply. Adoptable is account.adopt's
// own rule (adoptAccount): no other subject holds the account, the add-on
// knows its own account, and this is not it (refuseSelfAccount, the same check).
func (s *server) unboundConflict(account *Subject, owner string) *BindingConflict {
	_, _, known := s.nas.Self()
	self := s.refuseSelfAccount(account.Username) != nil
	return (&BindingConflict{
		Username: account.Username, AccountID: accountID(account.UID),
		Adoptable: owner == "" && known && !self, BoundTo: owner,
		serviceAccount: self, selfUnknown: !known,
	}).worded()
}

// Holder is one account an ambiguous key names (common/binding_conflict.json#/$defs/Holder).
type Holder struct {
	Username  string `json:"username"`
	AccountID string `json:"account_id"`
}

// The conflict reasons (common/binding_conflict.json).
const (
	reasonNameHeld     = "name_held"
	reasonNumberHeld   = "number_held"
	reasonAmbiguous    = "ambiguous"
	reasonClaimedTwice = "claimed_twice"
)

// worded sets the conflict's Reason, Detail and Next, once, where it is made.
func (c *BindingConflict) worded() *BindingConflict {
	switch {
	case len(c.Holders) > 0:
		c.Reason = reasonAmbiguous
	case c.claimedTwice:
		c.Reason = reasonClaimedTwice
	case c.numberHeld:
		c.Reason = reasonNumberHeld
	default:
		c.Reason = reasonNameHeld
	}
	c.Detail, c.Next = c.words()
	return c
}

// leftByCrashedCreate is design §5's one adoption without a person (5.3d):
// the unbound account holding this subject's derived name is the one this
// subject's own create made and never recorded, because the add-on stopped,
// or the NAS stopped answering, between the create and its record. Plan and
// apply both ask it, so the plan never says "conflict" for an account the
// apply adopts, or the other way round. Every check must hold, or it stays
// the conflict an operator decides:
//   - the account's name is exactly the derived one;
//   - account.adopt's own rule allows it (conflict.Adoptable: no binding
//     names it, the add-on knows its own account and this is not it);
//   - its uid is in this add-on's range, so it is no system or built-in
//     account and none a person made by hand, and no binding holds that uid
//     under an older name;
//   - it is still exactly as a create leaves it: no usable password and SMB
//     off (the create sends password_disabled true and smb false; only a
//     member's password.set changes either). This one does not read the log,
//     so it holds when the log does not: a whole-volume restore brings back
//     an old create in doubt with the log and the store together, and an
//     account since adopted by someone, released, and adopted by another has
//     been used in between;
//   - the log holds a user.create intent for THIS subject that asked for that
//     very uid, whose result is unknown; no binding of that uid by anyone,
//     and none of this subject, logged since; and no other subject's create
//     of the uid still open (MutationLog.CreateInDoubt). A uid is usually
//     handed out once, but not always (an orphan group's gid is reused, a
//     restored store rolls ClaimID back), so the log is read across subjects
//     rather than the uid trusted to name one create.
func (s *server) leftByCrashedCreate(subject, derived string, account *Subject, conflict *BindingConflict) (bool, error) {
	floor, ceiling := s.idRange()
	if account.Username != derived || !conflict.Adoptable || !inIDRange(account.UID, floor, ceiling) ||
		account.PasswordSet || account.SMBEnabled {
		return false, nil
	}
	if bound, err := s.accountBound(account); err != nil || bound {
		return false, err
	}
	return s.log.CreateInDoubt(subject, accountID(account.UID))
}

// adoptionWords prefixes an outcome with leftByCrashedCreate's adoption, once
// for plan and apply. An outcome that converged nothing still bound the
// account, so it says applied (the plan: apply), as the create it finishes
// would; a blocked plan is left as it is, and a blocked apply says the
// binding was recorded.
func adoptionWords(out ApplyOutcome, planned bool) ApplyOutcome {
	said := fmt.Sprintf("Adopted %s, which an earlier create made and could not record.", out.Username)
	if planned {
		said = fmt.Sprintf("Adopts %s, which an earlier create made and could not record.", out.Username)
	}
	switch out.Effect {
	case EffectNoChange:
		out.Effect = EffectApplied
		if planned {
			out.Effect = EffectApply
		}
	case EffectBlocked:
		if planned {
			return out
		}
		// Only a block that arose after the checks applyOne asks first (the
		// group table changed in between): the binding was written.
		out.Consequence = "Only the binding was recorded; nothing on the account was changed."
	}
	out.Detail = strings.TrimSpace(said + " " + out.Detail)
	return out
}

// words says what a conflict is and what the operator does next, once for
// plan and apply. adoptable is exactly when account.adopt would succeed
// (adoptAccount): no other subject holds the account, it is known not to be
// the add-on's own, and this subject has no binding. A subject whose bound
// name another account now holds has a binding, so adopt refuses it: the
// operator releases first.
func (c BindingConflict) words() (detail, next string) {
	switch {
	case len(c.Holders) > 0:
		return ambiguityWords()
	case c.claimedTwice:
		return fmt.Sprintf("The account %s is recorded for this person and for someone else, so Syndra changes it for neither.", c.Username),
			"Stop tracking it for whichever of the two it does not belong to."
	case c.recorded && (c.Adoptable || c.sharedHolder):
		// The holder is bound to nobody (attributeOver), so adopting it moves this person's
		// binding to it in one step; unless another person's conflict names it too.
		detail = fmt.Sprintf("The name %s this person's account is recorded under is now held by a different account.", c.Username)
		if c.numberHeld {
			detail = fmt.Sprintf("The account %s, recorded for this person, is gone, and its number is now held by a different account, %s.", c.was, c.Username)
		}
		switch {
		case c.sharedHolder:
			return detail, fmt.Sprintf("Another person's record points to %s too, so it can't be adopted for either yet. Stop tracking the record of whichever of the two it is not, then adopt %s for the other.", c.Username, c.Username)
		case c.numberHeld:
			return detail, fmt.Sprintf("Adopt %s if it is theirs. If it is not, stop tracking this person's old account; the next change creates a new one for them.", c.Username)
		}
		return detail, fmt.Sprintf("Adopt %s if it is theirs. If it is not, stop tracking this person's old account, or rename %s on TrueNAS.", c.Username, c.Username)
	case c.serviceAccount:
		return fmt.Sprintf("%s is the account this add-on signs in to the app with, so it is never adopted.", c.Username),
			"Create this subject's account in the app under another name, then adopt that."
	case c.Adoptable:
		return fmt.Sprintf("An account named %s already exists and is not bound to anyone.", c.Username),
			"Adopt it, or rename it in the app."
	case c.BoundTo != "":
		return fmt.Sprintf("An account named %s already exists and is bound to another subject.", c.Username),
			"If it is not theirs, release it from that subject, then adopt it here."
	case c.numberHeld:
		return fmt.Sprintf("The account %s, recorded for this person, is gone, and its number is now held by a different account, %s.", c.was, c.Username),
			fmt.Sprintf("Stop tracking this person's old account; the next change creates a new one for them. Adopt %s instead only if it is theirs.", c.Username)
	case c.selfUnknown:
		return fmt.Sprintf("An account named %s already exists, and Syndra can't check yet whether it is the account this add-on signs in to the app with.", c.Username),
			"Try again shortly."
	default:
		return fmt.Sprintf("The name %s this person's account is recorded under is now held by a different account.", c.Username),
			"Stop tracking this person's old account first, then adopt that account only if it is theirs, or rename it on TrueNAS."
	}
}

var errStaleFingerprint = errors.New("the subject's state on the target has changed since the plan")

// errNoIdentityToDeriveFrom is an apply that would have to CREATE an account and
// carries nothing to name it after. The derivation is deterministic from the
// email localpart, so a call without one produces a name derived from the
// subject id — valid, stable, and not the name the plan predicted.
var errNoIdentityToDeriveFrom = errors.New("no identity to derive a username from")

// standingOf is s's standing with the SMB this request asks for as its wish
// (Subject.wantsSMB), so a plan or an apply waiting on the member's new
// password says so in its standing as its detail does (smbWaiting).
func (d desiredState) standingOf(s *Subject) *Standing {
	w := *s
	w.wantsSMB = d.managed[FieldSMBEnabled] && d.smbEnabled
	// A request is about a subject Syndra holds, so the account is bound, and what it asks for the
	// account is its wish.
	w.unbound = false
	w.wantsEnabled = d.wishEnabled()
	return standingOf(&w)
}

// wishEnabled is the account on or off the request asks for, nil when it names no such field.
func (d desiredState) wishEnabled() *bool {
	if !d.managed[FieldEnabled] {
		return nil
	}
	on := d.enabled
	return &on
}

// offWish is wishEnabled when it is off, and nil otherwise: the one wish that is safe to record
// before the write, since it never claims an account is on that may not be.
func (d desiredState) offWish() *bool {
	if w := d.wishEnabled(); w != nil && !*w {
		return w
	}
	return nil
}

// desiredState is the request's fields, decoded once into the shapes this
// add-on actually converges.
type desiredState struct {
	groups     []string
	enabled    bool
	smbEnabled bool
	// wantsHome is a role giving its holder a home folder. Where it goes is
	// the system's one home location, homeRoot, filled from the add-on's own
	// setting rather than sent per role: two roles can't disagree about it.
	wantsHome bool
	homeRoot  string
	// homeQuota is the largest limit any of their roles (or an operator, for
	// this one person) gives, in bytes. Zero when none was given.
	// homeUnlimited is a role or an operator giving "No limit" ("0"), which
	// is the largest limit there is: the folder's limit is lifted.
	homeQuota     int64
	homeUnlimited bool
	// managed records which fields the request named at all. A field the
	// backend did not send is one this target does not manage for that subject,
	// and converging it to a zero value would be inventing an instruction.
	managed map[string]bool
}

// unholdable is a desired state this app cannot hold: a key outside the
// entitlement schema, a value that does not fit its role, a group the NAS does
// not have or a built-in one. One error type, so /plan answers it `blocked`
// and /apply 422 APPLY_BLOCKED, and the two cannot disagree about which inputs
// those are (AUTHORING.md, "Every value is checked against its role").
type unholdable string

func (e unholdable) Error() string { return string(e) }

func cannotHold(format string, a ...any) error { return unholdable(fmt.Sprintf(format, a...)) }

// blockedOr answers an apply's failure before any write. One the app cannot
// hold is the blocked outcome (422 APPLY_BLOCKED, as the plan said); anything
// else keeps status.
func blockedOr(subject string, err error, status int) (ApplyOutcome, int, error) {
	var u unholdable
	if errors.As(err, &u) {
		return ApplyOutcome{
			Subject: subject, Effect: EffectBlocked,
			Detail: err.Error(), Consequence: "Nothing was changed.",
		}, http.StatusUnprocessableEntity, nil
	}
	return ApplyOutcome{}, status, err
}

// decodeDesired is decodeDesiredFields with the system's home location filled
// in, so the plan and the apply decide homes from the same place.
func (s *server) decodeDesired(raw map[string]json.RawMessage) (desiredState, error) {
	d, err := decodeDesiredFields(raw)
	if err != nil || !d.wantsHome {
		return d, err
	}
	// Where home folders go is the add-on's own setting, in its store: a failure is the store's,
	// answered alike by the plan and the apply (unreadable).
	if d.homeRoot, err = s.homeRoot(); err != nil {
		return d, unreadable(err)
	}
	return d, nil
}

func decodeDesiredFields(raw map[string]json.RawMessage) (desiredState, error) {
	d := desiredState{managed: map[string]bool{}}
	for field, value := range raw {
		// JSON null decodes into Go's zero value without error, which here is
		// an instruction: `enabled: null` would lock the account and
		// `group: null` remove every managed group. FieldValue
		// (common/field.json) is an array or a boolean, never null, so it is
		// refused for every field before any of them is read.
		if string(bytes.TrimSpace(value)) == "null" {
			return desiredState{}, cannotHold("field %q is null, which is not a value; leave a field out to leave it alone", field)
		}
		d.managed[field] = true
		switch field {
		case FieldGroup:
			if err := json.Unmarshal(value, &d.groups); err != nil {
				return desiredState{}, cannotHold("field %q must be a list of group names", field)
			}
			sort.Strings(d.groups)
		case FieldEnabled:
			if err := json.Unmarshal(value, &d.enabled); err != nil {
				return desiredState{}, cannotHold("field %q must be a boolean", field)
			}
		case FieldSMBEnabled:
			if err := json.Unmarshal(value, &d.smbEnabled); err != nil {
				return desiredState{}, cannotHold("field %q must be a boolean", field)
			}
		case FieldHome:
			var gives []string
			if err := json.Unmarshal(value, &gives); err != nil {
				return desiredState{}, cannotHold("field %q must be a list of \"true\"", field)
			}
			for _, g := range gives {
				if g != "true" {
					return desiredState{}, cannotHold("field %q: a role either gives a home folder (\"true\") or names nothing, not %q", field, g)
				}
			}
			d.wantsHome = len(gives) > 0
		case FieldHomeQuota:
			var limits []string
			if err := json.Unmarshal(value, &limits); err != nil {
				return desiredState{}, cannotHold("field %q must be a list of byte counts", field)
			}
			for _, l := range limits {
				n, err := strconv.ParseInt(strings.TrimSpace(l), 10, 64)
				if err != nil || n < 0 {
					return desiredState{}, cannotHold("field %q: %q is not a byte count", field, l)
				}
				if n == 0 {
					d.homeUnlimited = true
				}
				if n > d.homeQuota {
					d.homeQuota = n
				}
			}
		default:
			// A field this add-on does not understand is refused rather than
			// ignored. Ignoring it would let the backend believe it had
			// converged something nothing acted on — the same class of silence
			// as dropping an unknown parameter.
			return desiredState{}, cannotHold("field %q is not in this add-on's entitlement schema", field)
		}
	}
	// A channel is off whenever the account is (design §3, role channel), so
	// an account switched off takes SMB with it whatever the request said of
	// SMB. The backend sends that already; the add-on holds it too, so no
	// caller can leave a disabled account reachable over SMB.
	if d.managed[FieldEnabled] && !d.enabled {
		d.managed[FieldSMBEnabled], d.smbEnabled = true, false
	}
	return d, nil
}

// fingerprintSubject digests a subject's state as this add-on sees it.
//
// Length-prefixed, for the reason the backend's is: any separator can appear
// inside a group name, and two field lists hashing alike is a collision an
// attacker picks rather than finds. Absence has its own token, because "no
// account" and "an account with no groups" are different states and a plan
// computed against one must not verify against the other.
func fingerprintSubject(s *Subject) string {
	h := sha256.New()
	write := func(f string) { fmt.Fprintf(h, "%d:", len(f)); h.Write([]byte(f)) }
	if s == nil {
		write("absent")
		return hex.EncodeToString(h.Sum(nil))
	}
	write("present")
	write(s.Username)
	write(strconv.FormatInt(s.UID, 10))
	write(strconv.FormatBool(s.Enabled))
	write(strconv.FormatBool(s.SMBEnabled))
	groups := append([]string(nil), s.Groups...)
	sort.Strings(groups)
	for _, g := range groups {
		write(g)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// handleApply converges one subject.
func (s *server) handleApply(w http.ResponseWriter, r *http.Request, body []byte) {
	var req ApplyRequest
	if !decodeRequest(w, body, &req, CodeBadRequest) || !writeContractRefusal(w, req.ContractVersion) {
		return
	}
	if strings.TrimSpace(req.CallID) == "" || strings.TrimSpace(req.Subject) == "" {
		writeError(w, http.StatusBadRequest, CodeBadRequest, "An apply needs a call_id and a subject.", nil)
		return
	}
	if strings.TrimSpace(req.Fingerprint) == "" {
		// A missing fingerprint is refused, not skipped. §8's guarantee is that
		// the diff an operator approved is the diff that lands, and a check that
		// silently passes when the field is absent is a guarantee that holds
		// only for callers who chose to be bound by it.
		writeError(w, http.StatusBadRequest, CodeFingerprintRequired,
			"This call carries no fingerprint, so there is nothing to verify the plan against.", nil)
		return
	}

	// Deduplicated before the lifecycle gate and the fingerprint, so a replay
	// during a maintenance window returns what it returned rather than being
	// refused — the call already happened, and refusing it now would report a
	// completed mutation as queued — and a re-plan's new fingerprint does not
	// turn a replay into PLAN_STALE (calls.go).
	identity := map[string]any{"subject": req.Subject, "desired": plainJSON(req.Desired)}
	s.once(w, req.CallID, kindApply, req.Subject, identity, func(w http.ResponseWriter) { s.applyNow(r.Context(), w, req) })
}

// applyNow is one apply that was not a replay, admitted by the lifecycle gate
// and alone for its subject (once).
func (s *server) applyNow(ctx context.Context, w http.ResponseWriter, req ApplyRequest) {
	// Try again's arm is spent here, the one place (design-version-check
	// §12.4): by any apply for the trial's subject under another call_id,
	// before it runs, so it answers as at rest; and by the trial's own, once it
	// answers anything but "nothing was sent", which leaves its row queued.
	who := applyCaller(req)
	s.spendTrials(who, func(t Trial) bool { return t.Subject == req.Subject && t.CallID != req.CallID })
	outcome, status, err := s.applyOne(ctx, req)
	if !errors.Is(err, ErrNotSent) && !errors.Is(err, errTornRead) {
		s.spendTrials(who, func(t Trial) bool { return t.CallID == req.CallID })
	}
	switch {
	case writeUnsupported(w, err, true):
		// A function this change needs is not unchanged (gate, sendWrite's
		// backstop), or a read before the first write failed its decode:
		// nothing was sent, 503 with Retry-After and the functions it needs,
		// so it waits for the add-on update without spending an attempt
		// (design-version-check §14). A failure after a write never carries
		// one (acted, sendWrite).
	case errors.Is(err, errStaleFingerprint):
		// Its own code, because it is its own operator action. Every other
		// refusal here means "fix something and try again"; this one means
		// the subject moved since the diff was approved, and what has to
		// happen next is a re-plan somebody reads.
		writeError(w, status, CodePlanStale,
			"The subject's state on the target has changed since the plan was computed.",
			map[string]any{"subject": req.Subject})
	case errors.Is(err, errStoreUnreadable):
		// The add-on's own records, never the NAS (which a 502 would blame): one rule and one
		// sentence for every route (decodeBinding). 500, which Syndra reads as possibly acted:
		// true of a create whose binding could not then be written, and harmless otherwise. Before
		// ErrNotSent: a write whose records could not be read, a decode or the store itself
		// failing, is both, and nothing was sent (admit).
		writeError(w, http.StatusInternalServerError, CodeStoreUnreadable, storeUnreadableDetail, nil)
	case errors.Is(err, ErrNotSent):
		// Nothing reached the NAS, so nothing changed on it (the add-on's own
		// binding may have been saved), and the backend keeps the change queued. Every failure after a write was sent stays
		// APPLY_FAILED, a 5xx that says "may have acted": createAndConverge
		// drops ErrNotSent from those (acted).
		writeNotSent(w, err,
			"The NAS could not be reached, so nothing was sent to it.")
	case errors.Is(err, errTornRead):
		// TrueNAS changed mid-read: nothing judged, nothing sent, queued again (TARGET_CHANGED).
		writeTornRead(w)
	case errors.Is(err, errNotLogged):
		// 500, which Syndra reads as "may have acted". Conservative, not a
		// claim: the write that could not be recorded was not sent, and usually
		// nothing was; it is the one answer that puts the change in front of a
		// person, which a failing disk needs.
		writeError(w, http.StatusInternalServerError, CodeApplyFailed, notLoggedDetail, nil)
	case err != nil:
		writeError(w, status, CodeApplyFailed, err.Error(), nil)
	case outcome.Conflict != nil:
		// A blocked apply is a problem whose extension members are the
		// outcome (contract 2): the operator's adoption decision rides on it.
		writeOutcomeRefusal(w, status, CodeBindingConflict, outcome)
	case outcome.Effect == EffectBlocked:
		writeOutcomeRefusal(w, http.StatusUnprocessableEntity, CodeApplyBlocked, outcome)
	default:
		writeJSON(w, status, outcome)
	}
}

// applyOne is the convergence.
func (s *server) applyOne(ctx context.Context, req ApplyRequest) (ApplyOutcome, int, error) {
	desired, err := s.decodeDesired(req.Desired)
	if err != nil {
		// Not unholdable: where home folders go could not be read from the
		// add-on's own store.
		return blockedOr(req.Subject, err, http.StatusInternalServerError)
	}

	current, binding, conflict, truncated, adopt, err := s.locate(ctx, req)
	err = readBeforeWrite(err) // locate only reads the NAS
	if undecodable(err) {
		// A reply this add-on could not read: the version check says whether
		// a changed function is why (gate), before the read's own failure.
		if _, err := s.gate(ctx, applyCaller(req), current, desired); err != nil {
			return ApplyOutcome{}, http.StatusServiceUnavailable, err
		}
	}
	if errors.Is(err, errNoIdentityToDeriveFrom) && noAccountToSwitchOff(nil, desired) {
		// No binding, so no account of theirs here, and nothing to make: the
		// identity is only needed to name a new account. What the plan said.
		return noAccountToSwitchOffOutcome(req.Subject), http.StatusOK, nil
	}
	if errors.Is(err, errNoIdentityToDeriveFrom) {
		// Blocked rather than a transport-shaped failure: nothing is wrong with
		// the target, and retrying the identical call will not fix it.
		return ApplyOutcome{
			Subject: req.Subject, Effect: EffectBlocked,
			Detail:      "This subject has no account here and the call carried no identity to derive a name from.",
			Consequence: "Nothing was changed.",
		}, http.StatusUnprocessableEntity, nil
	}
	if errors.Is(err, errAmbiguousAccount) {
		// Two accounts on the binding's key: the operations' refusal, in their words.
		return ApplyOutcome{}, http.StatusConflict, lookupRefusal(err)
	}
	if err != nil {
		// What the lookup's failure was: a rate-limited TrueNAS is a 429, unreachable a 503.
		return ApplyOutcome{}, statusFor(err), err
	}
	if conflict != nil {
		// Halted, and surfacing THE SAME adoption action the unmanaged
		// inventory offers. One decision with two entry points, never a second
		// code path that fires mid-convergence.
		detail, next := conflict.words()
		return ApplyOutcome{
			Subject: req.Subject, Effect: EffectBlocked,
			Detail: detail, Consequence: "Nothing was changed. " + next,
			Username: conflict.Username, Conflict: conflict,
		}, http.StatusConflict, nil
	}

	// Verified against what was just read, immediately before the write. A
	// fingerprint checked earlier would be a statement about a moment that has
	// already passed.
	if req.Fingerprint != fingerprintSubject(current) {
		return ApplyOutcome{}, http.StatusConflict, fmt.Errorf("%w: %s", errStaleFingerprint, req.Subject)
	}

	if current == nil && truncated {
		// The same refusal `plan` makes, on the path that actually writes.
		// An absence read out of a capped list is not an absence, and the
		// fingerprint cannot tell the two apart — "not in the read" and
		// "not on the target" produce the identical digest. Without this
		// the plan blocked the create and the apply made it anyway, which
		// is a second account for somebody who already has one, past the
		// cap, still holding the home directory every share points at.
		return ApplyOutcome{
			Subject: req.Subject, Effect: EffectBlocked,
			Detail:      "The account list was longer than one read returns, so this subject's absence from it proves nothing.",
			Consequence: "Nothing was changed.",
		}, http.StatusConflict, nil
	}

	// A subject a record names applies as blocked, unless this apply is its
	// armed trial (design-version-check §12.2, §12.4).
	if out, stop, err := s.heldSubject(req.Subject, func(h Hold) bool { return admits(h, applyCaller(req)) }, current); err != nil {
		return ApplyOutcome{}, http.StatusInternalServerError, err
	} else if stop {
		return out, http.StatusUnprocessableEntity, nil
	}

	// What the read settles is answered above, as itself. Judged now, before
	// the first write: what this apply will call, against the version check
	// (gate), with current as just read.
	ctx, err = s.gate(ctx, applyCaller(req), current, desired)
	if err != nil {
		return ApplyOutcome{}, http.StatusServiceUnavailable, err
	}

	if adopt {
		// What can block the converge is asked first (the groups, as converge
		// and the plan ask it), so a blocked adoption binds nothing and its
		// "Nothing was changed." is true.
		if g := decide(current, desired, homeDecision{}).groups; g != nil {
			if _, err := s.groupIDsFor(ctx, *g); err != nil {
				err = readBeforeWrite(err) // before the binding and any NAS write
				return blockedOr(req.Subject, err, statusFor(err))
			}
		}
		// The account this subject's own create left behind (5.3d), bound only
		// now the plan is verified, so a stale plan changes nothing. A logged
		// binding like every other (mutate), and the trace that settles the
		// create in doubt: CreateInDoubt reads no create before a binding. Under
		// the subject's lock (once), so no second create of theirs races it;
		// BindIfFree holds the name against every other subject.
		// An off wish goes in with the binding, before anything is written to the account: it never
		// accuses anybody. An on wish waits until the enable has landed (rememberWishes).
		binding.WantsEnabled = desired.offWish()
		if err := s.mutate(applyCaller(req).on(binding.UID), "store.bind", func() error { return s.store.BindIfFree(binding) }); err != nil {
			logStoreFailure("binding", req.Subject, err)
			return ApplyOutcome{}, http.StatusInternalServerError, err
		}
		// Then on as the create would have gone on: the desired fields onto
		// the account, answered as a create.
		out, status, err := s.converge(ctx, req, desired, current)
		s.rememberWishes(req, desired, out, err)
		if err != nil {
			// The binding landed; what failed came after it.
			return out, status, fmt.Errorf("%s was adopted for this subject, then: %w", binding.Username, err)
		}
		return adoptionWords(out, false), status, nil
	}

	if current == nil {
		if noAccountToSwitchOff(current, desired) {
			return noAccountToSwitchOffOutcome(req.Subject), http.StatusOK, nil
		}
		out, status, err := s.createAndConverge(ctx, req, desired, binding)
		s.rememberWishes(req, desired, out, err)
		return out, status, err
	}
	// An off wish is on the binding before the lock is written: a lock left in doubt must not read
	// as an account somebody else switched off.
	s.rememberOffWish(req, desired)
	out, status, err := s.converge(ctx, req, desired, current)
	s.rememberWishes(req, desired, out, err)
	return out, status, err
}

// noAccountToSwitchOff is a subject with no account here whose wanted state is
// off. There is nothing to lock, and creating an account only to lock it would
// give a departed person's name, groups and home back to the target, or remake
// one an operator deleted on purpose. A withdraw-only instruction is sent with
// nobody reviewing it, so this is what keeps it from ever creating anything.
// Plan and apply both ask it, so the plan never promises a create the apply
// refuses. Asked after the truncation refusal: an absence read out of a capped
// list is not an absence, and "nothing to switch off" would then be a lie.
func noAccountToSwitchOff(current *Subject, desired desiredState) bool {
	return current == nil && desired.managed[FieldEnabled] && !desired.enabled
}

func noAccountToSwitchOffOutcome(subject string) ApplyOutcome {
	return ApplyOutcome{
		Subject: subject, Effect: EffectNoChange,
		Detail:      "This subject has no account here and is wanted switched off, so there is nothing to switch off.",
		Consequence: "Nothing changes. No account is made.",
	}
}

// rememberOffWish records an off wish before the lock that makes it is written: it never accuses
// anybody, and a lock left in doubt must not read as an account somebody else switched off.
func (s *server) rememberOffWish(req ApplyRequest, desired desiredState) {
	if desired.offWish() == nil {
		return
	}
	b, found, err := s.store.GetBinding(req.Subject)
	if err != nil || !found || (b.WantsEnabled != nil && !*b.WantsEnabled) {
		return
	}
	off := false
	b.WantsEnabled = &off
	if err := s.mutate(applyCaller(req).on(b.UID), "store.bind", func() error { return s.store.PutBinding(b) }); err != nil {
		logStoreFailure("binding", req.Subject, err)
	}
}

// rememberWishes keeps what this apply asked for SMB and for the account on or off on the
// subject's binding: the first so the member's first password can turn SMB on (see
// Binding.WantsSMB), the second so a standing can tell an account Syndra holds off from one
// switched off on TrueNAS (Binding.WantsEnabled).
//
// Asymmetric on purpose, so a record is never false against the account. An off wish never accuses
// anybody and is also written BEFORE the lock (rememberOffWish). An on wish is written only once an
// enable has landed: applied or no change, not blocked, and not in doubt (Unverified), because a
// blocked or doubtful enable leaves the account off and the record would then call that drift. The
// SMB wish is what the member's first password turns on later, so it is kept whenever the apply was
// not blocked. Best-effort: the apply already happened, and failing it over this record would report
// a mutation as not made. Written only when it changes, so an apply that asks what the binding already
// says adds nothing to the log.
func (s *server) rememberWishes(req ApplyRequest, desired desiredState, out ApplyOutcome, applyErr error) {
	if applyErr != nil || out.Effect == EffectBlocked {
		return
	}
	landed := (out.Effect == EffectApplied || out.Effect == EffectNoChange) && !out.Unverified
	wantSMB := desired.managed[FieldSMBEnabled]
	wantEnabled := desired.managed[FieldEnabled] && (landed || !desired.enabled)
	if !wantSMB && !wantEnabled {
		return
	}
	b, found, err := s.store.GetBinding(req.Subject)
	if err != nil || !found {
		return
	}
	changed := false
	if wantSMB && (b.WantsSMB == nil || *b.WantsSMB != desired.smbEnabled) {
		want := desired.smbEnabled
		b.WantsSMB, changed = &want, true
	}
	if wantEnabled && (b.WantsEnabled == nil || *b.WantsEnabled != desired.enabled) {
		want := desired.enabled
		b.WantsEnabled, changed = &want, true
	}
	if !changed {
		return
	}
	if err := s.mutate(applyCaller(req).on(b.UID), "store.bind", func() error { return s.store.PutBinding(b) }); err != nil {
		logStoreFailure("binding", req.Subject, err)
	}
}

// locate finds the subject's account, by binding first and derivation second.
//
// The binding is authoritative and the derivation is a recovery path. Asking
// the other way round would rename an account every time somebody's email
// changed, which is the one thing §11 forbids. The bound half is resolveLive
// (identity_resolve.go), the rule every caller asks; the derivation is locate's.
// The fourth return value says a lookup came back cut short. Each lookup here
// is one account by an exact key, filtered at the target, so that only happens
// when a target ignores the filter and sends its whole list: carried out rather
// than acted on here, because it only matters where an ABSENCE is concluded.
// The fifth says the account found is unbound and this subject's own, left by
// a create in doubt (leftByCrashedCreate), for applyOne to bind.
func (s *server) locate(ctx context.Context, req ApplyRequest) (*Subject, Binding, *BindingConflict, bool, bool, error) {
	who := applyCaller(req)
	r, bound, err := s.resolveLive(ctx, req.Subject, &who)
	if err != nil {
		return nil, Binding{}, nil, false, false, err
	}
	if bound {
		if r.Account != nil {
			// The converge diffs and writes groups by name: the apply's one group read.
			if err := s.nameGroupsOf(ctx, r.Account); err != nil {
				return nil, Binding{}, nil, false, false, err
			}
		}
		return r.Account, r.Binding, r.Conflict, r.Cut, false, nil
	}

	if strings.TrimSpace(req.Email) == "" {
		// No binding and no identity to derive a name from. The fallback exists
		// for a localpart that normalizes to nothing, not for a caller that sent
		// no localpart at all: applied here it would create `u3f2a9c11` for
		// somebody whose plan said `charlotte`, and the plan is what an operator
		// approved. Refused so the disagreement is visible instead of being a
		// name nobody chose.
		return nil, Binding{}, nil, false, false, errNoIdentityToDeriveFrom
	}

	claimed, err := s.store.BoundUsernames()
	if err != nil {
		return nil, Binding{}, nil, false, false, err
	}
	// The suffix resolves collisions with accounts THIS ADD-ON manages, and
	// nothing else. An unbound account holding the derived name is not a
	// collision to route around — it is an operator decision, because that
	// account may belong to somebody else entirely and suffixing past it would
	// leave two accounts for one person with the older one still holding the
	// home directory every share points at.
	derived := DeriveUsername(req.Email, req.Subject, func(candidate string) bool {
		owner, ok := claimed[candidate]
		return ok && owner != req.Subject
	})

	existing, cut, err := s.subjectWhere(ctx, "username", derived)
	if err != nil {
		return nil, Binding{}, nil, false, false, err
	}
	if existing != nil {
		conflict := s.unboundConflict(existing, claimed[derived])
		adopt, err := s.leftByCrashedCreate(req.Subject, derived, existing, conflict)
		if err != nil {
			return nil, Binding{}, nil, false, false, err
		}
		if !adopt {
			return nil, Binding{}, conflict, false, false, nil
		}
		// Not bound here: the apply binds it once the plan is verified.
		return existing, Binding{SubjectID: req.Subject, Username: existing.Username, UID: existing.UID, UIDKind: uidKindAccount, BoundBy: "apply"}, nil, false, true, nil
	}
	return nil, Binding{SubjectID: req.Subject, Username: derived}, nil, cut, false, nil
}

// change is what one subject needs, decided once. `plan` reads it to say what
// would happen and `converge` and `createAndConverge` read it to do it, so the
// apply can never decide differently from the plan an operator approved. What
// the two still own is wording (describePlannedChange / describeChange) and the
// target's ids, which only a write needs.
type change struct {
	// groups, when set, is the full replacement for the managed groups.
	groups *[]string
	// locked, when set, is the lock to write (true = account disabled).
	locked *bool
	// smbOff sends smb:false. smbPending is SMB wanted ON, which is never sent
	// here: TrueNAS accepts `smb: true` only in the call that sets a password
	// ("Password must be reset in order to enable SMB authentication"), and sent
	// alone it refuses the WHOLE update, so every other change in it failed with
	// it, on every pass. The member's next password carries it (password.set
	// reads Binding.WantsSMB). Turning it OFF is always allowed, and is the half
	// revocation needs.
	smbOff, smbPending bool
	// home is decideHome's answer, set by the caller once it has read the
	// target: it can fail, and the order of failures is the callers' to keep.
	home homeDecision
}

// decide is the pure half of a convergence. current is nil for an account that
// does not exist yet, in which case every managed field is a write.
func decide(current *Subject, desired desiredState, home homeDecision) change {
	c := change{home: home}
	if desired.managed[FieldGroup] && (current == nil || !sameSet(current.Groups, desired.groups)) {
		// A full replace, which is what makes this level-triggered: the same call
		// grants and revokes, and re-issuing it is a no-op.
		g := desired.groups
		c.groups = &g
	}
	if desired.managed[FieldEnabled] && (current == nil || current.Enabled != desired.enabled) {
		l := !desired.enabled
		c.locked = &l
	}
	if current != nil && desired.managed[FieldSMBEnabled] && current.SMBEnabled != desired.smbEnabled {
		if desired.smbEnabled {
			c.smbPending = true
		} else {
			c.smbOff = true
		}
	}
	return c
}

// writes is whether user.update has anything to carry.
func (c change) writes() bool {
	return c.groups != nil || c.locked != nil || c.smbOff || c.home.path != ""
}

// applyTo is the subject as this change leaves it.
func (c change) applyTo(s Subject) Subject {
	if c.groups != nil {
		s.Groups = *c.groups
	}
	if c.locked != nil {
		s.Enabled = !*c.locked
	}
	if c.smbOff {
		s.SMBEnabled = false
	}
	if c.home.path != "" {
		s.Home = c.home.path
	}
	return s
}

// applyCaller is what an apply's writes are logged under.
func applyCaller(req ApplyRequest) caller {
	return caller{operation: "apply", subject: req.Subject, actor: req.Actor, callID: req.CallID}
}

// converge brings an existing account onto the desired state.
func (s *server) converge(ctx context.Context, req ApplyRequest, desired desiredState, current *Subject) (ApplyOutcome, int, error) {
	who := applyCaller(req)
	update := map[string]any{}
	c := decide(current, desired, homeDecision{})

	if c.groups != nil {
		// Sent as record ids, which is what the read resolved names FROM. A
		// write in names against a read in ids is the asymmetry where an
		// account lands in the wrong groups and the next read calls it
		// converged.
		ids, err := s.groupIDsFor(ctx, *c.groups)
		if err != nil {
			err = readBeforeWrite(err) // converge's reads come before its first write
			return blockedOr(req.Subject, err, statusFor(err))
		}
		// Plus the built-in memberships, which current.Groups never listed:
		// the replace is of the groups Syndra manages, not of the account's.
		update["groups"] = append(ids, current.builtinGroups...)
	}
	if c.locked != nil {
		update["locked"] = *c.locked
	}
	if c.smbOff {
		update["smb"] = false
	}
	smbPending := c.smbPending
	smbWait := smbWaiting(current)

	// The home folder rides in the same update, so one write and one read-back
	// verify it. The rules (never moved, never removed, never someone else's)
	// are home.go's; what is not done is said in the outcome.
	home, err := s.decideHome(ctx, desired, current.Username, current.Home, current.UID, true)
	if err != nil {
		err = readBeforeWrite(err) // its stat only reads
		return ApplyOutcome{}, statusFor(err), err
	}
	c.home = home
	if home.path != "" {
		for k, v := range homeFields(home.path) {
			update[k] = v
		}
	}
	homeAfter := current.Home
	if home.path != "" {
		homeAfter = home.path
	}
	notes := func(base string, extra ...string) string {
		for _, e := range append([]string{home.note}, extra...) {
			if e != "" {
				base += " " + e
			}
		}
		return strings.TrimSpace(base)
	}

	where := s.homeMapOnce(ctx) // one read of where the home is, for the limit set and the limit read back
	limitNote := ""             // as the plan says it (planOne)
	if !c.writes() {
		// Nothing for user.update. The limit is its own call, and may still be
		// owed.
		quota, err := s.convergeQuota(ctx, who, where, desired, homeAfter, current.UID)
		if note := ownDatasetWords(err); note != "" {
			limitNote, err = note, nil // nothing sent: said last, as the plan says it
		}
		if errors.As(err, new(homeNotInPlace)) {
			err = nil // nothing to set, nothing changed: already as wanted, as the plan says
		}
		if err != nil {
			return ApplyOutcome{}, statusFor(err), err
		}
		if quota != "" {
			detail := quota
			if smbPending {
				detail = notes(quota, smbWait)
			} else {
				detail = notes(quota)
			}
			return ApplyOutcome{
				Subject: req.Subject, Effect: EffectApplied, Detail: detail,
				Consequence: describeHolding(*current),
				Username:    current.Username, AccountID: accountID(current.UID), Standing: desired.standingOf(current),
				Fingerprint: fingerprintSubject(current),
			}, http.StatusOK, nil
		}
	}

	if !c.writes() && smbPending {
		// Nothing to write, and something still wanted. Reported as its own
		// outcome rather than as no-change: "already in the requested state" is
		// false, and reporting it would leave an operator believing SMB is on.
		// The consequence is what the account holds, the plan's words for the
		// same outcome (the plan and the apply never disagree, design §7).
		return ApplyOutcome{
			Subject: req.Subject, Effect: EffectNoChange,
			Detail:      notes(smbWait, limitNote),
			Consequence: describeHolding(*current),
			Username:    current.Username,
			AccountID:   accountID(current.UID),
			Standing:    desired.standingOf(current),
			Fingerprint: fingerprintSubject(current),
		}, http.StatusOK, nil
	}
	if !c.writes() {
		// Re-applying an unchanged set issues no mutating call at all. Not an
		// optimisation: the drain re-drives rows, so an apply that wrote every
		// time would rewrite every account on every pass and fill the mutation
		// log with events that changed nothing.
		return ApplyOutcome{
			Subject: req.Subject, Effect: EffectNoChange,
			Detail:      notes("Already in the requested state.", limitNote),
			Consequence: describeHolding(*current),
			Username:    current.Username,
			AccountID:   accountID(current.UID),
			Standing:    desired.standingOf(current),
			Fingerprint: fingerprintSubject(current),
		}, http.StatusOK, nil
	}

	if err := s.send(ctx, who, "user.update", []any{current.ID, update}, nil); err != nil {
		return ApplyOutcome{}, statusFor(err), err
	}

	// Read back what the target now holds. This used to be
	//
	//     applied := *current                      // then overwrite the
	//     applied.Groups = desired.groups          // managed fields with the
	//     applied.Enabled = desired.enabled        // values we REQUESTED
	//
	// and fingerprint that. Which meant the dominant path — every update to an
	// account that already exists — reported intent in the shape of an
	// observation. The create path's own comment already stated the rule it
	// broke: a fingerprint computed from a state this add-on invented is a
	// fingerprint the next plan verifies against nothing.
	//
	// It is not hypothetical. `smb` is refused on an account with no password;
	// TrueNAS normalises and resolves values on write; a middleware that
	// coerces a field answers 200 and stores something else. In every one of
	// those the projection says the write landed as asked, the next plan
	// compares its fingerprint against that claim, and the check passes over a
	// difference it exists to catch.
	//
	// The same call the plan path already makes, so this is a second read per
	// applied subject rather than a new class of work.
	read, err := s.readBack(ctx, current.Username)
	if err != nil {
		// The write happened and its result is unknown. Reported as both of
		// those things: the effect is `applied`, because it was, and nothing
		// that would have to be an observation is sent. Recording it as a
		// failure would invite a retry of a mutation already performed;
		// recording it as an ordinary success would hand the next plan a
		// fingerprint nobody read.
		return ApplyOutcome{
			Subject: req.Subject, Effect: EffectApplied, Unverified: true,
			// The statement goes in the DETAIL, not only in the consequence:
			// the backend decodes `detail` and does not decode `consequence`,
			// so a sentence that lives only in the second reaches no operator
			// surface at all. The flag beside it is for the consumer that will
			// store bases; the sentence is for the person reading today.
			Detail: describeChange(update, desired.groups) +
				" The account could not be read back afterwards, so what the target now holds has not been confirmed.",
			Consequence: "The change was written to " + current.Username +
				" and the account could not be read back, so what the target now holds " +
				"has not been confirmed. The next plan reads it fresh.",
			Username: current.Username,
			// Its standing as last read: the write landed and what it left
			// could not be read back.
			AccountID: accountID(current.UID),
			Standing:  desired.standingOf(current),
		}, http.StatusOK, nil
	}

	// A closed field read back as other than asked is sent once more, and read
	// back once more (design-version-check §12.1).
	sure := s.confirm(ctx, who, "user.update", closed(update), read)
	switch {
	case sure.err != nil:
		return ApplyOutcome{}, http.StatusInternalServerError, sure.err
	case sure.account == nil:
		return notConfirmed(req.Subject, describeChange(update, desired.groups), current.Username,
			accountID(current.UID), desired.standingOf(current)), http.StatusOK, nil
	case sure.held != nil:
		return heldOutcome(req.Subject, *sure.held, sure.account), http.StatusUnprocessableEntity, nil
	}
	applied := sure.account

	quota, err := s.convergeQuota(ctx, who, where, desired, homeAfter, current.UID)
	if err != nil {
		// The account update landed; the limit did not. Said, not swallowed:
		// the next pass sets it.
		quota = limitNotSet(err)
	}
	detail := describeChange(update, desired.groups)
	if home.path != "" {
		detail = notes(detail, "Home folder created at "+home.path+".", quota)
	} else {
		detail = notes(detail, quota)
	}
	if smbPending {
		// The rest landed; SMB did not, and saying only what landed would read
		// as fully converged.
		detail += " " + smbWait
	}
	if sure.second {
		detail += " " + tookSecond
	}
	return ApplyOutcome{
		Subject: req.Subject, Effect: EffectApplied,
		Detail:      detail,
		Consequence: describeHolding(*applied),
		Username:    applied.Username,
		AccountID:   accountID(applied.UID),
		Standing:    desired.standingOf(applied),
		Fingerprint: fingerprintSubject(applied),
		Observed:    s.observedFields(ctx, where, desired, applied),
	}, http.StatusOK, nil
}

// createAndConverge makes the account as part of the convergence.
func (s *server) createAndConverge(ctx context.Context, req ApplyRequest, desired desiredState, binding Binding) (ApplyOutcome, int, error) {
	who := applyCaller(req)
	if !ValidUsername(binding.Username) {
		return ApplyOutcome{}, http.StatusUnprocessableEntity,
			fmt.Errorf("derived name %q is not valid on this target", binding.Username)
	}
	binding.WantsEnabled = desired.wishEnabled() // written with the binding: no second write
	want := decide(nil, desired, homeDecision{})
	var groupIDs []apiID
	if want.groups != nil {
		ids, err := s.groupIDsFor(ctx, *want.groups)
		if err != nil {
			err = readBeforeWrite(err) // before group.create, the create's first write
			return blockedOr(req.Subject, err, statusFor(err))
		}
		groupIDs = ids
	}
	create := map[string]any{
		"username": binding.Username,
		// `full_name` is required by the middleware and is display only. The
		// subject id rather than a name from the directory: this add-on is not
		// a copy of the identity provider, and a stale display name here would
		// be one more thing that disagrees with Zitadel.
		"full_name": binding.Username,
		// SMB only, never a login. Left unset, TrueNAS gives the account zsh,
		// and one SSH key added later is a working shell on the NAS. The path
		// is a key of `user.shell_choices` on 25.10, and the one every account
		// the makerspace made by hand already uses.
		"shell": "/usr/sbin/nologin",
		// A credential decision is REQUIRED at creation: TrueNAS refuses
		// `user.create` with neither `password` nor `password_disabled`
		// (`user_create.password: Password is required`). Syndra has no
		// password here and must not invent one — the member sets their own
		// through `password.set`, and a random one minted here would be a
		// credential that exists, is returned in the create response, and
		// nobody asked for.
		"password_disabled": true,
		// And SMB is NOT requested here even when it is wanted, because
		// TrueNAS refuses the pair outright: `Password authentication may not
		// be disabled for SMB users.` It is turned on by the same call that
		// sets the first password, which is the only ordering TrueNAS accepts
		// — a later `user.update({smb: true})` is refused with `Password must
		// be reset in order to enable SMB authentication`.
		"smb":    false,
		"locked": want.locked != nil && *want.locked,
	}
	if want.groups != nil {
		create["groups"] = groupIDs
	}

	// One number, from this add-on's own range, for the account and its
	// personal group (identity.go). The group is made first so the account
	// can be created in it; if the account is refused, the group goes too.
	id, err := s.nextIdentity(ctx)
	if err != nil {
		err = readBeforeWrite(err) // its reads come before group.create
		return ApplyOutcome{}, statusFor(err), err
	}
	var groupID apiID
	adopted := false
	// createMayHaveLanded: group.create was sent and got no usable answer (a
	// timeout, a dropped socket, a reply it could not read), so the very group
	// adopted below may be this attempt's write. A refusal, a rate limit or
	// nothing sent at all means this attempt wrote nothing.
	createMayHaveLanded := false
	if err := s.send(ctx, who, "group.create", []any{map[string]any{
		"name": binding.Username, "gid": id, "smb": false,
	}}, &groupID); err != nil {
		createMayHaveLanded = (errors.Is(err, ErrTargetUnreachable) && !errors.Is(err, ErrNotSent)) || errors.Is(err, errAnswerUnusable)
		// An empty group of that name inside this add-on's own range is one an
		// earlier attempt left, and ours to take; anything else is somebody's,
		// and the refusal stands. Its number becomes the account's too, so the
		// pair stays one number (identity.go).
		orphan, gid, ok := s.emptyGroupNamed(ctx, binding.Username)
		if !ok {
			return ApplyOutcome{}, statusFor(err), fmt.Errorf("make %s's personal group: %w", binding.Username, err)
		}
		groupID, id, adopted = orphan, gid, true
	}
	create["uid"] = id
	// From here every write names the account it is for, by the uid asked
	// for, so a crash between user.create and its record leaves an intent the
	// next apply can match to exactly this account (CreateInDoubt, 5.3d).
	who = who.on(id)
	create["group"] = groupID
	create["group_create"] = false
	// failed answers a failure before the account exists. A group made here
	// was a write, so it is undone and the failure is acted's. An adopted
	// group is never deleted (it may predate this attempt). Its failure keeps
	// its own status (a 429 stays a 429) unless this attempt's own create got
	// no answer: then the adopted group may be this attempt's write, and the
	// failure is acted's.
	failed := func(err error) (ApplyOutcome, int, error) {
		if adopted {
			if createMayHaveLanded {
				return acted(err)
			}
			return ApplyOutcome{}, statusFor(err), err
		}
		s.undoGroup(ctx, who, binding.Username, groupID)
		return acted(err)
	}

	// The home, when one role gives one and its folder is free. Decided before
	// the account exists, so a folder that is there at all is someone else's.
	home, err := s.decideHome(ctx, desired, binding.Username, "", -1, true)
	if err != nil {
		// Its stat only reads, so the rest of the change was not sent: failed
		// says so as nothing sent before any write, as acted's after one.
		return failed(readBeforeWrite(err))
	}
	if home.path != "" {
		for k, v := range homeFields(home.path) {
			create[k] = v
		}
	}

	var answer userCreated
	if err := s.send(ctx, who, "user.create", []any{create}, &answer); err != nil {
		return failed(err)
	}
	// `user.create` answers with the RECORD key, not the unix uid, and the
	// binding recognises an account by its uid across a rename. Read back
	// rather than assumed: a fingerprint computed from a state this add-on
	// invented is a fingerprint the next plan verifies against nothing.
	created, readErr := s.readBack(ctx, binding.Username)
	// The account exists whether or not it could be read back, so the binding
	// is recorded either way: left out, the next apply finds the name unbound
	// and halts as a conflict over an account this add-on made. The uid is the
	// one it asked for, which is what the account was created with.
	uid := id
	if readErr == nil {
		uid = created.UID
	}
	binding.SubjectID, binding.UID, binding.UIDKind, binding.BoundBy = req.Subject, uid, uidKindAccount, "apply"
	if err := s.mutate(who.on(uid), "store.bind", func() error { return s.store.BindIfFree(binding) }); err != nil {
		// The account exists and the record of whose it is did not land. Not a
		// silent success: the next apply would derive the same name, find it
		// unbound, and halt as a binding conflict — which is recoverable but
		// needs an operator, so it is reported now rather than discovered then.
		logStoreFailure("binding", req.Subject, err)
		if errors.Is(err, errStoreUnreadable) {
			// Another binding could not be read, so whether the name is free could not be told:
			// STORE_UNREADABLE, as every route answers it; the create is in the mutation log.
			return ApplyOutcome{}, http.StatusInternalServerError, err
		}
		return ApplyOutcome{}, http.StatusInternalServerError,
			fmt.Errorf("account %s was created and its binding could not be recorded: %v", binding.Username, err)
	}
	if readErr != nil {
		return acted(fmt.Errorf("account %s was created and could not be read back: %w", binding.Username, readErr))
	}
	// Once the binding is recorded, so a resend that fails leaves the account
	// bound (design-version-check §12.1).
	sure := s.confirm(ctx, who, "user.create", closed(create), created)
	switch {
	case sure.err != nil:
		return ApplyOutcome{}, http.StatusInternalServerError, sure.err
	case sure.account == nil:
		return notConfirmed(req.Subject, fmt.Sprintf("Created %s.", binding.Username), binding.Username,
			accountID(created.UID), desired.standingOf(created)), http.StatusOK, nil
	case sure.held != nil:
		return heldOutcome(req.Subject, *sure.held, sure.account), http.StatusUnprocessableEntity, nil
	}
	created = sure.account

	detail := fmt.Sprintf("Created %s.", binding.Username)
	if home.path != "" {
		detail += " Home folder created at " + home.path + "."
	}
	where := s.homeMapOnce(ctx) // one read of where the home is, for the limit set and the limit read back
	if quota, err := s.convergeQuota(ctx, who, where, desired, home.path, created.UID); err != nil {
		detail += " " + limitNotSet(err)
	} else if quota != "" {
		detail += " " + quota
	}
	if home.note != "" {
		detail += " " + home.note
	}
	if sure.second {
		detail += " " + tookSecond
	}

	return ApplyOutcome{
		Subject: req.Subject, Effect: EffectApplied,
		Detail:      detail,
		Consequence: describeHolding(*created),
		Username:    binding.Username,
		AccountID:   accountID(created.UID),
		Standing:    desired.standingOf(created),
		Fingerprint: fingerprintSubject(created),
		Observed:    s.observedFields(ctx, where, desired, created),
	}, http.StatusOK, nil
}

// readBack reads one account as the target now holds it.
func (s *server) readBack(ctx context.Context, username string) (*Subject, error) {
	found, _, err := s.subjectWhere(ctx, "username", username)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, fmt.Errorf("%w: %s is not on the target after being created", ErrTargetRefused, username)
	}
	return found, nil
}

// subjectWhere is accountWhere with the account's groups named (nameGroups), for the apply, which
// converges them: the one group read a lookup pays for, and only when it found an account.
func (s *server) subjectWhere(ctx context.Context, field string, value any) (*Subject, bool, error) {
	found, cut, err := s.accountWhere(ctx, field, value)
	if err != nil || found == nil {
		return found, cut, err
	}
	if err := s.nameGroupsOf(ctx, found); err != nil {
		return nil, cut, err
	}
	return found, cut, nil
}

// nameGroupsOf names one account's groups from a read of the group table.
func (s *server) nameGroupsOf(ctx context.Context, account *Subject) error {
	names, _, builtin, err := s.groupIndex(ctx)
	if err != nil {
		return err
	}
	account.nameGroups(names, builtin)
	return nil
}

// groupMembers is a group with its members, as emptyGroupNamed selects it.
type groupMembers struct {
	nasGroup
	Users []apiID `json:"users"`
}

// emptyGroupNamed finds a group by name that nobody belongs to, primary or
// secondary, and is not one of the machine's own, and whose gid is inside this
// add-on's id range: outside it the group was made by somebody else, and an
// account created in it would own whatever files carry that gid. It returns the
// gid, which the account takes as its uid.
//
// `users` is not in the recorded read (scripts/lib/record-truenas.py selects
// four fields), so the shape guard exempts it (unrecorded); the baseline
// capture and the strict decode hold it.
func (s *server) emptyGroupNamed(ctx context.Context, name string) (apiID, int64, bool) {
	var groups []groupMembers
	if err := s.nas.call(ctx, "group.query", []any{
		[]any{[]any{"group", "=", name}},
		map[string]any{"select": []string{"id", "gid", "group", "builtin", "users"}, "limit": 1},
	}, &groups); err != nil || len(groups) != 1 {
		return apiID{}, 0, false
	}
	g := groups[0]
	floor, ceiling := s.idRange()
	return g.ID, g.GID, !g.Builtin && len(g.Users) == 0 && g.ID.known() && g.GID >= floor && g.GID <= ceiling
}

// caller is the call a write belongs to: what its log records say beside the
// write itself. Never a parameter's value: there is no field for one, which is
// what keeps a password out of the log. accountID is the account the write
// is for (Record.AccountID): set by a create from its uid on, and by every
// binding write, so the log can tell a create in doubt from an account bound,
// released or created since (CreateInDoubt).
type caller struct{ operation, subject, actor, callID, accountID string }

// on is c naming the account uid its writes are for; a zero uid (a legacy
// binding that kept none) names none.
func (c caller) on(uid int64) caller {
	if uid != 0 {
		c.accountID = accountID(uid)
	}
	return c
}

// errNotLogged is a write refused because its intent could not be made
// durable: nothing was sent. Answered 500 (APPLY_FAILED, OPERATION_FAILED,
// SETTING_NOT_SAVED), never TARGET_UNREACHABLE: the NAS was reachable, the
// add-on's own disk failed, and that needs a person.
var errNotLogged = errors.New("the add-on could not write the change to its mutation log, so it did not send it")

// notLoggedDetail is what a person reads when errNotLogged refuses a write.
const notLoggedDetail = "The add-on could not write this change to its mutation log on disk, so it did not send it. " +
	"Check the add-on's log volume (space, permissions, the disk itself), then try again."

// mutate is the one way this add-on changes anything, on the NAS or in its
// own store: write-ahead, as a database journals (5.3b, design §8). The
// intent is appended and fsynced, then do runs, then its result is appended.
// The rule: every NAS write and every change to a binding or a setting is its
// own mutate, logged under the call that caused it, whatever that call is (an
// apply's create binds, a purge unbinds, each beside its NAS write); a store
// write that would change nothing is not made, so it is not logged
// (TestEveryNASWriteGoesThroughTheSeam, TestEveryBindingChangeIsInTheLog).
// An intent that did not land is a write that does not happen: do is never
// called and the answer is errNotLogged. A result that does not land leaves
// the intent open, settled unknown at the next start (Recover); the reply still
// says what happened, because the write did.
func (s *server) mutate(c caller, write string, do func() error) error {
	if strings.TrimSpace(c.actor) == "" {
		// Unstated, not invented. The call arrived authenticated as the backend
		// and named nobody, and recording the subject as their own actor
		// makes every record answer "who" with "whom".
		c.actor = "syndra"
	}
	r := Record{Operation: c.operation, Subject: c.subject, Actor: c.actor, CallID: c.callID, Write: write, AccountID: c.accountID}
	intent := r
	intent.Outcome = outcomeIntent
	logged, err := s.log.Append(intent)
	if err != nil {
		logStoreFailure("mutation log intent", c.callID, err)
		return errNotLogged
	}
	// Every write, whatever became of it, makes every copy a read of the past:
	// the next read of anything reads the NAS (fresh.go). After the write, and
	// a read that began before it is never kept (the fresher's generation).
	defer s.fresh.forget()
	err = do()
	r.Intent, r.Outcome = logged.Seq, resultOf(write, err)
	if _, logErr := s.log.Append(r); logErr != nil {
		logStoreFailure("mutation log result", c.callID, logErr)
	}
	return err
}

// send is one NAS write through mutate: the method the intent names is the
// method sent, one variable for both.
func (s *server) send(ctx context.Context, c caller, method string, params, out any) error {
	if err := unjudged(ctx, method); err != nil {
		return err // before its intent: nothing was sent
	}
	return s.mutate(c, method, func() error {
		// A function a record stops lets only the armed trial through (held.go).
		if err := s.admit(c, method); err != nil {
			return err
		}
		return s.nas.sendWrite(ctx, method, params, out)
	})
}

// resultOf is what a result record says became of a write.
func resultOf(write string, err error) string {
	switch {
	case err == nil:
		return outcomeSucceeded
	case errors.Is(err, ErrNotSent):
		return outcomeNotSent
	case errors.Is(err, ErrTargetRefused), errors.Is(err, ErrRateLimited), strings.HasPrefix(write, "store."):
		// The target answered no, or a store transaction did not commit.
		return outcomeFailed
	default:
		return outcomeUnknown
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x := append([]string(nil), a...)
	y := append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// describeChange says what changed, in the names an operator reads.
//
// The names come alongside rather than out of the update, because the update
// carries the ids the target takes and "groups set to 45, 46" is not something
// anybody can check.
func describeChange(update map[string]any, groupNames []string) string {
	var parts []string
	if _, ok := update["groups"]; ok {
		if len(groupNames) == 0 {
			parts = append(parts, "removed from every managed group")
		} else {
			parts = append(parts, "groups set to "+strings.Join(groupNames, ", "))
		}
	}
	if locked, ok := update["locked"].(bool); ok {
		if locked {
			parts = append(parts, "account disabled")
		} else {
			parts = append(parts, "account enabled")
		}
	}
	if smb, ok := update["smb"].(bool); ok {
		if smb {
			parts = append(parts, "SMB enabled")
		} else {
			parts = append(parts, "SMB disabled")
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ") + "."
}

// describeHolding is what the subject is left with — the part a count never
// tells you, and what `BulkOutcome.Consequence` is for.
func describeHolding(s Subject) string {
	switch {
	case !s.Enabled:
		return "The account is disabled and reaches nothing until it is enabled again."
	case len(s.Groups) == 0:
		return "The account is enabled and in no managed group, so it reaches nothing."
	default:
		return "Reaches " + strings.Join(s.Groups, ", ") + "."
	}
}

// acted answers a failure after this apply had already written to the target
// (here, the personal group). The one rule: after the first write, every
// failure is "may have acted", a 5xx APPLY_FAILED a person looks at, never an
// answer Syndra reads as not reached and re-queues by itself. So a later
// call's "nothing was sent" is dropped (never TARGET_UNREACHABLE, never
// TARGET_VERSION_UNSUPPORTED for a read after the write), and a 429
// from a rate-limited NAS becomes 503. The text is kept, except for a call
// that never reached TrueNAS (one plain line, the cause in the log) and after
// a log that could not be written: "it did not send it" would read as "nothing
// happened", and the earlier write did happen.
func acted(err error) (ApplyOutcome, int, error) {
	var held *versionHeld
	status := statusFor(err)
	if status == http.StatusTooManyRequests {
		status = http.StatusServiceUnavailable
	}
	switch {
	case errors.Is(err, errNotLogged):
		return ApplyOutcome{}, http.StatusInternalServerError,
			errors.New("part of this change was already sent to the NAS, then the add-on could not write the rest to its mutation log, so the rest was not sent; check the add-on's log volume, then try again")
	case errors.As(err, &held):
		log.Printf("[NAS] not sent after a write: %v", err)
		cause, step := held.words("the rest of this change was not sent")
		err = errors.New(cause + " " + step)
	case busyNotSent(err):
		log.Printf("[NAS] not sent after a write: %v", err)
		err = errors.New("TrueNAS was busy, so the rest of this change was not sent. The next try sends it.")
	case errors.Is(err, errStoreUnreadable):
		// The add-on's own records, never the NAS: applyNow answers it
		// STORE_UNREADABLE, a 500 Syndra reads as possibly acted. The cause is
		// logged and dropped with its "nothing was sent", so the trial is spent.
		log.Printf("[STORE] records unreadable after a write: %v", err)
		return ApplyOutcome{}, http.StatusInternalServerError, errStoreUnreadable
	case notReached(err):
		log.Printf("[NAS] not sent after a write: %v", err)
		err = errors.New("TrueNAS could not be reached, so the rest of this change was not sent.")
	case errors.Is(err, ErrNotSent), errors.As(err, new(*unexpectedReply)):
		err = errors.New(err.Error())
	}
	return ApplyOutcome{}, status, err
}

// notReached is a later call that never went out because TrueNAS could not be
// had: not a held function (versionHeld), not a busy NAS (ErrBusy, a check
// not answered yet among them: notReady) and not the add-on's own records
// failing to read (errStoreUnreadable), which send nothing for other reasons.
func notReached(err error) bool {
	return errors.Is(err, ErrNotSent) && !errors.Is(err, ErrBusy) && !errors.As(err, new(*versionHeld)) &&
		!errors.Is(err, errStoreUnreadable)
}

// busyNotSent is a call a busy NAS kept from going out. A busy NAS that left
// a sent call unanswered (ErrBusy alone) may have acted on it.
func busyNotSent(err error) bool {
	return errors.Is(err, ErrNotSent) && errors.Is(err, ErrBusy)
}

// limitUnread is a home folder limit whose current value could not be read
// (convergeQuota), so it was not sent. The text is the read's own.
type limitUnread struct{ error }

func (e limitUnread) Unwrap() error { return e.error }

// limitNotSet is what an applied outcome says of a home folder limit that
// failed after the account's write, the first that matches. The cause, with
// any error code, is logged.
func limitNotSet(err error) string {
	if note := ownDatasetWords(err); note != "" {
		return note // a decision, not a failure: nothing to log
	}
	const made = " The account change above was made."
	if errors.As(err, new(homeNotInPlace)) { // a decision too (owner, 29 Dec 2026)
		return "Home folder limit not set: this home folder is outside the places Syndra manages, so Syndra leaves its limit alone." + made + " Nothing for you to do."
	}
	log.Printf("[NAS] home folder limit not set: %v", err)
	var held *versionHeld
	switch {
	case errors.As(err, &held):
		cause, step := held.words("the limit was not sent")
		then := "; the next apply after that sets the limit."
		if len(held.stopped) > 0 { // Try again is an apply too, but maybe another account's
			then = "; once that works, the next apply sets the limit."
		}
		return "Home folder limit not set: " + cause + made + " " + strings.TrimSuffix(step, ".") + then
	case busyNotSent(err):
		return "Home folder limit not set: TrueNAS was busy, so the limit was not sent." + made + " The next apply sets the limit."
	case errors.Is(err, errStoreUnreadable):
		return "Home folder limit not set: the add-on's own records could not be read, so the limit was not sent." + made + " Ask whoever runs Syndra's server to check the add-on's disk, then apply again."
	case notReached(err):
		return "Home folder limit not set: TrueNAS could not be reached, so the limit was not sent." + made + " The next apply sets the limit."
	case errors.As(err, new(homeWhereUnread)):
		return "Home folder limit not set: the home folder location could not be read from TrueNAS, so the limit was not sent." + made + " The next apply tries again."
	case errors.As(err, new(limitUnread)):
		return "Home folder limit not set: its current value could not be read from TrueNAS, so the limit was not sent." + made + " The next apply tries again."
	case errors.Is(err, errNotLogged):
		return "Home folder limit not set: the add-on could not write it to its mutation log, so it was not sent." + made + " Check the add-on's log volume, then apply again."
	case errors.Is(err, ErrRateLimited):
		// A rate-limit answer opens the breaker for breakerCooldown: every call is refused until then.
		return "Home folder limit not set: TrueNAS turned it away because it was asked too often." + made + " Apply again in " + wholeMinutes(breakerCooldown) + "."
	case errors.Is(err, ErrTargetRefused):
		return "Home folder limit not set: TrueNAS refused it." + made + " Check the home folders' dataset on TrueNAS, then apply again."
	default:
		// Sent, and no answer it could read: dropped, answered late, or unreadable.
		return "Home folder limit may not be set: it was sent and no answer this add-on could read came back, so whether TrueNAS set it is not known." + made + " The next apply reads the limit and sets it if it is still not set."
	}
}

// limitNotChecked is what a plan says of a home folder limit it could not
// read (quotaOwed), so never "Already in the requested state." about it
// (owner, 29 Dec 2026); "" for a limit read, or one Syndra does not set.
func limitNotChecked(err error) string {
	switch {
	case err == nil || errors.As(err, new(homeNotInPlace)) || errors.As(err, new(homeOwnDataset)):
		return ""
	case errors.As(err, new(homeWhereUnread)):
		return "Home folder limit not checked: the home folder location could not be read from TrueNAS. The next apply tries again."
	}
	return "Home folder limit not checked: its current value could not be read from TrueNAS. The next apply tries again."
}

// wholeMinutes says d in whole minutes, rounded up: "1 minute", "11 minutes".
func wholeMinutes(d time.Duration) string {
	n := int((d + time.Minute - 1) / time.Minute)
	if n == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", n)
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, errTornRead):
		// TrueNAS changed mid-read (keyRows): nothing was judged or sent, and a retry reads it whole.
		return http.StatusServiceUnavailable
	case errors.Is(err, ErrTargetUnreachable):
		return http.StatusServiceUnavailable
	case errors.Is(err, ErrRateLimited):
		return http.StatusTooManyRequests
	default:
		return http.StatusBadGateway
	}
}

// userCreated is user.create's answer: the new account's record, not a bare
// id (truenas_observed.json, "user.create returns"). Only its key is decoded,
// strictly, which proves the answer is a record this add-on understands; the
// account itself is read back by name.
type userCreated struct {
	ID apiID `json:"id"`
}
