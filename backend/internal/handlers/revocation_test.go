package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
	"syndra/internal/services"
	"syndra/internal/services/addonop"
	"syndra/internal/services/propagation"
)

// 6.17/6.18 — revocation composed out of the two things this target can do,
// with the response saying plainly what neither of them does.

type revokeHarness struct {
	allowances []db.Allowance
	converged  []db.SystemConvergence
	dispatched []addonop.Request
	rotateErr  error
	createErr  error
	// rotateOutcome is the ADD-ON answering. Distinct from rotateErr, which is
	// the backend refusing before anything was sent — the two produce different
	// sentences and the difference was for a while invisible.
	rotateOutcome addons.Outcome
	rotateReason  error
}

// outboxRecordedAt is the outbox row's creation. The allowance's is an hour
// earlier, so a reply that named it would show.
var outboxRecordedAt = time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)

func stubRevocation(t *testing.T) *revokeHarness {
	t.Helper()
	h := &revokeHarness{}
	create, record, dispatch, resolve, unfinished := dbCreateAllowance, dbRecordSystemConvergence, svcDispatchOperation, svcResolveEntitlementSet, dbUnfinishedConvergence
	t.Cleanup(func() {
		dbCreateAllowance, dbRecordSystemConvergence, svcDispatchOperation, svcResolveEntitlementSet = create, record, dispatch, resolve
		dbUnfinishedConvergence = unfinished
	})
	// What the outbox would say: a convergence queued earlier is still waiting,
	// with the row's creation, the one recorded time.
	dbUnfinishedConvergence = func(context.Context, string, string) (string, time.Time, error) {
		if len(h.converged) > 0 {
			return "outbox_1", outboxRecordedAt, nil
		}
		return "", time.Time{}, nil
	}

	dbCreateAllowance = func(_ context.Context, a db.Allowance) (db.Allowance, error) {
		if h.createErr != nil {
			return db.Allowance{}, h.createErr
		}
		a.ID = "allow_1"
		a.CreatedAt = time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
		h.allowances = append(h.allowances, a)
		return a, nil
	}
	dbRecordSystemConvergence = func(_ context.Context, c db.SystemConvergence) (string, string, time.Time, error) {
		h.converged = append(h.converged, c)
		return "plan_1", "outbox_1", outboxRecordedAt, nil
	}
	svcDispatchOperation = func(_ context.Context, req addonop.Request) (addonop.Result, error) {
		h.dispatched = append(h.dispatched, req)
		if h.rotateErr != nil {
			return addonop.Result{}, h.rotateErr
		}
		outcome := h.rotateOutcome
		if outcome == "" {
			outcome = addons.OutcomeSucceeded
		}
		return addonop.Result{OperationID: "op_1", Outcome: outcome, Err: h.rotateReason}, nil
	}
	// Resolved with `enabled` denied, as the revocation's allowance makes it.
	svcResolveEntitlementSet = func(context.Context, string, string) (services.EntitlementSet, error) {
		return services.EntitlementSet{Roles: truenasRoles, Suppressed: []services.SuppressedEntitlement{{Field: "enabled", Value: "true"}}}, nil
	}
	return h
}

func revoke(body string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/targets/truenas/users/u1/revoke-access", strings.NewReader(body))
	r.SetPathValue("target", "truenas")
	r.SetPathValue("id", "u1")
	handleRevokeTargetAccess(rr, r)
	return rr
}

