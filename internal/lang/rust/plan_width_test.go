package rust

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// widthFixture is a workspace of four packages whose module trees need their own macros: a module declared by a
// crate macro (gen), a module behind cfg(test) (only in the library's test build), a missing module file (a
// failure), and a binary beside the library.
func widthFixture() map[string]string {
	files := map[string]string{"Cargo.toml": "[workspace]\nmembers = [\"a\", \"b\", \"c\", \"d\"]\n"}
	for _, n := range []string{"a", "b", "c", "d"} {
		files[n+"/Cargo.toml"] = fmt.Sprintf("[package]\nname = %q\nversion = \"0.1.0\"\nedition = \"2021\"\n", n)
		files[n+"/src/lib.rs"] = "macro_rules! decl { ($m:ident) => { pub mod $m; }; }\n" +
			"decl!(gen);\n#[cfg(test)]\nmod tests;\nmod missing;\npub fn f() {}\n"
		files[n+"/src/gen.rs"] = "pub fn g() {}\n"
		files[n+"/src/tests.rs"] = "fn t() {}\n"
		files[n+"/src/main.rs"] = "fn main() {}\n"
	}
	return files
}

// unitTrees is each unit's module tree as text: its name, members (file, module path, owned, condition) and failures.
func unitTrees(st *steps) []string {
	p := st.plan
	var out []string
	for _, u := range p.units {
		line := u.name + " cost=" + fmt.Sprint(u.cost)
		for _, m := range u.members {
			line += fmt.Sprintf(" | %s mod=%q owned=%v cond=%v", p.files[m.file].Path, m.modPath, m.owned, m.cond)
		}
		for _, f := range u.fails {
			line += fmt.Sprintf(" | fail %s:%d %s %s", p.files[f.file].Path, f.line, f.name, f.reason)
		}
		out = append(out, line)
	}
	return out
}

// TestModuleTreesWidth: the module trees walked one at a time and eight at a time are the same, unit by unit; the
// fixture's trees are written from its sources: each library reaches gen.rs through its own macro and tests.rs under
// cfg(test) (every variant is kept, with its condition), and mod missing; fails.
func TestModuleTreesWidth(t *testing.T) {
	st1, _, err := planAt(context.Background(), t, widthFixture(), 1)
	require.NoError(t, err)
	st8, _, err := planAt(context.Background(), t, widthFixture(), 8)
	require.NoError(t, err)
	require.Equal(t, unitTrees(st1), unitTrees(st8))
	got := unitTrees(st8)
	require.Len(t, got, 12, "a library, its test build and a binary per package")
	require.Contains(t, got[0], "a/lib")
	require.Contains(t, got[0], "a/src/gen.rs mod=\"gen\"")
	require.Contains(t, got[0], "fail a/src/lib.rs:5 missing missing-file")
	require.Contains(t, got[0], "a/src/tests.rs mod=\"tests\" owned=false cond=test")
	require.Contains(t, got[1], "a/lib#test")
}

// TestModuleTreesCancelled: planning under a cancelled context returns its error, never a partial plan.
func TestModuleTreesCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := planAt(ctx, t, widthFixture(), 8)
	require.ErrorIs(t, err, context.Canceled)
}

// TestModuleTreesPanic: a walk that panics (here: a root with no header, which buildUnits never walks) is its unit's
// error (capacity.PanicError), returned by the fan-out, never a crash of the process.
func TestModuleTreesPanic(t *testing.T) {
	st, _, err := planAt(context.Background(), t, widthFixture(), 8)
	require.NoError(t, err)
	p := st.plan
	p.ctx = context.Background()
	lim, err := capacity.Effective(4<<30, 8)
	require.NoError(t, err)
	walks := []treeWalk{{u: p.units[0], root: p.byPath["a/src/lib.rs"]}, {u: &unit{name: "broken", pkg: p.units[0].pkg}, root: p.byPath["Cargo.toml"]}}
	err = p.expandTrees(lim, walks)
	var pe *capacity.PanicError
	require.True(t, errors.As(err, &pe), "got %v", err)
}
