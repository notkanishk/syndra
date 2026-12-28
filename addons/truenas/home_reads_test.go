package main

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"
)

// callsTo is how many times m called method.
func callsTo(m *mutatingRPC, method string) int {
	n := 0
	for _, c := range m.fakeRPC.calls {
		if c == method {
			n++
		}
	}
	return n
}

// Where homes are (the shares and the datasets) is read once per plan, not
// once per account: a plan of three limits reads it once, and each account's
// own limit once (tasks 6.10d, P2-1).
func TestAPlanReadsWhereHomesAreOnce(t *testing.T) {
	s, m := homeServer(t, `[
		{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"},
		{"username":"becky_lynch","id":12,"uid":3002,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/becky_lynch"},
		{"username":"rhea_ripley","id":13,"uid":3003,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/rhea_ripley"}]`,
		map[string]string{"pool.dataset.get_quota": `[]`}, nil)
	for _, b := range []Binding{{SubjectID: "sub-2", Username: "becky_lynch", UID: 3002}, {SubjectID: "sub-3", Username: "rhea_ripley", UID: 3003}} {
		b.UIDKind = uidKindAccount
		if err := s.store.PutBinding(b); err != nil {
			t.Fatal(err)
		}
	}
	m.fakeRPC.calls = nil
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[
		{"subject":"sub-1","email":"charlotte@example.edu","desired":`+wants50GiB+`},
		{"subject":"sub-2","email":"becky@example.edu","desired":`+wants50GiB+`},
		{"subject":"sub-3","email":"rhea@example.edu","desired":`+wants50GiB+`}]}`)
	var plan PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &plan); err != nil || len(plan.Outcomes) != 3 {
		t.Fatalf("want three outcomes, got %s", rr.Body.String())
	}
	for _, o := range plan.Outcomes {
		if o.Detail != "Home folder limit set to 50 GiB." {
			t.Errorf("%s: want its limit planned, got %q", o.Subject, o.Detail)
		}
	}
	for method, want := range map[string]int{"sharing.smb.query": 1, "pool.dataset.query": 1, "pool.dataset.get_quota": 3} {
		if got := callsTo(m, method); got != want {
			t.Errorf("%s called %d times, want %d: %v", method, got, want, m.fakeRPC.calls)
		}
	}
}

// An apply reads where the home is once, for the limit it sets and the limit
// it reports back alike.
func TestAnApplyReadsWhereTheHomeIsOnce(t *testing.T) {
	s, m := datasetHome(t, `[]`, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
		{"name":"pool/main/home_dir","mountpoint":"`+homePlace+`"}]`, homePlace+"/charlotte")
	m.fakeRPC.calls = nil
	if out := applyHome(t, s, wants50GiB); out.Effect != EffectApplied || out.Observed[FieldHomeQuota] == nil {
		t.Fatalf("want its limit set and reported, got %s %q %v", out.Effect, out.Detail, out.Observed)
	}
	for method, want := range map[string]int{"sharing.smb.query": 1, "pool.dataset.query": 1, "pool.dataset.set_quota": 1} {
		if got := callsTo(m, method); got != want {
			t.Errorf("%s called %d times, want %d: %v", method, got, want, m.fakeRPC.calls)
		}
	}
}

// A home recorded loosely is read where its clean path is, the same by /homes
// and by /subjects' limits (homeLimits): one rule for "inside a share"
// (homeAt), never a raw prefix match in one reader and a clean one in the
// other (tasks 6.10d, P3-1).
func TestALooseHomeIsTheSameHomeToEveryReader(t *testing.T) {
	for home, listed := range map[string]bool{
		"/mnt/pool/main/x/..":         false, // the share's root: no home
		homePlace + "/x/../charlotte": true,
	} {
		s, _ := datasetHome(t, `[42]`, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
			{"name":"pool/main/home_dir","mountpoint":"`+homePlace+`"}]`, home)
		homes, err := s.readHomes(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		inHomes := slices.ContainsFunc(homes.Homes, func(h HomeUsage) bool { return h.Username == "charlotte" })
		_, inLimits := s.homeLimits(t.Context(), s.readHomeMap(t.Context()), []Subject{{UID: 3001, Home: home}})[3001]
		if inHomes != listed || inLimits != listed {
			t.Errorf("%s: /homes lists it %v, homeLimits %v, want both %v", home, inHomes, inLimits, listed)
		}
	}
}

// A limit under a GiB is said in MiB, never "0.0 GiB" (tasks 6.10d, P3-2).
func TestHumanBytesSaysASmallLimitInMiB(t *testing.T) {
	for n, want := range map[int64]string{
		1 << 20:       "1 MiB",
		512 << 20:     "512 MiB",
		1<<20 + 1<<19: "1.5 MiB",
		1 << 30:       "1 GiB",
		50 << 30:      "50 GiB",
		1<<30 + 1<<29: "1.5 GiB",
	} {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
