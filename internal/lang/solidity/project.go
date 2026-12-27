package solidity

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// projKind is what makes a directory a project root.
type projKind uint8

const (
	projDefault    projKind = iota + 1 // no configuration above the files: the checkout root, solc's and Hardhat's rules
	projFoundry                        // a foundry.toml
	projRemappings                     // a remappings.txt with no foundry.toml at or above it
)

var projKindNames = map[projKind]string{projDefault: "default", projFoundry: "foundry", projRemappings: "remappings"}

// project is one project root: the files below it compile with its configuration.
type project struct {
	root       string // directory ("" for the checkout root)
	kind       projKind
	configs    []int    // the configuration files it reads (foundry.toml, remappings.txt), by file index
	libs       []string // library directories relative to root (Foundry)
	remappings []remapping
	networks   []networkSetting // the chains foundry.toml names
	libraries  []*library       // Foundry's: what its library directories hold or are declared to hold, by directory
	build      []*buildProfile  // Foundry's: what foundry.toml states of each profile, default first
	gitmodules string           // the .gitmodules that declares its libraries, "" for none
	// librariesErr is why the .gitmodules that declares its libraries does not read
	librariesErr string
	err          string // why its configuration does not read: its units fail with ReasonConfiguration
}

// label is the project's root as fixtures and records print it.
func (pr *project) label() string {
	if pr.root == "" {
		return "."
	}
	return pr.root
}

// readProjects finds the project roots, reads their configuration and derives their remappings. Configuration
// directories are taken from the top down: one inside a dependency (under node_modules, or under a library
// directory of a Foundry project above it) is vendored code compiling in that project, not a project; a
// remappings.txt below a foundry.toml is not one Foundry reads.
func (p *plan) readProjects(ctx context.Context, src lang.Source) error {
	dirs := map[string][2]int{} // dir → (foundry.toml, remappings.txt) file indexes, -1 for none
	for i, f := range p.files {
		if f.Role != lang.RoleManifest {
			continue
		}
		d := dirOf(f.Path)
		e, ok := dirs[d]
		if !ok {
			e = [2]int{-1, -1}
		}
		if path.Base(f.Path) == foundryName {
			e[0] = i
		} else {
			e[1] = i
		}
		dirs[d] = e
	}
	order := make([]string, 0, len(dirs))
	for d := range dirs {
		order = append(order, d)
	}
	sort.Slice(order, func(i, j int) bool {
		di, dj := strings.Count(order[i], "/")+boolInt(order[i] != ""), strings.Count(order[j], "/")+boolInt(order[j] != "")
		if di != dj {
			return di < dj
		}
		return order[i] < order[j]
	})
	for _, d := range order {
		if err := ctx.Err(); err != nil {
			return err
		}
		e := dirs[d]
		if p.insideDependency(d) {
			p.dependencyConfigs += boolInt(e[0] >= 0) + boolInt(e[1] >= 0)
			continue
		}
		if e[0] < 0 && p.nearestProject(d) != nil {
			p.unreadRemappings++
			continue
		}
		pr := &project{root: d, kind: projRemappings}
		if e[0] >= 0 {
			pr.kind = projFoundry
		}
		if err := p.readConfig(pr, e, src); err != nil {
			return err
		}
		p.projects = append(p.projects, pr)
	}
	return nil
}

// readConfig reads a project's foundry.toml and remappings.txt and derives its library remappings; a
// configuration that does not read is the project's error.
func (p *plan) readConfig(pr *project, e [2]int, src lang.Source) error {
	var fc *foundryConfig
	var txt []remapping
	for k, fi := range e {
		if fi < 0 {
			continue
		}
		pr.configs = append(pr.configs, fi)
		raw, err := src.Read(p.files[fi].Path)
		if err != nil {
			return &run.ToolError{Err: err}
		}
		p.raw[fi] = raw
		if pr.err != "" {
			continue
		}
		if k == 0 {
			fc, err = readFoundry(raw)
		} else {
			txt, err = readRemappingsFile(raw)
		}
		if err != nil {
			pr.err = p.files[fi].Path + ": " + err.Error()
		}
	}
	if pr.kind == projFoundry {
		pr.libs = []string{p.defaultLib(pr.root)}
		if fc != nil && fc.libs != nil {
			pr.libs = fc.libs
		}
	}
	if pr.err != "" {
		return nil
	}
	if pr.kind == projFoundry {
		p.readBuild(pr, p.raw[e[0]])
		if fc != nil {
			pr.networks = fc.networks
		}
	}
	var all []remapping
	if fc != nil {
		all = append(all, fc.remappings...)
	}
	all = append(all, txt...)
	if fc != nil && fc.auto {
		all = append(all, p.libraryRemappings(pr)...)
	}
	seen := map[[2]string]bool{}
	for _, r := range all {
		k := [2]string{r.context, r.prefix}
		if !seen[k] {
			seen[k] = true
			pr.remappings = append(pr.remappings, r)
		}
	}
	return nil
}

