package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	truenas "github.com/truenas/api_client_golang/truenas_api"

	"syndra/addons/truenas/compat"
)

// The TrueNAS session (design §10).
//
// One persistent WebSocket, reconnected on loss, guarded by a breaker. That is
// not tidiness: TrueNAS rate-limits authentication to 20 attempts per 60
// seconds with a ten-minute lockout, so a reconnect loop is a way to lock the
// backend out of its own NAS for ten minutes — and every operation this add-on
// performs shares the one session.

const (
	// requestWithin is the request path's one budget: a deadline set when a
	// request arrives (server.routes), shared by every step under it, the wait
	// for the session, the dial, the idle proof, the wait in line for the
	// wire and each call, so their sum cannot outlast it. Under the kit's 25 s
	// for a read and the backend's 30 s per-call timeout (callTimeout,
	// backend/internal/addons/deps.go): an add-on whose own wait on the NAS
	// outlasts the backend's wait on the add-on answers to nobody, and the
	// backend blames the add-on for the NAS (the 8g staging rerun, 22 Nov
	// 2026: health.get answered addon_unreachable with the NAS blackholed).
	requestWithin = 24 * time.Second
	// callTimeout bounds one call on the request path, inside requestWithin.
	callTimeout = 15 * time.Second
	// collectCallTimeout bounds one call of the add-on's own background work
	// (the statistics collector's audit.query pages and get_quota). No request
	// waits on it, and a busy NAS may take longer than callTimeout to page an
	// audit log; it is still answering. Set on the collector's context
	// (withCallLimit), so there is one call path.
	collectCallTimeout = 60 * time.Second
	// nasDialTimeout bounds getting a session: the TCP connect, TLS, the
	// websocket handshake and the API-key login, together. The client sets
	// none of its own for the connect and 45 s for the handshake, so a
	// blackholed NAS held its first caller past the backend's 30 s.
	nasDialTimeout = 8 * time.Second
	// pingTimeout bounds the liveness probe. Short on purpose: it runs
	// in front of somebody's page load, and a probe that takes as long as the
	// call it is protecting has cost more than it saved.
	pingTimeout = 5 * time.Second
	// reconnectCooldown is the floor between login attempts. Well under the
	// rate limit even if every attempt failed, which is the point: the limit
	// must be unreachable by this code, not merely usually avoided.
	//
	// Silence arms it too (lost): a call that got no answer within its bound
	// on a session that then answers no core.ping either. The next caller
	// would otherwise dial straight into the same silence, and a read composed
	// of several calls (health.get) would wait once per call. Within the floor
	// every call answers ErrNotSent at once. A call that ran out its time while
	// the ping answers is a busy NAS, not a lost one, and arms nothing.
	reconnectCooldown = 15 * time.Second
	// idleProbeAfter is how long a cached session may sit unused before it is
	// treated as unproven rather than live.
	//
	// TrueNAS closes an idle websocket without telling either end, so a cached
	// client is a fact about the past. Measured against the live target: a
	// session idle for 60 seconds fails its next call, and the add-on reports
	// the NAS unreachable while the NAS is answering perfectly — the one answer
	// a health surface must never invent. The call after that one succeeds,
	// because the failure dropped the dead session, which is why this looked
	// like flapping rather than a bug.
	//
	// Probed BEFORE the call rather than retried after it. A retry would have
	// to decide whether a mutation's frame reached the target before the socket
	// went, and that question has no safe answer; asking first means every real
	// call travels on a connection proven live moments earlier. The cost is one
	// extra `core.ping` per idle gap and none at all on a busy session.
	idleProbeAfter = 30 * time.Second
	// probeCooldown is the floor between version probes on a LIVE session.
	//
	// A failed probe leaves the version empty, which is what the gate needs, and
	// it must be retried — a target that answers `system.version` a minute later
	// should not need a reconnect to be usable. But retried on every call it
	// doubles the traffic on the one rate-limited session this whole design is
	// built around, against a target that answers everything else and refuses or
	// lacks that one method. So the probe gets the floor the dial already has.
	probeCooldown = 30 * time.Second

	// The breaker. It exists for one specific failure: TrueNAS locks an account
	// out for ten minutes after 20 failed authentications in 60 seconds, and
	// every operation this add-on performs shares one session. Retrying into
	// that is how a transient problem becomes a ten-minute outage for everybody.
	//
	// The cooldown is longer than the lockout, so a breaker that opened because
	// of one has certainly cleared it before allowing again.
	breakerThreshold = 5
	breakerCooldown  = 11 * time.Minute
)

var (
	// ErrTargetUnreachable is a call the target did not answer: the session
	// could not be had, or a request went out and no answer came back (a
	// timeout, a reset, a closed socket). Alone, it says nothing about whether
	// the target acted; only ErrNotSent, wrapping it, says it did not.
	ErrTargetUnreachable = errors.New("the target is not reachable")
	// ErrTargetRefused is the NAS answering no: an error member it sent back,
	// and nothing else (classifyNASError). Deterministic; retrying changes
	// nothing.
	ErrTargetRefused = errors.New("the target refused the call")
	// ErrRateLimited is the NAS pushing back. Its own error because the right
	// response is to stop, not to retry harder into a lockout.
	ErrRateLimited = errors.New("the target is rate-limiting")
	// ErrNotSent is the one unreachable failure that proves nothing reached
	// the target: no session could be had (the dial, the TLS handshake or the
	// login failed, or this add-on's own breaker or reconnect cooldown held the
	// call back), so the call was never written to any socket. A failure on a
	// session that already exists (a timeout, a reset, a closed socket) is
	// ErrTargetUnreachable alone, because by then the request may have been
	// read and acted on. Only this one lets a write answer TARGET_UNREACHABLE.
	ErrNotSent = fmt.Errorf("%w: nothing was sent", ErrTargetUnreachable)
	// ErrBusy is a NAS that is busy, never an outage: this add-on's one line
	// to it stayed taken for the request's whole time, too little of the
	// request's time was left to dial or ping in full, or a call ran out its
	// time on a session that still answers core.ping. Wrapped with ErrNotSent
	// when nothing was sent; alone (with ErrTargetUnreachable) when a call went
	// out, which a write still answers as "may have acted". Answered
	// TARGET_BUSY (writeBusy). A busy NAS is not an outage; only silence is.
	ErrBusy = errors.New("the NAS is busy")
	// ErrNoSuchPath is a refusal whose errname is ENOENT: the path asked about
	// does not exist. Still a refusal (errors.Is ErrTargetRefused), told apart
	// because "this folder is free" is a decision a home folder rests on.
	ErrNoSuchPath = fmt.Errorf("%w: no such path", ErrTargetRefused)
)

