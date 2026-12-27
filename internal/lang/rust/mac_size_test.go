package rust

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
)

// TestExpansionSize: a macro that takes its input a token at a time repeats the rest at each step. Past maxExpansion its
// invocations are left as written: the function has fewer ops than without the limit, no error, and the function beside it
// is whole.
func TestExpansionSize(t *testing.T) {
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"grow\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": "macro_rules! eat {\n    () => { 0 };\n    ($h:tt $($t:tt)*) => { $h + eat!($($t)*) };\n}\n\n" +
			"pub fn f() -> u32 {\n    eat!(" + strings.Repeat("1 ", 100) + ")\n}\n\npub fn h(x: u32) -> u32 {\n    x\n}\n",
	}
	saved := maxExpansion
	defer func() { maxExpansion = saved }()
	ops := func(limit int) (f, h int) {
		maxExpansion = limit
		tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
		require.Empty(t, tr.Errs)
		return len(tr.Bodies["f"].Ops.Kind), len(tr.Bodies["h"].Ops.Kind)
	}
	wholeF, wholeH := ops(saved)
	require.Greater(t, wholeF, 200, "every step is expanded: a literal and an addition each")
	cutF, cutH := ops(2000)
	require.Less(t, cutF, wholeF/2)
	require.Equal(t, wholeH, cutH)
}
