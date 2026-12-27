package golang

import (
	"bytes"
	"go/ast"
	"go/token"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// Narrowed library declarations. A held library package is declared only as far as the repository's
// code needs it: the names the repository's files select from the package (lib.Open, lib.Options: read from their
// syntax when the plan is built, before anything is type-checked), and from each of those every declaration its
// remaining syntax names — the types of a signature, the fields of a struct, the methods of a kept type (all of
// them: a type's method set decides what it implements), a type alias of a kept type (a method may be declared on
// it), the constants of one declaration together. A kept declaration's qualified names are in turn what its package
// needs of the packages it imports. Nothing else of the package is parsed into the type check, declared or stored.
//
// The rule is by name and over-approximates: an identifier a kept declaration holds keeps the package-level
// declaration of that name whatever it refers to, so the kept declarations type-check as they do in the whole
// package and the repository's code sees the types it would have seen. The needs of a package are one set per
// directory: its units under different configurations share files, which the first of them owns and declares.

// unitNeeds are the declarations a library unit keeps: every one for a unit declared whole, else the pieces its
// package's needs reach.
type unitNeeds struct {
	whole bool
	keep  map[string]bool    // the names the unit's kept pieces declare (unit.keep)
	kept  map[int][]*libDecl // per file of the unit, its kept pieces
}

// isLibrary reports whether the unit is a held library's.
func (u *unit) isLibrary() bool { return u.module != nil && u.module.Library != nil }

// wholeLibraries reports whether the run declares its held packages whole (lang.Libraries.Whole).
func (p *plan) wholeLibraries() bool { return p.lang.libs != nil && p.lang.libs.Whole }

// needsOf is the set of names needed of the library package in directory dir.
func (p *plan) needsOf(dir string) map[string]bool {
	if p.libNeeds[dir] == nil {
		p.libNeeds[dir] = map[string]bool{}
	}
	return p.libNeeds[dir]
}

// closeNeeds are the declarations library unit u keeps: from the names needed of its package (and those a linkname
// directive of the repository binds or an advisory of the run names), every piece declaring one, the methods of a kept type, the aliases of a kept
// type, and every piece declaring a name one of those holds. The names kept join the package's needs: a unit of the
// directory under another configuration, planned already, is planned again when they grow.
func (p *plan) closeNeeds(u int) *unitNeeds {
	un := p.units[u]
	nd := &unitNeeds{whole: p.wholeLibraries(), kept: map[int][]*libDecl{}}
	type piece struct {
		file int
		d    *libDecl
	}
	var all []piece
	byName, byRecv, byAlias := map[string][]int{}, map[string][]int{}, map[string][]int{}
	for _, fi := range un.files {
		uses, err := p.usesOf(fi, true)
		if err != nil {
			p.fail(err)
			continue
		}
		if nd.whole {
			nd.kept[fi] = uses.decls
			continue
		}
		for _, d := range uses.decls {
			i := len(all)
			all = append(all, piece{file: fi, d: d})
			for _, n := range d.names {
				byName[n] = append(byName[n], i)
			}
			if d.recv != "" {
				byRecv[d.recv] = append(byRecv[d.recv], i)
			}
			if d.alias != "" {
				byAlias[d.alias] = append(byAlias[d.alias], i)
			}
		}
	}
	if nd.whole {
		return nd
	}
	nd.keep = map[string]bool{}
	shared := p.needsOf(un.dir)
	var queue []string
	for n := range shared {
		queue = append(queue, n)
	}
	for n := range p.linkNeeds[un.importPath] {
		queue = append(queue, n)
	}
	for n := range p.advised[advisedKey(un.module.Library, un.importPath)] {
		queue = append(queue, n)
	}
	taken := make([]bool, len(all))
	grew := false
	for len(queue) > 0 {
		n := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if nd.keep[n] || len(byName[n]) == 0 {
			continue
		}
		nd.keep[n] = true
		if !shared[n] {
			shared[n], grew = true, true
		}
		for _, group := range [][]int{byName[n], byRecv[n], byAlias[n]} {
			for _, i := range group {
				if taken[i] {
					continue
				}
				taken[i] = true
				queue = append(queue, all[i].d.names...)
				for id := range all[i].d.idents {
					if !nd.keep[id] && len(byName[id]) > 0 {
						queue = append(queue, id)
					}
				}
			}
		}
	}
	for i, pc := range all {
		if taken[i] {
			nd.kept[pc.file] = append(nd.kept[pc.file], pc.d)
		}
	}
	if grew {
		p.regrow(un.dir, u)
	}
	return nd
}

// demand adds to the needs of the library package unit t declares what unit un's import ip of it needs: for a
// repository unit (nd nil) what its files select from the import, for a library unit what its kept pieces do.
func (p *plan) demand(un *unit, nd *unitNeeds, ip string, t int) {
	target := p.units[t]
	if !target.isLibrary() || p.wholeLibraries() {
		return
	}
	names, shared, grew := p.packageNames(target.dir), p.needsOf(target.dir), false
	for _, fi := range un.files {
		if !p.imports(fi, ip) {
			continue
		}
		uses, err := p.usesOf(fi, nd != nil)
		if err != nil {
			p.fail(err)
			return
		}
		decls := uses.decls
		if nd != nil {
			decls = nd.kept[fi]
		}
		needs, _ := importNeeds(uses, decls, ip, names)
		for n := range needs {
			if !shared[n] {
				shared[n], grew = true, true
			}
		}
	}
	if grew {
		p.regrow(target.dir, -1)
	}
}

// advisedKey names package pkg of library version l where the plan keeps the names advisories name (the lock's hash
// is not an advisory's to give).
func advisedKey(l *lang.Library, pkg string) string { return l.Module + "@" + l.Version + "\x00" + pkg }

// regrow queues the planned library units of directory dir, but unit but, to be planned again: the needs of their
// package grew.
func (p *plan) regrow(dir string, but int) {
	for _, u := range p.libPlanned[dir] {
		if u != but && !p.libQueued[u] {
			p.libQueued[u] = true
			p.libQueue = append(p.libQueue, u)
		}
	}
}

// resolveAll resolves the imports of every unit, creating the units they need, until no library package's needs
// grow: a library unit whose package is needed further after its imports were resolved is resolved again (its kept
// declarations may name more of the packages it imports).
func (p *plan) resolveAll() {
	p.linknameNeeds()
	p.advised = map[string]map[string]bool{}
	if p.lang.libs != nil {
		for _, s := range p.lang.libs.Advised {
			k := advisedKey(&s.Library, s.Pkg)
			if p.advised[k] == nil {
				p.advised[k] = map[string]bool{}
			}
			name, _, _ := strings.Cut(s.Symbol, ".") // "T.M": the method's type, kept with its methods
			p.advised[k][name] = true
		}
	}
	for next := 0; ; {
		for ; next < len(p.units); next++ {
			p.resolveImports(next)
		}
		if len(p.libQueue) == 0 {
			break
		}
		u := p.libQueue[0]
		p.libQueue = p.libQueue[1:]
		p.libQueued[u] = false
		p.resolveImports(u)
	}
	p.libUses = nil // the files' syntax tables are the plan's only while it is built
}

// linknameNeeds reads the linkname directives of the repository's files that bind a body-less function to a
// declaration of another package (`//go:linkname local importpath.name`, in a file importing unsafe): the name is
// needed of that package when it is a held library's (link binds the two declarations).
func (p *plan) linknameNeeds() {
	for fi := range p.files {
		if !p.isGo(fi) || !p.imports(fi, "unsafe") {
			continue
		}
		data, err := p.src.Read(p.files[fi].Path)
		if err != nil {
			p.fail(err)
			return
		}
		for _, line := range bytes.Split(data, []byte("\n")) {
			m := linknameLine.FindSubmatch(bytes.TrimSpace(line))
			if len(m) != 3 {
				continue
			}
			if pkg, member, ok := linkTarget(string(m[2])); ok {
				if p.linkNeeds[pkg] == nil {
					p.linkNeeds[pkg] = map[string]bool{}
				}
				name, _, _ := strings.Cut(member, " ") // "T m": the method's type
				p.linkNeeds[pkg][name] = true
			}
		}
	}
}

// narrowDecls removes from a library unit's files, before its type check, every declaration piece the unit does not
// keep (unit.keep): it is never type-checked, declared or stored. Nothing is removed from a repository unit or a
// library unit declared whole.
func narrowDecls(u *unit, files []*ast.File) {
	if u.keep == nil {
		return
	}
	for _, f := range files {
		drop := map[ast.Node]bool{}
		for _, pc := range declPieces(f) {
			switch {
			case pc.kept(u.keep):
			case pc.spec != nil:
				drop[pc.spec] = true
			default:
				drop[pc.decl] = true
			}
		}
		decls := f.Decls[:0]
		for _, d := range f.Decls {
			if drop[d] {
				continue
			}
			if g, ok := d.(*ast.GenDecl); ok && g.Tok != token.IMPORT && g.Tok != token.CONST {
				specs := g.Specs[:0]
				for _, s := range g.Specs {
					if !drop[s] {
						specs = append(specs, s)
					}
				}
				if g.Specs = specs; len(specs) == 0 {
					continue
				}
			}
			decls = append(decls, d)
		}
		f.Decls = decls
	}
}