// rpc is the narrow slice of the TrueNAS client this add-on uses.
//
// An interface because every behaviour worth testing here — reconnect, the
// breaker, version gating, the absence of hashes from a response — is about
// what this code does with an answer, not about the wire. A test that needed a
// NAS would be a test nobody runs.
type rpc interface {
	Call(method string, timeoutSeconds int64, params any) (json.RawMessage, error)
	Close() error
}

// dialer opens an authenticated session.
type dialer func() (rpc, error)

// NAS holds the session and everything that decides whether to use it.
type NAS struct {
	// reads is health.target_reads (feature freshness): every read of the NAS
	// this add-on has made since it started, counted in call, the one door
	// every read goes through. Writes (sendWrite) and the session's own ping
	// are not reads of the app's data. In memory: it never decreases while the
	// add-on runs, and starts again at 0 (an OpenMetrics counter's reset).
	reads atomic.Uint64

	mu      sync.Mutex
	dial    dialer
	client  rpc
	lastTry time.Time
	// settling is closed when the caller proving or dialling the session is
	// done; nil when none is. See offLock.
	settling chan struct{}
	// dialWithin, callWithin, pingWithin and floor are nasDialTimeout,
	// callTimeout, pingTimeout and reconnectCooldown; fields so a test of a
	// hanging NAS waits a second, not fifteen.
	dialWithin, callWithin, pingWithin, floor time.Duration

	// line serialises the wire: one token, held by the call on it. The client
	// writes its request frame with `conn.WriteJSON` outside its own mutex, and
	// gorilla panics outright on a concurrent write — so two requests arriving
	// together take down the process rather than interleaving. One session was
	// always the design; this is the part that makes it one at a time. A
	// channel rather than a mutex so a wait in line ends with the request's
	// deadline (lineUp).
	line chan struct{}

	// version is read once per successful connect. Majors break, and an
	// untested one is refused rather than attempted (§Risks).
	version       string
	supportedMajs map[string]bool
	// selfName and selfUID are the target account this add-on's API key belongs
	// to, read from `auth.me`. Held so the add-on can refuse to hand its own
	// credential's account to an operator as something to adopt or delete.
	selfName string
	selfUID  int64
	// probed says the version and method list have been read for the CURRENT
	// connection. Reset by every dial, because a reconnect may land on an
	// upgraded target — and because a version read once at startup leaves an
	// add-on that started before its NAS refusing every mutation forever.
	probed bool
	// lastProbe bounds how often a FAILED probe is retried on a live session.
	lastProbe time.Time
	// lastSelf bounds how often an unknown own identity is asked for again.
	lastSelf time.Time

	lastRead time.Time
	now      func() time.Time

	// failures and openUntil are the breaker. Held here rather than in their
	// own type because they guard exactly one thing — this session — and a
	// breaker that could be shared would be a breaker somebody shares.
	failures  int
	openUntil time.Time

	// report is the version check's verdict per function (compat.Check). Nil
	// until slice 9d swaps it in per connection: verdictOf answers the old
	// whole-version gate meanwhile.
	report compat.Report
	// versionAt is when the version was last read: version_check.checked_at,
	// the moment the check's input landed (versionCheck).
	versionAt time.Time

	// methods is what the target exposes, or nil for "not read". Nil reads as
	// everything-present, so a failed enumeration never withdraws the surface.
	methods map[string]bool
}

func newNAS(dial dialer, supportedMajors []string) *NAS {
	m := make(map[string]bool, len(supportedMajors))
	for _, v := range supportedMajors {
		m[v] = true
	}
	return &NAS{dial: dial, supportedMajs: m, now: time.Now, line: make(chan struct{}, 1),
		dialWithin: nasDialTimeout, callWithin: callTimeout, pingWithin: pingTimeout, floor: reconnectCooldown}
}

// callLimitKey carries a per-call bound in place of callTimeout (withCallLimit).
type callLimitKey struct{}

// withCallLimit gives every call made under ctx the bound d in place of
// callTimeout: the collector's longer one, the ping's shorter one. The
// request's deadline, when ctx has one, still caps it (seconds).
func withCallLimit(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, callLimitKey{}, d)
}

// seconds is limit, cut to what is left of ctx's deadline, in the whole
// seconds the client's Call takes. Under 1 there is no time to ask, and a
// context already ended has none either.
// ponytail: the client's timeout is whole seconds and it takes no context, so
// a call cannot end mid-second or be cancelled, only not begun.
func seconds(ctx context.Context, limit time.Duration) int64 {
	if ctx.Err() != nil {
		return 0
	}
	if d, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(d))
	}
	return int64(limit / time.Second)
}

