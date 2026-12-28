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
// records (store.go Hold), what they stop, and Try again. The report is the
// version check's: compat.Check marks Stopped the functions their own records
// stop, and leaves each verdict the schema's (§12.2).

// startHolds hands the version check the stored records and settles them on
// every connect from here on: at startup, before the first probe.
func (s *server) startHolds() error {
	s.nas.onVersion = s.forgetOtherVersions
	holds, err := s.store.Holds()
	if err != nil {
		return err
	}
	s.nas.observe(holds)
	return nil
}

// changeHolds is every change to the records: change, which must only read
// what it is given, decides it from the records as they stand. Nothing to
// change, nothing is written or logged. Else it is made in one store
// transaction (Store.UpdateHolds), inside a mutate, and the verdict re-run
// with the records it leaves, under holdsMu, so health takes the changes in
// the order they were committed and never shows the records and the verdict
// out of step (§12.2). change may run twice, on the first read and in the
// transaction; the last run is what was stored. When the two disagree (the
// records moved between them) the mutate may log a store.holds that changed
// nothing: rare, and harmless.
func (s *server) changeHolds(who caller, change func([]Hold) (put, del []Hold)) error {
	holds, err := s.store.Holds()
	if err != nil {
		return err
	}
	if put, del := change(holds); len(put)+len(del) == 0 {
		return nil
	}
	return s.mutate(who, "store.holds", func() error {
		s.holdsMu.Lock()
		defer s.holdsMu.Unlock()
		holds, err := s.store.UpdateHolds(change)
		if err != nil {
			return err
		}
		s.nas.observe(holds)
		return nil
	})
}

// forgetOtherVersions deletes the records seen on another TrueNAS version: a
// new version is new evidence either way (§12.4).
func (s *server) forgetOtherVersions(version string) {
	if err := s.changeHolds(caller{operation: "connect"}, func(holds []Hold) (_, del []Hold) {
		for _, h := range holds {
			if h.Version != version {
				del = append(del, h)
			}
		}
		return nil, del
	}); err != nil {
		log.Printf("[STORE] could not forget the stopped functions from other versions on connect: %v", err)
	}
}

// recordFor is the record that stops a write through function for subject:
// that account's own, else the function's. A subject has at most one record
// per function (§12.3).
func recordFor(holds []Hold, function, subject string) (Hold, bool) {
	own, fn := -1, -1
	for i, h := range holds {
		switch {
		case h.Function != function:
		case h.Narrowed && h.Subject == subject:
			own = i
		case !h.Narrowed:
			fn = i
		}
	}
	switch {
	case own >= 0:
		return holds[own], true
	case fn >= 0:
		return holds[fn], true
	}
	return Hold{}, false
}

