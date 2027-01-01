package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// decoratedProgram is a fastify server whose services are put on it by decorate and called by a route of another file.
func decoratedProgram(decorate string) (files, libraries map[string]string) {
	return map[string]string{
			"package.json":      `{"name":"m","version":"1.0.0","dependencies":{"fastify":"5.0.0"}}`,
			"package-lock.json": `{"name":"m","version":"1.0.0","lockfileVersion":3,"packages":{"":{"name":"m","version":"1.0.0","dependencies":{"fastify":"5.0.0"}},"node_modules/fastify":{"version":"5.0.0","resolved":"https://registry.npmjs.org/fastify/-/fastify-5.0.0.tgz","integrity":"sha512-a29h"}}}`,
			"tsconfig.json":     `{"compilerOptions":{"strict":true,"module":"commonjs","target":"es2020"}}`,
			"types.d.ts": `import "fastify";
import { TSecret } from "./secret";
declare module "fastify" {
  interface FastifyInstance { services: { secret: TSecret } }
  interface FastifyRequest { who: { secret: TSecret } }
}
`,
			"zod.d.ts": `import { FastifyInstance } from "fastify";
declare global { type Server = FastifyInstance<string> }
`,
			"secret.ts": `export type TSecret = ReturnType<typeof secretFactory>;
export const secretFactory = (dep: string) => {
  const getSecret = async (id: string) => dep + id;
  return { getSecret };
};
`,
			"route.ts": `import { FastifyRequest } from "fastify";
export const register = async (server: Server) => {
  server.services.secret.getSecret("x");
};
export const handle = (req: FastifyRequest) => req.who.secret.getSecret("y");
`,
			"app.ts": `import { secretFactory } from "./secret";
export const main = async (server: Server, name: "services") => {
  const secretService = secretFactory("d");
  ` + decorate + `
};
`}, map[string]string{
			"npm/fastify/@v/5.0.0/package.json": `{"name":"fastify","version":"5.0.0","main":"fastify.js","types":"fastify.d.ts"}`,
			"npm/fastify/@v/5.0.0/fastify.js":   "module.exports = function fastify() { return {}; };\n",
			"npm/fastify/@v/5.0.0/fastify.d.ts": `import { FastifyInstance } from './types/instance'
import { FastifyRequest } from './types/request'
declare namespace fastify {
  export type { FastifyInstance, FastifyRequest }
}
declare function fastify(): FastifyInstance
export = fastify
`,
			"npm/fastify/@v/5.0.0/types/instance.d.ts": `import { FastifyRequest } from './request'
type DecorationMethod<This, Return = This> = { <T>(property: string | symbol, value: T, dependencies?: string[]): Return }
export interface FastifyInstance<T = string> {
  raw: T;
  decorate: DecorationMethod<FastifyInstance<T>>;
  decorateRequest: DecorationMethod<FastifyRequest, FastifyInstance<T>>;
}
`,
			"npm/fastify/@v/5.0.0/types/request.d.ts": "export interface FastifyRequest { id: string }\n",
			"npm/fastify/@v/5.0.0/VERIFIED":           "sha512-a29h\n",
		}
}

// TestDecorated: what fastify's decorate puts on the server is what a route calls through it, and the function put there has the route as
// its caller; decorateRequest the same for the request. A name that is no literal text, a property the program declares nowhere, and
// an accessor put none there: the call stays open, and nothing is made up.
func TestDecorated(t *testing.T) {
	t.Parallel()
	const fn = "secret.ts.secretFactory.getSecret"
	for name, tc := range map[string]struct {
		decorate     string
		route, other []string // the callees of the call in the route, and of the one in the handler
		callers      []string
	}{
		"decorate":           {`server.decorate("services", { secret: secretService });`, []string{fn}, nil, []string{"route.ts:3"}},
		"decorate, typed":    {`server.decorate<Server["services"]>("services", { secret: secretService });`, []string{fn}, nil, []string{"route.ts:3"}},
		"decorateRequest":    {`server.decorateRequest("who", { secret: secretService });`, nil, []string{fn}, []string{"route.ts:5"}},
		"a name not written": {`server.decorate(name, { secret: secretService });`, nil, nil, nil},
		"declared nowhere":   {`server.decorate("service", { secret: secretService });`, nil, nil, nil},
		"an accessor":        {`server.decorate("services", { getter() { return { secret: secretService }; } });`, nil, nil, nil},
		"not fastify's":      {`({ decorate(n: string, v: unknown) {} }).decorate("services", { secret: secretService });`, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := heldfixture.HoldLibraries(t, func() map[string]string { f, _ := decoratedProgram(tc.decorate); return f }(),
				func() map[string]string { _, l := decoratedProgram(""); return l }())
			require.Empty(t, h.Failed)
			type rows struct {
				Rows []struct{ Callee []struct{ Name string } }
			}
			var got struct {
				Route, Other rows
				Functions    struct {
					Rows []struct {
						Callers struct{ Rows []struct{ Place string } }
					}
				}
			}
			askHeld(t, h, `{ route: at(place: "route.ts:3", op: [Call]) { rows { callee { name } } } other: at(place: "route.ts:5", op: [Call]) { rows { callee { name } } }
				functions(named: "`+fn+`") { rows { callers { rows { place } } } } }`, &got)
			names := func(r rows) (out []string) {
				for _, x := range r.Rows {
					for _, c := range x.Callee {
						out = append(out, c.Name)
					}
				}
				return out
			}
			require.Equal(t, tc.route, names(got.Route))
			require.Equal(t, tc.other, names(got.Other))
			require.Len(t, got.Functions.Rows, 1)
			var callers []string
			for _, c := range got.Functions.Rows[0].Callers.Rows {
				callers = append(callers, c.Place)
			}
			require.Equal(t, tc.callers, callers)
		})
	}
}

// TestDecorated_byATest: what a test alone puts on the server, a mock, is nothing that a route runs; what another file of the program puts
// there is.
func TestDecorated_byATest(t *testing.T) {
	t.Parallel()
	const own = "secret.ts.secretFactory.getSecret"
	for file, want := range map[string][]string{"app.test.ts": {own}, "more.ts": {"more.ts.mock", own}} {
		files, libraries := decoratedProgram(`server.decorate("services", { secret: secretService });`)
		files[file] = `export const mock = async (id: string) => "mocked " + id;
export const put = (server: Server) => { server.decorate("services", { secret: { getSecret: mock } }); };
`
		h := heldfixture.HoldLibraries(t, files, libraries)
		require.Empty(t, h.Failed)
		var got struct {
			At struct {
				Rows []struct{ Callee []struct{ Name string } }
			}
		}
		askHeld(t, h, `{ at(place: "route.ts:3", op: [Call]) { rows { callee { name } } } }`, &got)
		require.Len(t, got.At.Rows, 1)
		var names []string
		for _, c := range got.At.Rows[0].Callee {
			names = append(names, c.Name)
		}
		require.ElementsMatch(t, want, names, file)
	}
}
