package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"syndra/addons/truenas/compat"
)

// One-shot operations (design §4, §10).
//
// Everything here is an EVENT: it happens once, it is never queued, and it is
// never retried. That is not an omission — a retry needs the parameters, the
// parameters are the secret, and keeping the secret to enable the retry is the
// vault this whole design exists to avoid. Recovery is the member resubmitting,
// which is safe because the call id deduplicates and because setting the same
// credential twice converges anyway.

// OperationRequest is one invocation.
//
// `Params` carries the secret and nothing else does. It reaches the target and
// is discarded; no field of it is written to the store, the snapshot, or the
// mutation log, none of which has anywhere to put one.
type OperationRequest struct {
	ContractVersion int    `json:"contract_version"`
	CallID          string `json:"call_id"`
	// Operation is the name, repeated from the path. It is inside the body
	// because in signed mode the MAC covers the body and the request line, and
	// the two must agree — a name accepted from the path while a different one
	// travelled in the signed body would let an operator's approval for one
	// operation be spent on another.
	Operation string `json:"operation"`
	Subject   string `json:"subject"`
	Actor     string `json:"actor"`
	// PlanID and Fingerprint are empty for the one-shot operations this add-on
	// declares — they are approved by confirmation at the moment of invocation
	// rather than rehearsed against a state read. Declared anyway, because the
	// backend's envelope carries them for every call and a field this struct
	// does not name is a 400 rather than an ignored extra.
	PlanID      string         `json:"plan_id,omitempty"`
	Fingerprint string         `json:"fingerprint,omitempty"`
	Params      map[string]any `json:"params,omitempty"`
	// Fresh asks a read operation for a read of the NAS now (feature
	// freshness, readNow); a write ignores it.
	Fresh bool `json:"fresh,omitempty"`
	// Preview (feature calls) asks a physical operation what it would do.
	// This add-on has none, so a preview is refused, never run.
	Preview bool `json:"preview,omitempty"`
}

// OperationResult is what the caller learns.
//
// Deliberately thin. There is no field for the target's error payload, because
// that payload is the likeliest place for a submitted password to be echoed
// back at us — the same reason the backend's `addon_operations` row has no
// free-text column.
type OperationResult struct {
	Operation string `json:"operation"`
	Subject   string `json:"subject"`
	Outcome   string `json:"outcome"`
	Detail    string `json:"detail,omitempty"`
	// Rotated says a new credential was minted and applied. The value is not
	// here and is nowhere else either: rotation is the credential half of a
	// revocation, and returning what it minted would defeat the point.
	Rotated bool `json:"rotated,omitempty"`
	// Result is a read operation's answer, in the shape
	// registry/operations.json names for it: *ActivityReport
	// (common/activity.json), *StorageStatus (profiles/storage/status.json),
	// *TargetHealth (health.get's own).
	Result any `json:"result,omitempty"`
	// AccountID is the uid (contract 2's string account_id) of the account an
	// adoption bound.
	//
	// Returned because the backend keeps its own copy of the binding and had no
	// way to learn this: it knows the NAME the operator clicked, and a name is
	// the half that changes. The add-on's own binding has carried the uid from
	// the start, so without this the two copies of one binding disagreed about
	// the field that survives a rename — and a renamed account came back as
	// unmanaged, adoptable by somebody else, while the backend's binding still
	// claimed it.
	AccountID string `json:"account_id,omitempty"`
}

// handleOperation dispatches one named operation.
func (s *server) handleOperation(w http.ResponseWriter, r *http.Request, body []byte) {
	name := r.PathValue("name")
	var req OperationRequest
	if !decodeRequest(w, body, &req, CodeBadRequest) || !writeContractRefusal(w, req.ContractVersion) {
		return
	}
	if req.Preview {
		// Only a physical operation is previewed, and this add-on has none:
		// refused before anything, so a preview can never run a write.
		writeError(w, http.StatusBadRequest, CodeBadRequest, "No operation of this add-on is previewed.", nil)
		return
	}
	if strings.TrimSpace(req.CallID) == "" {
		writeError(w, http.StatusBadRequest, CodeBadRequest, "An operation needs a call_id.", nil)
		return
	}
	// The path decides which operation runs; the body says which one the caller
	// signed for. A disagreement is refused rather than resolved in either
	// direction — picking the path would let a body signed for `health.get`
	// drive `account.purge`, and picking the body would let the route the
	// operator authorised be swapped underneath them.
	if req.Operation != "" && req.Operation != name {
		writeError(w, http.StatusBadRequest, CodeOperationMismatch,
			"The operation named in the body is not the one this route runs.", nil)
		return
	}
	if !declaredOperation(name) {
		// Before the call record and the gates: an id this add-on does not
		// declare is not a write it refused, it is no operation at all.
		writeError(w, http.StatusNotFound, CodeOperationFailed, "This add-on has no such operation.", nil)
		return
	}
	if readOperation(name) {
		// A read is never recorded, held or reuse-checked: a read that happens
		// again is a read, Syndra sends one call_id for every read it makes,
		// and a 30-day copy of a health report is a copy nobody will ask for.
		s.readNow(r.Context(), w, name, req)
		return
	}
	if strings.TrimSpace(req.Subject) == "" {
		// Every write operation acts on a subject's account, and once takes its
		// lock by that subject: refused here, so no write, today's or a later
		// one, can reach once without the lock. The lifecycle gate does not
		// depend on the subject.
		// BAD_REQUEST is the registry's "a required field is missing
		// (call_id, subject)", as the reference answers it.
		writeError(w, http.StatusBadRequest, CodeBadRequest, "A write operation needs a subject.", nil)
		return
	}
	// The same dedup the apply uses, and universal for the same reason: §16
	// declines a separate nonce store on the grounds that the call id already
	// prevents replay, and that argument only holds if nothing is exempt. The
	// kind carries the operation NAME, so a password.set replayed at a
	// different operation is a different call, not a duplicate. The identity
	// leaves the secret parameters out, so the store never holds even a hash
	// of a member's password, and a re-send with another password is a replay
	// of the first (design §5).
	identity := map[string]any{"name": name, "subject": req.Subject, "params": publicParams(name, req.Params)}
	// Mutations are gated by lifecycle state (once); reads never are.
	s.once(w, req.CallID, kindOperation+name, req.Subject, identity, func(w http.ResponseWriter) {
		// The manifest's own answer (availability): an operation that touches
		// nothing on the NAS (account.release) is never refused for its
		// version, the one that does is refused for it.
		if held := s.unavailable(name); held != nil {
			writeUnsupported(w, held, false)
			return
		}
		s.operateNow(r.Context(), w, name, req)
	})
}

// operateNow runs one operation and answers it.
func (s *server) operateNow(ctx context.Context, w http.ResponseWriter, name string, req OperationRequest) {
	result, status, err := s.runOperation(ctx, name, req)
	switch {
	case writeUnsupported(w, err, !readOperation(name)):
		// A reply failed its decode before any write (sendWrite strips one
		// that came after): nothing was sent.
		return
	case errors.Is(err, errStoreUnreadable):
		// The add-on's own store (operatedAccount, admit): nothing was sent.
		writeError(w, http.StatusInternalServerError, CodeStoreUnreadable, storeUnreadableDetail, nil)
		return
	case errors.Is(err, ErrNotSent) && !readOperation(name):
		// A write that never left this add-on: nothing happened, the same
		// answer an apply gives (handleApply).
		writeNotSent(w, err,
			"The NAS could not be reached, so nothing was sent to it.")
		return
	case errors.Is(err, ErrTargetUnreachable) && readOperation(name):
		// A read with nothing to serve: the answer /subjects gives (§4).
		writeNotRead(w, err)
		return
	case errors.Is(err, errNotLogged):
		// The same answer an apply gives (applyNow).
		writeError(w, http.StatusInternalServerError, CodeOperationFailed, notLoggedDetail, nil)
		return
	case errors.Is(err, errTornRead):
		// TrueNAS changed mid-read (operatedAccount): nothing judged or sent, as the apply answers it.
		writeTornRead(w)
		return
	case err != nil:
		// The error's text is this add-on's own, never the target's response
		// body: that body is where a submitted password comes back.
		writeError(w, status, CodeOperationFailed, err.Error(), nil)
		return
	}
	writeJSON(w, status, result)
}

