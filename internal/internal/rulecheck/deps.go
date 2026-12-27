package main

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

// dependency resolves a citation of another module: the library's go.mod (at the source root) must require that
// module at exactly that version, and its source must be under one of the module cache roots (-deps). It returns the
// module's directory, or what is wrong ("" dir).
func (s *sources) dependency(mod, version string) (dir, problem string) {
	if s.requires == nil {
		s.requires = map[string]string{}
		data, err := os.ReadFile(filepath.Join(s.root, "go.mod"))
		if err != nil {
			return "", fmt.Sprintf("%s is not module %s, and the library's go.mod cannot be read to see whether it requires it: %v", mod, s.module, err)
		}
		f, err := modfile.ParseLax("go.mod", data, nil)
		if err != nil {
			return "", fmt.Sprintf("the library's go.mod does not parse: %v", err)
		}
		for _, r := range f.Require {
			s.requires[r.Mod.Path] = r.Mod.Version
		}
	}
	want, ok := s.requires[mod]
	switch {
	case !ok:
		return "", fmt.Sprintf("%s is neither module %s nor a module its go.mod requires", mod, s.module)
	case want != version:
		return "", fmt.Sprintf("%s is required at %s by the library's go.mod, not %s: a dependency is cited at the version required", mod, want, version)
	}
	esc, err := module.EscapePath(mod)
	if err != nil {
		return "", fmt.Sprintf("module path %s: %v", mod, err)
	}
	for _, root := range s.deps {
		dir := filepath.Join(root, esc+"@"+version)
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir, ""
		}
	}
	return "", fmt.Sprintf("%s@%s, which the library requires, is in no module cache root given (-deps)", mod, version)
}
