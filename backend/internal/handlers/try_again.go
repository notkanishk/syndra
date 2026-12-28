package handlers

import (
	"errors"
	"net/http"

	"syndra/internal/services"
)

// tryAgainConfirmation is the question Try again asks (copy guide §19).
const tryAgainConfirmation = "Send one change to see if it works now? Syndra sends one waiting change and nothing else."

// retryRefused is Syndra's 409 when the add-on gave no sentence (copy guide §19).
const retryRefused = "Nothing was sent. What Syndra stopped has changed since this page was read, so there was nothing to try. Press Read again."

type tryAgainRequest struct {
	// Subject names the pressed record: a subject has at most one per
	// function (design-version-check §12.3).
	Subject string `json:"subject"`
	// SeenAt is that record's seen_at as the page read it, an If-Match (RFC
	// 9110 §13.1.1), compared as the exact string the add-on sent.
	SeenAt    string `json:"seen_at"`
	Confirmed bool   `json:"confirmed"`
}

// handleTryAgain is Try again on a function the add-on stopped after it
// misbehaved (design-version-check §12.5): confirmation first, then
// services.TryAgain. Every ending is 200; the only refusals are 422
// CONFIRMATION_REQUIRED and 409 RETRY_REFUSED, beside what every route
// answers: 400 at strict decoding (or no subject or seen_at), 404 for a
// target not registered, and 500 RETRY_FAILED for a fault of Syndra's own.
func handleTryAgain(w http.ResponseWriter, r *http.Request) {
	var req tryAgainRequest
	if err := decodeJSONStrict(r.Body, &req); err != nil {
		jsonValidationErrorResponse(w, "Invalid JSON payload", map[string]string{"body": err.Error()})
		return
	}
	// The pressed record's key, refused here: before the lock and any read.
	if req.Subject == "" || req.SeenAt == "" {
		jsonValidationErrorResponse(w, "Invalid JSON payload", map[string]string{"body": "subject and seen_at are required"})
		return
	}
	if !req.Confirmed {
		jsonErrorResponse(w, http.StatusUnprocessableEntity, "CONFIRMATION_REQUIRED", tryAgainConfirmation)
		return
	}
	answer, err := svcTryAgain(r.Context(), r.PathValue("target"), r.PathValue("function"), req.Subject, req.SeenAt, resolveActor(r, ""))
	var refused *services.RetryRefused
	switch {
	case errors.As(err, &refused):
		msg := refused.Detail
		if msg == "" {
			msg = retryRefused
		}
		jsonErrorResponse(w, http.StatusConflict, "RETRY_REFUSED", msg)
	case err != nil:
		writeOperationError(w, err, "RETRY_FAILED", tryAgainConfirmation)
	default:
		jsonResponse(w, http.StatusOK, answer)
	}
}
