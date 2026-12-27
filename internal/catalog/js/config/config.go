// Package config is the catalogue of configuration loaders: dotenv (npm:dotenv: config loads a .env file into the
// environment) and Vite's environment (import.meta.env.X is a read of the variable X, which Vite inlines from the
// .env files at build time; loadEnv reads them in a config file).
//
// Keys: import.meta is the language's meta-property; Vite's client types declare its env as the global interface
// ImportMetaEnv, so a read of import.meta.env.X is a member rule on (globalThis, ImportMetaEnv), keyed by the
// member's name. `import 'dotenv/config'` is a side-effect import of npm:dotenv/config, whose module init loads
// .env: a module init has no callee to key, so it is listed for the language's import rows, not stated here.
package config

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"dotenv", "vite"}

const (
	dotenv = "npm:dotenv"
	vite   = "npm:vite"
)

// Package is the configuration loaders' catalogue package.
var Package = &c.Package{ID: 49, Name: "js-config", Entries: entries(), Members: members()}

func entries() []c.Entry {
	load := func() *s.S {
		return s.Sig(1).Fresh().Label(model.LabelFile, model.LabelEnvRead).
			Wire(c.Wiring{Kind: c.WireConfigFile, Path: s.P(s.A0.At("path")), Default: ".env"})
	}
	return []c.Entry{
		c.Rule(c.Fn(dotenv, "config"), load().Entry()),
		c.Rule(c.Fn(dotenv, "configDotenv"), load().Entry()),
		c.Rule(c.Fn(dotenv, "parse"), s.Sig(1).Fresh().DeriveInto(s.R0.Elem(), s.A0).DeriveInto(s.R0.Keys(), s.A0).Entry()),
		c.Rule(c.Fn(vite, "loadEnv"), s.Sig(3).Fresh().Label(model.LabelFile, model.LabelEnvRead).
			Wire(c.Wiring{Kind: c.WireConfigFile, Default: ".env"}).Entry()),
		c.Rule(c.Fn(vite, "defineConfig"), s.Sig(1).Copy(s.A0).Entry()),
	}
}

// viteFlags are the values Vite itself sets on import.meta.env (the mode and build flags), not variables of the .env
// files.
var viteFlags = []string{"MODE", "DEV", "PROD", "SSR", "BASE_URL"}

func members() []c.MemberRule {
	out := []c.MemberRule{
		c.MemberOf(c.Member{Pkg: s.Global, Type: "ImportMetaEnv"}, c.MemberRule{Labels: []model.LabelKind{model.LabelEnvRead}, Input: model.InputEnv,
			Wiring: []c.Wiring{{Kind: c.WireConfigEnv, KeyIsMember: true}}}),
	}
	for _, name := range viteFlags {
		out = append(out, flag(name))
	}
	return out
}

// flag is the member rule of a Vite build flag: an environment read with no variable to wire.
//
//go:noinline
func flag(name string) c.MemberRule {
	return c.MemberOf(c.Member{Pkg: s.Global, Type: "ImportMetaEnv", Name: name}, c.MemberRule{Labels: []model.LabelKind{model.LabelEnvRead}})
}
