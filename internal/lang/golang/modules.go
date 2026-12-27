package golang

import (
	"fmt"
	"go/version"
	"path"
	"sort"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// module is one go.mod of the checkout.
type module struct {
	Dir        string                  // module root, slash path relative to the checkout ("." for the root)
	Path       string                  // module path
	GoVersion  string                  // go directive as a Go version ("go1.22"); "" if absent
	GoLine     string                  // the go directive as written ("1.22", "1.23.0"); "" if absent
	Toolchain  string                  // the toolchain directive as written ("go1.23.4"); "" if absent
	Replaces   map[string]string       // module path → checkout directory, for replace directives to a local path
	External   []string                // replace and require lines that point outside the checkout (recorded facts)
	Requires   map[string]string       // required module path → version (the selected version: go.mod lists every module a build needs)
	Vendor     bool                    // vendor/modules.txt is present: the go command's vendor mode
	VendorPkgs map[string]bool         // packages modules.txt lists
	Workspace  *workspace              // the go.work that uses this module, if any
	Err        string                  // go.mod does not parse
	File       string                  // the go.mod's path
	Reqs       []modRequire            // require lines in file order
	Repls      []modReplace            // replace lines in file order
	Sum        *goSum                  // the go.sum beside the go.mod, if any
	VendorMods map[string]vendorModule // module path → its "# path version" line of vendor/modules.txt
	// Library is set for a dependency version imported as a library slice (library.go): its origin; held is where
	// its source is held (the held directory, or a vendor tree of the checkout) and importer the repository module
	// whose requirements select its imports.
	Library  *lang.Library
	held     heldTree
	importer *module
}

// modRequire is one require line of a go.mod.
type modRequire struct {
	Path, Version string
	Indirect      bool
	Line          int
}

// modReplace is one replace line of a go.mod or go.work: Old (at OldVersion, or every version when "") → New at
// NewVersion, or the directory New when NewVersion is "".
type modReplace struct {
	Old, OldVersion, New, NewVersion string
	Line                             int
	From                             string // the directory of the file writing the line (a directory New is relative to)
}

// goSum is one go.sum: per module@version its code hash line and its module-file hash line.
type goSum struct {
	File  string
	Lines map[[2]string]sumLine
	Err   string // a line does not parse: the go command refuses the module
}

// sumLine is what a go.sum says of one module version: the hash of its code ("h1:…") and its line, and the line of
// its module file's hash (0 when absent).
type sumLine struct {
	Hash              string
	CodeLine, ModLine int
}

// vendorModule is one "# path version" line of vendor/modules.txt.
type vendorModule struct {
	Version   string
	Line      int
	GoVersion string // the "## ...; go 1.N" annotation below its line, as a Go version ("go1.21"); "" when none
}

// workspace is one go.work of the checkout.
type workspace struct {
	Dir      string            // directory of the go.work
	Uses     []string          // module directories it uses
	Replaces map[string]string // module path → checkout directory
	Err      string            // go.work does not parse
	File     string            // the go.work's path
	Repls    []modReplace      // replace lines in file order
	mods     []*module         // the modules of Uses the checkout holds, in Uses order
}

// modules are the checkout's modules and workspaces.
type modules struct {
	byDir map[string]*module
	dirs  []string // module roots, longest first (nearest-ancestor lookup)
}

func dirOf(p string) string {
	d := path.Dir(p)
	return d
}

// readModules parses every go.mod, go.work and vendor/modules.txt among the files.
func readModules(files []lang.File, src lang.Source) (*modules, error) {
	m := &modules{byDir: map[string]*module{}}
	var works []*workspace
	vendorLists := map[string][]byte{}
	sums := map[string]*goSum{}
	for _, f := range files {
		base := path.Base(f.Path)
		switch {
		case base == "go.mod":
			data, err := src.Read(f.Path)
			if err != nil {
				return nil, err
			}
			m.byDir[dirOf(f.Path)] = parseModule(f.Path, data)
		case base == "go.sum":
			data, err := src.Read(f.Path)
			if err != nil {
				return nil, err
			}
			sums[dirOf(f.Path)] = parseSum(f.Path, data)
		case base == "go.work":
			data, err := src.Read(f.Path)
			if err != nil {
				return nil, err
			}
			works = append(works, parseWork(f.Path, data))
		case strings.HasSuffix(f.Path, "vendor/modules.txt"):
			data, err := src.Read(f.Path)
			if err != nil {
				return nil, err
			}
			vendorLists[path.Dir(path.Dir(f.Path))] = data
		}
	}
	for dir, data := range vendorLists {
		if mod, ok := m.byDir[dir]; ok {
			mod.Vendor, mod.VendorPkgs, mod.VendorMods = true, vendorPackages(data), vendorModules(data)
		}
	}
	for dir, sum := range sums {
		if mod, ok := m.byDir[dir]; ok {
			mod.Sum = sum
		}
	}
	for _, w := range works {
		if w.Err != "" { // a go.work that does not parse governs every module beneath it: their units fail
			for d, mod := range m.byDir {
				if mod.Workspace == nil && (w.Dir == "." || d == w.Dir || strings.HasPrefix(d, w.Dir+"/")) {
					mod.Workspace = w
				}
			}
		}
		for _, use := range w.Uses {
			mod, ok := m.byDir[use]
			if !ok {
				continue
			}
			w.mods = append(w.mods, mod)
			if mod.Workspace == nil {
				mod.Workspace = w
			}
		}
	}
	for d := range m.byDir {
		m.dirs = append(m.dirs, d)
	}
	sort.Slice(m.dirs, func(i, j int) bool {
		if len(m.dirs[i]) != len(m.dirs[j]) {
			return len(m.dirs[i]) > len(m.dirs[j])
		}
		return m.dirs[i] < m.dirs[j]
	})
	return m, nil
}

// local resolves a replacement path written in a manifest in dir to a checkout directory; ok false when it points
// outside the checkout or at a module version.
func local(dir, target string) (string, bool) {
	if !strings.HasPrefix(target, "./") && !strings.HasPrefix(target, "../") && target != "." && target != ".." {
		return "", false
	}
	p := path.Clean(path.Join(dir, target))
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

func parseModule(file string, data []byte) *module {
	mod := &module{Dir: dirOf(file), File: file, Replaces: map[string]string{}, Requires: map[string]string{}}
	f, err := modfile.Parse(file, data, nil)
	if err != nil {
		mod.Err = err.Error()
		return mod
	}
	if f.Module != nil {
		mod.Path = f.Module.Mod.Path
	}
	if f.Go != nil {
		mod.GoLine = f.Go.Version
		if v := "go" + f.Go.Version; version.IsValid(v) {
			mod.GoVersion = v
		}
	}
	if f.Toolchain != nil {
		mod.Toolchain = f.Toolchain.Name
	}
	for _, r := range f.Replace {
		mod.Repls = append(mod.Repls, modReplace{Old: r.Old.Path, OldVersion: r.Old.Version, New: r.New.Path, NewVersion: r.New.Version, Line: r.Syntax.Start.Line, From: mod.Dir})
		if r.New.Version == "" {
			if d, ok := local(mod.Dir, r.New.Path); ok {
				mod.Replaces[r.Old.Path] = d
				continue
			}
		}
		mod.External = append(mod.External, fmt.Sprintf("replace %s => %s %s", r.Old.Path, r.New.Path, r.New.Version))
	}
	for _, r := range f.Require {
		mod.External = append(mod.External, fmt.Sprintf("require %s %s", r.Mod.Path, r.Mod.Version))
		mod.Requires[r.Mod.Path] = r.Mod.Version
		mod.Reqs = append(mod.Reqs, modRequire{Path: r.Mod.Path, Version: r.Mod.Version, Indirect: r.Indirect, Line: r.Syntax.Start.Line})
	}
	return mod
}

func parseWork(file string, data []byte) *workspace {
	w := &workspace{Dir: dirOf(file), File: file, Replaces: map[string]string{}}
	f, err := modfile.ParseWork(file, data, nil)
	if err != nil {
		w.Err = err.Error()
		return w
	}
	for _, u := range f.Use {
		if d, ok := local(w.Dir, u.Path); ok {
			w.Uses = append(w.Uses, d)
		}
	}
	for _, r := range f.Replace {
		w.Repls = append(w.Repls, modReplace{Old: r.Old.Path, OldVersion: r.Old.Version, New: r.New.Path, NewVersion: r.New.Version, Line: r.Syntax.Start.Line, From: w.Dir})
		if d, ok := local(w.Dir, r.New.Path); ok && r.New.Version == "" {
			w.Replaces[r.Old.Path] = d
		}
	}
	return w
}

// vendorPackages lists the package lines of a vendor/modules.txt (lines not starting with #).
func vendorPackages(data []byte) map[string]bool {
	out := map[string]bool{}
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			out[l] = true
		}
	}
	return out
}

