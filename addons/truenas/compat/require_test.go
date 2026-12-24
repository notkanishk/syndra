package compat

import (
	"encoding/json"
	"errors"
	"testing"
)

// Require fails closed where json.Unmarshal reads a zero (§5), and names the
// field by JSON Pointer.
func TestRequireNamesTheFieldAReplyDoesNotHold(t *testing.T) {
	type group struct {
		Name string `json:"name"`
	}
	type wrestler struct {
		RingName string          `json:"ring_name"`
		Titles   int64           `json:"titles"`
		Manager  *string         `json:"manager"`
		Finisher string          `json:"finisher" nas:"optional"`
		Group    group           `json:"group"`
		Extra    json.RawMessage `json:"extra"`
	}
	ok := `{"ring_name": "The Undertaker", "titles": 7, "manager": null, "group": {"name": "Ministry"}, "extra": null}`
	var out []wrestler
	if err := Require(json.RawMessage(`[`+ok+`]`), &out); err != nil || out[0].RingName != "The Undertaker" {
		t.Fatalf("a whole reply: %v, %+v", err, out)
	}
	for _, c := range []struct{ reply, field, problem string }{
		{`[` + ok + `, {"titles": 1, "manager": null, "group": {"name": "x"}, "extra": 1}]`, "/1/ring_name", "is missing"},
		{`[{"ring_name": null, "titles": 1, "manager": null, "group": {"name": "x"}, "extra": 1}]`, "/0/ring_name", "is null"},
		{`[{"ring_name": "Kane", "titles": "7", "manager": null, "group": {"name": "x"}, "extra": 1}]`, "/0/titles", "is a string, not an integer"},
		{`[{"ring_name": "Kane", "titles": 7.5, "manager": null, "group": {"name": "x"}, "extra": 1}]`, "/0/titles", "is a number, not an integer"},
		{`[{"ring_name": "Kane", "titles": 7, "group": {"name": "x"}, "extra": 1}]`, "/0/manager", "is missing"},
		{`[{"ring_name": "Kane", "titles": 7, "manager": null, "group": {}, "extra": 1}]`, "/0/group/name", "is missing"},
		{`{"ring_name": "Kane"}`, "", "is an object, not an array"},
	} {
		var fe *FieldError
		if err := Require(json.RawMessage(c.reply), &out); !errors.As(err, &fe) || fe.Field != c.field || fe.Problem != c.problem {
			t.Errorf("%s: got %v, want %q %s", c.reply, err, c.field, c.problem)
		}
	}
	var fe *FieldError
	if err := Require(json.RawMessage(`[{`), &out); err == nil || errors.As(err, &fe) {
		t.Errorf("not JSON: %v, want the decoder's error, not a field", err)
	}
}

type stamp struct{ ms int64 }

func (s *stamp) UnmarshalJSON(b []byte) error {
	var w struct {
		Date *int64 `json:"$date"`
	}
	if err := json.Unmarshal(b, &w); err != nil || w.Date == nil {
		return errors.New("not a stamp")
	}
	s.ms = *w.Date
	return nil
}

// A type that decodes itself is held to its own rules, and its refusal names
// its field.
func TestRequireNamesTheFieldASelfDecodingTypeRefuses(t *testing.T) {
	type match struct {
		At stamp `json:"at"`
	}
	var out []match
	if err := Require(json.RawMessage(`[{"at": {"$date": 1}}]`), &out); err != nil || out[0].At.ms != 1 {
		t.Fatalf("a whole reply: %v, %+v", err, out)
	}
	var fe *FieldError
	if err := Require(json.RawMessage(`[{"at": {"$date": 1}}, {"at": "2026-12-25"}]`), &out); !errors.As(err, &fe) || fe.Field != "/1/at" {
		t.Errorf("got %v, want /1/at named", err)
	}
}
