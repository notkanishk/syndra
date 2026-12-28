package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"syndra/addons/truenas/compat"
)

// A function seen misbehaving in use, held (design-version-check §12): the
// records (store.go Hold), what they stop, and Try again. The verdict is the
// version check's (compat.Check takes the functions' own records): there is
// no second mechanism.

// startHolds hands the version check the stored records and settles them on
// every connect from here on: at startup, before the first probe.
func (s *server) startHolds() error {
	s.nas.onVersion = s.forgetOtherVersions
	return s.reobserve()
}

// reobserve re-runs the version check with the functions' own records as they
// stand. Called inside the mutate that changes a record, so no health answer
// between the two shows the old verdict (§12.2).
func (s *server) reobserve() error {
	holds, err := s.store.Holds()
	if err != nil {
		return err
	}
	var observed []compat.Observed
	for _, h := range holds {
		if !h.Narrowed {
			observed = append(observed, compat.Observed{Method: h.Function,
				Detail: productName + " accepted a change twice and didn't make it: " + h.Diff + "."})
		}
	}
	s.nas.observe(observed)
	return nil
}

// forgetOtherVersions deletes the records seen on another TrueNAS version: a
// new version is new evidence either way (§12.4).
func (s *server) forgetOtherVersions(version string) {
	holds, err := s.store.Holds()
	if err != nil {
		log.Printf("[STORE] could not read the stopped functions on connect: %v", err)
		return
	}
	for _, h := range holds {
		if h.Version == version {
			continue
		}
		if err := s.mutate(caller{operation: "connect", subject: h.Subject}, "store.unhold", func() error {
			return s.store.DeleteHold(h)
		}); err != nil {
			log.Printf("[STORE] could not forget %s's record from %s: %v", h.Function, h.Version, err)
		}
	}
	if err := s.reobserve(); err != nil {
		log.Printf("[STORE] could not read the stopped functions on connect: %v", err)
	}
}

// naming is the record of function that names subject: at most one (§12.3).
func naming(holds []Hold, function, subject string) (Hold, bool) {
	i := slices.IndexFunc(holds, func(h Hold) bool { return h.Function == function && h.Subject == subject })
	if i < 0 {
		return Hold{}, false
	}
	return holds[i], true
}

// stopping is the record that stops a write through function for subject:
// that account's own, else the function's.
func stopping(holds []Hold, function, subject string) (Hold, bool) {
	if h, ok := naming(holds, function, subject); ok && h.Narrowed {
		return h, true
	}
	i := slices.IndexFunc(holds, func(h Hold) bool { return h.Function == function && !h.Narrowed })
	if i < 0 {
		return Hold{}, false
	}
	return holds[i], true
}

// admits is whether h's armed trial lets c's write through: an apply, and the
// apply Try again named by its call_id. Both, so no other operation that ever
// carried the same id could pass (§12.4).
func admits(h Hold, c caller) bool {
	return h.Trial != nil && c.operation == "apply" && c.callID == h.Trial.CallID
}

// trialAdmits is admits for the record that stops function for c's subject.
func (s *server) trialAdmits(c caller, function string) bool {
	holds, err := s.store.Holds()
	if err != nil {
		return false
	}
	h, ok := stopping(holds, function, c.subject)
	return ok && admits(h, c)
}

// trialKey carries, on a write's ctx, the function Try again admitted it
// through (admit), for NAS.ready.
type trialKey struct{}

func admitted(ctx context.Context, method string) bool {
	m, _ := ctx.Value(trialKey{}).(string)
	return m == method
}

