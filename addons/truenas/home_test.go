package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// Home folders by role: a role says only whether it gives one, the system has
// one place they go, and each is made private by TrueNAS itself, never moved,
// never removed, never someone else's.

const homePlace = "/mnt/pool/main/home_dir"

func homeServer(t *testing.T, users string, answers map[string]string, refuse map[string]string) (*server, *mutatingRPC) {
	t.Helper()
	s, m := applyServer(t, users)
	m.folders = []string{homePlace}
	if _, set := answers["pool.dataset.query"]; !set && answers != nil {
		// The NAS agrees with the copy below: a fresh read finds the same mount.
		answers["pool.dataset.query"] = `[{"name":"pool/main/home_dir","mountpoint":"` + homePlace + `"}]`
	}
	m.fakeRPC.answers = answers
	m.fakeRPC.refuse = refuse
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.PutSetting(settingHomeRoot, Setting{Value: homePlace}); err != nil {
		t.Fatal(err)
	}
	// main › home_dir, a dataset of its own: the one home place.
	keepCopy(s, "reach", reachRead{shareRead: shareRead{
		places: []aclPlace{{path: homePlace, share: "main", folder: "home_dir"}},
		mounts: datasetMap{at: map[string]string{homePlace: "pool/main/home_dir"}},
	}}, time.Now())
	return s, m
}

func planHome(t *testing.T, s *server, desired string) ApplyOutcome {
	t.Helper()
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[{"subject":"sub-1","email":"charlotte@example.edu","desired":`+desired+`}]}`)
	var plan PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &plan); err != nil || len(plan.Outcomes) != 1 {
		t.Fatalf("want one outcome, got %s", rr.Body.String())
	}
	return plan.Outcomes[0]
}

var noSuchPath = map[string]string{"filesystem.stat": "[ENOENT] No such file or directory"}

func applyHome(t *testing.T, s *server, desired string) ApplyOutcome {
	t.Helper()
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":`+desired+`}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", rr.Code, rr.Body.String())
	}
	return decodeOutcome(t, rr)
}

func TestARoleMakesAPrivateHomeFolder(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`, nil, noSuchPath)
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"]}`)
	if out.Effect != EffectApplied {
		t.Fatalf("want applied, got %s (%s)", out.Effect, out.Detail)
	}
	// TrueNAS's own private create: `home` is the place, the parent TrueNAS
	// makes <place>/charlotte in (homeFields), and the account reads back there.
	u := m.updates[0]
	if u["home"] != homePlace || u["home_create"] != true || u["home_mode"] != "700" {
		t.Fatalf("want TrueNAS's own private create in %s, got %v", homePlace, u)
	}
	if got, err := s.readBack(t.Context(), "charlotte"); err != nil || got.Home != homePlace+"/charlotte" {
		t.Fatalf("want the home at %s/charlotte, got %+v (%v)", homePlace, got, err)
	}
}

// The location changed after this home was made, or it was made by hand. It
// stays where it is, and that is not news: Syndra never moves a home folder.
func TestAHomeElsewhereStaysWhereItIs(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/mnt/pool/old/charlotte"}]`, nil, nil)
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"]}`)
	if len(m.updates) != 0 || out.Effect != EffectNoChange {
		t.Fatalf("a home elsewhere must not be moved: %s %v", out.Effect, m.updates)
	}
}

// A role that gives a home folder on a system with no place chosen for them
// makes none, says so, and everything else still lands.
func TestNoHomeIsMadeUntilTheSystemHasAPlaceForThem(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[],"home":"/var/empty"}]`, nil, noSuchPath)
	if err := s.store.PutSetting(settingHomeRoot, Setting{}); err != nil {
		t.Fatal(err)
	}
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"]}`)
	if len(m.updates) != 1 {
		t.Fatalf("the groups still land, got %v", m.updates)
	}
	if _, set := m.updates[0]["home"]; set {
		t.Fatalf("a home was made with nowhere chosen for it: %v", m.updates[0])
	}
	if !strings.Contains(out.Detail, "no place for home folders chosen") {
		t.Fatalf("the outcome must say why, got %q", out.Detail)
	}
}

