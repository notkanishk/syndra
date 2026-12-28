package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"syndra/addons/truenas/compat"
)

// Fresh reads (feature freshness, design §4, guide "Fresh reads").
//
// Every read in scope (/subjects, /reach, /homes, and the effect: read
// operations whose result says how fresh it is) goes through one fresher, so
// the rules live in one place:
//
//   - without `fresh`, a copy younger than freshMaxAge answers, labelled
//     `cached` (RFC 9111 §4.2: served while fresh, never called current);
//   - with `fresh` (RFC 9111 §5.2.1.4 `no-cache`: read the app now), the NAS
//     is read, unless a read of the same thing began inside the cooldown:
//     then the copy answers `cooldown` with `retry_after`, or, with nothing
//     at all to serve, 429 FRESH_READ_COOLDOWN with Retry-After (RFC 6585 §4,
//     RFC 9110 §10.2.3);
//   - concurrent reads of one thing make one read of the NAS (request
//     collapsing, golang.org/x/sync/singleflight's shape, a few lines here
//     rather than a dependency); a joiner arrived after the read began, so its
//     answer is never current (B1);
//   - a NAS that cannot be reached answers the copy, `unreachable` (RFC 5861
//     stale-if-error), never an error while there is a copy; a fresh read
//     inside the cooldown of a read that failed answers the same, never
//     "read moments ago", and never 429 when there is a copy or a mirror;
//   - a refusal (an operation's 4xx) drops the copy: what it said is no longer
//     what the NAS holds;
//   - every write forgets every copy, cooldown and read under way
//     (server.mutate), so the first read after a write is a read of the NAS
//     begun after it: a member waiting on their own password sees it land on
//     the next poll.
//
// ponytail: the cooldown is per key (one route, or one route and subject);
// add a target-wide token bucket if many members' "Read again" ever loads the
// NAS.

const (
	// freshMaxAge is how long a copy answers a read that did not ask for a
	// fresh one. Folder permissions and accounts change by hand, rarely, and a
	// dozen ACL reads per page view would put the NAS's latency in front of
	// every member.
	freshMaxAge = 5 * time.Minute
	// freshCooldown is limits.fresh_read_cooldown (constants.cooldown_default,
	// PT30S).
	freshCooldown = 30 * time.Second
)

// Observed is when a read reply was taken from the NAS and how far to trust
// it: the three keys every reply in scope carries (design §4).
type Observed struct {
	TakenAt string `json:"taken_at"`
	Current bool   `json:"current"`
	// Stale says why, present exactly when Current is false.
	Stale *Stale `json:"stale,omitempty"`
}

// least is the less fresh of o and p, a reply made of both: current only when
// both are, else the one not current, the older when neither is. Each keeps
// the invariant (stale exactly when not current), so the answer does. A p
// never read (no taken_at) says nothing.
// ponytail: taken_at compared as text, which orders while both are rfc3339's
// UTC seconds.
func (o Observed) least(p Observed) Observed {
	if p.TakenAt == "" || p.Current || (!o.Current && o.TakenAt <= p.TakenAt) {
		return o
	}
	return p
}

// with is the freshness of a reply o made with a part p read for it
// (storage.status and the folder permissions behind its places). Read just
// now, the reply is no fresher than its part (least). Answered from a copy,
// it says what the copy is, its own reason, never the part's: the part's
// label was true when the copy was made, and a copy replaying it would say
// "cooldown, read moments ago" to every poll for five minutes, or during an
// outage. It is only dated no later than its oldest part.
func (o Observed) with(p Observed) Observed {
	if o.Current {
		return o.least(p)
	}
	if p.TakenAt != "" && p.TakenAt < o.TakenAt {
		o.TakenAt = p.TakenAt
	}
	return o
}

// uncheckedKey holds a read's note of the changed functions it was served
// through (design-version-check §6.1): NAS.call writes it, the reader asks
// unchecked. Each reader that stamps a reply (the fresher's read, /plan, the
// collector's run) opens its own with withUnchecked.
type uncheckedKey struct{}