// lineUp waits for the wire, or answers ErrNotSent once ctx ends first:
// a request waiting behind the collector's long page gives up within its own
// time. leave gives the wire back.
func (n *NAS) lineUp(ctx context.Context) error {
	select {
	case n.line <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%w: %w: the session stayed busy for the request's whole time", ErrNotSent, ErrBusy)
	}
}

func (n *NAS) leave() { <-n.line }

// session returns a live client, connecting if needed.
//
// The cooldown is checked before dialling rather than after failing, so a burst
// of calls during an outage costs one login attempt rather than one each. This
// is the whole defence against the ten-minute lockout.
func (n *NAS) session(ctx context.Context) (rpc, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for n.settling != nil {
		// Another caller is proving or dialling: its answer, not the lock, is
		// what this one waits for, then decides again with what it left.
		ch := n.settling
		n.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			n.mu.Lock()
			return nil, fmt.Errorf("%w: %w: no session within the request's time", ErrNotSent, ErrBusy)
		}
		n.mu.Lock()
	}
	if n.client != nil {
		if n.now().Sub(n.lastRead) < idleProbeAfter {
			return n.client, nil
		}
		c, live := n.client, false
		var inLine error
		n.offLock(func() { live, inLine = n.proven(ctx, c) })
		if inLine != nil {
			return nil, inLine
		}
		// Re-checked: a call that failed while the lock was off may have
		// dropped and closed c, and a closed client is not a live one.
		if live && n.client == c {
			n.lastRead = n.now()
			return c, nil
		}
		// Dead, and dropped here rather than reported. Falling through to a
		// fresh dial is the whole point: the target is reachable and only this
		// socket is not.
		if n.client == c {
			_ = c.Close()
			n.client = nil
		}
	}
	if n.now().Before(n.openUntil) {
		// Open. Refusing here rather than at the call site is deliberate: the
		// thing being protected is the login, and a breaker checked after the
		// session is established protects nothing.
		return nil, fmt.Errorf("%w: the circuit is open until %s",
			ErrNotSent, n.openUntil.UTC().Format(time.RFC3339))
	}
	if since := n.now().Sub(n.lastTry); since < n.floor {
		return nil, fmt.Errorf("%w: waiting out the reconnect cooldown", ErrNotSent)
	}
	if d, ok := ctx.Deadline(); ok && time.Until(d) < n.dialWithin {
		// Too little of the request's time is left for a dial in full: not
		// tried, so nothing is counted and the floor is not armed. A dial cut
		// short would fail on our clock, not the NAS's, and read as an outage.
		return nil, fmt.Errorf("%w: %w: too little time left to connect", ErrNotSent, ErrBusy)
	}

	var c rpc
	var err error
	n.offLock(func() { c, err = dialBounded(ctx, n.dial, n.dialWithin) })
	if err != nil {
		// Only a dial that really failed, within its full bound or on a
		// network error, arms the floor.
		n.lastTry = n.now()
		n.recordFailureLocked(err)
		return nil, fmt.Errorf("%w: %v", ErrNotSent, err)
	}
	// A successful login clears the count outright rather than decrementing it.
	// The failure this guards is a burst, so one working connection means the
	// burst is over.
	n.failures, n.openUntil = 0, time.Time{}
	// A new connection probes immediately: the cooldown exists to bound retries
	// on a live session, not to delay the first read on a fresh one.
	n.client, n.probed, n.lastProbe = c, false, time.Time{}
	// A login is an interaction. Without this the connection reads as idle from
	// the moment it opens, and the probe fires in front of the very first call
	// on a socket that was established microseconds earlier.
	n.lastRead = n.now()
	return c, nil
}

// dialBounded is dial, given up after within or at ctx's deadline, whichever
// is sooner. A dial cannot be cancelled, only not waited for: it runs on, and
// a session it opens late is closed.
// ponytail: the client takes no dialer or context, so the bound sits here
// rather than in net.Dialer.Timeout and websocket.Dialer.HandshakeTimeout.
func dialBounded(ctx context.Context, dial dialer, within time.Duration) (rpc, error) {
	if d, ok := ctx.Deadline(); ok {
		within = min(within, time.Until(d))
	}
	type dialled struct {
		c   rpc
		err error
	}
	got := make(chan dialled, 1)
	go func() { c, err := dial(); got <- dialled{c, err} }()
	t := time.NewTimer(within)
	defer t.Stop()
	select {
	case d := <-got:
		return d.c, d.err
	case <-t.C:
		go func() {
			if d := <-got; d.c != nil {
				_ = d.c.Close()
			}
		}()
		return nil, fmt.Errorf("no session within %s", within)
	}
}

// offLock runs fn, which talks to the target, with n.mu released. Called and
// returning with n.mu held.
//
// The lock is never held across the wire. A dial to a blackholed NAS waits
// out nasDialTimeout, and held
// under n.mu that wait was every reader's: /health's version, breaker and
// last_read_at sat behind it, and the backend's 5 s probe gave up and blamed
// the add-on (the 8g staging run, 22 Nov 2026). Callers of session() still
// go one at a time: each waits on n.settling for this one's answer, so there
// is one dial per attempt and the reconnect cooldown still holds.
func (n *NAS) offLock(fn func()) {
	done := make(chan struct{})
	n.settling = done
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		n.settling = nil
		close(done)
	}()
	fn()
}

// proven asks the target whether the cached session still exists. Called by
// session() through offLock: only one caller proves at a time. Its error is
// ctx ending before the ping could be asked: nothing was, and the session
// is kept.
func (n *NAS) proven(ctx context.Context, c rpc) (bool, error) {
	if err := n.lineUp(ctx); err != nil {
		return false, err
	}
	defer n.leave()
	asked, answered := n.ping(ctx, c)
	if !asked {
		// Not asked, so nothing learned: the session is kept, and nothing is lost.
		return false, fmt.Errorf("%w: %w: too little time left to prove the session", ErrNotSent, ErrBusy)
	}
	return answered, nil
}

