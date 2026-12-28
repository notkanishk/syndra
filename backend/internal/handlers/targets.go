package handlers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"syndra/internal/addons"
	"syndra/internal/db"
)

// The target roster and one target's health (change `addon-platform` 9.13,
// 9.20).
//
// The roster is DEPLOYMENT CONFIGURATION, not data. That distinction is the
// whole reason this endpoint exists rather than the navigation deriving targets
// from whatever the current operator happens to be able to see: an operator on a
// deployment running a TrueNAS add-on sees the TrueNAS entry whether or not it
// currently answers, whether or not anybody is bound to it, and whether or not
// they have permission to read a single account on it. Structure never moves in
// response to data (`basic-advanced-ia`), and a nav row that appeared when the
// first person was provisioned would be exactly that.
//
// So this lists what the deployment registered, and says separately how each one
// is doing. The two are never merged into a single "status", because "not
// deployed" and "deployed and down" are different sentences and only one of them
// is an incident.

type targetSummary struct {
	Target string `json:"target"`
	// Name is what members see it called (systemName): the operator's name,
	// else the accepted manifest's product, else the id. Every surface draws
	// the system by this, never by a map of its own.
	Name string `json:"name"`
	// NameFrom is where Name came from: "operator", "product" or "id", so
	// the System page words its Name setting for the case it is in.
	NameFrom string `json:"name_from"`
	// Registered is always true here — it is what this list is — and is carried
	// so a client reading one target's payload does not have to infer it from
	// the row's presence.
	Registered bool `json:"registered"`
	// AuthMode is how the backend authenticates to it. One mode now — `derived`,
	// both keys from the per-target secret — and `none` for a target that
	// configured none, which does not register and therefore never appears here.
	// Rendered because an operator's model of their own trust boundary should
	// come from the deployment rather than from memory.
	AuthMode string `json:"auth_mode"`
	// TransportStatus is whether that secret still LOADS — `ok` or `error`.
	//
	// Separate from every other state on this row, and not derivable from them.
	// Registration reads the secret once at start-up; this reads it now. A mount
	// that was unmounted, a file emptied by a half-finished rotation, a `_FILE`
	// path that stopped resolving — each leaves a target that is registered, was
	// callable, and whose next call will fail at the handshake with an error
	// naming three causes it cannot tell apart. The whole value of this field is
	// arriving before that call does.
	TransportStatus string `json:"transport_status,omitempty"`
	// TransportError is why, when it is not ok.
	TransportError string `json:"transport_error,omitempty"`
	// Callable says a manifest has been read and understood. Registration alone
	// makes nothing callable, and the gap between the two is the state a fresh
	// deployment sits in before its first refresh.
	Callable bool `json:"callable"`
	// AlsoSays is what the add-on's manifest carries that this backend does
	// not know (an x- key, a newer feature's key, a typo), as `path: value`,
	// quoted and capped: shown raw, never used for a decision (contract 2).
	AlsoSays []string `json:"also_says,omitempty"`
	// Operations is what the effective set offers — the manifest intersected
	// with backend policy — so a surface renders from the deployment's actual
	// capability rather than from a hardcoded list.
	Operations []operationSummary `json:"operations"`
	// ManifestAge dates the capability set. A stale answer is labelled with its
	// age rather than withheld: withdrawing operations because a refresh failed
	// would make an outage look like a capability change.
	ManifestFetchedAt *time.Time `json:"manifest_fetched_at,omitempty"`
	// CircuitOpen is the backend refusing its own calls to this add-on. A third
	// state beside registered and callable, and an operator seeing a target
	// listed but not answering should be able to see why without reading a log.
	CircuitOpen bool `json:"circuit_open"`
	// LastError is why the last manifest read failed, when one did.
	LastError string `json:"last_error,omitempty"`
	// BusySince is when the system began answering busy, set only once the
	// send has halted for it (propagation.BusyHalted).
	BusySince *time.Time `json:"busy_since,omitempty"`
	// Health is the monitor's state (addons.HealthOf, design §13.2): an outage
	// only after three missed probes in a row, checking until the first.
	Health addons.HealthState `json:"health"`
	// Status is Health's state, the one reading the row and the header show:
	// answering, addon_unreachable, app_unreachable or checking.
	Status string `json:"status"`
	// Project is the Zitadel project this system serves, nil until chosen.
	// Shown read-only on Connected systems; a nil one is that row's Needs you.
	Project *targetProjectRef `json:"project"`
	// Kind and EntitlementSchema are the accepted manifest's (contract 2): what
	// kind of system this is and each field's name, role, label, unit,
	// combine, unlimited and per_person, so a page renders fields by role
	// (design §3) and never from a list of its own. Both absent until a
	// manifest is accepted: the page then says "not read" rather than guess.
	// Saved at acceptance, so they stay while the add-on is down.
	Kind              string                    `json:"kind,omitempty"`
	EntitlementSchema []addons.EntitlementField `json:"entitlement_schema,omitempty"`
}

