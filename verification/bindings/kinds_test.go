package bindings

import "testing"

// TestOfObject: a function of a kind that is not known is one that a library may run, so that a rule says that it rests on that.
func TestOfObject(t *testing.T) {
	for kind, want := range map[string]bool{"Method": true, "Getter": true, "Function": false, "Closure": false, "": true, "SomethingNew": true} {
		if got := ofObject(kind); got != want {
			t.Errorf("%q: %v, want %v", kind, got, want)
		}
	}
}
