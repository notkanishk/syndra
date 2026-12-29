package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Local state (design §9). A backstop, never a queue.
//
// There is deliberately no command queue here. Two durable queues would
// disagree about what is still pending, and Syndra's is the one that knows why
// an operation exists. What this holds is a result cache that makes a replayed
// call safe, and a mirror that lets a read answer while the target is down.

var (
	bucketIdempotency = []byte("idempotency")
	bucketSnapshot    = []byte("snapshot")
	bucketBindings    = []byte("bindings")
	// bucketIDs holds the high-water mark of the uids/gids handed out.
	bucketIDs = []byte("ids")
	// bucketSettings holds the system-wide choices an operator makes through
	// Syndra, such as where home folders go (settings.go).
	bucketSettings = []byte("settings")
	// bucketHolds holds the functions seen misbehaving in use (Hold).
	bucketHolds = []byte("holds")
)

// idempotencyTTL is the actual replay window, and saying so is the point.
//
// §16 declines a separate nonce store on the grounds that the operation id
// already prevents replay, and that argument only holds if the deduplication is
// universal and outlives any plausible retry. Two things bound the risk beyond
// this number: an entitlement apply is level-triggered, so re-applying it is a
// no-op by construction, and in signed mode the signature timestamp rejects a
// stale request outright. So the retention is sized to comfortably exceed any
// outage rather than tuned to a threat.
const idempotencyTTL = 30 * 24 * time.Hour

// Store is the add-on's local durable state.
type Store struct {
	db  *bolt.DB
	now func() time.Time
}

func OpenStore(path string) (*Store, error) {
	// 0600: the snapshot names every account on the target.
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: 5 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	err = db.Update(func(tx *bolt.Tx) error {
		for _, b := range [][]byte{bucketIdempotency, bucketSnapshot, bucketBindings, bucketIDs, bucketSettings, bucketStats, bucketHolds} {
			if _, err := tx.CreateBucketIfNotExists(b); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialise store: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// idempotencyEntry is one recorded result.
//
// Kind is what the result IS. One namespace covers every endpoint, so a call id
// reused anywhere is caught — but a cached `/apply` outcome decoded as an
// operation result is a zero-valued success, so the kind is compared before the
// bytes are handed back. Same id, different endpoint, is a refusal rather than
// either a silent re-run or a fabricated 200.
//
// Digest is the request identity (calls.go) the reply answered. Written beside
// the fields contract 1 wrote and never instead of them, so a contract-1 binary
// rolled back onto this file reads every entry as it always did (it ignores
// the digest); an entry contract 1 wrote has none and matches any identity.
type idempotencyEntry struct {
	StoredAt time.Time       `json:"stored_at"`
	Kind     string          `json:"kind"`
	Digest   string          `json:"digest,omitempty"`
	Result   json.RawMessage `json:"result"`
}

// errKindMismatch is a call id replayed at an endpoint it was not minted for.
var errKindMismatch = errors.New("this call id was already used for a different operation")

// Remember records the outcome of a mutating call against its operation id.
//
// Every mutating call, not a chosen few. §16 declines a nonce store because the
// operation id already prevents replay, and that argument is only true if
// nothing is exempt from this.
func (s *Store) Remember(callID, kind, digest string, result any) error {
	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode idempotent result: %w", err)
	}
	entry, err := json.Marshal(idempotencyEntry{StoredAt: s.now().UTC(), Kind: kind, Digest: digest, Result: encoded})
	if err != nil {
		return fmt.Errorf("encode idempotency entry: %w", err)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketIdempotency).Put([]byte(callID), entry)
	})
}

// Recall returns a previously recorded entry for this call id, kind and
// identity digest, or found=false.
//
// An expired entry is reported as absent rather than deleted here: a read path
// that writes turns a replay storm into a write storm, and the sweep below is
// where removal belongs.
func (s *Store) Recall(callID, kind, digest string) (recorded idempotencyEntry, found bool, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		raw := tx.Bucket(bucketIdempotency).Get([]byte(callID))
		if raw == nil {
			return nil
		}
		var entry idempotencyEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			// Unreadable is not "never happened". Reporting absent here would
			// re-run a mutation; reporting an error makes the caller decide,
			// and the caller's safe answer is to refuse.
			return fmt.Errorf("stored result for %s is unreadable: %w", callID, err)
		}
		if s.now().Sub(entry.StoredAt) > idempotencyTTL {
			return nil
		}
		// An entry stored before kinds existed carries none. Treated as
		// matching, because the alternative is refusing every replay across one
		// upgrade — and the shapes it could confuse are the ones this add-on
		// has only ever written one of per id.
		if entry.Kind != "" && entry.Kind != kind {
			return fmt.Errorf("%w: %s", errKindMismatch, callID)
		}
		// The same rule one level down: an entry contract 1 recorded carries
		// no digest and matches, so an in-doubt row re-driven across the
		// upgrade replays instead of being refused (design §5 rule 5).
		if entry.Digest != "" && entry.Digest != digest {
			return fmt.Errorf("%w: %s", errIdentityMismatch, callID)
		}
		recorded, found = entry, true
		return nil
	})
	return recorded, found, err
}

