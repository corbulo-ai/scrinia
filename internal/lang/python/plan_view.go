package python

import (
	"encoding/json"
	"path"

	"github.com/BurntSushi/toml"
)

// PlanView is what the library plan reads of manifest raw at path p: of pyproject.toml, the tables the language
// decodes (project: dependencies, groups and the distribution's name and version; packaging: the build backend and
// the tools' package listings), re-encoded in one canonical form; of any other manifest (a lockfile, setup.cfg), its
// bytes. Two pyproject.toml files that differ only elsewhere (a [tool.mypy] module list: Sentry's pull request
// edited one and its head planned every Python library again, 4m43s, nothing to fetch) plan the same versions. A
// pyproject.toml that does not decode is its bytes: the plan reads it as a file that does not read.
func PlanView(p string, raw []byte) []byte {
	if path.Base(p) != pyproject {
		return raw
	}
	var pj project
	if _, err := toml.Decode(string(raw), &pj); err != nil {
		return raw
	}
	var pk packaging
	md, err := toml.Decode(string(raw), &pk)
	if err != nil {
		return raw
	}
	// a listing field is read only when it is a list of strings (pyprojectDistribution); any value it holds is part
	// of what decides that, so it is kept as written
	prim := func(v toml.Primitive, key ...string) any {
		if !md.IsDefined(key...) {
			return nil // absent: an undefined primitive does not decode
		}
		var out any
		if err := md.PrimitiveDecode(v, &out); err != nil {
			return nil
		}
		return out
	}
	view := struct {
		Project          any            `json:"project"`
		DependencyGroups map[string]any `json:"dependency-groups"`
		Name             any            `json:"packaging-name"`
		Backend          any            `json:"build-backend"`
		Poetry           any            `json:"poetry"`
		UV               any            `json:"uv"`
		Setuptools       any            `json:"setuptools"`
		Hatch            any            `json:"hatch"`
	}{Project: pj.Project}
	if pj.DependencyGroups != nil {
		view.DependencyGroups = map[string]any{}
		for k, v := range pj.DependencyGroups {
			view.DependencyGroups[k] = v
		}
	}
	if pk.Project != nil {
		view.Name = pk.Project.Name
	}
	if pk.BuildSystem != nil {
		view.Backend = pk.BuildSystem.Backend
	}
	t := &pk.Tool
	if t.Poetry != nil {
		view.Poetry = []any{t.Poetry.Name, t.Poetry.PackageMode, prim(t.Poetry.Packages, "tool", "poetry", "packages")}
	}
	if t.UV != nil {
		view.UV = t.UV.Package
	}
	if t.Setuptools != nil {
		view.Setuptools = []any{prim(t.Setuptools.PyModules, "tool", "setuptools", "py-modules"), prim(t.Setuptools.Packages, "tool", "setuptools", "packages"), t.Setuptools.PackageDir}
	}
	view.Hatch = prim(t.Hatch.Build.Targets.Wheel.Packages, "tool", "hatch", "build", "targets", "wheel", "packages")
	b, err := json.Marshal(view)
	if err != nil {
		return raw
	}
	return b
}