// ping asks c for core.ping within the ping bound; asked is false when less
// than the whole bound is left of ctx, or ctx has ended. A ping cut short
// would fail on our clock and read as silence. The caller holds the line.
//
// Any answer at all counts, including a refusal. What is being established is
// that the socket is still there, and a target that can refuse a call is a
// target that received one.
func (n *NAS) ping(ctx context.Context, c rpc) (asked, answered bool) {
	if d, ok := ctx.Deadline(); ok && time.Until(d) < n.pingWithin {
		return false, false
	}
	secs := seconds(ctx, n.pingWithin)
	if secs < 1 {
		return false, false
	}
	_, err := c.Call("core.ping", secs, []any{})
	return true, err == nil
}

// ensureProbed reads the version and method list once per connection.
//
// Per connection rather than once per process. The version gate refuses every
// mutation until a version has been read, so an add-on that came up while its
// NAS was down — the ordinary case on a host reboot — would refuse every write
// until somebody restarted the container, against a target that was answering
// perfectly.
//
// Best-effort in both directions: a failed probe leaves the version empty,
// which the gate reads as "not tested" and refuses mutations on, and leaves
// `probed` false so the next call tries again rather than waiting for a
// reconnect that may never be needed.
func (n *NAS) ensureProbed(ctx context.Context) {
	n.mu.Lock()
	if n.client != nil && n.probed && n.selfName == "" && n.now().Sub(n.lastSelf) >= probeCooldown {
		// Probed, but `auth.me` failed then: asked again, so one transient
		// failure does not leave the self-account guard blind until a reconnect.
		// The timestamp is set first for the same reason the flag below is.
		n.lastSelf = n.now()
		n.mu.Unlock()
		n.readSelf(ctx)
		return
	}
	if n.probed || n.client == nil || n.now().Sub(n.lastProbe) < probeCooldown {
		n.mu.Unlock()
		return
	}
	// Both set before probing, not after. The flag because the probe calls back
	// into `call` and one set afterwards would recurse until the stack ran out;
	// the timestamp because a probe that FAILS clears the flag again, and
	// without a time beside it every subsequent call would re-probe — doubling
	// the traffic on the one session the rate limit is about.
	n.probed, n.lastProbe, n.lastSelf = true, n.now(), n.now()
	n.mu.Unlock()

	if _, err := n.SystemVersion(ctx); err != nil {
		n.mu.Lock()
		n.version, n.probed = "", false
		n.mu.Unlock()
		return
	}
	n.readSelf(ctx)
	n.loadMethods(ctx)
}

// readSelf learns which target account this add-on's own credential belongs to.
//
// Without it, the add-on's TrueNAS service account is just another row in
// `user.query`: it shows up in the unmanaged inventory, offering an operator
// the choice to adopt it — and, one confirmation later, to PURGE it. Deleting
// that account does not break a member's access, it deletes the credential
// Syndra authenticates with, and no operation afterwards can put it back.
//
// A read of the target's own opinion rather than a configured name, because a
// name in `.env` would be a second definition of an identity the API key
// already carries, and the two would disagree the first time a key was reissued
// against a different user.
//
// Non-fatal by design. Not knowing means the guards below refuse to vouch for
// anything, which is the safe direction: they only ever REMOVE an account from
// what an operator may act on.
func (n *NAS) readSelf(ctx context.Context) {
	var me struct {
		Name string `json:"pw_name"`
		UID  int64  `json:"pw_uid"`
	}
	if err := n.call(ctx, "auth.me", []any{}, &me); err != nil {
		log.Printf("[NAS] could not read this add-on's own account (auth.me): %v; "+
			"its TrueNAS account will appear as an ordinary unmanaged one", err)
		return
	}
	if strings.TrimSpace(me.Name) == "" {
		// No name is no answer, never a name to store: that would forget the
		// last known one. While none is known, ensureProbed asks again and
		// account.adopt refuses (adoptAccount).
		last, _, _ := n.Self()
		log.Printf("[NAS] auth.me named no account; keeping the last known one (%q)", last)
		return
	}
	n.mu.Lock()
	n.selfName, n.selfUID = me.Name, me.UID
	n.mu.Unlock()
}

// Self is the target account this add-on authenticates as, and whether it is
// known at all.
func (n *NAS) Self() (string, int64, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.selfName, n.selfUID, n.selfName != ""
}

// Probe forces a connection and reads what the gates depend on.
//
// Used at startup so `/capabilities` can answer with a version straight away.
// Not required for correctness — every call probes what it needs — which is why
// its failure is not fatal.
func (n *NAS) Probe(ctx context.Context) error {
	if _, err := n.session(ctx); err != nil {
		return err
	}
	n.ensureProbed(ctx)
	if n.Version() == "" {
		return fmt.Errorf("%w: the target did not answer system.version", ErrTargetUnreachable)
	}
	return nil
}

// recordFailureLocked counts a failed connection and opens the circuit at the
// threshold. Caller holds the lock.
//
// Rate limiting counts double — it is the target saying, in as many words, that
// the next attempt is the one that locks the account — so it opens the circuit
// immediately rather than after five more tries.
func (n *NAS) recordFailureLocked(err error) {
	// The breaker sees logins too, which reach here as the client's text and
	// not as an answer, so their rate-limit wording is read directly.
	if err != nil && rateLimitWording(err.Error()) {
		n.failures = breakerThreshold
	} else {
		n.failures++
	}
	if n.failures >= breakerThreshold {
		n.openUntil = n.now().Add(breakerCooldown)
	}
}