// replacing stores h and deletes every other record of its function for its
// subject: a subject has at most one record per function (§12.3).
func replacing(holds []Hold, h Hold) (put, del []Hold) {
	for _, o := range holds {
		if o.Function == h.Function && o.Subject == h.Subject && string(o.key()) != string(h.key()) {
			del = append(del, o)
		}
	}
	return []Hold{h}, del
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
	h, ok := recordFor(holds, function, c.subject)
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
// Anything else is not sent, and the log says so (not_sent). Records that
// cannot be read stop it too, answered as the store's failure.
func (s *server) admit(ctx context.Context, c caller, method string) (context.Context, error) {
	holds, err := s.store.Holds()
	if err != nil {
		return ctx, fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	h, ok := recordFor(holds, method, c.subject)
	switch {
	case !ok:
		return ctx, nil
	case admits(h, c):
		return context.WithValue(ctx, trialKey{}, method), nil
	}
	v := s.nas.verdict(method) // the schema's own verdict, for details.verdict
	v.Stopped = true
	held := &versionHeld{version: s.nas.Version(), verdict: compat.Unchanged}
	held.add(method, v)
	return ctx, held
}

// heldSubject is a plan or apply for subject that a record naming it stops:
// blocked, in the words the second mismatch answered (heldOutcome), unless the
// record is armed for it (§12.4).
func (s *server) heldSubject(subject string, armed func(Hold) bool, account *Subject) (ApplyOutcome, bool, error) {
	holds, err := s.store.Holds()
	if err != nil {
		return ApplyOutcome{}, false, err
	}
	for _, h := range holds {
		if h.Subject == subject && !armed(h) {
			return heldOutcome(subject, h, account), true, nil
		}
	}
	return ApplyOutcome{}, false, nil
}

// settled is what an apply's closed-field read-back does to the records
// (§12.1, §12.4): write is the first write's function, want its closed
// fields, sure what confirm found, seen when. A second mismatch stores a
// record (after a create, narrowed to the account), or rewrites the armed
// trial's; a trial that took deletes its record, or narrows a function's
// record to its own account. held is the record the mismatch stored.
func settled(holds []Hold, who caller, version, write string, want map[string]any, sure confirmed, seen time.Time) (put, del []Hold, held *Hold) {
	trial := slices.IndexFunc(holds, func(h Hold) bool { return h.Trial != nil && h.Trial.CallID == who.callID })
	switch {
	case sure.account == nil:
		return nil, nil, nil
	case sure.left != "" && trial >= 0:
		h := holds[trial]
		// seen_at strictly later than the record's own, so a Try again
		// that named the old one finds it moved (§12.5).
		if !seen.After(h.SeenAt) {
			seen = h.SeenAt.Add(time.Nanosecond)
		}
		h.Subject, h.Diff, h.CallID, h.SeenAt, h.Trial = who.subject, sure.left, who.callID, seen, nil
		put, del = replacing(holds, h)
		return put, del, &h
	case sure.left != "":
		h := Hold{Function: "user.update", Subject: who.subject, Narrowed: write == "user.create",
			Version: version, Diff: sure.left, CallID: who.callID, SeenAt: seen}
		put, del = replacing(holds, h)
		return put, del, &h
	case trial < 0 || len(want) == 0:
		return nil, nil, nil
	}
	// It took. Tested only when the write that took went through the
	// record's function: the second try is always user.update.
	h := holds[trial]
	if sure.second {
		write = "user.update"
	}
	switch {
	case write != h.Function:
		return nil, nil, nil
	case h.Subject == who.subject:
		return nil, []Hold{h}, nil
	case !h.Narrowed:
		h.Narrowed, h.Trial = true, nil
		put, del = replacing(holds, h)
		return put, del, nil
	}
	return nil, nil, nil
}

// settle makes settled's change and answers the record a second mismatch
// made, nil when it made none. When the records cannot be changed:
//   - after a second mismatch, the apply fails (500), never blocked on a record
//     that is not there: the store's own failure (errStoreUnreadable, then
//     STORE_UNREADABLE; errNotLogged, then APPLY_FAILED), or errHoldNotStored,
//     so the store's text never reaches the reply. The mismatch is logged.
//   - else (a trial that took), the apply answers what TrueNAS did and the
//     record stays: the function stays stopped, failing closed.
func (s *server) settle(who caller, write string, want map[string]any, sure confirmed) (*Hold, error) {
	var held *Hold
	seen, version := s.store.now().UTC(), s.nas.Version()
	err := s.changeHolds(who, func(holds []Hold) (put, del []Hold) {
		put, del, held = settled(holds, who, version, write, want, sure, seen)
		return put, del
	})
	switch {
	case err == nil:
		return held, nil
	case sure.left == "":
		logStoreFailure("stopped function", who.subject, err)
		return nil, nil
	}
	log.Printf("[STORE] %s accepted a change for %s twice and didn't make it (%s); its record could not be stored: %v",
		productName, who.subject, sure.left, err)
	if errors.Is(err, errStoreUnreadable) || errors.Is(err, errNotLogged) {
		return nil, err
	}
	return nil, errHoldNotStored
}

// errHoldNotStored is a second mismatch whose record could not be stored: an
// APPLY_FAILED a person looks at, since the change went out and did not take.
var errHoldNotStored = errors.New(productName + " accepted this change twice and didn't make it, and the add-on could not record that, " +
	"so it has not stopped the function. Read the add-on's log, then check the account in " + productName + ".")

// spendTrials disarms every trial spent matches. Arming and spending change
// no verdict.
func (s *server) spendTrials(who caller, spent func(Trial) bool) {
	if err := s.changeHolds(who, func(holds []Hold) (put, _ []Hold) {
		for _, h := range holds {
			if h.Trial != nil && spent(*h.Trial) {
				h.Trial = nil
				put = append(put, h)
			}
		}
		return put, nil
	}); err != nil {
		logStoreFailure("stopped function", who.subject, err)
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
	// A function whose shape changed is never tried: the add-on does not know
	// the new shape.
	if v := s.nas.verdictOf(function); v == compat.Changed || v == compat.Missing {
		return OperationResult{}, http.StatusConflict, errors.New(retryRefused)
	}
	armed := false
	if err := s.changeHolds(opCaller("function.retry", req), func(holds []Hold) (put, _ []Hold) {
		h, ok := recordFor(holds, function, req.Subject)
		if armed = ok; ok {
			h.Trial = &Trial{CallID: callID, Subject: req.Subject}
			put = []Hold{h}
		}
		return put, nil
	}); err != nil {
		return OperationResult{}, http.StatusInternalServerError, err
	}
	if !armed {
		return OperationResult{}, http.StatusConflict, errors.New(retryRefused)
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
