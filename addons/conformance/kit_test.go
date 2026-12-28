package conformance

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	contractfiles "syndra/addons/contract"
	"syndra/addons/reference"
)

// The kit's own tests (tasks 4.4). A kit nobody has watched fail is a kit that
// passes everything, so each defect the reference can be switched into is
// served in-process, over the real derived-key transport, and the check that
// exists to catch it must say fail.

const testSecret = "conformance-self-test-secret-not-a-credential"

// serve starts the reference over TLS with the key derived from secret, and
// records every request that got past the TLS handshake. hook, when given,
// sees each request (and its body) before the reference has it, answered
// false, and after, answered true.
func serve(t *testing.T, secret string, hook func(r *http.Request, body []byte, answered bool), defects ...reference.Defect) (string, func() []string) {
	t.Helper()
	return serveRewriting(t, secret, hook, nil, nil, defects...)
}

// serveRewriting is serve with each reply body passed through rewrite, for an
// answer the reference never gives, and the reference serving features.
func serveRewriting(t *testing.T, secret string, hook func(r *http.Request, body []byte, answered bool),
	rewrite func(r *http.Request, reply []byte) []byte, features []string, defects ...reference.Defect) (string, func() []string) {
	t.Helper()
	return serveRewritingHeaders(t, secret, hook, rewrite, nil, features, defects...)
}

// serveRewritingHeaders is serveRewriting that may also change the reply's
// headers (header sees the request and the reply's headers, Date included).
func serveRewritingHeaders(t *testing.T, secret string, hook func(r *http.Request, body []byte, answered bool),
	rewrite func(r *http.Request, reply []byte) []byte, header func(r *http.Request, h http.Header), features []string, defects ...reference.Defect) (string, func() []string) {
	t.Helper()
	set := map[reference.Defect]bool{}
	for _, d := range defects {
		set[d] = true
	}
	return serveAddon(t, reference.Config{Target: "reference", Secret: []byte(secret), Features: features, Defects: set}, hook, rewrite, header)
}

// serveAddon is serveRewritingHeaders for a reference configured whole (an
// app that can be taken down).
func serveAddon(t *testing.T, rc reference.Config, hook func(r *http.Request, body []byte, answered bool),
	rewrite func(r *http.Request, reply []byte) []byte, header func(r *http.Request, h http.Header)) (string, func() []string) {
	t.Helper()
	addon, err := reference.New(rc)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []string
	h := addon.Handler()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if hook != nil {
			hook(r, body, false)
		}
		if rewrite == nil && header == nil {
			h.ServeHTTP(w, r)
		} else {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			maps.Copy(w.Header(), rec.Header())
			w.Header().Del("Content-Length")
			if header != nil {
				header(r, w.Header())
			}
			w.WriteHeader(rec.Code)
			reply := rec.Body.Bytes()
			if rewrite != nil {
				reply = rewrite(r, reply)
			}
			_, _ = w.Write(reply)
		}
		if hook != nil {
			hook(r, body, true)
		}
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{addon.Certificate()}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(seen) }
}

func config(url string, mutate bool) Config {
	cfg := Config{URL: url, Target: "reference", Secret: []byte(testSecret), Mutate: mutate, Subject: "conformance-self-test"}
	if mutate {
		cfg.ElevatedKey = testElevatedKey
	}
	return cfg
}

// testElevatedKey is the reference's account.purge credential: any value, which it never keeps.
const testElevatedKey = "conformance-test-elevated-key"

// withApp gives cfg the app hooks over down, as touch and rm do for the binary.
func withApp(cfg Config, down *atomic.Bool) Config {
	cfg.StopApp = func(context.Context) error { down.Store(true); return nil }
	cfg.StartApp = func(context.Context) error { down.Store(false); return nil }
	return cfg
}

// withHang gives cfg the app hooks over down, and -hang-app over hang, as the
// binary's printf hang into the down file does; the start ends both.
func withHang(cfg Config, down, hang *atomic.Bool) Config {
	cfg = withApp(cfg, down)
	cfg.HangApp = func(context.Context) error { hang.Store(true); return nil }
	cfg.StartApp = func(context.Context) error { down.Store(false); hang.Store(false); return nil }
	return cfg
}

func run(t *testing.T, cfg Config) *Report {
	t.Helper()
	r, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func failures(r *Report) []Result {
	var out []Result
	for _, res := range r.Results {
		if res.Status == "fail" {
			out = append(out, res)
		}
	}
	return out
}

func writes(seen []string) []string {
	c, err := loadContract(contractfiles.FS())
	if err != nil {
		panic(err)
	}
	return slices.DeleteFunc(seen, func(s string) bool {
		method, target, _ := strings.Cut(s, " ")
		return !c.writes(method, target)
	})
}

// subjects reads /subjects through a kit of its own: what the run left.
func subjects(t *testing.T, url string) []map[string]any {
	k, err := newKit(context.Background(), config(url, false))
	if err != nil {
		t.Fatal(err)
	}
	return objects(k.send(request{method: http.MethodGet, target: "/subjects"}).doc()["subjects"])
}

func lifecycleOf(t *testing.T, url string) string {
	k, _ := newKit(context.Background(), config(url, false))
	return str(k.send(request{method: http.MethodGet, target: "/health"}).doc(), "lifecycle")
}

// leftFirst is a run that ended before identity.not-reused, or ran without the elevated key.
const leftFirst = `one disabled account "conformance-self-test" (account_id 1001) on target "reference"; removal disables, never deletes`

const leftOne = `one disabled account "conformance-self-test" (account_id 1002) on target "reference"; the end of the run disabled it and did not delete it; ` +
	`the kit's first account, account_id 1001, was deleted with account.purge to check identity.not-reused (the operator's elevated key; the one deletion a run makes)`

// The clean reference passes every core check, and skips only what this kit
// does not check yet. A check that quietly skipped against the reference
// would be a check nobody runs, so the skips are pinned too.
func TestTheCleanReferencePassesEveryCheck(t *testing.T) {
	var down, hang atomic.Bool
	url, seen := serveAddon(t, reference.Config{Target: "reference", Secret: []byte(testSecret), Down: down.Load, Hang: hang.Load}, nil, nil, nil)
	r := run(t, withHang(config(url, true), &down, &hang))
	for _, f := range failures(r) {
		t.Errorf("%s failed against the clean reference: %v", f.ID, f.Detail)
	}
	var skipped []string
	for _, res := range r.Results {
		if res.Status == "skip" {
			skipped = append(skipped, res.ID)
		}
	}
	want := []string{"subjects.paged", "replay.29d", "calls.unknown", "calls.recorded", "operations.physical", "calls.unsettled", "calls.serialised",
		"freshness.cached", "freshness.cooldown", "freshness.coalesce", "freshness.unreachable", "outage.kept", "outage.restart"}
	want = append(append(want, statsChecks...), "dangerous-scopes")
	if !slices.Equal(skipped, want) {
		t.Errorf("skipped %v, want exactly %v", skipped, want)
	}
	if r.Failed() || r.Left != leftOne {
		t.Errorf("failed %v, left %q", r.Failed(), r.Left)
	}
	if list := subjects(t, url); len(list) != 1 || list[0]["state"].(map[string]any)["enabled"] != false {
		t.Errorf("the run left %v, want exactly one disabled account", list)
	}
	if slices.ContainsFunc(seen(), func(s string) bool { return strings.HasPrefix(s, "PUT /settings") }) {
		t.Error("a setting was written without -mutate-settings")
	}
}

// A setting is target-wide: it is written back only under its own flag.
func TestSettingsAreWrittenOnlyWithMutateSettings(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	cfg := config(url, true)
	cfg.MutateSettings = true
	r := run(t, cfg)
	if r.Status("settings") != "pass" || !slices.Contains(seen(), "PUT /settings/home_printer") {
		t.Errorf("settings %s, requests %v", r.Status("settings"), writes(seen()))
	}
	if _, err := Run(context.Background(), Config{URL: url, Target: "reference", Secret: []byte(testSecret), MutateSettings: true}); err == nil {
		t.Error("-mutate-settings without -mutate was accepted")
	}
}

// A value the add-on no longer offers is one it may refuse back, and an add-on
// may hold no setting at all: nothing is written, and every check that would
// have written says which of the two it was.
func TestASettingNotWritableIsNotedEverywhere(t *testing.T) {
	for why, rewrite := range map[string]func([]byte) []byte{
		"no setting read holds a value it still offers": func(reply []byte) []byte {
			return bytes.ReplaceAll(reply, []byte(`"value":"mk4-a"`), []byte(`"value":"retired"`))
		},
		"no setting was read from a reply that validated": func([]byte) []byte { return []byte(`{"settings":[]}`) },
	} {
		t.Run(why, func(t *testing.T) {
			url, seen := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
				if r.URL.Path != "/settings" {
					return reply
				}
				return rewrite(reply)
			}, nil)
			cfg := config(url, true)
			cfg.MutateSettings = true
			r := run(t, cfg)
			// Each check keeps its pass for what it did do.
			for id, note := range map[string]string{
				"settings":             why + ": nothing written back",
				"lifecycle":            why + ": no setting write sent while read_only",
				"strict-requests":      why + ": no setting PUT probe sent",
				"requests.exact-names": why + ": no setting PUT probe sent",
			} {
				if !slices.ContainsFunc(r.Results, func(res Result) bool {
					return res.ID == id && res.Status == "pass" && slices.Contains(res.Detail, note)
				}) {
					t.Errorf("%s: no pass noting %q in %+v", id, note, r.Results)
				}
			}
			if slices.ContainsFunc(seen(), func(s string) bool { return strings.HasPrefix(s, "PUT /settings") }) {
				t.Errorf("requests %v", writes(seen()))
			}
		})
	}
}

// A /settings reply that fails its schema is not written back from, even when
// the list in it is not empty.
func TestASettingFromAnInvalidReplyIsNotWritten(t *testing.T) {
	var writing atomic.Bool // the reads' /settings stays valid, or no write runs at all
	url, seen := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if r.URL.Path == "/apply" {
			writing.Store(true)
		}
		if r.URL.Path != "/settings" || !writing.Load() {
			return reply
		}
		return bytes.Replace(reply, []byte(`"settings":[`), []byte(`"settings":[{},`), 1)
	}, nil)
	cfg := config(url, true)
	cfg.MutateSettings = true
	r := run(t, cfg)
	if r.Status("settings") != "fail" || slices.ContainsFunc(seen(), func(s string) bool { return strings.HasPrefix(s, "PUT /settings") }) {
		t.Errorf("settings %s, requests %v", r.Status("settings"), writes(seen()))
	}
}

// A kit that stops writing during the settings step judges none of the step's
// checks, the two the step judges beside settings included. The stop comes with
// the step's last request, so no later send of the step marks them for it.
func TestAStopDuringTheSettingsStepCutsItsChecksShort(t *testing.T) {
	var puts, last, stepPuts int
	var k *kit
	mutateOnce := func() {
		url, _ := wrapped(t, func(_ http.ResponseWriter, r *http.Request, _ http.Handler) bool {
			switch {
			case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/settings/"):
				if puts++; puts == last {
					k.stopReason = "stopped by the test"
				}
			case r.URL.Path == "/plan" && puts > 0 && stepPuts == 0:
				stepPuts = puts // the next step has begun
			}
			return false
		})
		cfg := config(url, true)
		cfg.MutateSettings = true
		var err error
		if k, err = newKit(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
		k.reads()
		if err := k.mutate(); err != nil {
			t.Fatal(err)
		}
	}
	mutateOnce() // counts the step's writes
	if stepPuts < 2 {
		t.Fatalf("the settings step sent %d setting writes", stepPuts)
	}
	puts, last = 0, stepPuts
	mutateOnce()
	// strict-requests is cut short by the later steps that judge it too; only
	// requests.exact-names depends on the settings step naming it.
	for _, id := range []string{"settings", "requests.exact-names"} {
		if got := k.at(id).notJudged; !strings.HasPrefix(got, "not judged: the run stopped before") {
			t.Errorf("%s: %q", id, got)
		}
	}
}

// The setting written is the first whose value is offered, not the first listed.
func TestAnOfferedSettingBehindARetiredOneIsWritten(t *testing.T) {
	url, seen := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if r.Method != http.MethodGet || r.URL.Path != "/settings" {
			return reply
		}
		var doc map[string][]map[string]any
		if err := json.Unmarshal(reply, &doc); err != nil {
			t.Error(err)
			return reply
		}
		old := maps.Clone(doc["settings"][0])
		old["name"], old["value"] = "old_printer", "retired"
		doc["settings"] = append([]map[string]any{old}, doc["settings"]...)
		out, _ := json.Marshal(doc)
		return out
	}, nil)
	cfg := config(url, true)
	cfg.MutateSettings = true
	r := run(t, cfg)
	if r.Status("settings") != "pass" || !slices.Contains(seen(), "PUT /settings/home_printer") ||
		slices.Contains(seen(), "PUT /settings/old_printer") {
		t.Errorf("settings %s, requests %v", r.Status("settings"), writes(seen()))
	}
}