// acceptedShape is a target's kind and entitlement schema as its last
// accepted manifest declared them (addons.AcceptedShape, saved at acceptance),
// the one source every page reads them from: they hold while the add-on is
// down and across a restart. Both empty when no manifest has been accepted.
func acceptedShape(ctx context.Context, target string) (string, []addons.EntitlementField) {
	shape, err := addonsAcceptedShape(ctx, target)
	if err != nil {
		if !errors.Is(err, addons.ErrNoManifest) {
			log.Printf("[TARGETS] could not read %s's accepted shape: %v (non-fatal)", target, err)
		}
		return "", nil
	}
	return shape.Kind, shape.EntitlementSchema
}

type targetProjectRef struct {
	ID string `json:"id"`
	// Name is empty when Zitadel's projects could not be read, and the row
	// shows the project as unnamed rather than as missing.
	Name string `json:"name"`
}

type operationSummary struct {
	ID                string `json:"id"`
	Scope             string `json:"scope"`
	Confirm           bool   `json:"confirm"`
	Available         bool   `json:"available"`
	UnavailableReason string `json:"unavailable_reason,omitempty"`
	// SecretParams names the parameters whose values are never logged, stored or
	// echoed. Rendered so a form can mark them, and carried as NAMES only —
	// there is nowhere in this payload for a value.
	SecretParams []string `json:"secret_params,omitempty"`
}

