package main

import (
	"encoding/json"
	"errors"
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
	if answers == nil {
		answers = map[string]string{}
	}
	if _, set := answers["pool.dataset.query"]; !set {
		// The NAS agrees with the copy below: a fresh read finds the same mount.
		answers["pool.dataset.query"] = `[{"name":"pool/main/home_dir","mountpoint":"` + homePlace + `"}]`
	}
	m.fakeRPC.answers = answers
	m.fakeRPC.refuse = refuse
	m.fakeRPC.shares = `[{"name":"main","path":"/mnt/pool/main","enabled":true}]` // as the copy below
	if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "charlotte", UID: 3001, UIDKind: uidKindAccount}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.PutSetting(settingHomeRoot, Setting{Value: homePlace}); err != nil {
		t.Fatal(err)
	}
	// main › home_dir, a dataset of its own: the one home place.
	keepCopy(s, "reach", reachRead{shareRead: shareRead{
		places: []aclPlace{{path: homePlace, share: "main", folder: "home_dir"}},
		homeMap: homeMap{
			shares: []smbShare{{Name: "main", Path: "/mnt/pool/main", Enabled: true}},
			mounts: datasetMap{at: map[string]string{homePlace: "pool/main/home_dir"}},
		},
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
func TestNoHomeIsMadeUntilTheSystemHasALocationForThem(t *testing.T) {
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
	if !strings.Contains(out.Detail, "charlotte's role gives a home folder, and this system has no location for home folders chosen yet, so none was made.") {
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
// home is charlotte's home, inside the home place.
func datasetHome(t *testing.T, groups, datasets, home string) (*server, *mutatingRPC) {
	t.Helper()
	s, m := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":`+groups+`,"home":"`+home+`"}]`, map[string]string{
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

const ownHome = "pool/main/home_dir/charlotte"

// ownDatasetHome is datasetHome with charlotte's home a dataset of its own,
// made by hand inside the home place, its quota table held (`[]`: no limit).
func ownDatasetHome(t *testing.T, groups, held string) (*server, *mutatingRPC) {
	t.Helper()
	s, m := datasetHome(t, groups, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
		{"name":"pool/main/home_dir","mountpoint":"`+homePlace+`"},
		{"name":"`+ownHome+`","mountpoint":"`+homePlace+`/charlotte"}]`, homePlace+"/charlotte")
	m.fakeRPC.answers["pool.dataset.get_quota "+ownHome] = held
	return s, m
}

func sentLimit(m *mutatingRPC) bool {
	return slices.Contains(m.fakeRPC.calls, "pool.dataset.set_quota")
}

const (
	wants50GiB = `{"group":["lab_makers"],"home":["true"],"home_quota":["53687091200"]}`
	wantsNone  = `{"group":["lab_makers"],"home":["true"],"home_quota":["0"]}`
)

// Syndra never writes a limit on a home that is a dataset of its own (owner,
// 28 Dec 2026). With no limit there the plan plans none, and says why, last,
// with or without an account change beside it.
func TestThePlanSetsNoLimitOnAHomeThatIsItsOwnDataset(t *testing.T) {
	for groups, effect := range map[string]string{`[42]`: EffectNoChange, `[]`: EffectApply} {
		s, _ := ownDatasetHome(t, groups, `[]`)
		out := planHome(t, s, wants50GiB)
		if out.Effect != effect || !strings.HasSuffix(out.Detail, limitOwnDataset(0)) {
			t.Fatalf("groups %s: want %s and why, got %s %q", groups, effect, out.Effect, out.Detail)
		}
	}
}

// The apply writes no limit there, and says exactly what the plan said.
func TestTheApplySetsNoLimitOnAHomeThatIsItsOwnDataset(t *testing.T) {
	s, m := ownDatasetHome(t, `[42]`, `[]`)
	plan := planHome(t, s, wants50GiB)
	out := applyHome(t, s, wants50GiB)
	if out.Effect != EffectNoChange || out.Detail != plan.Detail {
		t.Fatalf("want no change, as planned (%q), got %s %q", plan.Detail, out.Effect, out.Detail)
	}
	if sentLimit(m) {
		t.Fatal("a limit on a home that is a dataset of its own must not be written")
	}
}

// Beside an account change (groups `[]`, so the roles' group is added), the
// whole apply: the account is changed, the limit is not sent, and the outcome
// ends with why, through limitNotSet, as the plan said it.
func TestAnAccountChangeOnAHomeThatIsItsOwnDatasetSendsNoLimit(t *testing.T) {
	s, m := ownDatasetHome(t, `[]`, `[]`)
	plan := planHome(t, s, wants50GiB)
	out := applyHome(t, s, wants50GiB)
	if out.Effect != EffectApplied || !strings.HasSuffix(out.Detail, limitOwnDataset(0)) || !strings.HasSuffix(plan.Detail, limitOwnDataset(0)) {
		t.Fatalf("want applied and why, as planned (%q), got %s %q", plan.Detail, out.Effect, out.Detail)
	}
	if !slices.Contains(m.fakeRPC.calls, "user.update") || sentLimit(m) {
		t.Fatalf("want the account changed and no limit sent, got %v", m.fakeRPC.calls)
	}
}

// The limit held is read where it applies, the home's own dataset, never its
// parent's (whose 10 GiB row here does not reach it). One set there by hand
// that is what the roles want is already so: nothing planned, nothing said.
// One that differs is not overwritten, and only the sentence says why. "No limit"
// wanted where there is none is already so.
func TestAnOwnDatasetHomesLimitIsReadThereAndNeverWritten(t *testing.T) {
	for _, c := range []struct {
		name, held, desired, said string
	}{
		{"none, 50 GiB wanted", `[]`, wants50GiB, "Limit now: none."},
		{"50 GiB by hand, 50 GiB wanted", `[{"id":3001,"quota":53687091200}]`, wants50GiB, ""},
		{"5 GiB by hand, 50 GiB wanted", `[{"id":3001,"quota":5368709120}]`, wants50GiB, "Limit now: 5 GiB."},
		{"none, none wanted", `[]`, wantsNone, ""},
		{"5 GiB by hand, none wanted", `[{"id":3001,"quota":5368709120}]`, wantsNone, "Limit now: 5 GiB."},
	} {
		s, m := ownDatasetHome(t, `[42]`, c.held)
		want := "Already in the requested state."
		if c.said != "" {
			// The owner's words (28 Dec 2026), with the limit held there, and
			// nothing before them: the limit wanted is not held (owner, 29 Dec 2026).
			want = "Syndra doesn't set this home's limit: it is a dataset of its own. " + c.said +
				" Nothing for you to do unless you want Syndra to set it; then make it a plain folder."
		}
		if out := planHome(t, s, c.desired); out.Effect != EffectNoChange || out.Detail != want {
			t.Errorf("%s: plan %s %q, want %q", c.name, out.Effect, out.Detail, want)
		}
		if out := applyHome(t, s, c.desired); out.Detail != want || sentLimit(m) {
			t.Errorf("%s: apply %q (sent: %v), want %q and nothing sent", c.name, out.Detail, sentLimit(m), want)
		}
		if args, _ := lastCallParams(m, "pool.dataset.get_quota").([]any); len(args) == 0 || args[0] != ownHome {
			t.Errorf("%s: the limit is read from the home's own dataset, got %v", c.name, args)
		}
	}
}

// A home path written with a trailing slash is the same home: its limit is
// read where it applies and nothing is sent.
func TestAHomeWithATrailingSlashIsTheSameHome(t *testing.T) {
	s, m := datasetHome(t, `[42]`, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
		{"name":"pool/main/home_dir","mountpoint":"`+homePlace+`"},
		{"name":"`+ownHome+`","mountpoint":"`+homePlace+`/charlotte"}]`, homePlace+"/charlotte/")
	m.fakeRPC.answers["pool.dataset.get_quota "+ownHome] = `[]`
	if out := planHome(t, s, wants50GiB); !strings.HasSuffix(out.Detail, limitOwnDataset(0)) {
		t.Fatalf("want the sentence for the home's own dataset, got %s %q", out.Effect, out.Detail)
	}
	if got := s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: homePlace + "/charlotte/"}}); got[3001] != "0" {
		t.Fatalf("want its own dataset's limit (none), got %v", got)
	}
}

// A home place mounted somewhere other than /mnt/<its name> is still a home
// place: a plain-folder home in it keeps its limit, written on and read from
// the dataset mounted there (datasetAt), never one named after the path.
func TestAHomePlaceAtAnotherMountpointKeepsItsLimits(t *testing.T) {
	s, m := datasetHome(t, `[42]`, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
		{"name":"pool/homes","mountpoint":"`+homePlace+`"}]`, homePlace+"/charlotte")
	out := planHome(t, s, wants50GiB)
	if out.Effect != EffectApply || out.Detail != "Home folder limit set to 50 GiB." {
		t.Fatalf("want its limit planned, got %s %q", out.Effect, out.Detail)
	}
	if out := applyHome(t, s, wants50GiB); out.Effect != EffectApplied {
		t.Fatalf("want its limit set, got %s %q", out.Effect, out.Detail)
	}
	if args, _ := lastCallParams(m, "pool.dataset.set_quota").([]any); len(args) != 2 || args[0] != "pool/homes" {
		t.Fatalf("the limit goes on the dataset mounted at the home place, got %v", args)
	}
	s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: homePlace + "/charlotte"}})
	if args, _ := lastCallParams(m, "pool.dataset.get_quota").([]any); len(args) == 0 || args[0] != "pool/homes" {
		t.Fatalf("the limit is read from the dataset mounted at the home place, got %v", args)
	}
}

// The card and /homes read a home's use and limit from the one table of the
// dataset holding its files, wherever that is mounted: the home's own when it
// is a dataset, else its parent's; under no known dataset it is not read at
// all, never guessed from the path.
func TestAHomesLimitIsReadFromTheDatasetHoldingIt(t *testing.T) {
	m := datasetMap{at: map[string]string{"/srv/homes": "pool/homes", "/srv/homes/charlotte": "pool/homes/charlotte"}}
	read := []string{}
	table := func(ds string) map[int64]PlaceUsage {
		read = append(read, ds)
		return map[int64]PlaceUsage{3001: {UsedBytes: int64(len(ds)), QuotaBytes: int64(len(ds)) << 30}}
	}
	for home, ds := range map[string]string{
		"/srv/homes/rey": "pool/homes", "/srv/homes/charlotte": "pool/homes/charlotte",
		// The same homes, written loosely: read where the clean path is.
		"/srv/homes//charlotte": "pool/homes/charlotte", "/srv/homes/charlotte/x/..": "pool/homes/charlotte",
	} {
		read = read[:0]
		u, _ := homeUsage(homeMap{mounts: m}, home, 3001, table)
		if u == nil || u.UsedBytes != int64(len(ds)) || u.QuotaBytes != int64(len(ds))<<30 || !slices.Equal(read, []string{ds}) {
			t.Errorf("%s: want its use and limit from %s alone, got %+v from %v", home, ds, u, read)
		}
	}
	if u, locked := homeUsage(homeMap{mounts: m}, "/mnt/pool/elsewhere/rey", 3001, table); u != nil || locked {
		t.Fatalf("a home under no known dataset is unread, got %+v %v", u, locked)
	}
}

// /subjects (and an apply's observed) report the limit that applies to the
// home, read where it applies: on a home that is a dataset of its own, its own
// table's (none, or one set by hand), never its parent's.
func TestHomeLimitsReadAnOwnDatasetHomesOwnLimit(t *testing.T) {
	for held, want := range map[string]string{`[]`: "0", `[{"id":3001,"quota":5368709120}]`: "5368709120"} {
		s, _ := ownDatasetHome(t, `[42]`, held)
		if got := s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: homePlace + "/charlotte"}}); got[3001] != want {
			t.Errorf("held %s: want %s, got %v", held, want, got)
		}
		if got := s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: homePlace + "/charlotte-folder"}}); got[3001] != "10737418240" {
			t.Errorf("a plain-folder home keeps its parent's limit, got %v", got)
		}
	}
}

// homeLimits makes only its own reads (homeLimitReads), never the whole reach
// read: no ACL, listing or group read for a limit.
func TestHomeLimitsMakeOnlyTheirReads(t *testing.T) {
	if want := []string{"sharing.smb.query", "pool.dataset.query", "pool.dataset.get_quota"}; !slices.Equal(homeLimitReads, want) {
		t.Fatalf("homeLimitReads %v, want %v", homeLimitReads, want)
	}
	s, m := ownDatasetHome(t, `[42]`, `[]`)
	ageCopies(s, freshMaxAge+time.Minute) // a reach read now would go to the NAS
	m.fakeRPC.calls = nil
	if got := s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: homePlace + "/charlotte"}}); got[3001] != "0" {
		t.Fatalf("want its limit read, got %v", got)
	}
	for _, c := range m.fakeRPC.calls {
		if !slices.Contains(homeLimitReads, c) {
			t.Errorf("homeLimits called %s, not one of its reads", c)
		}
	}
}

// Every home in a share has its limit reported, as /homes reads it: one made
// by hand at a share's root reads the limit on the share's dataset, the one
// that applies to it. Only the writer (quotaOwed) keeps to the home places, so
// its limit is read and never set.
func TestHomeLimitsReportEveryHomeInAShare(t *testing.T) {
	s, m := ownDatasetHome(t, `[42]`, `[]`)
	if got := s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: "/mnt/pool/main/charlotte"}}); got[3001] != "10737418240" {
		t.Fatalf("want a home at a share's root reported with its share's limit, got %v", got)
	}
	if got := s.homeLimits(t.Context(), s.homeMapOnce(t.Context()), []Subject{{UID: 3001, Home: "/mnt/pool/elsewhere/charlotte"}}); len(got) != 0 {
		t.Fatalf("want a home in no share left out, got %v", got)
	}
	_, _, owed, err := s.quotaOwed(t.Context(), s.homeMapOnce(t.Context()), mustDesired(t, wants50GiB), "/mnt/pool/main/charlotte", 3001)
	if owed || !errors.As(err, new(homeNotInPlace)) || sentLimit(m) {
		t.Fatalf("a home outside a home place is never written: owed %v, err %v", owed, err)
	}
}

// Setting a limit reads only what reading one reads, live (homeLimitReads),
// then writes: never the whole reach read, nor its cached copy.
func TestALimitIsSetFromTheReadsThatReadIt(t *testing.T) {
	if want := append(slices.Clone(homeLimitReads), "pool.dataset.set_quota"); !slices.Equal(limitFunctions, want) {
		t.Fatalf("limitFunctions %v, want %v", limitFunctions, want)
	}
	s, m := datasetHome(t, `[42]`, `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},
		{"name":"pool/main/home_dir","mountpoint":"`+homePlace+`"}]`, homePlace+"/charlotte")
	m.fakeRPC.calls = nil
	if _, _, owed, err := s.quotaOwed(t.Context(), s.homeMapOnce(t.Context()), mustDesired(t, wants50GiB), homePlace+"/charlotte", 3001); !owed || err != nil {
		t.Fatalf("want the limit owed, got %v %v", owed, err)
	}
	for _, c := range m.fakeRPC.calls {
		if !slices.Contains(homeLimitReads, c) {
			t.Errorf("quotaOwed called %s, not one of homeLimitReads", c)
		}
	}
	if !slices.Contains(m.fakeRPC.calls, "pool.dataset.query") {
		t.Errorf("want where the home is read live, got %v", m.fakeRPC.calls)
	}
}

func mustDesired(t *testing.T, raw string) desiredState {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	d, err := decodeDesiredFields(fields)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A limit whose current value could not be read is not checked, and the plan
// says so, never "Already in the requested state." (owner, 29 Dec 2026).
func TestAPlanSaysALimitWhoseValueWasNotReadIsNotChecked(t *testing.T) {
	s, _ := homeServer(t, `[{"username":"charlotte","id":11,"uid":3001,"locked":false,"smb":true,"groups":[42],"home":"`+homePlace+`/charlotte"}]`,
		nil, map[string]string{"pool.dataset.get_quota": "[EFAULT] the dataset is locked"})
	const want = "Home folder limit not checked: its current value could not be read from TrueNAS. The next apply tries again."
	if out := planHome(t, s, wants50GiB); out.Effect != EffectNoChange || out.Detail != want {
		t.Fatalf("want %s %q, got %s %q", EffectNoChange, want, out.Effect, out.Detail)
	}
}

// A home outside the home locations (a share's root here): Syndra reads its
// limit and never sets it, and says so in the plan and the apply alike (owner,
// 29 Dec 2026), never "Already in the requested state.": beside an account
// change after it, the apply saying the change was made; with none, alone.
func TestAHomeOutsideTheHomePlacesGetsNoLimitAndSaysSo(t *testing.T) {
	const datasets = `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},{"name":"pool/main/home_dir","mountpoint":"` + homePlace + `"}]`
	const (
		said = "Home folder limit not set: this home folder is outside the locations Syndra manages, so Syndra leaves its limit alone. Nothing for you to do."
		made = "Home folder limit not set: this home folder is outside the locations Syndra manages, so Syndra leaves its limit alone. The account change above was made. Nothing for you to do."
	)
	s, m := datasetHome(t, `[]`, datasets, "/mnt/pool/main/charlotte")
	if plan := planHome(t, s, wants50GiB); plan.Effect != EffectApply || plan.Detail != "Joins lab_makers. "+said {
		t.Fatalf("want the plan's change, then why; got %s %q", plan.Effect, plan.Detail)
	}
	if out := applyHome(t, s, wants50GiB); out.Effect != EffectApplied || !strings.HasSuffix(out.Detail, made) || sentLimit(m) {
		t.Fatalf("want applied, no limit sent, and why; got %s %q (sent: %v)", out.Effect, out.Detail, sentLimit(m))
	}
	s, m = datasetHome(t, `[42]`, datasets, "/mnt/pool/main/charlotte")
	if plan := planHome(t, s, wants50GiB); plan.Effect != EffectNoChange || plan.Detail != said {
		t.Fatalf("want the plan to say why alone; got %s %q", plan.Effect, plan.Detail)
	}
	if out := applyHome(t, s, wants50GiB); out.Effect != EffectNoChange || out.Detail != said || sentLimit(m) {
		t.Fatalf("want no change and why, as planned; got %s %q (sent: %v)", out.Effect, out.Detail, sentLimit(m))
	}
}

// quotaOwed's every error is one of its four named kinds, so the plan's
// limitPlanNote and the apply's limitNotSet each name its case: a limit Syndra
// does not set (homeNotInPlace, homeOwnDataset), where the home is unread
// (homeWhereUnread), or the limit's own read (limitUnread), the only one left
// once the others are matched.
func TestEveryErrorOfQuotaOwedIsNamed(t *testing.T) {
	const datasets = `[{"name":"pool/main","mountpoint":"/mnt/pool/main"},{"name":"pool/main/home_dir","mountpoint":"` + homePlace + `"}]`
	for _, c := range []struct {
		name, home string
		refuse     string
		named      func(error) bool
	}{
		{"outside the locations", "/mnt/pool/main/charlotte", "", func(e error) bool { return errors.As(e, new(homeNotInPlace)) }},
		{"where unread", homePlace + "/charlotte", "pool.dataset.query", func(e error) bool { return errors.As(e, new(homeWhereUnread)) }},
		{"its value unread", homePlace + "/charlotte", "pool.dataset.get_quota", func(e error) bool { return errors.As(e, new(limitUnread)) }},
	} {
		s, m := datasetHome(t, `[42]`, datasets, c.home)
		if c.refuse != "" {
			m.fakeRPC.refuse = map[string]string{c.refuse: "[EFAULT] refused"}
		}
		_, _, _, err := s.quotaOwed(t.Context(), s.homeMapOnce(t.Context()), mustDesired(t, wants50GiB), c.home, 3001)
		if err == nil || !c.named(err) {
			t.Errorf("%s: want its named kind, got %T %v", c.name, err, err)
		}
	}
	s, _ := ownDatasetHome(t, `[42]`, `[]`)
	if _, _, _, err := s.quotaOwed(t.Context(), s.homeMapOnce(t.Context()), mustDesired(t, wants50GiB), homePlace+"/charlotte", 3001); !errors.As(err, new(homeOwnDataset)) {
		t.Errorf("own dataset: want homeOwnDataset, got %T %v", err, err)
	}
}
