package typescript

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The declarations body typing reads outside the module it translates: the
// Standard types (each lib file's and @types/node's declarations), the npm stubs, and the declaration fragments of
// the checkout's other modules (the unit's own members and its dependency units'). Every source is a declaration
// fragment; a declaration is found by the identity references name it by. Interfaces merge: an identity may have
// a declaration in several files (Array in es5 and es2015.core; Response in lib.dom and @types/node), and a lookup
// sees every one in scope.

// tfrag is one declaration fragment the typing reads, with its children index built once (it is shared by the
// units of a run, which translate concurrently).
type tfrag struct {
	f     *model.FileFragment
	owner string // the Standard types: the lib file's name, or "node" for @types/node; otherwise ""
	once  sync.Once
	kids  map[model.DeclIx][]int // the declarations each declaration encloses, in row order
}

// children are the rows declaration row encloses (model.NoDecl: the top-level rows).
func (fr *tfrag) children(row model.DeclIx) []int {
	fr.once.Do(func() {
		fr.kids = map[model.DeclIx][]int{}
		for i, p := range fr.f.Decls.Parent {
			fr.kids[p] = append(fr.kids[p], i)
		}
	})
	return fr.kids[row]
}

// str is a string of the fragment's pool ("" for none).
func (fr *tfrag) str(x model.StrIx) string {
	if x == model.NoStr {
		return ""
	}
	return fr.f.Strings.At(x)
}

// tloc is one declaration of a source: its fragment and row.
type tloc struct {
	fr  *tfrag
	row int
}

func (l tloc) kind() model.DeclKind { return l.fr.f.Decls.Kind[l.row] }

// symSpec is declaration l's symbol, as its own module's bodies name it.
func (l tloc) symSpec() translate.SymSpec {
	d := &l.fr.f.Decls
	return translate.SymSpec{Kind: symKind(d.Kind[l.row], d.Sub[l.row]), Pkg: l.fr.pkg(), Name: l.fr.str(d.Name[l.row]),
		Recv: l.fr.str(d.Recv[l.row]), Ord: d.Ord[l.row]}
}

// pkg is the package (module path) fragment fr declares in.
func (fr *tfrag) pkg() string         { return fr.str(fr.f.Header.Package) }
func (l tloc) sub() uint8             { return l.fr.f.Decls.Sub[l.row] }
func (l tloc) name() string           { return l.fr.str(l.fr.f.Decls.Name[l.row]) }
func (l tloc) flags() model.DeclFlags { return l.fr.f.Decls.Flags[l.row] }
func (l tloc) typ() model.TypeIx      { return l.fr.f.Decls.Type[l.row] }

// tname is an identity as references name it, without its ordinal: overloads and merged declarations share it.
type tname struct{ pkg, recv, name string }

// tindex is one source's declarations by identity, in fragment then row order.
type tindex struct {
	frags  []*tfrag
	decls  map[tname][]tloc
	owners map[[2]string]bool // (module, owner path) of every declaration with an owner
}

// indexRecord indexes a stub or Standard types record by its declaration index (published identities). A
// Standard record's fragments are owned by their lib file (lib:<name>//) or by @types/node.
func indexRecord(data, names []byte) (*tindex, error) {
	frags, err := stubFragments(data, names)
	if err != nil {
		return nil, err
	}
	x := &tindex{decls: map[tname][]tloc{}, owners: map[[2]string]bool{}}
	for _, f := range frags {
		fr := &tfrag{f: f}
		path := f.Strings.At(f.Header.Path)
		switch {
		case strings.HasPrefix(path, stdLibPrefix):
			fr.owner = strings.TrimSuffix(strings.TrimPrefix(path, stdLibPrefix), "//")
		case strings.HasPrefix(path, "npm:@types/node//"):
			fr.owner = "node"
		}
		x.frags = append(x.frags, fr)
	}
	b, err := store.ParseNamed(data, names)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secStubDecls)
	if !ok {
		return nil, fmt.Errorf("%w: no declaration index", store.ErrCorrupt)
	}
	var r stubDeclsRecord
	if err := b.View(i, secStubDecls, &r); err != nil {
		return nil, err
	}
	d := &r.Decls
	for k := range d.Kind {
		if int(d.Frag[k]) >= len(x.frags) || int(d.Decl[k]) >= len(x.frags[d.Frag[k]].f.Decls.Kind) {
			return nil, fmt.Errorf("%w: declaration index row %d outside the record", store.ErrCorrupt, k)
		}
		n := tname{pkg: r.Strings.At(d.Pkg[k]), recv: r.Strings.At(d.Recv[k]), name: r.Strings.At(d.Name[k])}
		x.decls[n] = append(x.decls[n], tloc{fr: x.frags[d.Frag[k]], row: int(d.Decl[k])})
		x.owners[[2]string{n.pkg, n.recv}] = true
	}
	return x, nil
}

