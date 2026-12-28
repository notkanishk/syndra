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

// reachReads are the reads behind where home folders may go (homePlaces:
// reach).
var reachReads = []string{"group.query", "sharing.smb.query", "pool.dataset.query", "filesystem.getacl", "filesystem.listdir"}

// homeLimitReads are the reads behind a home folder's limit (homeLimits and
// quotaOwed: the shares and datasets, for where the home is, homeAt, and the
// quota table): optional in an apply's observed, which leaves the limit out,
// unknown, when they are not read.
var homeLimitReads = []string{"sharing.smb.query", "pool.dataset.query", "pool.dataset.get_quota"}

// limitFunctions are what setting a home folder's limit calls (convergeQuota):
// the limit as held, read as homeLimits reads it, and the write.
var limitFunctions = append(slices.Clone(homeLimitReads), "pool.dataset.set_quota")

// applyFunctions is every TrueNAS function an apply may call, its reads and
// read-back included, from what it will do: the same decisions that drive its
// writes (decide, and decideHome taking the folder as free, which is the plan's
// reading), and the create path when there is no account. Wider than a run may
// need where only a read would tell (whether the folder is free, whether a
// limit differs), never narrower: unjudged refuses any other call.
//
// needs are its writes and the reads that decide them: any not unchanged holds
// the apply. optional are reads whose result already has an "unknown" for when
// they are not read (observedFields): one not unchanged is skipped, never holds
// (owner, Q14: a revocation still lands when only another function changed).
func (s *server) applyFunctions(ctx context.Context, current *Subject, desired desiredState) (needs, optional []string) {
	needs = []string{"user.query", "group.query"} // locate, the group ids, the read-back
	name, at := "", ""
	if current != nil {
		name, at = current.Username, current.Home
	}
	home, _ := s.decideHome(ctx, desired, name, at, -1, false) // not live: reads nothing, never fails
	if home.path != "" {
		needs = append(needs, "filesystem.stat") // is the folder free
	}
	switch {
	case current == nil && !noAccountToSwitchOff(current, desired):
		// createAndConverge, undoGroup, and confirm's second try
		needs = append(needs, "group.create", "group.delete", "user.create", "user.update")
	case current != nil && decide(current, desired, home).writes():
		needs = append(needs, "user.update")
	}
	if desired.managed[FieldHomeQuota] {
		optional = slices.Clone(homeLimitReads)              // observedFields
		if desired.homeQuota != 0 || desired.homeUnlimited { // quotaOwed reads only then
			if desired.offWish() != nil {
				// A lock is never held by its limit (owner, Q14: revocations
				// land): skipped when not unchanged (convergeQuota), unknown.
				optional = append(optional, limitFunctions...)
			} else {
				needs = append(needs, limitFunctions...)
			}
		}
	}
	slices.Sort(needs)
	return slices.Compact(needs), optional
}

// gate checks every function this apply will call against the version check,
// before its first write, from one snapshot of the check (NAS.snapshot): the
// report and the records it was run with, never a store read of its own
// (admit reads the store before each write). Any it needs not unchanged, or
// stopped by its own record: held (versionHeld), nothing sent; while the
// check has not answered, which only a reconnect since locate's reads can
// leave, the snapshot's own answer (busy, or the session lost). Else ctx
// carries the functions judged, and NAS.call and sendWrite refuse any other
// (unjudged), so no apply calls a function the check did not judge. A stopped
// function whose schema is unchanged is judged for the one apply Try again
// armed (admits).
func (s *server) gate(ctx context.Context, who caller, current *Subject, desired desiredState) (context.Context, error) {
	needs, optional := s.applyFunctions(ctx, current, desired)
	c := s.nas.snapshot()
	if c.unread != nil {
		return ctx, c.unread
	}
	held := &versionHeld{version: c.version, verdict: compat.Unchanged}
	judged := make(map[string]bool, len(needs)+len(optional))
	for _, f := range needs {
		switch v := verdictIn(c.report, f); {
		case v.State == compat.Unchanged && !v.Stopped:
			judged[f] = true
		case v.State == compat.Unchanged:
			if h, ok := recordFor(c.holds, f, who.subject); ok && admits(h, who) {
				judged[f] = true
			} else {
				held.add(f, v)
			}
		default: // changed or missing: held. Unread, never with an answered check, adds nothing and is refused at send (unjudged).
			held.add(f, v)
		}
	}
	if held.any() {
		return ctx, held
	}
	for _, f := range optional {
		if verdictIn(c.report, f).State == compat.Unchanged {
			judged[f] = true
		}
	}
	return context.WithValue(ctx, gatedKey{}, judged), nil
}

