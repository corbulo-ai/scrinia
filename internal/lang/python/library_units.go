package python

import (
	"context"
	"crypto/sha256"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Library units. A library module the repository's code needs a name of is a unit of the run under
// the library origin, named by its file's run path (its module is the unit's name), and it declares exactly what is
// needed —
//
//   - a function the repository's code names (called, or held as a value);
//   - a class the repository's code constructs, derives from, catches, or names in an annotation, with every
//     method, its self fields and, followed the same way, its base classes;
//   - the classes a kept callable's parameter and result annotations name (so a result's methods resolve).
//
// No body, no module-level statement, no module initialiser and no entry role: a callable read from source is
// DeclBodyNotImported, one read from a stub (.pyi, the module has no .py) is declared without a body. A library file
// nothing reaches is never emitted; one reached only for its import statements (a package's __init__ re-exporting a
// name) declares nothing and is no unit.

// libraryUnitID is the identity of the unit of library module lm, the package its declarations are named under: its
// file's run path. A library reference the run does not resolve keeps the package of its dotted path (py:<module>),
// which names no unit: it stays the library reference it is without the library, where the catalogue's rules and
// the demand list find it.
func libraryUnitID(lm *libModule) string { return lm.path }

// LibraryKey is what the unit's key holds of the run's libraries (front.Libraries).
func (l *Language) LibraryKey(r *front.LibraryRun) ([][]byte, error) {
	m, _ := l.manifests.read(r.Manifests)
	return libraryKey(r, m)
}

// LibraryTrees reads the unit with the run's libraries (front.Libraries): the unit is resolved once, the library
// modules its names reach read as they are reached, and the library units are what its trees need of them.
func (l *Language) LibraryTrees(ctx context.Context, outs []front.Output, failed []string, r *front.LibraryRun) (*front.LibraryRead, error) {
	src, err := l.read(outs, failed, r.Manifests)
	if err != nil {
		return nil, err
	}
	m, _ := l.manifests.read(r.Manifests)
	reg, err := newRegistry(r, m)
	if err != nil {
		return nil, err
	}
	w := &libWorld{ctx: ctx, l: l, run: r, reg: reg, docs: map[string]*libDoc{}, aliases: map[string]map[string]bool{}, open: map[string]model.Reason{}}
	trees, u, err := src.resolve(w)
	if err == nil {
		err = w.failure()
	}
	if err != nil {
		return nil, err
	}
	nd := u.libraryNeeds(trees, r.Libs != nil && r.Libs.Whole)
	if err := w.failure(); err != nil {
		return nil, err
	}
	return u.libraryRead(trees, nd), nil
}

// needs are the library declarations a unit needs, by qualified name, and the library callables its code names.
type needs struct {
	funcs, classes map[string]bool
	demand         map[lang.LibraryCallable]bool
	through        map[string]string // a base class → the one class its inherited methods are called through (settleInherited)
}

// libraryNeeds rewrites the references of the repository's trees into library code to name the library units'
// declarations, and returns what those units must declare: what the trees name, and its closure (a class's bases,
// the classes a kept callable's annotations name). whole adds every def and class of each library module read.
func (u *unit) libraryNeeds(trees []*ctree.File, whole bool) *needs {
	nd := &needs{funcs: map[string]bool{}, classes: map[string]bool{}, demand: map[lang.LibraryCallable]bool{}}
	nd.through = u.settleInherited() // before the references are named: a call it rewrites names no library unit
	rl := &relabeler{u: u, need: nd}
	for _, f := range trees {
		rl.file(f)
	}
	u.prefetchClosure(nd, whole)
	u.closeNeeds(nd, whole)
	return nd
}

// prefetchClosure emits, level by level and each level together, the library modules the closure of nd reaches
// that are not read yet: the closure is run on a unit of its own that only notes the modules it would ask for
// (libWorld.deferred), those are emitted as one batch, and it is run again until it asks for none. The closure
// proper (closeNeeds) then finds every module read. What is emitted is exactly what the closure asks for.
func (u *unit) prefetchClosure(nd *needs, whole bool) {
	w := u.lib
	defer func() { w.deferred = nil }()
	for w.failure() == nil {
		w.deferred = map[string]bool{}
		su := newLibraryUnit(u.l, w)
		su.mods, su.failed = u.mods, u.failed // a module of the repository comes before a library's, here as there
		for _, name := range sortedKeys(w.docs) {
			su.libModule(name)
		}
		dry := &needs{funcs: map[string]bool{}, classes: map[string]bool{}}
		for qn := range nd.funcs {
			dry.funcs[qn] = true
		}
		for qn := range nd.classes {
			dry.classes[qn] = true
		}
		su.closeNeeds(dry, whole)
		if len(w.deferred) == 0 {
			return
		}
		batch := sortedKeys(w.deferred)
		w.deferred = nil
		w.fetch(batch)
	}
}

// newLibraryUnit is a unit of no repository module reading the libraries of w: library modules are declared in it
// as they are asked for.
func newLibraryUnit(l *Language, w *libWorld) *unit {
	return &unit{l: l, mods: map[string]*module{}, returns: map[string]*ctree.TypeRef{}, failed: map[string]bool{},
		declaredDefs: map[*Node]bool{}, defOrd: map[*Node]uint32{}, funcOf: map[*Node]*ctree.Func{}, typeOf: map[*Node]*ctree.Type{},
		classNode: map[*Node]*class{}, globalTypes: map[string]*ctree.TypeRef{}, changedGlobals: map[string]*ctree.TypeRef{}, lib: w, libMods: map[string]*module{}, libNone: map[string]bool{}}
}

// closeNeeds closes nd: a kept class keeps its bases, a kept callable (a kept class's methods among them) the
// classes its annotations name; whole adds every def and class of each library module read.
func (u *unit) closeNeeds(nd *needs, whole bool) {
	var queue []string
	closed := map[string]bool{}
	add := func() {
		for _, set := range []map[string]bool{nd.funcs, nd.classes} {
			for qn := range set {
				if !closed[qn] {
					closed[qn] = true
					queue = append(queue, qn)
				}
			}
		}
		sort.Strings(queue)
	}
	for {
		if whole {
			for _, name := range sortedKeys(u.libMods) {
				m := u.libMods[name]
				for _, n := range sortedKeys(m.defined) {
					switch b := m.defined[n]; b.kind {
					case kFunction:
						nd.funcs[b.qn] = true
					case kClass:
						nd.classes[b.qn] = true
					}
				}
			}
		}
		add()
		if len(queue) == 0 {
			return
		}
		for _, qn := range queue {
			if nd.classes[qn] {
				c := u.class(qn)
				if c == nil {
					continue
				}
				for _, b := range c.bases {
					if u.libraryClass(b) {
						nd.classes[b] = true
					}
				}
				for _, s := range c.node.List("body") {
					if s.C == "FunctionDef" || s.C == "AsyncFunctionDef" {
						u.annotated(c.mod, s, nd)
					}
				}
				continue
			}
			if m, n := u.libDef(qn); n != nil {
				u.annotated(m, n, nd)
			}
		}
		queue = nil
	}
}

// annotated adds to nd the library classes the parameter and result annotations of def n of library module m name.
func (u *unit) annotated(m *module, n *Node, nd *needs) {
	args := n.Node("args")
	ps := append(positional(n), args.List("kwonlyargs")...)
	types := []*ctree.TypeRef{u.annot(m, nil, n.Node("returns"))}
	for _, p := range ps {
		types = append(types, u.annot(m, nil, p.Node("annotation")))
	}
	var visit func(t *ctree.TypeRef)
	visit = func(t *ctree.TypeRef) {
		if t == nil {
			return
		}
		if t.Kind == ctree.TypeNamed && t.Pkg == "" && u.libraryClass(t.Named) {
			nd.classes[t.Named] = true
		}
		visit(t.Elem)
		visit(t.Key)
		visit(t.Result)
		for _, p := range t.Params {
			visit(p)
		}
	}
	for _, t := range types {
		visit(t)
	}
}

// libraryRead is the unit's reading: its trees and one library unit per library module with a needed declaration.
func (u *unit) libraryRead(trees []*ctree.File, nd *needs) *front.LibraryRead {
	out := &front.LibraryRead{Trees: trees, Counts: map[string]int64{}, Dependency: u.lib.dependency, Emitted: u.lib.docs}
	for _, name := range sortedKeys(u.libMods) {
		m := u.libMods[name]
		f := &ctree.File{Path: m.path, ReferenceObjects: true}
		for _, s := range moduleClasses(m) {
			if c := u.classNode[s]; nd.classes[c.qn] && m.defined[s.Str("name")] == (binding{kind: kClass, qn: c.qn}) {
				f.Types = append(f.Types, u.libraryType(m, c, s))
			}
		}
		for _, s := range m.doc.Module.List("body") {
			if (s.C == "FunctionDef" || s.C == "AsyncFunctionDef") && nd.funcs[m.name+"."+s.Str("name")] {
				f.Funcs = append(f.Funcs, u.libraryCallable(m, nil, s))
			}
		}
		if len(f.Types) == 0 && len(f.Funcs) == 0 {
			continue
		}
		id := libraryUnitID(m.lib)
		(&relabeler{u: u, own: id}).file(f)
		d := u.lib.docs[name]
		file := lang.File{Path: m.path, Size: int64(len(d.content)), Content: sha256.Sum256(d.content), Class: model.CodeClassVendored, Role: lang.RoleSource}
		out.Units = append(out.Units, &front.LibraryUnit{ID: id, Name: name, Dir: dirOf(m.path), Library: m.lib.lib.lib, File: file,
			Content: d.content, Tree: f})
	}
	for c := range nd.demand {
		out.Demand = append(out.Demand, c)
	}
	out.Published = u.published(nd, nd.through)
	read := int64(0)
	for _, d := range u.lib.docs {
		if d.doc != nil {
			read++
		} else {
			out.Counts[countNotRead+d.reason.String()]++
		}
	}
	if read > 0 {
		out.Counts[countRead] = read
	}
	if len(out.Units) > 0 {
		out.Counts[countUnits] = int64(len(out.Units))
	}
	for _, why := range u.lib.open {
		out.Counts[countNotEstablished+why.String()]++
	}
	return out
}

// The coverage lines of a unit's library reading.
const (
	countRead           = "library files read"
	countNotRead        = "library files not read: "
	countUnits          = "library units declared"
	countNotEstablished = "library names not established: "
)

// dependency is the dependency a library package the unit's code still refers to by its spelled path belongs to
// (front.LibraryRead.Dependency). A package that is a library unit of the run is none: its declarations are in the
// run.
func (w *libWorld) dependency(pkg string) (front.Dependency, bool) {
	if !strings.HasPrefix(pkg, "py:") {
		return front.Dependency{}, false
	}
	d, ok := w.reg.dependency(pkg)
	if !ok {
		return d, false
	}
	// the package's module is a library's the run could not read declarations of: foreign code, or a file the
	// parser rejected
	mod := strings.TrimPrefix(pkg, "py:")
	if lm, _ := w.reg.locate(mod); lm != nil && lm.kind == modForeign {
		d.Reason = model.ReasonForeignCode
	} else if ld := w.docs[mod]; ld != nil && ld.reason != model.ReasonInvalid {
		d.Reason = ld.reason
	}
	return d, true
}

// libraryType is the declaration of library class c (statement s of library module m): its bases, the fields its
// methods assign on self, and every method, none with a body.
func (u *unit) libraryType(m *module, c *class, s *Node) *ctree.Type {
	u.class(c.qn)
	t := &ctree.Type{Name: s.Str("name"), Site: site(s), Nominal: true, Outside: true, Visibility: m.visibility(nil, s.Str("name"))}
	t.Bases = c.declaredBases(site(s))
	for _, name := range c.fields {
		t.Fields = append(t.Fields, &ctree.Field{Name: name, Type: unknownType(), Site: site(s), NotImported: m.lib.kind == modSource,
			Visibility: m.visibility(c, name)})
	}
	for _, b := range s.List("body") {
		if b.C == "FunctionDef" || b.C == "AsyncFunctionDef" {
			t.Methods = append(t.Methods, u.libraryCallable(m, c, b))
		}
	}
	return t
}

// libraryCallable is the declaration of def n of library module m (a method of c when c is not nil): its
// parameters and result as annotated, and no body — not imported when the module is source, absent when it is a
// stub. Its types name library classes by their qualified names; the relabeller names them under their units.
func (u *unit) libraryCallable(m *module, c *class, n *Node) *ctree.Func {
	f := &ctree.Func{Name: n.Str("name"), Kind: model.CallableFunction, Site: site(n), Exported: true, Outside: true,
		Visibility: m.visibility(c, n.Str("name")), NotImported: m.lib.kind == modSource, Ord: u.defOrd[n], Async: n.C == "AsyncFunctionDef", Generator: lazyCall(n)}
	params := positional(n)
	if c != nil {
		f.Owner, f.Kind, f.Virtual = c.node.Str("name"), model.CallableMethod, true
		if f.Name == "__init__" {
			f.Kind, f.Virtual = model.CallableConstructor, false
		}
		if len(params) > 0 && !u.decoratedBy(m, n, "staticmethod") {
			f.Instance = true
			params = params[1:]
		}
	}
	for i, p := range params {
		f.Params = append(f.Params, &ctree.Param{Name: p.Str("arg"), Local: ctree.LocalID(i + 1), Type: u.annot(m, nil, p.Node("annotation")), Site: site(p)})
	}
	f.Result = u.annot(m, nil, n.Node("returns"))
	return f
}
