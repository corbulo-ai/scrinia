package python

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/stdlib"
)

// Which module of the repository an absolute import names. Python looks a top-level name up in the folders on its
// path, one after the other, and every module of the repository may be run with another path. The folders the
// repository's own code is found from are read off its files and its packaging manifests, never off a name:
//
//   - a folder with no __init__.py above the importing file, or its own: the folder its top-level package stands in,
//     a script's folder, the working directory, the checkout's root. A folder that has one is inside a package, and
//     Python 3 does not look a bare name up there (import chainlit beside pkg/callbacks/chainlit.py is the library);
//   - the folders a project says its packages are in: its src/, and those its manifest states (distribution.ships);
//   - the folder another project of the checkout says its packages are in (ownModules.stands).
//
// They are asked in that order, the nearest first, a project's stated folders before the project's own. As in the
// interpreter, a package (with __init__.py) or a module file comes before folders without one (namespace packages),
// and the repository's own package comes before an installed library of its name. Two things weigh less than a
// library, since each is found only from some folders and the library from all: a file or a folder without __init__.py
// named as a standard module or as a distribution the repository depends on is not what the import names. A package that
// stands elsewhere in the checkout is a candidate only, and what the name is is not known (open), where nothing says that
// it is imported from there (a stub or a copy below tests/ beside an installed library, whose import name need not be
// its distribution's: yaml of PyYAML), and where several have the name.
//
// A module keeps the one name it has in the graph (its path in the checkout: moduleName); own turns what an import
// states into that name.

// ownModules are the repository's modules by where they stand.
type ownModules struct {
	names   map[string]string          // each module file's name in the graph
	in      map[string]map[string]form // what each folder ("" the checkout's root) holds under each name
	src     srcRoots
	stated  map[string][]string // the folders each project's folder says its packages are in
	others  map[string][]string // the folders a package (with __init__.py) of each name stands in
	dist    *distributions
	library func(top string) bool
}

// form is what a folder holds under a name.
type form uint8

const (
	formFolder  form = iota + 1 // a folder without __init__.py holding a module somewhere below
	formFile                    // a module file
	formPackage                 // a folder with __init__.py
)

// newOwnModules reads the folders of the module files in names; library reports a top-level name that a distribution
// the repository depends on has.
func newOwnModules(names map[string]string, src srcRoots, dist *distributions, library func(string) bool) *ownModules {
	o := &ownModules{names: names, in: map[string]map[string]form{}, src: src, stated: map[string][]string{}, others: map[string][]string{}, dist: dist, library: library}
	put := func(dir, name string, f form) {
		if o.in[dir] == nil {
			o.in[dir] = map[string]form{}
		}
		o.in[dir][name] = max(o.in[dir][name], f)
	}
	for _, p := range sortedKeys(names) {
		dir, base := dirOf(p), strings.TrimSuffix(path.Base(p), ".py")
		if base == "__init__" {
			put(dirOf(dir), path.Base(dir), formPackage)
		} else {
			put(dir, base, formFile)
		}
		for ; dir != ""; dir = dirOf(dir) { // every folder above: a package's own entry says nothing of those above it
			put(dirOf(dir), path.Base(dir), formFolder)
		}
	}
	for _, dir := range sortedKeys(o.in) {
		for name, f := range o.in[dir] {
			if f == formPackage && !o.inPackage(dir) {
				o.others[name] = append(o.others[name], dir)
			}
		}
	}
	state := func(project, folder string) {
		if project != folder && o.in[folder] != nil && !slices.Contains(o.stated[project], folder) {
			o.stated[project] = append(o.stated[project], folder)
		}
	}
	for _, r := range src {
		folder := strings.TrimSuffix(r, "/")
		state(dirOf(folder), folder)
	}
	if dist != nil {
		for _, d := range dist.dists {
			for _, f := range d.roots {
				state(strings.TrimSuffix(d.dir, "/"), strings.TrimSuffix(f, "/"))
			}
		}
	}
	return o
}

// inPackage reports a folder that is a package: a bare name is not looked up in it.
func (o *ownModules) inPackage(dir string) bool {
	return dir != "" && o.in[dirOf(dir)][path.Base(dir)] == formPackage
}

// own is the module or folder of the repository that dotted, the absolute name an import in file from states, stands
// for, by its name in the graph; dotted itself where the repository has none. known is false where it has several and
// nothing says which. member is the name a from-import takes from it ("" for none): it may be a module too.
func (o *ownModules) own(from, dotted, member string) (name string, known bool) {
	if o == nil || o.names[from] == "" || dotted == "" {
		return dotted, true
	}
	top := firstPart(dotted)
	weak := !stdlib.Python[top] && !o.library(top) // a file or a bare folder of the name stands for it
	var above []string
	for dir := dirOf(from); ; dir = dirOf(dir) {
		if !o.inPackage(dir) {
			above = append(append(above, o.stated[dir]...), dir)
		}
		if dir == "" {
			break
		}
	}
	for _, dir := range above {
		if f := o.in[dir][top]; f == formPackage || f == formFile && weak {
			return o.named(dir, dotted), true
		}
	}
	if !weak {
		return dotted, true
	}
	for _, dir := range above {
		if o.in[dir][top] == formFolder && (o.reaches(dir, dotted) || member != "" && o.reaches(dir, dotted+"."+member)) {
			return o.named(dir, dotted), true
		}
	}
	dirs := o.others[top]
	if len(dirs) == 1 && o.stands(dirs[0], top) {
		return o.named(dirs[0], dotted), true
	}
	return dotted, len(dirs) == 0
}

// stands reports that a project of the checkout says its package top is imported from folder dir: a folder it states its
// packages are in, or its manifest's own folder where it states none and ships the package.
func (o *ownModules) stands(dir, top string) bool {
	for _, folders := range o.stated {
		if slices.Contains(folders, dir) {
			return true
		}
	}
	return o.dist != nil && slices.ContainsFunc(o.dist.dists, func(d distribution) bool {
		return strings.TrimSuffix(d.dir, "/") == dir && len(d.roots) == 0 && d.carries(path.Join(dir, top, "__init__.py"))
	})
}

// reaches reports whether dotted, looked up from dir, is a module file or a package.
func (o *ownModules) reaches(dir, dotted string) bool {
	parts := strings.Split(dotted, ".")
	for _, p := range parts[:len(parts)-1] {
		if f := o.in[dir][p]; f != formFolder && f != formPackage {
			return false
		}
		dir = path.Join(dir, p)
	}
	return o.in[dir][parts[len(parts)-1]] >= formFile
}

// named is dotted, looked up from dir, by its name in the graph; dotted itself where the file of its top-level
// name goes by another (two files of one module name: read).
func (o *ownModules) named(dir, dotted string) string {
	prefix := strings.ReplaceAll(strings.TrimPrefix(dir+"/", o.src.of(dir+"/")), "/", ".")
	if dir == "" {
		prefix = ""
	}
	top := firstPart(dotted)
	file := path.Join(dir, top)
	for _, f := range []string{file + "/__init__.py", file + ".py"} {
		if name, ok := o.names[f]; ok {
			if name != prefix+top {
				return dotted
			}
			break
		}
	}
	return prefix + dotted
}

// repositoryNeeds are the distributions the repository depends on, declared or locked, by PEP 503 name.
func repositoryNeeds(m *manifests) map[string]bool {
	needs := map[string]bool{}
	if m == nil {
		return needs
	}
	for n := range m.byName {
		needs[n] = true
	}
	for _, d := range m.declared {
		needs[NormalizedName(requirementName(d.req))] = true
	}
	return needs
}