// judgedAll is whether ctx's gate judged every one of fns unchanged: true
// outside an apply, where nothing is gated. An optional read asks it first and
// reads as unknown when it is false.
func judgedAll(ctx context.Context, fns ...string) bool {
	judged, gated := ctx.Value(gatedKey{}).(map[string]bool)
	for _, f := range fns {
		if gated && !judged[f] {
			return false
		}
	}
	return true
}

// versionHeld is a call the version check holds, nothing sent:
// TARGET_VERSION_UNSUPPORTED (writeUnsupported). Two reasons, kept apart
// (design-version-check §12.2): functions are those whose schema is not
// unchanged, and verdict theirs (missing when every one is, unchanged when
// there is none); stopped are those their own record stops, which an update
// of the add-on does not mend. An apply's (gate), an operation's
// (unavailable), a write's own (NAS.ready, admit) and the purge's user.delete
// (purgeAccount).
type versionHeld struct {
	version   string
	functions []string
	verdict   compat.State
	stopped   []string
}

// add holds f, as v judged it: by its schema when that is changed or missing,
// as stopped when its record stops it, or both.
func (h *versionHeld) add(f string, v compat.Verdict) {
	if v.Stopped {
		h.stopped = append(h.stopped, f)
	}
	switch v.State {
	case compat.Missing:
		if h.verdict != compat.Changed {
			h.verdict = compat.Missing
		}
	case compat.Changed:
		h.verdict = compat.Changed
	default:
		return
	}
	h.functions = append(h.functions, f)
}

// any is whether h holds anything.
func (h *versionHeld) any() bool { return len(h.functions)+len(h.stopped) > 0 }

// held is every function h holds, once each: details.functions.
func (h *versionHeld) held() []string {
	all := slices.Clone(h.functions)
	for _, f := range h.stopped {
		if !slices.Contains(all, f) {
			all = append(all, f)
		}
	}
	return all
}

// Error is the 503 TARGET_VERSION_UNSUPPORTED detail (words).
func (h *versionHeld) Error() string {
	cause, step := h.words("nothing was sent")
	return cause + " " + step
}

// words is the one sentence of a hold, with what it kept from being sent, and
// its next step: the update's (changed), the stopped one's, or both, in the
// copy guide's order (§9): check the account, update the add-on, then Try
// again (owner, 29 Dec 2026). The 503 (Error), a later call after a write
// (acted) and a home folder limit (limitNotSet) all say it.
func (h *versionHeld) words(what string) (cause, step string) {
	if len(h.stopped) == 0 {
		return h.changed() + ", which this add-on needs, so " + what + ".", "Update the add-on."
	}
	sent := strings.ToUpper(what[:1]) + what[1:] + "."
	check := "Check the account in " + productName
	if len(h.functions) == 0 {
		return "Syndra's add-on stopped " + listed(h.stopped) + " after " + productName +
			" accepted a change twice and didn't make it. " + sent, check + ", then press Try again on the system's page."
	}
	it := listed(h.stopped) // a function the schema did not hold is named
	// add appends to both lists in one order, so the same functions compare equal.
	if slices.Equal(h.stopped, h.functions) {
		it = "it"
		if len(h.stopped) > 1 {
			it = "them"
		}
	}
	return h.changed() + ", and the add-on stopped " + it + " after a change didn't take. " + sent,
		check + ", update the add-on, then press Try again on the system's page."
}

// changed is the schema's hold: "TrueNAS 25.10.7 changed user.create", or
// "does not offer" for a missing one.
func (h *versionHeld) changed() string {
	how := " changed "
	if h.verdict == compat.Missing {
		how = " does not offer "
	}
	return productName + " " + strings.TrimPrefix(h.version, "TrueNAS-") + how + listed(h.functions)
}

// listed is names as an English list: "a", "a and b", "a, b and c".
func listed(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Unwrap says nothing was sent, for a caller that asks no more than that.
func (h *versionHeld) Unwrap() error { return ErrNotSent }

// gatedKey holds the functions an apply's gate judged.
type gatedKey struct{}

// unjudged refuses, unsent, a call to a function the check judges (deps) that
// an apply's gate did not: a hole in applyFunctions fails closed instead of
// reaching a function nobody checked. The check's own reads (a reconnect's
// probe) are never judged, as call has them.
//
// A variable only so the tests can see every refusal (TestMain).
var unjudged = func(ctx context.Context, method string) error {
	if _, checked := deps[method]; !checked {
		return nil
	}
	if judged, ok := ctx.Value(gatedKey{}).(map[string]bool); ok && !judged[method] {
		return fmt.Errorf("%s was not checked before this apply (applyFunctions)", method)
	}
	return nil
}
