package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// An account that can administer the NAS is handled like any other account (owner, 29 Dec
// 2026): adopted, its password set and rotated. The one thing the add-on says of it is
// storage.status's administers, so the card says it can do more than the card shows.
// Administering is TrueNAS's own word for it, a role from any privilege
// (builtin_administrators' FULL_ADMIN among them), or sudo of the account's own.

var adminRows = map[string]string{
	"a role":           `"roles":["FULL_ADMIN"]`,
	"a read-only role": `"roles":["READONLY_ADMIN"]`,
	"sudo":             `"sudo_commands":["ALL"]`,
	"sudo, no passwd":  `"sudo_commands_nopasswd":["/usr/bin/ls"]`,
	"none":             `"roles":[],"sudo_commands":[],"sudo_commands_nopasswd":[]`,
}

func adminUser(name, fact string) string {
	return `[{"username":"` + name + `","id":11,"uid":3005,"locked":false,"smb":true,"password_disabled":false,"groups":[],` + fact + `}]`
}

func TestStorageStatusSaysWhenTheAccountAdministersTheNAS(t *testing.T) {
	for what, fact := range adminRows {
		t.Run(what, func(t *testing.T) {
			s, _ := applyServer(t, adminUser("hunter", fact))
			if err := s.store.PutBinding(Binding{SubjectID: "sub-1", Username: "hunter", UID: 3005, UIDKind: uidKindAccount}); err != nil {
				t.Fatal(err)
			}
			res, status, err := s.storageStatus(t.Context(), OperationRequest{Subject: "sub-1"})
			if err != nil || status != http.StatusOK {
				t.Fatalf("status=%d err=%v", status, err)
			}
			if got, want := res.Result.(*StorageStatus).Administers, what != "none"; got != want {
				t.Fatalf("administers = %v, want %v", got, want)
			}
			// On the wire under its contract name.
			raw, _ := json.Marshal(res.Result)
			var wire map[string]any
			if err := json.Unmarshal(raw, &wire); err != nil || wire["administers"] != (what != "none") {
				t.Fatalf("wire administers = %v, want %v", wire["administers"], what != "none")
			}
		})
	}
}

// No refusal: the administrator's account is adopted and its password written like a member's.
func TestAnAdministratorsAccountIsAdoptedAndItsPasswordWritten(t *testing.T) {
	s, m := applyServer(t, adminUser("hunter", `"roles":["FULL_ADMIN"]`))
	if _, status, err := s.adoptAccount(t.Context(), OperationRequest{
		Subject: "sub-1", Params: map[string]any{"username": "hunter"},
	}); err != nil {
		t.Fatalf("adopt refused: %d %v", status, err)
	}
	for _, op := range []string{"password.set", "password.rotate"} {
		rr := postOperation(t, s, op,
			`{"call_id":"c-`+op+`","subject":"sub-1","actor":"sub-1","params":{"password":"`+theSecret+`"}}`)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s refused: %d %s", op, rr.Code, rr.Body.String())
		}
	}
	if len(m.updates) == 0 {
		t.Fatal("no password reached the NAS")
	}
}

// The plan offers it as adoptable, as it would any unbound account.
func TestAnAdministratorsAccountIsOfferedAsAdoptable(t *testing.T) {
	s, _ := applyServer(t, adminUser("hunter", `"roles":["FULL_ADMIN"]`))
	rr := httptest.NewRecorder()
	planInto(t, s, rr, `{"subjects":[{"subject":"sub-1","email":"hunter@example.org","desired":{"enabled":true}}]}`)
	var plan PlanResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &plan); err != nil || len(plan.Outcomes) != 1 {
		t.Fatalf("want one planned outcome, got %d %s", rr.Code, rr.Body.String())
	}
	if c := plan.Outcomes[0].Conflict; c == nil || !c.Adoptable {
		t.Fatalf("want an adoptable conflict, got %+v", c)
	}
}