// Under -mutate-settings, requests.exact-names also probes the setting write,
// each probe carrying the value the setting already holds, so an add-on that
// took one would write back what it has.
func TestExactNamesProbesTheSettingWithItsCurrentValue(t *testing.T) {
	var mu sync.Mutex
	probes := map[string][]string{} // the extra member → the values of value sent
	url, _ := serve(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		if r.Method != http.MethodPut || answered {
			return
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		_, _ = dec.Token()
		first, _ := dec.Token()
		var doc struct {
			Value string `json:"value"`
		}
		_ = json.Unmarshal(body, &doc)
		if name, _ := first.(string); name != "actor" { // the kit sorts its keys, actor first
			mu.Lock()
			probes[name] = append(probes[name], doc.Value)
			mu.Unlock()
		}
	})
	cfg := config(url, true)
	cfg.MutateSettings = true
	r := run(t, cfg)
	if r.Status("requests.exact-names") != "pass" {
		t.Errorf("requests.exact-names %s", r.Status("requests.exact-names"))
	}
	// The reference's home_printer holds mk4-a, which the kit writes back.
	want := map[string][]string{"Value": {"mk4-a"}, "value": {"mk4-a"}}
	if fmt.Sprint(probes) != fmt.Sprint(want) {
		t.Errorf("the setting probes led with %v, want %v", probes, want)
	}
}

// Without -mutate the kit sends nothing but reads: the GET routes, and /plan,
// which mutates nothing by contract.
func TestWithoutMutateTheKitSendsReadsOnly(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	r := run(t, config(url, false))
	for _, f := range failures(r) {
		t.Errorf("%s failed against the clean reference: %v", f.ID, f.Detail)
	}
	if w := writes(seen()); len(w) > 0 {
		t.Errorf("a reads-only run sent %v", w)
	}
	if r.Left != "nothing; reads only, no write was sent" || r.Status("fingerprint") != "skip" {
		t.Errorf("left %q, fingerprint %s", r.Left, r.Status("fingerprint"))
	}
}

// An add-on whose app hands a purged account's id out again is warned, never
// failed: the guide lets an app recycle ids (the add-on then resolves bindings
// by name beside the number), so identity.not-reused is advisory.
func TestAReusedIDWarnsAndNeverFailsTheRun(t *testing.T) {
	url, _ := serveRewriting(t, testSecret, nil, nil, nil, reference.ReusedID)
	r := run(t, config(url, true))
	var res Result
	for _, x := range r.Results {
		if x.ID == "identity.not-reused" {
			res = x
		}
	}
	if res.Status != "fail" || res.Level != "ADVISORY" || r.Failed() {
		t.Errorf("identity.not-reused %s %s (run failed %v), want an advisory fail and exit 0: %v", res.Status, res.Level, r.Failed(), res.Detail)
	}
}

// Without the operator's elevated key the kit deletes nothing: identity.not-reused
// skips and the one account it made is left, disabled.
func TestWithoutAnElevatedKeyNothingIsPurged(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	cfg := config(url, true)
	cfg.ElevatedKey = ""
	r := run(t, cfg)
	if r.Status("identity.not-reused") != "skip" || r.Failed() {
		t.Errorf("identity.not-reused %s, failed %v", r.Status("identity.not-reused"), r.Failed())
	}
	if slices.Contains(seen(), "POST /operations/account.purge") {
		t.Error("account.purge was sent without an elevated key")
	}
	if want := leftFirst; r.Left != want {
		t.Errorf("left %q, want %q", r.Left, want)
	}
}

// A delete-capable key is refused on a reads-only run, before anything is sent.
func TestAnElevatedKeyWithoutMutateIsRefused(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	cfg := config(url, false)
	cfg.ElevatedKey = testElevatedKey
	if r, err := Run(context.Background(), cfg); err == nil || r != nil || !strings.Contains(err.Error(), "-elevated-key-file is only for -mutate") {
		t.Errorf("Run answered %v, %v", r, err)
	}
	if len(seen()) != 0 {
		t.Errorf("sent %v", seen())
	}
}

// Reads-only, the attribution rules judge whatever the add-on lists: a subject
// on two rows, or a conflict that is also a row's subject, fails.
func TestAttributionIsJudgedOnAReadsOnlyRun(t *testing.T) {
	two := `{"subject":"wwe-the-rock","username":"rock","account_id":"9","state":{},"standing":{"usable":true,"waiting_on":"none"}}`
	for _, tc := range []struct{ name, id, rows, conflicts string }{
		{"a subject on two rows", "subjects.subject", two + "," + strings.Replace(two, `"9"`, `"10"`, 1), `[]`},
		{"a conflict that is also a row's subject", "subjects.conflicts", two,
			`[{"subject":"wwe-the-rock","reason":"name_held","username":"cena","account_id":"11","adoptable":false,"detail":"Held.","next":"Release it."}]`},
		// An ambiguous key has no one holder: naming one is the guess the reason exists to refuse.
		{"an ambiguous conflict naming one holder", "subjects.conflicts", "",
			`[{"subject":"wwe-edge","reason":"ambiguous","username":"edge","account_id":"12","adoptable":false,"detail":"Two hold it.","next":"Rename one."}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
				if r.URL.Path != "/subjects" {
					return reply
				}
				return []byte(`{"subjects":[` + tc.rows + `],"current":true,"taken_at":"` + time.Now().UTC().Format(time.RFC3339) +
					`","truncated":false,"conflicts":` + tc.conflicts + `}`)
			}, nil)
			r := run(t, config(url, false))
			if r.Status(tc.id) != "fail" {
				t.Errorf("%s says %s", tc.id, r.Status(tc.id))
			}
		})
	}
}

// Every defect the reference can be switched into fails the check written to
// catch it. A defect with no row here fails the test, so the list cannot rot.
func TestEveryDefectFailsTheCheckThatCatchesIt(t *testing.T) {
	catches := map[reference.Defect]string{
		reference.IgnoresFingerprint:        "fingerprint",
		reference.CreatesOnWithdraw:         "withdraw-only.no-account",
		reference.EchoesSecret:              "operations.secret",
		reference.ReplaysAfterFingerprint:   "replay",
		reference.RemembersRefusal:          "replay.refusal",
		reference.RemembersPlanStale:        "replay.refusal",
		reference.OmitsTruncated:            "required-fields",
		reference.CurrentFromMirror:         "current",
		reference.AcceptsAlteredQuery:       "transport.query",
		reference.LimitIgnoresUnlimited:     "limit-combine",
		reference.WithdrawTouchesMembership: "withdraw-only.existing",
		reference.WithdrawStripsManaged:     "withdraw-only.existing",
		reference.NumericAccountID:          "read-back",
		reference.FailsAfterCreate:          "plan-equals-apply",
		reference.LogNeverMoves:             "health",
		// Not a check's to catch: what a run leaves. Each has its own test.
		reference.CommitsLate:               "(TestAnUnansweredCreateIsNeverReportedAsNothing)",
		reference.RebindsSubject:            "(TestTheEndTouchesOnlyTheKitsOwnAccount)",
		reference.AdoptsExisting:            "(TestACreateThatAdoptsAnExistingAccountStopsTheRun)",
		reference.BindsOnWithdraw:           "(TestABindingBeforeTheCreateStopsEveryWrite)",
		reference.OperationNamesOther:       "(TestAPasswordSetNamingAnotherAccountFreezesTheSubject)",
		reference.RebindsOnOperation:        "(TestAPasswordSetBeforeARebindIsListed)",
		reference.PlanForgetsAccount:        "bound-to-created",
		reference.CreateAnswersMember:       "(TestACreateAnsweredWithAMembersAccountIsNotClaimed)",
		reference.RebindsQuietly:            "(TestNoWriteFollowsAPlanThatNamesNoAccount)",
		reference.CreateOmitsAccount:        "(TestACreateNamingNoAccountIsListed)",
		reference.IgnoresReadOnly:           "lifecycle",
		reference.SettingIgnoresLifecycle:   "lifecycle",
		reference.SettingOmitsRetryAfter:    "lifecycle",
		reference.LimitEmptyClears:          "limit-empty",
		reference.LogHeadEmpty:              "health",
		reference.ReadsTakeCallID:           "operations.reads",
		reference.StateShowsUnlisted:        "unlisted-hidden",
		reference.ResultOffSchema:           "operations.result",
		reference.ResultInPocket:            "operations.result",
		reference.CachedAsCurrent:           "freshness.cached",
		reference.ReadsPerRequest:           "freshness.coalesce",
		reference.CooldownIgnored:           "freshness.cooldown",
		reference.PreviewRecorded:           "operations.physical",
		reference.NoChangeAsSucceeded:       "operations.physical",
		reference.CallsEchoParams:           "operations.secret",
		reference.StatsUndeclaredDimension:  "stats.points",
		reference.StatsLocalNameSubject:     "stats.unbound",
		reference.StatsZeroForGap:           "stats.gaps",
		reference.StatsWatermarkAhead:       "stats.since",
		reference.StatsSubjectsAboveTotal:   "stats.totals",
		reference.StatsSinceIgnored:         "stats.since",
		reference.StatsFinalMoves:           "stats.idempotent",
		reference.StatsUnknownMetricOK:      "stats.since",
		reference.StatsPageOverlap:          "stats.page-size",
		reference.StatsNoBufferGap:          "stats.buffer",
		reference.StatsTotalMissing:         "stats.totals",
		reference.StatsDimensionNamesPerson: "stats.no-people",
		reference.StatsGapsAllBegan:         "stats.gaps",
		reference.FoldsNames:                "requests.exact-names",
		reference.OffWaitsOnOperator:        "standing.off",
		reference.OmitsSubject:              "subjects.subject",
		reference.ConflictAlsoAttributed:    "subjects.conflicts",
		reference.AdoptIgnoresAccountID:     "adopt.not-shown",
		reference.AdoptRefusesRepeat:        "adopt.shown",
		reference.ReleaseIgnoresAccountID:   "release.not-shown",
		// Advisory: an app may recycle ids (AUTHORING, chapter 2), so it warns and the run exits 0.
		reference.ReusedID: "(TestAReusedIDWarnsAndNeverFailsTheRun)",
		// A reply lost mid-call and two calls racing a limit are beyond a
		// black-box kit (calls.unsettled, calls.serialised skip); the
		// reference's own tests watch these two fail.
		reference.ReexecutesInDoubt:    "(reference TestACallInDoubtIsNeverExecutedAgain)",
		reference.CheckoutUnserialised: "(reference TestAConcurrentPairPassesTheLimitOnce)",
	}
	// A defect in a feature's half is served with that feature declared.
	features := map[reference.Defect][]string{
		reference.CachedAsCurrent: {"freshness"}, reference.ReadsPerRequest: {"freshness"}, reference.CooldownIgnored: {"freshness"},
		reference.PreviewRecorded: {"calls"}, reference.NoChangeAsSucceeded: {"calls"}, reference.CallsEchoParams: {"calls"}}
	for _, d := range reference.Defects {
		if strings.HasPrefix(string(d), "stats-") {
			features[d] = []string{"stats"}
		}
	}
	for _, d := range reference.Defects {
		id, ok := catches[d]
		if !ok {
			t.Errorf("defect %s has no check that is watched to catch it", d)
			continue
		}
		if strings.HasPrefix(id, "(") {
			continue
		}
		t.Run(string(d), func(t *testing.T) {
			t.Parallel()
			url, _ := serveRewriting(t, testSecret, nil, nil, features[d], d)
			cfg := config(url, true)
			cfg.MutateSettings = d == reference.SettingIgnoresLifecycle || d == reference.SettingOmitsRetryAfter // the probe writes a setting
			if slices.Contains(features[d], "calls") {
				cfg.Item = "item-0001"
			}
			r, err := Run(context.Background(), cfg)
			if err != nil && !errors.Is(err, ErrReadsFailed) {
				t.Fatal(err)
			}
			if got := r.Status(id); got != "fail" {
				t.Errorf("check %s says %s against a reference that %s", id, got, d)
			}
			if !r.Failed() {
				t.Error("the run would exit 0")
			}
		})
	}
}

// requests.exact-names probes /apply too, and only under a wrong fingerprint:
// each probe is the kit's own apply with one more member before the rest, so
// an add-on that took one would answer PLAN_STALE and write nothing.
func TestExactNamesProbesTheApplyUnderAWrongFingerprint(t *testing.T) {
	var mu sync.Mutex
	probes := map[string]string{} // the extra member → the fingerprint it was sent with
	url, _ := serve(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		if r.URL.Path != "/apply" || answered {
			return
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		if _, err := dec.Token(); err != nil {
			return
		}
		first, _ := dec.Token()
		var doc struct {
			Fingerprint string `json:"fingerprint"`
		}
		_ = json.Unmarshal(body, &doc)
		// A body the kit builds is marshalled with its keys sorted, actor first.
		if name, _ := first.(string); name != "actor" {
			mu.Lock()
			probes[name] = doc.Fingerprint
			mu.Unlock()
		}
	})
	r := run(t, config(url, true))
	if r.Status("requests.exact-names") != "pass" {
		t.Errorf("requests.exact-names %s against the clean reference: %v", r.Status("requests.exact-names"), r.Results)
	}
	want := map[string]string{"Subject": "conformance-wrong-fingerprint", "\u017fubject": "conformance-wrong-fingerprint", "subject": "conformance-wrong-fingerprint"}
	if !maps.Equal(probes, want) {
		t.Errorf("the /apply probes led with %v, want %v", probes, want)
	}
	// Sent as raw JSON, each probe is still a write to the kit's subject: on
	// the record, and its reply held to the owner checks like any apply.
	k, err := newKit(context.Background(), config(url, true))
	if err != nil {
		t.Fatal(err)
	}
	k.exactNames(k.at("requests.exact-names"), http.MethodPost, "/apply", "subject", "BAD_REQUEST", func() map[string]any {
		return k.applyBody(k.callID(), "conformance-wrong-fingerprint", map[string]any{"enabled": false})
	}, nil)
	for _, ex := range k.log {
		r := request{method: ex.method, target: ex.target, body: json.RawMessage(ex.request)}
		if about, write := k.about(r); !about || !write || summary(r) != `apply {"enabled":false}` {
			t.Errorf("a probe %s is about the subject %v, a write %v, summarised %q", ex.request, about, write, summary(r))
		}
	}
}

