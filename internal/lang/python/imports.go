package python

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Imports. A module's names are what its own statements define and what its import statements bind, wherever
// they stand at module level (inside an if, a try, an `if TYPE_CHECKING:` block, a with or a loop; never inside a
// function or class). A name a module re-exports (pkg/__init__.py: from .m import f) is resolved through that
// module, so the bindings are computed to a fixed point over the unit. A name bound by two different statements
// is dynamic: which one a use sees depends on the order they run. A name of a module outside the repository is a
// library reference: kLibrary with its dotted path (os.path.join, requests.get), never guessed further.

// importSpec is one name an import statement binds: a module (import a.b, import a.b as x) or a member of a module
// (from base import name).
type importSpec struct {
	module     bool
	base, name string
	open       bool // several modules of the repository have the name, and which one is not known (ownModules.own)
}

// importsOf are the bindings of the import statements in stmts, not entering functions or classes; a name two
// statements bind differently is dynamic.
func (u *unit) importsOf(m *module, stmts []*Node) map[string][]importSpec {
	out := map[string][]importSpec{}
	var visit func(ns []*Node)
	visit = func(ns []*Node) {
		for _, s := range ns {
			switch s.C {
			case "Import":
				for _, a := range s.List("names") {
					written, as := a.Str("name"), a.Str("asname")
					target, known := u.own.own(m.path, written, "")
					if as == "" { // import a.b binds a
						as = firstPart(written)
						target = strings.TrimSuffix(target, strings.TrimPrefix(written, as))
					}
					out[as] = append(out[as], importSpec{module: true, base: target, open: !known})
				}
			case "ImportFrom":
				for _, a := range s.List("names") {
					name, as := a.Str("name"), a.Str("asname")
					base, known := u.fromBase(m, s, name)
					if as == "" {
						as = name
					}
					if name == "*" {
						out["*"] = append(out["*"], importSpec{base: base, name: "*", open: !known}) // starImports binds its names
						continue
					}
					out[as] = append(out[as], importSpec{base: base, name: name, open: !known})
				}
			case "FunctionDef", "AsyncFunctionDef", "ClassDef":
			default:
				for _, f := range []string{"body", "orelse", "finalbody"} {
					visit(s.List(f))
				}
				for _, h := range s.List("handlers") {
					visit(h.List("body"))
				}
			}
		}
	}
	visit(stmts)
	return out
}

// resolveImports binds every module's imported names, to a fixed point (a re-export resolves once the module it
// re-exports from is bound).
func (u *unit) resolveImports() error {
	specs := map[*module]map[string][]importSpec{}
	for _, m := range u.order {
		specs[m] = u.importsOf(m, m.doc.Module.List("body"))
	}
	u.starImports(specs)
	for pass := 0; ; pass++ {
		if pass > len(u.order)+1 {
			return fmt.Errorf("the imports of the unit do not settle after %d passes", pass)
		}
		changed := false
		for _, m := range u.order {
			for name, ss := range specs[m] {
				b := u.bindingOf(m, name, ss)
				if old, ok := m.names[name]; !ok || old != b {
					m.names[name] = b
					changed = true
				}
			}
		}
		if !changed {
			return nil
		}
	}
}

// bindingOf is what name of module m is bound to by the import statements ss (and the module's own definition of
// it, if any): one target, or dynamic when they differ (outside: a library's whichever it is).
func (u *unit) bindingOf(m *module, name string, ss []importSpec) binding {
	var out binding
	differ, outside := false, true
	for i, s := range ss {
		b := u.imported(s)
		differ = differ || i > 0 && b != out
		outside = outside && (b.kind == kLibrary || b.outside)
		out = b
	}
	if d, ok := m.defined[name]; ok && d != out {
		differ, outside = true, false
	}
	if differ {
		return binding{kind: kDynamic, qn: m.name + "." + name, outside: outside}
	}
	return out
}

// imported is the target of one import.
func (u *unit) imported(s importSpec) binding {
	if s.open {
		return binding{kind: kDynamic, qn: join(s.base, s.name)}
	}
	if s.module {
		return u.moduleBinding(s.base)
	}
	return u.member(s.base, s.name)
}

// moduleBinding is a module of the unit, or a library module (dynamic, by its dotted path).
func (u *unit) moduleBinding(name string) binding {
	if _, ok := u.mods[name]; ok {
		return binding{kind: kModule, qn: name}
	}
	if u.failed[name] {
		return binding{kind: kFailed, qn: name}
	}
	return binding{kind: kLibrary, qn: name}
}

