package python

import (
	"context"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Resolution into library code. A library module stays a library reference (kLibrary, its dotted path) for the
// repository's code, as it is when no library is read; what changes is a name of it: where the run reads the
// module's source and the source binds the name to one def or one class — in the module itself or, through its
// import statements, in another library module read — the name is that function or class, by its defining module.
// Any other name of a library module stays the library reference it is today: a variable, a decorated def, a name
// bound twice (try: from ._c import f / except ImportError: from ._py import f), a name the module does not bind
// (a module __getattr__), a module that is foreign code or was not located. Nothing is guessed, and holding a
// library never takes a resolved name away.
//
// Library modules are read as they are reached: the modules the repository's import statements name are emitted
// together before the unit is resolved, and any other the resolution reaches (a module a library's own import
// statement takes a needed name from, a base class's module) is emitted when it is first asked for. A library file
// nothing reaches is never emitted.

// libWorld is the library reading of one unit: the registry and the library modules emitted so far.
type libWorld struct {
	ctx  context.Context
	l    *Language
	run  *front.LibraryRun
	reg  *registry
	docs map[string]*libDoc // library modules asked of the emitter, by dotted name
	err  error              // the first failure emitting or reading a library file: the reading fails with it
	// deferred, when set, collects the library modules asked for that are not read yet instead of emitting each
	// where it is asked: a unit that only finds out what a later one will ask (prefetchClosure)
	deferred map[string]bool
	// aliases are the dotted paths the repository's code names each library function and class by (its qualified
	// name → the paths): its published names, which the catalogue's rules state a library's declarations under
	aliases map[string]map[string]bool
	// calls are the calls of the repository's code on a value of one library class of a method (or the constructor)
	// a base class declares (library_class.go)
	calls []inheritedCall
	// open are the library names the repository's code refers to that are not established, each with the reason
	open map[string]model.Reason
}

// libDoc is one library module as emitted: its tree, or why the emitter gave none.
type libDoc struct {
	lm      *libModule
	doc     *doc
	errs    *sink // the first error a translation met reading the tree's nodes
	content []byte
	reason  model.Reason // why it could not be read (ReasonInvalid: it was)
}

// unread reports a library module whose tree a translation met a node of that it does not read (a field of a shape
// the table does not have): code read from the module is not established.
func (d *libDoc) unread() bool { return d.errs != nil && d.errs.err != nil }

// libModule is library module name as the run reads it, emitted when it is first asked for: its defs and classes
// are declared, its import statements kept for the names asked of it. nil when no library holds it as source or
// stub, a module of the repository has its name, or its file could not be read.
func (u *unit) libModule(name string) *module {
	if u.lib == nil {
		return nil
	}
	if m, ok := u.libMods[name]; ok {
		return m
	}
	if u.libNone[name] {
		return nil
	}
	if !u.libraryName(name) {
		u.libNone[name] = true
		return nil
	}
	d := u.lib.docs[name]
	if d == nil && u.lib.deferred != nil {
		u.lib.deferred[name] = true // noted for the next batch (prefetchClosure); not read by this unit
		u.libNone[name] = true
		return nil
	}
	if d == nil {
		u.lib.fetch([]string{name})
		d = u.lib.docs[name]
	}
	if d == nil || d.doc == nil {
		u.libNone[name] = true
		return nil
	}
	m := &module{path: d.lm.path, name: name, doc: d.doc, lib: d.lm, libNames: map[string]binding{}}
	m.specs = u.importsOf(m, m.doc.Module.List("body"))
	u.libMods[name] = m
	u.declare(m)
	return m
}

// libraryName reports a dotted name that is a library module the run can read: a source or stub file of a library,
// and no module of the repository (which comes before a library's of its name).
func (u *unit) libraryName(name string) bool {
	if _, ours := u.mods[name]; ours || u.failed[name] || u.packageOf(name) {
		return false
	}
	lm, _ := u.lib.reg.locate(name)
	return lm != nil && (lm.kind == modSource || lm.kind == modStub)
}

// notEstablished is the reason library module base does not give its name name to the repository's code, when the
// run's libraries say one: the module is foreign code, two candidates stand for it, or its file did not parse.
func (u *unit) notEstablished(base string) model.Reason {
	lm, why := u.lib.reg.locate(base)
	switch {
	case lm == nil:
		return why
	case lm.kind == modForeign:
		return model.ReasonForeignCode
	}
	if d := u.lib.docs[base]; d != nil {
		return d.reason
	}
	return model.ReasonInvalid
}

// libMember is what name of library module base is for the code naming it: a function or a class of a library
// module the run reads, or the library reference the module's own import of the name states (a name it takes from
// another library). ok false when the name is not established: it stays the library reference base.name.
func (u *unit) libMember(base, name string) (binding, bool) {
	if u.lib == nil {
		return binding{}, false
	}
	spelled := join(base, name)
	m := u.libModule(base)
	if m == nil {
		if why := u.notEstablished(base); why != model.ReasonInvalid {
			u.lib.open[spelled] = why
		}
		return binding{}, false
	}
	b := u.libName(m, name)
	switch b.kind {
	case kFunction, kClass:
		if b.kind == kClass && !u.constructible(b.qn) {
			// what constructing the class runs is not established from the source read: the name stays the
			// library reference it is, never a class whose construction is open
			u.lib.open[spelled] = model.ReasonOpenDispatch
			return binding{}, false
		}
		if u.inLibrary == 0 { // the repository's own code names it by this path: its published name
			if u.lib.aliases[b.qn] == nil {
				u.lib.aliases[b.qn] = map[string]bool{}
			}
			u.lib.aliases[b.qn][spelled] = true
		}
		return b, true
	case kLibrary:
		return b, b.qn != spelled
	case kDynamic:
		u.lib.open[spelled] = model.ReasonDynamicCode
	case kNone:
		if lm, _ := u.lib.reg.locate(spelled); lm == nil {
			u.lib.open[spelled] = model.ReasonDynamicName // the module's source binds no such name
		}
	}
	return binding{}, false
}

// libName is what name is bound to in library module m: its own def, class or variable, or what its import
// statements bind (followed through the library modules read). A name bound twice, or imported and defined, is
// dynamic, as in the repository's modules; a name the module does not bind is kNone.
func (u *unit) libName(m *module, name string) binding {
	if b, ok := m.libNames[name]; ok {
		return b
	}
	// a name bound through itself (two modules importing it from each other) is not established
	m.libNames[name] = binding{kind: kDynamic, qn: m.name + "." + name}
	b := u.libBind(m, name)
	m.libNames[name] = b
	return b
}

func (u *unit) libBind(m *module, name string) binding {
	d, defined := m.defined[name]
	specs := m.specs[name]
	if len(specs) == 0 {
		if defined {
			return d
		}
		return u.libStar(m, name)
	}
	var out binding
	for i, s := range specs {
		b := u.libImported(m, s)
		if i > 0 && b != out {
			return binding{kind: kDynamic, qn: m.name + "." + name}
		}
		out = b
	}
	if defined && d != out {
		return binding{kind: kDynamic, qn: m.name + "." + name}
	}
	return out
}

// libImported is the target of one import statement of library module m.
func (u *unit) libImported(m *module, s importSpec) binding {
	if s.module {
		return binding{kind: kLibrary, qn: s.base}
	}
	spelled := join(s.base, s.name)
	if _, ours := u.mods[s.base]; ours || u.failed[s.base] {
		return binding{kind: kDynamic, qn: spelled} // a library importing a module of the repository's name: not followed
	}
	if s.base == m.name {
		return binding{kind: kLibrary, qn: spelled} // from . import sub, in a package's __init__: its submodule
	}
	if sm := u.libModule(s.base); sm != nil {
		if b := u.libName(sm, s.name); b.kind != kNone {
			return b
		}
	}
	return binding{kind: kLibrary, qn: spelled}
}

// libStar is what a name library module m neither defines nor imports by name is bound to by its star imports: the
// name of the one star-imported library module whose source exports it; kNone when none does, dynamic when the
// exports of one of them are not stated.
func (u *unit) libStar(m *module, name string) binding {
	out := binding{}
	for _, s := range m.specs["*"] {
		names, ok := u.libExports(s.base)
		if !ok {
			if lm, _ := u.lib.reg.locate(s.base); lm == nil {
				continue // a star import of a module no library of the run holds (the standard library's)
			}
			return binding{kind: kDynamic, qn: m.name + "." + name}
		}
		for _, n := range names {
			if n != name {
				continue
			}
			b := u.libName(u.libMods[s.base], name)
			if out.kind != kNone && b != out {
				return binding{kind: kDynamic, qn: m.name + "." + name}
			}
			out = b
		}
	}
	return out
}

// libExports are the names a star import of library module base binds, when the run reads the module and its
// source states them: its __all__ when that is one literal list or tuple of strings the module never changes, else
// (no __all__) its own defs, classes, variables and imported names not starting with _. ok false when the module is
// not read, builds __all__ at run time, or has a star import itself.
func (u *unit) libExports(base string) (names []string, ok bool) {
	m := u.libModule(base)
	if m == nil {
		return nil, false
	}
	var all []*Node
	changed := false
	walk(m.doc.Module, func(n *Node) {
		switch n.C {
		case "Assign", "AnnAssign", "AugAssign":
			targets := n.List("targets")
			if t := n.Node("target"); t != nil {
				targets = append(targets, t)
			}
			for _, t := range targets {
				if t.C == "Name" && t.Str("id") == "__all__" {
					if n.C == "Assign" && len(targets) == 1 {
						all = append(all, n)
					} else {
						changed = true
					}
				}
			}
		case "Attribute": // __all__.append(...), __all__.extend(...)
			if v := n.Node("value"); v != nil && v.C == "Name" && v.Str("id") == "__all__" {
				changed = true
			}
		}
	})
	switch {
	case changed || len(all) > 1:
		return nil, false
	case len(all) == 1:
		v := all[0].Node("value")
		if v == nil || v.C != "List" && v.C != "Tuple" {
			return nil, false
		}
		for _, e := range v.List("elts") {
			if e.C != "Constant" || e.K != "str" {
				return nil, false
			}
			names = append(names, e.Value())
		}
		return names, true
	}
	if len(m.specs["*"]) > 0 {
		return nil, false
	}
	seen := map[string]bool{}
	for name := range m.defined {
		seen[name] = true
	}
	for name := range m.specs {
		seen[name] = true
	}
	for name := range seen {
		if !strings.HasPrefix(name, "_") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, true
}

// nameIn is what module-level name name of module m is bound to: a repository module's settled names, a library
// module's name as its source binds it.
func (u *unit) nameIn(m *module, name string) (binding, bool) {
	if m.lib == nil {
		b, ok := m.names[name]
		return b, ok
	}
	b := u.libName(m, name)
	return b, b.kind != kNone
}

// libraryClass reports a class of a library module the run reads.
func (u *unit) libraryClass(qn string) bool {
	c := u.classes[qn]
	return c != nil && c.mod.lib != nil
}

// returnType is the declared result of function or method qn: a repository callable's as declaredTypes recorded it,
// a library callable's read from its def when first asked.
func (u *unit) returnType(qn string) (*ctree.TypeRef, bool) {
	if t, ok := u.returns[qn]; ok {
		return t, true
	}
	if u.lib == nil {
		return nil, false
	}
	m, n := u.libDef(qn)
	if n == nil {
		return nil, false
	}
	t := callResult(n, u.annot(m, nil, n.Node("returns")))
	u.returns[qn] = t
	return t, true
}

// libDef is the def of library function or method qn (module.name, or class.name), with its module; nil when qn
// names none.
func (u *unit) libDef(qn string) (*module, *Node) {
	owner, name := parent(qn), qn[strings.LastIndex(qn, ".")+1:]
	if c := u.classes[owner]; c != nil {
		if c.mod.lib == nil {
			return nil, nil
		}
		return c.mod, c.methods[name]
	}
	m := u.libMods[owner]
	if m == nil || m.defined[name].kind != kFunction {
		return nil, nil
	}
	for _, s := range m.doc.Module.List("body") {
		if (s.C == "FunctionDef" || s.C == "AsyncFunctionDef") && s.Str("name") == name {
			return m, s
		}
	}
	return nil, nil
}