// Recorded is the entry recorded under callID whatever its kind or identity,
// for GET /calls (which names a call by its id alone); found is false when
// there is none or it is past the retention window.
func (s *Store) Recorded(callID string) (recorded idempotencyEntry, found bool, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		raw := tx.Bucket(bucketIdempotency).Get([]byte(callID))
		if raw == nil {
			return nil
		}
		var entry idempotencyEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			return fmt.Errorf("stored result for %s is unreadable: %w", callID, err)
		}
		if s.now().Sub(entry.StoredAt) > idempotencyTTL {
			return nil
		}
		recorded, found = entry, true
		return nil
	})
	return recorded, found, err
}

// SweepIdempotency removes entries past the retention window.
func (s *Store) SweepIdempotency() (int, error) {
	var removed int
	err := s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketIdempotency)
		var stale [][]byte
		if err := b.ForEach(func(k, v []byte) error {
			var entry idempotencyEntry
			if err := json.Unmarshal(v, &entry); err != nil {
				// Unreadable AND old enough to be past any window is rubbish;
				// unreadable and recent is left alone, because Recall refuses
				// on it and a refusal is safer than a silent re-run.
				return nil
			}
			if s.now().Sub(entry.StoredAt) > idempotencyTTL {
				stale = append(stale, append([]byte(nil), k...))
			}
			return nil
		}); err != nil {
			return err
		}
		for _, k := range stale {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		removed = len(stale)
		return nil
	})
	return removed, err
}

// Snapshot is the last good mirror of the target's state.
//
// `TakenAt` is not decoration. The backend's drift sweep consumes only reads
// marked CURRENT, and a stale mirror served as current would make every outage
// manufacture findings: the sweep would compare current desired state against
// an ageing mirror and report every intervening change as out-of-band. So the
// age travels with the data and the reader decides.
type Snapshot struct {
	TakenAt  time.Time `json:"taken_at"`
	Subjects []Subject `json:"subjects"`
	// Truncated says the read hit its cap and is incomplete. A capped read is
	// current and NOT usable for concluding an absence, which is what half the
	// drift diff does.
	Truncated bool `json:"truncated"`
	// The group table the read named groups from, so a plan checks desired
	// groups against the same vocabulary (groupIDs). Not kept in the mirror:
	// nil on a stored snapshot.
	groupsByName  map[string]apiID
	builtinGroups map[string]bool
}

