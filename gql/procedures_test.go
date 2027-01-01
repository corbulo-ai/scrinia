package gql_test

import (
	"cmp"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// trpcProgram has procedures built on builders in variables, in another module, through functions of the program that take a builder,
// below a router in a router.
var trpcProgram = map[string]string{
	"src/trpc.ts": `import { initTRPC, TRPCError } from "@trpc/server";
const t = initTRPC.context<{ session?: { user?: string } }>().create({});
const logs = t.middleware(async ({ next, path }) => { console.log(path); return next(); });
const authed = t.middleware(({ ctx, next }) => {
  if (!ctx.session?.user) throw new TRPCError({ code: "UNAUTHORIZED" });
  return next({ ctx });
});
const member = (code: string) => t.middleware(async (opts) => {
  const input = await opts.getRawInput();
  if (!input) throw new TRPCError({ code: "FORBIDDEN" });
  return opts.next();
});
const base = t.procedure.use(logs);
export const createTRPCRouter = t.router;
export const publicProcedure = base;
export const protectedProcedure = base.use(authed);
export const projectProcedure = base.use(authed).use(member("x"));
`,
	"src/things.ts": `import { z } from "zod";
import { createTRPCRouter, projectProcedure, publicProcedure } from "./trpc";
const gated = projectProcedure.use(async ({ next }) => { if (process.env.OFF) throw new Error("off"); return next(); });
const withAccess = (base: typeof projectProcedure) =>
  base.use(async ({ ctx, next }) => { if (!ctx.session) throw new Error("gone"); return next(); });
const accessProcedure = withAccess(projectProcedure);
const audited = (base: any, kind: string, run: (a: any) => any) => base.query(async (a: any) => { console.log(kind); return run(a); });
export const thingsRouter = createTRPCRouter({
  all: projectProcedure.input(z.object({ id: z.string() })).query(async ({ input }) => { return input.id; }),
  add: gated.input(z.object({ id: z.string() })).mutation(({ input }) => input.id),
  seen: accessProcedure.query(() => 2),
  watched: audited(projectProcedure.input(z.object({})), "read", () => 3),
  hello: publicProcedure.query(() => "hi"),
});
`,
	"src/root.ts": `import { createTRPCRouter, protectedProcedure } from "./trpc";
import { thingsRouter } from "./things";
export const appRouter = createTRPCRouter({
  things: thingsRouter,
  me: protectedProcedure.query(({ ctx }) => ctx),
  deep: createTRPCRouter({ inner: protectedProcedure.mutation(() => 1) }),
});
`,
	"package.json": `{"name":"m","dependencies":{"@trpc/server":"11.0.0","zod":"3.0.0"}}`,
}

// trpcTypes are the parts of tRPC's declarations that say what a chain's calls are of: with them each call has its receiver's type.
var trpcTypes = map[string]string{
	"npm/@trpc/server/@v/11.0.0/VERIFIED":     "sha512-ZmFzdA==\n",
	"npm/@trpc/server/@v/11.0.0/package.json": `{"name":"@trpc/server","version":"11.0.0","main":"index.js","types":"index.d.ts"}`,
	"npm/@trpc/server/@v/11.0.0/index.js":     ``,
	"npm/@trpc/server/@v/11.0.0/index.d.ts": `export declare class TRPCError extends Error { constructor(o: { code: string }); }
export interface MiddlewareBuilder { _m: true }
export interface ProcedureBuilder {
  input(schema: any): ProcedureBuilder;
  use(fn: MiddlewareBuilder | ((opts: any) => any)): ProcedureBuilder;
  query(fn: (opts: any) => any): { _q: true };
  mutation(fn: (opts: any) => any): { _q: true };
}
export interface TRPCRootObject {
  procedure: ProcedureBuilder;
  router(members: any): any;
  middleware(fn: (opts: any) => any): MiddlewareBuilder;
}
export declare class TRPCBuilder<T> {
  context<C>(): TRPCBuilder<C>;
  create(o: any): TRPCRootObject;
}
export declare const initTRPC: TRPCBuilder<object>;
`,
}

// routeFronts are the routes of h in one line each: method, path, the builder or the options that matter, and what is in front by name.
func routeFronts(t *testing.T, h *heldfixture.Held) []string {
	t.Helper()
	require.Empty(t, h.Failed)
	var v struct {
		Routes struct {
			Rows []struct {
				Method, Path                  string
				OwnRouter, MiddlewareComplete bool
				Options                       []string
				Handler                       *struct{ Name string }
				Front                         []struct {
					Name     string
					Function *struct{ Name string }
					Refuses  *bool
				}
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ routes { rows(first: 100) { method path ownRouter options handler { name } front { name function { name } refuses } middlewareComplete } } }`, &v)
	var out []string
	for _, r := range v.Routes.Rows {
		require.NotNil(t, r.Handler, r.Path)
		s := r.Method + " " + r.Path
		for _, o := range r.Options {
			if strings.HasPrefix(o, "builder=") || strings.HasPrefix(o, "action=") {
				s += " " + o
			}
		}
		s += ":"
		for _, f := range r.Front {
			name := f.Name
			if name == "" {
				name = "a function"
			}
			s += " " + name
			if f.Refuses == nil {
				s += "?"
			} else if *f.Refuses {
				s += "!"
			}
		}
		if r.MiddlewareComplete {
			s += " | complete"
		}
		if r.OwnRouter {
			s += " | own"
		}
		out = append(out, s)
	}
	return out
}

// A procedure has its name below its routers, the builder it starts from, and every function its chain was given by then, those of the
// builders before first. It is told by the library's import, and so the same with the library's types and without.
func TestProcedures(t *testing.T) {
	want := []string{
		"Get things.all builder=projectProcedure: logs authed! member! | complete",
		"Post things.add builder=gated: logs authed! member! a function! | complete",
		"Get things.seen builder=accessProcedure: logs authed! member! a function! | complete",
		"Get things.watched builder=projectProcedure: logs authed! member! | complete",
		"Get things.hello builder=publicProcedure: logs | complete",
		"Get me builder=protectedProcedure: logs authed! | complete",
		"Post deep.inner builder=protectedProcedure: logs authed! | complete",
	}
	require.ElementsMatch(t, want, routeFronts(t, heldfixture.Hold(t, trpcProgram)))
	typed := maps.Clone(trpcProgram)
	typed["package-lock.json"] = `{"name":"m","lockfileVersion":3,"packages":{"":{"name":"m","dependencies":{"@trpc/server":"11.0.0"}},"node_modules/@trpc/server":{"version":"11.0.0","resolved":"https://registry.npmjs.org/@trpc/server/-/server-11.0.0.tgz","integrity":"sha512-ZmFzdA=="}}}`
	typed["package.json"] = `{"name":"m","dependencies":{"@trpc/server":"11.0.0"}}`
	require.ElementsMatch(t, want, routeFronts(t, heldfixture.HoldLibraries(t, typed, trpcTypes)))
}

// A file served by where it is, whose export is a wrapped function: the wrappers are in front, the outermost first, and an object of
// functions by request method is a route for each. One that exports a function is a route with nothing in front.
func TestWrappedFileRoutes(t *testing.T) {
	files := map[string]string{
		"package.json": `{"name":"m","dependencies":{"next":"15.0.0"}}`,
		"src/lib/mw.ts": `import type { NextApiRequest, NextApiResponse } from "next";
type H = (req: NextApiRequest, res: NextApiResponse) => Promise<void>;
export const withMiddlewares = (handlers: { GET?: H; POST?: H }) => async (req: NextApiRequest, res: NextApiResponse) => {
  const h = handlers[req.method as "GET" | "POST"];
  if (!h) { res.status(405).end(); return; }
  return h(req, res);
};
export const authed = (config: { action: string; fn: (a: { body: any }) => Promise<any> }): H => async (req, res) => {
  if (!req.headers.authorization) { res.status(401).end(); return; }
  res.status(200).json(await config.fn({ body: req.body }));
};
`,
		"src/pages/api/things/[id].ts": `import { authed, withMiddlewares } from "../../../lib/mw";
export default withMiddlewares({
  GET: authed({ action: "things:read", fn: async () => 1 }),
  POST: authed({ action: "things:write", fn: async ({ body }) => body.id }),
});
`,
		"src/pages/api/plain.ts": `import type { NextApiRequest, NextApiResponse } from "next";
export default async function handler(req: NextApiRequest, res: NextApiResponse) { res.end(); }
`,
		"src/pages/api/named.ts": `import { authed } from "../../lib/mw";
const handler = authed({ action: "x", fn: async () => 1 });
export default handler;
`,
	}
	want := []string{
		"Any /api/plain: | complete",
		"Any /api/named action=x: authed! | complete",
		"Get /api/things/:id action=things:read: withMiddlewares! authed! | complete",
		"Post /api/things/:id action=things:write: withMiddlewares! authed! | complete",
	}
	require.ElementsMatch(t, want, routeFronts(t, heldfixture.Hold(t, files)))
	// a middleware file without a matcher runs before each of them, and this one refuses nothing
	files["src/middleware.ts"] = "export function middleware(req: any) { return undefined; }\n"
	for i := range want {
		path, front, _ := strings.Cut(want[i], ": ")
		want[i] = path + ": middleware " + front
	}
	require.ElementsMatch(t, want, routeFronts(t, heldfixture.Hold(t, files)))
}

// A wrapper that returns what another function of the program makes refuses where that does; the function it hands on is not it.
func TestWrapperOfWrapper(t *testing.T) {
	require.Equal(t, []string{"Any /api/signed: withSignature! | complete"}, routeFronts(t, heldfixture.Hold(t, map[string]string{
		"package.json": `{"name":"m","dependencies":{"next":"15.0.0"}}`,
		"src/sig.ts": `const withAuth = (handler: (a: any) => any, schema: any, path: string) => async (req: any, res: any) => {
  if (!req.headers.signature) { res.status(401).end(); return; }
  return handler(req.body);
};
export function withSignature(handler: (a: any) => any) {
  return withAuth(({ body, ...rest }) => handler({ ...rest, ...body }), {}, "/x");
}
`,
		"src/pages/api/signed.ts": `import { withSignature } from "../../sig";
export default withSignature(async (a) => a.id);
`,
	})))
}

// The functions in the lists of a route's options are in front of it, written there or made by a call; that the router is the program's
// own, and may run more, is still said.
func TestFunctionsInOptions(t *testing.T) {
	require.ElementsMatch(t, []string{
		"Post /cancel: noted member! | own", "Get /a: | own", "Get /b: a function! | own", "Get /c: | own", "Get /d: | own",
		"Get /e: member! within | own", "Get /f: asking! | own", "Get /g: member! | own", "Get /h: origin! | own",
	}, routeFronts(t, heldfixture.Hold(t, map[string]string{
		"src/mw.ts": `import { options, db } from "./env";
export const createMiddleware = (fn: (ctx: any) => Promise<any>) => ({ run: fn });
export const createEndpoint = (path: string, options: any, handler: (ctx: any) => Promise<any>) => ({ path, options, handler });
export const member = createMiddleware(async (ctx) => {
  if (!(await options.authorize({ id: ctx.body?.org || ctx.query?.org }))) throw new Error("no");
});
export const makeMiddleware = (options: any, fn: (ctx: any) => Promise<any>) => fn;
export const within = makeMiddleware({ use: [member] }, async (ctx) => ({ org: ctx.org }));
export const asking = (action: string) => createMiddleware(async (ctx) => { if (ctx.action !== action) throw new Error("no"); });
export const origin = (of: (ctx: any) => string) => createMiddleware(async (ctx) => { if (of(ctx) !== "here") throw new Error("no"); });
export const noted = createMiddleware(async (ctx) => { console.log(ctx.path); });
`,
		"src/env.ts": `export declare const options: any;
export declare const db: any;
`,
		"src/r.ts": `import { asking, createEndpoint, member, noted, origin, within } from "./mw";
import { db } from "./env";
export const cancel = createEndpoint("/cancel", { method: "POST", use: [noted, member] }, async (ctx) => db.update({ where: { id: ctx.body.org } }));
export const a = createEndpoint("/a", { method: "GET" }, async (ctx) => 1);
export const b = createEndpoint("/b", { method: "GET", use: [async (ctx: any) => { if (!ctx.user) throw new Error("x"); }] }, async (ctx) => 1);
export const c = createEndpoint("/c", { method: "GET", tags: ["x", "y"] }, async (ctx) => 1);
export const d = createEndpoint("/d", { method: "GET" }, async (ctx) => 1);
export const e = createEndpoint("/e", { method: "GET", use: [within] }, async (ctx) => 1);
export const f = createEndpoint("/f", { method: "GET", use: [asking("read")] }, async (ctx) => 1);
const routes = (check: any) => createEndpoint("/g", { method: "GET", use: [check] }, async (ctx) => 1);
export const g = routes(member);
export const h = createEndpoint("/h", { method: "GET", use: [origin((ctx) => ctx.from)] }, async (ctx) => 1);
`,
	})))
}

// A check in a function of its own inside the middleware refuses as one written out does, called once or in a loop, by what the call is
// given and by what is around it.
func TestInnerCheckRefuses(t *testing.T) {
	for name, body := range map[string]string{
		"once":   `const v = (u: string) => { if (u !== "x") throw new Error("no"); }; v(ctx.q);`,
		"loop":   `const v = (u: string) => { if (u !== "x") throw new Error("no"); }; for (const u of ctx.qs) { v(u); }`,
		"around": `const v = (u: string) => { if (!ctx.ok(u)) throw new Error("no"); }; v(ctx.q);`,
		"not":    `const v = (u: string) => { console.log(u); }; v("x");`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refuses := map[bool]string{true: "!"}[name != "not"]
			require.ElementsMatch(t, []string{"Get /a: m" + refuses + " | own", "Get /b: | own", "Get /c: | own", "Get /d: | own", "Get /e: | own"},
				routeFronts(t, heldfixture.Hold(t, map[string]string{"r.ts": `const mk = (p: string, o: any, h: any) => ({ p, o, h });
const m = async (ctx: any) => { ` + body + ` };
export const a = mk("/a", { method: "GET", use: [m] }, async (ctx: any) => 1);
export const b = mk("/b", { method: "GET" }, async (ctx: any) => 1);
export const c = mk("/c", { method: "GET" }, async (ctx: any) => 1);
export const d = mk("/d", { method: "GET" }, async (ctx: any) => 1);
export const e = mk("/e", { method: "GET" }, async (ctx: any) => 1);
`})))
		})
	}
}

const signIn = `import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";
export function middleware(req: NextRequest) {
  if (!req.cookies.get("session")) return NextResponse.redirect(new URL("/login", req.url));
  return NextResponse.next();
}
`

// The function of the file beside the routes stands in front of those whose paths it states, and of no others. Where that is a part of a
// route's paths, one on each side is named. What it states for requests with something besides, and a pattern that is not read, leave it
// open. The configurations are those of the documentation of Next.js's matcher.
func TestPathFront(t *testing.T) {
	const pages = "export default async function Page() { return null; }\n"
	files := map[string]string{
		"package.json":                     `{"name":"m","dependencies":{"next":"16.0.0"}}`,
		"src/app/page.tsx":                 pages,
		"src/app/about/page.tsx":           pages,
		"src/app/about/team/page.tsx":      pages,
		"src/app/dashboard/[id]/page.tsx":  pages,
		"src/app/api/things/[id]/route.ts": "export async function GET(req: Request) { return new Response(); }\n",
		"src/app/(shop)/cart/page.tsx":     pages,
	}
	for name, c := range map[string]struct {
		config string
		file   string   // "": src/middleware.ts
		front  []string // the paths of the routes it is in front of
		open   map[string]string
	}{
		"none":    {front: []string{"/", "/about", "/about/team", "/dashboard/:id", "/api/things/:id", "/cart"}},
		"one":     {config: `{ matcher: "/about" }`, front: []string{"/about"}},
		"several": {config: `{ matcher: ["/about/:path*", "/dashboard/:path*"] }`, front: []string{"/about", "/about/team", "/dashboard/:id"}},
		"negative": {config: "{ matcher: ['/((?!api|_next/static|_next/image|.*\\\\.png$).*)'] }", front: []string{"/", "/about", "/about/team", "/cart"},
			open: map[string]string{"/dashboard/:id": "before a part of this route's paths alone: before /dashboard/a, not before /dashboard/.png"}},
		"number": {config: `{ matcher: "/dashboard/:id(\\d+)" }`, open: map[string]string{"/dashboard/:id": "before /dashboard/1, not before /dashboard/a"}},
		"asking": {config: `{ matcher: [{ source: "/api/:path*", has: [{ type: "header", key: "Authorization" }], missing: [{ type: "cookie", key: "session" }] }, "/about"] }`,
			front: []string{"/about"}, open: map[string]string{"/api/things/:id": "only where the request has, or has not"}},
		"object": {config: `{ matcher: [{ source: "/cart" }] }`, front: []string{"/cart"}},
		"other":  {config: `{ runtime: "nodejs" }`, front: []string{"/", "/about", "/about/team", "/dashboard/:id", "/api/things/:id", "/cart"}},
		"unread": {config: `{ matcher: ["/about", "/(a)\\\\1", process.env.PATHS as string] }`, front: []string{"/about"}, open: map[string]string{
			"/": "is not read", "/about/team": "is not read", "/dashboard/:id": "is not read", "/api/things/:id": "is not read", "/cart": "is not read"}},
		"elsewhere": {file: "src/app/middleware.ts"}, // not where the framework looks for it
		"proxy":     {file: "src/proxy.ts", config: `{ matcher: "/cart" }`, front: []string{"/cart"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fs := maps.Clone(files)
			at := cmp.Or(c.file, "src/middleware.ts")
			fs[at] = signIn
			if strings.Contains(at, "proxy") {
				fs[at] = strings.Replace(signIn, "function middleware", "function proxy", 1)
			}
			if c.config != "" {
				fs[at] += "export const config = " + c.config + ";\n"
			}
			h := heldfixture.Hold(t, fs)
			require.Empty(t, h.Failed)
			var v struct {
				Routes struct {
					Rows []struct {
						Path  string
						Front []struct {
							Name    string
							Refuses *bool
							Where   []string
						}
						MiddlewareComplete bool
						MiddlewareOpen     []string
					}
				}
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), `{ routes { rows(first: 50) { path front { name refuses where } middlewareComplete middlewareOpen } } }`, &v)
			require.Len(t, v.Routes.Rows, 6)
			var front []string
			for _, r := range v.Routes.Rows {
				if len(r.Front) > 0 {
					require.Len(t, r.Front, 1)
					require.True(t, *r.Front[0].Refuses)
					require.Equal(t, []string{at + ":4"}, r.Front[0].Where)
					front = append(front, r.Path)
				}
				if c.open[r.Path] == "" {
					require.Empty(t, r.MiddlewareOpen, r.Path)
					require.True(t, r.MiddlewareComplete, r.Path)
				} else {
					require.Contains(t, strings.Join(r.MiddlewareOpen, "; "), c.open[r.Path], r.Path)
				}
			}
			require.ElementsMatch(t, c.front, front)
		})
	}
}

// What the function gives back decides whether it refuses: the library's "go on" and nothing do not, an answer of its own does, in a
// function it calls too; what another library answers is not known.
func TestPathFrontRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want string
	}{
		"goes on": {`export function middleware(req: any) { const res = NextResponse.next(); res.headers.set("x", "y"); return res; }`, ""},
		"nothing": {`export function middleware(req: any) { console.log(req.url); }`, ""},
		"answers": {`export function middleware(req: any) { if (!req.user) return new Response("no", { status: 401 }); return NextResponse.next(); }`, "!"},
		"calls":   {"const deny = () => NextResponse.json({ no: 1 }, { status: 401 });\nexport default function middleware(req: any) { if (!req.user) return deny(); return NextResponse.next(); }", "!"},
		"awaits":  {"const user = async (req: any) => { if (!req.user) return NextResponse.redirect(\"/login\"); return null; };\nexport async function middleware(req: any) { const answer = await user(req); if (answer) return answer; return NextResponse.next(); }", "!"},
		"library": {"import intl from \"next-intl/middleware\";\nconst handle = intl({});\nexport default function middleware(req: any) { return handle(req); }", "?"},
		"wrapped": {"const withUser = (fn: (r: any) => any) => (req: any) => { if (!req.user) return NextResponse.redirect(\"/login\"); return fn(req); };\nexport default withUser((req: any) => NextResponse.next());", "!"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rows := routeFronts(t, heldfixture.Hold(t, map[string]string{
				"package.json":         `{"name":"m","dependencies":{"next":"16.0.0"}}`,
				"pages/api/hook.ts":    "export default function hook(req: any, res: any) { res.end(); }\n",
				"middleware.ts":        "import { NextResponse } from \"next/server\";\n" + c.body + "\n",
				"src/unrelated/one.ts": "export const one = 1;\n",
			}))
			require.Len(t, rows, 1)
			first := strings.Fields(strings.TrimPrefix(rows[0], "Any /api/hook:"))
			require.NotEmpty(t, first)
			mark := strings.TrimLeft(first[0], "abcdefghijklmnopqrstuvwxyzU")
			require.Equal(t, c.want, mark, rows[0])
		})
	}
}

// A file that passes on what a module exports that is not here is named as one whose route is not listed; what a module of the program exports is a route.
func TestServedFileUnlisted(t *testing.T) {
	var v struct {
		Routes struct {
			Rows []struct{ Path string }
			Gaps []struct{ Read, Place string }
		}
	}
	h := heldfixture.Hold(t, map[string]string{
		"package.json":          `{"name":"m","dependencies":{"next":"16.0.0"}}`,
		"lib/auth.ts":           "export async function GET(req: Request) { return new Response(); }\n",
		"app/api/auth/route.ts": "export { GET } from \"../../../lib/auth\";\nconsole.log(1);\n",
		"app/api/gone/route.ts": "export * from \"somewhere\";\nconsole.log(1);\n",
	})
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ routes { rows { path } gaps { read place } } }`, &v)
	require.Len(t, v.Routes.Rows, 1)
	require.Equal(t, "/api/auth", v.Routes.Rows[0].Path)
	require.Len(t, v.Routes.Gaps, 1)
	require.Equal(t, "app/api/gone/route.ts", v.Routes.Gaps[0].Place)
	require.Contains(t, v.Routes.Gaps[0].Read, "1 files are served by where they are")
}

// The endpoints of a library's router have in front what the options of the one router they are given to run before them: the function
// that sees every request first, and those of the list whose path covers the endpoint's. What is put into that list from elsewhere, and
// a function of the program through which the endpoints go, are named as open, each with its place.
func TestEndpointRouter(t *testing.T) {
	files := map[string]string{
		"package.json": `{"name":"m","dependencies":{"better-call":"1.0.0"}}`,
		"src/make.ts": `import { createEndpoint, createMiddleware } from "better-call";
export const base = createMiddleware(async () => ({}));
const made = createEndpoint.create({ use: [base] });
export const endpoint = (path: string, options: any, handler: (ctx: any) => Promise<any>) => made(path, options, handler);
export const member = createMiddleware(async (ctx: any) => { if (!ctx.user) throw new Error("no"); });
export const origin = createMiddleware(async (ctx: any) => { if (ctx.origin !== "x") throw new Error("no"); });
export const admin = createMiddleware(async (ctx: any) => { if (!ctx.admin) throw new Error("no"); });
`,
		"src/routes.ts": `import { endpoint, member } from "./make";
export const a = endpoint("/a", { method: "GET", use: [member] }, async (ctx) => 1);
export const b = endpoint("/admin/b", { method: "GET" }, async (ctx) => 1);
export const c = endpoint("/admin/:id", { method: "GET" }, async (ctx) => 1);
export const d = endpoint("/d", { method: "GET" }, async (ctx) => 1);
export const e = endpoint("/e", { method: "GET" }, async (ctx) => 1);
`,
		"src/router.ts": `import { createRouter } from "better-call";
import { admin, origin } from "./make";
import { a, b, c, d, e } from "./routes";
export const router = createRouter({ a, b, c, d, e }, {
  routerMiddleware: [{ path: "/**", middleware: origin }, { path: "/admin/**", middleware: admin }],
  async onRequest(req: Request) { if (!req.headers.get("x")) return new Response("no", { status: 429 }); return req; },
});
`,
	}
	require.ElementsMatch(t, []string{
		"Get /a: onRequest! origin! member! | complete", "Get /admin/b: onRequest! origin! admin! | complete", "Get /admin/:id: onRequest! origin! admin! | complete",
		"Get /d: onRequest! origin! | complete", "Get /e: onRequest! origin! | complete",
	}, routeFronts(t, heldfixture.Hold(t, files)))
	files["src/router.ts"] = strings.Replace(strings.Replace(files["src/router.ts"], "middleware: admin }]", "middleware: admin }, ...more()]", 1), "createRouter({ a, b, c, d, e }", "declare const more: () => any[];\ndeclare const hooked: (o: any) => any;\nexport const router = createRouter(hooked({ a, b, c, d, e })", 1)
	files["src/router.ts"] = strings.Replace(files["src/router.ts"], "export const router = declare", "declare", 1)
	h := heldfixture.Hold(t, files)
	var v struct {
		Routes struct {
			MiddlewareOpen []struct {
				Reason, Place string
				Routes        int
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ routes { middlewareOpen { reason place routes } } }`, &v)
	require.Len(t, v.Routes.MiddlewareOpen, 2)
	for _, o := range v.Routes.MiddlewareOpen {
		require.Equal(t, 5, o.Routes)
		require.Contains(t, o.Place, "src/router.ts:")
	}
}

// A route without a front is one that the matcher leaves out, which leftOut says, or one of a program without middleware. Where the function in
// front reads the request's path, itself or in a function it calls, an exception for some paths is made.
func TestLeftOut(t *testing.T) {
	files := map[string]string{
		"package.json":        `{"name":"m","dependencies":{"next":"16.0.0"}}`,
		"app/about/page.tsx":  "export default async function Page() { return null; }\n",
		"app/cart/page.tsx":   "export default async function Page() { return null; }\n",
		"app/[slug]/page.tsx": "export default async function Page() { return null; }\n",
		"lib/open.ts": `const open = ["/cart"];
export const isOpen = (path: string) => open.includes(path);
export const pathOf = (req: any) => {
  return req.nextUrl.pathname;
};
`,
		"middleware.ts": `import { NextResponse } from "next/server";
import { isOpen, pathOf } from "./lib/open";
export function middleware(req: any) {
  if (isOpen(pathOf(req))) return NextResponse.next();
  if (req.nextUrl.pathname === "/hidden") return NextResponse.next();
  if (!req.cookies.get("session")) return NextResponse.redirect("/login");
  return NextResponse.next();
}
export const config = { matcher: ["/cart"] };
`,
	}
	type route struct {
		Path    string
		LeftOut []string
		Front   []struct {
			Name      string
			ReadsPath []string
		}
		MiddlewareOpen []string
	}
	ask := func(files map[string]string) map[string]route {
		var v struct{ Routes struct{ Rows []route } }
		askGQL(t.Context(), t, heldfixture.Hold(t, files).Reader, newSession(t), `{ routes { rows(first: 50) { path leftOut front { name readsPath } middlewareOpen } } }`, &v)
		out := map[string]route{}
		for _, r := range v.Routes.Rows {
			out[r.Path] = r
		}
		require.Len(t, out, 3)
		return out
	}
	got := ask(files)
	require.Empty(t, got["/about"].Front)
	require.Equal(t, []string{"middleware.ts: its function does not run before this route: no path of it is among those it states"}, got["/about"].LeftOut)
	require.Empty(t, got["/cart"].LeftOut)
	require.Len(t, got["/cart"].Front, 1)
	require.Equal(t, []string{"lib/open.ts:4", "middleware.ts:5"}, got["/cart"].Front[0].ReadsPath)
	require.Empty(t, got["/:slug"].LeftOut) // for a part of its paths: that is open, not left out
	require.Len(t, got["/:slug"].MiddlewareOpen, 1)

	delete(files, "middleware.ts")
	for _, r := range ask(files) {
		require.Empty(t, r.Front)
		require.Empty(t, r.LeftOut)
	}
}
