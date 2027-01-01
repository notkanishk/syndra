package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"syndra/internal/auth"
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

// The catalog handler tells the service who is reading, so a member's reply is
// shaped for a member (backend-invariants-guarded 4.3). The shape itself is the
// service test's.
func TestGetCatalog_TellsTheServiceWhoIsReading(t *testing.T) {
	t.Setenv("ZITADEL_DOMAIN", "example.zitadel.cloud")
	orig := svcCatalog
	t.Cleanup(func() { svcCatalog = orig })
	var asked []bool
	svcCatalog = func(_ context.Context, operator bool) (models.CatalogResponse, error) {
		asked = append(asked, operator)
		return models.CatalogResponse{}, nil
	}
	member := memberContext(httptest.NewRequest(http.MethodGet, "/api/v1/catalog", nil), "rey_student")
	operator := httptest.NewRequest(http.MethodGet, "/api/v1/catalog", nil)
	operator = operator.WithContext(withPrincipal(operator.Context(), &auth.Principal{
		Subject:      "becky_lynch",
		ProjectRoles: map[string]struct{}{"admin": {}},
	}))
	for _, r := range []*http.Request{member, operator} {
		rr := httptest.NewRecorder()
		handleGetCatalog(rr, r)
		if rr.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
		}
	}
	if len(asked) != 2 || asked[0] || !asked[1] {
		t.Fatalf("want the service asked for a member then an operator ([false true]), got %v", asked)
	}
}

// The apps handler tells the service who is reading, as the catalog's does
// (backend-invariants-guarded 4.8). The shape itself is the service test's.
func TestGetApplications_TellsTheServiceWhoIsReading(t *testing.T) {
	t.Setenv("ZITADEL_DOMAIN", "example.zitadel.cloud")
	orig := svcApplications
	t.Cleanup(func() { svcApplications = orig })
	var asked []bool
	svcApplications = func(_ context.Context, operator bool) (any, error) {
		asked = append(asked, operator)
		return []any{}, nil
	}
	member := memberContext(httptest.NewRequest(http.MethodGet, "/api/v1/applications", nil), "rey_student")
	operator := httptest.NewRequest(http.MethodGet, "/api/v1/applications", nil)
	operator = operator.WithContext(withPrincipal(operator.Context(), &auth.Principal{
		Subject:      "becky_lynch",
		ProjectRoles: map[string]struct{}{"admin": {}},
	}))
	for _, r := range []*http.Request{member, operator} {
		rr := httptest.NewRecorder()
		handleGetApplications(rr, r)
		if rr.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
		}
	}
	if len(asked) != 2 || asked[0] || !asked[1] {
		t.Fatalf("want the service asked for a member then an operator ([false true]), got %v", asked)
	}
}
