package addons

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// verifySignature is an INDEPENDENT implementation of the check an add-on
// performs. Deliberately not calling ComputeSignature: a verifier built from
// the producer proves the producer agrees with itself, which is the one thing
// that was never in doubt.
func verifySignature(header, method, path string, body, key []byte, tolerance time.Duration, now time.Time) error {
	var ts int64
	var sig []byte
	for _, pair := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			return fmt.Errorf("malformed pair %q", pair)
		}
		switch k {
		case "t":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return fmt.Errorf("bad timestamp: %w", err)
			}
			ts = n
		case "v1":
			b, err := hex.DecodeString(v)
			if err != nil {
				return fmt.Errorf("bad signature hex: %w", err)
			}
			sig = b
		}
	}
	if ts == 0 || sig == nil {
		return errors.New("header missing t= or v1=")
	}
	skew := now.Sub(time.Unix(ts, 0))
	if skew < 0 {
		skew = -skew
	}
	if skew > tolerance {
		return errors.New("timestamp outside tolerance")
	}
	mac := hmac.New(sha256.New, key)
	// The request line is inside the MAC as well as the body: the operation
	// name lives in the path and in nothing else, and an empty-bodied GET
	// signed without it has a MAC that is a function of the timestamp alone.
	mac.Write([]byte(strconv.FormatInt(ts, 10) + "." + method + "." + path + "."))
	mac.Write(body)
	if !hmac.Equal(mac.Sum(nil), sig) {
		return errors.New("signature does not match")
	}
	return nil
}

// signedAddon wires a target at srv whose signing key is DERIVED from the
// deployment secret. Tests that check what the add-on receives take the same
// secret and derive the key the same way, so a change to the derivation breaks
// them together rather than leaving the fake agreeing with itself.
func signedAddon(t *testing.T, srvURL, secret string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "truenas.key")
	writeFile(t, path, []byte(secret))
	installAddon(t, Registration{
		Target: "truenas", BaseURL: srvURL,
		Secret: []byte(secret), SecretPath: path,
	}, goodManifest())
	// An add-on that says whose accounts are whose, as every test before 7t-3
	// assumed; the outdated cases say otherwise (Outdated).
	a, err := Get("truenas")
	if err != nil {
		t.Fatal(err)
	}
	a.attribution.Store(attributionSaid)
}

// signingKeyFor is what the add-on side of a test must use to verify.
func signingKeyFor(t *testing.T, secret, target string) []byte {
	t.Helper()
	k, err := deriveHMACKey([]byte(secret), target)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// passwordSet builds a dispatch that already satisfies backend policy's
// parameter schema, since almost no test here is about the schema. A nil
// argument means "valid, uninteresting" rather than "absent": password.set
// declares one required string, and an absent one is now a refusal.
var recordSeq atomic.Int64

func passwordSet(params map[string]any) CallRequest {
	if params == nil {
		params = map[string]any{"password": "a-value"}
	}
	return CallRequest{
		Target:    "truenas",
		Operation: "password.set",
		// Constructed directly because this file is in the package. No caller
		// outside it can do this, which is the entire point of the type.
		// A fresh record id per call, as a real dispatch has: each attempt
		// commits its own row, and a record authorises exactly one dispatch.
		Record:      OperationRecord(fmt.Sprintf("rec-%04d", recordSeq.Add(1)), "truenas", "password.set", "user-42"),
		Subject:     "user-42",
		PlanID:      "plan-0001",
		Fingerprint: "sha256:abc",
		Params:      params,
	}
}

// withCallTimeout shortens the dispatch bound so a timeout test costs
// milliseconds.
func withCallTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	saved := callTimeout
	callTimeout = d
	t.Cleanup(func() { callTimeout = saved })
}

func withBreaker(t *testing.T, threshold int, cooldown time.Duration) {
	t.Helper()
	st, sc := breakerThreshold, breakerCooldown
	breakerThreshold, breakerCooldown = threshold, cooldown
	t.Cleanup(func() { breakerThreshold, breakerCooldown = st, sc })
}

// 2.5 — every mutating call carries the operation id, the record id, the plan
// id, and the fingerprint, and carries them INSIDE the signed body rather than
// beside it.
func TestCallCarriesPlanFingerprintAndOperationIdUnderSignature(t *testing.T) {
	const secret = "a-test-deployment-secret"
	// Derived, not handed over: the add-on side of this test must compute the
	// key the same way the backend does, or the two fakes agree with each other
	// and neither notices a change to the derivation.
	key := signingKeyFor(t, secret, "truenas")
	var (
		mu   sync.Mutex
		env  callEnvelope
		sigE error
		seen bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		seen = true
		sigE = verifySignature(r.Header.Get(SignatureHeader), r.Method, r.URL.Path, body, key, time.Minute, time.Now())
		_ = json.Unmarshal(body, &env)
		answered(w)
	}))
	defer srv.Close()

	signedAddon(t, srv.URL, secret)
	req := passwordSet(map[string]any{"password": "hunter2"})
	resp := Call(context.Background(), req)

	if resp.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome = %s (err %v), want succeeded", resp.Outcome, resp.Err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !seen {
		t.Fatal("add-on never received the call")
	}
	if sigE != nil {
		t.Fatalf("add-on could not verify the signature: %v", sigE)
	}
	if env.Operation != "password.set" || env.CallID != req.Record.CallID() ||
		env.PlanID != "plan-0001" || env.Fingerprint != "sha256:abc" || env.Subject != "user-42" {
		t.Fatalf("envelope lost binding fields: %+v", env)
	}
	if env.CallID == "" {
		t.Fatal("the record id must travel as the deduplication key")
	}
	if env.ContractVersion != ContractVersion {
		t.Fatalf("envelope contract version = %d, want %d", env.ContractVersion, ContractVersion)
	}
}