// handleListTargets returns the deployment's add-on roster.
func handleListTargets(w http.ResponseWriter, r *http.Request) {
	registrations := addonsRegistered()
	// One pass for the whole roster rather than a load per row: each entry
	// re-reads a secret from disk, and this list is rendered on every visit to
	// the targets page.
	transport := map[string]addons.TransportCredential{}
	for _, tc := range addonsTransportCredentials() {
		transport[tc.Target] = tc
	}
	projects, err := dbTargetProjects(r.Context())
	if err != nil {
		jsonErrorResponse(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	names := map[string]string{}
	if len(projects) > 0 {
		// Non-fatal: the id is Syndra's own record and still shown.
		if catalog, err := directoryProjects(r.Context()); err == nil {
			for _, p := range catalog {
				names[p.ID] = p.Name
			}
		} else {
			log.Printf("[TARGETS] could not name target projects: %v (non-fatal)", err)
		}
	}
	out := make([]targetSummary, 0, len(registrations))
	for _, reg := range registrations {
		s := describeTarget(r.Context(), reg, transport[reg.Target])
		s.Name, s.NameFrom = systemName(r.Context(), reg.Target)
		s.BusySince = propagationBusyHalted(reg.Target)
		if id, ok := projects[reg.Target]; ok {
			s.Project = &targetProjectRef{ID: id, Name: names[id]}
		}
		out = append(out, s)
	}
	jsonResponse(w, http.StatusOK, map[string]any{"targets": out})
}

// handleTargetHealth returns one add-on's own account of itself and its target.
//
// A live read rather than a cached opinion: reachability that reports the last
// known answer is the field most likely to be wrong exactly when it is read.
// handleTargetReach is what each of a target's groups opens, for the mappings
// page: one line per place under each mapping, and the read's age said once.
// No copy is 503 TARGET_NOT_READ (design §13.3), never an empty map.
func handleTargetReach(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("target")
	reach := addonsReadReach(r.Context(), target, wantsFresh(r))
	if reach.Read.None() {
		writeUnread(w, r, target, reach.Read.Why())
		return
	}
	jsonResponse(w, http.StatusOK, reach)
}

// wantsFresh is a person pressing "Read again" (feature freshness): the same
// GET the card already makes, with `?fresh=true` (a safe, idempotent read,
// RFC 9110 §9.2.1), passed to the add-on as its `fresh`. Only the literal
// true asks; a page load or a poll never sends it, and then accepts the
// add-on's copy, dated.
func wantsFresh(r *http.Request) bool { return r.URL.Query().Get("fresh") == "true" }

// writeCooledDown answers a fresh read the add-on would not make yet, inside
// its cooldown, with nothing to serve instead: 429 with Retry-After (RFC 6585
// §4, RFC 9110 §10.2.3) and retry_after in the body, for a countdown.
func writeCooledDown(w http.ResponseWriter, retryAfter int, msg string) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	jsonResponse(w, http.StatusTooManyRequests, ErrorResponse{Error: "FRESH_READ_COOLDOWN", Message: msg, RetryAfter: retryAfter})
}

func handleTargetHealth(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("target")
	// The page's poll reads the monitor's last probe, never the add-on: open
	// tabs must not load it or move the monitor (design §13.2). Only "Check
	// now" (?fresh=true, wantsFresh) reads live, and that read is not counted.
	// A live answer says so (`live`): its reachable and detail are this read,
	// while health and status stay the monitor's last probe, so the two may
	// differ and the page can tell which is which.
	live := wantsFresh(r)
	health := addonsLastHealth(target)
	state := addonsHealthOf(target)
	takenAt := state.CheckedAt
	if live {
		health, takenAt = addonsHealth(r.Context(), target), time.Now().UTC()
	}
	// The anchor's finding, if it is carrying one, travels with the health of
	// the target it is about — and it travels whether or not the add-on is
	// answering right now. It was previously written to a table with no reader
	// at all: the sweep detected a truncated mutation log, recorded it
	// correctly, logged one line, and no surface in the system could report it.
	// A tamper-evidence mechanism nobody is told about has done half its job.
	anchor, anchored, err := dbGetLogAnchor(r.Context(), target)
	if err != nil {
		// Non-fatal. The health of the target is the question asked, and an
		// unavailable finding must not take the answer down with it — but it is
		// said out loud rather than rendered as "no finding".
		log.Printf("[TARGETS] could not read %s's log anchor: %v (non-fatal)", target, err)
	}
	// Syndra's own record, outside `read` like the anchor: what the add-on's
	// version hold keeps waiting (design-version-check §9, §14), whether or
	// not it answered this read. Counted against this answer's report, or
	// the last answered one when it did not answer, so a fresh read (Check
	// now, Read again) recounts against the report it just read.
	report := state.VersionCheck
	if health.Outcome == addons.OutcomeSucceeded {
		report = health.VersionCheck
	}
	waiting, byFunction, err := propagationWaiting(r.Context(), target, report)
	if err != nil {
		log.Printf("[TARGETS] could not count what %s's version hold keeps waiting: %v (non-fatal)", target, err)
	}

	if health.Outcome != addons.OutcomeSucceeded {
		// The add-on's account of itself was not read: `read` none, with the
		// monitor's why, and none of its fields. The monitor's state and the
		// anchor's finding are Syndra's own records and stand outside `read`
		// (design §13.3): a truncated log is reported whether or not the
		// add-on answers. Before the first probe there is no why yet.
		why := health.Why
		if why.Reason == "" {
			why = addons.WhyNoManifest(target)
		}
		body := map[string]any{"target": target, "read": addons.ReadOf(nil, why), "health": state, "status": string(state.State)}
		if live {
			body["live"] = true
		}
		if anchored && anchor.Compromised() {
			body["log_anchor"] = anchor
		}
		if waiting > 0 {
			body["waiting_removals"] = waiting
		}
		if len(byFunction) > 0 {
			body["waiting_by_function"] = byFunction
		}
		jsonResponse(w, http.StatusOK, body)
		return
	}

	// Merged rather than nested under a second request, because the operator's
	// question is one question: is this target all right.
	merged := targetHealthWithAnchor{TargetHealth: health, Read: addons.ReadOf(&addons.Observation{TakenAt: takenAt, Current: true}, addons.Why{}),
		Health: state, Status: string(state.State), Live: live, WaitingRemovals: waiting, WaitingByFunction: byFunction}
	if anchored {
		merged.LogAnchor = &anchor
	}
	jsonResponse(w, http.StatusOK, merged)
}

// targetHealthWithAnchor is the add-on's account of itself plus the backend's
// memory of its log. Two authorities, one answer: the add-on cannot be the
// source of truth about whether its own record has been edited.
type targetHealthWithAnchor struct {
	addons.TargetHealth
	// Read is the answer's `read` (design §13.3): the monitor's last probe,
	// dated when it ran, or a "Check now" read, dated now.
	Read      addons.ReadState `json:"read"`
	LogAnchor *db.LogAnchor    `json:"log_anchor,omitempty"`
	// Health is the confirmed answer beside this live one: one failed read is
	// not an outage, three in a row are, and this says which (addons.HealthOf).
	Health addons.HealthState `json:"health"`
	// Status is the same ranked reading the roster row shows, read now.
	Status string `json:"status"`
	// Live is a "Check now" answer: the reading above is a live read of the
	// add-on, and Health and Status are still the monitor's.
	Live bool `json:"live,omitempty"`
	// WaitingRemovals is how many people's removals the add-on's version
	// check holds, and WaitingByFunction per function the report holds
	// (VersionFunction.Held, while the report halts: VersionCheck.Halts), how
	// many changes it holds naming it (propagation.Waiting); each absent when
	// none.
	WaitingRemovals   int            `json:"waiting_removals,omitempty"`
	WaitingByFunction map[string]int `json:"waiting_by_function,omitempty"`
}

func describeTarget(ctx context.Context, reg addons.Registration, transport addons.TransportCredential) targetSummary {
	s := targetSummary{Target: reg.Target, Registered: true, AuthMode: reg.AuthMode(), Health: addonsHealthOf(reg.Target)}
	s.TransportStatus, s.TransportError = transport.Status, transport.Error

	a, err := addonsGet(reg.Target)
	if err != nil {
		return s
	}
	if fetched := a.FetchedAt(); !fetched.IsZero() {
		s.ManifestFetchedAt = &fetched
		s.Callable = true
	}
	s.CircuitOpen = a.CircuitOpen()
	if lastErr := a.LastError(); lastErr != nil {
		s.LastError = lastErr.Error()
	}
	s.AlsoSays = a.AlsoSays()
	s.Kind, s.EntitlementSchema = acceptedShape(ctx, reg.Target)
	for _, op := range a.Operations() {
		s.Operations = append(s.Operations, operationSummary{
			ID: op.ID, Scope: string(op.Scope), Confirm: op.Confirm,
			Available: op.Available, UnavailableReason: op.UnavailableReason,
			SecretParams: op.SecretParams,
		})
	}
	s.Status = targetStatus(s)
	return s
}

// targetStatus is the monitor's state (design §13.2): the roster reads it and
// ranks nothing of its own. A credential that does not load is the monitor's
// no_key, and an open breaker is the cause that opened it.
func targetStatus(s targetSummary) string { return string(s.Health.State) }

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// resolveFindingRequest is an operator adopting a reported head as the new
// baseline.
type resolveFindingRequest struct {
	// Head is the violating head they were shown. Cited rather than implied,
	// because "re-baseline to whatever is there now" would adopt a chain that
	// changed again while the dialog was open — which is the event this
	// mechanism exists to notice.
	Head string `json:"head"`
	// Note is why. The one finding whose explanation is the whole of its value:
	// "we replaced the volume" and "we do not know" are the same anchor state
	// and completely different facts.
	Note      string `json:"note"`
	Confirmed bool   `json:"confirmed"`
}

// resolveFindingCopy is the confirmation an operator reads before clearing a
// tamper finding.
//
// It names what is given up rather than what is done. Clearing this is the only
// action in the product that discards evidence, and the sentence has to say so
// in those words.
const resolveFindingCopy = "Resolving adopts the log the target is reporting NOW as the new baseline. " +
	"The records that went missing stay missing, and Syndra stops being able to tell you they did. " +
	"Do this when you know why the log changed — a rebuilt add-on, a replaced volume — and not to clear a warning."

// handleResolveLogFinding clears a log-anchor finding by re-baselining to it.
//
// The surface has always said "this stays until somebody resolves it". Until
// this endpoint there was no way to, so a legitimate volume replacement pinned
// a target as compromised permanently and the sentence named an action that did
// not exist.
func handleResolveLogFinding(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("target")
	var req resolveFindingRequest
	if err := decodeJSONStrict(r.Body, &req); err != nil {
		jsonValidationErrorResponse(w, "Invalid JSON payload", map[string]string{"body": err.Error()})
		return
	}
	if strings.TrimSpace(req.Note) == "" {
		jsonValidationErrorResponse(w, "Resolving a finding takes an explanation",
			map[string]string{"note": "required"})
		return
	}
	if !req.Confirmed {
		jsonErrorResponse(w, http.StatusUnprocessableEntity, "CONFIRMATION_REQUIRED", resolveFindingCopy)
		return
	}

	anchor, err := dbResolveLogViolation(r.Context(), target, resolveActor(r, ""), req.Note, req.Head)
	switch {
	case errors.Is(err, db.ErrNoAnchorFinding):
		jsonErrorResponse(w, http.StatusConflict, "NO_FINDING", err.Error())
		return
	case errors.Is(err, db.ErrAnchorMoved):
		jsonErrorResponse(w, http.StatusConflict, "FINDING_MOVED",
			"The target's log changed again since you read this finding. Re-read it before resolving — "+
				"what you were about to adopt is not what the target is reporting now.")
		return
	case err != nil:
		jsonErrorResponse(w, http.StatusInternalServerError, "RESOLVE_FAILED", err.Error())
		return
	}
	jsonResponse(w, http.StatusOK, anchor)
}

// handleReconcileTarget runs one add-on target's reconciliation now.
//
// The scheduler has driven `ReconcileAddon` since it was written and nothing
// else could: [Reconcile now] existed for Zitadel and for no target, so an
// operator asking "is this in step?" had to wait up to six hours and read a log
// line. The same pass, on demand, returning what it found.
//
// It queues; it does not apply. Every convergence it records waits for the
// drain like any other add-on row, which is what makes an operator-triggered
// sweep safe to press twice. It never waits out the add-on's cooldown inside
// the request (drift.ReconcileAddonNow): a cooldown answer is a skipped pass
// that says when to ask again.
func handleReconcileTarget(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("target")
	if _, err := addonsGet(target); err != nil {
		// Registered is a deployment fact; reconciling one that is not
		// registered would report an empty pass as a healthy one.
		jsonErrorResponse(w, http.StatusNotFound, "TARGET_NOT_REGISTERED", err.Error())
		return
	}
	res, err := svcReconcileAddon(r.Context(), target)
	// Who asked for a check, and what it came to: Check now, and Check again on
	// a binding conflict, which is this same pass (addon-contract 7t-7).
	_ = dbInsertAuditLogDetails(r.Context(), resolveActor(r, ""), "", "target.checked", target, map[string]any{
		"failed": err != nil, "halted": res.Halted, "reason": res.Reason, "retry_after": res.Read.RetryAfter,
	})
	if err != nil {
		writeUpstream(w, err, "RECONCILE_FAILED")
		return
	}
	if res.Read.None() {
		// Nothing read, nothing concluded: the pass is recorded (halt), and
		// the person is answered as every read with no copy is (design §13.3).
		writeUnread(w, r, target, res.Read.Why())
		return
	}
	jsonResponse(w, http.StatusOK, res)
}

// handleTargetActivity reports what the target's own audit log holds for one
// subject.
//
// GET /api/v1/targets/{target}/activity?subject={id}&since={rfc3339}
//
// Operator-gated and subject-scoped. A member does not reach this: the
// member-facing read is `storage.status`, which takes no subject at all, and
// giving a member a subject parameter here would be the one shape in which
// somebody could ask about another account.
//
// The add-on has implemented `activity.get` since the platform landed and the
// policy table has always declared it, and until now no route called it — so
// the two TrueNAS roles it needs were configured on the deployment's key and
// exercised by nothing.
// handleTargetSystemHealth reads what the TARGET says about itself.
//
// Distinct from `handleTargetHealth`, which reads what the ADD-ON says about
// the target. That one is cheap and polled by every target page; this costs
// four calls to the NAS and is read once when somebody opens it.
//
// A read that fails is 503 TARGET_NOT_READ (design §13.3): "the target could
// not be asked" must never render as "the target reported nothing wrong". A
// pool that could not be read and a healthy pool are opposite facts.
func handleTargetSystemHealth(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("target")

	report := addonsSystemHealth(r.Context(), target, resolveActor(r, ""))
	if report.Read.None() {
		writeUnread(w, r, target, report.Read.Why())
		return
	}

	jsonResponse(w, http.StatusOK, map[string]any{
		"target":   target,
		"read":     report.Read,
		"system":   report.System,
		"alerts":   report.Alerts,
		"pools":    report.Pools,
		"services": report.Services,
		// Named sources, not a count. "alerts could not be read" and "there are
		// no alerts" are the same empty list without it.
		"degraded": report.Degraded,
	})
}

func handleTargetActivity(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("target")
	subject := strings.TrimSpace(r.URL.Query().Get("subject"))
	if subject == "" {
		jsonValidationErrorResponse(w, "subject is required",
			map[string]string{"subject": "required"})
		return
	}
	// Bounded rather than free-form: `since` reaches the target's query
	// builder, and a value this cannot parse is one the add-on would have to
	// decide about.
	since := strings.TrimSpace(r.URL.Query().Get("since"))
	if since != "" {
		if _, err := time.Parse(time.RFC3339, since); err != nil {
			jsonValidationErrorResponse(w, "since must be an RFC3339 timestamp",
				map[string]string{"since": "must_be_rfc3339"})
			return
		}
	}

	report := addonsActivity(r.Context(), target, subject, resolveActor(r, ""), since, wantsFresh(r))
	if report.Outcome == addons.OutcomeRejected && report.Status == http.StatusUnprocessableEntity {
		// A 422 on activity.get is the add-on saying the subject has no bound
		// account on this target: a positive fact, answered, and not a read
		// of anybody's log. Its read is dated by the backend, never the browser.
		jsonResponse(w, http.StatusOK, map[string]any{"target": target, "subject": subject, "no_account": true, "read": report.Read})
		return
	}
	if report.Read.None() {
		// "The log could not be read" must not render as "no activity":
		// those two are the whole point of this surface.
		writeUnread(w, r, target, report.Read.Why())
		return
	}
	body := map[string]any{
		"target":    target,
		"subject":   subject,
		"read":      report.Read,
		"events":    report.Events,
		"uncovered": report.Uncovered,
		"truncated": report.Truncated,
	}
	jsonResponse(w, http.StatusOK, body)
}