// merge adds y's declarations to x (in y's order after x's).
func (x *tindex) merge(y *tindex) {
	x.frags = append(x.frags, y.frags...)
	for n, ls := range y.decls {
		x.decls[n] = append(x.decls[n], ls...)
	}
	for k := range y.owners {
		x.owners[k] = true
	}
}

// indexFragment indexes a module of the checkout by its declarations' own identities (the module's path, the
// owner path, the name).
func indexFragment(f *model.FileFragment, into *tindex) {
	fr := &tfrag{f: f}
	into.frags = append(into.frags, fr)
	pkg := f.Strings.At(f.Header.Package)
	for i, k := range f.Decls.Kind {
		switch k {
		case model.DeclParam, model.DeclResult, model.DeclTypeParam, model.DeclImport, model.DeclBase, model.DeclInvalid:
			continue
		case model.DeclTypeDecl, model.DeclField, model.DeclCallable, model.DeclVariable, model.DeclNamespace, model.DeclVariant:
		}
		n := tname{pkg: pkg, recv: fr.str(f.Decls.Recv[i]), name: fr.str(f.Decls.Name[i])}
		into.decls[n] = append(into.decls[n], tloc{fr: fr, row: i})
		into.owners[[2]string{n.pkg, n.recv}] = true
	}
}

// tenv is what one configuration's bodies read of the declarations outside their module: the Standard types in its
// scope, the stubs, and the checkout modules the unit holds or imports.
type tenv struct {
	std     *tindex
	rank    map[string]int // the Standard owners in scope: lib files in closure order, then @types/node
	stubs   *stubIndex
	modules map[string]*tindex // a checkout module's path → its declarations
	// globals are the configuration's ambient global declarations by name (a script file's top-level declarations,
	// a module's declare global): one global interface merges every declaration of its name (TypeScript's
	// declaration merging in the global scope), so a global type the Standard types declare is also declared by them
	globals map[string][]ambientRef
}

// mergedGlobal reports whether (pkg, recv, name) is a declaration of a global interface or type, a script file's top-level one or one in a
// module's declare global (no class, value or function of that name is a global): the global type itself (globalThis), whose
// declarations merge. A global class keeps its file's identity (its calls dispatch on its own declaration).
func (e *tenv) mergedGlobal(pkg, recv, name string) bool {
	if e == nil || recv != "" && recv != "global" {
		return false
	}
	found := false
	for _, r := range e.globals[name] {
		if r.kind != "type" {
			return false
		}
		found = found || r.file == pkg && r.recv == recv
	}
	return found
}

