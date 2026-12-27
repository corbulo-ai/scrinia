package solidity

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// method is how an import path found its file.
type method uint8

const (
	viaRelative      method = iota + 1 // ./ or ../, joined to the importing file's directory
	viaRemapping                       // a remapping from foundry.toml or remappings.txt
	viaRemappingAuto                   // a remapping derived from a library directory
	viaRoot                            // a direct path under the project root
	viaLib                             // a direct path under a library directory (Foundry)
	viaNodeModules                     // a direct path in the nearest node_modules at or above the importing file
	viaStub                            // no file of the checkout: a stub source unit of the package the path names
)

var methodNames = map[method]string{viaRelative: "relative", viaRemapping: "remapping", viaRemappingAuto: "remapping-auto",
	viaRoot: "root", viaLib: "lib", viaNodeModules: "node_modules", viaStub: "stub"}

// outcome is where one import path leads: a file of the checkout, or nothing, with why.
type outcome struct {
	file   int // the file; -1 when unresolved
	via    method
	reason model.Reason // why unresolved: MissingDependency, or Configuration when the project's configuration does not read
	detail string
	sought string // unresolved: the one path from the checkout's root the import names (relative, or remapped); "" for none
	stand  uint8  // viaStub: how the stub's version stands to the project's selection (store.StubExact, …)
	mount  *mount // no file, or a stub's: the library left unfetched the file is one of, nil for none
}

// lookedIn is the library, at its commit, an import would have been read from had the run its files; "" for none.
func (o outcome) lookedIn() string {
	if o.mount == nil {
		return ""
	}
	return o.mount.name()
}

// missing is o, the outcome of file f's import of name that led to no file, with the library the file is one of when the
// checkout left that library unfetched: the version is then one the plan looked for.
func (p *plan) missing(f int, pr *project, name string, direct bool, o outcome) outcome {
	return p.missingOf(f, pr, name, direct, p.lookedIn(pr, name, direct), o)
}

// missingOf is missing with the library the file is one of, nil for none.
func (p *plan) missingOf(f int, pr *project, name string, direct bool, in *mount, o outcome) outcome {
	if o.mount = in; o.mount != nil {
		p.look(f, o.mount)
		o.detail = joinDetail(o.detail, "of the library "+o.mount.name())
	}
	return p.stubbed(pr, name, direct, o)
}

// found is the outcome of file f's import that led to file hit: one of a held library makes that version one the plan
// looked for.
func (p *plan) found(f, hit int, via method) outcome {
	if sf := p.stubOf[hit]; sf != nil && sf.from != nil {
		p.look(f, sf.from)
	}
	return outcome{file: hit, via: via}
}

// resolvePath resolves an import path of file f as solc does under the project's configuration (Solidity
// documentation, "Import Path Resolution" and "Import Remapping"; Foundry book, "Remapping dependencies"): a path
// starting with ./ or ../ is joined to the importer's directory; then the remapping with the longest context that
// prefixes the importer's source unit name, and among those the longest prefix of the path, replaces that prefix
// (relative paths too: checked with solc); a remapped or relative path names the file under the project root. A
// direct path is looked up under the project root, then under each library directory (Foundry), or in the
// nearest node_modules at or above the importer (any other project: Node's lookup, as Hardhat resolves packages).
// A direct path's . and .. segments are collapsed for the lookup (solc keeps them in the source unit name: one
// file, two names). A path that leaves the checkout or names no claimed source file is unresolved.
func (p *plan) resolvePath(f int, spec string) outcome {
	pr := p.projectOf(f)
	if pr.err != "" {
		return outcome{file: -1, reason: model.ReasonConfiguration, detail: pr.err}
	}
	unit := relTo(p.place(f), pr.root)
	relative := spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")
	name, via := spec, method(0)
	if relative {
		name, via = path.Join(path.Dir(unit), spec), viaRelative
	}
	if r, ok := pr.remap(unit, name); ok {
		name, via = r.target+strings.TrimPrefix(name, r.prefix), viaRemapping
		if r.origin == fromLibrary {
			via = viaRemappingAuto
		}
	}
	if via != 0 {
		if hit, ok := p.source(joinPath(pr.root, name)); ok {
			return p.found(f, hit, via)
		}
		return p.missing(f, pr, name, false, outcome{file: -1, reason: model.ReasonMissingDependency, detail: "no file " + joinPath(pr.root, name),
			sought: inCheckout(joinPath(pr.root, name))})
	}
	if hit, ok := p.source(joinPath(pr.root, name)); ok {
		return p.found(f, hit, viaRoot)
	}
	if pr.kind == projFoundry {
		for _, l := range pr.libs {
			if hit, ok := p.source(joinPath(pr.root, l+"/"+name)); ok {
				return p.found(f, hit, viaLib)
			}
		}
		return p.missing(f, pr, name, true, outcome{file: -1, reason: model.ReasonMissingDependency, detail: "no file under the root or the libraries"})
	}
	hit, in, ok := p.inNodeModules(f, name)
	if ok {
		return p.found(f, hit, viaNodeModules)
	}
	if in == nil {
		in = p.lookedIn(pr, name, true)
	}
	return p.missingOf(f, pr, name, true, in, outcome{file: -1, reason: model.ReasonMissingDependency, detail: "no file under the root or in node_modules"})
}

// remap selects the remapping solc applies to name imported from the source unit unit: of those whose context
// prefixes unit and whose prefix prefixes name, the longest context, then the longest prefix (the list holds one
// remapping per context and prefix: readConfig keeps the first by priority).
func (pr *project) remap(unit, name string) (remapping, bool) {
	best, found := remapping{}, false
	for _, r := range pr.remappings {
		if !strings.HasPrefix(unit, r.context) || !strings.HasPrefix(name, r.prefix) {
			continue
		}
		if !found || len(r.context) > len(best.context) ||
			len(r.context) == len(best.context) && len(r.prefix) > len(best.prefix) {
			best, found = r, true
		}
	}
	return best, found
}

// inCheckout is fp with . and .. collapsed, "" for a path leaving the checkout.
func inCheckout(fp string) string {
	c := path.Clean(fp)
	if c == ".." || strings.HasPrefix(c, "../") || strings.HasPrefix(c, "/") {
		return ""
	}
	return c
}

// source finds a claimed source file at a checkout path, collapsing . and ..; a path leaving the checkout names
// none. The checkout's own file comes before the one of a held library that stands there (held.go).
func (p *plan) source(fp string) (int, bool) {
	c := inCheckout(fp)
	if c == "" {
		return 0, false
	}
	i, ok := p.byPath[c]
	if !ok {
		return p.heldSource(c)
	}
	return i, p.files[i].Role == lang.RoleSource
}
