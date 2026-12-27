// Package viper is the catalogue of github.com/spf13/viper: where a setting read by its key, or a struct filled from
// every setting, comes from.
//
// Which key of which file a read takes is not stated here.
//
// Read at v1.18.2, v1.19.0 and v1.21.0 (viper.go). A read goes to find, which takes the first of: a value the program
// Set, a changed command-line flag bound to the key, an environment variable (AutomaticEnv, or one bound to the key),
// the configuration files, a remote key/value store, a default the program SetDefault, the flag's own default. The
// typed getters are a cast of Get. What the program Set or SetDefault, and the key/value store, are not stated: which
// call set a key is not known at the read, so no rule is complete.
package viper

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg    = "github.com/spf13/viper"
	oldest = "v1.18.2"
	newest = "v1.21.0"
)

// Package is the viper catalogue package.
var Package = &c.Package{ID: 333, Name: "viper", Entries: entries()}

// sources are where find looks outside the program, in its order: a flag, the environment, the configuration files.
var sources = []model.InputSource{model.InputArgs, model.InputEnv, model.InputFile}

// getters are the reads of one key: a function of the package's own instance and a method of Viper each. since is the
// first version read that has it.
var getters = []struct{ name, since string }{
	{"Get", oldest}, {"GetString", oldest}, {"GetBool", oldest}, {"GetInt", oldest}, {"GetInt32", oldest}, {"GetInt64", oldest},
	{"GetUint", oldest}, {"GetUint8", newest}, {"GetUint16", oldest}, {"GetUint32", oldest}, {"GetUint64", oldest}, {"GetFloat64", oldest},
	{"GetTime", oldest}, {"GetDuration", oldest}, {"GetIntSlice", oldest}, {"GetStringSlice", oldest}, {"GetStringMap", oldest},
	{"GetStringMapString", oldest}, {"GetStringMapStringSlice", oldest}, {"GetSizeInBytes", oldest},
}

// decoders fill the struct rawVal points at: its argument, after the key where they take one. The decoder options are
// variadic and last.
var decoders = []struct {
	name   string
	rawVal uint8
}{{"Unmarshal", 0}, {"UnmarshalExact", 0}, {"UnmarshalKey", 1}}

func entries() []c.Entry {
	labels := []model.LabelKind{model.LabelEnvRead}
	outside := func(to c.Endpoint) []c.External {
		var out []c.External
		for _, s := range sources {
			out = append(out, c.External{To: to, Source: s})
		}
		return out
	}
	var out []c.Entry
	for _, callee := range []func(name string) c.Callee{
		func(name string) c.Callee { return c.Fn(pkg, name) }, // on the package's own instance (GetViper)
		func(name string) c.Callee { return c.M(pkg, "Viper", name) },
	} {
		for _, g := range getters {
			out = append(out, c.Rule(callee(g.name), c.Entry{Labels: labels, Module: pkg, Versions: c.Versions{Min: g.since, Max: newest},
				Summary: &c.Summary{Params: 1, NResults: 1, Externals: outside(c.Res(0))}}))
		}
		for _, d := range decoders {
			out = append(out, c.Rule(callee(d.name), c.Entry{Labels: labels, Module: pkg, Versions: c.Versions{Min: oldest, Max: newest},
				Summary: &c.Summary{Params: d.rawVal + 2, Variadic: true, NResults: 1, Externals: outside(c.Arg(d.rawVal))}}))
		}
	}
	return out
}
