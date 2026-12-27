// Package pflag is the catalogue of github.com/spf13/pflag, the command-line flags of cobra programs, as configuration
// keys: where a flag variable's value comes from, its default and the command line.
//
// Read at v1.0.3, v1.0.6, v1.0.9 and v1.0.10; testdata/oracles.txt cites the lines of each type.
package pflag

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg    = "github.com/spf13/pflag"
	newest = "v1.0.10"
)

// Package is the pflag catalogue package.
var Package = &c.Package{ID: 331, Name: "pflag", Entries: entries()}

// flagType is a type pflag defines a flag of.
type flagType struct {
	name  string
	since string // the first version read that has it
	// bare: its functions take no default (a count starts at 0). formats: they take a list of formats before the usage.
	bare, formats bool
}

var types = append(append(
	since("v1.0.3", "Bool", "BoolSlice", "BytesBase64", "BytesHex", "Duration", "DurationSlice", "Float32", "Float64", "IP", "IPMask",
		"IPNet", "IPSlice", "Int", "Int16", "Int32", "Int64", "Int8", "IntSlice", "String", "StringArray", "StringSlice", "StringToInt",
		"StringToString", "Uint", "Uint16", "Uint32", "Uint64", "Uint8", "UintSlice"),
	since("v1.0.6", "Float32Slice", "Float64Slice", "IPNetSlice", "Int32Slice", "Int64Slice", "StringToInt64")...),
	flagType{name: "Count", since: "v1.0.3", bare: true}, flagType{name: "Time", since: "v1.0.9", formats: true})

func since(version string, names ...string) []flagType {
	var out []flagType
	for _, n := range names {
		out = append(out, flagType{name: n, since: version})
	}
	return out
}

func entries() []c.Entry {
	var out []c.Entry
	for _, callee := range []func(name string) c.Callee{
		func(name string) c.Callee { return c.Fn(pkg, name) }, // on the command line's flag set (CommandLine)
		func(name string) c.Callee { return c.M(pkg, "FlagSet", name) },
	} {
		for _, t := range types {
			for _, shorthand := range []bool{false, true} {
				out = append(out, t.made(callee, shorthand), t.kept(callee, shorthand))
			}
		}
		for _, suffix := range []string{"", "P"} { // the value is copied by reflection: no flow is stated
			out = append(out, c.Rule(callee("TextVar"+suffix), c.Entry{Labels: labels(), Module: pkg,
				Versions: c.Versions{Min: "v1.0.9", Max: newest}, Wiring: []c.Wiring{bind(1, c.Arg(0))}}))
		}
	}
	return out
}

func labels() []model.LabelKind { return []model.LabelKind{model.LabelEnvRead} }

// bind is the wiring of a definition: the flag named by argument name sets the variable at.
func bind(name uint8, at c.Endpoint) c.Wiring {
	path := c.Arg(name)
	return c.Wiring{Kind: c.WireConfigFlag, Path: &path, Handler: &at}
}

// made is the rule of the function that makes the variable and returns its address: Int(name, value, usage), and
// IntP with a one-letter name after the first.
func (t flagType) made(callee func(string) c.Callee, shorthand bool) c.Entry {
	r := c.Res(0)
	return t.rule(callee(t.name+suffix(shorthand)), bind(0, r), 0, shorthand, r,
		c.Summary{NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Facts: []c.Fact{{Of: r, Measure: c.MeasureValue, Op: c.CompareNe, Lit: &c.Literal{Kind: c.LitNil}}}})
}

// kept is the rule of the function given the variable's address: IntVar(p, name, value, usage), and IntVarP.
func (t flagType) kept(callee func(string) c.Callee, shorthand bool) c.Entry {
	return t.rule(callee(t.name+"Var"+suffix(shorthand)), bind(1, c.Arg(0)), 1, shorthand, c.Arg(0), c.Summary{})
}

func suffix(shorthand bool) string {
	if shorthand {
		return "P"
	}
	return ""
}

// rule states what a definition whose name is argument name leaves in the variable behind at: the default, its first
// argument after the names, and what Parse later sets from the command line. A name or shorthand defined twice panics.
// What the flag set keeps of the address, the name and the usage is not stated: the rule is not complete.
func (t flagType) rule(callee c.Callee, w c.Wiring, name uint8, shorthand bool, at c.Endpoint, s c.Summary) c.Entry {
	at.Below = true
	next := name + 1
	if shorthand {
		next++
	}
	if !t.bare {
		s.Flows = []c.Flow{{From: c.Arg(next), To: at, How: c.HowCopy}}
		next++
	}
	if t.formats {
		next++
	}
	s.Params, s.Panics = next+1, true // the usage is last
	s.Externals = []c.External{{To: at, Source: model.InputArgs}}
	return c.Rule(callee, c.Entry{Labels: labels(), Module: pkg, Versions: c.Versions{Min: t.since, Max: newest}, Wiring: []c.Wiring{w}, Summary: &s})
}