// readNow answers a read operation through the fresher (fresh.go): the copy,
// or a read of the NAS now when fresh asks or the copy is old, one per subject
// and parameters. health.get's own result carries no `current`, so a copy of
// it could never say it is one: it is read live every time, like /values.
func (s *server) readNow(ctx context.Context, w http.ResponseWriter, name string, req OperationRequest) {
	if name == "health.get" {
		s.operateNow(ctx, w, name, req)
		return
	}
	params, _ := json.Marshal(publicParams(name, req.Params))
	val, obs, err := s.fresh.read(ctx, name+":"+req.Subject+":"+string(params), req.Fresh, func(ctx context.Context) (any, time.Time, error) {
		res, status, err := s.runOperation(ctx, name, req)
		if err != nil {
			return nil, time.Time{}, opFailure{status, err}
		}
		return res, time.Now(), nil
	})
	if writeCooldown(w, err) {
		return
	}
	if of := (opFailure{}); errors.As(err, &of) {
		// The error's text is this add-on's own (operateNow).
		if errors.Is(of.err, errStoreUnreadable) {
			writeError(w, http.StatusInternalServerError, CodeStoreUnreadable, storeUnreadableDetail, nil)
			return
		}
		if errors.Is(of.err, errTornRead) {
			writeTornRead(w)
			return
		}
		if writeUnsupported(w, of.err, false) {
			return
		}
		if errors.Is(of.err, ErrTargetUnreachable) {
			writeNotRead(w, of.err)
			return
		}
		writeError(w, of.status, CodeOperationFailed, of.err.Error(), nil)
		return
	}
	res := val.(OperationResult)
	res.Result = res.Result.(interface{ observed(Observed) any }).observed(obs)
	writeJSON(w, http.StatusOK, res)
}

// publicParams is params without the ones this add-on declares secret for the
// operation: what a request identity may carry (design §5).
func publicParams(name string, params map[string]any) map[string]any {
	secret := map[string]bool{}
	for _, op := range operationSet(nil) {
		if op.ID == name {
			for _, p := range op.SecretParams {
				secret[p] = true
			}
		}
	}
	out := map[string]any{}
	for k, v := range params {
		if !secret[k] {
			out[k] = v
		}
	}
	return out
}

// opCaller is what an operation's writes are logged under.
func opCaller(name string, req OperationRequest) caller {
	return caller{operation: name, subject: req.Subject, actor: req.Actor, callID: req.CallID}
}

// failedWrite is what a failed write call reports: ErrNotSent when the call
// never left this add-on, so the reply can say nothing happened, errNotLogged
// when its intent never reached the disk, and otherwise a sentence about what,
// a "credential change" or a "deletion". "Refused" only when the target
// answered no (classifyNASError); any other failure came after the request
// went out, so the sentence says it may have happened. Never the error's own
// text, which is the target's and may echo what was sent.
func failedWrite(err error, what string) error {
	switch {
	case errors.Is(err, errStoreUnreadable):
		// The records could not be read, so nothing was sent (admit).
		return err
	case errors.Is(err, ErrNotSent):
		return keepBusy(err, ErrNotSent)
	case errors.Is(err, errNotLogged):
		return errNotLogged
	case errors.Is(err, ErrTargetRefused), errors.Is(err, ErrRateLimited):
		return fmt.Errorf("the target refused the %s", what)
	default:
		return fmt.Errorf("no answer from the target could be read, so the %s may or may not have happened", what)
	}
}

// declaredOperation is an id this add-on's manifest declares (operationSet).
func declaredOperation(name string) bool {
	for _, op := range operationSet(nil) {
		if op.ID == name {
			return true
		}
	}
	return false
}

// readOperation is an operation whose registry effect is `read`
// (registry/operations.json), held equal to it by
// TestReadOperationsAreTheRegistrysReads. Every other declared id is a write:
// recorded, leased and lifecycle-gated (once).
func readOperation(name string) bool {
	switch name {
	case "activity.get", "health.get", "storage.status":
		return true
	}
	return false
}

func (s *server) runOperation(ctx context.Context, name string, req OperationRequest) (OperationResult, int, error) {
	switch name {
	case "password.set":
		return s.setPassword(ctx, req)
	case "password.rotate":
		return s.rotatePassword(ctx, req)
	case "account.purge":
		return s.purgeAccount(ctx, req)
	case "account.adopt":
		return s.adoptAccount(ctx, req)
	case "account.release":
		return s.releaseAccount(req)
	case "function.retry":
		return s.retryFunction(req)
	case "activity.get":
		return s.smbActivity(ctx, req)
	case "storage.status":
		return s.storageStatus(ctx, req)
	case "health.get":
		return s.targetHealth(ctx, req)
	}
	// Unknown ids fail closed. The backend's policy is the authority on what
	// exists and this is the second gate, not the first.
	return OperationResult{}, http.StatusNotFound, fmt.Errorf("no such operation")
}

// setPassword forwards a member's credential and keeps nothing.
//
// `user.update({password})`, never `user.set_password`: the latter rejects the
// call unless the session is FULL_ADMIN when the target is another user, and
// the former needs only ACCOUNT_WRITE — which is what this add-on's identity
// has and all it should have.
//
// Plaintext is mandatory. No TrueNAS API accepts an NT or unix hash, which is
// why Syndra's vault stops storing them: a hash it could store is a hash this
// could not use.
func (s *server) setPassword(ctx context.Context, req OperationRequest) (OperationResult, int, error) {
	password, err := requireSecret(req.Params, "password")
	if err != nil {
		return OperationResult{}, http.StatusBadRequest, err
	}
	who := opCaller("password.set", req)
	r, status, err := s.operatedAccount(ctx, req.Subject, &who)
	if err != nil {
		return OperationResult{}, status, err
	}
	if err := refuseAdmin(r.Account, "sets its password"); err != nil {
		return OperationResult{}, http.StatusUnprocessableEntity, err
	}
	// Three fields, one call, and the grouping is forced by the target.
	//
	// `password_disabled` must be cleared in the SAME update: setting only
	// `password` is accepted and leaves password authentication disabled, so
	// the member gets a success message and an account that still refuses
	// them. Verified against TrueNAS 25.10.5 — the call returns ok and
	// `password_disabled` stays true.
	//
	// And SMB can only be enabled here. TrueNAS refuses `smb: true` on an
	// account with no password, and refuses it again in a later call with
	// `Password must be reset in order to enable SMB authentication` — the
	// only accepted ordering is the password and the SMB flag arriving
	// together. So a member setting their first password is also the moment
	// their share access becomes possible.
	// The value goes to the NAS and nowhere else: the log records the event,
	// and a Record has no field for a value (caller).
	update := map[string]any{"password": password, "password_disabled": false}
	if smb, known := s.desiredSMB(req.Subject); known && smb {
		update["smb"] = true
	}
	if err := s.send(ctx, who, "user.update", []any{r.Account.ID, update}, nil); err != nil {
		// A sentence an operator can read, not the security boundary. The
		// client wrapper already classifies rather than wraps, so the target's
		// own text — built from a call whose parameters include the password —
		// never reaches here at all. That guarantee is pinned where it lives,
		// on `NAS.call`; this is only the difference between a readable failure
		// and "user.update: the target refused the call".
		return OperationResult{}, statusFor(err), failedWrite(err, "credential change")
	}
	return OperationResult{
		Operation: "password.set", Subject: req.Subject, Outcome: "succeeded",
		Detail: "The credential was set on " + r.Account.Username + ".",
	}, http.StatusOK, nil
}

