// Package urfavecli is the catalogue of github.com/urfave/cli, version 1 and version 2: where a flag's value read by
// its name from the command's context comes from, and which flag it is.
//
// Version 1 read at v1.22.1, version 2 at v2.25.7 and v2.27.5, whose getters are the same. A getter looks the name up
// in the flag sets of the context and its parents and returns the flag's value. That value is the command line's, or,
// where the flag names environment variables or a file, theirs (flag.go flagFromFileEnv, flagFromEnvOrFile, called by
// every flag type's Apply), or the default its definition states. The default, and a value the program Sets, are not
// stated: which definition has the name is not known at the read, so no rule is complete.
//
// The getter's one argument is the flag's name: a wiring of the flag kind, whose value is the result.
package urfavecli

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	v1 = "github.com/urfave/cli"
	v2 = "github.com/urfave/cli/v2"
)

// Package is the urfave/cli catalogue package.
var Package = &c.Package{ID: 334, Name: "urfave-cli", Entries: entries()}

// sources are where a flag's value enters the program from.
var sources = []model.InputSource{model.InputArgs, model.InputEnv, model.InputFile}

// gettersV1 are version 1's reads of a flag by name; each has a Global form that starts at the parent context.
var gettersV1 = []string{"Bool", "BoolT", "Duration", "Float64", "Generic", "Int", "Int64", "Int64Slice", "IntSlice", "String",
	"StringSlice", "Uint", "Uint64"}

// gettersV2 are version 2's.
var gettersV2 = []string{"Bool", "Duration", "Float64", "Float64Slice", "Generic", "Int", "Int64", "Int64Slice", "IntSlice", "Path",
	"String", "StringSlice", "Timestamp", "Uint", "Uint64", "Uint64Slice", "UintSlice", "Value"}

func entries() []c.Entry {
	var out []c.Entry
	name, value := c.Arg(0), c.Res(0)
	add := func(pkg string, versions c.Versions, getter string) {
		s := &c.Summary{Params: 1, NResults: 1}
		for _, src := range sources {
			s.Externals = append(s.Externals, c.External{To: c.Res(0), Source: src})
		}
		out = append(out, c.Rule(c.M(pkg, "Context", getter), c.Entry{Labels: []model.LabelKind{model.LabelEnvRead}, Module: pkg, Versions: versions,
			Wiring: []c.Wiring{{Kind: c.WireConfigFlag, Path: &name, Handler: &value}}, Summary: s}))
	}
	for _, g := range gettersV1 {
		add(v1, c.Versions{Min: "v1.22.1", Max: "v1.22.1"}, g)
		add(v1, c.Versions{Min: "v1.22.1", Max: "v1.22.1"}, "Global"+g)
	}
	for _, g := range gettersV2 {
		add(v2, c.Versions{Min: "v2.25.7", Max: "v2.27.5"}, g)
	}
	return out
}