// Subject is one account on the target, as the drift sweep sees it.
//
// There is no hash field, and there is no place to put one. `user.query`
// returns `unixhash` and `smbhash`, and an NT hash is a pass-the-hash
// credential — so the query passes an explicit `select` and this type has
// nowhere for one to land even if that select were edited.
type Subject struct {
	// ID is the middleware's record key, which is what a write takes as its
	// first argument. Distinct from UID, which is the unix identity a binding
	// recognises an account by across a rename.
	ID       apiID    `json:"id"`
	Username string   `json:"username"`
	UID      int64    `json:"uid"`
	Groups   []string `json:"groups"`
	// Home is where the account's home folder is, empty when it has none.
	Home       string `json:"home,omitempty"`
	Enabled    bool   `json:"enabled"`
	SMBEnabled bool   `json:"smb_enabled"`
	// PasswordSet is whether the account has a usable credential.
	//
	// Not an entitlement and never mapped to one: it is a fact about the target
	// that decides whether an entitlement can be applied at all. TrueNAS
	// refuses `smb: true` on an account whose password authentication is
	// disabled, so a convergence that ignored this would fail on every pass
	// against every account created before its member set a password.
	PasswordSet bool `json:"password_set"`
	// Self marks the add-on's own service account on the target.
	//
	// Carried to the backend so an operator surface can label it rather than
	// offering it: it is a real account, it is genuinely unmanaged, and it is
	// the one account whose deletion removes Syndra's access to the target
	// altogether. The add-on refuses to adopt or purge it whatever any caller
	// asks, so this exists to explain the refusal before somebody meets it.
	Self bool `json:"self,omitempty"`

	// builtinGroups are the account's built-in memberships, as record ids.
	// Not on the wire: no mapping can explain them, so the backend never sees
	// them. Kept so a convergence's full replace writes them back unchanged.
	builtinGroups []apiID
	// groupIDs is every group the account is in, by record id, as the user table says it (raw,
	// unnamed): what an account read without the group table (readAccountsWhere) knows of its
	// groups. Not on the wire, not stored.
	groupIDs []apiID
	// admin is the account able to administer the NAS (nasUser.administers), said only on
	// storage.status (StorageStatus.Administers). Not on the wire otherwise, not stored.
	admin bool
	// wantsSMB is SMB wanted on: the binding's Binding.WantsSMB (subjects,
	// storage.status) or the request's own wish (plan, apply), so every
	// standing sees the wait for a new password. Not on the wire, not stored.
	wantsSMB bool
	// unbound is an account no Syndra subject is bound to: Syndra never asked for any of its state.
	// Not on the wire, not stored; the zero value is a bound account, so a caller that does not set it
	// makes no claim about who switched an account off.
	unbound bool
	// wantsEnabled is the binding's Binding.WantsEnabled, or the request's own wish (plan, apply).
	wantsEnabled *bool
}

// applyWish puts a binding's wish on s; nil wishes (not read) leaves s as read.
func (s *Subject) applyWish(wishes map[int64]Wish) {
	if wishes == nil {
		return
	}
	w, bound := wishes[s.UID]
	s.wantsSMB, s.unbound, s.wantsEnabled = w.SMB, !bound, w.Enabled
}

// needsNewPassword is an account that has had a password and is kept off SMB
// until it gets a new one: access was taken away, which rotated the
// password, and has since been given back, and TrueNAS turns SMB on only in
// the call that sets a password. The one fact every standing reads
// (standingOf), and storage.status's usable and needs_new_password with it.
func (s *Subject) needsNewPassword() bool { return s.PasswordSet && !s.SMBEnabled && s.wantsSMB }

var snapshotKey = []byte("latest")

func (s *Store) PutSnapshot(snap Snapshot) error {
	encoded, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("encode snapshot: %w", err)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketSnapshot).Put(snapshotKey, encoded)
	})
}

// GetSnapshot returns the mirror and whether there is one.
func (s *Store) GetSnapshot() (Snapshot, bool, error) {
	var snap Snapshot
	var found bool
	err := s.db.View(func(tx *bolt.Tx) error {
		raw := tx.Bucket(bucketSnapshot).Get(snapshotKey)
		if raw == nil {
			return nil
		}
		if err := json.Unmarshal(raw, &snap); err != nil {
			return fmt.Errorf("stored snapshot is unreadable: %w", err)
		}
		found = true
		return nil
	})
	return snap, found, err
}