type uncheckedNote struct {
	mu      sync.Mutex
	methods map[string]bool
}

func withUnchecked(ctx context.Context) context.Context {
	return context.WithValue(ctx, uncheckedKey{}, &uncheckedNote{methods: map[string]bool{}})
}

// noteUnchecked records method on ctx's note, if it has one.
func noteUnchecked(ctx context.Context, method string) {
	if n, ok := ctx.Value(uncheckedKey{}).(*uncheckedNote); ok {
		n.mu.Lock()
		n.methods[method] = true
		n.mu.Unlock()
	}
}

// uncheckedRead is a read served through changed functions: shown, never
// concluded from. Its text is the stale note, design-version-check §9's
// operator row; its functions are stale.functions (marked).
type uncheckedRead []string

func (u uncheckedRead) Error() string {
	return "TrueNAS changed how it answers this. Syndra shows it but doesn't act on it or count it. Update the add-on."
}

// noted is why, its functions also noted on ctx: a read made inside another
// (a /plan, a collector run, an outer fresher read) was served through them
// too, so a nested read's own note does not hide them from it.
func noted(ctx context.Context, why uncheckedRead) uncheckedRead {
	for _, m := range why {
		noteUnchecked(ctx, m)
	}
	return why
}

// uncheckedOf is ctx's note: the changed functions it was served through,
// sorted, each once; nil when none.
func uncheckedOf(ctx context.Context) uncheckedRead {
	n, ok := ctx.Value(uncheckedKey{}).(*uncheckedNote)
	if !ok {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.methods) == 0 {
		return nil
	}
	return uncheckedRead(slices.Sorted(maps.Keys(n.methods)))
}

// unchecked is ctx's note as an error: nil when every function it was served
// through is unchanged.
func unchecked(ctx context.Context) error {
	if u := uncheckedOf(ctx); u != nil {
		return u
	}
	return nil
}

// heldUnchecked is ctx's note as a version hold (versionHeld), nil when every
// function it was served through is unchanged: for a read that something is
// decided from outside the fresher (a mapping's values, a home folder's
// place), which refuses rather than offering what nobody checked.
func (s *server) heldUnchecked(ctx context.Context) error {
	if u := uncheckedOf(ctx); u != nil {
		return &versionHeld{version: s.nas.Version(), functions: u, verdict: compat.Changed}
	}
	return nil
}

// marked is o, for a value read through changed functions (why, from
// uncheckedOf): never current, stale `unchecked`, whatever else it is a copy
// for, naming the functions. Its wait is always a version hold's
// (versionHoldRetryAfter), longer than any cooldown's or busy wait: a hold ends
// on a new connection or the probe, so asking sooner reads the NAS again for
// the same answer. A value read through none is o.
func (o Observed) marked(why uncheckedRead) Observed {
	if len(why) == 0 {
		return o
	}
	o.Current, o.Stale = false, &Stale{Reason: "unchecked", RetryAfter: versionHoldRetryAfter, Note: why.Error(), Functions: why}
	return o
}

// errCooldown is a fresh read inside the cooldown with nothing at all to
// serve: no copy and no failure. A finished read leaves one or the other, so
// it answers only a read begun and gone without either, never an outage.
type errCooldown struct{ retryAfter int }

func (e errCooldown) Error() string {
	return fmt.Sprintf("a fresh read was asked for inside the cooldown; try again in %d s", e.retryAfter)
}

// opFailure is a read operation that failed, with the status it is answered
// with.
type opFailure struct {
	status int
	err    error
}

func (e opFailure) Error() string { return e.err.Error() }
func (e opFailure) Unwrap() error { return e.err }

// keptRead and flight carry unchecked, the value's own (uncheckedOf's list),
// so every copy of it says so.
type keptRead struct {
	val       any
	at        time.Time
	unchecked uncheckedRead
}

type flight struct {
	done      chan struct{}
	val       any
	at        time.Time
	err       error
	unchecked uncheckedRead
}