// 2.36 — the signature binds the body AND the timestamp. A signature that
// covered neither would be a shared secret with extra steps: it would prove who
// called and nothing about what they asked or when.
func TestSignatureBindsBodyAndTimestamp(t *testing.T) {
	const secret = "a-test-deployment-secret"
	// Derived, not handed over: the add-on side of this test must compute the
	// key the same way the backend does, or the two fakes agree with each other
	// and neither notices a change to the derivation.
	key := signingKeyFor(t, secret, "truenas")
	var (
		mu     sync.Mutex
		header string
		body   []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		header, body = r.Header.Get(SignatureHeader), b
		mu.Unlock()
		answered(w)
	}))
	defer srv.Close()

	signedAddon(t, srv.URL, secret)
	if resp := Call(context.Background(), passwordSet(map[string]any{"password": "hunter2"})); resp.Outcome != OutcomeSucceeded {
		t.Fatalf("setup call failed: %s %v", resp.Outcome, resp.Err)
	}

	mu.Lock()
	defer mu.Unlock()
	now := time.Now()
	if err := verifySignature(header, http.MethodPost, "/operations/password.set", body, key, time.Minute, now); err != nil {
		t.Fatalf("captured signature should verify as sent: %v", err)
	}

	t.Run("a different body under the same signature is refused", func(t *testing.T) {
		tampered := append([]byte(nil), body...)
		tampered = []byte(strings.Replace(string(tampered), "user-42", "user-99", 1))
		if len(tampered) != len(body) {
			t.Fatal("test built a tampered body of a different length; the point is content, not length")
		}
		if err := verifySignature(header, http.MethodPost, "/operations/password.set", tampered, key, time.Minute, now); err == nil {
			t.Fatal("a rewritten subject verified under the original signature")
		}
	})

	t.Run("a stretched timestamp is refused", func(t *testing.T) {
		// Take the same v1 and claim it was issued an hour later, the move that
		// extends a captured call's life.
		_, v1, _ := strings.Cut(header, ",")
		stretched := fmt.Sprintf("t=%d,%s", now.Add(time.Hour).Unix(), v1)
		if err := verifySignature(stretched, http.MethodPost, "/operations/password.set", body, key, 2*time.Hour, now.Add(time.Hour)); err == nil {
			t.Fatal("a signature verified under a timestamp it was not computed over")
		}
	})

	t.Run("the header is not a reusable constant", func(t *testing.T) {
		// A bare shared secret would produce the same header every time and
		// replay forever. This one must not.
		second := ComputeSignature(now.Add(time.Second), http.MethodPost, "/operations/password.set", body, key)
		if second == header {
			t.Fatal("two calls at different times produced an identical credential")
		}
	})
}

// 2.35, 2.36 — the backend pins the key derived from the deployment secret.
// Its own client is admitted; anything else is refused by the handshake, before
// any handler runs and before any body is written.
//
// The last part is the property the whole design turns on. The request body
// carries declared secret_params — a member's plaintext credential, and on the
// purge path an elevated target credential — so an on-path attacker that could
// complete the handshake would read them even though the request is signed.
func TestThePinAdmitsTheRealAddOnAndRefusesEveryoneElse(t *testing.T) {
	const secret = "the-deployment-secret-for-truenas"
	var handled atomic.Int32
	count := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handled.Add(1)
		answered(w)
	})

	t.Run("the add-on derived from the same secret is admitted", func(t *testing.T) {
		d := serveDerived(t, secret, "truenas", count)
		installAddon(t, d.registration(t, "truenas"), goodManifest())
		resp := Call(context.Background(), passwordSet(map[string]any{"password": "hunter2"}))
		if resp.Outcome != OutcomeSucceeded {
			t.Fatalf("outcome = %s (err %v), want succeeded", resp.Outcome, resp.Err)
		}
	})

	t.Run("a peer derived from a different secret is refused", func(t *testing.T) {
		d := serveDerived(t, "an-entirely-different-secret", "truenas", count)
		before := handled.Load()
		r := d.registration(t, "truenas")
		// The deployment is configured with the real secret; the peer is not.
		r.Secret = []byte(secret)
		r.SecretPath = ""
		installAddon(t, r, goodManifest())

		resp := Call(context.Background(), passwordSet(map[string]any{"password": "hunter2"}))
		if resp.Outcome == OutcomeSucceeded {
			t.Fatal("a peer that does not hold the deployment secret was accepted")
		}
		if handled.Load() != before {
			t.Fatal("the body reached a peer the pin should have refused")
		}
		// Unreached, not indeterminate: the handshake fails before the request
		// is written, so nothing can have happened at the target.
		if resp.Outcome != OutcomeUnreached {
			t.Errorf("outcome = %s, want unreached: the pin fails before any body is sent", resp.Outcome)
		}
	})

	t.Run("the same secret under a different target name is refused", func(t *testing.T) {
		// The salt is the target name, so an add-on whose ADDON_TARGET does not
		// match derives a different key from the same secret. This is a real
		// misconfiguration, and it must fail closed rather than quietly.
		d := serveDerived(t, secret, "unifi", count)
		before := handled.Load()
		r := d.registration(t, "truenas")
		r.Secret = []byte(secret)
		r.SecretPath = ""
		installAddon(t, r, goodManifest())

		if resp := Call(context.Background(), passwordSet(map[string]any{"password": "hunter2"})); resp.Outcome == OutcomeSucceeded {
			t.Fatal("a peer salted with another target name was accepted")
		}
		if handled.Load() != before {
			t.Fatal("the body reached a peer whose target name did not match")
		}
	})
}

// 2.6 — each failure mode maps to exactly one outcome, and none of them maps to
// success. The table is the contract: a future status code added to
// classifyStatus has to declare which of the three non-success meanings it has.
func TestFailureModesMapToTheirOutcome(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		want        Outcome
		terminal    bool
		retryable   bool
		description string
	}{
		{"applied", 200, OutcomeSucceeded, true, false, "the add-on acted and said so"},
		{"validation refusal", 400, OutcomeRejected, true, false, "it refused and did not act"},
		{"not found on a feature's route", 404, OutcomeUnreached, false, true,
			"the add-on no longer serves the feature: nothing was done, and the manifest is read again (design §11)"},
		{"forbidden", 403, OutcomeRejected, true, false, "deterministic"},
		{"backpressure", 429, OutcomeUnreached, false, true, "explicitly did not act, expects to be asked again"},
		{"request timeout", 408, OutcomeIndeterminate, false, false, "may have arrived"},
		{"server error", 500, OutcomeIndeterminate, false, false, "may have acted before failing"},
		{"bad gateway", 502, OutcomeIndeterminate, false, false, "may have acted"},
		// No Retry-After: an add-on that fell over may have got halfway.
		{"service unavailable", 503, OutcomeIndeterminate, false, false, "may have acted before failing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == http.StatusOK {
					answered(w)
					return
				}
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			signedAddon(t, srv.URL, "a-test-secret")
			withBreaker(t, 1000, time.Minute) // not the subject here

			resp := Call(context.Background(), passwordSet(nil))
			if resp.Outcome != tc.want {
				t.Fatalf("%d -> %s, want %s (%s)", tc.status, resp.Outcome, tc.want, tc.description)
			}
			if resp.Outcome.Terminal() != tc.terminal {
				t.Fatalf("%s terminal = %t, want %t", resp.Outcome, resp.Outcome.Terminal(), tc.terminal)
			}
			if resp.Outcome.Retryable() != tc.retryable {
				t.Fatalf("%s retryable = %t, want %t", resp.Outcome, resp.Outcome.Retryable(), tc.retryable)
			}
			if tc.want != OutcomeSucceeded && resp.Err == nil {
				t.Fatal("a non-success outcome carried no error to explain it")
			}
		})
	}
}

