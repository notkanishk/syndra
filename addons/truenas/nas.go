package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"regexp"
	"slices"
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
	// probeCooldown is the first wait before an incomplete probe is tried again
	// on a LIVE session, doubling to probeCap (design-version-check §8).
	//
	// An incomplete probe must be retried: a target that answers
	// `core.get_methods` a minute later should not need a reconnect to be
	// usable. But retried on every call it doubles the traffic on the one
	// rate-limited session this whole design is built around, against a target
	// that answers everything else and refuses or lacks that one method. So the
	// probe waits, and the wait grows while the NAS keeps failing it.
	probeCooldown = 30 * time.Second
	// probeCap is the longest wait between tries, and the Retry-After of a
	// version hold (versionHoldRetryAfter): a hold ends on a new connection or
	// a new add-on, not sooner, so the backend asks again at this pace.
	probeCap = 10 * time.Minute
	// methodsCallLimit bounds each of the version check's own calls, on a
	// context detached from the request's, so a request's short budget never
	// cuts the check short. Slice 9a measured `core.get_methods` per service on
	// 25.10.7 at 0.08 s at most (`pool.dataset`, 342 KB); the unfiltered call
	// took 1.10 s, which is why the check asks per service.
	methodsCallLimit = 5 * time.Second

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

	// version is read once per connection (ensureProbed).
	version string
	// selfName and selfUID are the target account this add-on's API key belongs
	// to, read from `auth.me`. Held so the add-on can refuse to hand its own
	// credential's account to an operator as something to adopt or delete.
	selfName string
	selfUID  int64
	// probing is closed when the probe in progress ends; nil when none is.
	// probeDue is when an incomplete probe may be tried again, zero on a
	// connection not yet probed; probeWait is the wait it last set, doubling
	// to probeCap (design-version-check §8).
	probing   chan struct{}
	probeDue  time.Time
	probeWait time.Duration
	// conns counts the connections made, so a probe knows whether the one
	// it read on is still the session (an rpc may not be comparable).
	conns uint64

	lastRead time.Time
	now      func() time.Time

	// failures and openUntil are the breaker. Held here rather than in their
	// own type because they guard exactly one thing — this session — and a
	// breaker that could be shared would be a breaker somebody shares.
	failures  int
	openUntil time.Time

	// report is the version check's verdict per function (compat.Check), nil
	// while unread: swapped in whole by ensureProbed, and set back to nil by a
	// new connection, under mu (design-version-check §3).
	report compat.Report
	// checkedAt is when the methods report was checked from were read:
	// version_check.checked_at. A change to the records does not move it.
	checkedAt time.Time
	// methods is the method list report was checked from, nil while unread,
	// and observed the functions' own records of misbehaviour (held.go):
	// report is Check of the two, re-run whenever observed changes (observe).
	// holds is every record as observed last took them, so health reads the
	// records and the verdict they made under one lock (versionCheck).
	methods  map[string]json.RawMessage
	observed []compat.Observed
	holds    []Hold
	// onVersion runs once a probe has read the version and before it checks
	// the methods: a connect on another version deletes the records
	// (design-version-check §12.4). Nil: nothing to settle.
	onVersion func(version string)
}

