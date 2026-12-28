package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"
)

// Where a person can actually connect, read from the NAS's own folder ACLs.
//
// A mapping says which group someone is in; only the ACL says what that group
// opens. Deriving addresses from group names (`smb://host/<group>`) assumed a
// share per group, and on the live NAS no share is named after any group. A
// second copy of "who opens what" kept in Syndra would be a second definition
// that drifts, so the NAS is read instead.
//
// ponytail: one level deep, each enabled share's root and its first-level
// folders. That matches a layout where each first-level folder is its own
// dataset; a grant deeper down shows as the folder above it. Read a level
// further if a share ever grants below its first level.

const (
	accessNone   = ""
	accessRead   = "read"
	accessChange = "change"
)

// Place is somewhere a person can connect, and what they can do there.
type Place struct {
	Share string `json:"share"`
	// Folder is the path inside the share, empty for the share's own root.
	Folder string `json:"folder,omitempty"`
	// Path is the absolute path on the NAS.
	Path string `json:"path"`
	// Access is "read" or "change". A place someone can only traverse is not a
	// place.
	Access string `json:"access"`
	// Dataset holds the place, the one whose user quota table says what someone
	// has saved there.
	Dataset string `json:"dataset,omitempty"`
	// Home marks the member's own home folder.
	Home bool `json:"home,omitempty"`
	// Usage is what the member has saved there. Only on a member's own places
	// they can change, and only when all of it could be read; a read-only
	// place has nothing of theirs to count.
	Usage *PlaceUsage `json:"usage,omitempty"`
	// NotCounted is why a place they can change has no usage when the NAS
	// itself is why, never a read that failed: "folder", a plain folder in a
	// dataset it shares with what lies beside it, which the NAS does not count
	// on its own; "locked", the place is a locked dataset, whose files cannot
	// be read (one inside it leaves the rest counted).
	NotCounted string `json:"not_counted,omitempty"`
}

// Why a place has no usage (Place.NotCounted).
const (
	notCountedFolder = "folder"
	notCountedLocked = "locked"
)

// PlaceUsage is one member's use of one place. UsedBytes 0 is "nothing saved
// here yet", a real answer.
type PlaceUsage struct {
	UsedBytes  int64 `json:"used_bytes"`
	QuotaBytes int64 `json:"quota_bytes,omitempty"`
}

// aclEntry is one NFS4 ACE, read unsimplified so every permission is explicit.
// ID is the uid or gid of a USER or GROUP entry; the schema allows null
// (`int | null`, in the NFS4 and POSIX1E branches alike). A USER or GROUP
// entry without one is a read error (readACL): who it opens to is unknown.
type aclEntry struct {
	Tag   string          `json:"tag"`
	ID    *int64          `json:"id"`
	Type  string          `json:"type"`
	Perms map[string]bool `json:"perms"`
	Flags map[string]bool `json:"flags"`
}

// aclPlace is one folder as read: where it is, and its ACL.
type aclPlace struct {
	share, folder, path, dataset string
	// ownerGID is nil for a folder with no owning group, whose group@ then
	// applies to nobody (never gid 0, which is root's).
	ownerGID *int64
	acl      []aclEntry
}

// principals is who an evaluation is for: the groups an account is in, by gid.
// everyone@ applies to every account, so it is always counted.
type principals map[int64]bool

// allowed is NFS4's own rule: the entries are read in order, and the first one
// that applies to the reader and names the permission decides it.
func (p aclPlace) allowed(who principals, perm string) bool {
	for _, e := range p.acl {
		if e.Flags["INHERIT_ONLY"] || !e.Perms[perm] {
			continue
		}
		if e.Tag == "everyone@" || (e.Tag == "GROUP" && e.ID != nil && who[*e.ID]) || (e.Tag == "group@" && p.ownerGID != nil && who[*p.ownerGID]) {
			return e.Type == "ALLOW"
		}
	}
	return false
}

func (p aclPlace) access(who principals) string {
	switch {
	case !p.allowed(who, "READ_DATA"):
		return accessNone
	case p.allowed(who, "WRITE_DATA"):
		return accessChange
	default:
		return accessRead
	}
}

func accessRank(a string) int {
	switch a {
	case accessChange:
		return 2
	case accessRead:
		return 1
	}
	return 0
}

