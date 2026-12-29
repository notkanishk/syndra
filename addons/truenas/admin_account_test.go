package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An account that can administer the NAS is never handed to a member (security review,
// 29 Dec 2026): adopted, the member's password.set would make them its administrator.
// Administering is TrueNAS's own word for it, a role from any privilege
// (builtin_administrators' FULL_ADMIN among them), or sudo of the account's own.

var adminRows = map[string]string{
	"a role":           `"roles":["FULL_ADMIN"]`,
	"a read-only role": `"roles":["READONLY_ADMIN"]`,
	"sudo":             `"sudo_commands":["ALL"]`,
	"sudo, no passwd":  `"sudo_commands_nopasswd":["/usr/bin/ls"]`,
}

func adminUser(name, fact string) string {
	return `[{"username":"` + name + `","id":11,"uid":3005,"locked":false,"smb":false,"groups":[],` + fact + `}]`
}

func TestAnAdministratorsAccountIsNeverAdopted(t *testing.T) {
	for what, fact := range adminRows {
		t.Run(what, func(t *testing.T) {
			s, m := applyServer(t, adminUser("hunter", fact))
			_, status, err := s.adoptAccount(t.Context(), OperationRequest{
				Subject: "sub-1", Params: map[string]any{"username": "hunter"},
			})
			if status != http.StatusUnprocessableEntity || err == nil || !strings.Contains(err.Error(), "can administer TrueNAS") {
				t.Fatalf("want 422 saying why, got %d %v", status, err)
			}
			if _, bound, _ := s.store.GetBinding("sub-1"); bound || len(m.updates) != 0 {
				t.Fatal("a refused adoption bound or wrote something")
			}
		})
	}
	// Not vacuous: the same row with no role and no sudo is adoptable.
	s, _ := applyServer(t, adminUser("hunter", `"roles":[],"sudo_commands":[],"sudo_commands_nopasswd":[]`))
	if _, status, err := s.adoptAccount(t.Context(), OperationRequest{
		Subject: "sub-1", Params: map[string]any{"username": "hunter"},
	}); err != nil {
		t.Fatalf("a member's account was refused: %d %v", status, err)
	}
}

// A binding made before this guard, or an account made an administrator since it was
// bound: neither the member's password.set nor the operator's rotation writes its password.
func TestAnAdministratorsPasswordIsNeverWritten(t *testing.T) {
	for _, op := range []string{"password.set", "password.rotate"} {
		t.Run(op, func(t *testing.T) {
			s, m := applyServer(t, adminUser("hunter", `"roles":["FULL_ADMIN"]`))
			if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "hunter", UID: 3005, UIDKind: uidKindAccount}); err != nil {
				t.Fatal(err)
			}
			rr := postOperation(t, s, op,
				`{"call_id":"c1","subject":"sub-1","actor":"sub-1","params":{"password":"`+theSecret+`"}}`)
			if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "can administer TrueNAS") {
				t.Fatalf("want 422 saying why, got %d %s", rr.Code, rr.Body.String())
			}
			if len(m.updates) != 0 {
				t.Fatalf("the password reached the NAS: %v", m.updates)
			}
		})
	}
}

// adoptable is exactly when account.adopt would succeed: the plan never offers an
// administrator's account, and its words say why.
func TestAnAdministratorsAccountIsNeverOfferedAsAdoptable(t *testing.T) {
	s, _ := applyServer(t, adminUser("hunter", `"roles":["FULL_ADMIN"]`))
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[{"subject":"sub-1","email":"hunter@example.org","desired":{"enabled":true}}]}`)
	var plan PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &plan); err != nil || len(plan.Outcomes) != 1 {
		t.Fatalf("want one planned outcome, got %d %s", rr.Code, rr.Body.String())
	}
	c := plan.Outcomes[0].Conflict
	if c == nil || c.Adoptable || !strings.Contains(c.Detail, "can administer TrueNAS") {
		t.Fatalf("want a conflict that is not adoptable and says why, got %+v", c)
	}
}

// The same on a recorded conflict: an administrator now holding a person's recorded number is
// adoptable for nobody, and the move itself is refused.
func TestAnAdministratorHoldingARecordedNumberIsNeverAdoptable(t *testing.T) {
	s, m := movedServer(t, `[{"username":"eve","id":12,"uid":3051,"locked":false,"smb":false,"groups":[],"roles":["FULL_ADMIN"]}]`)
	at, err := s.attribute([]Subject{{Username: "eve", UID: 3051, admin: true}})
	if err != nil {
		t.Fatal(err)
	}
	c := at.bySubject["sub-1"].Conflict
	if c == nil || c.Adoptable || !strings.Contains(c.Detail, "can administer TrueNAS") {
		t.Fatalf("want a conflict that is not adoptable and says why, got %+v", c)
	}
	if rr := postOperation(t, s, "account.adopt", adoptBody("m1", "eve", "3051")); rr.Code == http.StatusOK {
		t.Fatalf("the move was made: %s", rr.Body.String())
	}
	if b, _, _ := s.store.GetBinding("sub-1"); b.Username != "bob" || len(m.updates) != 0 {
		t.Fatalf("a refused move changed something: %+v %v", b, m.updates)
	}
}