func newNAS(dial dialer) *NAS {
	return &NAS{dial: dial, now: time.Now, line: make(chan struct{}, 1),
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

// session returns a live client and the count of its connection (conns),
// connecting if needed. Both are read under one lock, so a reconnect after
// it returns cannot pair this client with the next connection's count.
//
// The cooldown is checked before dialling rather than after failing, so a burst
// of calls during an outage costs one login attempt rather than one each. This
// is the whole defence against the ten-minute lockout.
func (n *NAS) session(ctx context.Context) (rpc, uint64, error) {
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
			return nil, 0, fmt.Errorf("%w: %w: no session within the request's time", ErrNotSent, ErrBusy)
		}
		n.mu.Lock()
	}
	if n.client != nil {
		if n.now().Sub(n.lastRead) < idleProbeAfter {
			return n.client, n.conns, nil
		}
		c, live := n.client, false
		var inLine error
		n.offLock(func() { live, inLine = n.proven(ctx, c) })
		if inLine != nil {
			return nil, 0, inLine
		}
		// Re-checked: a call that failed while the lock was off may have
		// dropped and closed c, and a closed client is not a live one.
		if live && n.client == c {
			n.lastRead = n.now()
			return c, n.conns, nil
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
		return nil, 0, fmt.Errorf("%w: the circuit is open until %s",
			ErrNotSent, n.openUntil.UTC().Format(time.RFC3339))
	}
	if since := n.now().Sub(n.lastTry); since < n.floor {
		return nil, 0, fmt.Errorf("%w: waiting out the reconnect cooldown", ErrNotSent)
	}
	if d, ok := ctx.Deadline(); ok && time.Until(d) < n.dialWithin {
		// Too little of the request's time is left for a dial in full: not
		// tried, so nothing is counted and the floor is not armed. A dial cut
		// short would fail on our clock, not the NAS's, and read as an outage.
		return nil, 0, fmt.Errorf("%w: %w: too little time left to connect", ErrNotSent, ErrBusy)
	}

	var c rpc
	var err error
	n.offLock(func() { c, err = dialBounded(ctx, n.dial, n.dialWithin) })
	if err != nil {
		// Only a dial that really failed, within its full bound or on a
		// network error, arms the floor.
		n.lastTry = n.now()
		n.recordFailureLocked(err)
		return nil, 0, fmt.Errorf("%w: %v", ErrNotSent, err)
	}
	// A successful login clears the count outright rather than decrementing it.
	// The failure this guards is a burst, so one working connection means the
	// burst is over.
	n.failures, n.openUntil = 0, time.Time{}
	// A new connection probes immediately: the wait exists to bound retries
	// on a live session, not to delay the first read on a fresh one. It starts
	// unread, so no call on it is judged by the last connection's report: a
	// reconnect may land on an upgraded NAS (design-version-check §3).
	n.client, n.report, n.methods, n.probeDue, n.probeWait = c, nil, nil, time.Time{}, 0
	n.conns++
	// A login is an interaction. Without this the connection reads as idle from
	// the moment it opens, and the probe fires in front of the very first call
	// on a socket that was established microseconds earlier.
	n.lastRead = n.now()
	return c, n.conns, nil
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

// ensureProbed runs the version check once per connection: the version, the
// add-on's own account, and the report (design-version-check §3, §8).
//
// Per connection rather than once per process. TrueNAS cannot change version
// without dropping the session, so per connection is exactly "on version
// change", and an add-on that came up while its NAS was down checks as soon
// as it can reach it.
//
// One retry branch for an incomplete probe: connected, and the version, the
// self-account or the report still unknown, the next call after the wait asks
// for whichever is missing, once each. The wait starts at probeCooldown and
// doubles to probeCap; a new connection resets it.
//
// The probe runs detached from the request that started it, on its own bounds
// (checkCtx), and every caller waits for it within its own time: a request's
// short budget never cuts the check short, and a slow `core.get_methods`
// still lands its report for the calls after it. A caller whose time ends
// first goes on unread, and answers busy (ready).
func (n *NAS) ensureProbed(ctx context.Context) {
	if ctx.Value(checkKey{}) != nil {
		return // the probe's own calls
	}
	n.mu.Lock()
	done, unread := n.probing, n.report == nil
	if done == nil {
		first := n.probeDue.IsZero()
		if n.client == nil || n.now().Before(n.probeDue) ||
			(!first && n.version != "" && n.selfName != "" && n.report != nil) {
			n.mu.Unlock()
			return
		}
		done = make(chan struct{})
		n.probing = done
		go n.probe(done, n.conns, first || n.version == "", first || n.selfName == "", unread)
	}
	n.mu.Unlock()
	if !unread {
		return // only the self-account is asked again: nothing waits on it
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// probe is one try of the check on connection conn, asking for what is
// missing. A failed version read stops it there: the rest would be judged
// against a NAS that did not answer.
func (n *NAS) probe(done chan struct{}, conn uint64, needVersion, needSelf, needReport bool) {
	versionRead := !needVersion
	if needVersion {
		ctx, cancel := n.checkCtx()
		_, err := n.SystemVersion(ctx)
		cancel()
		versionRead = err == nil
	}
	if versionRead && needSelf {
		ctx, cancel := n.checkCtx()
		n.readSelf(ctx)
		cancel()
	}
	var methods map[string]json.RawMessage
	if versionRead && needReport {
		methods = n.checkMethods()
	}
	if methods != nil && n.onVersion != nil {
		n.onVersion(n.Version())
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	n.probing = nil
	close(done)
	if n.conns != conn || n.client == nil {
		// Reconnected (or dropped) meanwhile: what was read belongs to the old
		// connection, and the new one starts unread and probes afresh.
		return
	}
	if methods != nil {
		n.methods = methods
		n.report, n.checkedAt = compat.Check(baselines, deps, methods, n.observed), n.now()
	}
	if !versionRead {
		n.version = ""
	}
	if versionRead && n.selfName != "" && n.report != nil {
		n.probeDue = n.now() // complete: not zero, so not probed again on this connection
		return
	}
	n.probeWait = min(max(2*n.probeWait, probeCooldown), probeCap)
	n.probeDue = n.now().Add(n.probeWait)
}

// checkKey marks the probe's own calls, which must not wait for the probe.
type checkKey struct{}

// checkCtx is the context of one of the check's own calls, detached from any
// request: the call is bounded by methodsCallLimit (or the session's own
// bound, if shorter), and its wait for the line by as long again.
func (n *NAS) checkCtx() (context.Context, context.CancelFunc) {
	limit := min(methodsCallLimit, n.callWithin)
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), checkKey{}, true), 2*limit)
	return withCallLimit(ctx, limit), cancel
}

// checkServices are the services the check asks `core.get_methods` about, one
// call each (its `service` filter): every service a method in deps belongs to.
// One unfiltered call rebuilds every schema on the NAS while holding the line
// (design §8; 9a measured 1.10 s against 0.08 s for the largest service).
var checkServices = func() []string {
	var out []string
	for name := range deps {
		out = append(out, name[:strings.LastIndex(name, ".")])
	}
	slices.Sort(out)
	return slices.Compact(out)
}()

// checkMethods asks the NAS for its methods, per service, for checking against
// the shipped captures. Nil when any service could not be read: the whole
// report stays unread (design §8).
func (n *NAS) checkMethods() map[string]json.RawMessage {
	methods := map[string]json.RawMessage{}
	for _, service := range checkServices {
		var listing map[string]json.RawMessage
		mctx, cancel := n.checkCtx()
		err := n.call(mctx, "core.get_methods", []any{service}, &listing)
		cancel()
		if err != nil {
			log.Printf("[NAS] the version check could not read %s's methods: %v", service, err)
			return nil
		}
		maps.Copy(methods, listing)
	}
	return methods
}

// observe takes the records as they now stand (held.go). When the functions'
// own records changed, it re-runs the check with them (design-version-check
// §12.2), so Stopped moves with them. checked_at stays: it dates the schemas'
// read, and no schema was read. While unread, the next probe takes them. A
// record for one account stops no function.
func (n *NAS) observe(holds []Hold) {
	var observed []compat.Observed
	for _, h := range holds {
		if !h.Narrowed {
			observed = append(observed, compat.Observed{Method: h.Function})
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.holds = holds
	if slices.Equal(observed, n.observed) {
		return
	}
	n.observed = observed
	if n.methods != nil {
		n.report = compat.Check(baselines, deps, n.methods, observed)
	}
}

// baselines are the captures shipped in the binary. Unreadable is a build
// fault, and the add-on refuses to start (design §8).
var baselines = func() []compat.Baseline {
	b, err := compat.Baselines()
	if err != nil {
		panic("the shipped TrueNAS captures are unreadable: " + err.Error())
	}
	return b
}()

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
	if _, _, err := n.session(ctx); err != nil {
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
	conn, err := n.roundTrip(ctx, method, params, out)
	// A function the check does not judge unchanged: the reply is unchecked
	// (design-version-check §6.1). Failing closed: a session that reconnected
	// since the read went out has a report that is not the read's own
	// connection's, so the read is marked whatever that report says.
	if err == nil && !checksOwn[method] && (n.reconnectedSince(conn) || n.verdictOf(method) != compat.Unchanged) {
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
	_, err := n.roundTrip(ctx, method, params, out)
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

// roundTrip issues one JSON-RPC method and classifies the failure. It
// returns the count of the connection it went out on (conns), for call.
//
// The classification matters more than it looks: the backend's accounting
// distinguishes "nothing happened" from "it refused" from "we do not know", and
// collapsing them here would make that distinction a fiction one layer up.
func (n *NAS) roundTrip(ctx context.Context, method string, params any, out any) (uint64, error) {
	c, conn, err := n.session(ctx)
	if err != nil {
		return 0, err
	}
	n.ensureProbed(ctx)
	if err := n.ready(method); err != nil {
		return 0, fmt.Errorf("%s: %w", method, err)
	}

	raw, err := n.invoke(ctx, c, method, params)
	if err != nil {
		return conn, fmt.Errorf("%s: %w", method, n.classify(err))
	}
	n.mu.Lock()
	n.lastRead = n.now()
	n.mu.Unlock()

	result, refusal, err := splitEnvelope(raw)
	if err != nil {
		return conn, fmt.Errorf("%s: %w: %w", method, errUnreadable, err)
	}
	if refusal != nil {
		// Checked before `out`, and independently of it. Every mutation on this
		// add-on passes out == nil, so a refusal noticed only when a result was
		// wanted would be a refusal never noticed at all — and `user.update`
		// answering "no" would be reported to the backend as applied.
		return conn, fmt.Errorf("%s: %w (target error code %d)", method, n.classify(refusal), refusal.Code)
	}
	if out == nil {
		return conn, nil
	}
	if len(result) == 0 || string(bytes.TrimSpace(result)) == "null" {
		// No answer at all (design-version-check §5), as decodeAnswer reads it.
		return conn, fmt.Errorf("%s: %w", method, errNoAnswer)
	}
	return conn, n.require(method, result, out)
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

// reconnectedSince is whether the session is no longer connection conn.
func (n *NAS) reconnectedSince(conn uint64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.conns != conn
}

// verdictOf is a method's verdict in the report: unread while there is none,
// and unchanged for a method the check does not judge (the check's own reads).
func (n *NAS) verdictOf(method string) compat.State { return n.verdict(method).State }

// verdict is method's whole verdict: unread while there is no report, and
// unchanged for a method the check does not judge.
func (n *NAS) verdict(method string) compat.Verdict {
	return verdictIn(n.snapshot().report, method)
}

// snap is one snapshot of the version check (snapshot): the report, the
// version and time it was checked on, the records it was checked with
// (observe), and, while there is no report, why a call waits (unread).
type snap struct {
	report  compat.Report
	version string
	at      time.Time
	holds   []Hold
	unread  error
}

// snapshot is the version check, read together under one lock, so nothing
// that reads it (gate, unavailable, versionCheck) sees a report and records
// from two different moments.
func (n *NAS) snapshot() snap {
	n.mu.Lock()
	defer n.mu.Unlock()
	return snap{report: n.report, version: n.version, at: n.checkedAt.UTC(), holds: n.holds, unread: n.unread()}
}

// verdictIn is method's verdict in report (verdict).
func verdictIn(report compat.Report, method string) compat.Verdict {
	if report == nil {
		return compat.Verdict{State: compat.Unread}
	}
	if v, judged := report[method]; judged {
		return v
	}
	return compat.Verdict{State: compat.Unchanged}
}

// checksOwn are the version check's own calls: the only ones answered while
// the report is unread.
var checksOwn = map[string]bool{"system.version": true, "auth.me": true, "core.get_methods": true}

// ready is whether method may go out on this connection, after ensureProbed,
// before anything is sent (design-version-check §6.2, §3).
//
// While the report is unread, every call but the check's own answers busy
// (notReady), with the wait until the check's next try. A write's own
// verdict is read here too, so a session that reconnected onto a changed
// version since the route's gate sends nothing (versionHeld). The schema
// only: a write's records are server.admit's, read from the store, which
// sendWrite's one caller (send) always asks first.
func (n *NAS) ready(method string) error {
	if checksOwn[method] {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.unread(); err != nil {
		return err
	}
	if v := n.report[method]; !readMethods[method] && v.State != compat.Unchanged {
		held := &versionHeld{version: n.version, verdict: compat.Unchanged}
		held.add(method, v)
		return held
	}
	return nil
}

// unread is why a call waits while the report is unread, nil once it is
// read; n.mu held (ready, snapshot). A check that lost the session is the NAS
// down, and the outage answers as it does without a check (design-version-
// check §8); else busy (notReady), with the wait until the check's next try.
func (n *NAS) unread() error {
	switch {
	case n.report != nil:
		return nil
	case n.client == nil:
		return fmt.Errorf("%w: the session was lost before the version check answered", ErrNotSent)
	case n.probing != nil:
		return notReady{busyRetryAfter}
	}
	return notReady{max(1, int(math.Ceil(n.probeDue.Sub(n.now()).Seconds())))}
}

// notReady is a call made before the version check has answered: busy, and
// nothing was sent. RetryAfter is the seconds until the check's next try.
type notReady struct{ retryAfter int }

func (e notReady) Error() string {
	return fmt.Sprintf("the add-on has not finished checking the NAS's functions; it checks again in %d s", e.retryAfter)
}

func (notReady) Unwrap() []error { return []error{ErrNotSent, ErrBusy} }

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
// which makes reading its refusal the least optional of all of them. out, when
// not nil, takes the result (the purge's own version check).
func callOnce(ctx context.Context, c rpc, method string, params any, out any) error {
	secs := seconds(ctx, callTimeout)
	if secs < 1 {
		return fmt.Errorf("%s: %w: no time left to ask", method, ErrNotSent)
	}
	raw, err := c.Call(method, secs, params)
	if err != nil {
		return fmt.Errorf("%s: %w", method, classifyNASError(err))
	}
	result, refusal, err := splitEnvelope(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if refusal == nil && out != nil {
		if len(result) == 0 || string(bytes.TrimSpace(result)) == "null" {
			return fmt.Errorf("%s: %w", method, errNoAnswer)
		}
		return json.Unmarshal(result, out)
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
	n.version = v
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