// decls are the declarations of identity (pkg, recv, name) the configuration sees, in scope order.
func (e *tenv) decls(pkg, recv, name string) []tloc {
	if e == nil {
		return nil
	}
	n := tname{pkg: pkg, recv: recv, name: name}
	switch {
	case pkg == "globalThis":
		if e.std == nil {
			return nil // the Standard types themselves are being built: their globals are their own modules'
		}
		var out []tloc
		for _, l := range e.std.decls[n] {
			if _, ok := e.rank[l.fr.owner]; ok || l.fr.owner == "node" && n.nodesOwn() {
				out = append(out, l)
			}
		}
		sortByRank(out, e.rank)
		if recv != "" {
			return out
		}
		// the checkout's declarations merging into the global type, after the Standard ones
		for _, r := range e.globals[name] {
			if x := e.modules[r.file]; x != nil && e.mergedGlobal(r.file, r.recv, name) {
				out = append(out, x.decls[tname{pkg: r.file, recv: r.recv, name: name}]...)
			}
		}
		return out
	case strings.HasPrefix(pkg, "node:"):
		if e.std == nil {
			return nil
		}
		return e.std.decls[n]
	case strings.HasPrefix(pkg, "npm:"):
		if x := e.stubs.types(pkg); x != nil {
			return x.decls[n]
		}
		return nil
	}
	if x := e.modules[pkg]; x != nil {
		return x.decls[n]
	}
	return nil
}

// owns reports declarations owned by (pkg, owner) in reach (an object literal's members under the const holding it).
func (e *tenv) owns(pkg, owner string) bool {
	if x := e.modules[pkg]; x != nil {
		return x.owners[[2]string{pkg, owner}]
	}
	return false
}

// sortByRank orders Standard declarations by their owner's place in the scope (stable within an owner).
func sortByRank(ls []tloc, rank map[string]int) {
	for i := 1; i < len(ls); i++ {
		for j := i; j > 0 && rank[ls[j].fr.owner] < rank[ls[j-1].fr.owner]; j-- {
			ls[j], ls[j-1] = ls[j-1], ls[j]
		}
	}
}

// envFor builds the typing environment of configuration ci's units: its Standard scope, the stubs and the given
// checkout modules.
func (p *plan) envFor(ci int, modules map[string]*tindex) *tenv {
	e := &tenv{stubs: p.lang.stubs, modules: modules, rank: map[string]int{}}
	if ci < len(p.ambient) && p.ambient[ci] != nil {
		e.globals = p.ambient[ci].globals
	}
	if p.lang.std != nil {
		e.std = p.lang.std.types
		sc := p.std[ci]
		if sc.bad == "" {
			for i, l := range sc.libs {
				e.rank[l] = i
			}
			if sc.node {
				e.rank["node"] = len(sc.libs)
			}
		}
	}
	return e
}

// secUnitTypes is a resolve unit output's declaration fragment of one member module (Ordinal: its place among the
// unit's files): what importers' body typing reads of it.
const secUnitTypes = secSurface + 2

// depTypes are the checkout modules a unit's body typing reads: its own members (own, filled as their fragments are
// built) and the member modules of its dependency units, by path; and the hash of what they declare (every module's
// types hash, through its surface), which every body key of the unit holds: a body's types may rest on any of them.
func depTypes(deps []run.Result, sc *surfaces, own *tindex) (modules map[string]*tindex, hash [32]byte, err error) {
	out := map[string]*tindex{}
	var lines []string
	for path := range sc.mods {
		out[path] = own
		lines = append(lines, fmt.Sprintf("own %s %x", path, sc.of(path).hash))
	}
	for _, d := range deps {
		if d.State == run.StateFailed {
			continue
		}
		b, err := store.Parse(d.Output)
		if err != nil {
			return nil, [32]byte{}, fmt.Errorf("dependency %s: %w", d.ID.Name, err)
		}
		x := &tindex{decls: map[tname][]tloc{}, owners: map[[2]string]bool{}}
		for i, e := range b.Entries() {
			if e.Kind != secUnitTypes {
				continue
			}
			var f model.FileFragment
			if err := b.View(i, secUnitTypes, &f); err != nil {
				return nil, [32]byte{}, fmt.Errorf("dependency %s: %w", d.ID.Name, err)
			}
			indexFragment(&f, x)
			out[f.Strings.At(f.Header.Package)] = x
		}
	}
	for path, sf := range sc.deps {
		lines = append(lines, fmt.Sprintf("dep %s %x", path, sf.hash))
	}
	sort.Strings(lines)
	return out, sha256.Sum256([]byte(strings.Join(lines, "\n"))), nil
}
