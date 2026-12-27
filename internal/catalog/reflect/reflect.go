// Package reflect is the catalogue of reflect's calls that select code by a name or an index at run time: Value.Call and CallSlice run the function or method the value holds, Value.Method and MethodByName give the
// method of the value's dynamic type at an index or of a name. Each is an incomplete summary that Reflects, so its
// call is a gap of reason Reflection — never a candidate list from names (the old code had nothing here). Method and
// MethodByName also SelectsMethods: the methods they can give have callers no call in code states.
//
// Read at the standard library of go1.25.7, the module toolchain: reflect/value.go (Value.Call, Value.CallSlice,
// Value.Method, Value.MethodByName).
package reflect

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

const pkg = "reflect"

// Package is the reflect catalogue package.
var Package = &c.Package{ID: 64, Name: "reflect", Entries: entries()}

func entries() []c.Entry {
	reflective := func(name string, selects bool) c.Entry {
		return c.Rule(c.M(pkg, "Value", name), c.Entry{Summary: &c.Summary{Params: 1, NResults: 1, Reflects: true, SelectsMethods: selects}})
	}
	// Method and MethodByName give an exported method of the value's dynamic type (value.go: "Method returns a
	// function value corresponding to v's i'th method", over the exported method set; MethodByName looks the name up
	// in the same set).
	// ValueOf(x) gives a Value of what x holds; when x is a pointer, the Value's Elem is addressable and settable, and
	// Set and its siblings write what x points at (value.go: ValueOf → unpackEface keeps the pointer; Elem of a
	// pointer gives flagAddr; Set → typedmemmove(v.typ(), v.ptr, x.ptr)). Which writes follow is not stated: the call
	// is stated as a write below x of a value it does not name, and the summary is incomplete.
	valueOf := c.Rule(c.Fn(pkg, "ValueOf"), c.Entry{Summary: &c.Summary{Params: 1, NResults: 1, Writes: []c.Endpoint{c.Arg(0)}}})
	valueOf.Module, valueOf.Versions = c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
	return []c.Entry{reflective("Call", false), reflective("CallSlice", false), reflective("Method", true), reflective("MethodByName", true), valueOf}
}