// -mutate never writes to a subject it cannot prove is unbound: the add-on's
// plan is read by presence, not by value, and a run whose reads already broke
// a MUST sends no write at all. A bound subject whose account_id comes back as
// a number would pass a check of the string; it must not.
func TestMutateRefusesBeforeAnyWriteWhenItCannotProveTheSubjectIsNew(t *testing.T) {
	url, seen := serve(t, testSecret, nil, reference.NumericAccountID)
	k, err := newKit(context.Background(), config(url, true))
	if err != nil {
		t.Fatal(err)
	}
	k.m = &manifest{account: "enabled"}
	plan := objects(k.send(request{method: http.MethodPost, target: "/plan", body: k.planBody(map[string]any{"enabled": true})}).doc()["outcomes"])[0]
	k.send(request{method: http.MethodPost, target: "/apply", body: k.applyBody("bind-it", str(plan, "fingerprint"), map[string]any{"enabled": true})})
	bound := len(seen())

	r, err := Run(context.Background(), config(url, true))
	if !errors.Is(err, ErrReadsFailed) {
		t.Errorf("Run answered %v, want ErrReadsFailed", err)
	}
	if w := writes(seen()[bound:]); len(w) > 0 {
		t.Errorf("the refused run sent %v", w)
	}
	if r.Left != "nothing; no write was sent" {
		t.Errorf("left %q", r.Left)
	}
	// 4.4a: a run that wrote nothing has not judged the halves of these that
	// are about writes, whether or not -mutate was asked for.
	for _, id := range []string{"health", "required-fields"} {
		if got := r.Status(id); got != "skip" {
			t.Errorf("%s says %s after a run that sent no write, want skip (not judged)", id, got)
		}
		var d []string
		for _, res := range r.Results {
			if res.ID == id {
				d = res.Detail
			}
		}
		if len(d) == 0 || !strings.HasPrefix(d[0], "not judged: ") || !strings.Contains(d[0], "-mutate run sent none") {
			t.Errorf("%s detail %q", id, d)
		}
	}
	for _, pre := range []map[string]any{
		{"effect": "apply", "account_id": json.Number("1001")},
		{"effect": "apply", "standing": map[string]any{}},
		{"effect": "apply", "conflict": map[string]any{}},
		{"effect": "no_change"},
		{},
	} {
		if !exists(pre) {
			t.Errorf("exists(%v) is false", pre)
		}
	}
	if exists(map[string]any{"effect": "apply", "subject": "conformance-x", "fingerprint": "f"}) {
		t.Error("a plain create plan reads as an existing account")
	}
}

// A bound subject is refused, and so is any -subject not named as the kit's.
func TestMutateRefusesASubjectThatExistsOrIsNotTheKits(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	run(t, config(url, true))
	before := len(seen())
	r, err := Run(context.Background(), config(url, true))
	if !errors.Is(err, ErrSubjectExists) {
		t.Fatalf("a second run on the same subject answered %v", err)
	}
	if w := writes(seen()[before:]); len(w) > 0 || r.Left != "nothing; no write was sent" {
		t.Errorf("a refused run sent %v, left %q", w, r.Left)
	}
	before = len(seen())
	cfg := config(url, true)
	cfg.Subject = "seth-rollins"
	if _, err := Run(context.Background(), cfg); err == nil || len(seen()) != before {
		t.Errorf("subject seth-rollins: err %v, %d requests sent", err, len(seen())-before)
	}
}

// The creating apply answers 500 after the account was made, so the kit
// never comes to own it. The final plan names that account for the first
// time: it is foreign, nothing is sent to it, and the last line lists the
// create as what may have reached it.
func TestANewIdFirstSeenAtTheEndIsNeverAdopted(t *testing.T) {
	url, _ := serve(t, testSecret, nil, reference.FailsAfterCreate)
	r, err := Run(context.Background(), config(url, true))
	if err != nil {
		t.Fatal(err)
	}
	if r.Status("plan-equals-apply") != "fail" || r.Status("bound-to-created") != "fail" {
		t.Errorf("plan-equals-apply %s, bound-to-created %s", r.Status("plan-equals-apply"), r.Status("bound-to-created"))
	}
	if !strings.HasPrefix(r.Left, `no account of the kit's own; subject "conformance-self-test" was answered with account_id 1001, which the kit does not own (it may have been made by the writes listed); `) ||
		!strings.Contains(r.Left, `create: apply {`) || !strings.Contains(r.Left, `(answered 500 APPLY_FAILED); nothing after that: check it`) {
		t.Errorf("left %q", r.Left)
	}
	if list := subjects(t, url); len(list) != 1 || list[0]["state"].(map[string]any)["enabled"] != true {
		t.Errorf("the account first seen at the end was written to: %v", list)
	}
}

// Interrupted while the add-on is read_only, and in the worst place: the
// request that set read_only reached the add-on but its reply never came back.
// The kit must still set active again and turn its account off.
func TestAnInterruptedRunPutsBackWhatItChanged(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url, _ := serve(t, testSecret, func(r *http.Request, _ []byte, answered bool) {
		if answered && r.URL.Path == "/lifecycle" {
			cancel()
		}
	})
	r, err := Run(ctx, config(url, true))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Run answered %v, want ErrInterrupted", err)
	}
	if got := lifecycleOf(t, url); got != "active" {
		t.Errorf("the add-on was left %s", got)
	}
	if r.Left != leftFirst {
		t.Errorf("left %q", r.Left)
	}
}

// The last line is the operator's record of what the run left on a real
// target, so every case of it says something true and actionable.
func TestTheLastLineSaysWhatWasLeft(t *testing.T) {
	k := &kit{cfg: Config{Mutate: true, Target: "truenas", Subject: "conformance-x"}, wrote: true}
	if got := k.left(); !strings.HasPrefix(got, `UNKNOWN`) || !strings.Contains(got, `"conformance-x"`) {
		t.Errorf("an unconfirmed run says %q", got)
	}
	k.created.none = true
	if got := k.left(); got != "nothing; no account was created" {
		t.Errorf("left %q", got)
	}
	k.created.id, k.created.username, k.created.off, k.finalRead = "1001", "conformance-x", true, true
	if got := k.left(); got != `one disabled account "conformance-x" (account_id 1001) on target "truenas"; removal disables, never deletes` {
		t.Errorf("left %q", got)
	}
	k.created.off, k.appeared, k.readOnly = false, []string{"1002"}, true
	for _, want := range []string{"NOT confirmed disabled", "account_id [1002]", "still be read_only"} {
		if !strings.Contains(k.left(), want) {
			t.Errorf("left %q does not say %q", k.left(), want)
		}
	}
}

// A wrong secret is a different derived key: the handshake fails, nothing
// reaches a handler, and the kit says so once rather than failing everything.
func TestAWrongSecretStopsAtThePin(t *testing.T) {
	url, seen := serve(t, "a different secret", nil)
	r := run(t, config(url, true))
	if r.Status("transport.pin") != "fail" || r.Status("transport.vectors") != "pass" {
		t.Errorf("pin %s, vectors %s", r.Status("transport.pin"), r.Status("transport.vectors"))
	}
	if got := failures(r); len(got) != 1 {
		t.Errorf("%d checks failed, want only transport.pin: %v", len(got), got)
	}
	if n := len(seen()); n != 0 || r.Left != "nothing; no write was sent" {
		t.Errorf("%d requests reached the add-on through a pin that did not hold; left %q", n, r.Left)
	}
}

// The kit judges add-ons black-box: the reference is a test fixture, and the
// binary never links it.
func TestTheKitDoesNotImportTheReference(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "./cmd/syndra-addon-conform").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "syndra/addons/reference") {
		t.Error("the kit binary links the reference add-on")
	}
}

// An add-on ahead of the kit is skipped, never failed (design §2): a feature
// the kit does not know, and the manifest key it brings, are not judged. The
// same key with no unknown feature to own it is a typo, and fails.
func TestAnUnknownFeatureIsSkippedNeverFailed(t *testing.T) {
	for _, tc := range []struct {
		features []any
		manifest string
	}{
		{[]any{"operations", "settings", "inventory.loans"}, "pass"},
		{[]any{"operations", "settings"}, "fail"},
	} {
		addon, err := reference.New(reference.Config{Target: "reference", Secret: []byte(testSecret)})
		if err != nil {
			t.Fatal(err)
		}
		h := addon.Handler()
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/capabilities" {
				h.ServeHTTP(w, r)
				return
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			var doc map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &doc); err == nil && rec.Code == 200 {
				doc["features"], doc["loan_period"] = tc.features, "P14D"
			}
			w.WriteHeader(rec.Code)
			_ = json.NewEncoder(w).Encode(doc)
		}))
		srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{addon.Certificate()}}
		srv.StartTLS()
		r := run(t, config(srv.URL, false))
		srv.Close()
		if got := r.Status("manifest"); got != tc.manifest {
			t.Errorf("features %v with an undeclared key: manifest %s, want %s", tc.features, got, tc.manifest)
		}
		if tc.manifest == "pass" && r.Status("feature.inventory.loans") != "skip" {
			t.Errorf("an unknown feature says %q, want skip", r.Status("feature.inventory.loans"))
		}
	}
}

// "Nothing was written" is a claim about log_records; when the count cannot be
// read the claim is unverified, and that is a failure, never a pass.
func TestAnUnreadableLogIsNeverAPass(t *testing.T) {
	addon, err := reference.New(reference.Config{Target: "reference", Secret: []byte(testSecret)})
	if err != nil {
		t.Fatal(err)
	}
	h := addon.Handler()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		h.ServeHTTP(w, r)
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{addon.Certificate()}}
	srv.StartTLS()
	defer srv.Close()
	k, err := newKit(context.Background(), config(srv.URL, true))
	if err != nil {
		t.Fatal(err)
	}
	for _, assert := range []func(*check){
		func(c *check) { k.unwritten(c, 0, true, "a probe") },
		func(c *check) { n, ok := k.logRecords(c); k.unwritten(c, n, ok, "a probe") },
		func(c *check) { k.advanced(c, 0, true, "a write") },
	} {
		c := &check{}
		if assert(c); len(c.fails) == 0 {
			t.Error("an unreadable log_records passed")
		}
	}
}

// wrapped serves the reference behind edit, which may answer a request itself.
func wrapped(t *testing.T, edit func(w http.ResponseWriter, r *http.Request, h http.Handler) bool, defects ...reference.Defect) (string, func() []string) {
	t.Helper()
	set := map[reference.Defect]bool{}
	for _, d := range defects {
		set[d] = true
	}
	addon, err := reference.New(reference.Config{Target: "reference", Secret: []byte(testSecret), Defects: set})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []string
	h := addon.Handler()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if !edit(w, r, h) {
			h.ServeHTTP(w, r)
		}
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{addon.Certificate()}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(seen) }
}

// The run is cancelled while the apply that creates the kit's account is in
// the add-on, which commits it 300 ms later. The kit never saw that create
// answered, so it never owns the account: after the drain the final plan
// names it, it is foreign, nothing is sent to it, and the last line names the
// unanswered create, never "no account was created".
func TestAnUnansweredCreateIsNeverReportedAsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url, _ := serve(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		if !answered && r.URL.Path == "/apply" && bytes.Contains(body, []byte(`"enabled":true`)) &&
			bytes.Contains(body, []byte(`"fingerprint":"`)) && !bytes.Contains(body, []byte("conformance-wrong-fingerprint")) {
			cancel()
		}
	}, reference.CommitsLate)
	r, err := Run(ctx, config(url, true))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Run answered %v, want ErrInterrupted", err)
	}
	if !strings.Contains(r.Left, "account_id 1001, which the kit does not own (it may have been made by the writes listed); what of the kit's may have reached it: ") ||
		!strings.Contains(r.Left, "create: apply {") || !strings.Contains(r.Left, "(unanswered)") {
		t.Errorf("left %q", r.Left)
	}
	if list := subjects(t, url); len(list) != 1 || list[0]["state"].(map[string]any)["enabled"] != true {
		t.Errorf("the late account was written to after it was judged foreign: %v", list)
	}
}

// What the end of a run believes about "no account": only a plan read after
// the add-on drained, and only when every write was answered.
func TestNoAccountIsBelievedOnlyWhenEveryWriteWasAnswered(t *testing.T) {
	stuck := false
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
		if stuck && r.URL.Path == "/health" {
			rec := httptest.NewRecorder()
			addonHealthOnce(rec)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(rec.Body.Bytes())
			return true
		}
		return false
	})
	for _, tc := range []struct {
		unanswered, stuck bool
		none              bool
	}{{false, false, true}, {true, false, false}, {false, true, false}} {
		cfg := config(url, true)
		cfg.DrainWait = 300 * time.Millisecond
		k, err := newKit(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		k.m, k.before, k.unanswered, k.wrote, k.cleaning, stuck = &manifest{account: "enabled"}, []string{}, tc.unanswered, true, true, tc.stuck
		k.disableOwn()
		if k.created.none != tc.none || (!tc.none && !strings.HasPrefix(k.left(), "UNKNOWN")) {
			t.Errorf("unanswered %v, never drains %v: none %v, left %q", tc.unanswered, tc.stuck, k.created.none, k.left())
		}
	}
}