// desiredSMB reports the SMB state the last apply asked for, and whether any
// apply has asked.
//
// Read from the binding rather than taken as a parameter: `password.set` is a
// member-scoped call carrying a credential and nothing else, and letting a
// caller pass an entitlement alongside it would make a password change a way to
// grant share access.
//
// Never from the snapshot. The snapshot is what the NAS HAS, and for an account
// waiting on its first password that is "SMB off", because TrueNAS refuses SMB
// until this very call. Reading it here meant no account Syndra created ever
// got SMB.
func (s *server) desiredSMB(subject string) (bool, bool) {
	b, found, err := s.store.GetBinding(subject)
	if err != nil || !found || b.WantsSMB == nil {
		return false, false
	}
	return *b.WantsSMB, true
}

// refuseSelfAccount rejects an operation aimed at the add-on's own target
// account.
//
// The account this add-on's API key belongs to is an ordinary row in
// `user.query`, so without this it appears in the unmanaged inventory as
// something to adopt — and one confirmation later, to purge. Deleting it does
// not remove a member's access: it deletes the credential Syndra reaches the
// target with, and nothing on either side can put it back. The operator would
// be left with a target reporting itself unreachable and an add-on that cannot
// say why.
//
// Enforced HERE, in the add-on, because this is the only component that knows
// which account that is — it asks the target rather than being told — and a
// guard in a caller is a guard the next caller does not have.
//
// Unknown identity refuses nothing. `auth.me` is a read that can fail, and
// treating "I could not find out" as "this is me" would block adoption of every
// account on the target.
func (s *server) refuseSelfAccount(username string) error {
	name, _, known := s.nas.Self()
	if !known || !strings.EqualFold(strings.TrimSpace(username), name) {
		return nil
	}
	return fmt.Errorf("%s is the account this add-on authenticates to the target with; "+
		"adopting or deleting it would remove Syndra's own access and cannot be undone", name)
}

// refuseAdmin rejects adopting, or writing the password of, an account that can administer the NAS
// (Subject.admin). The account's member would set its password and so administer TrueNAS: Syndra
// manages members' accounts, never the NAS's administrators.
func refuseAdmin(a *Subject, doing string) error {
	if !a.admin {
		return nil
	}
	return fmt.Errorf("%s can administer TrueNAS, so Syndra never %s. Manage it on TrueNAS instead.", a.Username, doing)
}

// releaseAccount forgets a binding and touches the target not at all.
//
// The safe half of a purge, and until now it did not exist: `DeleteBinding` was
// reachable only THROUGH `account.purge`, so the only way to stop managing an
// account was to delete it. An operator whose binding pointed at the wrong
// person, or at an account that is gone, had one button and it was the
// irreversible one.
//
// It is the answer to the state the reconciliation reports as "this binding
// names an account that is no longer here": re-provision, or let it go. A
// surface that names two resolutions and implements one is a surface that will
// be resolved the wrong way.
//
// Writes nothing on the target ON PURPOSE, and says so in its own result: an
// operator releasing a binding is deciding Syndra should stop claiming the
// account, not deciding anything about the account. The account keeps working
// for whoever is using it, and appears in the unmanaged inventory on the next
// read — which is exactly what it now is.
func (s *server) releaseAccount(req OperationRequest) (OperationResult, int, error) {
	unchecked := false
	binding, found, err := s.store.GetBinding(req.Subject)
	if err != nil {
		return OperationResult{}, http.StatusInternalServerError, err
	}
	if !found {
		// Already released. Reported as done rather than refused, for the same
		// reason a repeated adoption is: two operators on two screens must not
		// produce an error for the second one.
		return OperationResult{
			Operation: "account.release", Subject: req.Subject, Outcome: "succeeded",
			Detail: "No account was bound to this subject.",
		}, http.StatusOK, nil
	}
	// The account Syndra means, when it says (an If-Match precondition, RFC 9110 §13.1.1): a
	// person released and bound again since names a new account, which this release must not drop.
	if want, typed := req.Params["account_id"].(string); req.Params["account_id"] != nil && !typed {
		return OperationResult{}, http.StatusBadRequest, fmt.Errorf("account_id must be a string")
	} else if want != "" {
		// Only a binding whose own uid is a real account id answers it. A contract-1 binding's uid
		// may be a record key, and matching it to an account takes a NAS read: a release never
		// needs the NAS, so that one is released unchecked and the reply says so.
		if floor, ceiling := s.idRange(); !binding.ownsUID(floor, ceiling) {
			unchecked = true
		} else if accountID(binding.UID) != want {
			return OperationResult{}, http.StatusConflict, errors.New("This person's record on TrueNAS now names a different account " +
				"from the one Syndra meant, so nothing was released. Check again to see it as it is now.")
		}
	}
	if err := s.mutate(opCaller("account.release", req).on(binding.UID), "store.unbind", func() error {
		return s.store.DeleteBinding(req.Subject)
	}); errors.Is(err, errNotLogged) {
		return OperationResult{}, http.StatusInternalServerError, errNotLogged
	} else if err != nil {
		return OperationResult{}, http.StatusInternalServerError, errors.New("the binding could not be released")
	}
	// The account let go of, by id, so Syndra settling a release whose answer
	// was lost (GET /calls) forgets its copy only while the copy still names
	// this account, never one bound since under the same name. None for a
	// legacy binding, whose uid may be the NAS record key (boundAccount):
	// Syndra then compares the name.
	released := ""
	if floor, ceiling := s.idRange(); binding.ownsUID(floor, ceiling) {
		released = accountID(binding.UID)
	}
	detail := "Syndra no longer manages " + binding.Username +
		". Nothing on the target was changed — the account still exists and still works."
	if unchecked {
		detail += " This record predates account ids, so it was released without checking which account it named."
	}
	return OperationResult{
		Operation: "account.release", Subject: req.Subject, Outcome: "succeeded",
		AccountID: released, Detail: detail,
	}, http.StatusOK, nil
}

// rotatePassword mints a new credential, applies it, and returns nothing.
//
// The credential half of a revocation. Established SMB sessions survive until
// they reconnect — TrueNAS exposes no session-close method at all — which is
// why the operator surface must say so rather than implying immediacy.
func (s *server) rotatePassword(ctx context.Context, req OperationRequest) (OperationResult, int, error) {
	who := opCaller("password.rotate", req)
	r, status, err := s.operatedAccount(ctx, req.Subject, &who)
	if err != nil {
		return OperationResult{}, status, err
	}
	if err := refuseAdmin(r.Account, "sets its password"); err != nil {
		return OperationResult{}, http.StatusUnprocessableEntity, err
	}
	minted, err := mintCredential()
	if err != nil {
		return OperationResult{}, http.StatusInternalServerError, fmt.Errorf("could not mint a credential")
	}
	// `password_disabled` cleared here too, for the reason it is cleared in
	// setPassword: an update carrying only `password` is accepted and leaves
	// authentication disabled. A rotation deliberately does NOT touch `smb` —
	// it is the credential half of a revocation, and turning share access on
	// during one would be the opposite of what it is for.
	if err := s.send(ctx, who, "user.update", []any{r.Account.ID,
		map[string]any{"password": minted, "password_disabled": false}}, nil); err != nil {
		return OperationResult{}, statusFor(err), failedWrite(err, "rotation")
	}
	return OperationResult{
		Operation: "password.rotate", Subject: req.Subject, Outcome: "succeeded", Rotated: true,
		Detail: "A new credential was set on " + r.Account.Username +
			". Established sessions end when they next reconnect, not immediately.",
	}, http.StatusOK, nil
}