func TestAnotherPersonsFolderIsNeverAdopted(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`,
		map[string]string{"filesystem.stat": `{"uid":3004,"gid":3001,"mode":16872}`}, nil)
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"]}`)
	if len(m.updates) != 0 {
		t.Fatalf("a folder owned by someone else must not become this home: %v", m.updates)
	}
	if !strings.Contains(out.Detail, "belongs to someone else") {
		t.Fatalf("the outcome must say so, got %q", out.Detail)
	}
}

// Two roles that both give a home folder give one home: there is one place.
func TestTwoRolesGivingAHomeGiveOne(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`, nil, noSuchPath)
	applyHome(t, s, `{"group":["lab_makers"],"home":["true","true"]}`)
	if len(m.updates) != 1 || m.updates[0]["home"] != homePlace {
		t.Fatalf("want one home made in %s, got %v", homePlace, m.updates)
	}
}

func TestARoleNamingAnythingButTrueIsRefused(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`, nil, noSuchPath)
	rr := postApply(t, s, `{"call_id":"c1","subject":"sub-1","email":"charlotte@example.edu","desired":{"home":["/mnt/pool/main/home_dir"]}}`)
	if rr.Code == http.StatusOK || len(m.updates) != 0 {
		t.Fatalf("a place sent per role must be refused now that there is one place: %d %v", rr.Code, m.updates)
	}
}

// A person with two roles that give a home folder, with different limits,
// gets the higher one (owner, 15 Oct).
func TestTheLargestLimitIsSetOnTheHomesDataset(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`,
		map[string]string{"pool.dataset.get_quota": `[]`}, nil)
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["10737418240","53687091200"]}`)
	if out.Effect != EffectApplied || !strings.Contains(out.Detail, "50 GiB") {
		t.Fatalf("want the 50 GiB limit set, got %s %q", out.Effect, out.Detail)
	}
	args, _ := lastCallParams(m, "pool.dataset.set_quota").([]any)
	if len(args) != 2 || args[0] != "pool/main/home_dir" {
		t.Fatalf("the limit goes on the home's dataset, got %v", args)
	}
}

func TestAnUnchangedLimitIsNotRewritten(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`,
		map[string]string{"pool.dataset.get_quota": `[{"id":3001,"quota":53687091200,"used_bytes":10}]`}, nil)
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`)
	if out.Effect != EffectNoChange {
		t.Fatalf("want no change, got %s %q", out.Effect, out.Detail)
	}
	for _, c := range m.fakeRPC.calls {
		if c == "pool.dataset.set_quota" {
			t.Fatal("an unchanged limit must not be written")
		}
	}
}

// "No limit" is the largest limit there is: a role or a person's own giving it
// lifts the folder's limit, even beside a role that gives a size.
func TestNoLimitIsTheLargestAndLiftsTheLimit(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`,
		map[string]string{"pool.dataset.get_quota": `[{"id":3001,"quota":21474836480,"used_bytes":10}]`}, nil)
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["21474836480","0"]}`)
	if !strings.Contains(out.Detail, "limit lifted") {
		t.Fatalf("want the limit lifted, got %s %q", out.Effect, out.Detail)
	}
	args, _ := lastCallParams(m, "pool.dataset.set_quota").([]any)
	entry := args[1].([]any)[0].(map[string]any)
	if entry["quota_value"] != int64(0) {
		t.Fatalf("quota_value = %v", entry["quota_value"])
	}
}

// The plan plans what the apply does about homes and limits, and nothing more.
// A limit-only change planned as "no change" never landed; a home the apply
// refuses, planned as one, was queued again on every pass.
func TestThePlanSeesALimitOnlyChange(t *testing.T) {
	s, _ := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`,
		map[string]string{"pool.dataset.get_quota": `[{"id":3001,"quota":10737418240}]`}, nil)
	out := planHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`)
	if out.Effect != EffectApply || !strings.Contains(out.Detail, "50 GiB") {
		t.Fatalf("a raised limit must be planned, got %s %q", out.Effect, out.Detail)
	}
}