// addonHealthOnce writes a valid health reply that never drains.
func addonHealthOnce(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{"reachable": true, "product": "reference", "product_version": "1.0.0",
		"version_check": map[string]any{"state": "unchanged", "functions": []any{}}, "credential_expiry": "none", "circuit_open": false, "lifecycle": "active",
		"in_flight": 1, "drained": false, "log_head": "", "log_records": 0, "checked_at": "2026-11-10T00:00:00Z"})
}

// Mid-run, the add-on starts answering for the kit's subject with an account
// that was there before the run. The kit stops writing to the subject at the
// first plan that names it: no write reaches that account, every check the
// freeze cut short is not judged, and the last line lists what may have reached it.
func TestARebindMidRunStopsEveryWriteToTheSubject(t *testing.T) {
	url, seen := serve(t, testSecret, nil, reference.RebindsSubject)
	bystander(t, url, false) // off: a write that reached it would show
	before := account(t, url, "1001")
	r := run(t, config(url, true))
	if after := account(t, url, "1001"); after != before {
		t.Errorf("the rebound account changed:\n before %s\n after  %s", before, after)
	}
	if r.Status("bound-to-created") != "fail" {
		t.Errorf("bound-to-created %s", r.Status("bound-to-created"))
	}
	notJudged(t, r, "absent-unmanaged", "lifecycle", "operations", "plan-equals-apply", "withdraw-only.existing")
	if slices.Contains(seen(), "POST /operations/password.set") {
		t.Error("an operation was sent after the subject was rebound")
	}
	if !strings.Contains(r.Left, "account_id 1001, which the kit does not own (it may have been made by the writes listed); what of the kit's may have reached it: ") ||
		!strings.Contains(r.Left, "; NOT confirmed: ") || !strings.Contains(r.Left, `"conformance-self-test" (account_id 1002)`) {
		t.Errorf("left %q", r.Left)
	}
}

// The accounts there before the first write are what tells the kit's account
// from anyone else's: if they cannot be read, nothing is written.
func TestAnUnreadableBeforeRefusesBeforeAnyWrite(t *testing.T) {
	url, seen := wrapped(t, func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
		if r.URL.Path == "/subjects" {
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
		return false
	})
	k, err := newKit(context.Background(), config(url, true))
	if err != nil {
		t.Fatal(err)
	}
	k.reads()
	if err := k.mutate(); !errors.Is(err, ErrReadsFailed) {
		t.Errorf("mutate answered %v, want ErrReadsFailed", err)
	}
	if w := writes(seen()); len(w) > 0 {
		t.Errorf("sent %v", w)
	}
}

// An interrupt during the reads is an interrupt: exit 130, not a refusal, and
// what was never answered because of it is not counted against the add-on.
func TestAnInterruptDuringReadsIsAnInterrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url, seen := serve(t, testSecret, func(r *http.Request, _ []byte, answered bool) {
		if !answered && strings.HasPrefix(r.URL.Path, "/values/") {
			cancel()
		}
	})
	r, err := Run(ctx, config(url, true))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Run answered %v, want ErrInterrupted", err)
	}
	if r.MustFailures != 0 {
		t.Errorf("an interrupted clean run reports %d MUST failures: %v", r.MustFailures, failures(r))
	}
	if w := writes(seen()); len(w) > 0 {
		t.Errorf("sent %v", w)
	}
}

// bystander makes account 1001, bound to someone else, before the kit runs,
// and turns it off again unless on.
func bystander(t *testing.T, url string, on bool) {
	t.Helper()
	k, err := newKit(context.Background(), config(url, true))
	if err != nil {
		t.Fatal(err)
	}
	k.cfg.Subject, k.cfg.Email = "conformance-bystander", "randy.orton@example.org"
	k.m = &manifest{account: "enabled"}
	plan := objects(k.send(request{method: http.MethodPost, target: "/plan", body: k.planBody(map[string]any{"enabled": true})}).doc()["outcomes"])[0]
	k.send(request{method: http.MethodPost, target: "/apply", body: k.applyBody("bystander", str(plan, "fingerprint"), map[string]any{"enabled": true})})
	if !on {
		plan = objects(k.send(request{method: http.MethodPost, target: "/plan", body: k.planBody(map[string]any{"enabled": false})}).doc()["outcomes"])[0]
		k.send(request{method: http.MethodPost, target: "/apply", body: k.applyBody("bystander-off", str(plan, "fingerprint"), map[string]any{"enabled": false})})
	}
}

// Once a foreign account has been seen, no apply or operation for the
// subject or any other leaves the kit, whoever asks, the end of the run
// included; reads still do.
func TestAFrozenKitSendsNoWriteToItsSubject(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	k, err := newKit(context.Background(), config(url, true))
	if err != nil {
		t.Fatal(err)
	}
	k.foreign, k.cleaning = []string{"1001"}, true
	for _, target := range []string{"/apply", "/operations/password.set"} {
		if ex := k.send(request{method: http.MethodPost, target: target, body: map[string]any{"subject": k.cfg.Subject}}); ex.err == nil {
			t.Errorf("%s was sent", target)
		}
	}
	// Any subject: the -other replay probe must not go out after a freeze either.
	if ex := k.send(request{method: http.MethodPost, target: "/apply", body: map[string]any{"subject": k.cfg.Subject + "-other"}}); ex.err == nil {
		t.Error("an apply for another subject was sent after a freeze")
	}
	k.send(request{method: http.MethodGet, target: "/health"})
	if got := seen(); !slices.Equal(got, []string{"GET /health"}) {
		t.Errorf("reached the add-on: %v", got)
	}
}

func account(t *testing.T, url, id string) string {
	for _, s := range subjects(t, url) {
		if s["account_id"] == id {
			// Who the add-on says it belongs to is not the account: a rebinding
			// defect moves the subject, and no write of the kit's made that.
			delete(s, "subject")
			raw, _ := json.Marshal(s)
			return string(raw)
		}
	}
	return ""
}

// The add-on answers the kit's create with an account that was already there.
// The kit stops at once: it never converges, replays or disables that account,
// and the last line names it as untouched, never "disable it by hand".
func TestACreateThatAdoptsAnExistingAccountStopsTheRun(t *testing.T) {
	url, _ := serve(t, testSecret, nil, reference.AdoptsExisting)
	bystander(t, url, true)
	before := account(t, url, "1001")
	r := run(t, config(url, true))
	if after := account(t, url, "1001"); after != before || before == "" {
		t.Errorf("the adopted account changed:\n before %s\n after  %s", before, after)
	}
	if r.Status("create-is-new") != "fail" || r.Status("plan-equals-apply") != "fail" || r.Status("replay") != "skip" {
		t.Errorf("create-is-new %s, plan-equals-apply %s, replay %s", r.Status("create-is-new"), r.Status("plan-equals-apply"), r.Status("replay"))
	}
	if !strings.Contains(r.Left, "account_id 1001, which the kit does not own (it may have been made by the writes listed); what of the kit's may have reached it: ") ||
		!strings.Contains(r.Left, "create: apply {") || !strings.Contains(r.Left, "(answered 200 naming account_id 1001)") ||
		!strings.HasSuffix(r.Left, "nothing after that: check it") || strings.Contains(r.Left, "by hand") {
		t.Errorf("left %q", r.Left)
	}
	// What the stop cut short says so, in words of its own.
	for _, res := range r.Results {
		if (res.ID == "replay.refusal" || res.ID == "strict-requests") &&
			(res.Status != "skip" || len(res.Detail) == 0 || !strings.HasPrefix(res.Detail[0], "not judged: the run stopped before")) {
			t.Errorf("%s: %s %v", res.ID, res.Status, res.Detail)
		}
	}
}

// Interrupted right after the create answered someone else's account, before
// anything else is checked: the account is still never the kit's to disable,
// and the last line never tells an operator to disable it by hand.
func TestAnInterruptAfterAnAdoptingCreateNeverClaimsTheAccount(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var armed, created atomic.Bool
	url, _ := serve(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		switch {
		case armed.Load() && answered && r.URL.Path == "/apply" && bytes.Contains(body, []byte(`"enabled":true`)) &&
			bytes.Contains(body, []byte(`"fingerprint":"`)) && !bytes.Contains(body, []byte("conformance-wrong-fingerprint")):
			created.Store(true)
		case !answered && created.Load() && r.URL.Path == "/health":
			cancel()
		}
	}, reference.AdoptsExisting)
	bystander(t, url, true)
	armed.Store(true)
	before := account(t, url, "1001")
	r, err := Run(ctx, config(url, true))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Run answered %v", err)
	}
	if strings.Contains(r.Left, "by hand") || !strings.Contains(r.Left, "(answered 200 naming account_id 1001); nothing after that: check it") {
		t.Errorf("left %q", r.Left)
	}
	if after := account(t, url, "1001"); after != before {
		t.Errorf("the adopted account changed:\n before %s\n after  %s", before, after)
	}
}

// A truncated list of accounts proves nothing about which existed, so the kit
// writes nothing.
func TestATruncatedBeforeRefusesBeforeAnyWrite(t *testing.T) {
	url, seen := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		if r.URL.Path != "/subjects" {
			return false
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		var doc map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &doc)
		doc["truncated"] = true
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
		return true
	})
	r, err := Run(context.Background(), config(url, true))
	if !errors.Is(err, ErrReadsFailed) {
		t.Errorf("Run answered %v, want ErrReadsFailed", err)
	}
	if w := writes(seen()); len(w) > 0 {
		t.Errorf("sent %v", w)
	}
	for _, res := range r.Results {
		if res.ID == "fingerprint" && (len(res.Detail) == 0 || !strings.Contains(res.Detail[0], "truncated")) {
			t.Errorf("the refusal says %v", res.Detail)
		}
	}
}

// After an interrupt nothing passes that was not fully judged before it: the
// checks judged over the whole run are not judged, and an echoed secret the
// kit never saw answered is not a pass for operations.secret.
func TestAnInterruptedRunPassesNothingItDidNotFinishJudging(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url, _ := serve(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		if !answered && r.URL.Path == "/operations/password.set" && bytes.Contains(body, []byte("conformance-canary-")) {
			cancel()
		}
	}, reference.EchoesSecret)
	r, err := Run(ctx, config(url, true))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Run answered %v", err)
	}
	for _, id := range append([]string{"operations", "lifecycle"}, spansTheRun...) {
		if got := r.Status(id); got == "pass" {
			t.Errorf("%s says pass after an interrupt it was not finished judging", id)
		}
	}
	if r.Status("transport.query") != "pass" || r.Status("fingerprint") != "pass" {
		t.Errorf("checks finished before the interrupt lost their verdict: transport.query %s, fingerprint %s",
			r.Status("transport.query"), r.Status("fingerprint"))
	}
}

// An interrupt between the reads and the first write (here, during the plan
// that proves the subject new) is an interrupt, not a refusal.
func TestAnInterruptBeforeTheFirstWriteIsAnInterrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	plans := 0
	url, seen := serve(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		if !answered && r.URL.Path == "/plan" && bytes.Contains(body, []byte(`"enabled":true`)) {
			if plans++; plans == 2 {
				cancel()
			}
		}
	})
	r, err := Run(ctx, config(url, true))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Run answered %v, want ErrInterrupted", err)
	}
	if w := writes(seen()); len(w) > 0 {
		t.Errorf("sent %v", w)
	}
	for _, res := range r.Results {
		if res.ID == "fingerprint" && !slices.Equal(res.Detail, []string{"not reached: the run was interrupted"}) {
			t.Errorf("the report says %v, not that the run was interrupted", res.Detail)
		}
	}
}

// The add-on binds the kit's subject to a member's existing account on the
// very first write (the withdraw-only probe, which it carries out on that
// account) although its plan said "no account". The kit sends nothing more to
// the subject, and the last line says exactly what of its own reached the
// account: that one {enabled:false}, and nothing after.
func TestABindingBeforeTheCreateStopsEveryWrite(t *testing.T) {
	url, seen := serve(t, testSecret, nil, reference.BindsOnWithdraw)
	bystander(t, url, true)
	stateOf := func() map[string]any {
		for _, s := range subjects(t, url) {
			if s["account_id"] == "1001" {
				return s["state"].(map[string]any)
			}
		}
		return nil
	}
	before, from := stateOf(), len(seen())
	r := run(t, config(url, true))
	after := stateOf()
	for name, v := range before {
		want := v
		if name == "enabled" {
			want = false // the one write that reached it
		}
		if !same(after[name], want) {
			t.Errorf("%s of the bound account went from %v to %v", name, v, after[name])
		}
	}
	applies := 0
	for _, req := range writes(seen()[from:]) {
		if req == "POST /apply" || strings.HasPrefix(req, "POST /operations/") {
			applies++
		}
	}
	if applies != 1 {
		t.Errorf("%d applies or operations reached the add-on, want only the first", applies)
	}
	if r.Status("fingerprint") != "skip" || r.Status("strict-requests") == "fail" {
		t.Errorf("after the subject was bound elsewhere the kit went on: fingerprint %s, strict-requests %s",
			r.Status("fingerprint"), r.Status("strict-requests"))
	}
	if r.Status("bound-to-created") != "fail" || !strings.Contains(r.Left, `account_id 1001, which the kit does not own (it may have been made by the writes listed); `+
		`what of the kit's may have reached it: withdraw-only: apply {"enabled":false} (answered 200 naming account_id 1001); nothing after that: check it`) {
		t.Errorf("bound-to-created %s, left %q", r.Status("bound-to-created"), r.Left)
	}
}