// placesFor is everywhere `who` can connect, and what they can do there. A
// share's root is listed when it opens; a folder inside it only when it gives
// more than the root does, since what the root opens is reached through it.
// A folder behind a root `who` can't traverse is out of reach.
//
// beyond, when set, is a baseline to report above: an operator asking what a
// group opens wants what holding it ADDS, not what every account has anyway.
func placesFor(read []aclPlace, who, beyond principals) []Place {
	out := []Place{}
	roots := map[string]aclPlace{}
	for _, p := range read {
		if p.folder == "" {
			roots[p.share] = p
		}
	}
	for _, p := range read {
		got := p.access(who)
		floor := 0
		if beyond != nil {
			floor = accessRank(p.access(beyond))
		}
		if p.folder != "" {
			root := roots[p.share]
			if !root.allowed(who, "EXECUTE") {
				continue
			}
			if r := accessRank(root.access(who)); r > floor {
				floor = r
			}
		}
		if accessRank(got) <= floor {
			continue
		}
		out = append(out, Place{Share: p.share, Folder: p.folder, Path: p.path, Access: got, Dataset: p.dataset})
	}
	sortPlaces(out)
	return out
}

func sortPlaces(ps []Place) {
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Home != ps[j].Home {
			return ps[i].Home
		}
		if ps[i].Share != ps[j].Share {
			return ps[i].Share < ps[j].Share
		}
		return ps[i].Folder < ps[j].Folder
	})
}

// shareRead is one read of where people connect: the enabled shares, the
// datasets that hold them, and the ACLs at each share's root and first-level
// folders.
type shareRead struct {
	places []aclPlace
	shares []smbShare
	mounts datasetMap
}

// reachRead is one read of who opens what: the groups, and the folder ACLs
// they are named in.
type reachRead struct {
	shareRead
	groups []nasGroup
}

// reach is who opens what, through the fresher (fresh.go): the copy unless
// fresh asks for a read of the NAS now. A write that must be judged against
// what is there reads readSharesACLs itself.
func (s *server) reach(ctx context.Context, fresh bool) (reachRead, Observed, error) {
	val, obs, err := s.fresh.read(ctx, "reach", fresh, func(ctx context.Context) (any, time.Time, error) {
		groups, err := s.readGroups(ctx)
		if err != nil {
			return nil, time.Time{}, err
		}
		acls, err := s.readSharesACLs(ctx)
		if err != nil {
			return nil, time.Time{}, err
		}
		return reachRead{acls, groups}, time.Now(), nil
	})
	if err != nil {
		return reachRead{}, Observed{}, err
	}
	return val.(reachRead), obs, nil
}

// readSharesACLs reads each enabled share's root and first-level folders.
func (s *server) readSharesACLs(ctx context.Context) (shareRead, error) {
	shares, err := s.enabledShares(ctx)
	if err != nil {
		return shareRead{}, err
	}
	datasets, err := s.datasetMounts(ctx)
	if err != nil {
		return shareRead{}, err
	}
	out := []aclPlace{}
	for _, sh := range shares {
		root, err := s.readACL(ctx, sh.Path)
		if err != nil {
			return shareRead{}, err
		}
		root.share, root.dataset = sh.Name, datasetAt(datasets, sh.Path)
		out = append(out, root)

		var dirs []dirEntry
		if err := s.nas.call(ctx, "filesystem.listdir", []any{sh.Path,
			[]any{[]any{"type", "=", "DIRECTORY"}}, map[string]any{"select": []string{"name", "path"}}}, &dirs); err != nil {
			return shareRead{}, fmt.Errorf("list %s: %w", sh.Name, err)
		}
		for _, d := range dirs {
			p, err := s.readACL(ctx, d.Path)
			if errors.Is(err, ErrNoSuchPath) {
				continue // removed between the listing and the read
			}
			if err != nil {
				return shareRead{}, err
			}
			p.share, p.folder, p.dataset = sh.Name, d.Name, datasetAt(datasets, d.Path)
			out = append(out, p)
		}
	}
	return shareRead{places: out, shares: shares, mounts: datasets}, nil
}

// dirEntry is one `filesystem.listdir` row, as selected.
type dirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// aclRead is the part of a `filesystem.getacl` reply this add-on reads of
// every ACL. The owning group is null for a path with none.
type aclRead struct {
	ACLType string `json:"acltype"`
	GID     *int64 `json:"gid"`
}

// nfs4ACL is what an NFS4 ACL is read for besides: its entries. A POSIX1E
// ACL's have another shape (tag, id, perms, default) and are not held to it.
type nfs4ACL struct {
	ACL []aclEntry `json:"acl"`
}