// Both halves, from one action. Either alone is a revocation that does not
// revoke: the allowance leaves a held credential working on reconnect, and the
// rotation alone leaves the account able to authenticate with a new one.
func TestARevocationProducesBothHalves(t *testing.T) {
	h := stubRevocation(t)

	rr := revoke(`{"reason":"under investigation","confirmed":true}`)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d (%s)", rr.Code, rr.Body.String())
	}

	if len(h.allowances) != 1 {
		t.Fatalf("want the disabling allowance, got %d", len(h.allowances))
	}
	a := h.allowances[0]
	if a.Direction != db.AllowanceDeny || a.Field != "enabled" {
		t.Errorf("the suspension must be a denial on the lifecycle field: %+v", a)
	}
	if a.ReviewDate == nil {
		// An indefinite suspension with no review date is one nobody ever looks
		// at again.
		t.Error("an unbounded suspension must carry a review date")
	}
	if a.Reason != "under investigation" {
		t.Errorf("reason = %q", a.Reason)
	}

	if len(h.dispatched) != 1 || h.dispatched[0].Operation != "password.rotate" {
		t.Fatalf("want the credential rotated, got %+v", h.dispatched)
	}
	if len(h.converged) != 1 {
		t.Fatalf("the suspension must be queued to the target, got %d", len(h.converged))
	}
}

// The copy is the point of 6.17. An operator reading "revoked" and assuming the
// session ended is the failure this endpoint exists to prevent, and the sentence
// lives in the backend because it is a statement about what the system did.
func TestTheResponseSaysEstablishedSessionsEndOnReconnect(t *testing.T) {
	stubRevocation(t)

	rr := revoke(`{"reason":"offboarding","confirmed":true}`)
	body := rr.Body.String()
	if !strings.Contains(body, "reconnect") {
		t.Errorf("the response must say when established sessions end: %s", body)
	}
	for _, forbidden := range []string{"immediately", "disconnected", "terminated"} {
		if strings.Contains(strings.ToLower(body), forbidden) {
			t.Errorf("the response implies session termination this target cannot perform (%q): %s", forbidden, body)
		}
	}
	// And it must not report the target as already changed: recorded now, and
	// landed only when the add-on answers succeeded (design §13.4).
	if !strings.Contains(body, `"status":"recorded"`) || !strings.Contains(body, `"landed_at":null`) ||
		!strings.Contains(body, `"recorded_at":"2026-11-21T09:00:00Z"`) || !strings.Contains(body, "the account there still works") {
		t.Errorf("the suspension is recorded, not landed: %s", body)
	}
}

// Unconfirmed, it does nothing — and the refusal is where the operator reads
// what this does and does not do.
func TestAnUnconfirmedRevocationDoesNothingAndExplainsItself(t *testing.T) {
	h := stubRevocation(t)

	rr := revoke(`{"reason":"offboarding"}`)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(h.allowances) != 0 || len(h.dispatched) != 0 {
		t.Error("nothing may happen without the confirmation")
	}
	if !strings.Contains(rr.Body.String(), "reconnect") {
		t.Errorf("the confirmation must state what it cannot do: %s", rr.Body.String())
	}
}

// A failed rotation leaves the access already withdrawn and names the half that
// is outstanding. Reporting the whole thing as failed would invite a retry that
// rotates twice.
func TestAFailedRotationLeavesTheSuspensionStandingAndSaysWhatIsLeft(t *testing.T) {
	h := stubRevocation(t)
	h.rotateErr = errors.New("the target could not be reached")

	rr := revoke(`{"reason":"offboarding","confirmed":true}`)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(h.allowances) != 1 {
		t.Error("the suspension must survive a failed rotation")
	}
	body := rr.Body.String()
	if !strings.Contains(body, `"rotation":`) || !strings.Contains(body, "password.rotate") {
		t.Errorf("the outstanding half must be named: %s", body)
	}
	if !strings.Contains(body, `"rotated":false`) {
		t.Errorf("a rotation that did not happen must not read as one that did: %s", body)
	}
}