func notJudged(t *testing.T, r *Report, ids ...string) {
	t.Helper()
	for _, res := range r.Results {
		if slices.Contains(ids, res.ID) && (res.Status != "skip" || len(res.Detail) == 0 || !strings.HasPrefix(res.Detail[0], "not judged: ")) {
			t.Errorf("%s: %s %v, want not judged", res.ID, res.Status, res.Detail)
		}
	}
}

// The add-on never refused the apply sent while read_only, so re-sending that
// call proves nothing about remembered refusals: not judged, never pass.
func TestAnUnrefusedApplyIsNotReSentAsARefusal(t *testing.T) {
	url, _ := serve(t, testSecret, nil, reference.IgnoresReadOnly)
	r := run(t, config(url, true))
	if r.Status("lifecycle") != "fail" {
		t.Errorf("lifecycle %s", r.Status("lifecycle"))
	}
	notJudged(t, r, "replay.refusal")
}

// The add-on never goes read_only: the lifecycle probes that the strict and
// refusal checks still needed never ran, so neither passes.
func TestALifecycleThatNeverStartsLeavesItsChecksNotJudged(t *testing.T) {
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
		if r.URL.Path == "/lifecycle" {
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
		return false
	})
	r, _ := Run(context.Background(), config(url, true))
	notJudged(t, r, "strict-requests", "replay.refusal")
}

// password.set is never sent because its subject cannot be planned: what it
// would have proved for the strict and health checks is not judged.
func TestAnOperationNeverSentLeavesItsChecksNotJudged(t *testing.T) {
	var unknownSent atomic.Bool
	failed := false
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
		switch {
		case r.URL.Path == "/operations/conformance.unknown":
			unknownSent.Store(true)
		case r.URL.Path == "/plan" && unknownSent.Load() && !failed:
			failed = true
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
		return false
	})
	r, _ := Run(context.Background(), config(url, true))
	notJudged(t, r, "strict-requests", "health")
}

// password.set for the kit's subject answers with another account's id. That
// is foreign like any other reply: nothing more is sent to the subject, and
// the last line lists the operation (never its password) as what may have
// reached that account.
func TestAPasswordSetNamingAnotherAccountFreezesTheSubject(t *testing.T) {
	url, seen := serve(t, testSecret, nil, reference.OperationNamesOther)
	bystander(t, url, true)
	before, from := account(t, url, "1001"), len(seen())
	r := run(t, config(url, true))
	if after := account(t, url, "1001"); after != before {
		t.Errorf("the named account changed:\n before %s\n after  %s", before, after)
	}
	// The first password.set is the missing-parameter probe (400); the second
	// is the one answered with another account's id.
	var after []string
	for i, n := from, 0; i < len(seen()); i++ {
		if seen()[i] == "POST /operations/password.set" {
			if n++; n == 2 {
				after = writes(seen()[i+1:])
				break
			}
		}
	}
	for _, w := range after {
		if w == "POST /apply" || strings.HasPrefix(w, "POST /operations/") {
			t.Errorf("%s was sent to the subject after password.set named another account", w)
		}
	}
	if r.Status("bound-to-created") != "fail" || !strings.Contains(r.Left, "operations: password.set with parameters [password] (values not shown) (answered 200 naming account_id 1001)") ||
		strings.Contains(r.Left, "conformance-canary-") {
		t.Errorf("bound-to-created %s, left %q", r.Status("bound-to-created"), r.Left)
	}
}

// An account appears after the kit read the accounts that existed, and the
// add-on's plan for the withdraw-only probe names it. A correct add-on cannot
// name an account for a subject proven unbound, so it is foreign: the
// withdraw is never sent, and nothing of the kit's touched it.
func TestAnAccountNamedBeforeAnyWriteIsNeverWrittenTo(t *testing.T) {
	plans := 0
	url, seen := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		if r.URL.Path != "/plan" {
			return false
		}
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if bytes.Contains(body, []byte(`"enabled":true`)) {
			plans++
		}
		if plans < 2 || !bytes.Contains(body, []byte(`"desired":{"enabled":false}`)) {
			return false
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		var doc map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &doc)
		out := doc["outcomes"].([]any)[0].(map[string]any)
		out["account_id"], out["username"], out["standing"] = "2001", "kofi-kingston", map[string]any{"usable": true, "waiting_on": "none"}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(doc)
		return true
	})
	r := run(t, config(url, true))
	if w := writes(seen()); slices.Contains(w, "POST /apply") || slices.ContainsFunc(w, func(s string) bool { return strings.HasPrefix(s, "POST /operations/") }) {
		t.Errorf("a write was sent to the subject: %v", w)
	}
	if r.Status("bound-to-created") != "fail" ||
		r.Left != `no account of the kit's own; subject "conformance-self-test" was answered with account_id 2001, which the kit does not own and did not touch: check it` {
		t.Errorf("bound-to-created %s, left %q", r.Status("bound-to-created"), r.Left)
	}
}

// The withdraw-only probe binds a member's existing account and carries the
// withdraw out on it, and its reply never comes back. The final plan names
// that account: foreign, nothing more is sent to it, and the last line names
// the unanswered withdraw as what may have reached it.
func TestAnUnansweredWithdrawThatBoundAnAccountIsOwnedUpTo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var armed, withdrawing atomic.Bool
	released := make(chan struct{})
	defer close(released)
	// The withdraw reaches the subject and takes effect (it binds the account),
	// and only then is the run cancelled and the reply held back. Cancelling on
	// arrival let Run read the subject before the withdraw had landed: the
	// reference had not yet leased the call (reference.go:1003), so the kit's
	// drained() saw in_flight 0 and read the final plan early.
	url, _ := serveRewriting(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		if armed.Load() && !answered && r.URL.Path == "/apply" && bytes.Contains(body, []byte(`"desired":{"enabled":false}`)) {
			withdrawing.Store(true)
		}
	}, func(r *http.Request, reply []byte) []byte {
		if withdrawing.CompareAndSwap(true, false) {
			cancel()
			<-released
		}
		return reply
	}, nil, reference.BindsOnWithdraw)
	bystander(t, url, true)
	stateBefore := subjects(t, url)[0]["state"].(map[string]any)
	armed.Store(true)
	r, err := Run(ctx, config(url, true))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Run answered %v", err)
	}
	stateAfter := subjects(t, url)[0]["state"].(map[string]any)
	for name, v := range stateBefore {
		if want := map[bool]any{true: false, false: v}[name == "enabled"]; !same(stateAfter[name], want) {
			t.Errorf("%s of the bound account went from %v to %v", name, v, stateAfter[name])
		}
	}
	if !strings.Contains(r.Left, `account_id 1001, which the kit does not own (it may have been made by the writes listed); what of the kit's may have reached it: `+
		`withdraw-only: apply {"enabled":false} (unanswered); nothing after that: check it`) {
		t.Errorf("left %q", r.Left)
	}
}

// owner() is the kit's one rule for whose account an id is; each branch.
// absent is the key missing; every other case puts id under account_id.
func TestOwnerIsTheOneRule(t *testing.T) {
	const absent = "(absent)"
	for _, tc := range []struct {
		name             string
		created          string
		foreign          []string
		id               any
		claim            bool
		want             ownership
		wantCreatedAfter string
	}{
		{"no account named", "", nil, absent, true, unnamed, ""},
		{"account_id null, even on the create", "", nil, nil, true, foreign, ""},
		{"account_id empty, even on the create", "", nil, "", true, foreign, ""},
		{"the creating apply's new account, labelled", "", nil, "2001", true, ours, "2001"},
		{"the creating apply's new account, a member's", "", nil, "member:2001", true, foreign, ""},
		{"a create naming an account that was there", "", nil, "1001", true, foreign, ""},
		{"a create after something foreign", "", []string{"9"}, "2001", true, foreign, ""},
		{"a new account named by anything but the create", "", nil, "2001", false, foreign, ""},
		{"a non-string id, even on the create", "", nil, json.Number("2001"), true, foreign, ""},
		{"the kit's account", "2001", nil, "2001", false, ours, "2001"},
		{"the kit's account, as a number", "2001", nil, json.Number("2001"), false, foreign, "2001"},
		{"null once the kit has an account", "2001", nil, nil, false, foreign, "2001"},
		{"another account once the kit has one", "2001", nil, "1001", false, foreign, "2001"},
		{"a second create never claims again", "2001", nil, "2002", true, foreign, "2001"},
	} {
		k := &kit{before: []string{"1001"}, foreign: tc.foreign}
		k.created.id = tc.created
		reply := map[string]any{"account_id": tc.id, "username": "conformance-x"}
		if id, ok := tc.id.(string); ok && strings.HasPrefix(id, "member:") {
			reply = map[string]any{"account_id": strings.TrimPrefix(id, "member:"), "username": "kofi-kingston"}
		}
		if tc.id == absent {
			reply = map[string]any{}
		}
		if got := k.owner(reply, tc.claim); got != tc.want || k.created.id != tc.wantCreatedAfter {
			t.Errorf("%s: owner %v, created %q; want %v, %q", tc.name, got, k.created.id, tc.want, tc.wantCreatedAfter)
		}
	}
}

// rewrite serves r through h and lets edit change the JSON reply.
func rewrite(w http.ResponseWriter, r *http.Request, h http.Handler, edit func(doc map[string]any)) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	var doc map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &doc)
	if doc != nil {
		edit(doc)
	}
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	_ = json.NewEncoder(w).Encode(doc)
}

// The create fails (500) after making the account, and the end-of-run plan
// answers account_id null. null is not an account the kit owns: no write is
// sent to the subject, and the last line names it with what may have reached it.
func TestANullAccountInTheFinalPlanGetsNoWrite(t *testing.T) {
	var createFailed atomic.Bool
	url, seen := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		switch {
		case r.URL.Path == "/apply" && !createFailed.Load():
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			createFailed.Store(rec.Code == 500)
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return true
		case r.URL.Path == "/plan" && createFailed.Load():
			rewrite(w, r, h, func(doc map[string]any) {
				for _, o := range doc["outcomes"].([]any) {
					if o := o.(map[string]any); o["account_id"] != nil {
						o["account_id"] = nil
					}
				}
			})
			return true
		}
		return false
	}, reference.FailsAfterCreate)
	r := run(t, config(url, true))
	// The create is the last apply: the end of the run sends none to null.
	if w := writes(seen()); len(w) == 0 || w[len(w)-1] != "POST /apply" || slices.Contains(w, "POST /operations/password.set") {
		t.Errorf("writes %v", w)
	}
	if list := subjects(t, url); len(list) != 1 || list[0]["state"].(map[string]any)["enabled"] != true {
		t.Errorf("the account behind the null was written to: %v", list)
	}
	if r.Status("bound-to-created") != "fail" ||
		!strings.Contains(r.Left, `was answered with account_id null, which the kit does not own (it may have been made by the writes listed)`) ||
		!strings.Contains(r.Left, "create: apply {") {
		t.Errorf("bound-to-created %s, left %q", r.Status("bound-to-created"), r.Left)
	}
}

// The creating apply answers account_id "". An empty id is never an account
// the kit can own: create-is-new and bound-to-created fail, nothing more is
// written, and the last line says so.
func TestAnEmptyAccountIDFromTheCreateIsForeign(t *testing.T) {
	url, seen := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		if r.URL.Path != "/apply" {
			return false
		}
		rewrite(w, r, h, func(doc map[string]any) {
			if _, ok := doc["account_id"]; ok && doc["effect"] == "applied" {
				doc["account_id"] = ""
			}
		})
		return true
	})
	r := run(t, config(url, true))
	if r.Status("create-is-new") != "fail" || r.Status("bound-to-created") != "fail" {
		t.Errorf("create-is-new %s, bound-to-created %s", r.Status("create-is-new"), r.Status("bound-to-created"))
	}
	applies := 0
	for _, w := range writes(seen()) {
		if w == "POST /apply" || strings.HasPrefix(w, "POST /operations/") {
			applies++
		}
	}
	// withdraw-only, stale (2), fingerprint (2), strict (3), exact-names (3), create: nothing after the create.
	if applies != 12 {
		t.Errorf("%d applies were sent, want 12 (none after the create): %v", applies, writes(seen()))
	}
	if !strings.HasPrefix(r.Left, `no account of the kit's own; subject "conformance-self-test" was answered with account_id "", 1001, which the kit does not own`) ||
		!strings.Contains(r.Left, `(answered 200 naming account_id "")`) {
		t.Errorf("left %q", r.Left)
	}
}

// The withdraw at the end confirmed the account off, but the add-on never
// reports in_flight 0, so the end-of-run plan is never read: the account is
// NOT confirmed disabled, and bound-to-created is not judged.
func TestAnAddOnThatNeverDrainsLeavesTheAccountUnconfirmed(t *testing.T) {
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		if r.URL.Path != "/health" {
			return false
		}
		rewrite(w, r, h, func(doc map[string]any) { doc["in_flight"], doc["drained"] = 1, false })
		return true
	})
	cfg := config(url, true)
	cfg.DrainWait = 300 * time.Millisecond
	r := run(t, cfg)
	if r.Status("withdraw-only.existing") != "pass" {
		t.Errorf("withdraw-only.existing %s", r.Status("withdraw-only.existing"))
	}
	if !strings.HasPrefix(r.Left, `account "conformance-self-test" (account_id 1002) on target "reference", NOT confirmed disabled `+
		`(the add-on never reported in_flight 0, so a write may still land): disable it by hand`) {
		t.Errorf("left %q", r.Left)
	}
	notJudged(t, r, "bound-to-created")
}