// member is name of module base: what that module binds (defined or imported: a re-export), a submodule of it, or
// a library member (dynamic, by its dotted path).
func (u *unit) member(base, name string) binding {
	m, ours := u.mods[base]
	if ours {
		if b, ok := m.names[name]; ok && b.kind != kNone {
			return b
		}
	}
	if _, ok := u.mods[join(base, name)]; ok {
		return binding{kind: kModule, qn: join(base, name)}
	}
	if u.failed[base] || u.failed[join(base, name)] {
		return binding{kind: kFailed, qn: join(base, name)}
	}
	if ours && len(m.starFrom) == 1 { // the module binds it by its one star import of a library, or the import of it fails
		if b, ok := u.libMember(m.starFrom[0], name); ok {
			return b
		}
		return binding{kind: kLibrary, qn: join(m.starFrom[0], name)}
	}
	if ours || u.packageOf(base) {
		// a name the unit's module does not bind: a star import's of one of several libraries, or one set at run time
		return binding{kind: kDynamic, qn: join(base, name), outside: ours && len(m.starFrom) > 1}
	}
	if b, ok := u.libMember(base, name); ok {
		return b // a function or class of a library module the run reads
	}
	return binding{kind: kLibrary, qn: join(base, name)}
}

// resolveBases resolves each class's bases: a class of the unit (or of a library module the run reads) by its
// qualified name; any other base (a library class not read, an expression) is kept as its dotted path or its node
// class and makes the class's lookups open.
func (u *unit) resolveBases(m *module) {
	for _, s := range moduleClasses(m) {
		u.resolveClassBases(m, s)
	}
}

// ownSubscript reports a class that says itself what C[x] is (its own __class_getitem__).
func (u *unit) ownSubscript(qn string) bool {
	c := u.classes[qn]
	return c == nil || c.defs["__class_getitem__"] > 0 && !subscriptIsItself(c.node)
}

// subscriptIsItself reports whether the __class_getitem__ of class statement s gives the class itself, whatever x is (return cls: the
// form of a class that is generic for type checkers alone).
func subscriptIsItself(s *Node) bool {
	found := false
	for _, d := range s.List("body") {
		if d.C != "FunctionDef" || d.Str("name") != "__class_getitem__" {
			continue
		}
		args := d.Node("args")
		if found || args == nil || len(args.List("args")) == 0 {
			return false
		}
		body := d.List("body")
		if len(body) > 0 && body[0].C == "Expr" && body[0].Node("value") != nil && body[0].Node("value").C == "Constant" {
			body = body[1:] // its documentation
		}
		if len(body) != 1 || body[0].C != "Return" {
			return false
		}
		v := body[0].Node("value")
		if v == nil || v.C != "Name" || v.Str("id") != args.List("args")[0].Str("arg") {
			return false
		}
		found = true
	}
	return found
}

// resolveClassBases resolves the bases of the class of module m that statement s declares.
func (u *unit) resolveClassBases(m *module, s *Node) {
	c := u.classNode[s]
	u.basesResolved++ // the classes' bases change: selfFieldTypes' heirs are read again
	bases := s.List("bases")
	if len(bases) > 1 || len(s.List("keywords")) > 0 {
		c.open = true // several bases (C3 linearisation) or a metaclass: not resolved here
	}
	for _, b := range bases {
		t := u.dotted(m, nil, b)
		if b.C == "Subscript" { // a generic class with its arguments (Base[T], Generic[T]): the base is the class (PEP 560)
			if g := u.dotted(m, nil, b.Node("value")); g.kind == kLibrary || g.kind == kClass && !u.ownSubscript(g.qn) {
				t = g
			}
		}
		if t.kind == kClass {
			c.bases = append(c.bases, t.qn)
			continue
		}
		c.open = true
		if t.kind == kNone && b.C == "Name" && builtinExceptions[b.Str("id")] && u.unbound(m, nil, b.Str("id")) {
			t = binding{kind: kLibrary, qn: b.Str("id")} // a builtin exception class (Exception, ValueError): the builtins module's
		}
		if t.kind == kLibrary {
			c.bases = append(c.bases, t.qn)
			c.libBases = append(c.libBases, t.qn)
			continue
		}
		if t.outside {
			if c.outsideAt == nil {
				c.outsideAt = map[int]bool{}
			}
			c.outsideAt[len(c.bases)] = true
		}
		c.bases = append(c.bases, "?"+b.C)
	}
}

// dotted is what a name or a chain of attributes of modules names (a.b.C): its binding, kNone when the
// expression is no such chain. local (nil at module level) gives a function's own imports first.
func (u *unit) dotted(m *module, local map[string]binding, n *Node) binding {
	if m.lib != nil {
		u.inLibrary++
		defer func() { u.inLibrary-- }()
	}
	switch n.C {
	case "Name":
		if b, ok := local[n.Str("id")]; ok {
			return b
		}
		b, _ := u.nameIn(m, n.Str("id"))
		return b
	case "Attribute":
		v := u.dotted(m, local, n.Node("value"))
		switch v.kind {
		case kModule:
			return u.member(v.qn, n.Str("attr"))
		case kLibrary:
			if b, ok := u.libMember(v.qn, n.Str("attr")); ok {
				return b
			}
			return binding{kind: v.kind, qn: v.qn + "." + n.Str("attr")}
		case kFailed:
			return binding{kind: v.kind, qn: v.qn + "." + n.Str("attr")}
		}
	}
	return binding{}
}