// CircuitOpen reports whether the breaker is holding, for `/health`. An add-on
// that is refusing its own calls must say so, or an operator sees an unreachable
// target and looks at the network.
func (n *NAS) CircuitOpen() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.now().Before(n.openUntil)
}

// lost is drop for a session c that went silent: the next dial waits out
// the reconnect floor, and every call until then answers ErrNotSent at once
// (reconnectCooldown). One critical section, and only while c is still the
// session: a session dialled since is not the silent one.
func (n *NAS) lost(c rpc) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.client == c {
		n.client = nil
		n.lastTry = n.now()
	}
	_ = c.Close()
}

// drop closes and forgets the session so the next call reconnects.
func (n *NAS) drop() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.client != nil {
		_ = n.client.Close()
		n.client = nil
	}
}

// call issues one READ. A method not in readMethods is refused before
// anything is sent: a write goes through `sendWrite`, which only the mutation
// log's seam calls (server.send), so no write reaches the NAS without its
// intent on disk first (5.3b). Listed rather than guessed from a name, so a
// method nobody listed fails closed instead of going out unlogged.
func (n *NAS) call(ctx context.Context, method string, params any, out any) error {
	if !readMethods[method] {
		return fmt.Errorf("%s is not a read this add-on makes; a write goes through the mutation log", method)
	}
	if err := unjudged(ctx, method); err != nil {
		return err
	}
	n.reads.Add(1)
	err := n.roundTrip(ctx, method, params, out)
	// A function the check judges (deps; never the check's own reads), served
	// on a version read and changed: the reply is unchecked
	// (design-version-check §6.1). A version not read is unread, 9d's.
	if _, judged := deps[method]; judged && err == nil && n.Version() != "" && n.verdictOf(method) == compat.Changed {
		noteUnchecked(ctx, method)
	}
	return err
}

// sendWrite issues one write. Only server.send calls it, inside server.mutate
// (TestEveryNASWriteGoesThroughTheSeam).
//
// A write's own reply that fails its strict decode is errAnswerUnusable: the
// write went out, so it is never answered as "nothing was sent"
// (unexpectedReply), and it may have landed (createAndConverge).
func (n *NAS) sendWrite(ctx context.Context, method string, params any, out any) error {
	err := n.roundTrip(ctx, method, params, out)
	if undecodable(err) {
		return fmt.Errorf("%w: %s", errAnswerUnusable, err.Error())
	}
	return err
}

// undecodable is a reply this add-on could not read: its strict decode
// failed, it carried no answer, or its envelope was unreadable.
func undecodable(err error) bool {
	return errors.As(err, new(*unexpectedReply)) || errors.Is(err, errNoAnswer) || errors.Is(err, errUnreadable)
}

// errNoAnswer is a reply with no result where one was wanted: a bare null,
// or nothing (design-version-check §5).
var errNoAnswer = errors.New("the target answered with neither a result nor an error")

// errUnreadable is an answer whose envelope could not be read at all, whatever
// was wanted: whether it was a result or a refusal is not known.
var errUnreadable = errors.New("the target's answer could not be read")

// errAnswerUnusable is a write that was sent and answered in a form this
// add-on does not know: it may have landed.
var errAnswerUnusable = errors.New("the write was sent and its answer could not be read")

// readMethods is every NAS method this add-on reads with.
var readMethods = map[string]bool{
	"alert.list": true, "audit.query": true, "auth.me": true, "core.get_methods": true,
	"filesystem.getacl": true, "filesystem.listdir": true, "filesystem.stat": true,
	"group.query": true, "pool.dataset.get_quota": true, "pool.dataset.query": true,
	"pool.query": true, "service.query": true, "sharing.smb.query": true,
	"system.info": true, "system.version": true, "user.query": true,
}

// roundTrip issues one JSON-RPC method and classifies the failure.
//
// The classification matters more than it looks: the backend's accounting
// distinguishes "nothing happened" from "it refused" from "we do not know", and
// collapsing them here would make that distinction a fiction one layer up.
func (n *NAS) roundTrip(ctx context.Context, method string, params any, out any) error {
	c, err := n.session(ctx)
	if err != nil {
		return err
	}
	n.ensureProbed(ctx)

	raw, err := n.invoke(ctx, c, method, params)
	if err != nil {
		return fmt.Errorf("%s: %w", method, n.classify(err))
	}
	n.mu.Lock()
	n.lastRead = n.now()
	n.mu.Unlock()

	result, refusal, err := splitEnvelope(raw)
	if err != nil {
		return fmt.Errorf("%s: %w: %w", method, errUnreadable, err)
	}
	if refusal != nil {
		// Checked before `out`, and independently of it. Every mutation on this
		// add-on passes out == nil, so a refusal noticed only when a result was
		// wanted would be a refusal never noticed at all — and `user.update`
		// answering "no" would be reported to the backend as applied.
		return fmt.Errorf("%s: %w (target error code %d)", method, n.classify(refusal), refusal.Code)
	}
	if out == nil {
		return nil
	}
	if len(result) == 0 || string(bytes.TrimSpace(result)) == "null" {
		// No answer at all (design-version-check §5), as decodeAnswer reads it.
		return fmt.Errorf("%s: %w", method, errNoAnswer)
	}
	return n.require(method, result, out)
}