func TestThePlanDoesNotPromiseAHomeTheApplyRefuses(t *testing.T) {
	s, _ := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`,
		map[string]string{"filesystem.stat": `{"uid":2999}`}, nil)
	out := planHome(t, s, `{"group":["lab_makers"],"home":["true"]}`)
	if out.Effect != EffectNoChange || !strings.Contains(out.Detail, "belongs to someone else") {
		t.Fatalf("a folder that is someone else's must not be planned as a home, got %s %q", out.Effect, out.Detail)
	}
}

// A user quota is per dataset: on a home made by hand at a share's root it
// would cap everything the person owns in the whole share.
func TestALimitIsNeverSetOutsideAHomePlace(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/mnt/pool/main/charlotte"}]`,
		map[string]string{"pool.dataset.get_quota": `[]`}, nil)
	applyHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`)
	for _, c := range m.fakeRPC.calls {
		if c == "pool.dataset.set_quota" || c == "pool.dataset.get_quota" {
			t.Fatalf("no limit may be read or set for a home outside the home places: %v", m.fakeRPC.calls)
		}
	}
}

// An account being switched off gets no new folder: a refused home would take
// the lock in the same update down with it.
func TestAnAccountBeingSwitchedOffGetsNoHome(t *testing.T) {
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"/var/empty"}]`, nil, noSuchPath)
	applyHome(t, s, `{"group":[],"enabled":false,"home":["true"]}`)
	if len(m.updates) != 1 || m.updates[0]["locked"] != true {
		t.Fatalf("want the lock alone, got %v", m.updates)
	}
	if _, home := m.updates[0]["home"]; home {
		t.Fatalf("no home for an account being switched off: %v", m.updates[0])
	}
}

// An apply's observed carries the managed limit as the target now holds it,
// read back from the quota table the way /subjects state reports it, so the
// backend has a merge base for the limit straight after an apply
// (addon-contract 2.7); a quota table that cannot be read leaves it out.
func TestTheAppliedLimitIsObserved(t *testing.T) {
	users := `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[],"home":"` + homePlace + `/charlotte"}]`
	shares := `[{"name":"main","path":"/mnt/pool/main","enabled":true}]`
	s, _ := homeServer(t, users, map[string]string{
		"sharing.smb.query":      shares,
		"pool.dataset.get_quota": `[{"id":3001,"quota":53687091200,"used_bytes":10}]`,
	}, nil)
	out := applyHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`)
	if out.Effect != EffectApplied {
		t.Fatalf("want applied, got %s %q", out.Effect, out.Detail)
	}
	if got, _ := json.Marshal(out.Observed[FieldHomeQuota]); string(got) != `["53687091200"]` {
		t.Fatalf("observed home_quota = %s, want the limit read back: %v", got, out.Observed)
	}

	s, _ = homeServer(t, users, map[string]string{"sharing.smb.query": shares},
		map[string]string{"pool.dataset.get_quota": "[EFAULT] the quota table is unavailable"})
	out = applyHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`)
	if _, observed := out.Observed[FieldHomeQuota]; observed || out.Observed == nil {
		t.Fatalf("an unreadable limit is unknown, never observed: %v", out.Observed)
	}
	s, _ = homeServer(t, users, map[string]string{"sharing.smb.query": shares}, nil)
	out = applyHome(t, s, `{"group":["lab_makers"]}`)
	if _, observed := out.Observed[FieldHomeQuota]; observed {
		t.Fatalf("an unmanaged limit is not observed: %v", out.Observed)
	}
}

