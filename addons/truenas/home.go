package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Home folders by role (truenas-reconcile D10, owner 14 Oct 2026).
//
// A role can put its holders' home folders under a place on the NAS. Each
// person's folder is <place>/<account name>, created by TrueNAS itself
// (`home_create`) with mode 700, which is how the one hand-made home on the
// production NAS is private. The rules are about data, so they are strict:
//
//   - A home is never moved. An account whose home is somewhere else keeps it,
//     and the outcome says where the role would have put it.
//   - A home is never removed. Losing the role leaves the folder, and the files.
//   - Two roles naming different places: the home is left as it is.
//   - A folder that already exists and belongs to another uid is refused: a new
//     account must never inherit an old member's files.

// noHome is TrueNAS's home for an account without one.
const noHome = "/var/empty"

func homeOf(raw string) string {
	if raw == "" || raw == noHome || raw == "/nonexistent" {
		return ""
	}
	return raw
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimRight(strings.TrimSpace(v), "/")
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// homeDecision is what a convergence does about one account's home folder.
type homeDecision struct {
	// path is set when the home should be created there.
	path string
	// note is what the outcome says when it is not (moved, disputed, taken).
	note string
}

// fileStat is the part of a `filesystem.stat` reply this add-on reads.
type fileStat struct {
	UID int64 `json:"uid"`
}

// statOwner returns the owner uid of a path, or ErrNoSuchPath. A stat that
// fails for any other reason is an error, never "free".
func (s *server) statOwner(ctx context.Context, p string) (int64, error) {
	var st fileStat
	if err := s.nas.call(ctx, "filesystem.stat", []any{p}, &st); err != nil {
		if errors.Is(err, ErrNoSuchPath) {
			return 0, ErrNoSuchPath
		}
		return 0, fmt.Errorf("read %s: %w", p, err)
	}
	return st.UID, nil
}

// decideHome applies the rules above. uid is the account's, or -1 for one that
// does not exist yet. live false is a plan from the stored copy, with no NAS to
// ask: the folder is taken as free, as projected takes it for a create, and the
// apply, which only ever runs live, makes the read.
func (s *server) decideHome(ctx context.Context, desired desiredState, username, current string, uid int64, live bool) (homeDecision, error) {
	if !desired.managed[FieldHome] || !desired.wantsHome {
		return homeDecision{}, nil
	}
	if desired.managed[FieldEnabled] && !desired.enabled {
		// An account being switched off gets no new folder. The home rides in
		// the same update as the lock, and a refused home would take the lock
		// down with it.
		return homeDecision{}, nil
	}
	if desired.homeRoot == "" {
		return homeDecision{note: fmt.Sprintf("%s's role gives a home folder, and this system has no place for home folders chosen yet, so none was made.", username)}, nil
	}
	want := path.Join(desired.homeRoot, username)
	switch current {
	case want:
		return homeDecision{}, nil
	case "":
	default:
		// Already has one, made before the location changed or by hand. It
		// stays where it is: Syndra never moves a home folder.
		return homeDecision{}, nil
	}
	if !live {
		return homeDecision{path: want}, nil
	}
	owner, err := s.statOwner(ctx, want)
	switch {
	case errors.Is(err, ErrNoSuchPath):
		return homeDecision{path: want}, nil
	case err != nil:
		return homeDecision{}, err
	case uid >= 0 && owner == uid:
		return homeDecision{path: want}, nil
	default:
		return homeDecision{note: fmt.Sprintf("A folder already exists at %s and belongs to someone else (uid %d), so it was not made %s's home.",
			want, owner, username)}, nil
	}
}

// homeFields is the part of a user.create or user.update that makes the home
// at p, decideHome's <place>/<account name>. With `home_create`, TrueNAS takes
// `home` as the PARENT, refuses it unless it is already a folder, and makes
// <home>/<username> itself (middlewared plugins/account.py, TS-25.04 to
// TS-25.10.7: validate_homedir_path, setup_homedir, do_update). So it is sent
// the place: sent p, it refuses a new home, and nests an existing one a level
// down. Neither call here renames, so the username TrueNAS joins is p's last
// element. TrueNAS also refuses a `home` that is any account's home already
// (account.py:518-523, `in_use`): an account whose home is the place itself
// blocks every home made there.
func homeFields(p string) map[string]any {
	return map[string]any{"home": path.Dir(p), "home_create": true, "home_mode": "700"}
}

// convergeQuota sets the account's limit on the dataset holding its home, when
// one is wanted and it differs. A limit nobody gives any more is left as it
// is: removing it would make the folder unlimited, which no one decided.
//
// Within an apply whose gate left any of its functions unjudged (a lock, which
// its limit never holds: applyFunctions), it is skipped, and the limit stays
// as TrueNAS holds it.
func (s *server) convergeQuota(ctx context.Context, who caller, desired desiredState, home string, uid int64) (string, error) {
	if !judgedAll(ctx, limitFunctions...) {
		return "", nil
	}
	dataset, want, owed, err := s.quotaOwed(ctx, desired, home, uid)
	if err != nil || !owed {
		// Only the limit's reads so far: the limit itself was not sent.
		if err != nil {
			err = limitUnread{readBeforeWrite(err)}
		}
		return "", err
	}
	if err := s.send(ctx, who, "pool.dataset.set_quota", []any{dataset, []any{map[string]any{
		"quota_type": "USER", "id": strconv.FormatInt(uid, 10), "quota_value": want,
	}}}, nil); err != nil {
		return "", fmt.Errorf("set the home folder limit: %w", err)
	}
	return quotaWords(want), nil
}

// errHomeOwnDataset is a limit wanted on a home that is a dataset of its own
// (quotaOwed), other than the one it holds: not sent, since Syndra never
// writes a limit there (owner, 28 Dec 2026).
var errHomeOwnDataset = errors.New("the home is a dataset of its own, where this add-on writes no limit")

// limitOwnDataset is what the plan and the apply say of a limit not sent for
// errHomeOwnDataset.
const limitOwnDataset = "Home folder limit not set: this home is a dataset of its own, and a limit on its parent does not reach it. " +
	"Nothing for you to do unless you want this home limited; then make it a plain folder."

// quotaWords is what an outcome says about a limit it sets.
func quotaWords(want int64) string {
	if want == 0 {
		return "Home folder limit lifted."
	}
	return fmt.Sprintf("Home folder limit set to %s.", humanBytes(want))
}

// quotaOwed reads, and only reads, whether the account's limit differs from
// what its roles want: the plan asks it so it plans the limit the apply sets,
// and the apply asks it before writing.
//
// Only for a home that sits in one of the home places (homePlaceAt). A user
// quota is per dataset, so on a home made by hand somewhere else (a share's
// root, say) it would cap everything the person owns in the whole share.
//
// The limit held is read where it applies (homeDataset). A home that is
// itself a dataset (made by hand: home_create makes a folder) is never
// written to (owner, 28 Dec 2026: no refquota while homes are folders): a
// limit wanted there other than the one it holds is errHomeOwnDataset.
func (s *server) quotaOwed(ctx context.Context, desired desiredState, home string, uid int64) (dataset string, want int64, owed bool, err error) {
	if !desired.managed[FieldHomeQuota] || home == "" || (desired.homeQuota == 0 && !desired.homeUnlimited) {
		return "", 0, false, nil
	}
	want = desired.homeQuota
	if desired.homeUnlimited {
		want = 0 // TrueNAS's "no quota"
	}
	read, _, err := s.reach(ctx, false)
	if err != nil {
		return "", 0, false, fmt.Errorf("read where home folders may go: %w", err)
	}
	home = path.Clean(home)
	if !homePlaceAt(read.shares, read.mounts, path.Dir(home)) {
		return "", 0, false, nil
	}
	dataset, _ = homeDataset(read.mounts, home) // never "": a home place is a dataset
	var rows []quotaRow
	if err := s.nas.call(ctx, "pool.dataset.get_quota", []any{dataset, "USER", []any{[]any{"id", "=", uid}}}, &rows); err != nil {
		return "", 0, false, fmt.Errorf("read the home folder limit: %w", err)
	}
	var held int64 // no row is no limit
	for _, r := range rows {
		if r.ID == uid {
			held = r.Quota
		}
	}
	switch {
	case held == want:
		return dataset, want, false, nil
	case read.mounts.at[home] != "": // a dataset of its own
		return "", 0, false, errHomeOwnDataset
	}
	return dataset, want, true, nil
}

// homeLimits is each home folder's limit as TrueNAS holds it, by uid: the
// effective one, already combined (design §3: the add-on combines once, and
// holding is observed), in the field's wire shape ("0" is no limit), read
// where it applies, as /homes reads it (homeUsage), one quota table per
// dataset. Only for a home in a home place, the homes whose limit Syndra
// manages (quotaOwed). An account with no such home, or whose table could not
// be read, is left out: its limit is unknown, which is never "no limit".
func (s *server) homeLimits(ctx context.Context, subjects []Subject) map[int64]string {
	shares, err := s.enabledShares(ctx)
	if err != nil {
		return nil
	}
	mounts, err := s.datasetMounts(ctx)
	if err != nil {
		return nil
	}
	tables := map[string]map[int64]PlaceUsage{}
	table := func(dataset string) map[int64]PlaceUsage {
		t, done := tables[dataset]
		if !done {
			t = s.userQuotas(ctx, dataset)
			tables[dataset] = t
		}
		return t
	}
	out := map[int64]string{}
	for _, sub := range subjects {
		if !homePlaceAt(shares, mounts, path.Dir(path.Clean(sub.Home))) {
			continue
		}
		if u, _ := homeUsage(mounts, sub.Home, sub.UID, table); u != nil {
			out[sub.UID] = strconv.FormatInt(u.QuotaBytes, 10)
		}
	}
	return out
}

// humanBytes says a limit the way a person reads one.
func humanBytes(n int64) string {
	const gib = 1 << 30
	if n%gib == 0 {
		return fmt.Sprintf("%d GiB", n/gib)
	}
	return fmt.Sprintf("%.1f GiB", float64(n)/gib)
}

// homePlaces are where a role may put home folders: the folders at the top of
// each enabled SMB share that are datasets of their own, so a home is always
// somewhere a member can reach, and its limit is a quota on a dataset that
// holds only homes. The share's own root is left out (homes belong in a folder
// of their own), and so are hidden folders and plain directories: on the live
// NAS an application's share has two dozen of each, and none is a place for
// people's homes. Each is labelled the way people say it, `main › home_dir`.
func (s *server) homePlaces(ctx context.Context) (paths []string, labels map[string]string, err error) {
	read, _, err := s.reach(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	paths, labels = homePlacesIn(read.shareRead)
	return paths, labels, nil
}

// homePlacesIn is homePlaces of one read.
func homePlacesIn(read shareRead) (paths []string, labels map[string]string) {
	labels = map[string]string{}
	for _, p := range read.places {
		if p.folder != "" && homePlaceAt(read.shares, read.mounts, p.path) {
			paths = append(paths, p.path)
			labels[p.path] = p.share + " › " + p.folder
		}
	}
	return uniqueSorted(paths), labels
}

// homePlaceAt is whether dir is a home place: a folder at the top of an
// enabled share, not hidden, that is a dataset of its own.
func homePlaceAt(shares []smbShare, m datasetMap, dir string) bool {
	if m.at[dir] == "" {
		return false
	}
	for _, sh := range shares {
		if name, ok := strings.CutPrefix(dir, sh.Path+"/"); ok && name != "" && !strings.Contains(name, "/") && !strings.HasPrefix(name, ".") {
			return true
		}
	}
	return false
}

// HomeUsage is one account's home folder: where it is, what is saved in it, and
// the limit TrueNAS holds for it. QuotaBytes 0 is no limit set.
type HomeUsage struct {
	Username  string `json:"username"`
	AccountID string `json:"account_id"`
	// Subject is the subject this account is bound to, by the attribution
	// /subjects gives (attribute): Syndra matches a home to a person by it,
	// never by name. Absent when no binding names the account.
	Subject    string `json:"subject,omitempty"`
	Home       string `json:"home"`
	UsedBytes  int64  `json:"used_bytes"`
	QuotaBytes int64  `json:"quota_bytes,omitempty"`
	// NotCounted is "locked" for a home whose dataset is encrypted with its
	// key not loaded: its use is unknown, UsedBytes 0 is not a reading, and
	// the list is still whole (a locked home affects only itself).
	NotCounted string `json:"not_counted,omitempty"`
}

// HomesResponse is every account with a home folder in a share Syndra
// considers, with its use, for the system page: "She has 18.4 GB in her home
// folder now", and how many homes are already in a folder before the location
// changes. QuotaRead is false when a dataset's quota table couldn't be read;
// the homes are still listed, with no use: a partial read, not a stale one
// (design §4's table: contract 1's usage_read).
type HomesResponse struct {
	Homes     []HomeUsage `json:"homes"`
	QuotaRead bool        `json:"quota_read"`
	// Observed is the account read behind the list, or the copy of it
	// (fresh.go).
	Observed
}

// handleHomes answers every home folder: the copy, or a read of the NAS now
// (fresh.go).
func (s *server) handleHomes(w http.ResponseWriter, r *http.Request, _ []byte) {
	val, obs, err := s.fresh.read(r.Context(), "homes", wantsFresh(r), func(ctx context.Context) (any, time.Time, error) {
		out, err := s.readHomes(ctx)
		return out, time.Now(), err
	})
	if writeCooldown(w, err) {
		return
	}
	if errors.Is(err, errStoreUnreadable) {
		// The bindings each home is attributed by: the add-on's records, not
		// the NAS, failed.
		writeError(w, http.StatusInternalServerError, CodeStoreUnreadable, subjectsStoreUnreadable, nil)
		return
	}
	if err != nil {
		writeNotRead(w, err)
		return
	}
	out := val.(HomesResponse)
	out.Observed = obs
	writeJSON(w, http.StatusOK, out)
}

// readHomes reads every home folder once: one user read, one quota read per
// dataset that holds homes.
func (s *server) readHomes(ctx context.Context) (HomesResponse, error) {
	snap, err := s.readSubjects(ctx)
	if err != nil {
		return HomesResponse{}, err
	}
	shares, err := s.enabledShares(ctx)
	if err != nil {
		return HomesResponse{}, err
	}
	// Whose each home is: the one attribution /subjects serves, over this read.
	at, err := s.attribute(snap.Subjects)
	if err != nil {
		return HomesResponse{}, unreadable(err)
	}
	mounts, err := s.datasetMounts(ctx)
	if err != nil {
		return HomesResponse{}, err
	}
	out := HomesResponse{Homes: []HomeUsage{}, QuotaRead: true}
	quotas := map[string]map[int64]PlaceUsage{}
	tableOf := func(dataset string) map[int64]PlaceUsage {
		table, read := quotas[dataset]
		if !read {
			table = s.userQuotas(ctx, dataset)
			quotas[dataset] = table
		}
		return table
	}
	for _, sub := range snap.Subjects {
		if _, inside, ok := shareAt(shares, sub.Home); !ok || inside == "" {
			continue
		}
		h := HomeUsage{Username: sub.Username, AccountID: accountID(sub.UID), Subject: at.subjectOf[rowOf(&sub)], Home: sub.Home}
		// Read as the member's card reads it (homeUsage). One not read makes
		// the list partial; a locked one is that home's alone (owner, 21 Nov
		// 2026): never a 0.
		if u, locked := homeUsage(mounts, sub.Home, sub.UID, tableOf); locked {
			h.NotCounted = notCountedLocked
		} else if u == nil {
			out.QuotaRead = false
		} else {
			h.UsedBytes, h.QuotaBytes = u.UsedBytes, u.QuotaBytes
		}
		out.Homes = append(out.Homes, h)
	}
	sort.Slice(out.Homes, func(i, j int) bool { return out.Homes[i].Username < out.Homes[j].Username })
	return out, nil
}
