package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"syndra/addons/truenas/compat"
)

// The version check's hold on an apply (design-version-check §14): an apply
// is judged on the functions THIS apply will call, decided at each attempt
// from the account as it was just read, never on every function any apply
// could call. One needing a function that is not unchanged sends nothing and
// names the ones it needs; every other apply is sent.

// reachReads are the reads behind where home folders may go and their limits
// (homePlaces, homeLimits: reach, enabledShares, userQuotas).
var reachReads = []string{"group.query", "sharing.smb.query", "pool.dataset.query", "filesystem.getacl", "filesystem.listdir"}

// applyFunctions is every TrueNAS function an apply may call, its reads and
// read-back included, from what it will do: the same decisions that drive its
// writes (decide, and decideHome taking the folder as free, which is the plan's
// reading), and the create path when there is no account. Wider than a run may
// need where only a read would tell (whether the folder is free, whether a
// limit differs), never narrower: ungated refuses any other call.
func (s *server) applyFunctions(ctx context.Context, current *Subject, desired desiredState) []string {
	fns := []string{"user.query", "group.query"} // locate, the group ids, the read-back
	name, at := "", ""
	if current != nil {
		name, at = current.Username, current.Home
	}
	home, _ := s.decideHome(ctx, desired, name, at, -1, false) // not live: reads nothing, never fails
	if home.path != "" {
		fns = append(fns, "filesystem.stat") // is the folder free
	}
	switch {
	case current == nil && !noAccountToSwitchOff(current, desired):
		fns = append(fns, "group.create", "group.delete", "user.create") // createAndConverge, undoGroup
	case current != nil && decide(current, desired, home).writes():
		fns = append(fns, "user.update")
	}
	if desired.managed[FieldHomeQuota] {
		fns = append(fns, reachReads...)
		fns = append(fns, "pool.dataset.get_quota") // quotaOwed, observedFields
		if desired.homeQuota != 0 || desired.homeUnlimited {
			fns = append(fns, "pool.dataset.set_quota")
		}
	}
	slices.Sort(fns)
	return slices.Compact(fns)
}

// gate checks every function this apply will call against the version check,
// before its first write. Any not unchanged: held, nothing sent. Else ctx
// carries the functions judged, and NAS.call and sendWrite refuse any other
// (ungated), so no apply calls a function the check did not judge.
func (s *server) gate(ctx context.Context, current *Subject, desired desiredState) (context.Context, *versionHeld) {
	version := s.nas.Version()
	if version == "" {
		return ctx, &versionHeld{}
	}
	fns := s.applyFunctions(ctx, current, desired)
	held := &versionHeld{version: version, verdict: compat.Missing}
	for _, f := range fns {
		switch s.nas.verdictOf(f) {
		case compat.Unchanged:
		case compat.Missing:
			held.functions = append(held.functions, f)
		default:
			held.functions, held.verdict = append(held.functions, f), compat.Changed
		}
	}
	if len(held.functions) > 0 {
		return ctx, held
	}
	judged := make(map[string]bool, len(fns))
	for _, f := range fns {
		judged[f] = true
	}
	return context.WithValue(ctx, gatedKey{}, judged), nil
}

// versionHeld is an apply the version check holds: TARGET_VERSION_UNSUPPORTED,
// details naming the functions it needs that are not unchanged (none while
// the version is not read), and their verdict: missing when every one is.
type versionHeld struct {
	version   string
	functions []string
	verdict   compat.State
}

func (h *versionHeld) Error() string {
	if h.version == "" {
		return "the target version has not been read yet"
	}
	return "TrueNAS " + strings.TrimPrefix(h.version, "TrueNAS-") + " changed " + strings.Join(h.functions, ", ") +
		", which this change needs, so nothing was sent. Update the add-on."
}

// details is the refusal's details member, or nil when it names no function.
func (h *versionHeld) details() map[string]any {
	if len(h.functions) == 0 {
		return nil
	}
	return map[string]any{"details": map[string]any{"functions": h.functions, "verdict": h.verdict}}
}

// gatedKey holds the functions an apply's gate judged.
type gatedKey struct{}

// ungated refuses, unsent, a call to a function the check judges (deps) that
// an apply's gate did not: a hole in applyFunctions fails closed instead of
// reaching a function nobody checked. The check's own reads (a reconnect's
// probe) are never judged, as call has them.
//
// A variable only so the tests can see every refusal (TestMain).
var ungated = func(ctx context.Context, method string) error {
	if _, checked := deps[method]; !checked {
		return nil
	}
	if judged, ok := ctx.Value(gatedKey{}).(map[string]bool); ok && !judged[method] {
		return fmt.Errorf("%s was not checked before this apply (applyFunctions)", method)
	}
	return nil
}
