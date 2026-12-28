package propagation

import "testing"

// Held rows from every target's pass add up in the combined result, and each
// pass keeps its own: the UI's held step reads the sum (PR 282 fix round 3).
func TestMergeAddsHeldAcrossPasses(t *testing.T) {
	var r DrainResult
	r.merge("truenas", DrainResult{Held: 2, Requeued: 1})
	r.merge("gitea", DrainResult{Held: 3})
	if r.Held != 5 || r.Requeued != 1 {
		t.Fatalf("combined: held %d requeued %d, want 5 and 1", r.Held, r.Requeued)
	}
	if len(r.Passes) != 2 || r.Passes[0].Held != 2 || r.Passes[1].Held != 3 {
		t.Fatalf("each pass keeps its own held: %+v", r.Passes)
	}
}
