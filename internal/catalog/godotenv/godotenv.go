// Package godotenv is the catalogue of github.com/joho/godotenv: environment loaded from .env files.
package godotenv

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/joho/godotenv"

// Package is the godotenv catalogue package.
var Package = &c.Package{ID: 12, Name: "godotenv", Entries: entries()}

func entries() []c.Entry {
	a0 := c.Arg(0)
	labels := []model.LabelKind{model.LabelFile, model.LabelEnvRead}
	var out []c.Entry
	for _, f := range []string{"Load", "Overload"} {
		out = append(out, c.Rule(c.Fn(pkg, f), c.Entry{Labels: labels, Wiring: []c.Wiring{{Kind: c.WireConfigFile, Path: &a0, Rest: true, Default: ".env"}}}))
	}
	for _, f := range []string{"Read", "Parse", "Unmarshal"} {
		out = append(out, c.Rule(c.Fn(pkg, f), c.Entry{Labels: labels}))
	}
	return out
}