// admit is the hold on one NAS write, inside its mutate, before it is sent: a
// write through a function a record stops goes out only as the armed trial.
// Anything else is not sent, and the log says so (not_sent).
func (s *server) admit(ctx context.Context, c caller, method string) (context.Context, error) {
	holds, err := s.store.Holds()
	if err != nil {
		return ctx, fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	h, ok := stopping(holds, method, c.subject)
	switch {
	case !ok:
		return ctx, nil
	case admits(h, c):
		return context.WithValue(ctx, trialKey{}, method), nil
	}
	return ctx, &versionHeld{version: s.nas.Version(), functions: []string{method}, verdict: compat.Changed, stopped: true}
}

// stopped is a plan or apply for subject that a record naming it stops:
// blocked, in the words the second mismatch answered (heldOutcome), unless the
// record is armed for it (§12.4).
func (s *server) stopped(subject string, armed func(Hold) bool, account *Subject) (ApplyOutcome, bool, error) {
	holds, err := s.store.Holds()
	if err != nil {
		return ApplyOutcome{}, false, err
	}
	for _, h := range holds {
		if h.Subject == subject && !armed(h) {
			return heldOutcome(subject, h.Function, h.Diff, h.Narrowed, account), true, nil
		}
	}
	return ApplyOutcome{}, false, nil
}

// settle is what an apply's closed-field read-back does to the records
// (§12.1, §12.4): write is the first write's function, want its closed
// fields, sure what confirm found. A second mismatch stores a record (after a
// create, narrowed to the account), or rewrites the armed trial's; a trial
// that took deletes its record, or narrows a function's record to its own
// account. Every change re-runs the verdict in the same mutate.
func (s *server) settle(who caller, write string, want map[string]any, sure confirmed) {
	holds, err := s.store.Holds()
	if err != nil {
		logStoreFailure("stopped functions", who.subject, err)
		return
	}
	trial := slices.IndexFunc(holds, func(h Hold) bool { return h.Trial != nil && h.Trial.CallID == who.callID })
	seen := s.store.now().UTC().Truncate(time.Second)
	var put, del *Hold
	switch {
	case sure.account == nil:
		return
	case sure.left != "" && trial >= 0:
		h := holds[trial]
		h.Subject, h.Diff, h.CallID, h.SeenAt, h.Trial = who.subject, sure.left, who.callID, seen, nil
		put = &h
	case sure.left != "":
		put = &Hold{Function: "user.update", Subject: who.subject, Narrowed: write == "user.create",
			Version: s.nas.Version(), Diff: sure.left, CallID: who.callID, SeenAt: seen}
	case trial < 0 || len(want) == 0:
		return
	default:
		// It took. Tested only when the write that took went through the
		// record's function: the second try is always user.update.
		h := holds[trial]
		if sure.second {
			write = "user.update"
		}
		switch {
		case write != h.Function:
			return
		case h.Subject == who.subject:
			del = &h
		case !h.Narrowed:
			h.Narrowed, h.Trial = true, nil
			put = &h
		default:
			return
		}
	}
	name := "store.hold"
	if del != nil {
		name = "store.unhold"
	}
	if err := s.mutate(who, name, func() error {
		if del != nil {
			if err := s.store.DeleteHold(*del); err != nil {
				return err
			}
		} else if err := s.store.PutHold(*put); err != nil {
			return err
		}
		return s.reobserve()
	}); err != nil {
		logStoreFailure("stopped function", who.subject, err)
	}
}

// spendTrials disarms every trial spent matches. Arming and spending change
// no verdict, so the check is not re-run.
func (s *server) spendTrials(who caller, spent func(Trial) bool) {
	holds, err := s.store.Holds()
	if err != nil {
		logStoreFailure("stopped functions", who.subject, err)
		return
	}
	for _, h := range holds {
		if h.Trial == nil || !spent(*h.Trial) {
			continue
		}
		h.Trial = nil
		if err := s.mutate(who, "store.hold", func() error { return s.store.PutHold(h) }); err != nil {
			logStoreFailure("stopped function", who.subject, err)
		}
	}
}

// retryRefused is function.retry's refusal when no record stands to arm.
const retryRefused = "The add-on has nothing stopped for this account, so there was nothing to try."

// retryFunction arms Try again (§12.4): the record keyed by the function and
// the subject, else the function's own, takes trial {call_id: trial_call_id,
// subject}. Local: nothing is sent to the target.
func (s *server) retryFunction(req OperationRequest) (OperationResult, int, error) {
	function, _ := req.Params["function"].(string)
	callID, _ := req.Params["trial_call_id"].(string)
	if strings.TrimSpace(function) == "" || strings.TrimSpace(callID) == "" {
		return OperationResult{}, http.StatusBadRequest, errors.New("function.retry needs a function and a trial_call_id")
	}
	holds, err := s.store.Holds()
	if err != nil {
		return OperationResult{}, http.StatusInternalServerError, err
	}
	h, ok := stopping(holds, function, req.Subject)
	// A function whose shape changed is never tried: the add-on does not know
	// the new shape.
	if v := s.nas.verdict(function); !ok || (v.State != compat.Unchanged && v.State != compat.Unread && !v.Observed) {
		return OperationResult{}, http.StatusConflict, errors.New(retryRefused)
	}
	h.Trial = &Trial{CallID: callID, Subject: req.Subject}
	if err := s.mutate(opCaller("function.retry", req), "store.hold", func() error { return s.store.PutHold(h) }); err != nil {
		return OperationResult{}, http.StatusInternalServerError, err
	}
	return OperationResult{Operation: "function.retry", Subject: req.Subject, Outcome: "succeeded",
		Detail: "The add-on lets that one waiting change through to see if it works now."}, http.StatusOK, nil
}

// observedRecords is health's observed for function: every record of it, or
// nil when there is none (never empty).
func observedRecords(holds []Hold, function string) []ObservedRecord {
	var out []ObservedRecord
	for _, h := range holds {
		if h.Function == function {
			out = append(out, ObservedRecord{Subject: h.Subject, Detail: h.Function + ": " + h.Diff,
				Narrowed: h.Narrowed, SeenAt: h.SeenAt.UTC()})
		}
	}
	return out
}

// stoppedNote is version_check.note's part for the records (§12.2): the
// functions' own, else the accounts'. "" when there is none.
func stoppedNote(holds []Hold) string {
	own, accounts := 0, 0
	for _, h := range holds {
		if h.Narrowed {
			accounts++
		} else {
			own++
		}
	}
	tail := " after " + productName + " accepted a change twice and didn't make it. Check the account in " + productName +
		", then press Try again on the system's page."
	switch {
	case own > 0:
		return "Syndra's add-on stopped " + plural(own, "function") + tail
	case accounts > 0:
		return "Syndra's add-on stopped a change for " + plural(accounts, "account") + strings.Replace(tail, "accepted a change", "accepted it", 1)
	}
	return ""
}

func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return strconv.Itoa(n) + " " + noun
}
