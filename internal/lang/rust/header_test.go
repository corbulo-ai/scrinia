package rust

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestConditions: cfg predicates and cfg_attr read into presence conditions (Reference, "Conditional
// compilation"): all/any/not, key-value options, cfg_attr(p, cfg(c)) as any(not(p), c), nested cfg_attr, a path
// under a cfg_attr as a conditional path; a predicate this stage cannot decompose stays whole as one atom.
func TestConditions(t *testing.T) {
	tests := []struct {
		name, src   string
		cfg, paths  string
		unread, gap int
	}{
		{"option", "#[cfg(test)]\nmod m;", "test", "", 0, 0},
		{"key value", "#[cfg(feature = \"a b\")]\nmod m;", `feature="a b"`, "", 0, 0},
		{"all any not", "#[cfg(all(unix, any(target_os = \"linux\", not(debug_assertions))))]\nmod m;",
			`all(unix, any(target_os="linux", not(debug_assertions)))`, "", 0, 0},
		{"empty all and any", "#[cfg(all())]\n#[cfg(any())]\nmod m;", "all(all(), any())", "", 0, 0},
		{"two cfgs conjoin", "#[cfg(a)]\n#[cfg(b)]\nmod m;", "all(a, b)", "", 0, 0},
		{"cfg_attr cfg", "#[cfg_attr(p, cfg(c))]\nmod m;", "any(not(p), c)", "", 0, 0},
		{"nested cfg_attr", "#[cfg_attr(p, cfg_attr(q, cfg(c)))]\nmod m;", "any(not(p), any(not(q), c))", "", 0, 0},
		{"cfg_attr other attribute", "#[cfg_attr(p, allow(dead_code))]\nmod m;", "", "", 0, 0},
		{"conditional path", "#[cfg_attr(windows, path = \"win.rs\")]\nmod m;", "", "win.rs if windows", 0, 0},
		{"path", "#[path = \"x/y.rs\"]\nmod m;", "", "x/y.rs", 0, 0},
		// comments are whitespace inside an attribute's tokens (serde 1.0.130's crate cfg_attr carries some)
		{"comments in a cfg", "#[cfg(any(unix, // why\n /* a /* nested */ note */ windows))]\nmod m;", "any(unix, windows)", "", 0, 0},
		{"unknown predicate kept whole", "#[cfg(version(\"1.80\"))]\nmod m;", `cfg_unread="#[cfg(version(\"1.80\"))]"`, "", 1, 0},
		{"inner cfg of an inline module", "mod m {\n    #![cfg(test)]\n}", "test", "", 0, 0},
	}
	l := sharedLanguage(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, err := l.readHeader(context.Background(), []byte(tt.src))
			require.NoError(t, err)
			require.Len(t, h.Mods, 1)
			m := h.Mods[0]
			require.Equal(t, tt.cfg, m.Cfg.String())
			paths := ""
			for _, p := range m.Paths {
				paths += p.Path
				if p.When != nil {
					paths += " if " + p.When.String()
				}
			}
			require.Equal(t, tt.paths, paths)
			require.Len(t, h.Unread, tt.unread)
			require.Len(t, h.Gaps, tt.gap)
			back, err := condText(m.Cfg.String())
			require.NoError(t, err)
			require.Equal(t, m.Cfg.String(), back.String(), "a stored condition parses back to itself")
		})
	}
}

// TestSyntaxGaps: an ERROR node is a syntax gap counted on the syntax-gap row; the items around it are still read,
// and a file of valid syntax has none.
func TestSyntaxGaps(t *testing.T) {
	l := sharedLanguage(t)
	h, err := l.readHeader(context.Background(), []byte("use a::{b, c as d};\nfn f( {\n}\nmod m;\n"))
	require.NoError(t, err)
	require.NotEmpty(t, h.Gaps)
	require.Equal(t, int64(len(h.Gaps)), h.Rows[rSyntaxGap])
	require.Len(t, h.Uses, 2)
	ok, err := l.readHeader(context.Background(), []byte("use a::{b, c as d};\nfn f() {}\nmod m;\n"))
	require.NoError(t, err)
	require.Empty(t, ok.Gaps)
	require.Zero(t, ok.Rows[rSyntaxGap])
	require.Len(t, ok.Mods, 1)
}

