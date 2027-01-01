package gql_test

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// A route is a path and a method, and its handler an attribute of it. A file served by where it is may have what it exports from another module,
// by any form of passing on: its routes are listed at the file, each with the function where that is declared. One function exported under two
// methods, or by two files, serves a route for each, with what stands in front of that one.
func TestPassedOnRoutes(t *testing.T) {
	files := map[string]string{
		"package.json": `{"name":"m","dependencies":{"next":"16.0.0"}}`,
		"lib/handlers.ts": `export const GET = async (req: Request) => new Response();
export async function POST(req: Request) { return new Response(); }
export const PUT = guard(async (req: Request) => new Response());
export function guard(h: any) { return async (req: Request) => { if (!req.headers.get("x")) return new Response("no", { status: 401 }); return h(req); }; }
export default function Page() { return null; }
export async function unused(req: Request) { return new Response(); }
`,
		"lib/index.ts":          "export { GET, POST as SEND } from \"./handlers\";\nexport * from \"./more\";\n",
		"lib/more.ts":           "export async function DELETE(req: Request) { return new Response(); }\n",
		"app/from/route.ts":     "export { GET, POST } from \"../../lib/handlers\";\n",
		"app/import/route.ts":   "import { GET, PUT } from \"../../lib/handlers\";\n\nexport { GET, PUT };\n",
		"app/renamed/route.ts":  "export { SEND as POST } from \"../../lib\";\n",
		"app/all/route.ts":      "export * from \"../../lib/more\";\n",
		"app/barrel/route.ts":   "import { DELETE } from \"../../lib\";\nexport { DELETE };\n",
		"app/two/route.ts":      "const handler = async (req: Request) => new Response();\nexport { handler as GET, handler as POST };\n",
		"app/page/page.tsx":     "import Page from \"../../lib/handlers\";\nexport default Page;\n",
		"app/as/page.tsx":       "export { default } from \"../../lib/handlers\";\n",
		"app/own/route.ts":      "export async function GET(req: Request) { return new Response(); }\n",
		"app/const/route.ts":    "import { POST as imported } from \"../../lib/handlers\";\nexport const GET = imported;\n",
		"app/wrapped/route.ts":  "import { POST as imported, guard } from \"../../lib/handlers\";\nexport const GET = guard(imported);\n",
		"lib/made.ts":           "export const handlers = { GET: async (r: Request) => new Response(), POST: async (r: Request) => new Response() };\n",
		"app/taken/route.ts":    "import { handlers } from \"../../lib/made\";\nexport const { GET, POST } = handlers;\n",
		"app/gone/route.ts":     "export { GET } from \"somewhere\";\n",
		"app/taken2/route.ts":   "import gone from \"somewhere/else\";\nexport const POST = gone;\n",
		"pages/api/old.ts":      "import handler from \"somewhere\";\nexport default handler;\n",
		"app/notfound/route.ts": "export * from \"somewhere\";\n",
		"middleware.ts": `import { NextResponse } from "next/server";
export function middleware(req: any) { if (!req.cookies.get("s")) return NextResponse.redirect("/login"); }
export const config = { matcher: ["/from"] };
`,
	}
	type route struct {
		Method, Path, Place string
		Handler             *struct{ Name, Place string }
		Front               []struct{ Name string }
		LeftOut             []string
		MiddlewareComplete  bool
	}
	var v struct {
		Routes struct {
			Total int
			Gaps  []struct{ Read, Place string }
			Rows  []route
		}
		Functions struct {
			Rows []struct {
				Name    string
				Reached *bool
				Callers struct{ Complete bool }
			}
		}
	}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed)
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ routes { total gaps { read place } rows(first: 50) { method path place handler { name place } front { name } leftOut middlewareComplete } }
		functions(in: "lib/", synthetic: false) { rows(first: 50) { name reached callers { complete } } } }`, &v)
	got := map[string]string{}
	for _, r := range v.Routes.Rows {
		handler, front := "?", ""
		if r.Handler != nil {
			handler = r.Handler.Place
		}
		for _, f := range r.Front {
			front += " " + f.Name
		}
		k := r.Method + " " + r.Path
		require.NotContains(t, got, k)
		got[k] = r.Place + " -> " + handler + front
		if r.Path == "/gone" || r.Path == "/taken2" || r.Path == "/api/old" { // what serves it may run a check first
			require.False(t, r.MiddlewareComplete, k)
		}
	}
	want := map[string]string{
		"Get /from": "app/from/route.ts:1 -> lib/handlers.ts:1 middleware", "Post /from": "app/from/route.ts:1 -> lib/handlers.ts:2 middleware",
		"Get /import": "app/import/route.ts:3 -> lib/handlers.ts:1", "Put /import": "app/import/route.ts:3 -> lib/handlers.ts:3 guard",
		"Post /renamed": "app/renamed/route.ts:1 -> lib/handlers.ts:2",
		"Delete /all":   "app/all/route.ts:1 -> lib/more.ts:1", "Delete /barrel": "app/barrel/route.ts:2 -> lib/more.ts:1",
		"Get /two": "app/two/route.ts:1 -> app/two/route.ts:1", "Post /two": "app/two/route.ts:1 -> app/two/route.ts:1",
		"Get /page": "app/page/page.tsx:2 -> lib/handlers.ts:5", "Get /as": "app/as/page.tsx:1 -> lib/handlers.ts:5",
		"Get /const": "app/const/route.ts:2 -> lib/handlers.ts:2", "Get /wrapped": "app/wrapped/route.ts:2 -> lib/handlers.ts:2 guard",
		"Get /taken": "app/taken/route.ts:2 -> ?", "Post /taken": "app/taken/route.ts:2 -> ?",
		"Get /gone": "app/gone/route.ts:1 -> ?", "Post /taken2": "app/taken2/route.ts:2 -> ?", "Any /api/old": "pages/api/old.ts:2 -> ?",
		"Get /own": "app/own/route.ts:1 -> app/own/route.ts:1",
	}
	require.Equal(t, want, got)
	require.Equal(t, len(want), v.Routes.Total)
	var unread []string
	for _, g := range v.Routes.Gaps {
		unread = append(unread, g.Place)
	}
	require.Equal(t, []string{"app/notfound/route.ts"}, unread)
	for _, f := range v.Functions.Rows { // the framework calls what is passed on to it
		if f.Name == "lib/handlers.ts.unused" {
			require.True(t, f.Callers.Complete)
		} else if f.Name == "lib/handlers.ts.POST" || f.Name == "lib/more.ts.DELETE" || f.Name == "lib/handlers.ts.GET" {
			require.False(t, f.Callers.Complete, f.Name)
			require.True(t, f.Reached == nil || *f.Reached, f.Name)
		}
	}

	// the middleware itself passed on, as with an authentication library: export { auth as middleware } from "./auth"
	files = maps.Clone(files)
	files["lib/auth.ts"] = files["middleware.ts"]
	files["middleware.ts"] = "export { middleware, config } from \"./lib/auth\";\n"
	again := heldfixture.Hold(t, files)
	askGQL(t.Context(), t, again.Reader, newSession(t), `{ routes { total rows(first: 50) { method path place handler { name place } front { name } leftOut } } }`, &v)
	for _, r := range v.Routes.Rows {
		require.Equal(t, r.Path == "/from", len(r.LeftOut) == 0, r.Path)
	}
}