// A revocation that failed after the deny committed must be finishable by
// retrying it. The retry meets the same hold already in force; refusing that
// would leave the lock unqueued and the credential unrotated for good.
func TestARetryAfterAFailedConvergenceFinishesTheRevocation(t *testing.T) {
	h := stubRevocation(t)
	create := dbCreateAllowance
	record := dbRecordSystemConvergence

	// First attempt: the deny commits, then queuing the convergence fails.
	dbRecordSystemConvergence = func(context.Context, db.SystemConvergence) (string, string, time.Time, error) {
		return "", "", time.Time{}, errors.New("outbox unavailable")
	}
	rr := revoke(`{"reason":"offboarding","confirmed":true}`)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("first attempt: want 500, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(h.dispatched) != 0 {
		t.Fatal("a convergence that was not queued must not be followed by a rotation")
	}

	// Retry: the same deny is now in force; the convergence works.
	dbRecordSystemConvergence = record
	dbCreateAllowance = func(ctx context.Context, a db.Allowance) (db.Allowance, error) {
		got, _ := create(ctx, a)
		return got, db.ErrAllowanceAlreadyInForce
	}
	rr = revoke(`{"reason":"offboarding","confirmed":true}`)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("retry: want 202, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(h.converged) != 1 {
		t.Errorf("the retry must queue the convergence, got %d", len(h.converged))
	}
	if len(h.dispatched) != 1 || h.dispatched[0].Operation != "password.rotate" {
		t.Errorf("the retry must rotate the credential, got %+v", h.dispatched)
	}
	if !strings.Contains(rr.Body.String(), `"allowance_id":"allow_1"`) {
		t.Errorf("the response must name the allowance already in force: %s", rr.Body.String())
	}
}

