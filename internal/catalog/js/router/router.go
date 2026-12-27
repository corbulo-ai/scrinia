// Package router is the catalogue of React Router (npm:react-router-dom and npm:react-router): a <Route> is a
// client route, a W8 registration of the element (or Component) its props name under its path — never an entry
// (lang-typescript D8, ruled: entries are external-world invocations); navigation and the route's parameters.
//
// Keys: a component is rendered by the JSX runtime's callback with its props as argument 0 (package react), so a
// <Route path element/> is a call of (npm:react-router, "", Route) with props at argument 0. react-router-dom 7
// re-exports react-router's components and hooks (export *): they are keyed on the declaring package's first entry
// exporting them (ruled), whichever entry the consumer imports.
package router

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// entryModules are the package entries declaring the components and hooks.
var entryModules = []string{"npm:react-router"}

// Package is the React Router catalogue package.
var Package = &c.Package{ID: 38, Name: "react-router", Entries: entries()}

func entries() []c.Entry {
	props := s.A0
	route := func() *s.S {
		return s.Sig(1).Void().
			Wire(c.Wiring{Kind: c.WireRegister, Path: s.P(props.At("path")), Handler: s.P(props.At("element"))}).
			Wire(c.Wiring{Kind: c.WireRegister, Path: s.P(props.At("path")), Handler: s.P(props.At("Component"))})
	}
	params := func(src model.InputSource) func() *s.S {
		return func() *s.S {
			return s.Sig(0).Fresh().External(s.R0, src).Wire(c.Wiring{Kind: c.WireRequestParam, Source: src})
		}
	}
	rows := []s.Row{
		s.R("Route", route),
		// navigation is a function the hook returns; calling it changes the location (no value relation stated)
		s.R("useNavigate", func() *s.S { return s.Sig(0).Fresh() }),
		s.R("Navigate", func() *s.S { return s.Sig(1).Void() }),
		s.R("useParams", params(model.InputPath)),
		s.R("useSearchParams", params(model.InputQuery)),
		s.R("useLocation", params(model.InputRequest)),
		s.R("Outlet", func() *s.S { return s.Sig(1).Maybe() }), // null when no child route matches
	}
	var out []c.Entry
	for _, m := range entryModules {
		for _, r := range rows {
			out = append(out, r.Rule(c.Fn(m, r.Name)))
		}
	}
	return out
}