// Binding is which account on the target belongs to which subject.
//
// Recorded at creation and authoritative thereafter. Derivation is a RECOVERY
// path, not the answer: renaming a TrueNAS account disturbs its home directory,
// its ACL entries and its SMB identity, so a later email change must not rename
// an existing account — and re-deriving from the new email would name an
// account that does not exist while the real one sat there unbound.
//
// The uid is recorded beside the name because the name can change out of band. What the
// uid is worth depends on its range (boundAccount): a number this add-on hands out is never handed
// out twice, so a username that moved under it is a RENAME and is followed, and reporting it as a
// missing account would create a replacement while the original kept the home data. A number
// outside the range (an adopted account's, from 3000) can be handed to a new account after a delete,
// so it is only believed beside the recorded name; name gone and number held by another name halts
// as a conflict (UIDKind says the uid is real). Every add-on caller asks it of one module,
// identity_resolve.go (slice 7t-1); the backend's drift matching follows in 7t-3.
//
// AccountID is contract 2's name for the same number (account_id, a string). It
// is written BESIDE uid, never instead of it, for one release (decision 10,
// task 1.7): a contract-1 binary rolled back onto this file still finds every
// binding by uid, so rollback restores nothing. It is stamped only for a marked uid. It is the
// uid, not an identity that outlives the account: an uid outside the range can be reused by TrueNAS
// (slice 7t decides what Syndra holds instead).
type Binding struct {
	SubjectID string `json:"subject_id"`
	Username  string `json:"username"`
	UID       int64  `json:"uid"`
	AccountID string `json:"account_id,omitempty"`
	// UIDKind says what UID is. "account" is a real uid on the NAS (an adopted hand-made account has
	// uid 3051, far below the range this add-on hands out), so a name held by a different uid is a
	// conflict whatever the range; it never lets an out-of-range number be followed to a new name
	// (boundAccount). Absent is a binding from before it (contract 1): its UID may be the NAS record
	// key, so it is matched by name until the apply that finds its account rewrites it with the real
	// uid and this marker. Every binding contract-2 code writes carries it (create, adoption,
	// boundAccount's rewrite).
	UIDKind string    `json:"uid_kind,omitempty"`
	BoundAt time.Time `json:"bound_at"`
	// BoundBy records whether an operator adopted an existing account or the
	// apply created one. Adoption hands somebody else's account to a subject if
	// it is wrong, so who decided it survives.
	BoundBy string `json:"bound_by"`
	// WantsSMB is the SMB state the last apply asked for, nil before any did.
	//
	// Desire, not observation. The member's first password is the only call
	// TrueNAS accepts `smb: true` on, so that call needs what Syndra WANTS; the
	// snapshot says what the NAS HAS, which for a new account is "off" because
	// nothing could turn it on yet.
	WantsSMB *bool `json:"wants_smb,omitempty"`
	// WantsEnabled is whether the last apply asked for the account on (true) or off (false), nil
	// before any did (a binding from before this was kept). Desire, like WantsSMB: the NAS can only
	// say an account is off, never who switched it off, and a standing needs to tell Syndra's own
	// "off" (what it asked for) from one made on TrueNAS (standingOf).
	WantsEnabled *bool `json:"wants_enabled,omitempty"`
}

// uidKindAccount marks Binding.UID as a real NAS uid.
const uidKindAccount = "account"

// ownsUID is whether this binding's uid is a real one to hold the recorded name against: a marked
// uid always, an unmarked one (contract 1) only inside the range this add-on hands out, since outside
// it the number may be a NAS record key. It decides refusal (a name held by a different number is a
// conflict), never a rename: only an in-range number is followed to a new name (boundAccount).
func (b Binding) ownsUID(floor, ceiling int64) bool {
	return b.UIDKind == uidKindAccount || inIDRange(b.UID, floor, ceiling)
}

// encodeBinding is the one place a binding is written: uid, and account_id beside it where the uid
// is marked real.
func (s *Store) encodeBinding(b Binding) ([]byte, error) {
	if b.BoundAt.IsZero() {
		b.BoundAt = s.now().UTC()
	}
	// account_id names the account by its uid, so only a marked uid is stamped: a contract-1 record
	// key must not read as one. It is not "stable" outside the add-on's range, where TrueNAS can hand
	// the number to a new account after a delete (slice 7t).
	b.AccountID = ""
	if b.UID != 0 && b.UIDKind == uidKindAccount {
		b.AccountID = accountID(b.UID)
	}
	return json.Marshal(b)
}

func (s *Store) PutBinding(b Binding) error {
	encoded, err := s.encodeBinding(b)
	if err != nil {
		return fmt.Errorf("encode binding: %w", err)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketBindings).Put([]byte(b.SubjectID), encoded)
	})
}

