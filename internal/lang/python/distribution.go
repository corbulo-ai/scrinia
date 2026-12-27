package python

import (
	"path"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Which of the repository's modules code outside it can import (a declaration's DeclOutside: Outside on its tree).
// Python has no export keyword; what decides is how the repository is installed. Code elsewhere imports a module of
// the repository only when the repository distributes it: a packaging manifest beside or above the module declares a
// distribution (pyproject.toml's [project], [tool.poetry] or [build-system], a setup.py, a setup.cfg), and the module
// is among those the distribution ships. A repository with no such manifest is an application: its modules are run
// (python main.py, a server's entry), never installed, so their callers are the repository's own, as Go's application
// modules (golang/applications.go) and TypeScript's unpublished packages (typescript/roles.go) are. A manifest that
// declares the project no package (Poetry's package-mode = false, uv's package = false) distributes nothing.
//
// Within a distribution a module ships when the manifest lists it (setuptools' py-modules and packages, under its
// package-dir root; Poetry's packages; Hatch's wheel packages); where it lists none, what its backend's own discovery
// finds as far as the index reads it (defaultShips: Poetry's package named after the project, setuptools' src
// layout); and otherwise (a setup.py, setuptools' find or flat layout, a glob) every module below the manifest's
// directory: the sound answer, since any of them may be importable. A __main__.py ships but is no API (python -m runs it, nothing imports it). A main guard
// alone decides nothing: a published single module may guard a block too (bottle.py). Where the manifests were not
// read at all, every module is importable. The declaration itself is then public by its name (visibility.go).

// distributions are the repository's distributions as its manifests state them.
type distributions struct {
	read  bool // false: the manifests were not read; every module is importable
	dists []distribution
}

// distribution is one packaging manifest's distribution: its directory ("" the checkout's root, else ending in "/"),
// and the files and directories it ships (checkout-relative: a module file, or a directory ending in "/"), nil when
// it lists none the index reads (every module below dir ships).
type distribution struct {
	dir   string
	ships []string
	// roots are the directories the manifest states its packages are in, each ending in "/" (setuptools' package-dir and
	// packages.find where, Poetry's from, the directory above a package Hatch lists): what an import's name is counted from
	roots []string
}

// The packaging manifests a directory may hold beside pyproject.toml: setup.py is a module of the unit (its path is
// among the unit's files), setup.cfg a manifest read with the unit.
const (
	setupPy  = "setup.py"
	setupCfg = "setup.cfg"
)

// manifestDirs are the directories a manifest of the unit may stand in: the checkout's root ("") and each directory
// holding one of files or above it ("<dir>/"), sorted; a file skip names (an installed dependency's) has none.
func manifestDirs(files []string, skip func(string) bool) []string {
	dirs := map[string]bool{"": true}
	for _, f := range files {
		if skip(f) {
			continue
		}
		for d := path.Dir(f); d != "." && d != "/" && !dirs[d+"/"]; d = path.Dir(d) {
			dirs[d+"/"] = true
		}
	}
	return sortedKeys(dirs)
}

// packaging is what a pyproject.toml states of the distribution it builds. The listing fields are read as written
// only when they are lists of strings (packages = {find = …} lists nothing the index reads).
type packaging struct {
	Project *struct {
		Name string `toml:"name"`
	} `toml:"project"`
	BuildSystem *struct {
		Backend string `toml:"build-backend"`
	} `toml:"build-system"`
	Tool struct {
		Poetry *struct {
			Name        string         `toml:"name"`
			PackageMode *bool          `toml:"package-mode"`
			Packages    toml.Primitive `toml:"packages"`
		} `toml:"poetry"`
		UV *struct {
			Package *bool `toml:"package"`
		} `toml:"uv"`
		Setuptools *struct {
			PyModules  toml.Primitive    `toml:"py-modules"`
			Packages   toml.Primitive    `toml:"packages"`
			PackageDir map[string]string `toml:"package-dir"`
		} `toml:"setuptools"`
		Hatch struct {
			Build struct {
				Targets struct {
					Wheel struct {
						Packages toml.Primitive `toml:"packages"`
					} `toml:"wheel"`
				} `toml:"targets"`
			} `toml:"build"`
		} `toml:"hatch"`
	} `toml:"tool"`
}

// poetryPackage is one entry of Poetry's packages: a package or module (include) under a directory (from).
type poetryPackage struct {
	Include string `toml:"include"`
	From    string `toml:"from"`
}

