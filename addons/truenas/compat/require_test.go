package compat

import (
	"encoding/json"
	"errors"
	"strings"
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

// A reply that is not JSON, trailing garbage included, is the decoder's
// failure (TARGET_UNREADABLE), never a field; a number that overflows its
// type is named by a pointer with its index, in kind words, never its value;
// and a target that is not a pointer is an error, not a panic.
func TestRequireRefusesWhatIsNotJSONOrDoesNotFit(t *testing.T) {
	type belt struct {
		Defences int8    `json:"defences"`
		Reigns   uint8   `json:"reigns" nas:"optional"`
		Rating   float32 `json:"rating" nas:"optional"`
	}
	var out []belt
	var fe *FieldError
	for _, reply := range []string{`[] trailing`, `[]]`, `nope`} {
		if err := Require(json.RawMessage(reply), &out); err == nil || errors.As(err, &fe) {
			t.Errorf("%s: %v, want the decoder's error, not a field", reply, err)
		}
	}
	for _, c := range []struct{ reply, field, value string }{
		{`[{"defences": 1}, {"defences": 300}]`, "/1/defences", "300"},
		{`[{"defences": 1, "reigns": 300}]`, "/0/reigns", "300"},
		{`[{"defences": 1, "rating": 1e39}]`, "/0/rating", "1e39"},
	} {
		err := Require(json.RawMessage(c.reply), &out)
		if !errors.As(err, &fe) || fe.Field != c.field || strings.Contains(err.Error(), c.value) {
			t.Errorf("an overflow %s: %v, want %s named in kind words", c.reply, err, c.field)
		}
	}
	if err := Require(json.RawMessage(`{}`), belt{}); err == nil {
		t.Error("a target that is not a pointer: no error")
	}
}