// defaultLib is Foundry's library directory when foundry.toml names none: lib, or node_modules when only that
// exists (Foundry's find_libs), in the checkout or once its submodules and packages are installed.
func (p *plan) defaultLib(root string) string {
	lib := joinPath(root, "lib")
	for _, m := range p.mounts {
		if under(m.dir, lib) {
			return "lib"
		}
	}
	if !p.hasFilesUnder(lib) && (p.hasFilesUnder(joinPath(root, "node_modules")) || p.installsPackages(root)) {
		return "node_modules"
	}
	return "lib"
}

// libraryRemappings derives `<name>/=<lib>/<name>/src/` for each dependency directory of each library directory
// (its src/ when it holds Solidity files, else the directory itself), then of the dependencies' own lib/
// directories, outer names first (Foundry book, "Remapping dependencies").
func (p *plan) libraryRemappings(pr *project) []remapping {
	var out []remapping
	taken := map[string]bool{}
	queue := append([]string(nil), pr.libs...)
	for len(queue) > 0 {
		lib := path.Clean(queue[0])
		queue = queue[1:]
		for _, name := range p.childDirs(joinPath(pr.root, lib)) {
			dep := lib + "/" + name
			target := dep + "/"
			if p.hasFilesUnder(joinPath(pr.root, dep+"/src")) {
				target = dep + "/src/"
			}
			if !taken[name] {
				taken[name] = true
				out = append(out, remapping{prefix: name + "/", target: target, origin: fromLibrary})
			}
			if p.hasFilesUnder(joinPath(pr.root, dep+"/lib")) {
				queue = append(queue, dep+"/lib")
			}
		}
	}
	return out
}

// childDirs are the names of the directories directly under dir that hold claimed files, or a held library's, in order.
func (p *plan) childDirs(dir string) []string {
	set := p.heldChildDirs(dir)
	for _, f := range p.files[:p.nReal] {
		if !under(f.Path, dir) || f.Path == dir {
			continue
		}
		if c := first(relTo(f.Path, dir)); c != "" {
			set[c] = true
		}
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// hasFilesUnder reports a claimed file below dir, of the checkout or of a held library that stands there.
func (p *plan) hasFilesUnder(dir string) bool { return p.checkedOut(dir) || p.heldUnder(dir) }

// checkedOut reports a claimed file of the checkout below dir.
func (p *plan) checkedOut(dir string) bool {
	for _, f := range p.files[:p.nReal] {
		if strings.HasPrefix(f.Path, dir+"/") {
			return true
		}
	}
	return false
}

// insideDependency reports a directory inside a dependency: under node_modules, or under a library directory of a
// Foundry project above it.
func (p *plan) insideDependency(dir string) bool {
	if underNodeModules(dir + "/") {
		return true
	}
	for _, pr := range p.projects {
		if pr.kind != projFoundry || !under(dir, pr.root) || dir == pr.root {
			continue
		}
		for _, l := range pr.libs {
			if under(dir, joinPath(pr.root, path.Clean(l))) {
				return true
			}
		}
	}
	return false
}

// nearestProject is the project whose root is nearest at or above dir; nil when none.
func (p *plan) nearestProject(dir string) *project {
	var best *project
	for _, pr := range p.projects {
		if under(dir, pr.root) && (best == nil || len(pr.root) > len(best.root)) {
			best = pr
		}
	}
	return best
}

// projectOf is the project a file compiles in: the nearest root above it, else the default project.
func (p *plan) projectOf(f int) *project {
	if pr := p.nearestProject(dirOf(p.place(f))); pr != nil {
		return pr
	}
	if p.dflt == nil {
		p.dflt = &project{root: "", kind: projDefault}
		p.projects = append(p.projects, p.dflt)
	}
	return p.dflt
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