// readDistributions reads the distributions of the unit's files (paths) from the manifests (nil: not read).
func readDistributions(paths []string, manifests map[string][]byte) *distributions {
	if manifests == nil {
		return &distributions{}
	}
	ds := &distributions{read: true}
	dirs := map[string]bool{}
	for p := range manifests {
		if b := path.Base(p); b == pyproject || b == setupCfg {
			dirs[strings.TrimSuffix(p, b)] = true
		}
	}
	for _, p := range paths {
		if path.Base(p) == setupPy {
			dirs[strings.TrimSuffix(p, setupPy)] = true
		}
	}
	for _, dir := range sortedKeys(dirs) {
		raw, hasProject := manifests[dir+pyproject]
		cfg, hasCfg := manifests[dir+setupCfg]
		hasSetup := slices.Contains(paths, dir+setupPy)
		var d *distribution
		if hasProject {
			d = pyprojectDistribution(dir, raw, paths)
		}
		if hasCfg || hasSetup {
			var roots []string
			if d != nil {
				roots = d.roots
			}
			// what a setup script ships is decided when it runs: every module below it
			d = &distribution{dir: dir, roots: append(roots, setupCfgRoots(dir, string(cfg))...)}
		}
		if d != nil {
			ds.dists = append(ds.dists, *d)
		}
	}
	return ds
}

// setupCfgRoots are the directories a setup.cfg states its packages are in: package_dir's root entry (the one of no
// name) in [options], and where in [options.packages.find]. A setup.py states them in code that runs; what it says is
// not read, and a package below such a directory is found by its __init__.py (ownModules).
func setupCfgRoots(dir, text string) []string {
	var out []string
	section, key := "", ""
	take := func(v string) {
		if v = strings.TrimSpace(v); v != "" && !strings.ContainsAny(v, "*?[") {
			out = append(out, path.Join(dir, v)+"/")
		}
	}
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed[0] == '#' || trimmed[0] == ';' {
			continue
		}
		value := trimmed
		switch {
		case trimmed[0] == '[':
			section, key = strings.Trim(trimmed, "[]"), ""
			continue
		case line[0] != ' ' && line[0] != '\t': // a key; an indented line goes on with its value
			var k string
			k, value, _ = strings.Cut(trimmed, "=")
			key = strings.ReplaceAll(strings.TrimSpace(k), "-", "_")
		}
		switch {
		case section == "options" && key == "package_dir":
			if name, v, ok := strings.Cut(value, "="); ok && strings.TrimSpace(name) == "" {
				take(v)
			}
		case section == "options.packages.find" && key == "where":
			take(value)
		}
	}
	return out
}

