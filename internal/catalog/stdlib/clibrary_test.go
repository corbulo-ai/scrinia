package stdlib_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog/libc"
	"github.com/corbulo-ai/scrinia/internal/catalog/stdlib"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCLibrary: a C function is known by a rule or by the list of those that need none, and a function of another library by neither.
func TestCLibrary(t *testing.T) {
	const c = "C/C++"
	for name, reaches := range map[string][]model.LabelKind{"strlen": nil, "poll": nil, "__builtin_memcpy": nil,
		"write": {model.LabelNetwork, model.LabelFile}, "mmap": {model.LabelFile}} {
		require.True(t, stdlib.Declares(c, "c."+name), name)
		require.Equal(t, reaches, stdlib.Reaches("c."+name), name)
	}
	require.False(t, stdlib.Declares(c, "c.SSL_read"))
	require.False(t, stdlib.Declares(c, "c.readable"))
	require.False(t, stdlib.Declares("Go", "c.write"))
	for _, e := range libc.Package.Entries { // what a rule says is not said a second time
		if len(e.Labels) > 0 {
			require.False(t, stdlib.Declares(c, e.Callee.String()), e.Callee)
		}
	}
}
