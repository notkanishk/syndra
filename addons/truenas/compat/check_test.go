package compat

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

func TestLoadRefusesWhatIsNotACapture(t *testing.T) {
	file := func(body string) fstest.MapFS {
		return fstest.MapFS{"baseline/TrueNAS-1.methods.json": {Data: []byte(body)}}
	}
	for _, c := range []struct {
		name string
		fsys fstest.MapFS
		want string
	}{
		{"nothing shipped", fstest.MapFS{}, "no capture is shipped"},
		{"not JSON", file("{"), "TrueNAS-1.methods.json is not a capture: unexpected end"},
		{"no version", file(`{"methods": {"user.query": {}}}`), "is not a capture: no version or no methods"},
		{"no methods", file(`{"version": "1"}`), "is not a capture: no version or no methods"},
	} {
		_, err := load(c.fsys)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "<nil>") {
			t.Errorf("%s: %v, want an error naming %q", c.name, err, c.want)
		}
	}
	b, err := load(file(`{"version": "1", "methods": {"user.query": {}}}`))
	if err != nil || len(b) != 1 {
		t.Errorf("a capture: %v, %d captures, want one", err, len(b))
	}
}

// A record stops a method and leaves its verdict the schema's own
// (design-version-check §12.2, one field, one fact).
func TestARecordStopsAMethodAndLeavesItsVerdict(t *testing.T) {
	entry := json.RawMessage(`{"accepts": [], "returns": [{"type": "boolean"}], "job": false}`)
	base := []Baseline{{Version: "1", Methods: map[string]json.RawMessage{"a.same": entry, "b.changed": entry, "c.gone": entry, "d.free": entry}}}
	flag := Dep{Replies: []any{false}}
	deps := map[string]Dep{"a.same": flag, "b.changed": flag, "c.gone": flag, "d.free": flag}
	methods := map[string]json.RawMessage{"a.same": entry, "d.free": entry,
		"b.changed": json.RawMessage(`{"accepts": [], "returns": [{"type": "string"}], "job": false}`)}
	schema := Check(base, deps, methods, nil)
	r := Check(base, deps, methods, []Observed{{"a.same"}, {"b.changed"}, {"c.gone"}})
	for name, stopped := range map[string]bool{"a.same": true, "b.changed": true, "c.gone": true, "d.free": false} {
		want := schema[name]
		want.Stopped = stopped
		if r[name] != want {
			t.Errorf("%s: %+v, want %+v", name, r[name], want)
		}
	}
	if r["b.changed"].State != Changed || r["c.gone"].State != Missing || r["a.same"].State != Unchanged {
		t.Errorf("want the schema's verdicts kept, got %+v", r)
	}
}
