package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"syndra/internal/addons"
	"syndra/internal/services"
)

func pressTryAgain(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/targets/truenas/functions/user.update/retry", strings.NewReader(body))
	r.SetPathValue("target", "truenas")
	r.SetPathValue("function", "user.update")
	rr := httptest.NewRecorder()
	handleTryAgain(rr, r)
	return rr
}

func stubTryAgain(t *testing.T, answer services.TryAgainAnswer, err error) *[]string {
	t.Helper()
	orig := svcTryAgain
	t.Cleanup(func() { svcTryAgain = orig })
	var asked []string
	svcTryAgain = func(_ context.Context, target, function, subject, seenAt, _ string) (services.TryAgainAnswer, error) {
		asked = append(asked, target+"/"+function+"/"+subject+"/"+seenAt)
		return answer, err
	}
	return &asked
}

// Without the person's yes, 422 and nothing is read, locked, armed or sent.
func TestTryAgainWithoutTheConfirmationDoesNothing(t *testing.T) {
	asked := stubTryAgain(t, services.TryAgainAnswer{}, nil)
	for _, body := range []string{
		`{"subject":"kane","seen_at":"2026-12-27T08:35:12Z"}`,
		`{"subject":"kane","seen_at":"2026-12-27T08:35:12Z","confirmed":false}`,
	} {
		rr := pressTryAgain(t, body)
		if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "CONFIRMATION_REQUIRED") {
			t.Fatalf("%s: got %d %s, want 422 CONFIRMATION_REQUIRED", body, rr.Code, rr.Body.String())
		}
	}
	if len(*asked) != 0 {
		t.Fatalf("Try again ran without a yes: %v", *asked)
	}
}

// The body is strictly decoded: a name it does not give is refused.
func TestTryAgainDecodesStrictly(t *testing.T) {
	asked := stubTryAgain(t, services.TryAgainAnswer{}, nil)
	rr := pressTryAgain(t, `{"subject":"kane","seen_at":"x","confirmed":true,"function":"user.update"}`)
	if rr.Code != http.StatusBadRequest || len(*asked) != 0 {
		t.Fatalf("got %d, asked %v; want 400 and nothing done", rr.Code, *asked)
	}
}

// Every ending is a 200 carrying it; the record pressed travels untouched.
func TestTryAgainAnswersItsEnding(t *testing.T) {
	asked := stubTryAgain(t, services.TryAgainAnswer{Ending: services.EndingTook, Subject: "kane"}, nil)
	rr := pressTryAgain(t, `{"subject":"kane","seen_at":"2026-12-27T08:35:12.5Z","confirmed":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("got %d %s", rr.Code, rr.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["ending"] != "took" || got["narrowed"] != false || got["subject"] != "kane" {
		t.Fatalf("answered %v, want {ending, narrowed, subject}", got)
	}
	if len(*asked) != 1 || (*asked)[0] != "truenas/user.update/kane/2026-12-27T08:35:12.5Z" {
		t.Fatalf("asked %v", *asked)
	}
}

// A refusal is 409 RETRY_REFUSED: the add-on's sentence when it gave one,
// else Syndra's.
func TestTryAgainRefusedIs409(t *testing.T) {
	for detail, want := range map[string]string{
		"The add-on has nothing stopped for this account, so there was nothing to try.": "The add-on has nothing stopped for this account, so there was nothing to try.",
		"": retryRefused,
	} {
		stubTryAgain(t, services.TryAgainAnswer{}, &services.RetryRefused{Detail: detail})
		rr := pressTryAgain(t, `{"subject":"kane","seen_at":"x","confirmed":true}`)
		var body map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &body)
		if rr.Code != http.StatusConflict || body["error"] != "RETRY_REFUSED" || !strings.Contains(rr.Body.String(), want) {
			t.Fatalf("got %d %s, want 409 RETRY_REFUSED saying %q", rr.Code, rr.Body.String(), want)
		}
	}
}

// A body that names no record is 400 at decode: nothing is locked or read.
func TestTryAgainNeedsTheRecordsKey(t *testing.T) {
	asked := stubTryAgain(t, services.TryAgainAnswer{}, nil)
	for _, body := range []string{
		`{"seen_at":"x","confirmed":true}`,
		`{"subject":"kane","confirmed":true}`,
		`{"subject":"","seen_at":"","confirmed":true}`,
	} {
		if rr := pressTryAgain(t, body); rr.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d, want 400", body, rr.Code)
		}
	}
	if len(*asked) != 0 {
		t.Fatalf("Try again ran: %v", *asked)
	}
}

// A target not registered is 404, never a 200 with nothing to say.
func TestTryAgainOnAnUnregisteredTargetIs404(t *testing.T) {
	stubTryAgain(t, services.TryAgainAnswer{}, addons.ErrNotRegistered)
	if rr := pressTryAgain(t, `{"subject":"kane","seen_at":"x","confirmed":true}`); rr.Code != http.StatusNotFound {
		t.Fatalf("got %d %s, want 404", rr.Code, rr.Body.String())
	}
}