// ErrUsernameBound is BindIfFree's refusal: another subject already holds the name.
type ErrUsernameBound struct{ Username, Owner string }

func (e ErrUsernameBound) Error() string {
	return fmt.Sprintf("%s is already bound to another subject (%s)", e.Username, e.Owner)
}

// BindIfFree creates a binding only when no other subject holds the username.
// The check and the put share one transaction: a caller that read
// BoundUsernames and then called PutBinding could race another into binding
// one account to two subjects.
func (s *Store) BindIfFree(b Binding) error {
	encoded, err := s.encodeBinding(b)
	if err != nil {
		return fmt.Errorf("encode binding: %w", err)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket(bucketBindings)
		if err := bucket.ForEach(func(k, v []byte) error {
			other, err := decodeBinding(k, v)
			switch {
			case err != nil:
				return err // which name it holds is unknown: never read as free
			case other.Username == b.Username && string(k) != b.SubjectID:
				return ErrUsernameBound{Username: b.Username, Owner: string(k)}
			}
			return nil
		}); err != nil {
			return err
		}
		return bucket.Put([]byte(b.SubjectID), encoded)
	})
}

// DeleteBinding forgets which account belonged to a subject.
//
// Called when the account itself is gone. A binding that outlives its account
// is not a harmless leftover: the apply path reads bound-but-absent as an
// out-of-band deletion and re-creates under the recorded name, which is right
// for an account somebody else deleted and exactly wrong for one we purged.
func (s *Store) DeleteBinding(subjectID string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketBindings).Delete([]byte(subjectID))
	})
}

func (s *Store) GetBinding(subjectID string) (Binding, bool, error) {
	var b Binding
	var found bool
	err := s.db.View(func(tx *bolt.Tx) error {
		raw := tx.Bucket(bucketBindings).Get([]byte(subjectID))
		if raw == nil {
			return nil
		}
		var err error
		b, err = decodeBinding([]byte(subjectID), raw)
		found = err == nil
		return err
	})
	return b, found, err
}

// Wish is what Syndra last asked of a bound account, kept on its binding: SMB wanted on (which a
// new password waits on) and the account on or off. A standing built from a read of the NAS alone
// cannot see either (Subject.needsNewPassword, standingOf).
type Wish struct {
	SMB     bool
	Enabled *bool
}

// decodeBinding is the one way every reader decodes a stored binding. One that cannot be decoded
// is an error, never a binding that is not there: skipped, its name would read as free to claim and
// its subject as bound to nothing, and /subjects would say that person's account is gone. The error
// is errStoreUnreadable, whoever reads it, so every route answers it alike: 500 STORE_UNREADABLE,
// in its own sentence (storeUnreadableDetail), never this one, which names a record by subject id.
func decodeBinding(subjectID, raw []byte) (Binding, error) {
	var b Binding
	if err := json.Unmarshal(raw, &b); err != nil {
		return Binding{}, unreadable(fmt.Errorf("the binding of %s does not decode: %w", subjectID, err))
	}
	return b, nil
}

// Bindings is every binding, as stored. Which NAS account one names is the server's rule, not this
// list's (identity_resolve.go).
func (s *Store) Bindings() ([]Binding, error) {
	var out []Binding
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketBindings).ForEach(func(k, v []byte) error {
			b, err := decodeBinding(k, v)
			if err != nil {
				return err
			}
			out = append(out, b)
			return nil
		})
	})
	return out, err
}

// BoundUsernames is every name this add-on has claimed, so a collision check
// can tell "taken by somebody we manage" from "taken by an account we have
// never seen" — which are an ordinary rename and an operator decision
// respectively.
func (s *Store) BoundUsernames() (map[string]string, error) {
	out := map[string]string{}
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketBindings).ForEach(func(k, v []byte) error {
			b, err := decodeBinding(k, v)
			if err != nil {
				return err
			}
			out[b.Username] = b.SubjectID
			return nil
		})
	})
	return out, err
}

var highWaterKey = []byte("high_water")