// packageOf reports a dotted name that is a package of the unit (a directory whose modules the unit has).
func (u *unit) packageOf(name string) bool {
	if u.packages == nil || u.packagesOf != len(u.mods) {
		u.packages = map[string]bool{}
		for qn := range u.mods {
			for i := range len(qn) {
				if qn[i] == '.' {
					u.packages[qn[:i]] = true // qn has the prefix qn[:i]+"."
				}
			}
		}
		u.packagesOf = len(u.mods)
	}
	return u.packages[name]
}

// importAssign is an import statement: its names are bound statically (resolveImports, a function's local imports),
// except a name of a function that the function also assigns, which is a variable: the import writes it with what
// it imports (a function, a class or module as an unfixed value, a library member by its identity).
func (x *fn) importAssign(n *Node) *ctree.Stmt {
	at := site(n)
	out := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: x.row(n)}
	if x.top {
		return out
	}
	for name, ss := range x.u.importsOf(x.m, []*Node{n}) {
		if _, bound := x.local[name]; bound || !x.isLocal(name) {
			continue
		}
		var v *ctree.Expr
		switch b := x.u.bindingOf(&module{name: x.m.name, defined: map[string]binding{}}, name, ss); b.kind {
		case kFunction:
			v = &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymFunction, Name: b.qn}}
		case kGlobal:
			v = &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: b.qn}}
		case kLibrary:
			v = &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, b.qn)}
		case kModule:
			v = moduleRef(at, b.qn)
		default:
			v = &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowValueRef, Reason: model.ReasonUnsupportedConstruct, Type: unknownType()}
		}
		out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at,
			Target: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: x.typeOfLocal(name)}, Y: v}})
	}
	sort.Slice(out.List, func(i, j int) bool { return out.List[i].X.Target.Local < out.List[j].X.Target.Local })
	return out
}

// starImports binds the names each star import binds: an in-unit module's exported names (its __all__, else its
// names not starting with _), each as an import of that name, and so a library module's the run reads when its
// source states them (libExports); any other module outside the unit binds names no one knows, so every unbound
// name of the importer may be its (starLib), and so may each of the importer's defs and classes.
func (u *unit) starImports(specs map[*module]map[string][]importSpec) {
	stated := map[string][]string{} // the exported names of each library module star-imported, where its source states them
	for _, m := range u.order {
		for _, s := range specs[m]["*"] {
			if _, ours := u.mods[s.base]; ours {
				continue
			}
			if _, asked := stated[s.base]; asked {
				continue
			}
			if names, ok := u.libExports(s.base); ok {
				stated[s.base] = names
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, m := range u.order {
			for _, s := range specs[m]["*"] {
				src, ours := u.mods[s.base]
				if _, lib := stated[s.base]; lib && !ours {
					continue
				}
				if !ours || src.starLib {
					if !m.starLib {
						m.starLib, changed = true, true
					}
					from := []string{s.base}
					if ours {
						from = src.starFrom
					}
					for _, lib := range from {
						if !slices.Contains(m.starFrom, lib) {
							m.starFrom, changed = append(m.starFrom, lib), true
						}
					}
				}
			}
		}
	}
	for _, m := range u.order {
		for _, s := range specs[m]["*"] {
			if src, ours := u.mods[s.base]; ours {
				for _, name := range exportsOf(src, specs[src]) {
					specs[m][name] = append(specs[m][name], importSpec{base: s.base, name: name})
				}
				continue
			}
			for _, name := range stated[s.base] {
				specs[m][name] = append(specs[m][name], importSpec{base: s.base, name: name})
			}
		}
		delete(specs[m], "*")
		if m.starLib {
			for name, b := range m.defined {
				if b.kind == kFunction || b.kind == kClass {
					m.defined[name] = binding{kind: kDynamic, qn: b.qn}
					m.names[name] = m.defined[name]
				}
			}
		}
	}
}

// exportsOf are the names a star import of module m binds: its __all__ when it states one as a literal list or
// tuple of strings, else every name it defines or imports that does not start with _.
func exportsOf(m *module, specs map[string][]importSpec) []string {
	for _, s := range m.doc.Module.List("body") {
		if s.C != "Assign" || len(s.List("targets")) != 1 || s.List("targets")[0].C != "Name" || s.List("targets")[0].Str("id") != "__all__" {
			continue
		}
		v := s.Node("value")
		if v.C != "List" && v.C != "Tuple" {
			continue
		}
		var out []string
		for _, e := range v.List("elts") {
			if e.C == "Constant" && e.K == "str" {
				out = append(out, e.Value())
			}
		}
		return out
	}
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		if name != "*" && !strings.HasPrefix(name, "_") && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for name := range m.defined {
		add(name)
	}
	for name := range specs {
		add(name)
	}
	sort.Strings(out)
	return out
}