// mintCredential produces a value nobody ever sees.
//
// 32 bytes of crypto/rand, base64. It is applied and discarded — not returned,
// not logged, not stored — because the whole point of rotation as a revocation
// is that the old credential stops working and no new one is handed out.
func mintCredential() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// purgeAccount deletes, on a credential this add-on does not hold.
//
// The add-on's own TrueNAS identity has ACCOUNT_WRITE and SYSTEM_AUDIT_READ and
// deliberately not deletion, so a compromised add-on can misassign, disable and
// rotate but cannot delete an account on its own. The elevated key is held by
// the backend and injected into this single call — never stored here, never
// cached, and never reused for the session this add-on keeps open.
//
// The alternative, having an operator supply it at the moment of use, was
// rejected: it contradicts the rule that operators read target health without
// being handed target credentials, and it has no good source — either somebody
// types a personal admin password into a form, or a shared key lives in a
// password manager until it ends up in a browser.
func (s *server) purgeAccount(ctx context.Context, req OperationRequest) (OperationResult, int, error) {
	elevated, err := requireSecret(req.Params, "elevated_key")
	if err != nil {
		return OperationResult{}, http.StatusBadRequest, err
	}
	who := opCaller("account.purge", req)
	// Q12: the account to delete, read on the shared session, is held when any
	// function it was served through is changed: judged on the read itself,
	// the connection it was made on, not on the verdicts asked again later.
	read := withUnchecked(ctx)
	r, status, err := s.operatedAccount(read, req.Subject, &who)
	if err != nil {
		return OperationResult{}, status, err
	}
	if held := s.heldUnchecked(read); held != nil {
		return OperationResult{}, http.StatusServiceUnavailable, held
	}
	who = who.on(r.Account.UID)
	// Checked again here and not only at adoption. A binding can predate this
	// guard, or predate a key reissued against a different account, and this is
	// the one operation that cannot be undone.
	//
	if err := s.requireSelfKnown(); err != nil {
		return OperationResult{}, http.StatusUnprocessableEntity, err
	}
	// The account's name now, which is what the self check is about: the
	// binding's may be one it has since been renamed from.
	if err := s.refuseSelfAccount(r.Account.Username); err != nil {
		return OperationResult{}, http.StatusUnprocessableEntity, err
	}
	// A session of its own, closed immediately. Not the long-lived one: an
	// elevated credential must not outlive the single call it was injected for,
	// and reusing the shared session would leave a delete-capable connection
	// open for everything else this add-on does.
	client, err := dialBounded(ctx, func() (rpc, error) { return s.elevated(elevated) }, nasDialTimeout)
	if err != nil {
		return OperationResult{}, http.StatusBadGateway, fmt.Errorf("the elevated session could not be established")
	}
	defer client.Close()

	// user.delete is checked on the session that sends it, against its own
	// table (design-version-check §3.1): the shared key may not delete, so the
	// shared report never holds it. One connection cannot change version, so
	// the check and the delete need nothing between them. Missing here says
	// the pasted key may not delete.
	var listing map[string]json.RawMessage
	if err := callOnce(ctx, client, "core.get_methods", []any{"user"}, &listing); err != nil {
		return OperationResult{}, http.StatusServiceUnavailable,
			fmt.Errorf("%w: the elevated session's methods could not be read: %v", ErrNotSent, err)
	}
	if v := compat.Check(baselines, elevatedDeps, listing, nil).Verdict("user.delete"); v.State != compat.Unchanged {
		return OperationResult{}, http.StatusServiceUnavailable,
			&versionHeld{version: s.nas.Version(), functions: []string{"user.delete"}, verdict: v.State}
	}

	// Through the seam like every write, on its own session: callOnce, not send.
	if err := s.mutate(who, "user.delete", func() error {
		return callOnce(ctx, client, "user.delete", []any{r.Account.ID}, nil)
	}); err != nil {
		return OperationResult{}, statusFor(err), failedWrite(err, "deletion")
	}
	// The binding goes with the account. Leaving it would leave this add-on
	// claiming an account that no longer exists, and the next apply takes the
	// bound-but-absent path — which re-creates under the recorded name, because
	// that path exists for an account deleted BEHIND our back. A purge is not
	// that: we deleted it, on purpose, and it must not resurrect itself.
	detail := "Deleted " + r.Account.Username + "."
	if err := s.mutate(who, "store.unbind", func() error {
		return s.store.DeleteBinding(req.Subject)
	}); err != nil {
		logStoreFailure("binding", req.Subject, err)
		// Still succeeded, the account is gone; but the leftover is said, so it
		// is not discovered as an account that re-creates itself.
		detail += " The binding to this subject could not be removed and is still recorded; release it before the next apply."
	}
	return OperationResult{
		Operation: "account.purge", Subject: req.Subject, Outcome: "succeeded",
		Detail: detail,
	}, http.StatusOK, nil
}

// ActivityReport is SMB activity, and what it could not see
// (common/activity.json).
type ActivityReport struct {
	Events []ActivityEvent `json:"events"`
	// Uncovered names the shares that were not watching THIS member —
	// auditing switched off, or switched on and scoped past them by a watch or
	// ignore list. Without it an empty result reads as "no activity", which is
	// a different and much more reassuring statement than "we were not
	// watching".
	//
	// Named apart from health's `unaudited_shares` on purpose. That one asks
	// the target-level question — is auditing on at all — and this one asks
	// about one person, and a share can be audited and still be on this list.
	// One name over two questions is the defect this whole branch keeps
	// finding, and a wire field is the worst place to leave an instance of it.
	Uncovered []string `json:"uncovered"`
	// Truncated says older events exist than the newest activityLimit returned.
	Truncated bool `json:"truncated"`
	// Observed is when the audit log was read, set by readNow (fresh.go).
	Observed
}

// observed is a read result labelled with how fresh it is (fresh.go): a copy,
// so a kept result is never changed.
func (r ActivityReport) observed(o Observed) any { r.Observed = o; return &r }
func (r StorageStatus) observed(o Observed) any {
	r.Observed = o.with(r.placesSeen).with(r.quotaSeen)
	return &r
}

// activityLimit is how many events one activity.get returns.
const activityLimit = 200

type ActivityEvent struct {
	At      string `json:"at"`
	Event   string `json:"event"`
	Success bool   `json:"success"`
	// Resource is the share it happened on, named as Uncovered names them.
	Resource string `json:"resource,omitempty"`
	// Where it came from. Every row in a real SMB audit log carries one, and
	// without it a week of refusals is a week of refusals from nowhere — the
	// difference between "somebody's saved password is stale" and "somebody is
	// guessing".
	Address string `json:"address,omitempty"`
	// The target's own status token for the outcome, and ONLY a token.
	//
	// `NT_STATUS_NO_SUCH_USER` is what makes a refusal actionable, and it is a
	// constant rather than prose. The add-on's standing rule is that the
	// target's error TEXT never leaves this package, because the middleware
	// builds that text from a call whose parameters can include a member's
	// password. An audit status is a different thing, and it is admitted by a
	// check on its SHAPE rather than by trusting where it came from.
	Detail string `json:"detail,omitempty"`
}