// 2.6 — unreachable means nothing happened. That is the only outcome safe to
// retry, and getting it wrong in either direction is a real failure: too
// generous duplicates a mutation, too strict abandons a queued row.
func TestUnreachableAddonIsUnreachedAndRetryable(t *testing.T) {
	// A port nothing is listening on: closed immediately at dial.
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()

	signedAddon(t, url, "a-test-secret")
	resp := Call(context.Background(), passwordSet(nil))
	if resp.Outcome != OutcomeUnreached {
		t.Fatalf("outcome = %s (err %v), want unreached", resp.Outcome, resp.Err)
	}
	if !resp.Outcome.Retryable() {
		t.Fatal("a call that never reached the add-on must be safe to retry")
	}
}

// 2.6 — a timeout is NOT a failure. The add-on may have applied the change and
// lost the answer, so reporting this as failed would invite a retry that
// duplicates a mutation, and reporting it as succeeded would be a lie.
func TestTimeoutIsIndeterminateNotFailed(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		answered(w)
	}))
	defer func() { close(release); srv.Close() }()

	signedAddon(t, srv.URL, "a-test-secret")
	withCallTimeout(t, 50*time.Millisecond)

	resp := Call(context.Background(), passwordSet(nil))
	if resp.Outcome != OutcomeIndeterminate {
		t.Fatalf("outcome = %s, want indeterminate", resp.Outcome)
	}
	if resp.Outcome.Terminal() {
		t.Fatal("indeterminate must not settle the call")
	}
	if resp.Outcome.Retryable() {
		t.Fatal("a call that may have been applied must never be auto-retried")
	}
}

// 2.5 — the breaker stops the backend spending a timeout per queued row against
// a target that is down, and an open circuit dispatches nothing at all.
func TestCircuitOpensAndRefusesWithoutDispatching(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 3, 30*time.Second)
	clock := withTestClock(t, time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC))

	for i := 0; i < 3; i++ {
		if resp := Call(context.Background(), passwordSet(nil)); resp.Outcome != OutcomeIndeterminate {
			t.Fatalf("call %d outcome = %s, want indeterminate", i, resp.Outcome)
		}
	}
	if hits.Load() != 3 {
		t.Fatalf("dispatched %d times before the threshold, want 3", hits.Load())
	}

	resp := Call(context.Background(), passwordSet(nil))
	if resp.Outcome != OutcomeUnreached {
		t.Fatalf("open circuit outcome = %s, want unreached", resp.Outcome)
	}
	if !errors.Is(resp.Err, ErrCircuitOpen) {
		t.Fatalf("err = %v, want ErrCircuitOpen", resp.Err)
	}
	if hits.Load() != 3 {
		t.Fatalf("the open circuit still dispatched (%d hits)", hits.Load())
	}

	a, _ := Get("truenas")
	if !a.CircuitOpen() {
		t.Fatal("CircuitOpen must report what the dispatch path just enforced")
	}

	clock.advance(31 * time.Second)
	if a.CircuitOpen() {
		t.Fatal("the circuit must reopen for a probe once the cooldown elapses")
	}
	if resp := Call(context.Background(), passwordSet(nil)); resp.Outcome != OutcomeIndeterminate {
		t.Fatalf("probe outcome = %s, want indeterminate", resp.Outcome)
	}
	if hits.Load() != 4 {
		t.Fatalf("the cooldown did not let exactly one probe through: %d hits", hits.Load())
	}
	if !a.CircuitOpen() {
		t.Fatal("a failed probe must re-open the circuit immediately, not restart the count")
	}
}

// 2.5 — a rejection is a HEALTHY add-on saying no. If 4xx tripped the breaker,
// one operator submitting one malformed request repeatedly would take the whole
// target offline for everybody.
func TestRejectionsDoNotOpenTheCircuit(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 3, 30*time.Second)

	for i := 0; i < 10; i++ {
		if resp := Call(context.Background(), passwordSet(nil)); resp.Outcome != OutcomeRejected {
			t.Fatalf("call %d outcome = %s, want rejected", i, resp.Outcome)
		}
	}
	if hits.Load() != 10 {
		t.Fatalf("dispatched %d of 10 — a rejection opened the circuit", hits.Load())
	}
	a, _ := Get("truenas")
	if a.CircuitOpen() {
		t.Fatal("a target answering 400 is up, and the circuit must say so")
	}
}

// 2.5 — a success clears the count, so a target that flaps and recovers does
// not accumulate its way to an outage over a day.
func TestSuccessClosesTheCircuit(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		answered(w)
	}))
	defer srv.Close()

	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 3, 30*time.Second)
	clock := withTestClock(t, time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC))

	for i := 0; i < 3; i++ {
		Call(context.Background(), passwordSet(nil))
	}
	a, _ := Get("truenas")
	if !a.CircuitOpen() {
		t.Fatal("three failures should have opened the circuit")
	}

	fail.Store(false)
	clock.advance(31 * time.Second)
	if resp := Call(context.Background(), passwordSet(nil)); resp.Outcome != OutcomeSucceeded {
		t.Fatalf("recovery probe outcome = %s", resp.Outcome)
	}
	if a.CircuitOpen() {
		t.Fatal("a successful probe must close the circuit outright")
	}

	// And the count is genuinely zero, not merely below the threshold: two more
	// failures must not be enough to re-open it.
	fail.Store(true)
	for i := 0; i < 2; i++ {
		Call(context.Background(), passwordSet(nil))
	}
	if a.CircuitOpen() {
		t.Fatal("the failure count survived a success")
	}
}