// fresher keeps the last read of each thing. Its zero value is ready.
type fresher struct {
	mu sync.Mutex
	// now is the clock; nil is time.Now. A seam for the cooldown tests.
	now func() time.Time
	// cooldown is the cooldown; zero is freshCooldown. A seam for the kit's
	// run, which waits it out between its checks.
	cooldown time.Duration
	// gen moves on every forget, so a read that began before a write never
	// becomes the copy after it.
	gen     uint64
	kept    map[string]keptRead
	began   map[string]time.Time
	flights map[string]*flight
	// failed is the last read's error, while it is the last read: what a
	// fresh read inside its cooldown answers with.
	failed map[string]error
}

func (f *fresher) cooldownOr() time.Duration {
	if f.cooldown > 0 {
		return f.cooldown
	}
	return freshCooldown
}

// cooldownISO is the cooldown as the manifest declares it (ISO 8601).
func (f *fresher) cooldownISO() string {
	return "PT" + strconv.Itoa(int(math.Ceil(f.cooldownOr().Seconds()))) + "S"
}

func (f *fresher) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// read answers key from the copy, from a read of the NAS now (live), or from
// a read already under way. live returns the value and the instant of the
// read; it reads through the ctx it is given, which notes the changed
// functions it is served through (unchecked). The answer's own are noted on
// ctx as well (noted).
func (f *fresher) read(ctx context.Context, key string, fresh bool, live func(context.Context) (any, time.Time, error)) (any, Observed, error) {
	f.mu.Lock()
	if f.kept == nil {
		f.kept, f.began, f.flights, f.failed = map[string]keptRead{}, map[string]time.Time{}, map[string]*flight{}, map[string]error{}
	}
	now := f.clock()
	k, kept := f.kept[key]
	wait := f.waitLocked(key, now)
	switch fl := f.flights[key]; {
	case !fresh && kept && now.Sub(k.at) < freshMaxAge:
		f.mu.Unlock()
		return k.val, staleAt(k.at, "cached", wait).marked(noted(ctx, k.unchecked)), nil
	case fl != nil:
		f.mu.Unlock()
		<-fl.done
		if fl.err == nil {
			reason := "cached"
			if fresh {
				reason = "cooldown"
			}
			return fl.val, staleAt(fl.at, reason, f.wait(key)).marked(noted(ctx, fl.unchecked)), nil
		}
		return f.fallback(ctx, key, fl.err)
	case fresh && wait > 0:
		failed := f.failed[key]
		f.mu.Unlock()
		if failed != nil {
			// The last read failed: answered as it was, the copy unreachable or
			// the error, not as a read moments ago. Still no second attempt.
			return f.fallback(ctx, key, failed)
		}
		if kept {
			return k.val, staleAt(k.at, "cooldown", wait).marked(noted(ctx, k.unchecked)), nil
		}
		return nil, Observed{}, errCooldown{retryAfter: wait}
	}
	fl := &flight{done: make(chan struct{})}
	f.flights[key], f.began[key] = fl, now
	gen := f.gen
	f.mu.Unlock()

	own := withUnchecked(ctx)
	fl.val, fl.at, fl.err = live(own)
	fl.unchecked = uncheckedOf(own)

	f.mu.Lock()
	if f.flights[key] == fl { // a write may have forgotten it already
		delete(f.flights, key)
	}
	if gen == f.gen {
		if fl.err == nil {
			f.kept[key] = keptRead{val: fl.val, at: fl.at, unchecked: fl.unchecked}
			delete(f.failed, key)
		} else {
			f.failed[key] = fl.err
			if refusal(fl.err) {
				delete(f.kept, key)
			}
		}
	}
	close(fl.done)
	f.mu.Unlock()
	if fl.err != nil {
		return f.fallback(ctx, key, fl.err)
	}
	return fl.val, Observed{TakenAt: rfc3339(fl.at), Current: true}.marked(noted(ctx, fl.unchecked)), nil
}

