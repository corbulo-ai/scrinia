// Package nextjs is the catalogue of Next.js (npm:next): routes by file path convention — app router route
// handlers (app/**/route.ts, their exported GET, POST… functions) and pages (app/**/page.tsx), pages router API
// routes (pages/api/**, the default export) — in a project that depends on next only (old known-wrong #6: a path
// alone never makes a route); next/server's responses, next/navigation's redirects (they throw: never return) and
// request values.
//
// Keys: NextResponse is declared in a file inside next (next/dist/server/web/spec-extension/response), which has no
// module identity, so its statics are keyed on the entry of next that exports it, npm:next/server.
//
// A file convention is basis Convention (catalog.FileRule), never Exact: the path is a hint the framework's router
// follows, and the configured app or pages directory decides which roots apply.
package nextjs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"nextjs"}

const (
	pkg        = "npm:next"
	server     = "npm:next/server"
	navigation = "npm:next/navigation"
	headers    = "npm:next/headers"
)

// Package is the Next.js catalogue package.
var Package = &c.Package{ID: 47, Name: "nextjs", Entries: entries(), Files: files(), Members: members()}

var exts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs"}

// segments are the app router's directory spellings; the pages router shares the bracket forms.
var segments = []c.SegmentForm{{Open: "[[...", Close: "]]", Kind: c.SegmentOptionalCatchAll}, {Open: "[...", Close: "]", Kind: c.SegmentCatchAll},
	{Open: "[", Close: "]", Kind: c.SegmentParam}, {Open: "(", Close: ")", Kind: c.SegmentDrop}, {Open: "@", Kind: c.SegmentDrop}}

func files() []c.FileRule {
	methods := []c.FileExport{{Name: "GET", Method: model.MethodGet}, {Name: "POST", Method: model.MethodPost},
		{Name: "PUT", Method: model.MethodPut}, {Name: "PATCH", Method: model.MethodPatch}, {Name: "DELETE", Method: model.MethodDelete},
		{Name: "HEAD", Method: model.MethodHead}, {Name: "OPTIONS", Method: model.MethodOptions}}
	return []c.FileRule{
		c.FileConvention(c.FileRule{Requires: pkg, Roots: []string{"src/app", "app"}, Stems: []string{"route"}, Private: "_",
			Exts: exts, Exports: methods, Entry: model.EntryHTTPRoute, Segments: segments}),
		c.FileConvention(c.FileRule{Requires: pkg, Roots: []string{"src/app", "app"}, Stems: []string{"page"}, Private: "_",
			Exts: exts, Exports: []c.FileExport{{Name: "default", Method: model.MethodGet}}, Entry: model.EntryHTTPRoute, Segments: segments}),
		// the pages router's API routes are under /api: the root itself spells that segment
		c.FileConvention(c.FileRule{Requires: pkg, Roots: []string{"src/pages/api", "pages/api"}, Prefix: "/api", Index: "index", Private: "_",
			Exts: exts, Exports: []c.FileExport{{Name: "default", Method: model.MethodAny}}, Entry: model.EntryHTTPRoute, Segments: segments[:3]}),
	}
}

func entries() []c.Entry {
	resp := "typeof NextResponse"
	return []c.Entry{
		c.Rule(c.M(server, resp, "json"), s.Sig(2).Fresh().Into(s.R0.At("body"), s.A0).Label(model.LabelCodec).Entry()),
		c.Rule(c.M(server, resp, "redirect"), s.Sig(2).Fresh().Into(s.R0.At("location"), s.A0).Entry()),
		c.Rule(c.M(server, resp, "rewrite"), s.Sig(2).Fresh().Into(s.R0.At("location"), s.A0).Entry()),
		c.Rule(c.M(server, resp, "next"), s.Sig(1).Fresh().Entry()),
		// redirect and notFound throw a control error the framework catches: they never return
		c.Rule(c.Fn(navigation, "redirect"), s.Sig(2).Void().Exit(model.LeavePanic).Entry()),
		c.Rule(c.Fn(navigation, "permanentRedirect"), s.Sig(2).Void().Exit(model.LeavePanic).Entry()),
		c.Rule(c.Fn(navigation, "notFound"), s.Sig(0).Void().Exit(model.LeavePanic).Entry()),
		c.Rule(c.Fn(navigation, "useParams"), source(model.InputPath).Entry()),
		c.Rule(c.Fn(navigation, "useSearchParams"), source(model.InputQuery).Entry()),
		c.Rule(c.Fn(navigation, "useRouter"), s.Sig(0).Fresh().Entry()),
		// next/router's router holds the request's route values (query, pathname, asPath)
		c.Rule(c.Fn(pkg+"/router", "useRouter"), source(model.InputRequest).Entry()),
		c.Rule(c.Fn(headers, "cookies"), s.AsyncMade(0).External(s.R0.Elem(), model.InputCookie).Wire(c.Wiring{Kind: c.WireRequestParam, Source: model.InputCookie}).Entry()),
		c.Rule(c.Fn(headers, "headers"), s.AsyncMade(0).External(s.R0.Elem(), model.InputHeader).Wire(c.Wiring{Kind: c.WireRequestParam, Source: model.InputHeader}).Entry()),
	}
}

// members: what the client sent, as the typed request of a pages router API route (NextApiRequest, declared in next)
// and of an app router route handler (NextRequest, next/server) holds it. A request body read through the web
// Request's json(), text() or formData() is declared on the web Request, whose instances a program also makes
// itself: no rule states it.
func members() []c.MemberRule {
	in := func(pkg, typ, name string, src model.InputSource) c.MemberRule {
		return c.MemberOf(c.Member{Pkg: pkg, Type: typ, Name: name}, c.MemberRule{Input: src})
	}
	return []c.MemberRule{
		in(pkg, "NextApiRequest", "body", model.InputBody), in(pkg, "NextApiRequest", "query", model.InputQuery),
		in(pkg, "NextApiRequest", "cookies", model.InputCookie),
		in(server, "NextRequest", "nextUrl", model.InputRequest), in(server, "NextRequest", "cookies", model.InputCookie),
	}
}

func source(src model.InputSource) *s.S {
	return s.Sig(0).Fresh().External(s.R0, src).Wire(c.Wiring{Kind: c.WireRequestParam, Source: src})
}