// TestExternTypes: an extern block's `pub type X;` (the grammar's ERROR then `;`) and `type Y;` (its associated_type)
// are extern types: named items of the type namespace counted on their own rows, no syntax gap. Control: a `pub
// type` with something else in its ERROR node (`pub type Z = u8;`, no extern type) stays a syntax gap.
func TestExternTypes(t *testing.T) {
	l := sharedLanguage(t)
	h, err := l.readHeader(context.Background(), []byte("extern \"C\" {\n    pub type X;\n    type Y;\n    pub(crate) type W;\n    pub fn f(x: &X);\n}\n"))
	require.NoError(t, err)
	require.Empty(t, h.Gaps)
	require.Zero(t, h.Rows[rSyntaxGap])
	require.Equal(t, int64(2), h.Rows[rExternType])
	require.Equal(t, int64(1), h.Rows[rExternAssoc])
	var names []string
	for _, it := range h.Items {
		if it.Kind == itemForeignType {
			names = append(names, it.Name+" "+strconv.Itoa(int(it.Vis)))
		}
	}
	require.Equal(t, []string{"X " + strconv.Itoa(int(visPub)), "Y " + strconv.Itoa(int(visPrivate)),
		"W " + strconv.Itoa(int(visRestricted))}, names)
	bad, err := l.readHeader(context.Background(), []byte("extern \"C\" {\n    pub type Z<T>;\n}\n"))
	require.NoError(t, err)
	require.NotEmpty(t, bad.Gaps)
	require.Zero(t, bad.Rows[rExternType])
	for _, it := range bad.Items {
		require.NotEqual(t, itemForeignType, it.Kind, it.Name)
	}
}

// TestTranslatedRowsFire: every row the module, import, declaration and body translation emits fires: a function's
// body (its block, its let), a const's initialiser and a non-literal discriminant are translated; a macro (in an
// item position or in a body) is counted pending, never translated.
func TestTranslatedRowsFire(t *testing.T) {
	translated := []uint16{rSourceFile, rMod, rDeclList, rExternCrate, rUse, rScopedUse, rUseList, rUseAs, rUseWildcard,
		rModOutOfLine, rAttrCfg, rAttrPath, rInnerAttr, 20, 30, 32, 34, 43, rAttrDerive}
	l := sharedLanguage(t)
	fired := map[uint16]int64{}
	pending := map[uint16]int64{}
	for _, src := range []string{
		"extern crate alloc;\nuse a::{b as c, d::*};\n#[cfg(x)]\nmod m;\n#[path = \"p.rs\"]\nmod q;\nmod i {\n    #![cfg(y)]\n}\n",
		"fn f() { let x = 1; }\nstruct S;\n#[derive(Debug)]\nenum E { A = 1 + 1 }\nconst C: u8 = 3;\nlazy! {}\n",
	} {
		h, err := l.readHeader(context.Background(), []byte(src))
		require.NoError(t, err)
		for no, n := range h.Rows {
			fired[no] += n
		}
		for no, n := range h.Pending {
			pending[no] += n
		}
	}
	for _, no := range translated {
		require.Positive(t, fired[no], "row %d", no)
	}
	for _, no := range []uint16{rBlock, 132, 247} { // block, let, the literals of bodies and initialisers
		require.Positive(t, fired[no], "row %d", no)
		require.Zero(t, pending[no], "row %d", no)
	}
	require.Positive(t, pending[rMacroCall], "macro call")
	require.Zero(t, fired[rMacroCall], "macro call")
}
