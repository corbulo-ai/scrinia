package gql_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// npmLibraries are the held files of the packages in types (by "name@version", their type file), and the package.json and lockfile of a
// program that uses them.
func npmLibraries(types map[string]string) (libs, program map[string]string) {
	libs = map[string]string{}
	var deps, lock []string
	for at, text := range types {
		i := strings.LastIndex(at, "@")
		name, version := at[:i], at[i+1:]
		sum := "sha512-" + base64.StdEncoding.EncodeToString([]byte(at))
		dir := "npm/" + name + "/@v/" + version + "/"
		libs[dir+"VERIFIED"] = sum + "\n"
		libs[dir+"package.json"] = fmt.Sprintf(`{"name":%q,"version":%q,"main":"index.js","types":"index.d.ts"}`, name, version)
		libs[dir+"index.js"] = ""
		libs[dir+"index.d.ts"] = text
		deps = append(deps, fmt.Sprintf("%q:%q", name, version))
		lock = append(lock, fmt.Sprintf(`"node_modules/%s":{"version":%q,"resolved":"https://registry.npmjs.org/%s/-/x-%s.tgz","integrity":%q}`, name, version, name, version, sum))
	}
	return libs, map[string]string{
		"package.json":      `{"name":"x","dependencies":{` + strings.Join(deps, ",") + `}}`,
		"package-lock.json": `{"name":"x","lockfileVersion":3,"packages":{"":{"name":"x"},` + strings.Join(lock, ",") + `}}`,
		"tsconfig.json":     `{"compilerOptions":{"module":"commonjs","target":"es2022","esModuleInterop":true,"strict":true}}`,
	}
}

// TestLibraryNames: a call of a library goes by the name its rules have, in each form its types may state it and its users may import
// it: a global namespace that the package's module exports, a module without a default that is imported as one, and a class exported
// as the default and by its name.
func TestLibraryNames(t *testing.T) {
	libs, files := npmLibraries(map[string]string{
		"handlebars@4.7.9": `declare namespace Handlebars {
  export function compile(input: any): (context: any) => string;
  export function create(): typeof Handlebars;
}
declare module "handlebars" { export = Handlebars; }
`,
		"mustache@4.2.0": `export const name: string;
export function render(template: string, view: any): string;
`,
		"ioredis@5.8.2": `declare class Commander { eval(script: string, keys: number): Promise<unknown>; }
declare class Redis extends Commander { constructor(port?: number); }
interface Redis { on(name: string): void }
export default Redis;
export { Redis };
`,
		"own-module@1.0.0": `export const __esModule: true;
export function render(template: string): string;
`,
	})
	files["a.ts"] = `import Handlebars from "handlebars";
import * as HB from "handlebars";
import { compile } from "handlebars";
import Mustache from "mustache";
import { render } from "mustache";
import Redis from "ioredis";
import Own from "own-module";
export function f(a: string, r: Redis) {
  Handlebars.compile(a); // template
  HB.compile(a); // template
  compile(a); // template
  Handlebars.create().compile(a); // template
  Mustache.render(a, {}); // template
  render(a, {}); // template
  r.eval(a, 0); // code
  new Redis().eval(a, 0); // code
  Own.render(a); // none
}
`
	h := heldfixture.HoldLibraries(t, files, libs)
	require.Empty(t, h.Failed)
	for _, name := range []string{"npm:handlebars.compile", "npm:mustache.render", "npm:ioredis.Redis.eval", "npm:own-module.render"} {
		var v struct {
			Ops struct{ Rows []struct{ Place string } }
		}
		askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(callee: ["`+name+`"]) { rows { place } } }`, &v)
		var got []string
		for _, r := range v.Ops.Rows {
			got = append(got, r.Place)
		}
		want := map[string][]string{"npm:handlebars.compile": {"a.ts:9", "a.ts:10", "a.ts:11", "a.ts:12"}, "npm:mustache.render": {"a.ts:13", "a.ts:14"},
			"npm:ioredis.Redis.eval": {"a.ts:15", "a.ts:16"}}[name]
		require.ElementsMatch(t, want, got, name)
	}
	var v struct {
		Ops struct {
			Rows []struct {
				Place     string
				Arguments []struct{ Role []string }
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(op: [Call], in: "a.ts") { rows { place arguments { role } } } }`, &v)
	roles := map[string][]string{}
	for _, r := range v.Ops.Rows {
		if len(r.Arguments) > 0 && len(r.Arguments[0].Role) > 0 {
			roles[r.Place] = r.Arguments[0].Role
		}
	}
	want := map[string][]string{"a.ts:15": {"Code"}, "a.ts:16": {"Code"}}
	for line := 9; line <= 14; line++ {
		want[fmt.Sprintf("a.ts:%d", line)] = []string{"Template"}
	}
	require.Equal(t, want, roles)
}

// TestLibraryNames_jsx: the elements of a file go by the name of the runtime that its configuration names.
func TestLibraryNames_jsx(t *testing.T) {
	libs, files := npmLibraries(map[string]string{"react@19.0.0": "export function useState(a: any): any;\n"})
	libs["npm/react/@v/19.0.0/jsx-runtime.d.ts"] = "export function jsx(type: any, props: any, key?: any): any;\nexport function jsxs(type: any, props: any, key?: any): any;\n"
	libs["npm/react/@v/19.0.0/jsx-runtime.js"] = ""
	files["tsconfig.json"] = `{"compilerOptions":{"module":"commonjs","target":"es2022","jsx":"react-jsx"}}`
	files["a.tsx"] = "export const a = <p>a</p>;\n"
	h := heldfixture.HoldLibraries(t, files, libs)
	require.Empty(t, h.Failed)
	var v struct {
		Ops struct{ Rows []struct{ Place string } }
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(callee: ["npm:react/jsx-runtime.jsx"]) { rows { place } } }`, &v)
	require.Len(t, v.Ops.Rows, 1)
	require.Equal(t, "a.tsx:1", v.Ops.Rows[0].Place)
}

// TestDeclareGlobalMerges: a module that declares a standard type again, empty or with a member more, adds to it: a value of the type
// has the members of both.
func TestDeclareGlobalMerges(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"package.json": `{"name":"x"}`, "tsconfig.json": `{"compilerOptions":{"strict":true,"target":"es2022"}}`,
		"more.ts": "export {};\ndeclare global {\n  interface Uint8Array {}\n  interface AbortSignal { reasonText(): string }\n}\n",
		"a.ts": `import "./more";
export function f(a: Uint8Array, s: AbortSignal) {
  a.set([1]);
  s.throwIfAborted();
  return a.subarray(1).indexOf(2) + s.reasonText();
}
`})
	var v struct {
		Ops struct {
			Rows []struct {
				Place  string
				Callee []struct{ Name string }
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(op: [Call], in: "a.ts") { rows { place callee { name } } } }`, &v)
	got := map[string][]string{}
	for _, r := range v.Ops.Rows {
		for _, c := range r.Callee {
			got[r.Place] = append(got[r.Place], c.Name)
		}
	}
	require.Equal(t, []string{"globalThis.Uint8Array.set"}, got["a.ts:3"])
	require.Equal(t, []string{"globalThis.AbortSignal.throwIfAborted"}, got["a.ts:4"])
	require.ElementsMatch(t, []string{"globalThis.Uint8Array.subarray", "globalThis.Uint8Array.indexOf", "more.ts.global.AbortSignal.reasonText"}, got["a.ts:5"])
}
