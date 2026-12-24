package compat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// FieldError is a reply that does not hold what the Go type relies on (§5).
// Field is a JSON Pointer (RFC 6901) into the reply, "" for the whole of it.
type FieldError struct {
	Field   string
	Problem string
}

func (e *FieldError) Error() string {
	if e.Field == "" {
		return "the reply " + e.Problem
	}
	return e.Field + " " + e.Problem
}

// Require is json.Unmarshal that fails closed (§5): every field the Go type
// reads (jsonFields) is present, at every depth and in every row, unless it
// is tagged `nas:"optional"`; its JSON kind fits the Go type; and null is
// taken only by a pointer, slice, map or interface (json.RawMessage is a
// slice). A reply that breaks one of these is a *FieldError naming the field;
// one that is not JSON is the decoder's own error. A type that decodes itself
// (json.Unmarshaler) is held to its own rules at its own key.
func Require(raw json.RawMessage, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var tree any
	if err := d.Decode(&tree); err != nil {
		return err
	}
	if err := fits(tree, reflect.TypeOf(into).Elem(), ""); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, into); err != nil {
		var t *json.UnmarshalTypeError
		if errors.As(err, &t) {
			return &FieldError{"/" + strings.ReplaceAll(t.Field, ".", "/"), "is " + t.Value + ", not " + t.Type.String()}
		}
		return &FieldError{"", "could not be decoded"} // its text may quote the reply
	}
	return nil
}

// holdsNull is whether a Go type can take a JSON null without losing it.
func holdsNull(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		return true
	}
	return false
}

func fits(v any, t reflect.Type, at string) error {
	if v == nil {
		if holdsNull(t) {
			return nil
		}
		return &FieldError{at, "is null"}
	}
	t = deref(t)
	if t.Kind() == reflect.Interface || t == rawMessage {
		return nil
	}
	if reflect.PointerTo(t).Implements(unmarshaler) {
		// Held to its own rules, here, so its refusal names its field.
		raw, _ := json.Marshal(v)
		if reflect.New(t).Interface().(json.Unmarshaler).UnmarshalJSON(raw) != nil {
			return &FieldError{at, "is not what " + t.Name() + " reads"}
		}
		return nil
	}
	wrong := func(want string) error { return &FieldError{at, "is " + kindOf(v) + ", not " + want} }
	switch t.Kind() {
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok {
			return wrong("an object")
		}
		for name, f := range jsonFields(t) {
			x, present := m[name]
			if !present {
				if f.Tag.Get("nas") == "optional" {
					continue
				}
				return &FieldError{at + "/" + escape(name), "is missing"}
			}
			if err := fits(x, f.Type, at+"/"+escape(name)); err != nil {
				return err
			}
		}
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return wrong("an object")
		}
		for k, x := range m {
			if err := fits(x, t.Elem(), at+"/"+escape(k)); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		l, ok := v.([]any)
		if !ok {
			return wrong("an array")
		}
		for i, x := range l {
			if err := fits(x, t.Elem(), at+"/"+strconv.Itoa(i)); err != nil {
				return err
			}
		}
	case reflect.String:
		if _, ok := v.(string); !ok {
			return wrong("a string")
		}
	case reflect.Bool:
		if _, ok := v.(bool); !ok {
			return wrong("a boolean")
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if n, ok := v.(json.Number); !ok {
			return wrong("an integer")
		} else if _, err := n.Int64(); err != nil {
			return wrong("an integer")
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if n, ok := v.(json.Number); !ok {
			return wrong("an unsigned integer")
		} else if _, err := strconv.ParseUint(n.String(), 10, 64); err != nil {
			return wrong("an unsigned integer")
		}
	case reflect.Float32, reflect.Float64:
		if _, ok := v.(json.Number); !ok {
			return wrong("a number")
		}
	}
	return nil
}

// kindOf names a decoded JSON value's kind, never its value: a reply can
// carry a member's data, and this text reaches the backend.
func kindOf(v any) string {
	switch x := v.(type) {
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case json.Number:
		if _, err := x.Int64(); err == nil {
			return "an integer"
		}
		return "a number"
	}
	return fmt.Sprintf("%T", v)
}

func escape(step string) string {
	return strings.ReplaceAll(strings.ReplaceAll(step, "~", "~0"), "/", "~1")
}
