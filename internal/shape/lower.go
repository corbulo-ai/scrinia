package shape

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Tree is program p's checked tree, and the text of its file: one line per declaration and statement, each node's
// site the range of its line, so a question's answer names a line of the file.
func Tree(p Program) (*ctree.File, []byte, error) {
	b := &builder{p: p, types: map[string]*TypeDecl{}, funcs: map[string]*FuncDecl{}}
	for i := range p.Types {
		b.types[p.Types[i].Name] = &p.Types[i]
	}
	for i := range p.Funcs {
		b.funcs[p.Funcs[i].Name] = &p.Funcs[i]
	}
	f := &ctree.File{Path: File(p.Module), ImportsStated: true, SignaturesStated: true}
	b.line("module %s", p.Module)
	for i := range p.Types {
		t := &p.Types[i]
		ct := &ctree.Type{Name: b.q(t.Name), Site: b.line("type %s", t.Name), Nominal: true, NominalMembers: true}
		if t.Kind == Interface {
			ct.Kind = model.TypeDeclInterface // never instantiated: its methods have no bodies
		}
		for _, base := range t.Implements {
			ct.Bases = append(ct.Bases, ctree.Base{Name: b.q(base), Site: ct.Site})
		}
		for _, fd := range t.Fields {
			ct.Fields = append(ct.Fields, &ctree.Field{Name: fd.Name, Type: b.typ(fd.Type), Site: b.line("  field %s", fd.Name)})
		}
		for j := range t.Methods {
			m, err := b.fn(&t.Methods[j], t)
			if err != nil {
				return nil, nil, err
			}
			ct.Methods = append(ct.Methods, m)
		}
		f.Types = append(f.Types, ct)
	}
	for i := range p.Funcs {
		fn, err := b.fn(&p.Funcs[i], nil)
		if err != nil {
			return nil, nil, err
		}
		f.Funcs = append(f.Funcs, fn)
	}
	if b.err != nil {
		return nil, nil, b.err
	}
	return f, []byte(b.text.String()), nil
}

// File is the path of module m's file.
func File(m string) string { return m + ".shape" }

type builder struct {
	p     Program
	types map[string]*TypeDecl
	funcs map[string]*FuncDecl
	text  strings.Builder
	err   error
}

// scope is one callable's locals by name: its own ids, numbered from 1, and their types.
type scope struct {
	owner *TypeDecl
	ids   map[string]ctree.LocalID
	refs  map[string]Ref
	next  ctree.LocalID
}

func (s *scope) declare(name string, r Ref) ctree.LocalID {
	s.next++
	s.ids[name], s.refs[name] = s.next, r
	return s.next
}

func newScope(owner *TypeDecl) *scope {
	return &scope{owner: owner, ids: map[string]ctree.LocalID{}, refs: map[string]Ref{}}
}

// line writes one line of the file and returns its site.
func (b *builder) line(format string, args ...any) ctree.Site {
	start := uint32(b.text.Len())
	fmt.Fprintf(&b.text, format, args...)
	end := uint32(b.text.Len())
	b.text.WriteByte('\n')
	return ctree.Site{Start: start, End: end}
}

func (b *builder) fail(format string, args ...any) {
	if b.err == nil {
		b.err = fmt.Errorf("shape %s: "+format, append([]any{b.p.Module}, args...)...)
	}
}

func (b *builder) q(name string) string { return b.p.Module + "." + name }

func (b *builder) typ(r Ref) *ctree.TypeRef {
	switch {
	case r.Named != "":
		return ctree.Named(b.q(r.Named))
	case r.Func != nil:
		var ps []*ctree.TypeRef
		for _, p := range r.Func.Params {
			ps = append(ps, b.typ(p))
		}
		return ctree.FuncOf(ps, b.result(r.Func.Result))
	case r.List != nil:
		return ctree.SliceOf(b.typ(*r.List))
	case r.Chan != nil:
		return ctree.ChanOf(b.typ(*r.Chan))
	}
	return ctree.Basic(model.BasicInt, 64)
}