// parseSum reads a go.sum: "path version hash" lines, a version ending in "/go.mod" hashing the module file only.
func parseSum(file string, data []byte) *goSum {
	s := &goSum{File: file, Lines: map[[2]string]sumLine{}}
	for i, l := range strings.Split(string(data), "\n") {
		fs := strings.Fields(l)
		if len(fs) == 0 {
			continue
		}
		if len(fs) != 3 {
			if s.Err == "" {
				s.Err = fmt.Sprintf("%s:%d: a go.sum line is not \"path version hash\"", file, i+1)
			}
			continue
		}
		v, modOnly := strings.CutSuffix(fs[1], "/go.mod")
		k := [2]string{fs[0], v}
		e := s.Lines[k]
		if modOnly {
			e.ModLine = i + 1
		} else {
			e.Hash, e.CodeLine = fs[2], i+1
		}
		s.Lines[k] = e
	}
	return s
}

// vendorModules lists the "# path version" lines of a vendor/modules.txt.
func vendorModules(data []byte) map[string]vendorModule {
	out := map[string]vendorModule{}
	last := "" // the module whose "## " annotation line may follow
	for i, l := range strings.Split(string(data), "\n") {
		if notes, ok := strings.CutPrefix(l, "## "); ok {
			if vm, listed := out[last]; listed {
				vm.GoVersion = vendorGoVersion(notes)
				out[last] = vm
			}
			continue
		}
		rest, ok := strings.CutPrefix(l, "# ")
		if !ok {
			continue
		}
		fs := strings.Fields(rest)
		switch {
		case len(fs) < 2:
		case fs[1] == "=>": // "# path => replacement": the replacement's line states no version of path
			out[fs[0]] = vendorModule{Line: i + 1}
		default:
			out[fs[0]] = vendorModule{Version: fs[1], Line: i + 1}
		}
		if len(fs) >= 2 {
			last = fs[0]
		}
	}
	return out
}