// password.set answers 200 and, unseen, rebinds the subject to a member's
// account; an operation's reply names no account either way. The next plan
// names the member's account. The last line must list that password.set as
// what may have reached it, since nothing proved it reached the kit's own.
func TestAPasswordSetBeforeARebindIsListed(t *testing.T) {
	url, _ := serve(t, testSecret, nil, reference.RebindsOnOperation)
	bystander(t, url, true)
	before := account(t, url, "1001")
	r := run(t, config(url, true))
	if after := account(t, url, "1001"); after != before {
		t.Errorf("the member's account changed after it was named:\n before %s\n after  %s", before, after)
	}
	if r.Status("bound-to-created") != "fail" || !strings.Contains(r.Left, "account_id 1001, which the kit does not own") ||
		!strings.Contains(r.Left, "operations: password.set with parameters [password] (values not shown) (answered 200)") {
		t.Errorf("bound-to-created %s, left %q", r.Status("bound-to-created"), r.Left)
	}
}

// The plan for the kit's existing account names no account at all: the
// subject is bound to nothing it can see, which bound-to-created fails.
func TestAPlanNamingNoAccountAfterTheCreateFails(t *testing.T) {
	url, _ := serve(t, testSecret, nil, reference.PlanForgetsAccount)
	r := run(t, config(url, true))
	for _, res := range r.Results {
		if res.ID == "bound-to-created" && (res.Status != "fail" || !strings.Contains(strings.Join(res.Detail, "; "),
			"the subject was bound to 1001 and the reply names no account")) {
			t.Errorf("bound-to-created %s %v", res.Status, res.Detail)
		}
	}
	if strings.HasPrefix(r.Left, "one disabled account") {
		t.Errorf("left %q: the end-of-run plan named no account, so the account is not confirmed", r.Left)
	}
}

// The create is answered with a member's account made at that moment: not
// there before the run, but not labelled as the kit's. It is never claimed:
// foreign, nothing more is written, and the last line says so.
func TestACreateAnsweredWithAMembersAccountIsNotClaimed(t *testing.T) {
	url, seen := serve(t, testSecret, nil, reference.CreateAnswersMember)
	r := run(t, config(url, true))
	if r.Status("create-is-new") != "fail" || r.Status("bound-to-created") != "fail" {
		t.Errorf("create-is-new %s, bound-to-created %s", r.Status("create-is-new"), r.Status("bound-to-created"))
	}
	if w := writes(seen()); len(w) == 0 || w[len(w)-1] != "POST /apply" || slices.Contains(w, "POST /operations/password.set") {
		t.Errorf("writes after the create: %v", w)
	}
	list := subjects(t, url)
	if len(list) != 1 || list[0]["username"] != "kofi-kingston" || list[0]["state"].(map[string]any)["enabled"] != true {
		t.Errorf("the member's account was written to: %v", list)
	}
	if !strings.HasPrefix(r.Left, `no account of the kit's own; subject "conformance-self-test" was answered with account_id 1001, which the kit does not own`) ||
		!strings.Contains(r.Left, "(answered 200 naming account_id 1001)") {
		t.Errorf("left %q", r.Left)
	}
}

// A create reply without a username is claimed by the /subjects read, when
// the account there is labelled as the kit's: the clean run is unchanged.
func TestAClaimWithoutAUsernameReadsSubjects(t *testing.T) {
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		if r.URL.Path != "/apply" {
			return false
		}
		rewrite(w, r, h, func(doc map[string]any) { delete(doc, "username") })
		return true
	})
	r := run(t, config(url, true))
	if f := failures(r); len(f) != 0 || r.Left != leftOne {
		t.Errorf("failures %v, left %q", f, r.Left)
	}
}

// -email names the account on some targets, so it must carry the label too.
func TestAnUnlabelledEmailIsRefused(t *testing.T) {
	cfg := config("https://127.0.0.1:1", true)
	cfg.Email = "seth.rollins@example.org"
	if _, err := Run(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "-email must begin") {
		t.Errorf("Run answered %v", err)
	}
}

// The subject is rebound to a member's account and, from then on, plans name
// no account at all. Every write after the create waits for a plan naming the
// kit's own account just before it: none comes, so no write is sent (not the
// next converge, not password.set), the member's account is untouched, and
// the kit's own account is reported as not confirmed disabled.
func TestNoWriteFollowsAPlanThatNamesNoAccount(t *testing.T) {
	url, seen := serve(t, testSecret, nil, reference.RebindsQuietly)
	bystander(t, url, true)
	before, from := account(t, url, "1001"), len(seen())
	r := run(t, config(url, true))
	if after := account(t, url, "1001"); after != before {
		t.Errorf("the member's account changed:\n before %s\n after  %s", before, after)
	}
	sent := seen()[from:]
	if slices.Contains(sent, "POST /operations/password.set") {
		t.Error("password.set was sent after a plan named no account")
	}
	// The replay is the last apply: it is what rebinds, and nothing follows it.
	var applies []int
	for i, req := range sent {
		if req == "POST /apply" {
			applies = append(applies, i)
		}
	}
	if last := applies[len(applies)-1]; slices.ContainsFunc(sent[last+1:], func(req string) bool { return req == "POST /apply" }) {
		t.Error("an apply followed the rebind")
	}
	if r.Status("bound-to-created") != "fail" || !strings.Contains(r.Left, "NOT confirmed disabled (during replay the plan read before a write for the subject named no account, not the kit's account 1002)") ||
		strings.Contains(r.Left, "account_id ,") {
		t.Errorf("bound-to-created %s, left %q", r.Status("bound-to-created"), r.Left)
	}
}

// The create makes the account and answers 200 naming none. The kit never
// owns it; the end-of-run plan names it, and the last line lists the create as
// what may have made it, never "did not touch".
func TestACreateNamingNoAccountIsListed(t *testing.T) {
	url, _ := serve(t, testSecret, nil, reference.CreateOmitsAccount)
	r := run(t, config(url, true))
	if strings.Contains(r.Left, "did not touch") || !strings.Contains(r.Left, "account_id 1001, which the kit does not own") ||
		!strings.Contains(r.Left, "create: apply {") || !strings.Contains(r.Left, "(answered 200)") {
		t.Errorf("left %q", r.Left)
	}
}

// Every write after the create waits for a plan naming the kit's own account
// read just before it. Here plans start naming no account from the n-th plan
// after the create on, which puts the first such plan in each step in turn
// (replay, the converges, operations, lifecycle, the end-of-run disable): no
// apply or operation may follow it, whichever step it lands in.
func TestEveryWriteAfterTheCreateWaitsForAPlanNamingTheKitsAccount(t *testing.T) {
	for n := int32(1); n <= 16; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			var created atomic.Bool
			var plans, requests, firstStripped atomic.Int32
			url, seen := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
				i := requests.Add(1)
				switch {
				case r.URL.Path == "/apply" && !created.Load():
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, r)
					created.Store(rec.Code == 200 && bytes.Contains(rec.Body.Bytes(), []byte(`"account_id"`)))
					for k, v := range rec.Header() {
						w.Header()[k] = v
					}
					w.WriteHeader(rec.Code)
					_, _ = w.Write(rec.Body.Bytes())
					return true
				case r.URL.Path == "/plan" && created.Load() && plans.Add(1) >= n:
					firstStripped.CompareAndSwap(0, i)
					rewrite(w, r, h, func(doc map[string]any) {
						for _, o := range doc["outcomes"].([]any) {
							delete(o.(map[string]any), "account_id")
							delete(o.(map[string]any), "standing")
							o.(map[string]any)["effect"] = "apply" // and says there is something to do
						}
					})
					return true
				}
				return false
			})
			r := run(t, config(url, true))
			at := int(firstStripped.Load())
			if at == 0 {
				t.Skipf("the run read fewer than %d plans after the create", n)
			}
			for _, req := range seen()[at:] {
				if req == "POST /apply" || strings.HasPrefix(req, "POST /operations/") {
					t.Errorf("%s was sent after the plan before it named no account (plan %d after the create)", req, n)
				}
			}
			if strings.HasPrefix(r.Left, "one disabled account") && n < 16 {
				t.Errorf("left %q", r.Left)
			}
		})
	}
}

// send itself refuses a write to the subject after the create that did not
// come through toOwned, so no step can bypass the gate.
func TestSendRefusesAnUngatedWriteAfterTheCreate(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	k, err := newKit(context.Background(), config(url, true))
	if err != nil {
		t.Fatal(err)
	}
	k.created.id = "1001"
	for _, target := range []string{"/apply", "/operations/password.set"} {
		if ex := k.send(request{method: http.MethodPost, target: target, body: map[string]any{"subject": k.cfg.Subject}}); ex.err == nil {
			t.Errorf("an ungated %s was sent", target)
		}
	}
	if len(seen()) != 0 {
		t.Errorf("reached the add-on: %v", seen())
	}
}

// Without -mutate nothing is written, so log_records never has to move: the
// health check cannot pass on reads alone (nor required-fields on apply
// replies it never saw).
func TestReadsOnlyDoesNotPassWhatOnlyWritesCanJudge(t *testing.T) {
	url, _ := serve(t, testSecret, nil, reference.LogNeverMoves)
	r := run(t, config(url, false))
	notJudged(t, r, "health", "required-fields")
}

// The accounts before the first write must be a current read: an answer from
// a mirror proves nothing about which accounts exist now.
func TestAMirroredBeforeRefusesBeforeAnyWrite(t *testing.T) {
	url, seen := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		if r.URL.Path != "/subjects" {
			return false
		}
		rewrite(w, r, h, func(doc map[string]any) {
			doc["current"], doc["stale"] = false, map[string]any{"reason": "cached"}
		})
		return true
	})
	r, err := Run(context.Background(), config(url, true))
	if !errors.Is(err, ErrReadsFailed) {
		t.Errorf("Run answered %v, want ErrReadsFailed", err)
	}
	if w := writes(seen()); len(w) > 0 {
		t.Errorf("sent %v", w)
	}
	for _, res := range r.Results {
		if res.ID == "fingerprint" && (len(res.Detail) == 0 || !strings.Contains(res.Detail[0], "not a current read")) {
			t.Errorf("the refusal says %v", res.Detail)
		}
	}
}

// storageServing makes the reference declare the storage profile's reads and
// answers them itself: /reach with taken, /homes always now.
func storageServing(t *testing.T, reachTaken func() string) string {
	t.Helper()
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		switch r.URL.Path {
		case "/capabilities":
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != http.StatusOK { // the transport probes' refusals pass through as sent
				maps.Copy(w.Header(), rec.Header())
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
				return true
			}
			var doc map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &doc)
			doc["kind"] = "storage"
			doc["features"] = append(doc["features"].([]any), "storage.reach", "storage.homes")
			_ = json.NewEncoder(w).Encode(doc)
		case "/reach":
			_, _ = fmt.Fprintf(w, `{"taken_at":%q,"current":true,"groups":{},"everyone":[]}`, reachTaken())
		case "/homes":
			_, _ = fmt.Fprintf(w, `{"homes":[],"quota_read":true,"taken_at":%q,"current":true}`, now)
		default:
			return false
		}
		return true
	})
	return url
}

// A storage add-on's /reach and /homes are held to `current` like /subjects:
// a five-minute cache served as current: true fails; a read that is one passes.
func TestTheStorageProfilesReadsAreHeldToCurrent(t *testing.T) {
	cachedAt := time.Now().UTC().Format(time.RFC3339Nano)
	r := run(t, config(storageServing(t, func() string { return cachedAt }), false))
	if r.Status("current") != "fail" {
		t.Errorf("a cached /reach answering current: true passed current: %s", r.Status("current"))
	}
	r = run(t, config(storageServing(t, func() string { return time.Now().UTC().Format(time.RFC3339Nano) }), false))
	if r.Status("current") != "pass" {
		t.Errorf("a live /reach failed current: %+v", failures(r))
	}
	if r.Status("transport.refusals") != "pass" || r.Status("transport.query") != "pass" {
		t.Errorf("the storage wrapper spoils the add-on's refusals: %+v", failures(r))
	}
}

// Every /health of a run is held to what Syndra anchors the log by: the count
// never falls, the same count keeps the same head, a higher count moves it.
func TestTheLogIsHeldToTheAnchorRules(t *testing.T) {
	health := func(head string, records int) *exchange {
		return &exchange{method: http.MethodGet, target: "/health", status: http.StatusOK,
			body: []byte(fmt.Sprintf(`{"log_head":%q,"log_records":%d}`, head, records))}
	}
	for _, tc := range []struct {
		name  string
		reads []*exchange
		fails bool
	}{
		{"extended", []*exchange{health("a", 1), health("a", 1), health("b", 2)}, false},
		{"records fell", []*exchange{health("b", 2), health("a", 1)}, true},
		{"rewritten in place", []*exchange{health("a", 1), health("b", 1)}, true},
		{"a new record kept the head", []*exchange{health("a", 1), health("a", 2)}, true},
	} {
		k := &kit{log: tc.reads}
		c := &check{}
		k.logAnchored(c)
		if failed := len(c.fails) > 0; failed != tc.fails {
			t.Errorf("%s: failed %v (%v), want %v", tc.name, failed, c.fails, tc.fails)
		}
	}
}