// Retrying carries on past a hold that is permanent, and only past that: a hold
// with an expiry is somebody's time-boxed pause, and "revoke" does not ride on
// it (nor rotate the credential behind it).
func TestARetryOnlyCarriesOnPastAPermanentHold(t *testing.T) {
	h := stubRevocation(t)
	lapses := time.Now().Add(24 * time.Hour)
	dbCreateAllowance = func(_ context.Context, a db.Allowance) (db.Allowance, error) {
		a.ID, a.ExpiresAt = "allow_1", &lapses
		return a, db.ErrAllowanceAlreadyInForce
	}

	rr := revoke(`{"reason":"offboarding","confirmed":true}`)
	if rr.Code != http.StatusConflict {
		t.Fatalf("an expiring hold must answer 409, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(h.converged) != 0 || len(h.dispatched) != 0 {
		t.Errorf("nothing may be queued or rotated behind a hold that will lapse: %+v %+v", h.converged, h.dispatched)
	}
}

// Retrying twice must not queue the lock twice: the second finds the first
// still waiting. The rotation is the half a retry exists to finish, so it runs
// every time.
func TestADoubleRetryQueuesOneConvergence(t *testing.T) {
	h := stubRevocation(t)
	dbCreateAllowance = func(_ context.Context, a db.Allowance) (db.Allowance, error) {
		a.ID = "allow_1" // permanent: ExpiresAt stays nil
		return a, db.ErrAllowanceAlreadyInForce
	}

	for i := 1; i <= 2; i++ {
		rr := revoke(`{"reason":"offboarding","confirmed":true}`)
		if rr.Code != http.StatusAccepted {
			t.Fatalf("retry %d: want 202, got %d (%s)", i, rr.Code, rr.Body.String())
		}
		// Recorded is the outbox row's time on a retry too, never the zero
		// time of an allowance read without its creation.
		if !strings.Contains(rr.Body.String(), `"recorded_at":"2026-11-21T09:00:00Z"`) {
			t.Errorf("retry %d: recorded_at is not the outbox row's: %s", i, rr.Body.String())
		}
	}
	if len(h.converged) != 1 {
		t.Errorf("want one convergence for two retries, got %d", len(h.converged))
	}
	if len(h.dispatched) != 2 {
		t.Errorf("each retry must still rotate, got %d rotations", len(h.dispatched))
	}
}

// The order matters: the durable half first. Rotating first and failing to
// record the suspension leaves a member with a credential they cannot use and no
// record of why.
func TestTheSuspensionIsRecordedBeforeTheCredentialIsRotated(t *testing.T) {
	h := stubRevocation(t)
	h.createErr = errors.New("the allowance could not be written")

	rr := revoke(`{"reason":"offboarding","confirmed":true}`)
	if rr.Code == http.StatusAccepted {
		t.Fatalf("a revocation that recorded nothing must not report success: %s", rr.Body.String())
	}
	if len(h.dispatched) != 0 {
		t.Error("nothing may be rotated for a suspension that was never recorded")
	}
}

// 9.19 — a revocation says it drains on its own, and a grant says it waits.
// Neither should require an operator to infer it from the drain rule.
func TestARevocationSaysItDrainsWithoutAnOperator(t *testing.T) {
	stubRevocation(t)

	rr := revoke(`{"reason":"offboarding","confirmed":true}`)
	body := rr.Body.String()

	if !strings.Contains(body, "Syndra applies it by itself") {
		t.Errorf("a revocation must say it does not wait: %s", body)
	}
	if strings.Contains(body, "resumes the drain") {
		// That is the grant sentence. Shown here it would send an operator
		// looking for a button that should not exist.
		t.Errorf("a revocation must not tell an operator to resume anything: %s", body)
	}
}

// The sentence a human reads must agree with the fields a machine reads.
//
// Found on the dev deployment: a rotation the add-on REFUSED produced
// `rotated: false` beside "the credential has been replaced". The fallback copy
// was the success copy, and it applied to every case where the add-on answered
// rather than the dispatch failing — which is most of them.
func TestARefusedRotationNeverSaysTheCredentialWasReplaced(t *testing.T) {
	cases := []struct {
		name    string
		outcome addons.Outcome
		reason  error
		want    string
	}{
		{"rejected", addons.OutcomeRejected, errors.New("the bound account no longer exists on the target"), "no longer exists"},
		{"unreached", addons.OutcomeUnreached, nil, "Nothing went out"},
		{"indeterminate", addons.OutcomeIndeterminate, nil, "don't send it again"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := stubRevocation(t)
			h.rotateOutcome, h.rotateReason = c.outcome, c.reason

			rr := revoke(`{"reason":"offboarding","confirmed":true}`)
			body := rr.Body.String()
			if rr.Code != http.StatusAccepted {
				t.Fatalf("want 202, got %d (%s)", rr.Code, body)
			}
			if strings.Contains(body, "credential has been replaced") {
				t.Errorf("a rotation that did not happen must not be described as one that did: %s", body)
			}
			if !strings.Contains(body, c.want) {
				t.Errorf("want the copy to say %q: %s", c.want, body)
			}
			// And the half that DID happen is still stated first — the failure
			// must not read as "the revocation failed".
			if !strings.Contains(body, "Recorded. Not yet applied") {
				t.Errorf("the suspension is real and must be stated: %s", body)
			}
		})
	}
}

// An unconfirmed rotation must not tell an operator to try again. A second
// rotation on an account that did rotate locks the member out of it.
func TestAnUnconfirmedRotationDoesNotAskForARetry(t *testing.T) {
	h := stubRevocation(t)
	h.rotateOutcome = addons.OutcomeIndeterminate

	body := revoke(`{"reason":"offboarding","confirmed":true}`).Body.String()
	if strings.Contains(body, "Try the rotation again") {
		t.Errorf("an unconfirmed rotation is the one case where retrying is wrong: %s", body)
	}
}

