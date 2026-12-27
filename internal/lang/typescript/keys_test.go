package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// bodyKeysOf translates files and returns the body cache keys of path's callables by name ("" for the module
// init).
func bodyKeysOf(t *testing.T, files map[string]string, path string) map[string]model.Hash {
	t.Helper()
	l, err := New()
	require.NoError(t, err)
	tr := langtest.Translate(t, l, files, decodeCounts)
	require.Empty(t, tr.Errs)
	f, ok := tr.Files[path]
	require.True(t, ok)
	out := map[string]model.Hash{}
	for i, d := range f.Callables.Decl {
		name := ""
		if n := f.Decls.Name[d]; n != model.NoStr {
			name = f.Strings.At(n)
		}
		out[name] = f.Callables.CacheKey[i]
	}
	return out
}

// A callable's body key is its own source, the declarations it names and every declaration its typing can reach
// (the declarations of the unit's modules and of the modules they import, bodies cut out): editing another
// callable's body changes neither its key nor the module init's; changing a declaration of its module or of an
// imported module changes every key of the module (a member's type may rest on it); editing an imported
// function's body changes no key of the importer.
func TestBodyKeysDependOnSourceAndVisibleDeclarations(t *testing.T) {
	base := map[string]string{
		"tsconfig.json": `{"compilerOptions": {"module": "esnext", "moduleResolution": "bundler"}}`,
		"a.ts":          "import { h } from './b';\nexport function f() { return 1; }\nexport function g() { return h(); }\nexport const k = 1;\n",
		"b.ts":          "export function h(): number { return 1; }\n",
	}
	with := func(path, content string) map[string]string {
		out := map[string]string{}
		for k, v := range base {
			out[k] = v
		}
		out[path] = content
		return out
	}
	keys := bodyKeysOf(t, base, "a.ts")
	require.Len(t, keys, 3)

	tests := []struct {
		name    string
		files   map[string]string
		changed []string // the callables whose key changes
	}{
		{"f's body edited", with("a.ts", "import { h } from './b';\nexport function f() { return 2 + 2; }\nexport function g() { return h(); }\nexport const k = 1;\n"),
			[]string{"f"}},
		{"h's signature changed", with("b.ts", "export function h(): string { return ''; }\n"), []string{"f", "g", ""}},
		{"h's body edited", with("b.ts", "export function h(): number { return 41 + 1; }\n"), nil},
		{"a module declaration changed", with("a.ts", "import { h } from './b';\nexport function f() { return 1; }\nexport function g() { return h(); }\nexport const k: number = 1;\n"),
			[]string{"f", "g", ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := bodyKeysOf(t, tt.files, "a.ts")
			for name, k := range keys {
				if inList(tt.changed, name) {
					require.NotEqual(t, k, got[name], "callable %q", name)
				} else {
					require.Equal(t, k, got[name], "callable %q", name)
				}
			}
		})
	}
}