// require is the strict decode of a reply, also of one read again into a
// second type (readACL): a reply that does not hold what out relies on is an
// unexpectedReply for method.
func (n *NAS) require(method string, raw json.RawMessage, out any) error {
	if err := compat.Require(raw, out); err != nil {
		if fe := (*compat.FieldError)(nil); errors.As(err, &fe) {
			return &unexpectedReply{method: method, field: fe.Field, problem: fe.Problem, verdict: n.verdictOf(method)}
		}
		return fmt.Errorf("%s: decode result: %w", method, err)
	}
	return nil
}

// unexpectedReply is a reply that failed its strict decode (compat.Require):
// TrueNAS answered method in a form this add-on does not know, field naming
// where (a JSON Pointer, "" for the whole reply). Before anything was sent it
// is TARGET_VERSION_UNSUPPORTED (writeUnsupported); once a write went out it
// is not (sendWrite, acted): the write happened (design-version-check §5).
type unexpectedReply struct {
	method, field, problem string
	verdict                compat.State
}

func (e *unexpectedReply) Error() string {
	return fmt.Sprintf("%s answered in a form this add-on does not know: %s", e.method,
		(&compat.FieldError{Field: e.field, Problem: e.problem}).Error())
}

// orZero is *p, or T's zero for a null: where a reply's null and its zero
// mean the same to this add-on.
func orZero[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// verdictOf is a method's verdict, for an unexpected reply's details and a
// read's unchecked note (call).
//
// ponytail: the old gate's whole-version answer (MajorSupported), as
// versionCheck gives it, unless report has the method; slice 9d fills report
// from the check in ensureProbed and deletes the old gate.
func (n *NAS) verdictOf(method string) compat.State {
	n.mu.Lock()
	v, judged := n.report[method]
	n.mu.Unlock()
	if judged {
		return v.State
	}
	if supported, _ := n.MajorSupported(); !supported {
		return compat.Changed
	}
	return compat.Unchanged
}

// invoke is the one place a request frame is written, in line (lineUp)
// and within the call's bound: callTimeout, or ctx's own (withCallLimit),
// cut to what is left of ctx's deadline. With no time left it sends nothing.
//
// A call that got no answer within its bound is asked about once: the same
// session gets a core.ping. An answer is a busy NAS, kept, and arms nothing
// (ErrBusy); none is silence, and only silence arms the reconnect floor
// (lost). A busy NAS is not an outage; only silence is.
func (n *NAS) invoke(ctx context.Context, c rpc, method string, params any) (json.RawMessage, error) {
	if err := n.lineUp(ctx); err != nil {
		return nil, err
	}
	defer n.leave()
	limit := n.callWithin
	if l, ok := ctx.Value(callLimitKey{}).(time.Duration); ok {
		limit = l
	}
	secs := seconds(ctx, limit)
	if secs < 1 {
		return nil, fmt.Errorf("%w: %w: no time left to ask %s", ErrNotSent, ErrBusy, method)
	}
	began := time.Now()
	raw, err := c.Call(method, secs, params)
	if err == nil || time.Since(began) < time.Duration(secs)*time.Second {
		return raw, err
	}
	if method != "core.ping" {
		switch asked, answered := n.ping(ctx, c); {
		case answered:
			return nil, fmt.Errorf("%w: no answer in time from a NAS that answers core.ping: %w", ErrBusy, err)
		case !asked:
			return raw, err // no time to tell busy from silent: dropped, not lost
		}
	}
	n.lost(c)
	return raw, err
}

// classify is classifyNASError plus the bookkeeping each outcome implies, for
// a failure on the shared session: a transport error or an answered refusal.
func (n *NAS) classify(err error) error {
	switch {
	case errors.Is(err, ErrNotSent):
		return err // nothing went out: the session is as it was
	case errors.Is(err, ErrBusy):
		// Sent, and the session answered its ping: kept. Unreachable for this
		// call (a write behind it may have landed), and busy.
		return fmt.Errorf("%w: %w", ErrTargetUnreachable, ErrBusy)
	}
	classified := classifyNASError(err)
	switch classified {
	case ErrTargetUnreachable:
		// A dead socket must not be reused for the next call, or every
		// subsequent one fails on a connection nothing will reopen.
		n.drop()
	case ErrRateLimited:
		// Backpressure still counts, answered or not: the next reconnect is
		// what would trip the lockout, and the breaker has to be holding
		// before that reconnect is attempted.
		n.mu.Lock()
		n.recordFailureLocked(err)
		n.mu.Unlock()
		n.drop()
	}
	return classified
}

// rpcError is a JSON-RPC error member.
//
// Its message is deliberately never propagated. `user.update({password})` puts
// a member's credential in the call's own parameters, and the middleware's
// error text is the likeliest place for one to be echoed back — so what leaves
// this file is a classification and a numeric code, which is the guarantee
// every caller's "the target's own text never reaches here" comment rests on.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	// Data carries the middleware's structured complaint, kept raw and read
	// one key at a time (dataKey): its form varies with the refusal, and a
	// refusal in an odd form is still a refusal, never an unreadable answer.
	// Only the field paths in `extra` and the `errname` are ever read.
	Data json.RawMessage `json:"data"`
}

// dataKey decodes Data's key into out, reporting whether it could: a Data
// that is no object, or a key in another form, reads as absent.
func (e *rpcError) dataKey(key string, out any) bool {
	var data map[string]json.RawMessage
	return json.Unmarshal(e.Data, &data) == nil && data[key] != nil && json.Unmarshal(data[key], out) == nil
}

// errname is the errno's symbolic name ("ENOENT"). An identifier the
// middleware sets from a fixed table, never free text, so it may be read
// where the message may not.
func (e *rpcError) errname() string {
	var name string
	e.dataKey("errname", &name)
	return name
}