func (b *builder) result(r *Ref) *ctree.TypeRef {
	if r == nil {
		return ctree.Void()
	}
	return b.typ(*r)
}

// fn is function d, a method of owner when owner is set.
func (b *builder) fn(d *FuncDecl, owner *TypeDecl) (*ctree.Func, error) {
	f := &ctree.Func{Name: b.q(d.Name), Kind: model.CallableFunction, Result: b.result(d.Result), Exported: true}
	if owner != nil {
		f.Name, f.Owner, f.Instance, f.Virtual = d.Name, b.q(owner.Name), true, true
		f.Kind = model.CallableMethod
		if owner.Kind == Interface {
			f.Kind, f.Abstract = model.CallableInterfaceMethod, true
		}
		f.Site = b.line("method %s.%s", owner.Name, d.Name)
	} else {
		f.Site = b.line("func %s", d.Name)
	}
	sc := newScope(owner)
	for _, p := range d.Params {
		f.Params = append(f.Params, &ctree.Param{Name: p.Name, Local: sc.declare(p.Name, p.Type), Type: b.typ(p.Type), Site: f.Site})
	}
	if d.Body != nil {
		f.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: f.Site, List: b.stmts(sc, d.Body)}
	}
	return f, b.err
}

func (b *builder) stmts(sc *scope, ss []Stmt) []*ctree.Stmt {
	var out []*ctree.Stmt
	for i := range ss {
		out = append(out, b.stmt(sc, &ss[i]))
	}
	return out
}

func (b *builder) stmt(sc *scope, s *Stmt) *ctree.Stmt {
	site := b.line("  stmt %d", s.Kind)
	switch s.Kind {
	case Let:
		x, r := b.expr(sc, s.X, site)
		id := sc.declare(s.Local, r)
		return &ctree.Stmt{Kind: ctree.StmtLocal, Site: site, Local: &ctree.Local{Name: s.Local, ID: id, Type: b.typ(r), Init: x, Site: site}}
	case Assign:
		place, _ := b.expr(sc, s.Place, site)
		x, _ := b.expr(sc, s.X, site)
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: site, Type: place.Type, Target: place, Y: x}}
	case Do:
		x, _ := b.expr(sc, s.X, site)
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, X: x}
	case Return:
		st := &ctree.Stmt{Kind: ctree.StmtReturn, Site: site}
		if s.X != nil {
			st.X, _ = b.expr(sc, s.X, site)
		}
		return st
	case If:
		x, _ := b.expr(sc, s.X, site)
		cond := &ctree.Expr{Kind: ctree.ExprOperator, Site: site, Type: ctree.Basic(model.BasicBool, 0), Op: model.OperatorEq, X: x,
			Y: &ctree.Expr{Kind: ctree.ExprLit, Site: site, Type: ctree.Basic(model.BasicInt, 64), Lit: model.LitInt, Text: "0"}}
		st := &ctree.Stmt{Kind: ctree.StmtIf, Site: site, X: cond, Then: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, List: b.stmts(sc, s.Body)}}
		if s.Else != nil {
			st.Else = &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, List: b.stmts(sc, s.Else)}
		}
		return st
	case ForEach:
		x, r := b.expr(sc, s.X, site)
		if r.List == nil {
			b.fail("for each over %v, no list", r)
			return &ctree.Stmt{Kind: ctree.StmtNull, Site: site}
		}
		id := sc.declare(s.Local, *r.List)
		return &ctree.Stmt{Kind: ctree.StmtForEach, Site: site, X: x, Local: &ctree.Local{Name: s.Local, ID: id, Type: b.typ(*r.List), Site: site},
			Body: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, List: b.stmts(sc, s.Body)}}
	case Send:
		ch, cr := b.expr(sc, s.Place, site)
		if cr.Chan == nil {
			b.fail("send on %v, no channel", cr)
		}
		x, _ := b.expr(sc, s.X, site)
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, X: &ctree.Expr{Kind: ctree.ExprExt, Site: site, Type: ctree.Void(), X: ch, Y: x, Ext: sendExt{}}}
	case Spawn:
		if s.X == nil || s.X.Kind != Call {
			b.fail("spawn of no call")
			return &ctree.Stmt{Kind: ctree.StmtNull, Site: site}
		}
		callee, _ := b.expr(sc, &Expr{Kind: FuncRef, Name: s.X.Name}, site)
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, X: &ctree.Expr{Kind: ctree.ExprExt, Site: site, Type: ctree.Void(), X: callee,
			Args: b.args(sc, s.X.Args, site), Ext: spawnExt{}}}
	}
	b.fail("statement kind %d", s.Kind)
	return &ctree.Stmt{Kind: ctree.StmtNull, Site: site}
}

