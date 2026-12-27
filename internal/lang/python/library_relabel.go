package python

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// relabeler names the references of a tree into library code under the library units' packages. The translation
// names every function and class by its qualified name (module, then name) under the unit's one package; a library
// function or class is declared in its module's own unit, under its own name.
type relabeler struct {
	u    *unit
	own  string // the unit the tree is of ("": the repository's): a reference to a declaration of the same unit names no package
	need *needs // what the tree's references need declared (nil: nothing is recorded)
}

// class is library class qn's unit and its name there; ok false for any other name.
func (r *relabeler) class(qn string) (pkg, name string, c *class, ok bool) {
	c = r.u.classes[qn]
	if c == nil || c.mod.lib == nil {
		return "", "", nil, false
	}
	pkg = libraryUnitID(c.mod.lib)
	if pkg == r.own {
		pkg = ""
	}
	return pkg, c.node.Str("name"), c, true
}

func (r *relabeler) typ(t *ctree.TypeRef) {
	if t == nil {
		return
	}
	if t.Kind == ctree.TypeNamed && t.Pkg == "" {
		if pkg, name, _, ok := r.class(t.Named); ok {
			if r.need != nil {
				r.need.classes[t.Named] = true
			}
			t.Pkg, t.Named = pkg, name
		}
	}
	r.typ(t.Elem)
	r.typ(t.Key)
	r.typ(t.Result)
	for _, p := range t.Params {
		r.typ(p)
	}
}

func (r *relabeler) sym(s *ctree.Sym) {
	if s.Pkg != "" {
		return
	}
	switch s.Kind {
	case ctree.SymFunction:
		m, n := r.u.libDef(s.Name)
		if n == nil || m.defined[n.Str("name")].qn != s.Name {
			return
		}
		if r.need != nil {
			r.need.funcs[s.Name] = true
			r.demand(m, "", n.Str("name"))
		}
		if id := libraryUnitID(m.lib); id != r.own {
			s.Pkg = id
		}
		s.Name = n.Str("name")
	case ctree.SymMethod, ctree.SymField:
		pkg, name, c, ok := r.class(s.Owner)
		if !ok {
			return
		}
		if r.need != nil {
			r.need.classes[s.Owner] = true
			if _, method := c.methods[s.Name]; method && s.Kind == ctree.SymMethod {
				callee := s.Name
				if s.Overload != "" {
					callee = s.Overload // a property's accessor: the def of that ordinal (accessorName)
				}
				r.demand(c.mod, name, callee)
			}
		}
		s.Pkg, s.Owner = pkg, name
	case ctree.SymInvalid, ctree.SymGlobal:
	}
}

// demand records library callable (recv, name) of module m as one the repository's code names, when the module's
// source is read (a stub has no code to summarise).
func (r *relabeler) demand(m *module, recv, name string) {
	if m.lib.kind != modSource {
		return
	}
	r.need.demand[lang.LibraryCallable{Library: m.lib.lib.lib, Pkg: libraryUnitID(m.lib), Config: "default", Recv: recv, Name: name}] = true
}

func (r *relabeler) file(f *ctree.File) {
	for _, t := range f.Types {
		for i := range t.Bases {
			b := &t.Bases[i]
			if b.Pkg != "" {
				continue
			}
			if pkg, name, _, ok := r.class(b.Name); ok {
				if r.need != nil {
					r.need.classes[b.Name] = true
				}
				b.Pkg, b.Name = pkg, name
			}
		}
		for _, fd := range t.Fields {
			r.typ(fd.Type)
		}
		r.typ(t.Aliased)
		r.decorators(t.Decorators)
		for _, m := range t.Methods {
			r.fn(m)
		}
	}
	for _, fn := range f.Funcs {
		r.fn(fn)
	}
	for _, g := range f.Globals {
		r.typ(g.Type)
	}
}

func (r *relabeler) decorators(ds []ctree.Decorator) {
	for i := range ds {
		r.sym(&ds[i].Sym)
	}
}

func (r *relabeler) fn(f *ctree.Func) {
	for _, p := range f.Params {
		r.typ(p.Type)
	}
	r.typ(f.Result)
	for i := range f.Captures {
		r.typ(f.Captures[i].Type)
		r.expr(f.Captures[i].Init)
	}
	r.decorators(f.Decorators)
	r.stmt(f.Body)
}

func (r *relabeler) stmt(s *ctree.Stmt) {
	if s == nil {
		return
	}
	if s.Local != nil {
		r.typ(s.Local.Type)
		r.expr(s.Local.Init)
		r.expr(s.Local.Cleanup)
	}
	r.expr(s.X)
	r.expr(s.Post)
	for _, e := range s.Exprs {
		r.expr(e)
	}
	for _, c := range s.List {
		r.stmt(c)
	}
	for _, c := range []*ctree.Stmt{s.Then, s.Else, s.Init, s.Body, s.Finally} {
		r.stmt(c)
	}
	for _, c := range s.Catches {
		for _, t := range c.Types {
			r.typ(t)
		}
		if c.Local != nil {
			r.typ(c.Local.Type)
		}
		r.stmt(c.Body)
	}
}

func (r *relabeler) expr(e *ctree.Expr) {
	if e == nil {
		return
	}
	r.typ(e.Type)
	r.sym(&e.Sym)
	for i := range e.Fields {
		r.sym(&e.Fields[i])
	}
	for _, x := range []*ctree.Expr{e.Recv, e.X, e.Y, e.Then, e.Else, e.Target} {
		r.expr(x)
	}
	for _, a := range e.Args {
		r.expr(a)
	}
	for _, a := range e.Keywords {
		r.expr(a)
	}
	if e.Func != nil {
		r.fn(e.Func)
	}
}
