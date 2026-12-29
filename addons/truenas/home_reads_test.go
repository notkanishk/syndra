package main

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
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

// A failed read of where homes are stays failed for the whole plan: no
// account's limit is planned, and it is not asked again for the next one.
func TestAPlanReadsAFailedHomeMapOnce(t *testing.T) {
	s, m := homeServer(t, `[
		{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"},
		{"username":"becky_lynch","id":12,"uid":3002,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/becky_lynch"},
		{"username":"rhea_ripley","id":13,"uid":3003,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/rhea_ripley"}]`,
		map[string]string{"pool.dataset.get_quota": `[]`}, map[string]string{"sharing.smb.query": "[EFAULT] the shares could not be read"})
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
	// Never "Already in the requested state." about a limit nobody read
	// (owner, 29 Dec 2026).
	const notChecked = "Home folder limit not checked: the home folder location could not be read from TrueNAS. The next apply tries again."
	for _, o := range plan.Outcomes {
		if o.Effect != EffectNoChange || o.Detail != notChecked {
			t.Errorf("%s: want %s %q, got %s %q", o.Subject, EffectNoChange, notChecked, o.Effect, o.Detail)
		}
	}
	for method, want := range map[string]int{"sharing.smb.query": 1, "pool.dataset.get_quota": 0} {
		if got := callsTo(m, method); got != want {
			t.Errorf("%s called %d times, want %d: %v", method, got, want, m.fakeRPC.calls)
		}
	}
}

// A home recorded loosely is read where its clean path is, the same by every
// reader (/homes, /subjects' limits, the member's places, the collector): one
// rule for "inside a share" (homeAt), never a raw prefix match in one reader
// and a clean one in the other (tasks 6.10d, P3-1).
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
		_, inLimits := s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: home}})[3001]
		read, _, err := s.reach(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		places := memberPlaces(read, nil, home, nil)
		onCard := slices.ContainsFunc(places, func(p Place) bool { return p.Home })
		at := time.Now() // one instant: a sample and its query never straddle midnight
		s.stats = statsClock{zone: time.UTC, now: func() time.Time { return at }, every: time.Hour}
		s.collectStatsOnce(t.Context())
		var sampled bool
		if err := s.store.StatsDays(metricHomeBytes, s.stats.day(at), func(_ string, rec statDay) bool {
			sampled = sampled || slices.ContainsFunc(rec.Points, func(p StatPoint) bool { return p.Subject == "sub-1" })
			return true
		}); err != nil {
			t.Fatal(err)
		}
		if inHomes != listed || inLimits != listed || onCard != listed || sampled != listed {
			t.Errorf("%s: /homes lists it %v, homeLimits %v, the card %v, the collector %v, want all %v",
				home, inHomes, inLimits, onCard, sampled, listed)
		}
	}
}

// A limit is said in the unit its rounded figure reads in: never "0.0 GiB" or
// "0.0 MiB", and never "1024.0 MiB" (tasks 6.10d, P3-2).
func TestHumanBytesPicksTheUnitAfterRounding(t *testing.T) {
	for n, want := range map[int64]string{
		512:           "512 B",
		1 << 10:       "1 KiB",
		1<<19 + 1<<9:  "512.5 KiB",
		1<<20 - 1:     "1.0 MiB",
		1<<30 - 1:     "1.0 GiB",
		1023 << 20:    "1023 MiB",
		1<<30 + 1:     "1.0 GiB",
		5 << 30:       "5 GiB",
		2048 << 30:    "2048 GiB",
		1 << 20:       "1 MiB",
		512 << 20:     "512 MiB",
		1<<20 + 1<<19: "1.5 MiB",
		1 << 30:       "1 GiB",
		50 << 30:      "50 GiB",
		1<<30 + 1<<29: "1.5 GiB",
		1<<30 + 1<<28: "1.3 GiB", // half rounds up, as the UI rounds it
	} {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

// The member's card names a home's dataset and counts it from one read of
// where homes are, reach's: a home its copy holds in the home place's dataset,
// made a dataset of its own since, is counted in the dataset the card names,
// never in the one a second, live read finds (tasks 6.10d-4).
func TestTheCardPlacesAndCountsAHomeFromOneMap(t *testing.T) {
	home := homePlace + "/charlotte"
	s, _ := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+home+`"}]`, map[string]string{
		// The NAS now: charlotte's home is a dataset of its own (homeServer's
		// copy of reach still holds it in pool/main/home_dir).
		"pool.dataset.query": `[{"name":"pool/main/home_dir","mountpoint":"` + homePlace + `"},
			{"name":"` + ownHome + `","mountpoint":"` + home + `"}]`,
		"pool.dataset.get_quota pool/main/home_dir": `[{"id":3001,"used_bytes":1,"quota":10737418240}]`,
		"pool.dataset.get_quota " + ownHome:         `[{"id":3001,"used_bytes":2,"quota":5368709120}]`,
	}, nil)
	quota := map[string]int64{"pool/main/home_dir": 10737418240, ownHome: 5368709120}

	res, _, err := s.storageStatus(t.Context(), OperationRequest{Subject: "sub-1"})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(res.Result.(*StorageStatus).Places, func(p Place) bool { return p.Home })
	if i < 0 {
		t.Fatal("no home on the card")
	}
	p := res.Result.(*StorageStatus).Places[i]
	if p.Usage == nil || p.Usage.QuotaBytes != quota[p.Dataset] {
		t.Fatalf("the card names %s and counts %+v: placed and counted from two maps", p.Dataset, p.Usage)
	}
}

// A card whose reach read fails names no places but still counts the meters
// over a live read of where homes are: the folder permissions are the
// best-effort half, and a member is not left without their usage for them.
func TestACardWhoseReachFailsStillCountsItsMeters(t *testing.T) {
	s, _ := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`, map[string]string{
		"pool.dataset.query": `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
			{"name":"pool/main/home_dir","mountpoint":"` + homePlace + `"}]`,
		"pool.dataset.get_quota pool/main":          `[{"id":3001,"used_bytes":4}]`,
		"pool.dataset.get_quota pool/main/home_dir": `[{"id":3001,"used_bytes":1,"quota":10737418240}]`,
	}, map[string]string{"filesystem.getacl /mnt/pool/main": "[EACCES] permission denied"})
	s.fresh = fresher{} // restarted: no copy of reach to fall back on

	res, _, err := s.storageStatus(t.Context(), OperationRequest{Subject: "sub-1"})
	if err != nil {
		t.Fatal(err)
	}
	got := res.Result.(*StorageStatus)
	if got.PlacesReadable || len(got.Places) != 0 {
		t.Fatalf("reach failed, yet the card names places: %+v", got.Places)
	}
	if !got.QuotaRead || len(got.Meters) == 0 {
		t.Fatalf("reach failed and the meters went with it: quota read %t, meters %+v", got.QuotaRead, got.Meters)
	}
}
