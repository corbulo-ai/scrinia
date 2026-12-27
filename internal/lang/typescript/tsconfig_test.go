package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// configOf is the project configuration labelled label in p, with its index.
func configOf(t *testing.T, p *plan, label string) (int, *config) {
	t.Helper()
	for ci, c := range p.configs {
		if c.label == label {
			return ci, c
		}
	}
	t.Fatalf("no configuration %s", label)
	return 0, nil
}

// A base package an extends names that is not in the checkout (an npm package such as @some/tsconfig, not
// installed) does not make the configuration unreadable: its own baseUrl and paths apply and the missing base is
// a named gap. The three imports of src/app/main.ts resolve as tsc resolves them with the file's own options:
// "./b" relative, "app/util" through baseUrl "src", "~/lib" through paths "~/*" → "shared/*" against baseUrl.
func TestConfigWithMissingNpmBaseIsUsable(t *testing.T) {
	t.Parallel()
	p := planOf(t, map[string]string{
		"tsconfig.json": `{"extends": "@some/tsconfig", "compilerOptions": {"baseUrl": "src", "paths": {"~/*": ["shared/*"]}}}`,
		"src/app/main.ts": "import { b } from './b';\nimport { u } from 'app/util';\nimport { l } from '~/lib';\n" +
			"export const all = [b, u, l];\n",
		"src/app/b.ts":      "export const b = 1;\n",
		"src/app/util.ts":   "export const u = 2;\n",
		"src/shared/lib.ts": "export const l = 3;\n",
	}, nil)
	ci, c := configOf(t, p, "tsconfig.json")
	require.Empty(t, c.err)
	require.Equal(t, []missingBase{{config: "tsconfig.json", spec: "@some/tsconfig"}}, c.missing)
	f, ok := p.byPath["src/app/main.ts"]
	require.True(t, ok)
	var got []string
	for _, o := range p.res[ci][f] {
		require.Equal(t, outExact, o.kind, "%+v", o)
		got = append(got, o.alts[0].path)
	}
	require.Equal(t, []string{"src/app/b.ts", "src/app/util.ts", "src/shared/lib.ts"}, got)
}

// A path of a base that starts with ${configDir} counts from the directory of the configuration that extends it, wherever
// the option is one of paths: baseUrl, paths, include, exclude. The control is the same path without it, which counts from
// the base's directory, and in paths from its baseUrl (typescriptlang.org/tsconfig, paths). By hand, for app/tsconfig.json: its program is app/src without app/src/gen, and "helper" and "~/lib"
// are app/src/helper.ts and app/shared/lib.ts; the base's own directory holds a file of each name too.
func TestConfigDirOfABase(t *testing.T) {
	t.Parallel()
	of := func(dir string) (included, imports []string) {
		p := planOf(t, map[string]string{
			"base/tsconfig.json":     `{"compilerOptions": {"module": "commonjs", "baseUrl": "` + dir + `/src", "paths": {"~/*": ["` + dir + `/shared/*"]}}, "include": ["` + dir + `/src"], "exclude": ["` + dir + `/src/gen"]}`,
			"app/tsconfig.json":      `{"extends": "../base/tsconfig.json"}`,
			"app/src/main.ts":        "import 'helper';\nimport '~/lib';\n",
			"app/src/helper.ts":      "export const u = 1;\n",
			"app/src/gen/g.ts":       "export const g = 1;\n",
			"app/shared/lib.ts":      "export const l = 1;\n",
			"base/src/helper.ts":     "export const u = 2;\n",
			"base/src/shared/lib.ts": "export const l = 2;\n",
		}, nil)
		_, c := configOf(t, p, "app/tsconfig.json")
		for _, f := range p.included(c) {
			included = append(included, p.files[f].Path)
		}
		r := p.newResolver(c)
		for _, fc := range p.headers[p.byPath["app/src/main.ts"]].Facts {
			o := r.resolve("app/src/main.ts", fc)
			require.Equal(t, outExact, o.kind, "%+v", o)
			imports = append(imports, o.alts[0].path)
		}
		return included, imports
	}
	included, imports := of("${configDir}")
	require.Equal(t, []string{"app/src/helper.ts", "app/src/main.ts"}, included)
	require.Equal(t, []string{"app/src/helper.ts", "app/shared/lib.ts"}, imports)
	included, imports = of(".")
	require.Equal(t, []string{"base/src/helper.ts", "base/src/shared/lib.ts"}, included)
	require.Equal(t, []string{"base/src/helper.ts", "base/src/shared/lib.ts"}, imports)
}

// A base in the checkout that does not parse, and an extends cycle, still make the configuration unreadable
// (Configuration), and every import of its files is unresolved for that reason; no gap is recorded for them.
func TestConfigWithBrokenBaseOrCycleStillFails(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"broken base": {
			"tsconfig.json": `{"extends": "./base.json", "compilerOptions": {"baseUrl": "."}}`,
			"base.json":     `{"compilerOptions": {`,
		},
		"cycle": {
			"tsconfig.json": `{"extends": "./a.json"}`,
			"a.json":        `{"extends": "./b.json"}`,
			"b.json":        `{"extends": "./a.json"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files["src/main.ts"] = "import { b } from './b';\nexport const x = b;\n"
			files["src/b.ts"] = "export const b = 1;\n"
			p := planOf(t, files, nil)
			ci, c := configOf(t, p, "tsconfig.json")
			require.NotEmpty(t, c.err)
			require.Equal(t, model.ReasonConfiguration, c.errReason)
			require.Empty(t, c.missing)
			if name == "cycle" {
				require.Contains(t, c.err, "extends cycle")
			}
			require.NotEmpty(t, p.res[ci], "src/main.ts is under the configuration")
			for _, outs := range p.res[ci] {
				for _, o := range outs {
					require.Equal(t, outUnresolved, o.kind)
					require.Equal(t, model.ReasonConfiguration, o.reason)
				}
			}
		})
	}
}

// A call of a name whose import did not resolve is open for the import's own reason: under an unreadable
// tsconfig.json every import is unresolved Configuration, so the calls f() (relative ./lib) and g() (package pkg)
// are Open Configuration, not MissingDependency (a module outside the checkout). Control: under a readable
// configuration pkg is not in the checkout, so g() is Open MissingDependency, and f() resolves.
func TestCallThroughUnresolvedImportCarriesItsReason(t *testing.T) {
	t.Parallel()
	check := func(config string, want ...string) {
		t.Helper()
		files := map[string]string{
			"tsconfig.json": config,
			"lib.ts":        "export function f() {}\n",
			"main.ts":       "import { f } from './lib';\nimport { g } from 'pkg';\nexport function h() { f(); g(); }\n",
		}
		r := translateFailing(t, files)
		b, ok := r.bodies["h"]
		require.True(t, ok)
		o := r.origin["h"]
		facts, anchors, err := langtest.RowFacts(fx.NewSource([]byte(files[o.Path])), o.Start, b)
		require.NoError(t, err)
		require.Empty(t, fx.Check(want, nil, facts, anchors))
	}
	check(`{"compilerOptions": {`, "L3 `f()` prov Resolved Open Configuration", "L3 `g()` prov Resolved Open Configuration")
	check(`{"compilerOptions": {"module": "esnext", "moduleResolution": "bundler"}}`,
		"no L3 `f()` prov Resolved Open Configuration", "L3 `g()` prov Resolved Open MissingDependency")
}
