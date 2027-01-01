package gql_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// ownRouter is a program with a router of its own, in each form a registration has: the path and the function in one call, wrapped or
// not; the function given to a later call of the chain, twice for two versions, and to one on a local; the path alone beside an options
// object that names the method. none.ts has calls of the same look that register nothing.
var ownRouter = map[string]string{
	"package.json": `{"name": "s", "version": "1.0.0"}`,
	"constants.ts": "export const ROOT = '/api/things';\nexport const ROUTES = { LIST: `${ROOT}`, ONE: `${ROOT}/{id}`, DELETE: ROOT + '/_delete' };\nexport const PRIV = { READ: 'things-read', ALL: 'things-all' } as const;\n",
	"handlers.ts": `export const list = async (ctx: any, req: any, res: any) => res.ok();
export const one = async (ctx: any, req: any, res: any) => res.ok();
export async function create(ctx: any, req: any, res: any) { return res.ok(); }
export const update = async (ctx: any, req: any, res: any) => res.ok();
export const copy = async (ctx: any, req: any, res: any) => res.ok();
export const copy2 = async (ctx: any, req: any, res: any) => res.ok();
export const build = (deps: { save(id: string): void }) => async (ctx: any, req: any, res: any) => res.ok(deps);
export const wrap = (h: any) => async (a: any, b: any, c: any) => h(a, b, c);
`,
	"router.ts": `export interface Options { path: string; [k: string]: any }
export class Router {
  private routes: any[] = [];
  get(o: Options, h: any) { this.routes.push(['get', o, h]); }
  post(o: Options, h: any) { this.routes.push(['post', o, h]); }
  put(o: Options, h: any) { this.routes.push(['put', o, h]); }
  delete(o: Options, h: any) { this.routes.push(['delete', o, h]); }
}
export interface Route { addVersion(o: any, h: any): Route }
export interface Versioned { get(o: Options): Route; post(o: Options): Route; put(o: Options): Route }
`,
	"plain.ts": `import type { Router } from './router';
import { ROUTES, PRIV } from './constants';
import { list, create, update, wrap } from './handlers';

const config = (privileges: string[], access: string) => ({ access, security: { authz: { requiredPrivileges: privileges } } });
const ring: any = { ...ring.a, ...ring.b, ...ring.c, ...ring.d };
const READ = config([PRIV.READ], 'public');

export function plain(router: Router, base: string) {
  router.get({ path: ROUTES.LIST, security: { authz: { requiredPrivileges: [PRIV.READ] } } }, list); // want Get /api/things list [security.authz.requiredPrivileges=things-read]
  router.post({ path: ROUTES.LIST, security: { authz: { requiredPrivileges: [PRIV.ALL] } } }, wrap(create)); // want Post /api/things create [security.authz.requiredPrivileges=things-all]
  router.put({ path: ROUTES.ONE, security: { authz: { requiredPrivileges: [PRIV.ALL] } } }, update); // want Put /api/things/{id} update [security.authz.requiredPrivileges=things-all]
  router.delete({ path: ROUTES.DELETE, security: { authz: { enabled: false, reason: 'the service asks' } } }, async (c: any) => c); // want Delete /api/things/_delete func1 [security.authz.enabled=false security.authz.reason=the service asks]
  router.get({ ...READ, path: '/api/spread' }, list); // want Get /api/spread list [access=public security.authz.requiredPrivileges=things-read]
  router.get({ ...READ, ...JSON.parse(base), path: '/api/open' }, list); // want Get /api/open list [...=<dynamic> access=public security.authz.requiredPrivileges=things-read]
  router.get({ ...ring, path: '/api/ring' }, list); // want Get /api/ring list [...=<dynamic>]
  router.post({ path: base + '/x' }, async (c: any) => c); // want Post <dynamic>/x func2 []
}
`,
	"versioned.ts": `import type { Versioned } from './router';
import { ROUTES, PRIV } from './constants';
import { one, copy, copy2, create, update, build } from './handlers';

export function versioned(router: { versioned: Versioned }) {
  const security = { authz: { requiredPrivileges: [{ anyRequired: [PRIV.READ, PRIV.ALL] }] } };
  router.versioned.get({ path: ROUTES.ONE, access: 'public', security }).addVersion({ version: '1' }, one); // want Get /api/things/{id} one [access=public security.authz.requiredPrivileges.anyRequired=things-all security.authz.requiredPrivileges.anyRequired=things-read version=1]
  const route = router.versioned.put({ path: ROUTES.ONE, access: 'public' });
  route.addVersion({ version: '1' }, update); // want Put /api/things/{id} update [access=public version=1]
  router.versioned.post({ path: ROUTES.LIST, access: 'internal' }).addVersion({ version: '1' }, create); // want Post /api/things create [access=internal version=1]
  const two = router.versioned.post({ path: ` + "`${ROUTES.ONE}/copy`" + ` });
  const first = two.addVersion({ version: '1' }, copy); // want Post /api/things/{id}/copy copy [version=1]
  first.addVersion({ version: '2' }, copy2); // want Post /api/things/{id}/copy copy2 [version=2]
  router.versioned.get({ path: '/api/built' }).addVersion({ version: '1' }, build({ save: (id: string) => {} })); // want Get /api/built handlers.ts:7 [version=1]
}
`,
	"endpoint.ts": `const mustBeUser = (c: any) => c;
export function createEndpoint(path: string, options: any, handler: any) { return { path, options, handler }; }
export const a = createEndpoint('/users/a', { method: 'POST', use: [mustBeUser] }, async (c: any) => c); // want Post /users/a func2 [use=<function endpoint.ts.mustBeUser>]
export const b = createEndpoint('/users/b', { method: 'GET' }, async (c: any) => c); // want Get /users/b func3 []
export const c = createEndpoint('/users/c', { method: 'GET' }, async (c: any) => c); // want Get /users/c func4 []
export const d = createEndpoint('/users/d', { method: 'GET' }, async (c: any) => c); // want Get /users/d func5 []
export const e = createEndpoint('/users/e', { method: 'GET' }, async (c: any) => c); // want Get /users/e func6 []
`,
	"none.ts": `import { ROUTES } from './constants';
export async function calls(client: any, done: () => void) {
  await client.fetch({ path: ROUTES.LIST }, done);
  await client.get({ path: ROUTES.LIST });
}
`,
}

