package rust

import (
	"fmt"
	"sort"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// The value shapes the TOML reader decodes through their UnmarshalTOML.
var (
	_ toml.Unmarshaler = (*inherited[string])(nil)
	_ toml.Unmarshaler = (*buildSpec)(nil)
	_ toml.Unmarshaler = (*publishSpec)(nil)
	_ toml.Unmarshaler = (*depSpec)(nil)
)

// The manifest's value shapes (Cargo book, "The Manifest Format"). A value of the wrong shape is a manifest error
// (Cargo refuses the manifest); keys Cargo does not read are left alone, as Cargo leaves them (it warns only).

// inherited is a package key that may be written as a value or as `{ workspace = true }` (inherited from the
// workspace's [workspace.package]).
type inherited[T any] struct {
	Set       bool // the key is present
	Workspace bool // `key.workspace = true`
	Value     T
}

// UnmarshalTOML reads a value or the workspace form.
func (x *inherited[T]) UnmarshalTOML(v any) error {
	x.Set = true
	if m, ok := v.(map[string]any); ok {
		w, err := boolKey(m, "workspace")
		if err != nil {
			return err
		}
		if !w || len(m) != 1 {
			return fmt.Errorf("a table here must be { workspace = true }")
		}
		x.Workspace = true
		return nil
	}
	val, ok := v.(T)
	if !ok {
		return fmt.Errorf("expected %T, found %T", x.Value, v)
	}
	x.Value = val
	return nil
}

// buildSpec is [package] build: a path, false (no build script), true, or absent (build.rs when it exists).
type buildSpec struct {
	Set, Off bool
	Path     string
}

// UnmarshalTOML reads a path or a boolean.
func (b *buildSpec) UnmarshalTOML(v any) error {
	b.Set = true
	switch x := v.(type) {
	case string:
		b.Path = x
	case bool:
		b.Off = !x
	default:
		return fmt.Errorf("build: expected a path or a boolean, found %T", v)
	}
	return nil
}

// publishSpec is [package] publish: a boolean or a list of registries ([] and false: not publishable).
type publishSpec struct {
	inherited[bool]
	Private bool
	Names   []string // the registries of a list, in its order
}

// UnmarshalTOML reads a boolean, a list or the workspace form.
func (p *publishSpec) UnmarshalTOML(v any) error {
	if l, ok := v.([]any); ok {
		p.Set, p.Private = true, len(l) == 0
		for _, e := range l {
			if name, is := e.(string); is {
				p.Names = append(p.Names, name)
			}
		}
		return nil
	}
	if err := p.inherited.UnmarshalTOML(v); err != nil {
		return err
	}
	p.Private = p.Set && !p.Workspace && !p.Value
	return nil
}

// depSpec is one dependency: a version requirement string, or a table.
type depSpec struct {
	Version, Path, Git, Branch, Tag, Rev, Package, Registry string
	Workspace, Optional                                     bool
	Features                                                []string // those it asks of the package
	Bare                                                    bool     // default-features = false: not the default ones
	usual                                                   bool     // default-features = true is written
}

// UnmarshalTOML reads `name = "req"` or `name = { ... }`.
func (d *depSpec) UnmarshalTOML(v any) error {
	switch x := v.(type) {
	case string:
		d.Version = x
		return nil
	case map[string]any:
		for _, f := range []struct {
			key string
			dst *string
		}{{"version", &d.Version}, {"path", &d.Path}, {"git", &d.Git}, {"branch", &d.Branch}, {"tag", &d.Tag},
			{"rev", &d.Rev}, {"package", &d.Package}, {"registry", &d.Registry}} {
			s, err := stringKey(x, f.key)
			if err != nil {
				return err
			}
			*f.dst = withheld.WithoutCredentials(s)
		}
		var err error
		if d.Workspace, err = boolKey(x, "workspace"); err != nil {
			return err
		}
		if d.Optional, err = boolKey(x, "optional"); err != nil {
			return err
		}
		if l, ok := x["features"].([]any); ok {
			for _, f := range l {
				if s, is := f.(string); is {
					d.Features = append(d.Features, s)
				}
			}
		}
		for _, k := range []string{"default_features", "default-features"} { // the older spelling first
			if v, stated := x[k]; stated {
				on, is := v.(bool)
				if !is {
					return fmt.Errorf("%s: expected a boolean, found %T", k, v)
				}
				d.Bare, d.usual = !on, on
			}
		}
		return nil
	}
	return fmt.Errorf("a dependency must be a version string or a table, found %T", v)
}

func stringKey(m map[string]any, k string) (string, error) {
	v, ok := m[k]
	if !ok {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s: expected a string, found %T", k, v)
	}
	return s, nil
}

func boolKey(m map[string]any, k string) (bool, error) {
	v, ok := m[k]
	if !ok {
		return false, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s: expected a boolean, found %T", k, v)
	}
	return b, nil
}

// targetTable is a [lib], [[bin]], [[test]], [[bench]] or [[example]] table.
type targetTable struct {
	Name      string `toml:"name"`
	Path      string `toml:"path"`
	Test      *bool  `toml:"test"`
	ProcMacro bool   `toml:"proc-macro"`
	// Features are those without which a program is not built.
	Features []string `toml:"required-features"`
	// CrateType are the forms a library is made in.
	CrateType []string `toml:"crate-type"`
}

// procMacro reports a proc-macro library ([lib] proc-macro = true).
func (m *manifest) procMacro() bool { return m.file.Lib != nil && m.file.Lib.ProcMacro }

// packageTable is [package].
type packageTable struct {
	Name         string            `toml:"name"`
	Version      inherited[string] `toml:"version"`
	Edition      inherited[string] `toml:"edition"`
	Publish      publishSpec       `toml:"publish"`
	Build        buildSpec         `toml:"build"`
	Workspace    string            `toml:"workspace"`
	Autolib      *bool             `toml:"autolib"`
	Autobins     *bool             `toml:"autobins"`
	Autotests    *bool             `toml:"autotests"`
	Autobenches  *bool             `toml:"autobenches"`
	Autoexamples *bool             `toml:"autoexamples"`
	DefaultRun   string            `toml:"default-run"`
	Resolver     string            `toml:"resolver"`
}

// depTables are a manifest's (or a [target.<cfg>] table's) dependency tables, with Cargo's legacy spellings.
type depTables struct {
	Dependencies          map[string]depSpec `toml:"dependencies"`
	DevDependencies       map[string]depSpec `toml:"dev-dependencies"`
	DevDependenciesLegacy map[string]depSpec `toml:"dev_dependencies"`
	BuildDependencies     map[string]depSpec `toml:"build-dependencies"`
	BuildDepsLegacy       map[string]depSpec `toml:"build_dependencies"`
}

// workspaceTable is [workspace].
type workspaceTable struct {
	Members      []string           `toml:"members"`
	Exclude      []string           `toml:"exclude"`
	Default      []string           `toml:"default-members"`
	Package      wsPackage          `toml:"package"`
	Dependencies map[string]depSpec `toml:"dependencies"`
	Resolver     string             `toml:"resolver"`
}

// wsPackage is [workspace.package]: the values members inherit.
type wsPackage struct {
	Version string `toml:"version"`
	Edition string `toml:"edition"`
	Publish *bool  `toml:"publish"`
}

// manifestFile is a Cargo.toml.
type manifestFile struct {
	Package   *packageTable        `toml:"package"`
	Project   *packageTable        `toml:"project"` // the pre-1.0 name of [package], still read by Cargo
	Lib       *targetTable         `toml:"lib"`
	Bin       []targetTable        `toml:"bin"`
	Test      []targetTable        `toml:"test"`
	Bench     []targetTable        `toml:"bench"`
	Example   []targetTable        `toml:"example"`
	Features  map[string][]string  `toml:"features"`
	Target    map[string]depTables `toml:"target"`
	Workspace *workspaceTable      `toml:"workspace"`
	// Patch is [patch.<source>]: per source (crates-io, a registry name or a git URL) the packages that replace
	// that source's; Replace is the older [replace] ("name:version" or "<source>#name:version" → the package).
	Patch   map[string]map[string]depSpec `toml:"patch"`
	Replace map[string]depSpec            `toml:"replace"`
	depTables
}

// sortedNames returns a map's keys in order.
func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