// §17 — the queued lock declares that it only withdraws, and the disclosure
// depends on it.
//
// Without the declaration the background runner cannot claim the row: it drains
// `revoke` rows and add-on withdrawals that say so, and an undeclared `apply`
// waits for an operator. The response tells the operator the opposite, so the
// flag and the sentence have to be checked together — separately, each looks
// right.
func TestTheQueuedLockDeclaresItselfAWithdrawal(t *testing.T) {
	h := stubRevocation(t)
	rr := revoke(`{"reason":"offboarding","confirmed":true}`)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d: %s", rr.Code, rr.Body.String())
	}
	if len(h.converged) != 1 {
		t.Fatalf("want one convergence, got %d", len(h.converged))
	}
	if !h.converged[0].WithdrawsOnly {
		t.Error("the lock must declare itself a withdrawal, or nothing claims it and the disclosure below is false")
	}
	if !strings.Contains(rr.Body.String(), "Syndra applies it by itself") {
		t.Error("the disclosure is the promise the declaration keeps; one without the other is the bug")
	}
}

// A revocation denies the account field by ROLE, from the role map persisted at
// registration (addon-contract 2.1): with the add-on unreachable and the
// registry empty, a target whose account is `active` is held on `active`, and
// the lock queued is withdraw-only, the switch alone. With no role map nothing
// is written: there is no field to hold.
func TestARevocationDeniesTheAccountFieldByRole(t *testing.T) {
	ruby := addons.Roles{"groups": addons.RoleMembership, "active": addons.RoleAccount, "web": addons.RoleChannel}
	h := stubRevocation(t)
	roles := addonsFieldRoles
	t.Cleanup(func() { addonsFieldRoles = roles })
	addonsFieldRoles = func(context.Context, string) (addons.Roles, error) { return ruby, nil }
	svcResolveEntitlementSet = func(context.Context, string, string) (services.EntitlementSet, error) {
		return services.EntitlementSet{Roles: ruby, Fields: map[string][]string{"groups": {"staff"}},
			Suppressed: []services.SuppressedEntitlement{{Field: "active", Value: "true"}}}, nil
	}
	if _, err := addons.Get("truenas"); !errors.Is(err, addons.ErrNotRegistered) {
		t.Fatalf("the registry must be empty: %v", err)
	}

	if rr := revoke(`{"reason":"under investigation","confirmed":true}`); rr.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d (%s)", rr.Code, rr.Body.String())
	}
	if len(h.allowances) != 1 || h.allowances[0].Field != "active" || h.allowances[0].Value != "true" {
		t.Fatalf("want a denial of active=true, got %+v", h.allowances)
	}
	if len(h.converged) != 1 || !h.converged[0].WithdrawsOnly || len(h.converged[0].Desired) != 2 ||
		string(h.converged[0].Desired["active"]) != "false" || string(h.converged[0].Desired["web"]) != "false" {
		t.Fatalf("want a withdraw-only lock, the switch alone: %+v", h.converged)
	}

	h = stubRevocation(t)
	addonsFieldRoles = func(context.Context, string) (addons.Roles, error) { return nil, addons.ErrNoManifest }
	if rr := revoke(`{"reason":"under investigation","confirmed":true}`); rr.Code != http.StatusConflict || len(h.allowances) != 0 {
		t.Fatalf("no role map, no hold: %d %+v", rr.Code, h.allowances)
	}
}

// The recorded time comes back with the record itself: no read after the
// commit can fail, answer 500 and skip the rotation of a suspension already
// queued.
func TestTheRecordedTimeComesWithTheRecord(t *testing.T) {
	h := stubRevocation(t)
	rr := revoke(`{"reason":"under investigation","confirmed":true}`)
	if rr.Code != http.StatusAccepted || len(h.dispatched) != 1 || !strings.Contains(rr.Body.String(), `"recorded_at":"2026-11-21T09:00:00Z"`) {
		t.Fatalf("want 202 with the row's time and the rotation sent, got %d, %d sent, %s", rr.Code, len(h.dispatched), rr.Body)
	}
}