// A limit in state is the effective limit, one value: two values read as a
// drift finding in Syndra, so /subjects carrying them fails subjects.
func TestALimitInStateHoldsOneValue(t *testing.T) {
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		if r.URL.Path != "/subjects" {
			return false
		}
		rewrite(w, r, h, func(doc map[string]any) {
			doc["subjects"] = []any{map[string]any{"id": "1001", "username": "rey_mysterio", "account_id": "1001",
				"state":    map[string]any{"enabled": true, "job_seconds": []any{"0", "5368709120"}},
				"standing": map[string]any{"usable": true, "waiting_on": "none"}}}
		})
		return true
	})
	if r := run(t, config(url, false)); r.Status("subjects") != "fail" {
		t.Errorf("a limit holding two values in state passed subjects: %s", r.Status("subjects"))
	}
}

// A /subjects reply that is not current may come from a copy older than
// /values, so the value it shows outside the managed set proves nothing:
// unlisted-hidden is skipped with the reason, never failed on it. The first run
// leaves an account holding lobby; the second reads it from a stale reply.
func TestUnlistedHiddenIsNotJudgedFromAStaleReply(t *testing.T) {
	var stale atomic.Bool
	url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if !stale.Load() || r.URL.Path != "/subjects" {
			return reply
		}
		return bytes.Replace(reply, []byte(`"current":true`), []byte(`"current":false,"stale":{"reason":"cached"}`), 1)
	}, nil, reference.StateShowsUnlisted)
	if r, err := Run(context.Background(), config(url, true)); err != nil && !errors.Is(err, ErrReadsFailed) {
		t.Fatal(err)
	} else if r.Status("unlisted-hidden") != "fail" {
		t.Fatalf("the current run must catch lobby, got %s", r.Status("unlisted-hidden"))
	}

	stale.Store(true)
	r, err := Run(context.Background(), config(url, false))
	if err != nil && !errors.Is(err, ErrReadsFailed) {
		t.Fatal(err)
	}
	for _, res := range r.Results {
		if res.ID == "unlisted-hidden" {
			if res.Status != "skip" || !strings.Contains(strings.Join(res.Detail, " "), "current: false") {
				t.Fatalf("want unlisted-hidden skipped for the stale reply, got %s %v", res.Status, res.Detail)
			}
			return
		}
	}
	t.Fatal("no unlisted-hidden result")
}

// A membership that answers enumerable: false cannot be listed, so Syndra
// could not manage it: the values check fails it (guide, GET /values).
func TestANonEnumerableMembershipFailsTheValuesCheck(t *testing.T) {
	url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if r.URL.Path != "/values/printers" {
			return reply
		}
		return bytes.Replace(reply, []byte(`"enumerable":true`), []byte(`"enumerable":false`), 1)
	}, nil)
	r, err := Run(context.Background(), config(url, false))
	if err != nil && !errors.Is(err, ErrReadsFailed) {
		t.Fatal(err)
	}
	if r.Status("values") != "fail" {
		t.Fatalf("values says %s for a membership that is not enumerable", r.Status("values"))
	}
}

// The result check is core: against the reference with no feature it passes,
// every read's result held to its registry schema, in a reads-only run too (a
// read writes nothing): there health.get is judged and holdings.list, about a
// subject with no account yet, answers 422 and is skipped. A read answered
// under the key it had before contract 2 made result core (health.get's
// `health`) and no result fails in either mode: that reply carries no reading.
func TestEveryReadIsHeldToItsResult(t *testing.T) {
	url, seen := serve(t, testSecret, nil)
	r := run(t, config(url, false))
	if got := r.Status("operations.result"); got != "pass" || r.Failed() {
		t.Errorf("reads-only: operations.result says %s against the reference (failed %v): %v", got, r.Failed(), failures(r))
	}
	if !slices.Contains(seen(), "POST /operations/health.get") || slices.ContainsFunc(seen(), func(s string) bool {
		return strings.HasPrefix(s, "POST /apply") || strings.HasPrefix(s, "POST /lifecycle") || strings.HasPrefix(s, "PUT ")
	}) {
		t.Errorf("reads-only sent %v: want health.get read and nothing written", seen())
	}
	// A partial verdict says so: judged and skipped ids ride beside the pass.
	if d := result(r, "operations.result").Detail; len(d) != 1 || !strings.HasPrefix(d[0], "judged health.get; skipped holdings.list: no account") {
		t.Errorf("reads-only: operations.result's detail %q, want what it judged and skipped", d)
	}
	r = run(t, config(url, true))
	if got := r.Status("operations.result"); got != "pass" || r.Failed() {
		t.Errorf("-mutate: operations.result says %s against the reference (failed %v): %v", got, r.Failed(), failures(r))
	}
	for _, read := range []string{"POST /operations/health.get", "POST /operations/holdings.list"} {
		if !slices.Contains(seen(), read) {
			t.Errorf("%s was never sent", read)
		}
	}

	// Only a read about a subject, refused OPERATION_FAILED, is excused: the
	// read about the target refused, or any other refusal (a held read, 503
	// TARGET_VERSION_UNSUPPORTED with Retry-After), fails reads-only.
	for _, tc := range []struct {
		path, code, retry string
		status            int
	}{
		{"/operations/health.get", "OPERATION_FAILED", "never", http.StatusUnprocessableEntity},
		{"/operations/holdings.list", "TARGET_VERSION_UNSUPPORTED", "retry_after", http.StatusServiceUnavailable},
	} {
		url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, _ http.Handler) bool {
			if r.URL.Path != tc.path {
				return false
			}
			w.Header().Set("Content-Type", "application/problem+json")
			if tc.retry == "retry_after" {
				w.Header().Set("Retry-After", "30")
			}
			w.WriteHeader(tc.status)
			details := ""
			if tc.code == "TARGET_VERSION_UNSUPPORTED" { // valid, so the code is what fails it
				details = `,"details":{"functions":["user.query"],"verdict":"changed"}`
			}
			_, _ = fmt.Fprintf(w, `{"type":"urn:syndra:addon:error:%s","title":"Refused","status":%d,"detail":"Refused.","code":%q,"retry":%q%s}`, tc.code, tc.status, tc.code, tc.retry, details)
			return true
		})
		r, err := Run(context.Background(), config(url, false))
		if err != nil && !errors.Is(err, ErrReadsFailed) {
			t.Fatal(err)
		}
		if got := r.Status("operations.result"); got != "fail" {
			t.Errorf("reads-only: %s refused %d %s: operations.result says %s, want fail", tc.path, tc.status, tc.code, got)
		}
	}

	url, _ = serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if r.URL.Path != "/operations/health.get" {
			return reply
		}
		return bytes.Replace(reply, []byte(`"result":`), []byte(`"health":`), 1)
	}, nil)
	for _, mutate := range []bool{false, true} {
		r, err := Run(context.Background(), config(url, mutate))
		if err != nil && !errors.Is(err, ErrReadsFailed) {
			t.Fatal(err)
		}
		if got := r.Status("operations.result"); got != "fail" {
			t.Errorf("mutate %v: health.get answered under the old health key: operations.result says %s, want fail", mutate, got)
		}
	}
}

// The freshness checks skip against a reference without the feature and pass
// against one serving it, -mutate run and all: its mirror must not stop the
// writes (mutate's before read is fresh), and the writes clear the mirror so
// every read after one is live. A fresh read never reaches /plan or a write.
func TestTheFreshnessChecksJudgeOnlyWhatIsDeclared(t *testing.T) {
	url, _ := serve(t, testSecret, nil)
	r := run(t, config(url, false))
	for _, res := range r.Results {
		if slices.Contains(freshChecks, res.ID) && (res.Status != "skip" || !slices.Equal(res.Detail, []string{"feature freshness not declared"})) {
			t.Errorf("%s says %s %v against a reference without freshness, want skip: feature freshness not declared", res.ID, res.Status, res.Detail)
		}
	}

	var fresh []string
	var mu sync.Mutex
	url, _ = serveRewriting(t, testSecret, func(r *http.Request, body []byte, answered bool) {
		if !answered && (r.URL.Query().Has("fresh") || bytes.Contains(body, []byte(`"fresh"`))) {
			mu.Lock()
			fresh = append(fresh, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}
	}, nil, []string{"freshness"})
	r = run(t, config(url, true))
	for _, f := range failures(r) {
		t.Errorf("%s failed against the reference serving freshness: %v", f.ID, f.Detail)
	}
	for _, id := range freshChecks[:3] {
		if got := r.Status(id); got != "pass" {
			t.Errorf("%s says %s against the reference serving freshness, want pass", id, got)
		}
	}
	if r.Status("freshness.unreachable") != "skip" || r.Left != leftOne {
		t.Errorf("freshness.unreachable %s, left %q", r.Status("freshness.unreachable"), r.Left)
	}
	if bad := slices.DeleteFunc(slices.Clone(fresh), func(s string) bool { return s == "GET /subjects" }); len(bad) > 0 || len(fresh) == 0 {
		t.Errorf("fresh was sent on %v; want GET /subjects only, at least once", fresh)
	}
}

// Every read carries a Date from the clock that stamped its taken_at: the
// reference passes (Go's server sets one), and a reply with none, with one that
// is no date, or with one an hour before its taken_at fails.
func TestTheDateCheckFailsAReadWithoutAUsableDate(t *testing.T) {
	url, _ := serve(t, testSecret, nil)
	if got := run(t, config(url, false)).Status("date"); got != "pass" {
		t.Fatalf("date says %s against the reference, want pass", got)
	}
	for name, set := range map[string]func(h http.Header){
		"none":         func(h http.Header) { h["Date"] = nil },
		"not a date":   func(h http.Header) { h.Set("Date", "yesterday") },
		"an hour back": func(h http.Header) { h.Set("Date", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url, _ := serveRewritingHeaders(t, testSecret, nil, nil, func(r *http.Request, h http.Header) {
				if r.URL.Path == "/subjects" {
					set(h)
				}
			}, nil)
			if got := run(t, config(url, false)).Status("date"); got != "fail" {
				t.Errorf("date says %s, want fail", got)
			}
		})
	}
}

func TestIsoDurationReadsOnlyTheTwoForms(t *testing.T) {
	for in, want := range map[string]time.Duration{"PT1S": time.Second, "PT30S": 30 * time.Second, "PT2M": 2 * time.Minute} {
		if got, ok := isoDuration(in); !ok || got != want {
			t.Errorf("%s read as %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "30S", "PT", "PTS", "PT1H", "P1D", "PT-1S", "PT1.5S"} {
		if _, ok := isoDuration(in); ok {
			t.Errorf("%q read as a cooldown", in)
		}
	}
}

// Three wrong answers no defect of the reference serves, made by rewriting its
// replies: a cached answer that read the app all the same (each plain read
// counted in target_reads), a cooled answer that did (each fresh read
// counted), and a fresh read past the cooldown that is never current.
func TestTheFreshnessChecksCatchWhatTheDefectsCannotServe(t *testing.T) {
	for _, tc := range []struct {
		name, check string
		rewrite     func(plain, fresh *atomic.Int64) func(*http.Request, []byte) []byte
	}{
		{"a cached answer reads the app", "freshness.cached", func(plain, _ *atomic.Int64) func(*http.Request, []byte) []byte {
			return countedIn(plain)
		}},
		{"a cooled answer reads the app", "freshness.cooldown", func(_, fresh *atomic.Int64) func(*http.Request, []byte) []byte {
			return countedIn(fresh)
		}},
		{"a cooled answer says current", "freshness.cooldown", func(_, _ *atomic.Int64) func(*http.Request, []byte) []byte {
			return func(r *http.Request, reply []byte) []byte {
				var doc map[string]any
				if r.URL.Path != "/subjects" || json.Unmarshal(reply, &doc) != nil {
					return reply
				}
				if s, _ := doc["stale"].(map[string]any); s["reason"] == "cooldown" {
					delete(doc, "stale")
					doc["current"] = true
				}
				out, _ := json.Marshal(doc)
				return out
			}
		}},
		{"a fresh read reads nothing and says current", "freshness.cooldown", func(_, _ *atomic.Int64) func(*http.Request, []byte) []byte {
			return func(r *http.Request, reply []byte) []byte {
				if r.URL.Path != "/health" {
					return reply
				}
				var doc map[string]any
				_ = json.Unmarshal(reply, &doc)
				doc["target_reads"] = 7 // the app is never read
				out, _ := json.Marshal(doc)
				return out
			}
		}},
		{"a fresh read is never current", "freshness.cooldown", func(_, _ *atomic.Int64) func(*http.Request, []byte) []byte {
			return func(r *http.Request, reply []byte) []byte {
				if r.URL.Path != "/subjects" || !r.URL.Query().Has("fresh") {
					return reply
				}
				var doc map[string]any
				_ = json.Unmarshal(reply, &doc)
				doc["current"], doc["stale"] = false, map[string]any{"reason": "cooldown", "retry_after": 1}
				out, _ := json.Marshal(doc)
				return out
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var plain, fresh atomic.Int64
			rewrite := tc.rewrite(&plain, &fresh)
			url, _ := serveRewriting(t, testSecret, func(r *http.Request, _ []byte, answered bool) {
				if !answered && r.URL.Path == "/subjects" {
					map[bool]*atomic.Int64{false: &plain, true: &fresh}[r.URL.Query().Has("fresh")].Add(1)
				}
			}, rewrite, []string{"freshness"})
			if got := run(t, config(url, false)).Status(tc.check); got != "fail" {
				t.Errorf("%s says %s, want fail", tc.check, got)
			}
		})
	}
}

// countedIn adds n to every health.target_reads, as if each request it counts
// had read the app.
func countedIn(n *atomic.Int64) func(*http.Request, []byte) []byte {
	return func(r *http.Request, reply []byte) []byte {
		if r.URL.Path != "/health" {
			return reply
		}
		var doc map[string]any
		_ = json.Unmarshal(reply, &doc)
		doc["target_reads"] = doc["target_reads"].(float64) + float64(n.Load())
		out, _ := json.Marshal(doc)
		return out
	}
}

// A fresh read inside the cooldown may instead be 429 FRESH_READ_COOLDOWN, the
// TrueNAS add-on's answer with nothing kept: passed with Retry-After in
// delay-seconds (RFC 9110 §10.2.3), failed without one or with 0.
func TestACooldownMayBeA429WithRetryAfter(t *testing.T) {
	for header, want := range map[string]string{"1": "pass", "": "fail", "0": "fail"} {
		t.Run("Retry-After "+strconv.Quote(header), func(t *testing.T) {
			t.Parallel()
			addon, err := reference.New(reference.Config{Target: "reference", Secret: []byte(testSecret), Features: []string{"freshness"}})
			if err != nil {
				t.Fatal(err)
			}
			h := addon.Handler()
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, r)
				var doc map[string]any
				_ = json.Unmarshal(rec.Body.Bytes(), &doc)
				if s, _ := doc["stale"].(map[string]any); r.URL.Path != "/subjects" || s["reason"] != "cooldown" {
					maps.Copy(w.Header(), rec.Header())
					w.WriteHeader(rec.Code)
					_, _ = w.Write(rec.Body.Bytes())
					return
				}
				w.Header().Set("Content-Type", "application/problem+json")
				if header != "" {
					w.Header().Set("Retry-After", header)
				}
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = fmt.Fprint(w, `{"type":"urn:syndra:addon:error:FRESH_READ_COOLDOWN","title":"Fresh read cooldown","status":429,`+
					`"detail":"Read under a second ago.","code":"FRESH_READ_COOLDOWN","retry":"retry_after"}`)
			}))
			srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{addon.Certificate()}}
			srv.StartTLS()
			t.Cleanup(srv.Close)
			r := run(t, config(srv.URL, false))
			if got := r.Status("freshness.cooldown"); got != want {
				t.Errorf("freshness.cooldown says %s, want %s: %v", got, want, failures(r))
			}
		})
	}
}