// 2.13 — a dispatch without an operation record is a mutation nothing in the
// database knows was attempted. The transport refuses it structurally rather
// than trusting every future caller to remember.
func TestDispatchWithoutAnOperationRecordIsRefused(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		answered(w)
	}))
	defer srv.Close()

	signedAddon(t, srv.URL, "a-test-secret")
	req := passwordSet(nil)
	req.Record = DispatchRecord{}

	resp := Call(context.Background(), req)
	if !errors.Is(resp.Err, ErrNoCallRecord) {
		t.Fatalf("err = %v, want ErrNoCallRecord", resp.Err)
	}
	if resp.Outcome != OutcomeUnreached {
		t.Fatalf("outcome = %s, want unreached — nothing was dispatched", resp.Outcome)
	}
	if hits.Load() != 0 {
		t.Fatal("a call with no operation record reached the add-on")
	}
}

// 2.4, 2.5 — the callability gate runs before the network, so an operation the
// effective set does not offer costs nothing and tells the add-on nothing.
func TestUncallableOperationNeverReachesTheNetwork(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		answered(w)
	}))
	defer srv.Close()

	signedAddon(t, srv.URL, "a-test-secret")

	req := passwordSet(nil)
	req.Operation = "account.purge" // in policy, absent from this manifest
	resp := Call(context.Background(), req)
	if !errors.Is(resp.Err, ErrUnknownOperation) {
		t.Fatalf("err = %v, want ErrUnknownOperation", resp.Err)
	}
	if hits.Load() != 0 {
		t.Fatal("an uncallable operation was dispatched anyway")
	}

	req.Target = "nosuchtarget"
	if resp := Call(context.Background(), req); !errors.Is(resp.Err, ErrNotRegistered) {
		t.Fatalf("err = %v, want ErrNotRegistered", resp.Err)
	}
	if hits.Load() != 0 {
		t.Fatal("an unregistered target was dispatched to")
	}
}