// pyprojectDistribution is the distribution pyproject.toml raw in dir declares, nil when it declares none. A file that
// does not read is a distribution shipping everything below it.
func pyprojectDistribution(dir string, raw []byte, paths []string) *distribution {
	var pj packaging
	md, err := toml.Decode(string(raw), &pj)
	if err != nil {
		return &distribution{dir: dir}
	}
	t := &pj.Tool
	if t.Poetry != nil && t.Poetry.PackageMode != nil && !*t.Poetry.PackageMode || t.UV != nil && t.UV.Package != nil && !*t.UV.Package {
		return nil // the project declares itself no package: it is installed as an application, never imported
	}
	if pj.Project == nil && pj.BuildSystem == nil && t.Poetry == nil {
		return nil // a tool's configuration only
	}
	d := &distribution{dir: dir}
	strs := func(p toml.Primitive) ([]string, bool) {
		var out []string
		if md.PrimitiveDecode(p, &out) != nil {
			return nil, false
		}
		return out, true
	}
	listed, all := false, false
	add := func(root string, names []string, ok bool, module bool) {
		if !ok {
			all = true
			return
		}
		listed = true
		for _, n := range names {
			p := dir + root + strings.ReplaceAll(n, ".", "/")
			d.ships = append(d.ships, p+"/")
			if module {
				d.ships = append(d.ships, p+".py")
			}
		}
	}
	if s := t.Setuptools; s != nil {
		root := ""
		for k, v := range s.PackageDir {
			if k != "" {
				all = true // a package mapped to a directory of its own: not read
				continue
			}
			root = strings.TrimSuffix(v, "/") + "/"
			d.roots = append(d.roots, path.Join(dir, v)+"/")
		}
		var find struct {
			Find struct {
				Where []string `toml:"where"`
			} `toml:"find"`
		}
		if md.PrimitiveDecode(s.Packages, &find) == nil {
			for _, w := range find.Find.Where {
				d.roots = append(d.roots, path.Join(dir, w)+"/")
			}
		}
		if md.IsDefined("tool", "setuptools", "py-modules") {
			names, ok := strs(s.PyModules)
			add(root, names, ok, true)
		}
		if md.IsDefined("tool", "setuptools", "packages") {
			names, ok := strs(s.Packages)
			add(root, names, ok, false)
		}
	}
	if t.Poetry != nil && md.IsDefined("tool", "poetry", "packages") {
		var pkgs []poetryPackage
		if md.PrimitiveDecode(t.Poetry.Packages, &pkgs) != nil {
			all = true
		}
		for _, p := range pkgs {
			if p.Include == "" || strings.ContainsAny(p.Include, "*?[") {
				all = true
				continue
			}
			from := ""
			if p.From != "" {
				from = strings.TrimSuffix(p.From, "/") + "/"
				d.roots = append(d.roots, path.Join(dir, p.From)+"/")
			}
			add(from, []string{strings.TrimSuffix(p.Include, ".py")}, true, true)
		}
	}
	if md.IsDefined("tool", "hatch", "build", "targets", "wheel", "packages") {
		paths, ok := strs(t.Hatch.Build.Targets.Wheel.Packages)
		if ok {
			listed = true
			for _, p := range paths {
				p = dir + strings.TrimSuffix(p, "/")
				d.ships = append(d.ships, p+"/", p+".py")
				d.roots = append(d.roots, path.Dir(p)+"/")
			}
		} else {
			all = true
		}
	}
	if !listed && !all {
		d.ships = defaultShips(dir, &pj, paths)
		return d
	}
	if all {
		d.ships = nil
	}
	return d
}

// The build backends whose default package discovery defaultShips reads.
const (
	poetryBackend     = "poetry.core.masonry.api"
	setuptoolsBackend = "setuptools.build_meta"
)

// defaultShips are what a distribution that lists nothing ships by its backend's own discovery, nil (every module
// below dir) where the index does not read it:
//   - Poetry (poetry-core's default packages): the package or module named after the project, its name lower-cased
//     with "-" and "." as "_", in dir or in dir/src.
//   - setuptools (also a [project] with no build system: pip's legacy backend is setuptools): the src layout, every
//     module below dir/src when it holds one. A flat layout's discovery excludes directories by name lists of its
//     own: not read, every module.
func defaultShips(dir string, pj *packaging, paths []string) []string {
	under := func(prefix string) bool {
		return slices.ContainsFunc(paths, func(p string) bool { return strings.HasPrefix(p, prefix) })
	}
	backend := ""
	if pj.BuildSystem != nil {
		backend = pj.BuildSystem.Backend
	}
	switch {
	case backend == poetryBackend || backend == "" && pj.Project == nil && pj.Tool.Poetry != nil:
		name := ""
		if pj.Tool.Poetry != nil {
			name = pj.Tool.Poetry.Name
		}
		if name == "" && pj.Project != nil {
			name = pj.Project.Name
		}
		mod := strings.NewReplacer("-", "_", ".", "_").Replace(strings.ToLower(name))
		if mod == "" {
			return nil
		}
		for _, root := range []string{dir, dir + "src/"} {
			if p := root + mod; under(p+"/") || slices.Contains(paths, p+".py") {
				return []string{p + "/", p + ".py"}
			}
		}
	case backend == setuptoolsBackend || backend == "" && pj.Project != nil:
		if under(dir + "src/") {
			return []string{dir + "src/"}
		}
	}
	return nil
}

// importable reports whether code outside the repository can import the module at path p.
func (ds *distributions) importable(p string) bool {
	if ds == nil || !ds.read {
		return true
	}
	if path.Base(p) == "__main__.py" {
		return false
	}
	for _, d := range ds.dists {
		if strings.HasPrefix(p, d.dir) && d.carries(p) {
			return true
		}
	}
	return false
}

// carries reports whether the distribution ships the module at path p, a path below its directory.
func (d *distribution) carries(p string) bool {
	return d.ships == nil || slices.ContainsFunc(d.ships, func(s string) bool {
		return p == s || strings.HasSuffix(s, "/") && strings.HasPrefix(p, s)
	})
}