// validationFields returns the field PATHS a refusal named, and nothing else.
//
// The paths, never the messages. A message is free text the middleware built,
// and `user.update({password})` puts a member's credential in the parameters of
// the very call most likely to produce one — which is why this file's rule is
// that the target's own text does not leave it. A path like
// `user_create.password` is structural: it names a field of the REQUEST SCHEMA,
// it cannot contain a value, and it is the entire difference between "the
// target refused the call (target error code -32602)" and knowing that the
// payload is missing a password.
//
// That difference was an afternoon: account creation had never worked against
// any release, and the add-on reported only the numeric code while the target
// had been saying `user_create.password: Password is required` all along.
func (e *rpcError) validationFields() []string {
	// `extra` is `[["user_create.password", "Password is required", 22], ...]`
	// on a validation refusal, and something else entirely on anything else.
	var extra []json.RawMessage
	e.dataKey("extra", &extra)
	var out []string
	for _, raw := range extra {
		// Each entry is a positional array whose first element is the path.
		var entry []json.RawMessage
		if err := json.Unmarshal(raw, &entry); err != nil || len(entry) == 0 {
			continue
		}
		var field string
		if err := json.Unmarshal(entry[0], &field); err != nil {
			continue
		}
		if field = strings.TrimSpace(field); field == "" {
			continue
		}
		// Belt and braces: a path is an identifier chain. Anything carrying a
		// space, a quote or a non-ASCII byte is not one, and is dropped rather
		// than forwarded on the assumption that it must be.
		if !fieldPath.MatchString(field) {
			continue
		}
		out = append(out, field)
	}
	return out
}

