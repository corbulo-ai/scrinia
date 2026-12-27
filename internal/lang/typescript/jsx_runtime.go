package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// rJSXRuntimeImport is the context row of a file's first JSX element: the implicit import of the configured JSX
// runtime it makes (the automatic runtime's module), recorded as a header fact.
const rJSXRuntimeImport uint16 = 370

// jsxRuntime is how a file's JSX is translated, as TypeScript 5.9 decides it from the configuration's jsx options
// and the file's pragmas: the automatic runtime (jsx, jsxs and Fragment of <source>/jsx-runtime, jsxDEV of
// <source>/jsx-dev-runtime, createElement of <source> for a key after a spread attribute) or the classic factory
// (React.createElement and React.Fragment unless jsxFactory, jsxFragmentFactory or a @jsx / @jsxFrag pragma name
// others: dotted names bound in the file).
type jsxRuntime struct {
	automatic bool
	dev       bool   // react-jsxdev: jsxDEV with the element's source and this
	byBuild   bool   // jsx preserve, react-native or unset: the build tool transforms the JSX (assumed automatic)
	source    string // the automatic runtime's import source
	factory   string // classic: the factory's dotted name
	fragment  string // classic: the fragment factory's dotted name ("" when the configuration names none)
}

// runtimeOf is the runtime of configuration c for a file whose pragma (pragma: @jsxImportSource or @jsxRuntime
// automatic; source the import source it names, or "") chooses the automatic runtime, or does not.
func runtimeOf(c *config, pragma bool, source string) jsxRuntime {
	rt := jsxRuntime{source: "react", factory: "React.createElement", fragment: "React.Fragment"}
	if s := c.raw("jsximportsource"); s != "" {
		rt.source = s
	}
	if s := c.raw("jsxfactory"); s != "" {
		rt.factory = s
		rt.fragment = "" // TypeScript requires jsxFragmentFactory with a custom factory (TS17016)
	}
	if s := c.raw("jsxfragmentfactory"); s != "" {
		rt.fragment = s
	}
	switch c.str("jsx") {
	case "react-jsx":
		rt.automatic = true
	case "react-jsxdev":
		rt.automatic, rt.dev = true, true
	case "react":
	default:
		rt.automatic, rt.byBuild = true, true
	}
	if pragma {
		rt.automatic = true
		if source != "" {
			rt.source = source
		}
	}
	return rt
}

// module is the automatic runtime's module specifier.
func (rt jsxRuntime) module() string {
	if rt.dev {
		return rt.source + "/jsx-dev-runtime"
	}
	return rt.source + "/jsx-runtime"
}

// raw returns a string option as written (an identifier or module name, not an enumerated value).
func (c *config) raw(name string) string {
	o, ok := c.opts[name]
	if !ok || o.v.Kind != npm.KindString {
		return ""
	}
	return o.v.Str
}

// jsxRuntimeFact records the implicit import a file's first JSX element makes: the configured runtime (resolved
// per configuration), the automatic one when a pragma chooses it, none when @jsxRuntime classic does.
func (w *walker) jsxRuntimeFact(n treesitter.Node) {
	f := fact{Form: formJSXRuntime, Start: n.Start(), End: n.End(), Row: rJSXRuntimeImport}
	for _, d := range w.h.Directives {
		switch {
		case d.Name == "jsx-runtime" && d.Value == "classic":
			return
		case d.Name == "jsx-runtime" && d.Value == "automatic":
			f.Form = formJSXRuntimePragma
		case d.Name == "jsx-import-source" && d.Value != "":
			f.Form, f.Spec = formJSXRuntimePragma, d.Value
		}
	}
	w.fact(f)
}

// jsxRuntime resolves a JSX runtime fact: the automatic runtime's module as an import of the file, none under
// the classic runtime.
func (r *resolver) jsxRuntime(file string, f fact) outcome {
	rt := runtimeOf(r.c, f.Form == formJSXRuntimePragma, f.Spec)
	if !rt.automatic {
		return outcome{kind: outNone, detail: "the classic JSX runtime: its factory is a binding of the file"}
	}
	spec := rt.module()
	o := r.resolve(file, fact{Form: formImport, Spec: spec, Start: f.Start, End: f.End, Line: f.Line, Row: f.Row})
	o.spec = spec
	return o
}

// jsxFact is the index of module m's JSX runtime fact (-1: none, the classic runtime by pragma or no JSX).
func (m *mod) jsxFact() int {
	for k, fc := range m.h.Facts {
		if fc.Form == formJSXRuntime || fc.Form == formJSXRuntimePragma {
			return k
		}
	}
	return -1
}

// jsxLine describes the JSX runtime module m's bodies call, for their keys: its fact and resolution ("" when the
// file has no JSX runtime fact).
func (m *mod) jsxLine(w *fragWriter) string {
	k := m.jsxFact()
	if k < 0 {
		return ""
	}
	return "jsx " + formNames[m.h.Facts[k].Form] + " " + m.h.Facts[k].Spec + " " + outcomeText(w.p.res[w.u.config][m.file][k])
}

// jsxRuntime is the runtime the body's JSX calls, with the module identity and provenance of the automatic
// runtime's callee: from the runtime fact's resolution (nothing provides it: its reason), Open BuildModeDependent when
// the build tool transforms the JSX. A stub of another version than the one installed is resolved as an import of it
// is: the call names the stub's declaration, and link decides its rows by the stub's version (a rule applied at a
// version of the same major line is marked LibVersionAssumed; another major line is a StubVersion gap).
func (f *fn) jsxRuntime() (jsxRuntime, string, model.Provenance) {
	m := f.m
	c := f.g.p.configs[f.g.u.config]
	k := m.jsxFact()
	if k < 0 {
		rt := runtimeOf(c, false, "")
		rt.automatic, rt.dev, rt.byBuild = false, false, false
		return rt, "", syntaxExact
	}
	fc := m.h.Facts[k]
	rt := runtimeOf(c, fc.Form == formJSXRuntimePragma, fc.Spec)
	if !rt.automatic {
		return rt, "", syntaxExact
	}
	o := f.g.p.res[f.g.u.config][m.file][k]
	module := moduleOf(m.path, fc, o)
	p := resolvedExact
	switch {
	case o.kind == outUnresolved, o.kind == outOpen:
		p = resolvedOpen(o.reason)
	case rt.byBuild:
		p = resolvedOpen(model.ReasonBuildModeDependent) // the build tool's JSX transform, not the configuration, decides
	}
	return rt, module, p
}
