package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"syndra/internal/directory"
	"syndra/internal/models"
)

// failingDirectory answers every lookup with an error that is not "no such user".
type failingDirectory struct{ stubDirectory }

func (*failingDirectory) FindUser(context.Context, string) (models.UserProfile, bool, error) {
	return models.UserProfile{}, false, errors.New("directory: get user: connection reset")
}

func getUserAccess(t *testing.T, src directory.Source, id string) *httptest.ResponseRecorder {
	t.Helper()
	orig := directory.Default
	directory.Default = src
	t.Cleanup(func() { directory.Default = orig })
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/"+id+"/access", nil)
	req.SetPathValue("id", id)
	rr := httptest.NewRecorder()
	handleGetUserAccess(rr, req)
	return rr
}

// My access says "Zitadel has no account for you" on a 404, so a 404 must mean
// exactly that: Zitadel has no account with this id.
func TestHandleGetUserAccess_NoAccountInZitadelIs404(t *testing.T) {
	rr := getUserAccess(t, &stubDirectory{users: map[string]models.UserProfile{}}, "ghost")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("a person Zitadel has no account for: want 404, got %d (%s)", rr.Code, rr.Body.String())
	}
}

// Any other failure is Syndra failing to read, never "no such person".
func TestHandleGetUserAccess_AFailedReadIsNot404(t *testing.T) {
	rr := getUserAccess(t, &failingDirectory{}, "u1")
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("a failed read: want 500, got %d (%s)", rr.Code, rr.Body.String())
	}
}

// The catalog handler tells the service who is reading: a member's reply names
// people and carries none of their emails (backend-invariants-guarded 4.3).
func TestGetCatalog_AMemberGetsNamesNotEmails(t *testing.T) {
	orig := directory.Default
	directory.Default = directory.NewDemoSource()
	t.Cleanup(func() { directory.Default = orig })
	t.Setenv("ZITADEL_DOMAIN", "example.zitadel.cloud")
	rr := httptest.NewRecorder()
	handleGetCatalog(rr, memberContext(httptest.NewRequest(http.MethodGet, "/api/v1/catalog", nil), "rey_student"))
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
	}
	if body := rr.Body.String(); !strings.Contains(body, "Becky Lynch") || strings.Contains(body, "@makerspace.local") {
		t.Fatalf("a member's catalog names people and carries no email: %s", body)
	}
}