// statusToken admits an audit status only if it is one.
//
// A whitelist of shape, not of values: a release that adds a new NTSTATUS keeps
// working, and a release that starts putting a sentence in this field does not.
func statusToken(s string) string {
	if s == "" || len(s) > 64 {
		return ""
	}
	for _, r := range s {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
			return ""
		}
	}
	return s
}

// smbActivity reads the audit log and says what it could not see.
func (s *server) smbActivity(ctx context.Context, req OperationRequest) (OperationResult, int, error) {
	// A read: resolved, never rewritten (operatedAccount).
	r, status, err := s.operatedAccount(ctx, req.Subject, nil)
	if err != nil {
		return OperationResult{}, status, err
	}

	// `message_timestamp` is an INTEGER — unix seconds — and this decoded it as
	// a string. `audit.query` therefore failed to unmarshal on every call, and
	// the operation answered "the audit log could not be read" every time it
	// was asked. It had never once succeeded against a real target. Measured on
	// TrueNAS-25.10.5, 2026-08-24.
	//
	// `event_data` is deliberately raw. Its shape varies by event type, and one
	// unexpected type anywhere inside it fails the WHOLE decode — which is
	// exactly how the timestamp took the operation down. What varies is decoded
	// separately and defensively; what does not is decoded here.
	var rows []auditRow
	// By the account's name NOW: the audit log is keyed by name (auditRow has
	// no uid), so an account renamed since it was bound is found under its
	// new name, and a conflict never reads the holder's log.
	filters := [][]any{{"username", "=", r.Account.Username}}
	// The lower bound, in the target's own units. The backend hands this over
	// as RFC3339 because that is what an HTTP caller writes; the column is an
	// integer, and a string compared against it is ACCEPTED and matches nothing
	// — a silently empty answer rather than a refusal, which is the worst of
	// the three outcomes available.
	if since, ok := req.Params["since"].(string); ok && strings.TrimSpace(since) != "" {
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(since))
		if err != nil {
			return OperationResult{}, http.StatusBadRequest,
				fmt.Errorf("since must be an RFC3339 timestamp")
		}
		filters = append(filters, []any{"message_timestamp", ">=", at.Unix()})
	}
	query := []any{
		map[string]any{
			"services":      []string{"SMB"},
			"query-filters": filters,
			"query-options": map[string]any{"limit": activityLimit + 1, "order_by": []string{"-message_timestamp"}},
		},
	}
	if err := s.nas.call(ctx, "audit.query", query, &rows); err != nil {
		if u := (*unexpectedReply)(nil); errors.As(err, &u) {
			return OperationResult{}, statusFor(err), u
		}
		return OperationResult{}, statusFor(err), fmt.Errorf("the audit log could not be read")
	}

	// One more than is returned asked for, so "exactly the limit" and "more
	// than the limit" can be told apart; the newest rows are the ones kept.
	report := ActivityReport{Events: make([]ActivityEvent, 0, len(rows)), Truncated: len(rows) > activityLimit}
	if report.Truncated {
		rows = rows[:activityLimit]
	}
	// With the shares unread, no service is a known share, so no event names
	// one: an empty resource, never a name the add-on cannot place.
	shares, _ := s.enabledShares(ctx)
	for _, r := range rows {
		report.Events = append(report.Events, ActivityEvent{
			At:       time.Unix(r.Timestamp, 0).UTC().Format(time.RFC3339),
			Event:    r.Event,
			Success:  r.Success,
			Address:  r.Address,
			Resource: r.share(shares),
			Detail:   eventDetail(r.EventData),
		})
	}
	// Reported whether or not there were events, because the case that matters
	// is the empty one.
	if blind, err := s.sharesNotWatching(ctx, r.Account.Username); err != nil {
		report.Uncovered = []string{"(the audit coverage of the shares could not be read, so coverage is unknown)"}
	} else {
		report.Uncovered = append([]string{}, blind...)
	}

	return OperationResult{
		Operation: "activity.get", Subject: req.Subject, Outcome: "succeeded",
		Result: &report,
	}, http.StatusOK, nil
}

// auditRow is one `audit.query` row as this add-on reads it (the keys in
// addons/contract/truenas_observed.json): activity.get reads its event, and
// the statistics collector its sessions.
type auditRow struct {
	Timestamp int64  `json:"message_timestamp"`
	Event     string `json:"event"`
	Success   bool   `json:"success"`
	Address   string `json:"address"`
	Username  string `json:"username"`
	// Session and AuditID are null on a row that has none.
	Session   *string         `json:"session"`
	AuditID   *string         `json:"audit_id"`
	EventData json.RawMessage `json:"event_data"`
	// ServiceData says what an SMB event connected to (`service`, Samba's
	// word for a share; share says whether it is one). Null, or a null
	// service, on an event that connected to nothing.
	ServiceData *struct {
		Service *string `json:"service"`
	} `json:"service_data"`
}

// share is the share a row's event is on: its service, only when that is a
// known enabled share (enabledShares), else "". Samba's service is what the
// client connected to, and on a [homes]-style share that is the member's own
// username, which is never passed on as a share. The one rule, for
// activity.get and the collector alike.
func (r auditRow) share(shares []smbShare) string {
	for _, sh := range shares {
		if r.ServiceData != nil && r.ServiceData.Service != nil && sh.Name == *r.ServiceData.Service {
			return sh.Name
		}
	}
	return ""
}

// decodeAnswer refuses an answer that is absent as well as one that is wrong.
//
// `json.Unmarshal` accepts a bare `null` into ANY destination, reports no
// error, and leaves it zeroed. A source answering null would therefore have
// been recorded as read-and-empty, which on the health surface is "no alerts"
// and "no pools" — the two most reassuring things it can say, arrived at
// without reading anything. A key missing, or null where its field cannot
// hold one, is the same reassurance one level down, so the rest is the strict
// decode every reply takes (compat.Require, design-version-check §5).
func decodeAnswer(raw json.RawMessage, into any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return fmt.Errorf("the target answered nothing")
	}
	return compat.Require(trimmed, into)
}