// 2.6 — the sweep the whole outcome type exists for: across every failure mode
// there is exactly one path to "succeeded", and it requires a 2xx the backend
// actually read.
func TestNoFailureModeIsSilentSuccess(t *testing.T) {
	withBreaker(t, 1000, time.Minute)

	t.Run("a truncated 2xx body is not a success", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "128")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"partial":`))
			// Hijack and close mid-body so the read fails after the status line.
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, err := hj.Hijack()
				if err == nil {
					_ = conn.Close()
				}
			}
		}))
		defer srv.Close()
		signedAddon(t, srv.URL, "a-test-secret")
		resp := Call(context.Background(), passwordSet(nil))
		if resp.Outcome == OutcomeSucceeded {
			t.Fatal("a 2xx whose body was cut off was reported as success")
		}
	})

	t.Run("an already-cancelled context dispatches nothing", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			answered(w)
		}))
		defer srv.Close()
		signedAddon(t, srv.URL, "a-test-secret")

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		resp := Call(ctx, passwordSet(nil))
		if resp.Outcome != OutcomeUnreached {
			t.Fatalf("outcome = %s, want unreached", resp.Outcome)
		}
		if hits.Load() != 0 {
			t.Fatal("a cancelled context still dispatched")
		}
	})
}

// 2.5, 2.35 — the manifest read is authenticated too. A capability set read
// over an unauthenticated channel is one an on-path attacker can edit, and
// capability is what the backend then decides against.
func TestManifestReadIsAuthenticated(t *testing.T) {
	const secret = "a-manifest-test-secret"
	key := signingKeyFor(t, secret, "truenas")
	var (
		mu     sync.Mutex
		sigErr error
		saw    bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		saw = true
		sigErr = verifySignature(r.Header.Get(SignatureHeader), r.Method, r.URL.Path, body, key, time.Minute, time.Now())
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(goodManifest())
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "truenas.key")
	writeFile(t, path, []byte(secret))
	resetRegistry(t)
	registryMu.Lock()
	registry = map[string]*Addon{"truenas": {Registration: Registration{
		Target: "truenas", BaseURL: srv.URL, Secret: []byte(secret), SecretPath: path,
	}}}
	registryMu.Unlock()

	if err := Refresh(context.Background(), "truenas"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !saw {
		t.Fatal("the manifest was never requested")
	}
	if sigErr != nil {
		t.Fatalf("the manifest read carried no valid signature: %v", sigErr)
	}
}

// 2.35 — an http:// base URL means no handshake, which means the client
// certificate is never presented and the private CA is never consulted. The
// registration would report auth=mtls with nothing authenticating the
// connection: the same wrong mental model an incomplete certificate triple
// creates, reached through a URL scheme instead.
func TestNonHTTPSBaseURLDoesNotRegister(t *testing.T) {
	cases := []struct {
		name, url string
	}{
		{"plain http", "http://addon-truenas:8090"},
		{"no scheme at all", "addon-truenas:8090"},
		{"scheme with no host", "https://"},
		{"not a URL", "://nonsense"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetRegistry(t)
			withEnv(t, map[string]string{
				"ADDON_TARGETS":             "truenas",
				"ADDON_TRUENAS_BASE_URL":    tc.url,
				"ADDON_TRUENAS_CLIENT_CERT": "/run/secrets/c.crt",
				"ADDON_TRUENAS_CLIENT_KEY":  "/run/secrets/c.key",
				"ADDON_TRUENAS_CA_CERT":     "/run/secrets/ca.crt",
			})
			withTargetRegistry(t, &fakeTargetRegistry{})
			if err := Init(context.Background()); err != nil {
				t.Fatalf("Init: %v", err)
			}
			if got := Registered(); len(got) != 0 {
				t.Fatalf("%q registered despite not being https: %+v", tc.url, got)
			}
		})
	}

	t.Run("https registers", func(t *testing.T) {
		registerTrueNAS(t)
		if len(Registered()) != 1 {
			t.Fatal("the https case must still register, or this guard rejects everything")
		}
	})
}

// 2.6 — io.LimitReader signals its limit with EOF, not an error, so a body
// larger than the bound reads back as a clean short body. Without an explicit
// overflow check an oversized 2xx is reported as success, which is exactly the
// silent-success this outcome type exists to prevent.
func TestOversizedResponseIsNotASuccess(t *testing.T) {
	oversized := bytes.Repeat([]byte("a"), maxResponseBytes+64)

	t.Run("an oversized 2xx is indeterminate", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(oversized)
		}))
		defer srv.Close()
		signedAddon(t, srv.URL, "a-test-secret")
		withBreaker(t, 1000, time.Minute)

		resp := Call(context.Background(), passwordSet(nil))
		if resp.Outcome != OutcomeIndeterminate {
			t.Fatalf("outcome = %s, want indeterminate — the body was not read whole", resp.Outcome)
		}
		if len(resp.Body) > maxResponseBytes {
			t.Fatalf("body of %d bytes exceeds the bound", len(resp.Body))
		}
	})

	t.Run("an oversized refusal stays a refusal", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write(oversized)
		}))
		defer srv.Close()
		signedAddon(t, srv.URL, "a-test-secret")
		withBreaker(t, 1000, time.Minute)

		// A 4xx is decided by its status. Reclassifying it because the
		// diagnostic body was long would turn a deterministic refusal into a
		// row that never settles.
		resp := Call(context.Background(), passwordSet(nil))
		if resp.Outcome != OutcomeRejected {
			t.Fatalf("outcome = %s, want rejected", resp.Outcome)
		}
		if resp.Err == nil || !strings.Contains(resp.Err.Error(), "exceeding") {
			t.Fatalf("the truncation went unrecorded: %v", resp.Err)
		}
	})

	t.Run("an oversized manifest is refused rather than parsed", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(oversized)
		}))
		defer srv.Close()
		resetRegistry(t)
		registryMu.Lock()
		registry = map[string]*Addon{"truenas": {Registration: Registration{
			Target: "truenas", BaseURL: srv.URL, Secret: []byte("a-secret"),
		}}}
		registryMu.Unlock()

		if err := Refresh(context.Background(), "truenas"); err == nil {
			t.Fatal("an oversized capability response was accepted")
		}
	})
}

// 2.35 — signing a request says nothing about the response, so the add-on is
// verified as well as authenticated. The anchor used to be a private CA; it is
// now the derived key, which is a stronger question asked of the same peer:
// not "did some authority vouch for this name" but "do you hold the deployment
// secret".
//
// Without it a forged 2xx is recorded as a completed mutation, and a member's
// credential is written to whatever answered.
func TestASignedCallStillVerifiesTheAddOn(t *testing.T) {
	const secret = "the-deployment-secret-for-truenas"

	t.Run("the add-on holding the secret is accepted", func(t *testing.T) {
		d := serveDerived(t, secret, "truenas", nil)
		installAddon(t, d.registration(t, "truenas"), goodManifest())
		if resp := Call(context.Background(), passwordSet(nil)); resp.Outcome != OutcomeSucceeded {
			t.Fatalf("outcome = %s (err %v), want succeeded", resp.Outcome, resp.Err)
		}
	})

	t.Run("an impostor is refused however well-formed its certificate", func(t *testing.T) {
		impostor := serveDerived(t, "a-secret-the-deployment-never-had", "truenas", nil)
		r := impostor.registration(t, "truenas")
		r.Secret, r.SecretPath = []byte(secret), ""
		installAddon(t, r, goodManifest())

		if resp := Call(context.Background(), passwordSet(nil)); resp.Outcome == OutcomeSucceeded {
			t.Fatal("a signed call trusted a peer that does not hold the deployment secret")
		}
	})
}

// 2.35 — an add-on's response never redirects the backend. Go follows redirects
// by default and re-sends the body on 307/308, and it strips Authorization and
// Cookie across hosts but not a custom header — so a compromised add-on could
// have the whole secret-bearing POST replayed to a host of its choosing, signed
// and therefore authenticated to that host. The final 2xx would then classify as
// success while the registered target never acted.
func TestARedirectIsRefusedAndNeverReplaysTheBody(t *testing.T) {
	var (
		secondHits atomic.Int32
		secondBody atomic.Value
	)
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
		b, _ := io.ReadAll(r.Body)
		secondBody.Store(string(b))
		answered(w)
	}))
	defer second.Close()

	for _, code := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect, http.StatusFound} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			secondHits.Store(0)
			first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, second.URL+r.URL.Path, code)
			}))
			defer first.Close()

			signedAddon(t, first.URL, "a-test-secret")
			withBreaker(t, 1000, time.Minute)

			resp := Call(context.Background(), passwordSet(map[string]any{"password": theSecret}))
			if resp.Outcome == OutcomeSucceeded {
				t.Fatal("a redirect was followed and its 2xx reported as a completed mutation")
			}
			if resp.Outcome != OutcomeRejected {
				t.Fatalf("outcome = %s, want rejected — the registered target did not act", resp.Outcome)
			}
			if resp.Status != code {
				t.Fatalf("status = %d, want the redirect %d surfaced rather than swallowed", resp.Status, code)
			}
			if secondHits.Load() != 0 {
				t.Fatalf("the redirect target received %d request(s)", secondHits.Load())
			}
			if body, _ := secondBody.Load().(string); strings.Contains(body, theSecret) {
				t.Fatal("the secret-bearing body was replayed to a second host")
			}
			if resp.Err == nil || !strings.Contains(resp.Err.Error(), "redirect") {
				t.Fatalf("the refusal did not name its cause: %v", resp.Err)
			}
		})
	}

	t.Run("the capability read does not follow one either", func(t *testing.T) {
		secondHits.Store(0)
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, second.URL+r.URL.Path, http.StatusTemporaryRedirect)
		}))
		defer first.Close()

		resetRegistry(t)
		registryMu.Lock()
		registry = map[string]*Addon{"truenas": {Registration: Registration{
			Target: "truenas", BaseURL: first.URL, Secret: []byte("a-test-secret"),
		}}}
		registryMu.Unlock()

		if err := Refresh(context.Background(), "truenas"); err == nil {
			t.Fatal("a redirected capability read was accepted")
		}
		if secondHits.Load() != 0 {
			t.Fatal("the capability read followed a redirect to another host")
		}
	})
}

// 2.41/2.42 — a lifecycle refusal accounts as queued, never as failed.
//
// A refusal is a terminal-looking response, and treating it as one would mean a
// deliberate maintenance window converted every pending change into a failed
// row — manufacturing exactly the false finality the queued accounting exists
// to prevent, during the window when an operator is least able to notice.
//
// Contract 2 detects it by its code alone (design §11), and classifies the
// refusals of the request's SHAPE as unreached: none of them is the target
// refusing the change, so none may become target_refused.
func TestALifecycleRefusalIsQueuedAndLeavesTheTargetHealthy(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		code      string
		want      Outcome
		lifecycle bool
		shape     bool
		why       string
	}{
		{"draining", http.StatusServiceUnavailable, "LIFECYCLE_REFUSAL", OutcomeUnreached, true, false,
			"the add-on declined before doing anything, so the row stays queued and resumes"},
		{"a target the add-on cannot reach", http.StatusServiceUnavailable, "TARGET_UNREACHABLE", OutcomeUnreached, false, false,
			"nothing was done and it is asked again; it is not a maintenance window"},
		{"a busy target", http.StatusServiceUnavailable, "TARGET_BUSY", OutcomeUnreached, false, false,
			"nothing was sent and it is asked again; a busy queue is not an outage"},
		{"the target changed while it was read", http.StatusServiceUnavailable, "TARGET_CHANGED", OutcomeUnreached, false, false,
			"nothing was judged or sent; it is asked again, never parked as possibly acted"},
		{"the add-on behind its app", http.StatusServiceUnavailable, "TARGET_VERSION_UNSUPPORTED", OutcomeUnreached, false, false,
			"nothing was sent; it waits for the add-on update, never parked as possibly acted, never a shape refusal"},
		{"an add-on that fell over", http.StatusServiceUnavailable, "APPLY_FAILED", OutcomeIndeterminate, false, false,
			"a 5xx that is not a refusal by code is a service that may have got halfway"},
		{"a 503 with no code", http.StatusServiceUnavailable, "", OutcomeIndeterminate, false, false,
			"nothing names it a refusal, so it may have got halfway"},
		{"another contract", http.StatusUnprocessableEntity, "CONTRACT_VERSION_MISMATCH", OutcomeUnreached, false, true,
			"refused for its shape before anything was done: a rollback, never the target refusing"},
		{"a field it does not know", http.StatusBadRequest, "UNKNOWN_REQUEST_FIELD", OutcomeUnreached, false, true,
			"refused for its shape before anything was done"},
		{"the same call running", http.StatusConflict, "CALL_IN_PROGRESS", OutcomeUnreached, false, false,
			"this copy did nothing; the running one answers"},
		{"a missing subject", http.StatusBadRequest, "BAD_REQUEST", OutcomeRejected, false, false,
			"a malformed row stays rejected, or it would requeue for ever"},
		{"the add-on refusing function.retry", http.StatusConflict, "OPERATION_FAILED", OutcomeRejected, false, false,
			"nothing stopped to try: refused, so Try again answers RETRY_REFUSED, never unsent"},
		{"an ordinary refusal", http.StatusUnprocessableEntity, "APPLY_BLOCKED", OutcomeRejected, false, false,
			"a 4xx is a healthy add-on saying no, and it is terminal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, lifecycle, shape := classifyStatus(tc.status, tc.code)
			if got != tc.want || lifecycle != tc.lifecycle || shape != tc.shape {
				t.Errorf("classify(%d, %s) = %s lifecycle=%t shape=%t, want %s %t %t — %s",
					tc.status, tc.code, got, lifecycle, shape, tc.want, tc.lifecycle, tc.shape, tc.why)
			}
		})
	}
}

// The body, not just the classifier. Asserted end to end because that is where
// the distinction is actually made: a unit test on classifyStatus passes a code
// somebody chose, and the bug worth catching is the transport deciding it from
// nothing. A contract-2 add-on names it in its problem; a contract-1 add-on
// (rolled back) in `error`, read for classification only; and a Retry-After
// header no longer makes a 503 a maintenance window.
func TestOnlyALifecycleRefusalByCodeIsALifecycleRefusal(t *testing.T) {
	for _, tc := range []struct {
		name, body, retryAfter string
		want                   Outcome
		lifecycle              bool
		why                    string
	}{
		{"draining", `{"type":"urn:syndra:addon:error:LIFECYCLE_REFUSAL","title":"Lifecycle refusal","status":503,"code":"LIFECYCLE_REFUSAL","retry":"retry_after","lifecycle":"draining"}`, "30", OutcomeUnreached, true,
			"a deliberate refusal declines before doing anything, so the row stays queued"},
		{"draining, said by a contract-1 add-on", `{"error":"LIFECYCLE_REFUSAL","lifecycle":"draining"}`, "30", OutcomeUnreached, true,
			"a rolled-back add-on's refusal is still a refusal, never in doubt"},
		{"unreachable, with Retry-After", `{"type":"urn:syndra:addon:error:TARGET_UNREACHABLE","title":"Target unreachable","status":503,"code":"TARGET_UNREACHABLE","retry":"retry_after"}`, "30", OutcomeUnreached, false,
			"the target is down; the add-on is not in a maintenance window"},
		{"the target changed mid-read", `{"type":"urn:syndra:addon:error:TARGET_CHANGED","title":"Target changed","status":503,"code":"TARGET_CHANGED","retry":"retry_after","detail":"TrueNAS changed while Syndra was reading it. Try again."}`, "2", OutcomeUnreached, false,
			"nothing was judged or sent: an operation to try again, never one that may have acted"},
		{"fell over", ``, "30", OutcomeIndeterminate, false,
			"a 5xx that names no refusal is a service that may have got halfway, Retry-After or not"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			signedAddon(t, srv.URL, "a-test-secret")
			withBreaker(t, 1000, time.Minute)

			resp := Call(context.Background(), passwordSet(nil))
			if resp.Outcome != tc.want {
				t.Errorf("outcome = %s, want %s — %s", resp.Outcome, tc.want, tc.why)
			}
			if resp.LifecycleRefusal != tc.lifecycle {
				t.Errorf("lifecycle = %t, want %t", resp.LifecycleRefusal, tc.lifecycle)
			}
			if resp.Outcome.Retryable() != (tc.want == OutcomeUnreached) {
				t.Errorf("only what did nothing is safe to send again: retryable=%t", resp.Outcome.Retryable())
			}
		})
	}
}

// The breaker is a health signal. A draining add-on is healthy and answering,
// and tripping on a maintenance window would report it as unreachable —
// replacing a state an operator set on purpose with one they did not.
func TestTheBreakerIgnoresALifecycleRefusal(t *testing.T) {
	b := &breaker{}
	now := time.Now()
	for range breakerThreshold + 2 {
		b.record(now, CallResponse{Outcome: OutcomeUnreached, Status: 503, LifecycleRefusal: true})
	}
	if !b.allow(now) {
		t.Fatal("a maintenance window must not take the target offline for everybody")
	}
	// And a real outage still does.
	for range breakerThreshold {
		b.record(now, CallResponse{Outcome: OutcomeUnreached})
	}
	if b.allow(now) {
		t.Fatal("a genuine outage must still open the circuit")
	}
}

// The entitlement leg of the transport. Separate from `Call` because an apply
// carries no secret and needs no durable record — but it shares the breaker,
// the authentication and the four outcomes, and each of those is asserted here
// rather than assumed from the other leg.
func TestApplyRefusesWithoutADeduplicationToken(t *testing.T) {
	var reached bool
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()
	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 1000, time.Minute)

	resp := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "sub-1"})
	if resp.Outcome != OutcomeUnreached || !errors.Is(resp.Err, ErrNoCallRecord) {
		t.Fatalf("want an unreached refusal, got %s / %v", resp.Outcome, resp.Err)
	}
	// The design leans on the call id being universal: §16 declines a nonce
	// store because it already prevents replay, and that only holds if nothing
	// dispatches without one.
	if reached {
		t.Fatal("nothing may be sent without a deduplication token")
	}
}

// An apply the add-on answers 503 TARGET_CHANGED sent nothing: unreached and retryable, so the
// outbox keeps it queued, never indeterminate (in doubt) or unconfirmed.
func TestAnApplyAnsweredTargetChangedIsUnreached(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"type":"urn:syndra:addon:error:TARGET_CHANGED","title":"Target changed","status":503,"code":"TARGET_CHANGED","retry":"retry_after","detail":"TrueNAS changed while Syndra was reading it. Try again."}`))
	}))
	defer srv.Close()
	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 1000, time.Minute)

	out := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "sub-1", CallID: "c1", Fingerprint: "fp-1"})
	if out.Outcome != OutcomeUnreached || !out.Outcome.Retryable() || out.Code != CodeTargetChanged {
		t.Fatalf("want unreached, retryable, code %s; got %s retryable=%t code %q", CodeTargetChanged, out.Outcome, out.Outcome.Retryable(), out.Code)
	}
}