// datasetHome is homeServer with the home place read through the fake, so
// datasets (pool.dataset.query rows) reach datasetMounts as on a NAS, and a
// limit already on the home place's dataset for charlotte (tasks 6.10d).
func datasetHome(t *testing.T, groups, datasets string) (*server, *mutatingRPC) {
	t.Helper()
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":`+groups+`,"home":"`+homePlace+`/charlotte"}]`, map[string]string{
		"pool.dataset.get_quota":            `[{"id":3001,"quota":10737418240}]`,
		"pool.dataset.query":                datasets,
		"filesystem.listdir /mnt/pool/main": `[{"name":"home_dir","path":"` + homePlace + `"}]`,
	}, nil)
	m.fakeRPC.shares = `[{"name":"main","path":"/mnt/pool/main","enabled":true}]`
	ageCopies(s, freshCooldown) // so the read below replaces homeServer's copy
	if _, _, err := s.reach(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	return s, m
}

// ownDatasetHome is datasetHome with charlotte's home a dataset of its own,
// made by hand inside the home place.
func ownDatasetHome(t *testing.T, groups string) (*server, *mutatingRPC) {
	t.Helper()
	return datasetHome(t, groups, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
		{"name":"pool/main/home_dir","mountpoint":"`+homePlace+`"},
		{"name":"pool/main/home_dir/charlotte","mountpoint":"`+homePlace+`/charlotte"}]`)
}

func sentLimit(m *mutatingRPC) bool {
	return slices.Contains(m.fakeRPC.calls, "pool.dataset.set_quota")
}

// A user quota on the home place's dataset does not reach the bytes of a home
// that is a dataset of its own: the plan plans no limit, and says why, last,
// with or without an account change beside it.
func TestThePlanSetsNoLimitOnAHomeThatIsItsOwnDataset(t *testing.T) {
	for groups, effect := range map[string]string{`[42]`: EffectNoChange, `[]`: EffectApply} {
		s, _ := ownDatasetHome(t, groups)
		out := planHome(t, s, `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`)
		if out.Effect != effect || !strings.HasSuffix(out.Detail, limitOwnDataset) {
			t.Fatalf("groups %s: want %s and why, got %s %q", groups, effect, out.Effect, out.Detail)
		}
	}
}

// The apply writes no limit there, and says exactly what the plan said.
// Beside an account change it says so through limitNotSet
// (TestALimitNotSetSaysWhy).
func TestTheApplySetsNoLimitOnAHomeThatIsItsOwnDataset(t *testing.T) {
	s, m := ownDatasetHome(t, `[42]`)
	desired := `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`
	plan := planHome(t, s, desired)
	out := applyHome(t, s, desired)
	if out.Effect != EffectNoChange || out.Detail != plan.Detail {
		t.Fatalf("want no change, as planned (%q), got %s %q", plan.Detail, out.Effect, out.Detail)
	}
	if sentLimit(m) {
		t.Fatal("a limit that cannot reach the home must not be written")
	}
}

// "No limit" is what such a home already has: nothing is planned or sent, not
// even to lift the row on its parent, which never reached it.
func TestNoLimitOnAHomeThatIsItsOwnDatasetIsAlreadySo(t *testing.T) {
	s, m := ownDatasetHome(t, `[42]`)
	desired := `{"group":["lab_makers"],"home":["true"],"home_quota":["0"]}`
	if out := planHome(t, s, desired); out.Effect != EffectNoChange || out.Detail != "Already in the requested state." {
		t.Fatalf("want already so, got %s %q", out.Effect, out.Detail)
	}
	if out := applyHome(t, s, desired); out.Effect != EffectNoChange || sentLimit(m) {
		t.Fatalf("want nothing sent, got %s %q", out.Effect, out.Detail)
	}
}

// A home place mounted somewhere other than /mnt/<its name> is still a home
// place: a plain-folder home in it keeps its limit, written on and read from
// the dataset mounted there (datasetAt), never one named after the path.
func TestAHomePlaceAtAnotherMountpointKeepsItsLimits(t *testing.T) {
	s, m := datasetHome(t, `[42]`, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
		{"name":"pool/homes","mountpoint":"`+homePlace+`"}]`)
	desired := `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`
	out := planHome(t, s, desired)
	if out.Effect != EffectApply || out.Detail != "Home folder limit set to 50 GiB." {
		t.Fatalf("want its limit planned, got %s %q", out.Effect, out.Detail)
	}
	if out := applyHome(t, s, desired); out.Effect != EffectApplied {
		t.Fatalf("want its limit set, got %s %q", out.Effect, out.Detail)
	}
	if args, _ := lastCallParams(m, "pool.dataset.set_quota").([]any); len(args) != 2 || args[0] != "pool/homes" {
		t.Fatalf("the limit goes on the dataset mounted at the home place, got %v", args)
	}
	s.homeLimits(t.Context(), []Subject{{UID: 3001, Home: homePlace + "/charlotte"}})
	if args, _ := lastCallParams(m, "pool.dataset.get_quota").([]any); len(args) == 0 || args[0] != "pool/homes" {
		t.Fatalf("the limit is read from the dataset mounted at the home place, got %v", args)
	}
}

