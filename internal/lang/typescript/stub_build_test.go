package typescript

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// stubFixture is two packages translated together. lib (DefinitelyTyped's @types/lib, linked as lib) is export =
// of a namespace merged with a function, references a script of global interfaces and a module declaring a global,
// and names dep's Base; dep exports Base from an internal file through its root and, renamed, through ./sub, which
// also imports a package nothing provides.
var stubFixture = []StubPackage{
	{Name: "lib", Files: map[string][]byte{
		"package.json": []byte(`{"name": "@types/lib", "version": "1.0.0", "types": "index.d.ts"}`),
		"index.d.ts": []byte("/// <reference path=\"global.d.ts\" />\n/// <reference path=\"globals.d.ts\" />\nimport { Base } from \"dep\";\n" +
			"declare namespace Lib {\n  function make(x: number): Thing;\n  interface Thing extends Base { run(): void }\n}\n" +
			"declare function Lib(): Lib.Thing;\nexport = Lib;\n"),
		"global.d.ts":  []byte("export {};\ndeclare global { interface Window { lib: number } }\n"),
		"globals.d.ts": []byte("interface Event {}\n"),
		"README.md":    []byte("not read"),
	}},
	{Name: "dep", Files: map[string][]byte{
		"package.json": []byte(`{"name": "dep", "version": "2.0.0", "exports": {".": {"types": "./index.d.ts"}, "./sub": {"types": "./sub.d.ts"}, "./package.json": "./package.json"}}`),
		"index.d.ts":   []byte("export { Base } from \"./base\";\nexport declare const version: string;\n"),
		"base.d.ts":    []byte("export interface Base { id: string }\n"),
		"sub.d.ts":     []byte("export { Base as SubBase } from \"./base\";\nimport { Missing } from \"absent\";\nexport declare function f(m: Missing): void;\n"),
		"unused.d.ts":  []byte("export declare const unused: number;\n"),
	}},
}

// TestBuildStubs checks a stub build's true answers: entries resolved as a bundler consumer's imports, only the files
// they reach read, the export = namespace's members exported (TypeScript binds import { make } from "lib" to them),
// each declaration published at the first entry exporting it (Base at npm:dep, also for dep/sub's SubBase and for
// lib's reference to it), declare global members and a script's top-level declarations published as globals, and
// what no package provides recorded as missing.
func TestBuildStubs(t *testing.T) {
	l, err := NewWithStandard()
	require.NoError(t, err)
	outs, err := l.BuildStubs(context.Background(), stubFixture)
	require.NoError(t, err)
	require.Len(t, outs, 2)
	lib, dep := outs[0], outs[1]

	require.Equal(t, []stubs.Entry{{Module: "npm:lib", File: "index.d.ts", Via: "types package"},
		{Module: "npm:lib/global", File: "global.d.ts", Via: "package"}, {Module: "npm:lib/globals", File: "globals.d.ts", Via: "package"}},
		lib.Entries)
	require.Equal(t, []string{"package.json", "global.d.ts", "globals.d.ts", "index.d.ts"}, lib.Files)
	require.Equal(t, []string{"dep"}, lib.Deps)
	require.Empty(t, lib.Missing)
	require.Equal(t, "Thing exact npm:lib.Thing type-only\ndefault exact npm:lib.default type-only\n"+
		"export= exact npm:lib.default type-only\nmake exact npm:lib.make\n", entrySurface(t, lib.Record, "npm:lib"))

	require.Equal(t, []stubs.Entry{{Module: "npm:dep", File: "index.d.ts", Via: "exports . types package"},
		{Module: "npm:dep/sub", File: "sub.d.ts", Via: "exports ./sub types package"}}, dep.Entries)
	require.Equal(t, []string{"package.json", "base.d.ts", "index.d.ts", "sub.d.ts"}, dep.Files)
	require.Equal(t, []string{"absent"}, dep.Deps)
	require.Equal(t, []string{"absent"}, dep.Missing)
	require.Equal(t, []string{"dep/base.d.ts Base npm:dep/sub (homed at npm:dep)"}, dep.Shared)
	require.Equal(t, []stubs.Gap{{Kind: "unresolved Import", Reason: "MissingDependency", N: 1}}, dep.Gaps)
	require.Equal(t, "Base exact npm:dep.Base type-only\nversion exact npm:dep.version type-only\n", entrySurface(t, dep.Record, "npm:dep"))
	require.Equal(t, "SubBase exact npm:dep.Base type-only\nf exact npm:dep/sub.f type-only\n", entrySurface(t, dep.Record, "npm:dep/sub"))

	idx, err := viewStubDecls(lib.Record, nil)
	require.NoError(t, err)
	for _, s := range []translate.SymSpec{{Kind: model.SymType, Pkg: "globalThis", Name: "Window"}, {Kind: model.SymType, Pkg: "globalThis", Name: "Event"},
		{Kind: model.SymFunction, Pkg: "npm:lib", Name: "make"}, {Kind: model.SymMethod, Pkg: "npm:lib", Recv: "Thing", Name: "run"},
		{Kind: model.SymField, Pkg: "globalThis", Recv: "Window", Name: "lib"}, {Kind: model.SymFunction, Pkg: "npm:lib", Name: "default", Ord: 1}} {
		// the function Lib is the file's second declaration named Lib (after the namespace): ordinal 1
		_, ok := idx[s]
		require.True(t, ok, "%+v is not indexed", s)
	}
	frags, err := stubFragments(lib.Record, nil)
	require.NoError(t, err)
	var buf bytes.Buffer
	for _, f := range frags {
		require.NoError(t, translate.PrintFile(&buf, f))
	}
	require.Contains(t, buf.String(), "file npm:lib//index.d.ts package npm:lib//index.d.ts")
	require.Contains(t, buf.String(), "TypeDecl.Interface Thing recv Lib : interface{npm:dep.Base; run func() void}")
	require.Contains(t, buf.String(), "Callable.Function make recv Lib : func(float64) npm:lib.Thing")
}