func TestRoutesOfAnOwnRouter(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, ownRouter)
	require.Empty(t, h.Failed)
	type rows struct {
		Complete bool
		Gaps     []struct{ Read string }
		Rows     []struct {
			Method, Path, Place string
			OwnRouter           bool
			Handler             *struct{ Name, Place string }
			Options             []string
		}
	}
	ask := func(args, options string) map[string]string {
		var v struct{ Routes rows }
		askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes`+args+` { complete gaps { read } rows(first: 1000) { method path place ownRouter handler { name place } options`+options+` } } }`, &v)
		require.False(t, v.Routes.Complete, "that they are routes is read off their form")
		require.NotEmpty(t, v.Routes.Gaps)
		out := map[string]string{}
		for _, r := range v.Routes.Rows {
			require.True(t, r.OwnRouter)
			require.NotNil(t, r.Handler, "%s %s", r.Place, r.Path)
			name := r.Handler.Name[strings.LastIndexByte(r.Handler.Name, '.')+1:]
			if strings.HasPrefix(r.Handler.Place, "handlers.ts") && strings.HasPrefix(name, "func") {
				name = r.Handler.Place // a function without a name of its own, by where it is
			}
			out[r.Place] = r.Method + " " + r.Path + " " + name + " [" + strings.Join(r.Options, " ") + "]"
		}
		return out
	}
	want := map[string]string{}
	for f, src := range ownRouter {
		for i, l := range strings.Split(src, "\n") {
			if _, w, ok := strings.Cut(l, "// want "); ok {
				want[f+":"+strconv.Itoa(i+1)] = w
			}
		}
	}
	require.Len(t, want, 19)
	require.Equal(t, want, ask("", ""))
	require.Equal(t, map[string]string{"plain.ts:13": "Delete /api/things/_delete func1 [security.authz.enabled=false]"}, ask(`(method: Delete, in: "plain.ts")`, `(named: "enabled")`))
	require.Len(t, ask(`(prefix: "/users/")`, ""), 5)
}

// Of a method that registers routes, the calls whose path is no constant are routes too, with the path not known; one without a path is
// none. A list of methods is told whole, and each finds the route.
func TestRoutesOfAnOwnRouter_unknownPath(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{
		"package.json": `{"name": "s", "version": "1.0.0"}`,
		"e.ts": `export function createEndpoint(path: any, o: any, h?: any) { return { path, o, h }; }
`,
		"use.ts": `import { createEndpoint } from './e';
export const a = createEndpoint('/a', { method: 'GET' }, async (c: any) => c);
export const b = createEndpoint('/b', { method: ['GET', 'POST'] }, async (c: any) => c);
export const c = createEndpoint('/c', { method: 'GET' }, async (c: any) => c);
export const d = createEndpoint('/d', { method: 'GET' }, async (c: any) => c);
export const e = createEndpoint('/e', { method: 'GET' }, async (c: any) => c);
export const open = (p: string) => createEndpoint(p, { method: 'POST' }, async (c: any) => c);
export const none = createEndpoint({ method: 'POST' }, async (c: any) => c);
export const once = (p: string) => other(p, { method: 'POST' }, async (c: any) => c);
function other(path: any, o: any, h: any) { return { path, o, h }; }
`,
	})
	ask := func(args string) []string {
		var v struct {
			Routes struct {
				Rows []struct {
					Method  *string
					Methods []string
					Path    string
				}
			}
		}
		askGQL(context.Background(), t, h.Reader, newSession(t), "{ routes"+args+" { rows(first: 50) { method methods path } } }", &v)
		var out []string
		for _, r := range v.Routes.Rows {
			require.Equal(t, len(r.Methods) > 1, r.Method == nil)
			out = append(out, strings.Join(r.Methods, ",")+" "+r.Path)
		}
		return out
	}
	require.ElementsMatch(t, []string{"Get /a", "Get,Post /b", "Get /c", "Get /d", "Get /e", "Post <dynamic>"}, ask(""))
	require.ElementsMatch(t, []string{"Get,Post /b", "Post <dynamic>"}, ask("(method: Post)"))
}

// The form is read off the graph, so it is one in every language: here the path is the first argument and the function the last.
func TestRoutesOfAnOwnRouter_languages(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"go": {
			"go.mod": "module m\n\ngo 1.25\n",
			"main.go": `package main