// fallback answers a failed read: the copy, labelled unreachable (a slow or
// failing app yields stale, never an error), unless the failure is a decision
// about the request (an operation's 4xx: no bound account) rather than the NAS
// failing to be read, or there is no copy to serve.
func (f *fresher) fallback(ctx context.Context, key string, err error) (any, Observed, error) {
	if refusal(err) || errors.Is(err, errStoreUnreadable) || errors.Is(err, errTornRead) {
		// The add-on's own store failed, or TrueNAS changed mid-read (errTornRead): the copy served as
		// "unreachable" would say the wrong thing, so the error is the answer.
		return nil, Observed{}, err
	}
	f.mu.Lock()
	k, kept := f.kept[key]
	f.mu.Unlock()
	if !kept {
		return nil, Observed{}, err
	}
	return k.val, Observed{TakenAt: rfc3339(k.at), Stale: staleSince(k.at, err)}.marked(noted(ctx, k.unchecked)), nil
}

// refusal is a failure that is a decision about the request (an operation's
// 4xx other than 429: no bound account), not the NAS failing to be read.
func refusal(err error) bool {
	of := opFailure{}
	return errors.As(err, &of) && of.status < 500 && of.status != http.StatusTooManyRequests
}

// forget drops every copy, cooldown, failure and read under way: after a
// write, the next read of anything is a read of the NAS that began after it,
// never a join of one that began before (addons/reference/fresh.go's forget).
func (f *fresher) forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	clear(f.kept)
	clear(f.began)
	clear(f.flights)
	clear(f.failed)
}

func (f *fresher) wait(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waitLocked(key, f.clock())
}

// waitLocked is the whole seconds until a fresh read of key may read the NAS,
// rounded up, so a caller told to wait never arrives early: 0 outside the
// cooldown.
func (f *fresher) waitLocked(key string, now time.Time) int {
	began, ok := f.began[key]
	if !ok {
		return 0
	}
	left := began.Add(f.cooldownOr()).Sub(now)
	if left <= 0 {
		return 0
	}
	return int(math.Ceil(left.Seconds()))
}

func staleAt(at time.Time, reason string, retryAfter int) Observed {
	o := Observed{TakenAt: rfc3339(at), Stale: &Stale{Reason: reason, RetryAfter: retryAfter}}
	switch reason {
	case "cached":
		o.Stale.Note = "The add-on's copy of a read of the NAS at " + rfc3339(at) + "."
	case "cooldown":
		// Never 0: a cooldown answer always says when to ask again.
		o.Stale.RetryAfter = max(1, retryAfter)
		retryAfter = o.Stale.RetryAfter
		o.Stale.Note = "The NAS was read moments ago, at " + rfc3339(at) + "; it can be read again in " +
			strconv.Itoa(retryAfter) + " s."
	}
	return o
}

func rfc3339(at time.Time) string { return at.UTC().Format(time.RFC3339) }

// writeCooldown answers a fresh read inside the cooldown that has nothing to
// serve: 429 FRESH_READ_COOLDOWN, Retry-After the seconds left. False when err
// is not one.
func writeCooldown(w http.ResponseWriter, err error) bool {
	var e errCooldown
	if !errors.As(err, &e) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(e.retryAfter))
	writeError(w, http.StatusTooManyRequests, CodeFreshReadCooldown, e.Error(), nil)
	return true
}

// busyRetryAfter is a busy answer's wait, in seconds: one short call
// (statsCallTarget) ahead in line.
const busyRetryAfter = 5

// writeBusy answers a busy NAS (ErrBusy): 503 TARGET_BUSY with Retry-After,
// never an outage. Only for a read, or a write that sent nothing: a write
// that went out and ran out its time may have acted (APPLY_FAILED). False
// when err is not one.
func writeBusy(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, ErrBusy) {
		return false
	}
	wait := busyWait(err)
	w.Header().Set("Retry-After", strconv.Itoa(wait))
	writeError(w, http.StatusServiceUnavailable, CodeTargetBusy,
		"The NAS is busy right now, so this was not read or changed. Try again in "+strconv.Itoa(wait)+" s.", nil)
	return true
}

