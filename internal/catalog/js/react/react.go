// Package react is the catalogue of React (npm:react, its JSX runtimes and npm:react-dom): element creation renders
// the component later with its props, hooks are state cells, scheduled effects, memoised callbacks and context
// reads, a context's Provider provides its value.
//
// Keys: react's types are `export = React`, so its members are the module's exports (npm:react, "", useState); an
// element's render is the callback of the JSX runtime's call (the language translates <C p={x}/> as
// jsx(C, {p: x}) of the configured runtime), keyed on the runtime module's function.
// Provider and Consumer are members of the Context interface (npm:react, Context, Provider). Facts that need the
// value flow between renders (which state a setter of one render writes for the next) are cells (catalog.Cell),
// solved with link (SPEC §4 C1).
package react

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"react", "jsx"}

const (
	pkg     = "npm:react"
	dom     = "npm:react-dom"
	client  = "npm:react-dom/client"
	runtime = "npm:react/jsx-runtime"
	devRT   = "npm:react/jsx-dev-runtime"
)

// Package is the React catalogue package.
var Package = &c.Package{ID: 37, Name: "react", Entries: entries()}

func entries() []c.Entry {
	var out []c.Entry
	for _, part := range [][]c.Entry{elementEntries(), hookEntries(), contextEntries(), domEntries()} {
		out = append(out, part...)
	}
	return out
}

// render is element creation: a fresh element holding the type at argument 0 and props holding the members of
// the config at argument 1 (key and ref aside); React calls the type later, on every render, with the element's
// props as its argument 0: a function component itself, a memo element's wrapped type, a forwardRef element's
// render function with (props, ref). A string type is a host element and calls nothing. What the render receives
// is stated by the input the runtime builds the props from (a callback parameter comes from an input): props, the
// config at argument 1 itself (React 19's jsx: the automatic runtime passes the key apart, and a config carrying no
// key is reused as the props) or a props object built from its members (createElement: Derived).
func render(n uint8, props c.Passed) *s.S {
	out := s.R0.At("props")
	sh := s.Sig(n).Fresh().Into(s.R0.At("type"), s.A0).Into(out.Elem(), s.A1.Elem()).Into(out.Keys(), s.A1.Keys())
	for _, fn := range []c.Endpoint{s.A0, s.A0.At("type")} {
		sh.Calls(c.Callback{Function: fn, When: c.WhenRepeated, Params: []c.Passed{props}})
	}
	return sh.Calls(c.Callback{Function: s.A0.At("render"), When: c.WhenRepeated, Params: []c.Passed{props, c.Pass(s.A1.At("ref"))}}).
		Event(c.EventSchedule, s.A0).Label(model.LabelSchedule)
}

func elementEntries() []c.Entry {
	// React 19's jsx reuses the config object as the props when it has no key (React 18 copies its members)
	runtimes := []s.Row{
		s.R("jsx", func() *s.S { return render(3, c.Pass(s.A1)).Into(s.R0.At("props"), s.A1) }),
		s.R("jsxs", func() *s.S { return render(3, c.Pass(s.A1)).Into(s.R0.At("props"), s.A1) }),
		s.R("jsxDEV", func() *s.S { return render(6, c.Pass(s.A1)).Into(s.R0.At("props"), s.A1) }),
	}
	// jsx and jsxs are jsx-runtime's exports, jsxDEV jsx-dev-runtime's (@types/react 19.2.14)
	var out []c.Entry
	for _, r := range runtimes {
		m := runtime
		if r.Name == "jsxDEV" {
			m = devRT
		}
		out = append(out, r.Rule(c.Fn(m, r.Name)))
	}
	return append(out,
		// createElement(type, props, ...children): the children land in props.children
		c.Rule(c.Fn(pkg, "createElement"), render(3, c.PassDerived(s.A1)).Variadic().Into(s.R0.At("props.children"), s.A2).Entry()),
		// cloneElement builds a fresh props object from the members of the element's props and of argument 1
		c.Rule(c.Fn(pkg, "cloneElement"), s.Sig(3).Variadic().Fresh().Into(s.R0.At("type"), s.A0.At("type")).
			Into(s.R0.At("props").Elem(), s.A0.At("props").Elem(), s.A1.Elem()).Into(s.R0.At("props").Keys(), s.A0.At("props").Keys(), s.A1.Keys()).
			Into(s.R0.At("props.children"), s.A2).Entry()),
		c.Rule(c.Fn(pkg, "isValidElement"), s.Test(1).Entry()),
		// memo and forwardRef wrap a component: rendering an element of the result renders the wrapped function (the
		// JSX runtime's callbacks of type and render); memo compares the previous and next props with argument 1
		c.Rule(c.Fn(pkg, "memo"), s.Sig(2).Fresh().Into(s.R0.At("type"), s.A0).
			Calls(c.Callback{Function: s.A1, When: c.WhenRepeated, Params: []c.Passed{c.Made(), c.Made()}, If: c.Arity(s.A1, c.FormFunction)}).Entry()),
		c.Rule(c.Fn(pkg, "forwardRef"), s.Sig(1).Fresh().Into(s.R0.At("render"), s.A0).Entry()),
		// lazy calls its loader later, once, and renders the default export the promise resolves to
		c.Rule(c.Fn(pkg, "lazy"), s.Sig(1).Fresh().Open().
			Calls(c.Callback{Function: s.A0, When: c.WhenLater, Results: s.Ret(s.P(s.R0.At("type"))), Awaited: true}).Event(c.EventSchedule, s.A0).Entry()),
		c.Rule(c.Fn(pkg, "startTransition"), s.Sig(1).Void().Calls(c.Callback{Function: s.A0, When: c.WhenNow}).Entry()),
	)
}

// domEntries: react-dom's roots render an element into a container (the program's root render: the element's
// component is reached through the element's own render callback).
func domEntries() []c.Entry {
	return []c.Entry{
		c.Rule(c.Fn(client, "createRoot"), s.Sig(2).Fresh().Into(s.R0.At("container"), s.A0).Entry()),
		c.Rule(c.Fn(client, "hydrateRoot"), s.Sig(3).Fresh().Into(s.R0.At("container"), s.A0).Entry()),
		c.Rule(c.M(client, "Root", "render"), s.Sig(1).Void().Into(s.Self.At("children"), s.A0).Entry()),
		c.Rule(c.M(client, "Root", "unmount"), s.Sig(0).Void().Clears(s.Self.At("children")).Entry()),
		c.Rule(c.Fn(dom, "render"), s.Sig(3).Void().Into(s.A1.At("children"), s.A0).Entry()),
		c.Rule(c.Fn(dom, "createPortal"), s.Sig(3).Fresh().Into(s.R0.At("children"), s.A0).Into(s.R0.At("container"), s.A1).Entry()),
		c.Rule(c.Fn(dom, "flushSync"), s.Sig(1).Calls(c.Callback{Function: s.A0, When: c.WhenNow, Results: s.Ret(s.P(s.R0))}).Entry()),
	}
}