// fieldPath is what a schema path looks like and nothing wider.
var fieldPath = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]{1,120}$`)

func (e *rpcError) Error() string { return e.Message }

// jsonrpcEnvelope is what the client's `Call` actually returns.
//
// Not the result — the WHOLE message. `Call` forwards the raw frame the
// listener read and reports err == nil for a frame carrying an `error` member,
// so decoding its return straight into a caller's type reads the envelope's
// keys as the result's, and a refusal reads as a success.
type jsonrpcEnvelope struct {
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

// splitEnvelope separates the result from the refusal.
func splitEnvelope(raw json.RawMessage) (json.RawMessage, *rpcError, error) {
	var env jsonrpcEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, nil, fmt.Errorf("decode response envelope: %w", err)
	}
	if env.Error != nil {
		return nil, env.Error, nil
	}
	return env.Result, nil, nil
}

// callOnce issues one call on a session that is not the shared one.
//
// The purge runs on a credential injected for that single call, so it has no
// NAS to route through — and it is the one operation that cannot be undone,
// which makes reading its refusal the least optional of all of them.
func callOnce(ctx context.Context, c rpc, method string, params any) error {
	secs := seconds(ctx, callTimeout)
	if secs < 1 {
		return fmt.Errorf("%s: %w: no time left to ask", method, ErrNotSent)
	}
	raw, err := c.Call(method, secs, params)
	if err != nil {
		return fmt.Errorf("%s: %w", method, classifyNASError(err))
	}
	_, refusal, err := splitEnvelope(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if refusal != nil {
		classified := classifyNASError(refusal)
		if fields := refusal.validationFields(); len(fields) > 0 {
			return fmt.Errorf("%s: %w (target error code %d, rejected: %s)",
				method, classified, refusal.Code, strings.Join(fields, ", "))
		}
		return fmt.Errorf("%s: %w (target error code %d)", method, classified, refusal.Code)
	}
	return nil
}

// classifyNASError is the one place a NAS failure is classified: the shared
// session (NAS.classify), the purge's own (callOnce), the ping and the breaker
// all read it, and a write's log result and its reply follow from it
// (resultOf, statusFor, failedWrite).
//
// A refusal is an ANSWER: an error member the target sent back (*rpcError,
// out of splitEnvelope), and nothing else is. Every other failure is the wire
// (the client's "call timed out", a reset, a closed socket), which after a
// request went out proves nothing about whether the target acted on it: it is
// ErrTargetUnreachable, a write's result is unknown, and the reply says "may
// have acted". Read the other way round, as this once did, a timeout matched
// no word on its list and fell to "refused", and a write that may have landed
// was recorded as failed.
//
// Whether the NAS answered is decided first, so no wording can turn a failure
// with no answer (a write that may have landed) into a refusal. Text is then
// matched for rate limiting only, in an answer's message, because the client
// carries no code for it (a login turned away is read by recordFailureLocked).
func classifyNASError(err error) error {
	var answer *rpcError
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &answer):
		return ErrTargetUnreachable
	case rateLimitWording(err.Error()):
		return ErrRateLimited
	case answer.errname() == "ENOENT":
		return ErrNoSuchPath
	default:
		return ErrTargetRefused
	}
}

// rateLimitWording is how the target says it is rate-limiting.
func rateLimitWording(text string) bool {
	text = strings.ToLower(text)
	return strings.Contains(text, "rate limit") || strings.Contains(text, "too many")
}

// SystemVersion reads and caches the target's version.
func (n *NAS) SystemVersion(ctx context.Context) (string, error) {
	var v string
	if err := n.call(ctx, "system.version", []any{}, &v); err != nil {
		return "", err
	}
	n.mu.Lock()
	n.version, n.versionAt = v, n.now()
	n.mu.Unlock()
	return v, nil
}

// Version returns the last observed version, or "" if never read.
func (n *NAS) Version() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.version
}

// LastRead is when the NAS last answered. It is what `/health` reports and what
// tells an operator "not seen since Tuesday" from "seen a minute ago".
func (n *NAS) LastRead() time.Time {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lastRead
}

// MethodPresent reports whether the target exposes a method.
//
// Read once per connection from `core.get_methods` and cached, because it is a
// fact about a release rather than a moment — and because asking per call would
// spend a round trip through a rate-limited session to learn something that
// cannot change until the NAS is upgraded.
//
// Unknown is treated as PRESENT. A target that will not enumerate its methods
// is not a target with none, and declaring every operation unavailable on the
// strength of one failed read would withdraw the whole surface during an
// outage — the same mistake as concluding an absence from a read that could not
// happen.
func (n *NAS) MethodPresent(method string) bool {
	n.mu.Lock()
	known := n.methods
	n.mu.Unlock()
	if known == nil {
		return true
	}
	return known[method]
}

// loadMethods reads the target's method list. Best-effort by construction: a
// failure leaves the cache nil, which reads as "everything present".
func (n *NAS) loadMethods(ctx context.Context) {
	var listing map[string]json.RawMessage
	if err := n.call(ctx, "core.get_methods", []any{}, &listing); err != nil {
		return
	}
	known := make(map[string]bool, len(listing))
	for name := range listing {
		known[name] = true
	}
	n.mu.Lock()
	n.methods = known
	n.mu.Unlock()
}

// MajorSupported reports whether the observed version is one this add-on has
// been tested against.
//
// An untested major refuses MUTATIONS and keeps serving reads. Refusing reads
// too would make the backend record the target as unreconciled, which says
// "we cannot see it" when the truth is "we can see it and will not write to
// it" — different problems with different fixes.
func (n *NAS) MajorSupported() (bool, string) {
	v := n.Version()
	if v == "" {
		return false, "the target version has not been read yet"
	}
	major := majorOf(v)
	if !n.supportedMajs[major] {
		return false, fmt.Sprintf("TrueNAS %s is outside the tested range for this add-on", major)
	}
	return true, ""
}

// majorOf takes the `YY.MM` of a TrueNAS version string, which is what its
// release line is named by.
//
// It searches for the release number rather than assuming the string starts
// with it, because TrueNAS does not: a real 25.10 answers `system.version` with
// **`TrueNAS-25.10.5`**, and older SCALE releases answered `TrueNAS-SCALE-24.04.0`.
// Splitting on "." from the left yielded `TrueNAS-25.10`, which matches no entry
// in TRUENAS_SUPPORTED_MAJORS — so the add-on refused every mutation against a
// version it explicitly supports, and reported the reason as "outside the tested
// range" while naming a major nobody had ever written down.
//
// Found on the first connection to a real NAS. Nothing could have found it
// earlier: the recorded fixture carried a bare `25.04.2.1`, so the parser and
// the fake agreed with each other and the target was the only thing that
// disagreed.
func majorOf(version string) string {
	if m := releaseNumber.FindString(version); m != "" {
		return m
	}
	// No YY.MM anywhere: hand back what was read, so the refusal quotes the
	// target's own answer rather than an empty string.
	return strings.TrimSpace(version)
}

// releaseNumber is the first `N.N` in a version string. Anchored on digits
// rather than on any prefix, because the prefixes are the part that varies
// between products and releases.
//
// Not `\d{2}\.\d{2}`: that reads SCALE's YY.MM and silently fails to match
// CORE's `TrueNAS-13.0-U6`, which would hand the whole string back to the
// supported-majors gate and have it refuse "TrueNAS-13.0-U6" instead of "13.0".
// CORE is out of scope for this add-on either way — but a refusal that names the
// release is a refusal an operator can act on, and one that quotes a blob is not.
var releaseNumber = regexp.MustCompile(`\d+\.\d+`)

// dialTrueNAS is the real dialer: one WebSocket, authenticated by API key.
//
// `auth.login_with_api_key` under the hood — a user-linked key whose privileges
// come from the linked user's group. The add-on's identity is a dedicated local
// user granted `ACCOUNT_WRITE` and `SYSTEM_AUDIT_READ` and nothing more.
//
// That is not a capability separation for deletion, and this comment claimed it
// was. TrueNAS requires `ACCOUNT_WRITE` for `user.delete` and has no narrower
// role, so the standing key CAN delete an account; what the separate injected
// credential buys is that no delete travels on the long-lived session and each
// one is attributable to a key issued for that single call. The mechanism is
// unchanged — the reason given for it was wrong, which is the more expensive
// kind of wrong, because a reason is what stops the next person checking.
func dialTrueNAS(url, apiKey string, verifyTLS bool) dialer {
	return func() (rpc, error) {
		c, err := truenas.NewClient(url, verifyTLS)
		if err != nil {
			return nil, err
		}
		// Username and password empty: the three-argument Login uses the key
		// when one is given, and sending a blank password beside it would be a
		// credential-shaped value in a call that does not want one.
		if err := c.Login("", "", apiKey); err != nil {
			_ = c.Close()
			return nil, err
		}
		return c, nil
	}
}

// keepBusy is sentinel, still busy when err was (ErrBusy): a caller that
// answers with a sentinel in place of the NAS's text keeps the one fact
// TARGET_BUSY is answered from.
func keepBusy(err, sentinel error) error {
	if errors.Is(err, ErrBusy) {
		return fmt.Errorf("%w: %w", sentinel, ErrBusy)
	}
	return sentinel
}

// readBeforeWrite is a read's failure as the write waiting on it answers it.
// No write has been sent yet, so a read that could not reach the NAS, even
// one whose request went out on a session that then died, leaves nothing
// sent: ErrNotSent, which lets the write answer TARGET_UNREACHABLE
// (TARGET_BUSY when the read was busy).
func readBeforeWrite(err error) error {
	if errors.Is(err, ErrTargetUnreachable) && !errors.Is(err, ErrNotSent) {
		return fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	return err
}