// The card and /homes read a plain-folder home's limit from the dataset
// mounted at its parent, wherever that is mounted; under no known dataset it
// is not read at all, never guessed from the path.
func TestAHomeAtAnotherMountpointReadsItsLimitThere(t *testing.T) {
	m := datasetMap{at: map[string]string{"/srv/homes": "pool/homes"}}
	table := func(ds string) map[int64]PlaceUsage {
		if ds != "pool/homes" {
			return nil
		}
		return map[int64]PlaceUsage{3001: {UsedBytes: 10, QuotaBytes: 10737418240}}
	}
	if u, _ := homeUsage(m, "/srv/homes/rey", 3001, table); u == nil || u.UsedBytes != 10 || u.QuotaBytes != 10737418240 {
		t.Fatalf("want its use and limit from pool/homes, got %+v", u)
	}
	if u, locked := homeUsage(m, "/mnt/pool/elsewhere/rey", 3001, table); u != nil || locked {
		t.Fatalf("a home under no known dataset is unread, got %+v %v", u, locked)
	}
}

// /subjects (and an apply's observed) report the limit that applies to the
// home: none on one that is a dataset of its own, the parent's row otherwise.
func TestHomeLimitsReportNoLimitOnAHomeThatIsItsOwnDataset(t *testing.T) {
	s, _ := ownDatasetHome(t, `[42]`)
	got := s.homeLimits(t.Context(), []Subject{{UID: 3001, Home: homePlace + "/charlotte"}})
	if got[3001] != "0" {
		t.Fatalf("want no limit, got %v", got)
	}
	got = s.homeLimits(t.Context(), []Subject{{UID: 3001, Home: homePlace + "/charlotte-folder"}})
	if got[3001] != "10737418240" {
		t.Fatalf("a plain-folder home keeps its limit, got %v", got)
	}
}

// The card and /homes show no limit on such a home: the one on its parent
// does not reach it, and its table is not read.
func TestAHomeThatIsItsOwnDatasetShowsNoLimit(t *testing.T) {
	m := datasetMap{at: map[string]string{homePlace: "pool/main/home_dir", homePlace + "/charlotte": "pool/main/home_dir/charlotte"}}
	read := []string{}
	table := func(ds string) map[int64]PlaceUsage {
		read = append(read, ds)
		return map[int64]PlaceUsage{3001: {UsedBytes: 10, QuotaBytes: 10737418240}}
	}
	if u, _ := homeUsage(m, homePlace+"/charlotte", 3001, table); u == nil || u.QuotaBytes != 0 || u.UsedBytes != 10 || len(read) != 1 {
		t.Fatalf("want its use and no limit, from one table, got %+v from %v", u, read)
	}
	if u, _ := homeUsage(m, homePlace+"/rey", 3001, table); u == nil || u.QuotaBytes != 10737418240 {
		t.Fatalf("a plain-folder home keeps its limit, got %+v", u)
	}
}