func TestApplyConsultsTheBreakerBeforeSending(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 1, time.Hour)

	req := ApplyRequest{Target: "truenas", Subject: "sub-1", CallID: "c1", Fingerprint: "fp-1"}
	if out := Apply(context.Background(), req); out.Outcome == OutcomeSucceeded {
		t.Fatal("the first call must fail")
	}
	before := calls

	second := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "sub-1", CallID: "c2", Fingerprint: "fp-1"})
	if !errors.Is(second.Err, ErrCircuitOpen) {
		t.Fatalf("want the circuit refusing, got %v", second.Err)
	}
	if calls != before {
		t.Fatal("an open circuit must cost no request")
	}
}

// A 2xx whose body will not decode is not a success the backend can record: the
// add-on acted and did not say what it did, which is the definition of
// indeterminate.
func TestAnUndecodableApplySuccessIsIndeterminate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`not json at all`))
	}))
	defer srv.Close()
	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 1000, time.Minute)

	resp := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "sub-1", CallID: "c1", Fingerprint: "fp-1"})
	if resp.Outcome != OutcomeIndeterminate {
		t.Fatalf("want indeterminate, got %s", resp.Outcome)
	}
	if resp.Err == nil {
		t.Error("and it must say why")
	}
}

// A refusal that arrives as a 2xx (an older add-on image replayed a remembered
// refusal as a 200) changed nothing and must not be recorded as a convergence.
func TestABlockedEffectOnA2xxIsRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"effect":"blocked","detail":"An account named charlotte already exists."}`))
	}))
	defer srv.Close()
	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 1000, time.Minute)

	resp := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "sub-1", CallID: "c1", Fingerprint: "fp-1"})
	if resp.Outcome != OutcomeRejected || resp.Err == nil {
		t.Fatalf("want rejected with a reason, got %s / %v", resp.Outcome, resp.Err)
	}
}

// The activity report says when the add-on cut it short.
func TestActivityCarriesTheTruncatedFlag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"outcome":"succeeded","result":{"events":[],"uncovered":[],"truncated":true,"taken_at":"2026-11-10T09:30:00Z","current":true}}`))
	}))
	defer srv.Close()
	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 1000, time.Minute)

	report := Activity(context.Background(), "truenas", "sub-1", "sub-1", "", false)
	if report.Outcome != OutcomeSucceeded || !report.Truncated {
		t.Fatalf("want a succeeded, truncated report, got %s / %v / truncated=%t", report.Outcome, report.Err, report.Truncated)
	}
}