// The calls checks skip without the feature, reads-only or not, and pass
// against the reference serving it with an item named; operations.physical
// waits for -item, and the last line names the item the run checked out.
func TestTheCallsChecksJudgeOnlyWhatIsDeclared(t *testing.T) {
	url, _ := serve(t, testSecret, nil)
	for _, mutate := range []bool{false, true} {
		r := run(t, config(url, mutate))
		for _, id := range callChecks {
			if res := result(r, id); res.Status != "skip" || !slices.Equal(res.Detail, []string{notDeclared}) {
				t.Errorf("mutate %v: %s says %s %v without the feature, want skip: %s", mutate, id, res.Status, res.Detail, notDeclared)
			}
		}
	}

	features := []string{"calls"}
	url, seen := serveRewriting(t, testSecret, nil, nil, features)
	if r := run(t, config(url, false)); r.Status("calls.unknown") != "pass" || r.Failed() {
		t.Errorf("reads-only: calls.unknown says %s (failed %v): %v", r.Status("calls.unknown"), r.Failed(), failures(r))
	}
	r := run(t, config(url, true))
	if got := r.Status("operations.physical"); got != "skip" || r.Failed() {
		t.Errorf("without -item operations.physical says %s (failed %v): %v", got, r.Failed(), failures(r))
	}

	url, seen = serveRewriting(t, testSecret, nil, nil, features)
	cfg := config(url, true)
	cfg.Item = "item-0001"
	r = run(t, cfg)
	for _, f := range failures(r) {
		t.Errorf("%s failed against the reference serving calls: %v", f.ID, f.Detail)
	}
	for _, id := range []string{"calls.unknown", "calls.recorded", "operations.physical"} {
		if got := r.Status(id); got != "pass" {
			t.Errorf("%s says %s against the reference serving calls, want pass", id, got)
		}
	}
	for _, id := range []string{"calls.unsettled", "calls.serialised"} {
		if got := r.Status(id); got != "skip" {
			t.Errorf("%s says %s, want skip: a black-box kit cannot judge it", id, got)
		}
	}
	if !strings.Contains(r.Left, `item "item-0001" is checked out`) {
		t.Errorf("left %q does not name the item the run checked out", r.Left)
	}
	if n := slices.Index(seen(), "POST /operations/item.checkout"); n < 0 {
		t.Error("item.checkout was never sent")
	}
}

// A confirm whose answer is lost or unreadable may have checked the item out,
// so the last line names it to check; a refusal did nothing, and names none.
func TestALostConfirmStillNamesTheItemLeft(t *testing.T) {
	var mu sync.Mutex
	n := 0
	url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if r.URL.Path != "/operations/item.checkout" {
			return reply
		}
		mu.Lock()
		n++
		i := n
		mu.Unlock()
		if i == 2 { // preview, then the confirm
			return []byte("<html>bad gateway</html>")
		}
		return reply
	}, []string{"calls"})
	cfg := config(url, true)
	cfg.Item = "item-0001"
	r, err := Run(context.Background(), cfg)
	if err != nil && !errors.Is(err, ErrReadsFailed) {
		t.Fatal(err)
	}
	if r.Status("operations.physical") != "fail" || !strings.Contains(r.Left, `item "item-0001" may be checked out`) {
		t.Errorf("a lost confirm: operations.physical %s, left %q", r.Status("operations.physical"), r.Left)
	}

	url, _ = serveRewriting(t, testSecret, nil, nil, []string{"calls"})
	cfg = config(url, true)
	cfg.Item = "item-none-such"
	if r, _ = Run(context.Background(), cfg); strings.Contains(r.Left, "item-none-such") {
		t.Errorf("a refused confirm named its item: %q", r.Left)
	}
}

// A physical operation is declared only with feature calls and confirm: true.
func TestAPhysicalOperationDeclaredWithoutCallsOrConfirmFails(t *testing.T) {
	for what, edit := range map[string][2]string{
		"without calls":   {`,"calls"]`, `]`},
		"without confirm": {`"confirm":true,"id":"item.checkout"`, `"confirm":false,"id":"item.checkout"`},
	} {
		t.Run(what, func(t *testing.T) {
			url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
				if r.URL.Path != "/capabilities" {
					return reply
				}
				out := bytes.Replace(reply, []byte(edit[0]), []byte(edit[1]), 1)
				if bytes.Equal(out, reply) && bytes.Contains(reply, []byte(`"features"`)) {
					t.Errorf("the rewrite %q found nothing in %s", edit[0], reply)
				}
				return out
			}, []string{"calls"})
			cfg := config(url, true)
			cfg.Item = "item-0001"
			r, err := Run(context.Background(), cfg)
			if err != nil && !errors.Is(err, ErrReadsFailed) {
				t.Fatal(err)
			}
			if got := r.Status("operations.physical"); got != "fail" {
				t.Errorf("a physical operation %s: operations.physical says %s, want fail", what, got)
			}
		})
	}
}

func result(r *Report, id string) Result {
	for _, res := range r.Results {
		if res.ID == id {
			return res
		}
	}
	return Result{}
}

// /calls is judged on what it says, not on answering: a never-used id said
// to be in doubt, and a recorded reply that is not the first one, each fail.
func TestCallsAnswersAreHeldToWhatWasSent(t *testing.T) {
	for id, edit := range map[string][2]string{
		"calls.unknown":  {`"state":"unknown"`, `"state":"in_doubt"`},
		"calls.recorded": {`"detail":"Password set."`, `"detail":"Password set, twice."`},
	} {
		t.Run(id, func(t *testing.T) {
			url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
				if !strings.HasPrefix(r.URL.Path, "/calls/") {
					return reply
				}
				return bytes.Replace(reply, []byte(edit[0]), []byte(edit[1]), 1)
			}, []string{"calls"})
			r, err := Run(context.Background(), config(url, true))
			if err != nil && !errors.Is(err, ErrReadsFailed) {
				t.Fatal(err)
			}
			if got := r.Status(id); got != "fail" {
				t.Errorf("%s says %s against a /calls rewritten %q to %q, want fail", id, got, edit[0], edit[1])
			}
		})
	}
}

// operations.physical holds each half on its own: a no_change that wrote (the
// reply put back to no_change, the log record left), and a replay of the
// confirm that is not its reply byte for byte, each fail.
func TestThePhysicalCheckHoldsTheLogAndTheReplay(t *testing.T) {
	for what, tc := range map[string]struct {
		defects []reference.Defect
		rewrite func(n int, reply []byte) []byte
	}{
		"no_change that wrote": {[]reference.Defect{reference.NoChangeAsSucceeded}, func(_ int, reply []byte) []byte {
			if !bytes.Contains(reply, []byte("Nothing changed.")) {
				return reply
			}
			return bytes.Replace(reply, []byte(`"outcome":"succeeded"`), []byte(`"outcome":"no_change"`), 1)
		}},
		"a replay that is another reply": {nil, func(n int, reply []byte) []byte {
			if n != 4 { // preview, confirm, the same item again, the replay
				return reply
			}
			return bytes.Replace(reply, []byte(`"detail":"Checked out."`), []byte(`"detail":"Checked out again."`), 1)
		}},
	} {
		t.Run(what, func(t *testing.T) {
			var mu sync.Mutex
			n := 0
			url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
				if r.URL.Path != "/operations/item.checkout" {
					return reply
				}
				mu.Lock()
				n++
				i := n
				mu.Unlock()
				return tc.rewrite(i, reply)
			}, []string{"calls"}, tc.defects...)
			cfg := config(url, true)
			cfg.Item = "item-0001"
			r, err := Run(context.Background(), cfg)
			if err != nil && !errors.Is(err, ErrReadsFailed) {
				t.Fatal(err)
			}
			if got := r.Status("operations.physical"); got != "fail" {
				t.Errorf("%s: operations.physical says %s, want fail", what, got)
			}
		})
	}
}

// A limit the add-on leaves out of state is "not known", never "no limit"
// (TrueNAS reads a home folder limit only for an account with a home folder;
// the staging run of 14 Nov 2026). Neither limit check can judge it: each is a
// skip naming it, never a fail on a value nobody reported and never a pass on
// the reads that found none. The reference here leaves job_seconds out of
// every state and observed it answers.
func TestALimitLeftOutOfStateIsSkippedNeverJudged(t *testing.T) {
	url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if r.URL.Path != "/subjects" && r.URL.Path != "/apply" {
			return reply
		}
		dec := json.NewDecoder(bytes.NewReader(reply))
		dec.UseNumber()
		var doc any
		if err := dec.Decode(&doc); err != nil {
			return reply
		}
		var drop func(v any)
		drop = func(v any) {
			switch v := v.(type) {
			case map[string]any:
				delete(v, "job_seconds")
				for _, e := range v {
					drop(e)
				}
			case []any:
				for _, e := range v {
					drop(e)
				}
			}
		}
		drop(doc)
		out, err := json.Marshal(doc)
		if err != nil {
			return reply
		}
		return out
	}, nil)
	r := run(t, config(url, true))
	if r.Failed() {
		t.Errorf("a limit left out of state failed the run: %v", failures(r))
	}
	for _, id := range []string{"limit-combine", "limit-empty"} {
		found := false
		for _, res := range r.Results {
			if res.ID == id {
				found = true
				if res.Status != "skip" || !strings.Contains(strings.Join(res.Detail, " "), "job_seconds is not in the kit's account's state") {
					t.Errorf("%s: %s %v, want a skip naming job_seconds as not read", id, res.Status, res.Detail)
				}
			}
		}
		if !found {
			t.Errorf("no %s result", id)
		}
	}
}

// The account is off in the read before the standing's and back on in the standing's own: there is
// nothing to judge, and the check says so (skip), never a pass on the way in.
func TestAStandingReadWhereTheAccountIsBackOnIsNotJudged(t *testing.T) {
	var sinceOff atomic.Int32
	url, _ := wrapped(t, func(w http.ResponseWriter, r *http.Request, h http.Handler) bool {
		switch {
		case r.URL.Path == "/apply" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body)) // the request is signed: put it back
			if bytes.Contains(body, []byte(`"enabled":false`)) {
				sinceOff.Store(0)
			}
		case r.URL.Path == "/subjects" && sinceOff.Add(1) == 2:
			rewrite(w, r, h, func(doc map[string]any) {
				for _, s := range doc["subjects"].([]any) {
					if st, ok := s.(map[string]any)["state"].(map[string]any); ok && st["enabled"] == false {
						st["enabled"] = true
					}
				}
			})
			return true
		}
		return false
	})
	r := run(t, config(url, true))
	if got := r.Status("standing.off"); got != "skip" {
		t.Errorf("standing.off is %q, want skip: a standing read of an account that is back on judges nothing", got)
	}
}

// A write the manifest offers is never one health says the version check
// holds: the two come from one source (design-version-check §7), so an
// add-on naming an available write in a function's holds fails health.
func TestAWriteOfferedAndHeldFailsHealth(t *testing.T) {
	url, _ := serveRewriting(t, testSecret, nil, func(r *http.Request, reply []byte) []byte {
		if r.URL.Path != "/health" {
			return reply
		}
		return bytes.Replace(reply, []byte(`"functions":[]`), []byte(`"functions":[{"name":"user.update","effect":"write","verdict":"changed","holds":["password.set"]}]`), 1)
	}, nil)
	r, err := Run(context.Background(), config(url, false))
	if err != nil && !errors.Is(err, ErrReadsFailed) {
		t.Fatal(err)
	}
	if got := r.Status("health"); got != "fail" {
		t.Errorf("password.set offered and held: health says %s, want fail", got)
	}
}