// readACL reads one folder's ACL. A POSIX ACL reads as opening nothing.
//
// ponytail: NFS4 only, which is what TrueNAS gives every SMB dataset by
// default. Evaluate POSIX1E entries here if a share ever carries one.
func (s *server) readACL(ctx context.Context, at string) (aclPlace, error) {
	const method = "filesystem.getacl"
	var raw json.RawMessage
	var got aclRead
	err := s.nas.call(ctx, method, []any{at, false, false}, &raw)
	if err == nil {
		err = s.nas.require(method, raw, &got)
	}
	var entries nfs4ACL
	if err == nil && got.ACLType == "NFS4" {
		err = s.nas.require(method, raw, &entries)
	}
	for _, e := range entries.ACL {
		if err == nil && (e.Tag == "USER" || e.Tag == "GROUP") && e.ID == nil {
			err = fmt.Errorf("a %s entry has no id", e.Tag)
		}
	}
	if err != nil {
		return aclPlace{}, fmt.Errorf("read the permissions of %s: %w", at, err)
	}
	return aclPlace{path: at, ownerGID: got.GID, acl: entries.ACL}, nil
}

type smbShare struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
}

// splitList reads a comma-separated list, dropping blanks.
func splitList(raw string) []string {
	var out []string
	for _, v := range strings.Split(raw, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// shareScope is the configured share list as a set, nil for "every share".
func shareScope(names []string) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// considers says whether Syndra looks at a share at all (TRUENAS_SHARES).
func (s *server) considers(share string) bool {
	return s.shares == nil || s.shares[share]
}

// enabledShares are the SMB shares a member can connect to, longest path
// first so shareAt finds the innermost one. Only shares Syndra considers.
func (s *server) enabledShares(ctx context.Context) ([]smbShare, error) {
	var all []smbShare
	if err := s.nas.call(ctx, "sharing.smb.query",
		[]any{[]any{}, map[string]any{"select": []string{"name", "path", "enabled"}}}, &all); err != nil {
		return nil, fmt.Errorf("read shares: %w", err)
	}
	out := []smbShare{}
	for _, sh := range all {
		sh.Path = strings.TrimRight(sh.Path, "/")
		if sh.Enabled && strings.HasPrefix(sh.Path, "/mnt/") && s.considers(sh.Name) {
			out = append(out, sh)
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i].Path) > len(out[j].Path) })
	return out, nil
}

// shareAt is the share a path is reached through, and the path inside it.
func shareAt(shares []smbShare, at string) (share smbShare, inside string, ok bool) {
	for _, sh := range shares {
		if at == sh.Path {
			return sh, "", true
		}
		if strings.HasPrefix(at, sh.Path+"/") {
			return sh, strings.TrimPrefix(at, sh.Path+"/"), true
		}
	}
	return smbShare{}, "", false
}

// datasetMap is one read of the datasets: where each is mounted, and which
// are locked.
type datasetMap struct {
	// at is each dataset by its mountpoint.
	at map[string]string
	// locked is each dataset that is encrypted with its key not loaded: its
	// files cannot be read, so neither can what it holds, and it is never
	// counted as nothing.
	locked map[string]bool
}

// datasetRow is one `pool.dataset.query` row, as selected.
type datasetRow struct {
	Name string `json:"name"`
	// null for an unmounted dataset, a locked one likely (UNVERIFIED).
	Mountpoint *string `json:"mountpoint"`
	// Optional: UNVERIFIED, not in the recording yet (record-truenas.py now
	// asks for it); TrueNAS's pool.dataset.query documents it on every
	// dataset, true for an encrypted one whose key is not loaded.
	Locked bool `json:"locked" nas:"optional"`
}