// ClaimID hands out the next identity number in [floor, ceiling], above both
// the last one this store handed out and the highest the target reports in the
// range. Never the same number twice: the high-water mark only rises, and it
// is written in the same transaction that reads it.
func (s *Store) ClaimID(floor, ceiling, observedMax int64) (int64, error) {
	var claimed int64
	err := s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketIDs)
		last := floor - 1
		if raw := b.Get(highWaterKey); raw != nil {
			if n, err := strconv.ParseInt(string(raw), 10, 64); err == nil && n > last {
				last = n
			}
		}
		if observedMax > last {
			last = observedMax
		}
		claimed = last + 1
		if claimed > ceiling {
			return fmt.Errorf("the identity range %d–%d is used up; raise TRUENAS_ID_CEILING", floor, ceiling)
		}
		return b.Put(highWaterKey, []byte(strconv.FormatInt(claimed, 10)))
	})
	return claimed, err
}

// Setting is one system-wide choice, and who made it when.
type Setting struct {
	Value string    `json:"value"`
	SetBy string    `json:"set_by,omitempty"`
	SetAt time.Time `json:"set_at"`
}

// GetSetting reads one setting; found is false for one never set.
func (s *Store) GetSetting(name string) (Setting, bool, error) {
	var out Setting
	var found bool
	err := s.db.View(func(tx *bolt.Tx) error {
		raw := tx.Bucket(bucketSettings).Get([]byte(name))
		if raw == nil {
			return nil
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("stored setting %s is unreadable: %w", name, err)
		}
		found = true
		return nil
	})
	return out, found, err
}

// PutSetting records one setting.
func (s *Store) PutSetting(name string, v Setting) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketSettings).Put([]byte(name), raw)
	})
}

// Hold is a function seen misbehaving in use: a write TrueNAS accepted twice
// and did not make (design-version-check §12.3). Keyed by the function, or by
// the function and the subject once narrowed to that account. Evidence of
// something that happened, so it persists: a restart cannot derive it again
// without making the same bad write.
type Hold struct {
	Function string `json:"function"`
	// Subject is the subject whose apply made the record.
	Subject  string `json:"subject"`
	Narrowed bool   `json:"narrowed"`
	// Version is the TrueNAS version it was seen on: a connect on another
	// version deletes it.
	Version string `json:"version"`
	// Diff is what was asked and what was read, closed fields only: "asked
	// locked: true, read locked: false".
	Diff   string    `json:"diff"`
	CallID string    `json:"call_id"`
	SeenAt time.Time `json:"seen_at"`
	// Trial is the one apply Try again lets through, while armed.
	Trial *Trial `json:"trial,omitempty"`
}

// Trial is an armed Try again: the apply whose call_id it names, for subject.
type Trial struct {
	CallID  string `json:"call_id"`
	Subject string `json:"subject"`
}

func (h Hold) key() []byte {
	if h.Narrowed {
		return []byte(h.Function + "\x00" + h.Subject)
	}
	return []byte(h.Function)
}

// Holds is every stored record.
func (s *Store) Holds() ([]Hold, error) {
	var out []Hold
	err := s.db.View(func(tx *bolt.Tx) error {
		var err error
		out, err = holdsIn(tx.Bucket(bucketHolds))
		return err
	})
	return out, err
}

func holdsIn(b *bolt.Bucket) ([]Hold, error) {
	var out []Hold
	err := b.ForEach(func(k, v []byte) error {
		var h Hold
		if err := json.Unmarshal(v, &h); err != nil {
			return unreadable(fmt.Errorf("the record %q does not decode: %w", k, err))
		}
		out = append(out, h)
		return nil
	})
	return out, err
}

// UpdateHolds is every change to the records, in one transaction: change
// reads them as they stand and names the records to delete, then to store,
// so no other change lands between its read and its write. It answers the
// records as they then stand.
func (s *Store) UpdateHolds(change func([]Hold) (put, del []Hold)) ([]Hold, error) {
	var out []Hold
	err := s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketHolds)
		holds, err := holdsIn(b)
		if err != nil {
			return err
		}
		put, del := change(holds)
		for _, h := range del {
			if err := b.Delete(h.key()); err != nil {
				return err
			}
		}
		for _, h := range put {
			raw, err := json.Marshal(h)
			if err != nil {
				return err
			}
			if err := b.Put(h.key(), raw); err != nil {
				return err
			}
		}
		out, err = holdsIn(b)
		return err
	})
	return out, err
}
