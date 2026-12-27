package python

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestPublicName: a name is public unless it starts with an underscore; a dunder name is the language's own
// protocol, not private; __x (mangled) and _x are not public.
func TestPublicName(t *testing.T) {
	for name, want := range map[string]bool{"run": true, "Run2": true, "_run": false, "__run": false, "__init__": true,
		"__all__": true, "_": false, "__": false, "___": false, "____": false, "_x_": false, "__x_": false, "___x__": true} {
		assert.Equal(t, want, publicName(name), name)
	}
}
