package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOutputRoot: the directory a configuration compiles from, by the rule of TypeScript 5.9.3: the one it states, with
// composite its own, else the deepest one holding every file of its program that is no declaration; "" where an import that
// is resolved neither to a file nor to a package leaves that open.
func TestOutputRoot(t *testing.T) {
	t.Parallel()
	const one, pkg = "export const at = 1;\n", `{"name": "app", "dependencies": {"left": "1.0.0"}}`
	config := func(options, rest string) string {
		return `{"compilerOptions": {"outDir": "dist", "module": "commonjs"` + options + `}` + rest + `}`
	}
	include := `, "include": ["src"]`
	for _, c := range []struct {
		name  string
		files map[string]string
		root  string
	}{
		{"an import within", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import { at } from './in/a';\n", "app/src/in/a.ts": one}, "app/src"},
		{"an import from outside", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import { at } from '../lib/a';\n", "app/lib/a.ts": one}, "app"},
		{"through a file it imports", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import './b';\n", "app/src/b.ts": "import '../lib/a';\n", "app/lib/a.ts": "import '../../far/c';\n", "far/c.ts": one}, "."},
		{"a type from outside", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import type { A } from '../lib/a';\n", "app/lib/a.ts": "export type A = 1;\n"}, "app"},
		{"a declaration from outside", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import type { A } from '../lib/a';\n", "app/lib/a.d.ts": "export type A = 1;\n"}, "app/src"},
		{"rootDir", map[string]string{"app/tsconfig.json": config(`, "rootDir": "src"`, include), "app/src/main.ts": "import '../lib/a';\n", "app/lib/a.ts": one}, "app/src"},
		{"rootDir outside the checkout", map[string]string{"tsconfig.json": config(`, "rootDir": ".."`, include), "src/main.ts": one}, ""},
		{"rootDir from the directory of the configuration", map[string]string{"base/tsconfig.json": config(`, "rootDir": "${configDir}/src"`, ""), "app/tsconfig.json": `{"extends": "../base/tsconfig.json", "compilerOptions": {"outDir": "dist"}, "include": ["src"]}`, "app/src/in/main.ts": one}, "app/src"},
		{"composite", map[string]string{"app/tsconfig.json": config(`, "composite": true`, include), "app/src/main.ts": one}, "app"},
		{"an absent file", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import './made';\n"}, ""},
		{"an absent file loaded by an expression", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "export const f = (n: string) => import(n);\n"}, "app/src"},
		{"a style sheet", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import '../a.css';\n"}, "app/src"},
		{"a package", map[string]string{"app/package.json": pkg, "app/tsconfig.json": config("", include), "app/src/main.ts": "import 'left';\nimport 'node:fs';\n"}, "app/src"},
		{"a mapped name of a file", map[string]string{"app/package.json": pkg, "app/tsconfig.json": config(`, "paths": {"*": ["./lib/*"]}`, include), "app/src/main.ts": "import 'a';\n", "app/lib/a.ts": one}, "app"},
		{"a mapped name of a package", map[string]string{"app/package.json": pkg, "app/tsconfig.json": config(`, "paths": {"*": ["./lib/*"]}`, include), "app/src/main.ts": "import 'left';\n"}, "app/src"},
		{"a mapped name of neither", map[string]string{"app/package.json": pkg, "app/tsconfig.json": config(`, "paths": {"*": ["./lib/*"]}`, include), "app/src/main.ts": "import 'made';\n"}, ""},
		{"package.json", map[string]string{"app/package.json": pkg, "app/tsconfig.json": config(`, "resolveJsonModule": true`, include), "app/src/main.ts": "import p from '../package.json';\n"}, "app"},
		{"package.json, not taken", map[string]string{"app/package.json": pkg, "app/tsconfig.json": config("", include), "app/src/main.ts": "const p = require('../package.json');\n"}, "app/src"},
		{"a JSON file within", map[string]string{"app/tsconfig.json": config(`, "resolveJsonModule": true`, include), "app/src/main.ts": "import p from './a.json';\n"}, "app/src"},
		{"a JSON file outside, held or not", map[string]string{"app/tsconfig.json": config(`, "resolveJsonModule": true`, include), "app/src/main.ts": "import p from '../a.json';\n"}, ""},
		{"JavaScript it does not take", map[string]string{"app/tsconfig.json": config("", include), "app/src/main.ts": "import '../lib/a.js';\n", "app/lib/a.js": "exports.a = 1;\n"}, "app/src"},
		{"JavaScript it takes", map[string]string{"app/tsconfig.json": config(`, "allowJs": true`, include), "app/src/main.ts": "import '../lib/a.js';\n", "app/lib/a.js": "exports.a = 1;\n"}, "app"},
		{"a project it references", map[string]string{"app/tsconfig.json": config("", include+`, "references": [{"path": "../lib"}]`), "app/src/main.ts": "import '../../lib/a';\n",
			"lib/tsconfig.json": config(`, "composite": true`, ""), "lib/a.ts": one}, "app/src"},
		{"a base that is not there", map[string]string{"app/tsconfig.json": `{"extends": "@x/base", "compilerOptions": {"outDir": "dist"}, "include": ["src"]}`, "app/src/main.ts": one}, ""},
		{"a configuration only a command names", map[string]string{"app/tsconfig.build.json": config("", include), "app/src/main.ts": "import '../lib/a';\n", "app/lib/a.ts": one}, "app"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := planOf(t, c.files, nil)
			found := false
			for _, o := range p.m.outputs {
				if dirOf(o.config) == "app" || o.config == "tsconfig.json" {
					found = true
					require.Equal(t, c.root, o.root, o.config)
				}
			}
			require.True(t, found)
		})
	}
}
