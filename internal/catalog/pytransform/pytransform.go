// Package pytransform is the catalogue of Python standard-library calls whose result is text or bytes computed from
// their arguments: path joins and normalisations (os.path, posixpath, pathlib), URL quoting (urllib.parse) and
// byte encodings (base64, codecs). Each result is derived from every argument (HowDerived), so a value's origins
// go on through the call to what was passed in. Module m is named py:m (lang/python's pyPkg).
//
// Read at the Python 3.10 Library Reference: os.path ("os.path — Common pathname manipulations"; posixpath is its
// POSIX implementation), pathlib ("Pure paths", "Concrete paths"), urllib.parse ("URL Quoting", "URL Parsing"),
// base64 and codecs ("Codec base classes"; codecs.decode and codecs.encode).
package pytransform

import c "github.com/corbulo-ai/scrinia/internal/catalog"

// Package is the pytransform catalogue package.
var Package = &c.Package{ID: 326, Name: "pytransform", Entries: entries()}

const doc = "Python 3.10 Library Reference: "

// fn is one function: its module and name, its parameters (variadic: the last repeats or is optional), whether it
// may raise, whether its result is all it states (not when it also reads the host: the working directory, the home
// directory, the file system's links), and the reference section its rule is read at.
type fn struct {
	mod, name string
	params    uint8
	variadic  bool
	raises    bool
	host      bool
	section   string
}

func entries() []c.Entry {
	r0 := c.Res(0)
	path := func(mod, section string) []fn {
		return []fn{
			{mod: mod, name: "join", params: 2, variadic: true, section: section},
			{mod: mod, name: "normpath", params: 1, section: section},
			{mod: mod, name: "normcase", params: 1, section: section},
			{mod: mod, name: "dirname", params: 1, section: section},
			{mod: mod, name: "basename", params: 1, section: section},
			{mod: mod, name: "splitext", params: 1, section: section},
			{mod: mod, name: "split", params: 1, section: section},
			{mod: mod, name: "splitdrive", params: 1, section: section},
			{mod: mod, name: "commonpath", params: 1, section: section},
			{mod: mod, name: "commonprefix", params: 1, section: section},
			{mod: mod, name: "relpath", params: 2, variadic: true, host: true, section: section},
			{mod: mod, name: "abspath", params: 1, host: true, section: section},
			{mod: mod, name: "realpath", params: 1, host: true, section: section},
			{mod: mod, name: "expanduser", params: 1, host: true, section: section},
		}
	}
	fns := append(path("py:os.path", "os.path — Common pathname manipulations"), path("py:posixpath", "os.path (posixpath, its POSIX implementation)")...)
	fns = append(fns,
		fn{mod: "py:pathlib", name: "PurePath", params: 1, variadic: true, section: "pathlib, Pure paths"},
		fn{mod: "py:pathlib", name: "Path", params: 1, variadic: true, section: "pathlib, Concrete paths"},
		fn{mod: "py:urllib.parse", name: "unquote", params: 3, variadic: true, raises: true, section: "urllib.parse, URL Quoting"},
		fn{mod: "py:urllib.parse", name: "unquote_plus", params: 3, variadic: true, raises: true, section: "urllib.parse, URL Quoting"},
		fn{mod: "py:urllib.parse", name: "quote", params: 4, variadic: true, raises: true, section: "urllib.parse, URL Quoting"},
		fn{mod: "py:urllib.parse", name: "quote_plus", params: 4, variadic: true, raises: true, section: "urllib.parse, URL Quoting"},
		fn{mod: "py:urllib.parse", name: "urljoin", params: 3, variadic: true, raises: true, section: "urllib.parse, URL Parsing"},
		fn{mod: "py:base64", name: "b64decode", params: 3, variadic: true, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "b64encode", params: 2, variadic: true, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "urlsafe_b64decode", params: 1, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "urlsafe_b64encode", params: 1, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "standard_b64decode", params: 1, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "standard_b64encode", params: 1, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "b32decode", params: 3, variadic: true, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "b32encode", params: 1, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "b16decode", params: 2, variadic: true, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "b16encode", params: 1, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "decodebytes", params: 1, raises: true, section: "base64"},
		fn{mod: "py:base64", name: "encodebytes", params: 1, raises: true, section: "base64"},
		fn{mod: "py:codecs", name: "decode", params: 3, variadic: true, raises: true, section: "codecs, codecs.decode"},
		fn{mod: "py:codecs", name: "encode", params: 3, variadic: true, raises: true, section: "codecs, codecs.encode"},
	)
	out := make([]c.Entry, 0, len(fns))
	for _, f := range fns {
		s := &c.Summary{Params: f.params, Variadic: f.variadic, NResults: 1, Panics: f.raises, Complete: !f.host,
			Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}
		for i := uint8(0); i < f.params; i++ {
			s.Flows = append(s.Flows, c.Flow{From: c.Arg(i), To: r0, How: c.HowDerived})
		}
		out = append(out, c.Rule(c.Fn(f.mod, f.name), c.Entry{Summary: s, Source: doc + f.section}))
	}
	return append(out, decoded()...)
}

// decoded are json's two directions (json — JSON encoder and decoder): what loads gives, and every value in it, comes from the text; the text
// dumps gives from the value and what it holds.
func decoded() []c.Entry {
	a0, r0 := c.Arg(0), c.Res(0)
	flow := func(from, to c.Endpoint) c.Flow { return c.Flow{From: from, To: to, How: c.HowDerived} }
	rule := func(name string, nils c.Nil, flows ...c.Flow) c.Entry {
		return c.Rule(c.Fn("py:json", name), c.Entry{Source: "Python 3.13 Library Reference, json — JSON encoder and decoder",
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Complete: true, Panics: true, Results: []c.Result{{Slot: 0, Nil: nils}}, Flows: flows}})
	}
	return []c.Entry{rule("loads", c.NilMaybe, flow(a0, r0), flow(a0, r0.Elem())),
		rule("dumps", c.NilNever, flow(a0, r0), flow(a0.Elem(), r0))}
}
