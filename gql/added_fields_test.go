package gql_test

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// addedProgram is a program with a library web that exports its types as fastify does: one value with export =, the types passed on in its
// namespace from a file below. types.d.ts adds services to the library's Server, more.d.ts adds store, aug.ts adds to an interface
// of the program's own, and env.d.ts to a global one.
var addedProgram = map[string]string{
	"package.json":      `{"name":"m","version":"1.0.0","dependencies":{"web":"1.0.0"}}`,
	"package-lock.json": `{"name":"m","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"m","version":"1.0.0","dependencies":{"web":"1.0.0"}},"node_modules/web":{"version":"1.0.0","resolved":"https://registry.npmjs.org/web/-/web-1.0.0.tgz","integrity":"sha512-a29h"}}}`,
	"tsconfig.json":     `{"compilerOptions":{"strict":true,"module":"commonjs","target":"es2020"}}`,
	"types.d.ts": `import "web";
import { TSecret } from "./secret";
declare module "web" {
  interface Server { services: { secret: TSecret } }
}
`,
	"more.d.ts": `import "web";
declare module "web" {
  interface Server { store: { user: string }; reset(): void }
}
`,
	"own.ts": "export interface Own { y: string }\n",
	"aug.ts": `import "./own";
declare module "./own" {
  interface Own { services: { secret: string } }
}
`,
	"env.d.ts": `export {};
declare global {
  interface Shared { services: { secret: string } }
}
`,
	"secret.ts": `export type TSecret = ReturnType<typeof secretFactory>;
export const secretFactory = (dep: string) => {
  const getSecret = async (id: string) => dep + id;
  return { getSecret };
};
`,
	"alias.ts": `import { Server } from "web";
import { Own } from "./own";
export type Alias = Server;
export type Generic<T> = Server<T>;
export type Both = Server & { extra: string };
export interface Derived extends Server { extra: string }
export type OwnAlias = Own;
export type Maybe = Server | undefined;
export type Either = Server | Derived;
export type Other = Server | { services: { secret: string } };
export type Part = Partial<Server>;
export type Fixed = Readonly<Server>;
export type Mapped = { [K in keyof Server]: Server[K] };
`,
}

var addedLibrary = map[string]string{
	"npm/web/@v/1.0.0/package.json": `{"name":"web","version":"1.0.0","main":"web.js","types":"web.d.ts"}`,
	"npm/web/@v/1.0.0/web.js":       "module.exports = function web() { return {}; };\n",
	"npm/web/@v/1.0.0/web.d.ts": `import { Server } from './types/server'
declare namespace web {
  export type { Server }
  export const web: () => Server
}
declare function web(): Server
export = web
`,
	"npm/web/@v/1.0.0/types/server.d.ts": "export interface Server<T = string> { raw: T; get(url: string): void }\n",
	"npm/web/@v/1.0.0/VERIFIED":          "sha512-a29h\n",
}

// addedRead is the place where the field that expression e, over a server of type typ, reads is declared; "" where that is not known.
func addedRead(t *testing.T, imp, typ, e string) string {
	t.Helper()
	files := maps.Clone(addedProgram)
	files["route.ts"] = imp + "\nexport const register = (server: " + typ + ") => " + e + ";\n"
	h := heldfixture.HoldLibraries(t, files, addedLibrary)
	require.Empty(t, h.Failed)
	var got struct {
		At struct {
			Rows []struct {
				Access struct {
					Path     string
					Variable struct{ Place *string }
				}
			}
		}
	}
	askHeld(t, h, `{ at(place: "route.ts:2", op: [FieldRead]) { rows { access { path variable { place } } } } }`, &got)
	require.NotEmpty(t, got.At.Rows)
	if p := got.At.Rows[0].Access.Variable.Place; p != nil {
		return *p
	}
	return ""
}

// TestAddedFields: a field that a file adds to an interface of another module (declare module) is the field of that interface wherever it is
// named: directly, through an alias, generic or not, an intersection, a derived interface, a union whose terms agree and a
// type made of its keys; whatever file adds it, and of a module of the program as of a library. Of a union of which only one term has the
// field added, no one declaration is named.
func TestAddedFields(t *testing.T) {
	t.Parallel()
	const alias = `import { Alias, Generic, Both, Derived, OwnAlias, Maybe, Either, Other, Part, Fixed, Mapped } from "./alias";`
	for name, tc := range map[string]struct{ imp, typ, read, want string }{
		"named directly":            {`import { Server } from "web";`, "Server", "server.services", "types.d.ts:4"},
		"by a second file":          {`import { Server } from "web";`, "Server", "server.store", "more.d.ts:3"},
		"alias":                     {alias, "Alias", "server.services", "types.d.ts:4"},
		"alias, second file":        {alias, "Alias", "server.store", "more.d.ts:3"},
		"generic alias":             {alias, "Generic<number>", "server.services", "types.d.ts:4"},
		"intersection":              {alias, "Both", "server.services", "types.d.ts:4"},
		"derived":                   {alias, "Derived", "server.services", "types.d.ts:4"},
		"own module, directly":      {`import { Own } from "./own";`, "Own", "server.services", "aug.ts:3"},
		"own module, alias":         {alias, "OwnAlias", "server.services", "aug.ts:3"},
		"global":                    {"export {};", "Shared", "server.services", "env.d.ts:3"},
		"or undefined":              {alias, "Maybe", "server!.services", "types.d.ts:4"},
		"union of two that have it": {alias, "Either", "server.services", "types.d.ts:4"},
		"partial":                   {alias, "Part", "server.services", "types.d.ts:4"},
		"readonly":                  {alias, "Fixed", "server.services", "types.d.ts:4"},
		"mapped over its keys":      {alias, "Mapped", "server.services", "types.d.ts:4"},
		"a union that disagrees":    {alias, "Other", "server.services", ""},
		"a field nobody adds":       {alias, "Alias", "(server as any as Alias).none", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, addedRead(t, tc.imp, tc.typ, tc.read))
		})
	}
}

// TestAddedFields_callee: what a program writes into an added field is what a call through it runs, and the function called has the caller.
func TestAddedFields_callee(t *testing.T) {
	t.Parallel()
	files := maps.Clone(addedProgram)
	files["route.ts"] = `import { Alias } from "./alias";
export const register = async (server: Alias) => server.services.secret.getSecret("x");
`
	files["app.ts"] = `import { Alias } from "./alias";
import { secretFactory } from "./secret";
export const main = (server: Alias) => { server.services = { secret: secretFactory("d") }; };
`
	h := heldfixture.HoldLibraries(t, files, addedLibrary)
	require.Empty(t, h.Failed)
	var got struct {
		At struct {
			Rows []struct{ Callee []struct{ Name string } }
		}
		Functions struct {
			Rows []struct {
				Callers struct{ Rows []struct{ Place string } }
			}
		}
	}
	askHeld(t, h, `{ at(place: "route.ts:2", op: [Call]) { rows { callee { name } } } functions(named: "secret.ts.secretFactory.getSecret") { rows { callers { rows { place } } } } }`, &got)
	var callees []string
	for _, r := range got.At.Rows {
		for _, c := range r.Callee {
			callees = append(callees, c.Name)
		}
	}
	require.Contains(t, callees, "secret.ts.secretFactory.getSecret")
	require.Len(t, got.Functions.Rows, 1)
	require.Equal(t, []struct{ Place string }{{"route.ts:2"}}, got.Functions.Rows[0].Callers.Rows)
}