// A well-formed success carries back what the add-on did, including the derived
// name — which is why account creation needs no separate operation sequenced
// before the apply.
func TestASuccessfulApplyCarriesBackWhatTheAddonDid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"effect":"applied","username":"charlotte","fingerprint":"fp-2","detail":"Created charlotte."}`))
	}))
	defer srv.Close()
	signedAddon(t, srv.URL, "a-test-secret")
	withBreaker(t, 1000, time.Minute)

	resp := Apply(context.Background(), ApplyRequest{Target: "truenas", Subject: "sub-1", CallID: "c1", Fingerprint: "fp-1"})
	if resp.Outcome != OutcomeSucceeded {
		t.Fatalf("want succeeded, got %s / %v", resp.Outcome, resp.Err)
	}
	if resp.Username != "charlotte" || resp.Fingerprint != "fp-2" {
		t.Fatalf("the derived name and the new fingerprint must come back: %+v", resp)
	}
}

// The apply leg goes over the same authenticated transport, or there are two
// authentication stories and one of them is weaker.
func TestApplyIsSignedLikeEveryOtherLeg(t *testing.T) {
	const secret = "a-test-deployment-secret"
	key := signingKeyFor(t, secret, "truenas")
	var verified error
	var seenBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenBody, _ = io.ReadAll(r.Body)
		verified = verifySignature(r.Header.Get(SignatureHeader), r.Method, r.URL.Path, seenBody, key, time.Minute, time.Now())
		_, _ = w.Write([]byte(`{"effect":"applied"}`))
	}))
	defer srv.Close()
	signedAddon(t, srv.URL, secret)
	withBreaker(t, 1000, time.Minute)

	Apply(context.Background(), ApplyRequest{
		Target: "truenas", Subject: "sub-1", CallID: "c1", Fingerprint: "fp-1",
		Desired: map[string]json.RawMessage{"group": json.RawMessage(`["lab_makers"]`)},
	})
	if verified != nil {
		t.Fatalf("the apply must be signed: %v", verified)
	}
	// Everything binding the call travels INSIDE the signed body, so an
	// intercepted call replayed against a different subject fails verification
	// rather than succeeding under somebody else's approval.
	for _, want := range []string{`"call_id":"c1"`, `"subject":"sub-1"`, `"fingerprint":"fp-1"`, `"lab_makers"`} {
		if !strings.Contains(string(seenBody), want) {
			t.Errorf("the signed body must carry %s: %s", want, seenBody)
		}
	}
}

// Certificate expiry is a certainty, not a hypothesis — the credential surface
// exists to warn about it — and a handshake that failed delivered nothing.
// Classified as indeterminate it became the one outcome that is never retried
// and never counted, so an expired certificate turned the whole queue into rows
// nobody could resolve.
func TestAHandshakeFailureIsUnreachedRatherThanIndeterminate(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"dial refused", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, true},
		{"our CA does not trust theirs", &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, true},
		{"expired server certificate", x509.CertificateInvalidError{Reason: x509.Expired}, true},
		{"wrong hostname", x509.HostnameError{Host: "addon-truenas"}, true},
		{"they refused our certificate", tls.AlertError(42), true},
		{"not TLS at all on that port", tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}, true},
		{"handshake deadline", errors.New(`Post "https://x": net/http: TLS handshake timeout`), true},

		// The other side of the line: these happened at or after the point the
		// request could have been delivered, and the pessimistic reading is the
		// only safe one.
		{"response deadline", context.DeadlineExceeded, false},
		{"reset mid-response", &net.OpError{Op: "read", Err: errors.New("connection reset by peer")}, false},
	} {
		if got := dialFailed(tc.err); got != tc.want {
			t.Errorf("%s: dialFailed = %t, want %t", tc.name, got, tc.want)
		}
	}
}

// The operation name is in the URL and in nothing else, so an empty-bodied GET
// signed over the timestamp and body alone had a MAC that was a function of the
// timestamp — valid for any zero-body request inside the window, whichever path
// it was replayed at.
func TestTheSignatureCoversTheRequestLineNotOnlyTheBody(t *testing.T) {
	key := []byte("k")
	now := time.Unix(1_700_000_000, 0)

	capabilities := ComputeSignature(now, http.MethodGet, "/capabilities", nil, key)
	if err := verifySignature(capabilities, http.MethodPost, "/operations/password.set", nil, key, time.Minute, now); err == nil {
		t.Fatal("a capabilities signature verified a credential reset")
	}
	if err := verifySignature(capabilities, http.MethodGet, "/capabilities", nil, key, time.Minute, now); err != nil {
		t.Fatalf("and it must still verify the request it was made for: %v", err)
	}

	// Two zero-body reads at the same instant on different paths must not share
	// a signature, which is the property the old construction did not have.
	health := ComputeSignature(now, http.MethodGet, "/health", nil, key)
	if health == capabilities {
		t.Fatal("two different requests produced one credential")
	}
}

// %v and %#v were carefully redacting while json.Marshal emitted the secret in
// full — and a structured log line is the most likely of the three to be
// written by somebody who never read this type.
func TestMarshallingACallRequestRedactsTheSecret(t *testing.T) {
	installAddon(t, Registration{Target: "truenas", BaseURL: "https://addon", Secret: []byte("a-test-secret")}, goodManifest())

	req := CallRequest{
		Target: "truenas", Operation: "password.set", Subject: "u1",
		Params: map[string]any{"password": "hunter2"},
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "hunter2") {
		t.Fatalf("json.Marshal emitted the secret: %s", encoded)
	}
	if !strings.Contains(string(encoded), "password") {
		t.Errorf("the parameter name must survive so a diagnostic still says what was sent: %s", encoded)
	}
	// The other two verbs, still.
	for _, rendered := range []string{fmt.Sprintf("%v", req), fmt.Sprintf("%#v", req)} {
		if strings.Contains(rendered, "hunter2") {
			t.Errorf("rendered secret: %s", rendered)
		}
	}
}

func keyFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sign.key")
	writeFile(t, path, []byte("k"))
	return path
}

// `LifecycleRefusal` is derived entirely from add-on-controlled output — a 503
// plus a Retry-After header — so a refusal that CLEARED the failure count let a
// broken add-on alternate 5xx with 503+Retry-After and keep the breaker shut
// for ever. The window pauses the count; it does not forgive it.
func TestALifecycleRefusalDoesNotClearTheBreaker(t *testing.T) {
	b := &breaker{}
	now := time.Unix(1_700_000_000, 0)

	for range breakerThreshold - 1 {
		b.record(now, CallResponse{Outcome: OutcomeIndeterminate, Status: 500})
		b.record(now, CallResponse{Outcome: OutcomeUnreached, Status: 503, LifecycleRefusal: true})
	}
	if !b.allow(now) {
		t.Fatal("the breaker must still be closed below the threshold")
	}
	b.record(now, CallResponse{Outcome: OutcomeIndeterminate, Status: 500})
	if b.allow(now) {
		t.Fatal("a maintenance window must not reset the count a failing add-on is accumulating")
	}

	// And an answer that proves the add-on is working still clears it.
	b.record(now, CallResponse{Outcome: OutcomeRejected, Status: 422})
	if !b.allow(now) {
		t.Fatal("a 4xx is a healthy add-on saying no, and must close the breaker")
	}
}

// answered is an add-on's 200 to an operation, saying what it did: a 2xx with
// no outcome is not an answer Syndra can stand behind (readOutcome).
func answered(w http.ResponseWriter) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"outcome":"succeeded"}`))
}
