package compat

import (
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