// A type's base row (Thing extends Base) is anonymous: the declaration index publishes only declarations a consumer
// names, every one with a symbol kind and a name, none of them a base.
func TestBuildStubsIndexesNoBase(t *testing.T) {
	l, err := NewWithStandard()
	require.NoError(t, err)
	outs, err := l.BuildStubs(context.Background(), stubFixture)
	require.NoError(t, err)
	lib := outs[0]
	frags, err := stubFragments(lib.Record, nil)
	require.NoError(t, err)
	bases := 0
	for _, f := range frags {
		for _, k := range f.Decls.Kind {
			if k == model.DeclBase {
				bases++
			}
		}
	}
	require.Positive(t, bases, "the fixture declares a base")
	idx, err := viewStubDecls(lib.Record, nil)
	require.NoError(t, err)
	for s, at := range idx {
		require.NotEqual(t, model.DeclBase, frags[at[0]].Decls.Kind[at[1]], "%+v indexes a base row", s)
		require.NotEqual(t, model.SymUnknown, s.Kind, "%+v", s)
		require.NotEmpty(t, s.Name, "%+v", s)
	}
}

func entrySurface(t *testing.T, record []byte, module string) string {
	t.Helper()
	sfs, err := decodeStubSurfaces(record, nil)
	require.NoError(t, err)
	sf, ok := sfs[module]
	require.True(t, ok, "no surface for %s", module)
	return printSurface(sf)
}

// A stub build without the Standard types, or of a package without package.json, fails loudly.
func TestBuildStubsRefuses(t *testing.T) {
	l, err := NewWithoutArtifacts()
	require.NoError(t, err)
	_, err = l.BuildStubs(context.Background(), stubFixture)
	require.ErrorContains(t, err, "needs the Standard types")
	l, err = NewWithStandard()
	require.NoError(t, err)
	_, err = l.BuildStubs(context.Background(), []StubPackage{{Name: "x", Files: map[string][]byte{"index.d.ts": nil}}})
	require.ErrorContains(t, err, "has no package.json")
}
