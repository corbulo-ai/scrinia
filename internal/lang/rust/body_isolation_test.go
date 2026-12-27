package rust

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A body that does not translate fails alone (D53, D37): bad breaks to a label no enclosing loop or block
// declares (rustc: E0426), so its translation fails. Before, one sub-unit translated every body of the file and its failure
// left every callable of lib.rs absent; now bad (and the closure inside it) is absent, named by its own failed
// sub-unit, and good, helper (with its closure) and the file's initialiser keep their bodies.
func TestFailedBodyFailsAlone(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"iso\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": `pub const K: u32 = 1;

pub fn good(x: u32) -> u32 {
    x + K
}

pub fn bad() {
    let f = |y: u32| y + 1;
    loop {
        break 'gone;
    }
    f(2);
}

pub fn helper(v: u32) -> u32 {
    let g = |z: u32| z * 2;
    g(v)
}
`,
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Len(t, tr.Errs, 1, "one failed sub-unit: %v", tr.Errs)
	require.True(t, strings.HasPrefix(tr.Errs[0], "src/lib.rs:bad "), "the failed sub-unit names bad: %s", tr.Errs[0])
	require.Contains(t, tr.Errs[0], "gone")
	var have []string
	for name := range tr.Bodies {
		have = append(have, name)
	}
	sort.Strings(have)
	for _, name := range []string{"good", "helper"} {
		require.Contains(t, have, name, "a sibling of the failed body keeps its body")
	}
	for _, name := range have {
		require.False(t, strings.HasPrefix(name, "bad"), "bad and its closure are absent: %s", name)
	}
	require.Len(t, have, 4, "good, helper, helper's closure and the file's initialiser: %v", have)
}

// A named field read or written on a tuple (rustc refuses it: E0609) is an open field access, not a failed body:
// the body is stored, the access a field no type declares.
func TestNamedFieldOfTupleIsOpen(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"tup\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": `pub fn read(p: (u32, u32)) -> u32 {
    p.first
}

pub fn write(mut p: (u32, u32)) {
    p.first = 1;
}
`,
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	for _, name := range []string{"read", "write"} {
		b, ok := tr.Bodies[name]
		require.True(t, ok, "%s keeps its body", name)
		opens := 0
		for i, k := range b.Ops.Kind {
			if (k == model.OpFieldRead || k == model.OpFieldWrite) && b.Ops.Prov[i] == open(model.ReasonTypeCheckError) {
				opens++
			}
		}
		require.Equal(t, 1, opens, "%s: one open access of the field", name)
	}
}