// datasetMounts reads where each dataset is mounted, and which are locked.
//
// A locked dataset may answer no mountpoint (UNVERIFIED on the real NAS, as
// is `locked` itself: neither is in the recording yet). One with none is
// placed where its name puts it, inside its nearest mounted parent, which is
// where ZFS mounts a child whose mountpoint is inherited: so a locked folder
// under a share or a home is found by its name, and never read as the
// dataset around it. An unmounted dataset that is not locked holds nothing
// at its folder (what is saved there is its parent's), and is left out.
//
// UNVERIFIED: a locked dataset whose mountpoint property was set by hand
// (not inherited) is still placed by its name, so it is looked for where its
// name puts it, not where it would mount; if the real NAS answers its own
// mountpoint even while locked, that answer is used instead (tasks 6.10m).
func (s *server) datasetMounts(ctx context.Context) (datasetMap, error) {
	var rows []datasetRow
	if err := s.nas.call(ctx, "pool.dataset.query", []any{[]any{}, map[string]any{"select": []string{"name", "mountpoint", "locked"}}}, &rows); err != nil {
		return datasetMap{}, fmt.Errorf("read datasets: %w", err)
	}
	out := datasetMap{at: make(map[string]string, len(rows)), locked: map[string]bool{}}
	byName := map[string]string{}
	var placed []string
	for _, r := range rows {
		if r.Locked {
			out.locked[r.Name] = true
		}
		if mp := strings.TrimRight(orZero(r.Mountpoint), "/"); strings.HasPrefix(mp, "/") {
			out.at[mp], byName[r.Name] = r.Name, mp
		} else if r.Locked {
			placed = append(placed, r.Name)
		}
	}
	sort.Strings(placed) // a parent before its children, so a locked child of a locked parent is placed too
	for _, name := range placed {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if mp, ok := byName[parent]; ok {
				at := mp + strings.TrimPrefix(name, parent)
				if _, taken := out.at[at]; !taken {
					out.at[at], byName[name] = name, at
				}
				break
			}
		}
	}
	return out, nil
}

// datasetAt is the innermost dataset holding a path.
func datasetAt(m datasetMap, at string) string {
	for p := at; p != "/" && p != "."; p = path.Dir(p) {
		if name, ok := m.at[p]; ok {
			return name
		}
	}
	return ""
}

// spaceUnder is what each uid holds at or below a share's path: the sum over
// the dataset mounted there and each one mounted inside it at any depth,
// whose user quota tables never overlap (a dataset's userused leaves out its
// children). It is the one count of a share, live (memberCount: a member's meters and
// places) and collected (collectUsage), so they never disagree.
type spaceUnder struct {
	// Own is whether a dataset is mounted at the path itself. A share that is
	// a plain folder holds its files in a dataset it shares with what lies
	// beside it, whose table cannot say which bytes are the folder's: nothing
	// of it is counted, never the parent whole.
	Own bool
	// Top is the table of the dataset mounted at the path, nil when it could
	// not be read: the share's limits, and without it the share is not read.
	Top map[int64]PlaceUsage
	// ByUID is each uid's bytes over every dataset that was read, a uid with
	// a row in any of them present even at 0.
	ByUID map[int64]int64
	// Unread is the folders, inside the path, of the nested datasets whose
	// table could not be read: left out of ByUID, never counted as nothing,
	// and the count is partial.
	Unread []string
	// LockedIn is the folders, inside the path, of the nested datasets that
	// are locked: left out of ByUID and never read. Never said in a gap (a
	// folder is often named for its account): only counted.
	// A gap of its own, not a partial read (owner, 21 Nov 2026: a locked
	// dataset affects only itself), so everyone's other bytes still count.
	LockedIn []string
	// Locked is whether the dataset at the path itself is locked: nothing of
	// it was read.
	Locked bool
}

// usageUnder counts a path through table, which reads one dataset's user
// quota table (nil when it cannot be read). A locked dataset is never read:
// what TrueNAS answers for one is not a count of its files.
func usageUnder(m datasetMap, at string, table func(string) map[int64]PlaceUsage) spaceUnder {
	top, own := m.at[at]
	if !own {
		return spaceUnder{}
	}
	if m.locked[top] {
		return spaceUnder{Own: true, Locked: true}
	}
	out := spaceUnder{Own: true, Top: table(top)}
	if out.Top == nil {
		return out
	}
	out.ByUID = map[int64]int64{}
	add := func(t map[int64]PlaceUsage) {
		for uid, u := range t {
			out.ByUID[uid] += u.UsedBytes
		}
	}
	add(out.Top)
	for mp, name := range m.at {
		if !strings.HasPrefix(mp, at+"/") { // the folder boundary: /mnt/tank/share2 is not in /mnt/tank/share
			continue
		}
		folder := strings.TrimPrefix(mp, at+"/")
		if m.locked[name] {
			out.LockedIn = append(out.LockedIn, folder)
			continue
		}
		if t := table(name); t != nil {
			add(t)
		} else {
			out.Unread = append(out.Unread, folder)
		}
	}
	sort.Strings(out.Unread)
	sort.Strings(out.LockedIn)
	return out
}