// typeOf is the program's declared type of that name.
func (b *builder) typeOf(name string) *TypeDecl {
	t, ok := b.types[name]
	if !ok {
		b.fail("no type %s", name)
	}
	return t
}

func (b *builder) expr(sc *scope, e *Expr, site ctree.Site) (*ctree.Expr, Ref) {
	switch e.Kind {
	case Name:
		id, ok := sc.ids[e.Name]
		if !ok {
			b.fail("no local %s", e.Name)
			return &ctree.Expr{Kind: ctree.ExprInvalid}, Ref{}
		}
		r := sc.refs[e.Name]
		return &ctree.Expr{Kind: ctree.ExprLocal, Site: site, Local: id, Type: b.typ(r)}, r
	case This:
		if sc.owner == nil {
			b.fail("this outside a method")
			return &ctree.Expr{Kind: ctree.ExprInvalid}, Ref{}
		}
		r := Ref{Named: sc.owner.Name}
		return &ctree.Expr{Kind: ctree.ExprThis, Site: site, Type: b.typ(r)}, r
	case FieldOf:
		x, xr := b.expr(sc, e.X, site)
		t := b.typeOf(xr.Named)
		if t == nil {
			return x, Ref{}
		}
		for _, fd := range t.Fields {
			if fd.Name == e.Name {
				return &ctree.Expr{Kind: ctree.ExprField, Site: site, X: x, Type: b.typ(fd.Type),
					Sym: ctree.Sym{Kind: ctree.SymField, Owner: b.q(t.Name), Name: fd.Name}}, fd.Type
			}
		}
		b.fail("no field %s of %s", e.Name, t.Name)
		return x, Ref{}
	case Call:
		d, ok := b.funcs[e.Name]
		if !ok {
			b.fail("no function %s", e.Name)
			return &ctree.Expr{Kind: ctree.ExprInvalid}, Ref{}
		}
		r := deref(d.Result)
		return &ctree.Expr{Kind: ctree.ExprCall, Site: site, Type: b.result(d.Result), Args: b.args(sc, e.Args, site),
			Sym: ctree.Sym{Kind: ctree.SymFunction, Name: b.q(d.Name)}}, r
	case CallMethod:
		x, xr := b.expr(sc, e.X, site)
		t := b.typeOf(xr.Named)
		if t == nil {
			return x, Ref{}
		}
		for i := range t.Methods {
			m := &t.Methods[i]
			if m.Name == e.Name {
				return &ctree.Expr{Kind: ctree.ExprCall, Site: site, Type: b.result(m.Result), Recv: x, Args: b.args(sc, e.Args, site),
					Sym: ctree.Sym{Kind: ctree.SymMethod, Owner: b.q(t.Name), Name: m.Name}}, deref(m.Result)
			}
		}
		b.fail("no method %s of %s", e.Name, t.Name)
		return x, Ref{}
	case CallValue:
		x, xr := b.expr(sc, e.X, site)
		if xr.Func == nil {
			b.fail("call of a value of no function type")
			return x, Ref{}
		}
		return &ctree.Expr{Kind: ctree.ExprCallValue, Site: site, X: x, Type: b.result(xr.Func.Result), Args: b.args(sc, e.Args, site)}, deref(xr.Func.Result)
	case FuncRef:
		d, ok := b.funcs[e.Name]
		if !ok {
			b.fail("no function %s", e.Name)
			return &ctree.Expr{Kind: ctree.ExprInvalid}, Ref{}
		}
		r := Ref{Func: &Sig{Result: d.Result}}
		for _, p := range d.Params {
			r.Func.Params = append(r.Func.Params, p.Type)
		}
		return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: site, Type: b.typ(r), Sym: ctree.Sym{Kind: ctree.SymFunction, Name: b.q(d.Name)}}, r
	case Closure:
		return b.closure(sc, e, site)
	case New:
		r := Ref{Named: e.Name}
		if b.typeOf(e.Name) == nil {
			return &ctree.Expr{Kind: ctree.ExprInvalid}, r
		}
		return &ctree.Expr{Kind: ctree.ExprConstruct, Site: site, Heap: true, Type: b.typ(r)}, r
	case List:
		elem := e.Elem
		r := Ref{List: &elem}
		return &ctree.Expr{Kind: ctree.ExprCollection, Site: site, Type: b.typ(r), Args: b.args(sc, e.Args, site)}, r
	case Lit:
		return &ctree.Expr{Kind: ctree.ExprLit, Site: site, Type: ctree.Basic(model.BasicInt, 64), Lit: model.LitInt, Bits: e.Int, Text: fmt.Sprint(e.Int)}, Ref{}
	case MakeChan:
		elem := e.Elem
		r := Ref{Chan: &elem}
		return &ctree.Expr{Kind: ctree.ExprExt, Site: site, Type: b.typ(r), Ext: makeChanExt{}}, r
	case Recv:
		x, xr := b.expr(sc, e.X, site)
		if xr.Chan == nil {
			b.fail("receive from %v, no channel", xr)
			return x, Ref{}
		}
		return &ctree.Expr{Kind: ctree.ExprExt, Site: site, Type: b.typ(*xr.Chan), X: x, Ext: recvExt{}}, *xr.Chan
	}
	b.fail("expression kind %d", e.Kind)
	return &ctree.Expr{Kind: ctree.ExprInvalid}, Ref{}
}