// vendorGoVersion is the go version of a modules.txt annotation line ("explicit; go 1.21" → "go1.21"); "" when it
// states none.
func vendorGoVersion(notes string) string {
	for _, n := range strings.Split(notes, ";") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(n), "go "); ok && version.IsValid("go"+strings.TrimSpace(v)) {
			return "go" + strings.TrimSpace(v)
		}
	}
	return ""
}

// moduleOf returns the module whose root is the nearest ancestor of dir, or nil.
func (m *modules) moduleOf(dir string) *module {
	for _, d := range m.dirs {
		if d == "." || dir == d || strings.HasPrefix(dir, d+"/") {
			return m.byDir[d]
		}
	}
	return nil
}

// importPath returns the import path of the package in dir of module mod (for a vendored package, its path
// under vendor/).
func importPath(mod *module, dir string) string {
	rel := strings.TrimPrefix(strings.TrimPrefix(dir, mod.Dir), "/")
	if mod.Dir == "." {
		rel = dir
		if dir == "." {
			rel = ""
		}
	}
	if v, ok := strings.CutPrefix(rel, "vendor/"); ok && mod.Vendor {
		return v
	}
	if rel == "" {
		return mod.Path
	}
	if mod.Path == stdModule {
		return rel // the standard library's import paths have no module prefix
	}
	return mod.Path + "/" + rel
}
