package link

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// modules are the module paths the units' declarations are named under (lang.Language.FileModules): a unit's import
// path and, when its language names a declaration by its declaring file, every member file's path. A TypeScript or
// Solidity import cycle is one unit named by its first member, while a later member's declarations carry that
// member's path; every repository question link asks of a symbol's path ("is it a repository package, which units
// declare under it") asks it of these paths, never of the unit's import path alone.
type modules struct {
	byFile []bool                      // per unit: its language names declarations by file
	of     [][]string                  // per unit: its module paths, its import path first
	units  map[string][]int            // module path → the units declaring under it, in canonical order
	byID   map[unitID]map[string]bool  // repository unit identity → its module paths
	lib    map[unitID]bool             // the identities of the units of a library slice (CodeOriginLibrary)
	langs  map[unitID]model.LanguageID // unit identity → its language (unitLangs)
}

// newModules indexes the module paths of units; fileModules states per language whether it names declarations by
// file. A unit of a language it does not state is an error: its paths would be guessed.
func newModules(units []store.Unit, fileModules map[model.LanguageID]bool) (*modules, error) {
	m := &modules{byFile: make([]bool, len(units)), of: make([][]string, len(units)), units: map[string][]int{},
		byID: map[unitID]map[string]bool{}, lib: map[unitID]bool{}, langs: unitLangs(units)}
	for i := range units {
		u := &units[i]
		byFile, ok := fileModules[model.LanguageID(u.Rec.Head.Lang)]
		if !ok {
			return nil, fmt.Errorf("link: unit %s: its language %d does not state whether it names declarations by file", u.Name, u.Rec.Head.Lang)
		}
		m.byFile[i], m.of[i] = byFile, modulePaths(u, byFile)
		set := map[string]bool{}
		for _, p := range m.of[i] {
			set[p] = true
			m.units[p] = append(m.units[p], i)
		}
		m.byID[unitIDOf(u)] = set
		if u.Rec.Head.Origin == model.CodeOriginLibrary {
			m.lib[unitIDOf(u)] = true
		}
	}
	return m, nil
}

// unitLangs are the languages of units by identity: what a hierarchy row's unit is written in (nominalReader.langs).
func unitLangs(units []store.Unit) map[unitID]model.LanguageID {
	out := make(map[unitID]model.LanguageID, len(units))
	for i := range units {
		out[unitIDOf(&units[i])] = model.LanguageID(units[i].Rec.Head.Lang)
	}
	return out
}

// library reports whether unit id is a unit of a library slice (its code is outside the repository).
func (m *modules) library(id unitID) bool { return m.lib[id] }

// ModuleUnits are, per module path, the units declaring under it (in canonical order): what a stage after link asks
// when it looks a symbol's path up among the repository's units (modules).
func ModuleUnits(units []store.Unit, fileModules map[model.LanguageID]bool) (map[string][]int, error) {
	m, err := newModules(units, fileModules)
	if err != nil {
		return nil, err
	}
	return m.units, nil
}

// modulePaths are unit u's module paths: its import path, then (byFile) its member files' paths, each once.
func modulePaths(u *store.Unit, byFile bool) []string {
	path, _, _, _ := u.Identity()
	out := []string{path}
	if !byFile {
		return out
	}
	var files []string
	for _, p := range u.Rec.Files.Path {
		if f := u.Rec.Strings.At(p); f != path {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	for i, f := range files {
		if i == 0 || f != files[i-1] {
			out = append(out, f)
		}
	}
	return out
}

// declares reports whether repository unit id declares under module path pkg.
func (m *modules) declares(id unitID, pkg string) bool {
	return id.kind == model.LinkUnitRepo && m.byID[id][pkg]
}

// declPaths are the module paths of unit u's declarations by key: the path of each declaration's file when the
// language names declarations by file (UnitRecord.Decls: key → file ordinal), nil otherwise (every declaration is
// named under the import path). A row naming no file of the unit is corrupt.
func declPaths(u *store.Unit, byFile bool) (map[model.KeyHash]string, error) {
	if !byFile {
		return nil, nil
	}
	d, f := &u.Rec.Decls, &u.Rec.Files
	if len(d.File) != len(d.Key) {
		return nil, fmt.Errorf("%w: %s: declaration columns differ", store.ErrCorrupt, u.Name)
	}
	out := make(map[model.KeyHash]string, len(d.Key))
	for i, k := range d.Key {
		if int(d.File[i]) >= len(f.Path) {
			return nil, fmt.Errorf("%w: %s: declaration row %d names file %d of %d", store.ErrCorrupt, u.Name, i, d.File[i], len(f.Path))
		}
		out[k] = u.Rec.Strings.At(f.Path[d.File[i]])
	}
	return out, nil
}
