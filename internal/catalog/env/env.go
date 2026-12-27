// Package env is the catalogue of github.com/caarlos0/env/v11: a struct filled from the environment by its
// fields' env tags.
package env

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/caarlos0/env/v11"

// Package is the env catalogue package.
var Package = &c.Package{ID: 11, Name: "env", Entries: entries(),
	Tags: []c.TagRule{
		{Key: "env", Config: model.ConfigEnv, Role: model.TagName, Source: "github.com/caarlos0/env/v11@v11.3.1 env.go:183,543: the env tag names the variable"},
		{Key: "envDefault", Config: model.ConfigEnv, Role: model.TagDefault, Source: "github.com/caarlos0/env/v11@v11.3.1 env.go:185,548: the envDefault tag is the value when the variable is not set"},
		{Key: "envPrefix", Config: model.ConfigEnv, Role: model.TagPrefix, Source: "github.com/caarlos0/env/v11@v11.3.1 env.go:184,257: the envPrefix tag of a struct field prefixes the variables of the fields below it"},
	}}

func entries() []c.Entry {
	a0, r0 := c.Arg(0), c.Res(0)
	labels := []model.LabelKind{model.LabelEnvRead}
	at := func(e c.Entry, s *c.Summary) c.Entry {
		e.Summary, e.Module, e.Versions = s, pkg, c.Versions{Min: "v11.3.1", Max: "v11.3.1"}
		return e
	}
	return []c.Entry{
		// env.go:266-268 Parse, 272-274 ParseWithOptions → 327-338 parseInternal → 340-363 doParse, per field
		// 493-506 setField: the fields of the struct v points to are set from what 585-628 get returns, the
		// environment variable its tag names (186: os.Environ(), or the options' Environment; 608-613: required and
		// notEmpty return an error instead); a field whose value is empty is left as it was (499: the zero value for
		// ParseAs). Three things the source does have no rule shape, so the rules are not complete and a reader
		// states the gap beside the environment: the envDefault tag's literal is the value when the variable is not
		// set (640-652 getOr; a hop's source is an operand, the library or an outside source, never a literal of the
		// bound struct's tag — the tag row with role default states it); with the tag's file option the value is the
		// content of the file the variable names (615-621, 635-638; an option of one field's tag, not of the call);
		// and a field whose type implements encoding.TextUnmarshaler has its UnmarshalText called with the text
		// (795-837), a method of a field type of the bound struct, which no endpoint names.
		at(c.Rule(c.Fn(pkg, "Parse"), c.Entry{Labels: labels, Wiring: []c.Wiring{{Kind: c.WireConfigStruct, Handler: &a0, TagKey: "env"}}}),
			&c.Summary{Params: 1, NResults: 1, Externals: []c.External{{To: a0, Source: model.InputEnv}}}),
		at(c.Rule(c.Fn(pkg, "ParseWithOptions"), c.Entry{Labels: labels, Wiring: []c.Wiring{{Kind: c.WireConfigStruct, Handler: &a0, TagKey: "env"}}}),
			&c.Summary{Params: 2, NResults: 1, Externals: []c.External{{To: a0, Source: model.InputEnv}}}),
		// env.go:278-282 ParseAs, 286-290 ParseAsWithOptions: var t T; Parse(&t); return t, err.
		at(c.Rule(c.Fn(pkg, "ParseAs"), c.Entry{Labels: labels, Wiring: []c.Wiring{{Kind: c.WireConfigStruct, Handler: &r0, TagKey: "env"}}}),
			&c.Summary{NResults: 2, Results: []c.Result{{Slot: 0, Fresh: true}}, Externals: []c.External{{To: r0, Source: model.InputEnv}}}),
		at(c.Rule(c.Fn(pkg, "ParseAsWithOptions"), c.Entry{Labels: labels, Wiring: []c.Wiring{{Kind: c.WireConfigStruct, Handler: &r0, TagKey: "env"}}}),
			&c.Summary{Params: 1, NResults: 2, Results: []c.Result{{Slot: 0, Fresh: true}}, Externals: []c.External{{To: r0, Source: model.InputEnv}}}),
		c.Rule(c.Fn(pkg, "Must"), c.Entry{Summary: &c.Summary{Params: 2, NResults: 1, Panics: true,
			Flows: []c.Flow{{From: a0, To: r0, How: c.HowCopy}}, Results: []c.Result{{Slot: 0, Alias: &a0}}}}),
	}
}