// busyWait is a busy answer's wait, in seconds: until the version check's next
// try when it has not answered yet (notReady), else busyRetryAfter.
func busyWait(err error) int {
	if nr := (notReady{}); errors.As(err, &nr) {
		return nr.retryAfter
	}
	return busyRetryAfter
}

// writeUnsupported answers the add-on being behind its app, before anything
// was sent: 503 TARGET_VERSION_UNSUPPORTED with details naming the functions
// and their verdict (design-version-check §7). Two causes, one answer: a
// function the version check holds (versionHeld), and a reply that failed its
// strict decode (unexpectedReply), which names the field too and never
// answers TARGET_UNREADABLE, whose next step (check TrueNAS) is wrong here:
// TrueNAS is fine and the add-on is behind it (§5). A write's failure after it
// was sent never carries one (sendWrite, acted); a write's before it says
// nothing was sent, a plain read's says nothing of sending. Retry-After is the
// check's longest wait: a hold ends on a new connection or a new add-on, not
// sooner. False when err is neither.
func writeUnsupported(w http.ResponseWriter, err error, write bool) bool {
	var held *versionHeld
	var u *unexpectedReply
	var detail string
	var details map[string]any
	switch {
	case errors.As(err, &held) && held.any():
		// verdict is the schema's own: unchanged for a hold that is only stopped.
		detail, details = held.Error(), map[string]any{"functions": held.held(), "verdict": held.verdict}
		if len(held.stopped) > 0 { // a stop says so (details.stopped); a schema hold and a decode never do
			details["stopped"] = true
		}
	case errors.As(err, &u):
		sent := ""
		if write {
			sent = ", so nothing was sent"
		}
		detail = "TrueNAS answers " + u.method + " in a form this add-on does not know" + sent + ". Update the add-on."
		details = map[string]any{"functions": []string{u.method}, "verdict": u.verdict}
		if u.field != "" {
			details["field"] = u.field
		}
	default:
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(versionHoldRetryAfter))
	writeError(w, http.StatusServiceUnavailable, CodeTargetVersionUnsupported, detail, map[string]any{"details": details})
	return true
}

// versionHoldRetryAfter is a version hold's Retry-After, in seconds: the
// check's longest wait (probeCap).
const versionHoldRetryAfter = int(probeCap / time.Second)

// writeNotSent answers a write that sent nothing: TARGET_VERSION_UNSUPPORTED
// when a read before it failed its decode, TARGET_BUSY when the NAS was busy,
// TARGET_UNREACHABLE with detail otherwise.
func writeNotSent(w http.ResponseWriter, err error, detail string) {
	if !writeUnsupported(w, err, true) && !writeBusy(w, err) {
		writeError(w, http.StatusServiceUnavailable, CodeTargetUnreachable, detail, nil)
	}
}

// writeNotRead answers a read the NAS failed with nothing kept to serve
// (guide, "Nothing to serve is an error, not an empty list"; design §13.3):
// 503 TARGET_UNREACHABLE when no request reached it, NO_CURRENT_READ for any
// other failure, TARGET_VERSION_UNSUPPORTED for a reply that failed its
// decode (writeUnsupported). The problem and nothing else. The two exceptions
// keep their own codes and are answered first: the cooldown (writeCooldown)
// and the add-on's own store (STORE_UNREADABLE).
func writeNotRead(w http.ResponseWriter, err error) {
	if writeUnsupported(w, err, false) || writeBusy(w, err) {
		return
	}
	if errors.Is(err, ErrNotSent) {
		writeError(w, http.StatusServiceUnavailable, CodeTargetUnreachable,
			"The NAS could not be reached, and there is no earlier read to answer from.", nil)
		return
	}
	writeError(w, http.StatusServiceUnavailable, CodeNoCurrentRead,
		"The NAS could not be read, and there is no earlier read to answer from.", nil)
}