// eventDetail pulls the result out of a payload whose shape changes with the
// event type. The share is not in it: it is the row's service_data.service,
// read by auditRow.share for activity.get and the collector alike.
//
// Decoded separately from the row so a surprise in here costs one field rather
// than the whole read.
func eventDetail(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var data struct {
		Result struct {
			Parsed string `json:"value_parsed"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return ""
	}
	return statusToken(data.Result.Parsed)
}

// shareAudit is one share's audit settings.
//
// SMB auditing is per share AND per group. `enable` only says the feature is
// switched on; `watch_list` narrows it to named groups and `ignore_list`
// excludes them. Both hold group NAMES — `sharing.smb.update` refuses an entry
// that is not an SMB group by name, which is how their contents were learned.
type shareAudit struct {
	Name       string
	Enabled    bool
	WatchList  []string
	IgnoreList []string
}

// watches answers whether this share's auditing would record ONE account.
//
// A non-empty watch list is an allowlist: nobody outside it is recorded. The
// ignore list excludes, and excluding wins — a group named on both lists is a
// misconfiguration, and the safe reading of one is "not recorded", because the
// failure this whole surface exists to prevent is claiming coverage that is
// not there.
func (sh shareAudit) watches(memberOf map[string]bool) bool {
	if !sh.Enabled {
		return false
	}
	for _, group := range sh.IgnoreList {
		if memberOf[group] {
			return false
		}
	}
	if len(sh.WatchList) == 0 {
		return true
	}
	for _, group := range sh.WatchList {
		if memberOf[group] {
			return true
		}
	}
	return false
}

// smbAuditRow is one `sharing.smb.query` row, as readShareAudit selects it.
type smbAuditRow struct {
	Name  string `json:"name"`
	Audit struct {
		Enable     bool     `json:"enable"`
		WatchList  []string `json:"watch_list"`
		IgnoreList []string `json:"ignore_list"`
	} `json:"audit"`
}

// readShareAudit reads every SMB share's audit settings.
func (s *server) readShareAudit(ctx context.Context) ([]shareAudit, error) {
	var shares []smbAuditRow
	if err := s.nas.call(ctx, "sharing.smb.query", []any{[]any{}, map[string]any{"select": []string{"name", "audit"}}}, &shares); err != nil {
		return nil, err
	}
	out := make([]shareAudit, 0, len(shares))
	for _, sh := range shares {
		if !s.considers(sh.Name) {
			continue
		}
		out = append(out, shareAudit{
			Name: sh.Name, Enabled: sh.Audit.Enable,
			WatchList: sh.Audit.WatchList, IgnoreList: sh.Audit.IgnoreList,
		})
	}
	return out, nil
}

// unauditedShares lists shares with auditing switched off.
//
// The TARGET-level question, with no member in it: the health card asks it
// about the deployment, not about anybody. `sharesNotWatching` is the
// member-level one and answers differently — a share can be switched on and
// still record nothing for a given person.
func (s *server) unauditedShares(ctx context.Context) ([]string, error) {
	shares, err := s.readShareAudit(ctx)
	if err != nil {
		return nil, err
	}
	var off []string
	for _, sh := range shares {
		if !sh.Enabled {
			off = append(off, sh.Name)
		}
	}
	return off, nil
}

// sharesNotWatching lists the shares whose auditing would record nothing for
// one account.
//
// This used to read `enable` alone, which was right until auditing was
// switched on. A share scoped by `watch_list` to groups the member is not in
// is enabled, records nothing about them, and was reported as covered — so an
// empty activity report read as "this member did nothing" when it meant
// "nobody was watching this member". That is the one distinction the field
// exists to make, and it was inverted the moment the setting it depends on
// stopped being uniformly off.
func (s *server) sharesNotWatching(ctx context.Context, username string) ([]string, error) {
	shares, err := s.readShareAudit(ctx)
	if err != nil {
		return nil, err
	}
	memberOf, err := s.groupsOf(ctx, username)
	if err != nil {
		return nil, err
	}
	var blind []string
	for _, sh := range shares {
		if !sh.watches(memberOf) {
			blind = append(blind, sh.Name)
		}
	}
	return blind, nil
}

// TargetHealth is the operator's view of the NAS itself.
//
// Every field is optional and each carries its own error, because this composes
// four independent reads and one of them failing tells an operator nothing about
// the other three — which are usually the ones that would have explained it.
//
// SHAPED, not forwarded. These four reads answer with several kilobytes each,
// including the chassis serial, the license blob and the full pool topology.
// Passing them through would put TrueNAS's schema in the backend and in the
// browser — the boundary this add-on exists to hold — and would ship hardware
// identifiers to answer questions nobody asked. What survives is what an
// operator looking at a target page needs and nothing else.
type TargetHealth struct {
	System   *SystemInfo    `json:"system,omitempty"`
	Alerts   []TargetAlert  `json:"alerts,omitempty"`
	Pools    []PoolStatus   `json:"pools,omitempty"`
	Services []ServiceState `json:"services,omitempty"`
	// Degraded names the sources that could not be read, so a partial answer
	// says which part is missing rather than looking whole.
	Degraded []string `json:"degraded,omitempty"`
}

// SystemInfo is the target identifying itself, minus the parts that identify
// the hardware. Serial, license and manufacturer are deliberately dropped.
type SystemInfo struct {
	Hostname      string  `json:"hostname,omitempty"`
	Version       string  `json:"version,omitempty"`
	UptimeSeconds float64 `json:"uptime_seconds,omitempty"`
}

// TargetAlert is one of the NAS's own alerts.
//
// The text is the alert's `formatted` field with markup removed. It is the
// target's own prose, which everywhere else in this package is refused — the
// rule exists because middleware ERROR text is built from a call whose
// parameters can include a member's password. An alert is the opposite case:
// it is written to be read by an operator, it is the entire value of the read,
// and it never sees a request's parameters. What it does carry is HTML, so the
// markup is stripped here rather than trusted to whatever renders it.
type TargetAlert struct {
	Level     string `json:"level"`
	Class     string `json:"klass,omitempty"`
	Text      string `json:"text"`
	At        string `json:"at,omitempty"`
	Dismissed bool   `json:"dismissed"`
}

// PoolStatus is one pool's health and how full it is.
type PoolStatus struct {
	Name           string `json:"name"`
	Status         string `json:"status"`
	Healthy        bool   `json:"healthy"`
	Warning        bool   `json:"warning"`
	FreeBytes      int64  `json:"free_bytes"`
	AllocatedBytes int64  `json:"allocated_bytes"`
	SizeBytes      int64  `json:"size_bytes"`
}

// ServiceState is one service, running or not, and whether it starts on boot.
//
// `cifs` stopped is the single most likely explanation for "my drive vanished",
// and it is invisible from every other read this add-on makes.
type ServiceState struct {
	Service string `json:"service"`
	State   string `json:"state"`
	Enabled bool   `json:"enable"`
}

// The four health sources' replies, as targetHealth reads them. A pool's
// sizes are null while it cannot report them (an offline pool).
type (
	nasSystemInfo struct {
		Hostname      string  `json:"hostname"`
		Version       string  `json:"version"`
		UptimeSeconds float64 `json:"uptime_seconds"`
	}
	nasAlert struct {
		Level     string  `json:"level"`
		Klass     string  `json:"klass"`
		Formatted *string `json:"formatted"`
		Text      *string `json:"text"`
		Dismissed bool    `json:"dismissed"`
		Datetime  epochMs `json:"datetime"`
	}
	nasPool struct {
		Name      string `json:"name"`
		Status    string `json:"status"`
		Healthy   bool   `json:"healthy"`
		Warning   bool   `json:"warning"`
		Free      *int64 `json:"free"`
		Allocated *int64 `json:"allocated"`
		Size      *int64 `json:"size"`
	}
	nasService struct {
		Service string `json:"service"`
		State   string `json:"state"`
		Enable  bool   `json:"enable"`
	}
)

// targetHealth composes four sources and degrades per source.
func (s *server) targetHealth(ctx context.Context, req OperationRequest) (OperationResult, int, error) {
	h := TargetHealth{}
	sources := []struct {
		name   string
		method string
		params any
		decode func(json.RawMessage) error
	}{
		{"system", "system.info", []any{}, func(raw json.RawMessage) error {
			var in nasSystemInfo
			if err := decodeAnswer(raw, &in); err != nil {
				return err
			}
			h.System = &SystemInfo{Hostname: in.Hostname, Version: in.Version, UptimeSeconds: in.UptimeSeconds}
			return nil
		}},
		{"alerts", "alert.list", []any{}, func(raw json.RawMessage) error {
			var in []nasAlert
			if err := decodeAnswer(raw, &in); err != nil {
				return err
			}
			h.Alerts = make([]TargetAlert, 0, len(in))
			for _, a := range in {
				body := ""
				if a.Formatted != nil {
					body = *a.Formatted
				} else if a.Text != nil {
					body = *a.Text
				}
				h.Alerts = append(h.Alerts, TargetAlert{
					Level: a.Level, Class: a.Klass, Text: stripMarkup(body),
					At: a.Datetime.RFC3339(), Dismissed: a.Dismissed,
				})
			}
			return nil
		}},
		{"pools", "pool.query", []any{}, func(raw json.RawMessage) error {
			var in []nasPool
			if err := decodeAnswer(raw, &in); err != nil {
				return err
			}
			h.Pools = make([]PoolStatus, 0, len(in))
			for _, p := range in {
				h.Pools = append(h.Pools, PoolStatus{
					Name: p.Name, Status: p.Status, Healthy: p.Healthy, Warning: p.Warning,
					FreeBytes: orZero(p.Free), AllocatedBytes: orZero(p.Allocated), SizeBytes: orZero(p.Size),
				})
			}
			return nil
		}},
		{"services", "service.query", []any{}, func(raw json.RawMessage) error {
			var in []nasService
			if err := decodeAnswer(raw, &in); err != nil {
				return err
			}
			h.Services = make([]ServiceState, 0, len(in))
			for _, sv := range in {
				h.Services = append(h.Services, ServiceState{Service: sv.Service, State: sv.State, Enabled: sv.Enable})
			}
			return nil
		}},
	}
	var unreached []error // the sources the NAS gave no answer for
	for _, source := range sources {
		var raw json.RawMessage
		if err := s.nas.call(ctx, source.method, source.params, &raw); err != nil {
			h.Degraded = append(h.Degraded, source.name)
			if errors.Is(err, ErrTargetUnreachable) {
				unreached = append(unreached, err)
			}
			continue
		}
		// A source that ANSWERED and could not be understood is degraded too.
		// Discarding the decode error left the field absent and the source
		// unnamed, which the surface renders as "nothing raised" — the
		// reassuring answer, produced by a schema change nobody had noticed.
		if err := source.decode(raw); err != nil {
			h.Degraded = append(h.Degraded, source.name)
		}
	}
	// Every source failing is an unreachable target, not a health report with
	// four holes in it — the distinction an operator needs is "the NAS is down"
	// rather than "four things are wrong with it". Counted against the table
	// rather than against a literal, so adding a fifth source cannot quietly
	// turn this into a check that never fires.
	//
	// With no answer from any source it is a read with nothing to serve, as
	// /subjects answers it (§4, §13.1): TARGET_UNREACHABLE when no request
	// reached the NAS, NO_CURRENT_READ when one went out and got no answer.
	if len(unreached) == len(sources) {
		for _, err := range unreached {
			if !errors.Is(err, ErrNotSent) {
				return OperationResult{}, http.StatusServiceUnavailable, err
			}
		}
		return OperationResult{}, http.StatusServiceUnavailable, unreached[0]
	}
	if len(h.Degraded) == len(sources) {
		return OperationResult{}, http.StatusServiceUnavailable, fmt.Errorf("the target answered none of the health reads")
	}
	return OperationResult{
		Operation: "health.get", Subject: req.Subject, Outcome: "succeeded", Result: &h,
	}, http.StatusOK, nil
}

// epochMs decodes TrueNAS's `{"$date": 1787077600000}` timestamp wrapper.
//
// Its own type because the same wrapper appears on several reads and because a
// plain int64 field would silently decode to zero against it — the shape of the
// defect that kept `activity.get` broken for its whole life.
//
// It decodes itself, strictly: the wrapper is how the wire carries a datetime,
// not how the method's schema declares one, so the version check keeps only
// the field's own type (compat: a json.Unmarshaler is not descended) and the
// wrapper is held here.
type epochMs struct {
	Date int64 `json:"$date"`
}

func (e *epochMs) UnmarshalJSON(b []byte) error {
	var w struct {
		Date *int64 `json:"$date"`
	}
	if err := json.Unmarshal(b, &w); err != nil || w.Date == nil {
		return errors.New(`not a {"$date": milliseconds} timestamp`)
	}
	e.Date = *w.Date
	return nil
}

func (e epochMs) RFC3339() string {
	if e.Date == 0 {
		return ""
	}
	return time.UnixMilli(e.Date).UTC().Format(time.RFC3339)
}

// stripMarkup turns an alert's HTML into the sentence it was trying to be.
//
// TrueNAS writes alerts with `<br>` in them. Removing the markup here means no
// consumer is ever handed something it might be tempted to render as HTML, and
// the add-on stays the only place that knows the target emits any.
func stripMarkup(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '<':
			depth++
			// A tag boundary is a word boundary: `a<br>b` is two words.
			if b.Len() > 0 && !strings.HasSuffix(b.String(), " ") {
				b.WriteByte(' ')
			}
		case r == '>':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// requireSecret pulls a declared secret parameter out of the request.
//
// The refusal names the PARAMETER and never the value, and never says anything
// about the value's shape either: an error string is logged, returned, and
// captured in traces, and "must be at least 8 characters" is a fact about a
// password somebody submitted.
func requireSecret(params map[string]any, name string) (string, error) {
	raw, present := params[name]
	if !present {
		return "", fmt.Errorf("%s is required", name)
	}
	value, ok := raw.(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}

// errSelfUnknown refuses adopt and purge while the add-on does not yet know its
// own account (readSelf): either could otherwise bind or delete the account
// Syndra itself signs in with. Nothing was done, so it is a 4xx
// (OPERATION_FAILED, 422): certain, and its sentence reaches the operator.
var errSelfUnknown = errors.New("this add-on can't check yet whether that account is its own on the NAS, so nothing was done; try again shortly")

// requireSelfKnown is the one guard for the operations that bind or delete an
// existing account: until auth.me has named the add-on's own account, any
// account might be it, so they fail closed.
func (s *server) requireSelfKnown() error {
	if _, _, known := s.nas.Self(); !known {
		return errSelfUnknown
	}
	return nil
}

// noAdoptableAccount is adopt's miss, said once for the first adoption and a
// repeat whose account has gone.
func noAdoptableAccount(username string) error {
	return fmt.Errorf("the target has no adoptable account named %s (system accounts are never adoptable)", username)
}

// adoptAccount binds an account the target already holds to a subject.
//
// The one entry point for it, reached from two places: the unmanaged inventory
// an operator browses, and the binding conflict an apply halts on. Design §11
// requires them to leave identical state, and the way to guarantee that is for
// there to be one action rather than two that agree today.
//
// A subject already bound is refused, with one exception: a binding that names
// no account because the account being adopted took its name or number (a
// recorded name_held or number_held conflict the add-on reports as adoptable)
// moves to that account, judged again over one read before it is written. That
// is "It's theirs: adopt it" on the binding conflict (owner ruling 17 Nov 2026).
// params.account_id, when sent, must still be the account's: the one shown.
//
// It writes a binding and touches the account itself in no way at all. Whatever
// groups, lock state and SMB flag it already has stay exactly as they are until
// the next convergence, which is the operator's next decision and not this one's
// side effect — an adoption that also converged would apply a diff nobody was
// shown, on an account whose contents nobody has looked at yet.
func (s *server) adoptAccount(ctx context.Context, req OperationRequest) (OperationResult, int, error) {
	username, _ := req.Params["username"].(string)
	username = strings.TrimSpace(username)
	if username == "" {
		return OperationResult{}, http.StatusBadRequest, fmt.Errorf("no account named")
	}
	// Before the lookup, not after. The account exists and would resolve
	// perfectly well; the reason it is not on offer has nothing to do with
	// whether it can be found. And fail closed: until auth.me has named the
	// add-on's own account, any account might be it.
	if err := s.requireSelfKnown(); err != nil {
		return OperationResult{}, http.StatusUnprocessableEntity, err
	}
	if err := s.refuseSelfAccount(username); err != nil {
		return OperationResult{}, http.StatusUnprocessableEntity, err
	}
	// The account the operator was shown, when the caller names it (an If-Match precondition,
	// RFC 9110 §13.1.1): a name can be handed to a new account, so the name alone does not say
	// the account is still the one that was looked at.
	want, typed := req.Params["account_id"].(string)
	if req.Params["account_id"] != nil && !typed {
		return OperationResult{}, http.StatusBadRequest, fmt.Errorf("account_id must be a string")
	}
	shown := func(a *Subject) error {
		if want == "" || accountID(a.UID) == want {
			return nil
		}
		return fmt.Errorf("%s on TrueNAS is no longer the account you were shown. Check again to see it as it is now.", username)
	}

	// Already bound to this subject: reported as done rather than refused. The
	// dedup store makes a replay return the original answer, and this covers the
	// other repeat — an operator adopting the same account twice from two
	// screens — without a second mutation.
	moving := false
	if existing, bound, err := s.store.GetBinding(req.Subject); err != nil {
		// The module's mapping, as every operation answers an unreadable binding.
		status, refusal := liveRefusal(unreadable(err))
		return OperationResult{}, status, refusal
	} else if bound {
		who := opCaller("account.adopt", req)
		r, _, err := s.resolveLive(ctx, req.Subject, &who)
		if err != nil {
			status, refusal := liveRefusal(err)
			return OperationResult{}, status, refusal
		}
		switch {
		case r.Conflict != nil && r.Conflict.recorded && r.Conflict.Username == username:
			// The account now holding this person's recorded name or number, named as theirs:
			// the binding moves to it (owner ruling 17 Nov 2026). Judged again below, over one
			// read with every other binding, before anything is written. Only with the account the
			// operator was shown: the name alone may have gone to another account since.
			if want == "" {
				return OperationResult{}, http.StatusConflict, fmt.Errorf("Moving this person to %s needs the account you were shown, "+
					"so that a name given to another account since is never adopted. Adopt it from the conflict under Waiting on you.", username)
			}
			moving = true
		case existing.Username == username:
			// A repeat only while the binding still names an account
			// (resolveLive). When another account now holds its name or number
			// (a conflict), "already bound" would answer done and leave the
			// apply blocked for ever: refused, and the operator releases first.
			if r.Conflict != nil {
				return OperationResult{}, http.StatusConflict, conflictRefusal(r.Conflict)
			}
			found := r.Account
			if found == nil {
				// Bound, and the account is gone: not "already bound", which
				// would answer done for nothing, but the miss any adopt is.
				return OperationResult{}, http.StatusNotFound, noAdoptableAccount(username)
			}
			if err := shown(found); err != nil {
				return OperationResult{}, http.StatusConflict, err
			}
			return OperationResult{
				Operation: "account.adopt", Subject: req.Subject, Outcome: "succeeded",
				// The uid travels on the repeat too. Without it the second
				// adoption would hand the backend a zero and overwrite a
				// binding that was correct with one that is not — the repeat
				// path making the state worse than the first attempt left it.
				// The account found, as apply answers it: a binding kept
				// without its uid (contract 1) stores a record key, and one
				// outside the add-on's range is never rewritten.
				AccountID: accountID(found.UID),
				Detail:    fmt.Sprintf("%s was already bound to this subject.", username),
			}, http.StatusOK, nil
		default:
			// Rebinding is not adoption. The subject already has an account here,
			// and moving them to another one abandons the first — its home
			// directory, its ACL entries, its shares — with nothing recording that
			// it was ever theirs. (A binding that names no account because this
			// very account took its name or number is the one move, above.)
			return OperationResult{}, http.StatusConflict,
				fmt.Errorf("this subject is already bound to %s", existing.Username)
		}
	}

	// Read from the target rather than trusted from the request. The inventory
	// the operator was looking at is a snapshot, and an account deleted or
	// renamed since would otherwise be bound by name to nothing.
	snap, err := s.readSubjects(ctx)
	if err != nil {
		return OperationResult{}, statusFor(err), err
	}
	var account *Subject
	for i := range snap.Subjects {
		if snap.Subjects[i].Username == username {
			account = &snap.Subjects[i]
			break
		}
	}
	if account == nil {
		// "No such account" covers two cases and says both, because the second
		// one is a refusal rather than a miss: the snapshot excludes the
		// operating system's own accounts, so `root` reaches here exactly as a
		// misspelling does — and an operator who typed `root` deliberately is
		// owed the reason rather than a puzzle.
		return OperationResult{}, http.StatusNotFound, noAdoptableAccount(username)
	}
	if err := shown(account); err != nil {
		return OperationResult{}, http.StatusConflict, err
	}
	if err := refuseAdmin(account, "adopts it"); err != nil {
		return OperationResult{}, http.StatusUnprocessableEntity, err
	}
	// Somebody else's, by the one rule over this same read (attribution.bound, accountBound's):
	// a binding that names the account by its name or by its number after a rename, or two that
	// do. Refused rather than moved: this is the mistake the whole "adoption is an operator
	// decision" rule exists to prevent, and making it recoverable by rebinding would make it
	// silent. BindIfFree still holds the name against a binding whose account is gone.
	at, err := s.attribute(snap.Subjects)
	if err != nil {
		return OperationResult{}, http.StatusInternalServerError, unreadable(err)
	}
	if at.bound(account.UID) {
		if owner, one := at.bindingOf[account.UID]; one {
			return OperationResult{}, http.StatusConflict,
				fmt.Errorf("%s is already bound to another subject (%s)", username, owner.SubjectID)
		}
		return OperationResult{}, http.StatusConflict, fmt.Errorf("%s is already bound to two other subjects", username)
	}
	if moving {
		// A move stands only while this same read still says it: the person's binding names no
		// account because this one holds its name or number, and it is adoptable (attributeOver).
		// Anything else changed since the operator looked, and is refused as stale, never moved.
		if c := at.bySubject[req.Subject].Conflict; c == nil || !c.recorded || c.Username != username || !c.Adoptable {
			return OperationResult{}, http.StatusConflict,
				fmt.Errorf("%s can no longer be adopted for this person: TrueNAS changed since it was checked. Check again to see it as it is now.", username)
		}
	}

	if err := s.mutate(opCaller("account.adopt", req).on(account.UID), "store.bind", func() error {
		return s.store.BindIfFree(Binding{
			SubjectID: req.Subject, Username: account.Username, UID: account.UID, UIDKind: uidKindAccount,
			// Who decided it. An adoption that turns out to be wrong hands
			// somebody else's data to a member, and the actor is the first
			// thing asked for.
			BoundBy: req.Actor,
		})
	}); err != nil {
		// Taken since the check above: the same refusal, not a 500.
		var bound ErrUsernameBound
		if errors.As(err, &bound) {
			return OperationResult{}, http.StatusConflict, err
		}
		return OperationResult{}, http.StatusInternalServerError, err
	}
	return OperationResult{
		Operation: "account.adopt", Subject: req.Subject, Outcome: "succeeded",
		AccountID: accountID(account.UID),
		Detail:    fmt.Sprintf("%s is now bound to this subject. Nothing on the account was changed.", account.Username),
	}, http.StatusOK, nil
}