// gidsOf maps group ids, as user.query lists them, to gids, which is what an
// ACL names.
func gidsOf(groups []nasGroup) map[string]int64 {
	byID := make(map[string]int64, len(groups))
	for _, g := range groups {
		byID[g.ID.String()] = g.GID
	}
	return byID
}

// ReachResponse is what each of the makerspace's groups opens.
type ReachResponse struct {
	// Observed is when the folder permissions were read (contract 1's
	// read_at), and whether this is that read or a copy of it.
	Observed
	// Groups is every group of the makerspace's own, with what holding it opens
	// beyond what every account opens. An empty list is "opens nothing yet".
	Groups map[string][]Place `json:"groups"`
	// Everyone is what every account opens whatever its groups, through
	// everyone@. builtin_users is not everyone: Syndra never adds its accounts
	// to it, and only accounts made by hand on TrueNAS are in it.
	Everyone []Place `json:"everyone"`
}

// handleReach answers what each group opens, for the mappings page.
func (s *server) handleReach(w http.ResponseWriter, r *http.Request, _ []byte) {
	read, obs, err := s.reach(r.Context(), wantsFresh(r))
	if writeCooldown(w, err) {
		return
	}
	if err != nil {
		writeNotRead(w, err)
		return
	}
	nobody := principals{} // an account in no group: what everyone@ alone opens
	out := ReachResponse{Observed: obs, Groups: map[string][]Place{}, Everyone: placesFor(read.places, nobody, nil)}
	for _, g := range read.groups {
		if !g.Builtin {
			out.Groups[g.Name] = placesFor(read.places, principals{g.GID: true}, nobody)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// memberPlaces is everywhere one account can connect: what its own groups
// open, then its home folder first. Usage is filled in for the places it can
// change, by count (nil when it could not be made: no usage at all). The
// folder permissions come through the fresher like /reach (fresh asks for a
// read of the NAS now), and the places are as fresh as that read says.
func (s *server) memberPlaces(ctx context.Context, fresh bool, groupIDs []apiID, home string, count *memberCount) ([]Place, Observed, error) {
	read, seen, err := s.reach(ctx, fresh)
	if err != nil {
		return nil, Observed{}, err
	}
	byID := gidsOf(read.groups)
	who := principals{}
	for _, id := range groupIDs {
		if gid, ok := byID[id.String()]; ok {
			who[gid] = true
		}
	}
	places := placesFor(read.places, who, nil)
	if sh, inside, ok := shareAt(read.shares, home); ok && inside != "" {
		dataset, _, _, _ := homeAt(read.shares, read.mounts, home)
		places = append(places, Place{Share: sh.Name, Folder: inside, Path: home,
			Access: accessChange, Dataset: dataset, Home: true})
		sortPlaces(places)
	}
	for i, p := range places {
		if p.Access == accessChange && count != nil {
			places[i].Usage, places[i].NotCounted = count.place(p)
		}
	}
	return places, seen, nil
}

// quotaRow is one `pool.dataset.get_quota` row: a uid's limit and use, for
// the home folder's limit and the places' usage alike.
type quotaRow struct {
	ID int64 `json:"id"`
	// Optional, both: quota_cb sets only the key of the ZFS userspace entry it
	// was called for (middleware plugins/pool_/dataset_quota.py,
	// `entry = {..., value_key: quota.value}`, TS-25.10.7 line 48), so a uid
	// with a quota and no bytes has no used_bytes, and one with files and no
	// quota has no quota. Absent is ZFS's 0: nothing saved, no limit.
	UsedBytes int64 `json:"used_bytes" nas:"optional"`
	Quota     int64 `json:"quota" nas:"optional"`
}

// userQuotas reads one dataset's user quota table by uid, nil when it can't be
// read.
func (s *server) userQuotas(ctx context.Context, dataset string) map[int64]PlaceUsage {
	var rows []quotaRow
	if err := s.nas.call(ctx, "pool.dataset.get_quota", []any{dataset, "USER"}, &rows); err != nil {
		return nil
	}
	out := make(map[int64]PlaceUsage, len(rows))
	for _, r := range rows {
		out[r.ID] = PlaceUsage{UsedBytes: r.UsedBytes, QuotaBytes: r.Quota}
	}
	return out
}
