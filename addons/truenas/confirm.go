package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// A write TrueNAS accepted and did not make (design-version-check §12.1): its
// read-back shows a closed field holding another value than the one just
// written. One mismatch is answered by sending the closed fields once more; a
// second is the signal that holds the function (held.go).

// closedFields are the fields a write sets to an absolute value that TrueNAS
// keeps as sent, so a read-back can be held to them. home and groups are not:
// TrueNAS normalises and resolves them on write. A password is never read.
var closedFields = []string{"locked", "password_disabled", "smb"}

// closed is w's closed fields: what confirm compares and what it resends, one
// projection for both, so the two cannot disagree on what a closed field is.
func closed(w map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range closedFields {
		if v, ok := w[k]; ok {
			out[k] = v
		}
	}
	return out
}

// differs names each closed field of want that a does not hold, as "asked
// locked: true, read locked: false", or "" when a holds them all.
func differs(want map[string]any, a *Subject) string {
	read := map[string]any{"locked": !a.Enabled, "smb": a.SMBEnabled, "password_disabled": !a.PasswordSet}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(want)) {
		if want[k] != read[k] {
			out = append(out, fmt.Sprintf("asked %s: %v, read %s: %v", k, want[k], k, read[k]))
		}
	}
	return strings.Join(out, "; ")
}

// confirmed is what confirm found: the account as last read (nil when the
// second try or its read-back never came), whether a second try was sent, the
// difference still left after it, and the record that difference made
// (settle), nil when none; err when that record could not be stored.
type confirmed struct {
	account *Subject
	second  bool
	left    string
	held    *Hold
	err     error
}

// confirm holds read, the account as the write's own read-back found it, to
// want, the write's closed fields. On a difference it sends want once more as
// user.update on the account's record, through send under the same call and
// on the same ctx, and reads back once more: no wait, no loop. A user.create
// is never sent twice; its mismatch is answered by this update. The resend's
// own failure is never returned: something already landed, so it is applied
// and unconfirmed, never "nothing was sent". write is the first write's
// function; what was found settles the records (settle).
func (s *server) confirm(ctx context.Context, who caller, write string, want map[string]any, read *Subject) confirmed {
	sure := s.tryAgain(ctx, who, want, read)
	sure.held, sure.err = s.settle(who, write, want, sure)
	return sure
}

func (s *server) tryAgain(ctx context.Context, who caller, want map[string]any, read *Subject) confirmed {
	if differs(want, read) == "" {
		return confirmed{account: read}
	}
	if err := s.send(ctx, who, "user.update", []any{read.ID, want}, nil); err != nil {
		return confirmed{second: true}
	}
	again, err := s.readBack(ctx, read.Username)
	if err != nil {
		return confirmed{second: true}
	}
	return confirmed{account: again, second: true, left: differs(want, again)}
}

// tookSecond is said after what changed when the second try took.
const tookSecond = productName + " didn't make this change the first time. It took on the second try. Nothing for you to do."

// notConfirmed is the outcome when the second try, or its read-back, never
// came: applied, unverified, nothing held.
func notConfirmed(subject, changed, username, accountID string, standing *Standing) ApplyOutcome {
	return ApplyOutcome{
		Subject: subject, Effect: EffectApplied, Unverified: true,
		Detail: strings.TrimSpace(changed + " " + productName + " accepted this change and didn't show it, and Syndra couldn't check it " +
			"a second time, so it isn't confirmed. Syndra's next check reads the account fresh. Nothing for you to do."),
		Consequence: "The change was written to " + username + " and has not been confirmed. The next plan reads it fresh.",
		Username:    username, AccountID: accountID, Standing: standing,
	}
}

// heldOutcome is a subject h stops: blocked, with what was asked and read,
// what the account holds and the next step. account may be nil (not read).
func heldOutcome(subject string, h Hold, account *Subject) ApplyOutcome {
	only := ""
	holding := ""
	out := ApplyOutcome{Subject: subject, Effect: EffectBlocked}
	if account != nil {
		holding = describeHolding(*account) + " "
		out.Username, out.AccountID, out.Fingerprint = account.Username, accountID(account.UID), fingerprintSubject(account)
		if h.Narrowed {
			only = " for " + account.Username + " only"
		}
	}
	out.Detail = productName + " accepted this change twice and didn't make it: " + h.Diff + "."
	out.Consequence = holding + "Syndra has stopped using " + h.Function + only + " so it can't repeat this. Check the account in " +
		productName + ", then press Try again on the system's page."
	return out
}