type Router struct{ m map[string]func(string) }

func (r *Router) Get(path string, h func(string))  { r.m["GET "+path] = h }
func (r *Router) Post(path string, h func(string)) { r.m["POST "+path] = h }

const base = "/v1"

func show(string) {}

func main() {
	r := &Router{m: map[string]func(string){}}
	r.Get(base+"/a", show)
	r.Get(base+"/b", show)
	r.Get(base+"/c", show)
	r.Post(base+"/a", show)
	r.Post(base+"/b", func(string) {})
}
`,
		},
		"python": {
			"app.py": `class Router:
    def __init__(self):
        self.m = {}

    def get(self, path, h):
        self.m["GET " + path] = h

    def post(self, path, h):
        self.m["POST " + path] = h


BASE = "/v1"


def show(r):
    return r


def setup(r: Router):
    r.get(BASE + "/a", show)
    r.get(BASE + "/b", show)
    r.get(BASE + "/c", show)
    r.post(BASE + "/a", show)
    r.post(BASE + "/b", lambda r: r)
`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := heldfixture.Hold(t, files)
			var v struct {
				Routes struct {
					Rows []struct {
						Method, Path string
						OwnRouter    bool
						Handler      *struct{ Name string }
					}
				}
			}
			askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes { rows(first: 50) { method path ownRouter handler { name } } } }`, &v)
			var got []string
			for _, r := range v.Routes.Rows {
				require.True(t, r.OwnRouter)
				require.NotNil(t, r.Handler, r.Path)
				got = append(got, r.Method+" "+r.Path)
			}
			require.ElementsMatch(t, []string{"Get /v1/a", "Get /v1/b", "Get /v1/c", "Post /v1/a", "Post /v1/b"}, got)
		})
	}
}

// Fewer calls of the form than five are no routes: one call may as well be a request. The list says that they are there.
func TestRoutesOfAnOwnRouter_few(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for _, f := range []string{"package.json", "constants.ts", "handlers.ts", "router.ts", "none.ts"} {
		files[f] = ownRouter[f]
	}
	files["two.ts"] = "import { list } from './handlers';\nexport function two(r: any) {\n  r.get({ path: '/a' }, list);\n  r.get({ path: '/b' }, list);\n}\n"
	h := heldfixture.Hold(t, files)
	var v struct {
		Routes struct {
			Total    int
			Complete bool
			Gaps     []struct{ Place, Read string }
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ routes { total complete gaps { place read } } }`, &v)
	require.Zero(t, v.Routes.Total)
	require.False(t, v.Routes.Complete)
	require.Len(t, v.Routes.Gaps, 1)
	require.Contains(t, v.Routes.Gaps[0].Read, "2 calls give a method a constant path and a function")
}

// Function.routes has the routes of an own router that the function serves, itself or through what calls it; the list of one that serves
// none is not told as complete, for a registration of another form is not listed. The entries say where these routes are.
func TestRoutesOfAnOwnRouter_ofAFunction(t *testing.T) {
	files := map[string]string{"service.ts": "export function save(id: string) { return id; }\nexport function unused() { return 1; }\n"}
	for p, c := range ownRouter {
		files[p] = c
	}
	files["handlers.ts"] = "import { save } from './service';\n" +
		strings.Replace(files["handlers.ts"], "create(ctx: any, req: any, res: any) { return", "create(ctx: any, req: any, res: any) { save('1'); return", 1)
	h := heldfixture.Hold(t, files)
	type row struct{ Method, Path string }
	type result struct {
		Function struct {
			Routes struct {
				Complete bool
				Rows     []row
			}
		}
	}
	var v struct {
		Create, Save, Unused result
		Entries              struct {
			Complete bool
			Gaps     []struct{ Read string }
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ create: function(name: "handlers.ts.create") { function { routes { complete rows { method path } } } }
		save: function(name: "service.ts.save") { function { routes { complete rows { method path } } } }
		unused: function(name: "service.ts.unused") { function { routes { complete rows { method path } } } }
		entries(kind: [HTTPRoute]) { complete gaps { read } } }`, &v)
	want := []row{{"Post", "/api/things"}, {"Post", "/api/things"}}
	require.Equal(t, want, v.Create.Function.Routes.Rows)
	require.Equal(t, want, v.Save.Function.Routes.Rows)
	require.Empty(t, v.Unused.Function.Routes.Rows)
	require.False(t, v.Unused.Function.Routes.Complete)
	require.False(t, v.Entries.Complete)
	require.Len(t, v.Entries.Gaps, 1)
	require.Contains(t, v.Entries.Gaps[0].Read, "19 routes registered with a router of the program's own")
}