// A removal is never sent before its reply, so it carries no held_by yet: the
// target's version report is the fact there is (PR 282 fix round 3). While
// it is changed the reply says the removal may wait for an add-on update,
// naming no function; an unchanged or unread report keeps the ordinary
// ending, and "when {system} answers" is never said during a changed report
// (the promise PR 273 removed).
func TestARevocationDuringAChangedReportMayWaitForTheAddOn(t *testing.T) {
	stubRevocation(t)
	healthOf := addonsHealthOf
	t.Cleanup(func() { addonsHealthOf = healthOf })
	for _, state := range []string{"", "unchanged", "unread"} {
		addonsHealthOf = func(string) addons.HealthState {
			return addons.HealthState{VersionCheck: addons.VersionCheck{State: state}}
		}
		body := revoke(`{"reason":"offboarding","confirmed":true}`).Body.String()
		if strings.Contains(body, "add-on") || !strings.Contains(body, " answers.") {
			t.Errorf("report %q keeps the ordinary ending: %s", state, body)
		}
	}

	addonsHealthOf = func(string) addons.HealthState {
		return addons.HealthState{VersionCheck: addons.VersionCheck{State: addons.CheckChanged,
			Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "changed", Holds: []string{"user.update"}}}}}
	}
	body := revoke(`{"reason":"offboarding","confirmed":true}`).Body.String()
	if !strings.Contains(body, "Not yet applied on ") || !strings.Contains(body, " changed functions Syndra uses, so this may wait until its add-on is updated. Until it is applied, the account there still works. Syndra applies it by itself as soon as it can; if it waits, update the add-on.") {
		t.Errorf("want the changed report's ending: %s", body)
	}
	if strings.Contains(body, " answers.") || strings.Contains(body, "user.update") {
		t.Errorf("no answer lifts a version hold, and no function is named: %s", body)
	}

	// The report halts on a function the add-on stopped, whatever its state
	// (VersionCheck.Halts). Syndra cannot know before sending which functions
	// this removal uses (§14), so a function stopped for everyone only may
	// hold it, and the update comes first when both (owner, 28 Dec 2026). A
	// narrowed record stops one account, never the function: for the person
	// removed (u1) their row ends at the plan's blocked until Try again
	// (§12.4), so the certain words, with the update first when the schema
	// changed too; for anyone else the ordinary ending.
	own := []addons.ObservedRecord{{Subject: "kane", SeenAt: "2026-12-28T08:35:12Z"}}
	mine := []addons.ObservedRecord{{Subject: "u1", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}}
	for name, tc := range map[string]struct {
		report addons.VersionCheck
		want   string
		holds  string // the reply's finding, which the dialog's step reads (never the page's cached health)
	}{
		"stopped": {addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: own}}},
			`Not yet applied on \S+; it may wait on its add-on\. If it does, press Try again on \S+'s page\. Until it is applied, the account there still works\.( The credential|")`, `{"stopped":true,"update":false}`},
		"both": {addons.VersionCheck{State: addons.CheckChanged, Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "changed", Observed: own}}},
			`Not yet applied on \S+; it may wait on its add-on\. If it does, update the add-on, then press Try again on \S+'s page\. Until it is applied, the account there still works\.( The credential|")`, `{"stopped":true,"update":true}`},
		"narrowed": {addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: []addons.ObservedRecord{{Subject: "edge", Narrowed: true, SeenAt: "2026-12-28T08:35:12Z"}}}}},
			`Not yet applied on \S+\. Until it is, the account there still works\. Syndra applies it by itself when \S+ answers\.( The credential|")`, `{"stopped":false,"update":false}`},
		"narrowed for the person removed": {addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: mine}}},
			`Not yet applied on \S+: its add-on stopped a function this needs, so this waits until Try again on \S+'s page works\. Until it is applied, the account there still works\.( The credential|")`, `{"stopped":true,"update":false}`},
		"narrowed for the person removed, schema changed": {addons.VersionCheck{State: addons.CheckChanged, Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "changed", Observed: mine}}},
			`Not yet applied on \S+: its add-on stopped a function this needs\. Update the add-on, then press Try again on \S+'s page\. Until then, the account there still works\.( The credential|")`, `{"stopped":true,"update":true}`},
		// Narrowed to the person removed and stopped for everyone: certain wins.
		"narrowed for the person removed, stopped for everyone": {addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: []addons.ObservedRecord{own[0], mine[0]}}}},
			`Not yet applied on \S+: its add-on stopped a function this needs, so this waits until Try again on \S+'s page works\. Until it is applied, the account there still works\.( The credential|")`, `{"stopped":true,"update":false}`},
	} {
		addonsHealthOf = func(string) addons.HealthState { return addons.HealthState{VersionCheck: tc.report} }
		body := revoke(`{"reason":"offboarding","confirmed":true}`).Body.String()
		if !regexp.MustCompile(tc.want).MatchString(body) || (name != "narrowed" && strings.Contains(body, " answers.")) {
			t.Errorf("%s: want %s: %s", name, tc.want, body)
		}
		if !strings.Contains(body, `"holds":`+tc.holds) {
			t.Errorf("%s: want holds %s: %s", name, tc.holds, body)
		}
	}

	propagation.SetDrainEvery(0)
	t.Cleanup(func() { propagation.SetDrainEvery(time.Minute) })
	stopped := addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: own}}}
	// Drain off, every variant ends on the Send step, the may-wait one included.
	for _, tc := range []struct {
		report addons.VersionCheck
		want   string
	}{
		{stopped, `Not yet applied on \S+; it may wait on its add-on\. If it does, press Try again on \S+'s page\. Until it is applied, the account there still works\. It waits in Pending changes until you press Send\.( The credential|")`},
		{addons.VersionCheck{State: "unchanged", Functions: []addons.VersionFunction{{Name: "user.update", Verdict: "unchanged", Observed: mine}}}, `this waits until Try again on \S+'s page works\. Until it is applied, the account there still works\. It waits in Pending changes until you press Send\.( The credential|")`},
	} {
		addonsHealthOf = func(string) addons.HealthState { return addons.HealthState{VersionCheck: tc.report} }
		if body := revoke(`{"reason":"offboarding","confirmed":true}`).Body.String(); !regexp.MustCompile(tc.want).MatchString(body) {
			t.Errorf("drain off: want %s: %s", tc.want, body)
		}
	}
	for _, report := range []addons.VersionCheck{{State: addons.CheckChanged}, {State: "unchanged"}, {State: "unread"}, {}, stopped} {
		addonsHealthOf = func(string) addons.HealthState { return addons.HealthState{VersionCheck: report} }
		body := revoke(`{"reason":"offboarding","confirmed":true}`).Body.String()
		until := " Until it is, the account there still works."
		if report.Halts() {
			until = " Until it is applied, the account there still works."
		}
		if strings.Contains(body, "by itself") || !strings.Contains(body, until+" It waits in Pending changes until you press Send.") {
			t.Errorf("drain off, report %+v: want the Send step: %s", report, body)
		}
	}

	held := addonsHeld
	t.Cleanup(func() { addonsHeld = held })
	addonsHeld = func(string) (addons.Why, bool) {
		return addons.Why{Reason: addons.ReasonAddonUnreachable, Cause: addons.CauseNoAnswer}, true
	}
	body = revoke(`{"reason":"offboarding","confirmed":true}`).Body.String()
	if strings.Contains(body, "by itself") || !strings.Contains(body, "Syndra keeps trying to reach it. Until it is applied, the account there still works. It waits in Pending changes until you press Send.") {
		t.Errorf("drain off, add-on held down: %s", body)
	}

	propagation.SetDrainEvery(time.Minute)
	body = revoke(`{"reason":"offboarding","confirmed":true}`).Body.String()
	if !regexp.MustCompile(`Syndra keeps trying to reach it\. Until it is applied, the account there still works\. Syndra applies it by itself when \S+ answers\.`).MatchString(body) {
		t.Errorf("drain on, add-on held down: %s", body)
	}
}