func deref(r *Ref) Ref {
	if r == nil {
		return Ref{}
	}
	return *r
}

func (b *builder) args(sc *scope, es []*Expr, site ctree.Site) []*ctree.Expr {
	var out []*ctree.Expr
	for _, a := range es {
		x, _ := b.expr(sc, a, site)
		out = append(out, x)
	}
	return out
}

// closure is closure e of the callable sc is: its own callable, its captures read from sc's locals.
func (b *builder) closure(sc *scope, e *Expr, site ctree.Site) (*ctree.Expr, Ref) {
	in := newScope(sc.owner)
	f := &ctree.Func{Kind: model.CallableClosure, Result: b.result(e.Result), Site: site}
	r := Ref{Func: &Sig{Result: e.Result}}
	for _, name := range e.Captures {
		outer, ok := sc.ids[name]
		if !ok {
			b.fail("closure captures %s, no local", name)
			continue
		}
		cr := sc.refs[name]
		f.Captures = append(f.Captures, ctree.Capture{Outer: outer, Inner: in.declare(name, cr), Name: name, Type: b.typ(cr), Site: site})
	}
	for _, p := range e.Params {
		f.Params = append(f.Params, &ctree.Param{Name: p.Name, Local: in.declare(p.Name, p.Type), Type: b.typ(p.Type), Site: site})
		r.Func.Params = append(r.Func.Params, p.Type)
	}
	f.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, List: b.stmts(in, e.Body)}
	return &ctree.Expr{Kind: ctree.ExprClosure, Site: site, Type: b.typ(r), Func: f}, r
}
