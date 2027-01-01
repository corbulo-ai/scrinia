package cfamily

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// special is the body the language gives an implicit special member of record owner (clang declares it, its body
// is the language's rule, [class.dtor], [class.ctor], [class.copy]):
//   - the destructor runs the members' destructors in reverse declaration order, then the bases' in reverse;
//   - the default constructor runs the bases' default constructors in order, then the members';
//   - the copy and move constructors and assignments copy every member of their argument into this.
//
// Only destructors and constructors the repository declares are called; a library one is the library's (K10).
func (c *Ctx) special(d, owner *Decl, f *ctree.Func) *ctree.Stmt {
	at := ctree.Site{Start: d.S, End: d.E}
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at}
	switch d.Special {
	case "dtor":
		body.List = c.destroyParts(owner, at)
	case "default":
		body.List = c.constructParts(owner, nil, at)
	case "copy", "move", "copyassign", "moveassign":
		if len(f.Params) != 1 {
			c.Fail("%s: implicit %s with %d parameters", d.Self.Q, d.Special, len(f.Params))
			return body
		}
		// *this = *src: the object the argument refers to, copied whole into this one
		p := f.Params[0]
		src := &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: p.Type, Local: p.Local}
		self := this(owner, at)
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, Row: RowImplicitMember,
			X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Row: RowImplicitMember, Type: self.Type.Elem,
				Target: &ctree.Expr{Kind: ctree.ExprDeref, Site: at, Type: self.Type.Elem, X: self},
				Y:      &ctree.Expr{Kind: ctree.ExprDeref, Site: at, Type: self.Type.Elem, X: src}}})
		if d.Special == "copyassign" || d.Special == "moveassign" {
			body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, X: this(owner, at)})
		}
	default:
		body.List = append(body.List, &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: RowImplicitMember, Reason: model.ReasonUnsupportedConstruct})
	}
	return body
}

// ctorBody is a written constructor: its initialisers, the default construction of every base and member it does
// not initialise (bases first, then members in declaration order: [class.base.init]), then its body.
func (c *Ctx) ctorBody(d, owner *Decl) *ctree.Stmt {
	body := c.Stmt(d.Body)
	pre := c.constructParts(owner, d.Inits, ctree.Site{Start: d.S, End: d.S})
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: body.Site, List: append(pre, body)}
}

// dtorBody is a written destructor: its body, then (however the body ends) the members' and bases' destructors.
func (c *Ctx) dtorBody(d, owner *Decl) *ctree.Stmt {
	body := c.Stmt(d.Body)
	parts := c.destroyParts(owner, ctree.Site{Start: d.E, End: d.E})
	if len(parts) == 0 {
		return body
	}
	return &ctree.Stmt{Kind: ctree.StmtTry, Site: body.Site, Body: body,
		Finally: &ctree.Stmt{Kind: ctree.StmtBlock, Site: ctree.Site{Start: d.E, End: d.E}, List: parts}}
}

func this(owner *Decl, at ctree.Site) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprThis, Site: at, Type: ctree.PointerTo(ctree.Record("", owner.TypeName, true))}
}

// callOn is a call of special member r on recv (nothing when r is no repository declaration).
func (c *Ctx) callOn(r *Ref, recv *ctree.Expr, at ctree.Site) []*ctree.Stmt {
	if r == nil || r.File == "" {
		return nil
	}
	return []*ctree.Stmt{{Kind: ctree.StmtExpr, Site: at, Row: RowImplicitMember,
		X: &ctree.Expr{Kind: ctree.ExprCall, Site: at, Row: RowImplicitMember, Type: ctree.Void(), Static: true, Recv: recv, Sym: c.FuncSym(r)}}}
}

// invalidMember is the construction or destruction of a member clang declared in error recovery (a field whose type
// is not the source's: fmtlib/fmt's module unit src/fmt.cc reads to_utf8's explicit constructor as an unnamed field
// of to_utf8's own type): opaque, TypeCheckError, never a call of what its recovered type names.
func invalidMember(at ctree.Site) *ctree.Stmt {
	return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: RowImplicitMember, Reason: model.ReasonTypeCheckError}
}

func (c *Ctx) fieldOf(owner *Decl, fd Field, at ctree.Site) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: c.Type(fd.T), X: this(owner, at),
		Sym: ctree.Sym{Kind: ctree.SymField, Name: fd.Name, Owner: owner.TypeName}}
}

// destroyParts are the members' destructors in reverse declaration order, then the bases' in reverse.
func (c *Ctx) destroyParts(owner *Decl, at ctree.Site) []*ctree.Stmt {
	var out []*ctree.Stmt
	for i := len(owner.Fields) - 1; i >= 0; i-- {
		if owner.Fields[i].Invalid {
			out = append(out, invalidMember(at))
			continue
		}
		out = append(out, c.callOn(owner.Fields[i].Dtor, Addr(c.fieldOf(owner, owner.Fields[i], at)), at)...)
	}
	for i := len(owner.Bases) - 1; i >= 0; i-- {
		out = append(out, c.callOn(owner.Bases[i].Dtor, this(owner, at), at)...)
	}
	return out
}

// constructParts are a constructor's initialisers inits (written ones) and the default construction of the bases
// and members they leave out: the base initialisers and the bases' default constructors, then each member's
// initialiser or default constructor in declaration order.
func (c *Ctx) constructParts(owner *Decl, inits []Init, at ctree.Site) []*ctree.Stmt {
	var out []*ctree.Stmt
	byField, byBase := map[string]Init{}, map[string]Init{}
	for _, in := range inits {
		switch {
		case in.Field != nil:
			byField[in.Field.Name] = in
		case in.T != nil && in.T.Record != "":
			byBase[in.T.Record] = in
		default:
			out = append(out, c.memberInit(in)) // a delegating initialiser: another constructor of the class
		}
	}
	for _, b := range owner.Bases {
		if b.T != nil {
			if in, ok := byBase[b.T.Record]; ok {
				out = append(out, c.memberInit(in))
				continue
			}
		}
		out = append(out, c.callOn(b.DCtor, this(owner, at), at)...)
	}
	for _, fd := range owner.Fields {
		if fd.Invalid {
			out = append(out, invalidMember(at)) // clang's error recovery: what constructs it is not the source's
			continue
		}
		if in, ok := byField[fd.Name]; ok {
			out = append(out, c.memberInit(in))
			continue
		}
		if fd.Init != nil { // a default member initialiser: what a constructor that leaves the member out sets it to
			out = append(out, c.memberInit(Init{S: fd.S, E: fd.E, Field: &Ref{Kind: "Field", Name: fd.Name, Owner: owner.Self.Q}, Init: fd.Init}))
			continue
		}
		out = append(out, c.callOn(fd.DCtor, Addr(c.fieldOf(owner, fd, at)), at)...)
	}
	return out
}

// memberInit is a constructor's initialiser: a member's is a write of the member of this; a base's is the base's
// constructor run on this (a construction the repository declares), else not modelled.
func (c *Ctx) memberInit(in Init) *ctree.Stmt {
	at := ctree.Site{Start: in.S, End: in.E}
	if in.Field == nil && in.Init != nil && (in.Init.C == "CXXConstructExpr" || in.Init.C == "CXXTemporaryObjectExpr") &&
		in.Init.Callee != nil && in.Init.Callee.File != "" {
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, Row: RowBaseInit, X: &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: ctree.Void(),
			Static: true, Recv: &ctree.Expr{Kind: ctree.ExprThis, Site: at}, Args: c.Values(in.Init.N),
			Sym: c.FuncSym(in.Init.Callee)}}
	}
	if in.Field == nil {
		return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: RowBaseInit, Reason: model.ReasonUnsupportedConstruct,
			Exprs: c.Exprs([]*Node{in.Init})}
	}
	target := &ctree.Expr{Kind: ctree.ExprField, Site: at, Row: RowMemberInit, X: &ctree.Expr{Kind: ctree.ExprThis, Site: at},
		Sym: ctree.Sym{Kind: ctree.SymField, Name: in.Field.Name, Owner: c.RecordName(in.Field.Owner)}}
	v := c.Value(in.Init)
	if in.Init != nil {
		target.Type = c.Type(in.Init.T)
	}
	if in.Init != nil && IsRecord(in.Init.T) && Into(v, Addr(target)) {
		// a member a constructor or an aggregate initialiser builds: built in the member's place, no temporary
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, Row: RowMemberInit, X: v}
	}
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, Row: RowMemberInit,
		X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Target: target, Y: v}}
}

// opaqueBody is a body not translated, for reason why: one opaque statement, then, for a function with a result, a
// return of an opaque value (its result is not known, for the same reason; a caller's answer names it).
func opaqueBody(f *ctree.Func, row uint16, why model.Reason) *ctree.Stmt {
	b := &ctree.Stmt{Kind: ctree.StmtBlock, Site: f.Site, List: []*ctree.Stmt{{Kind: ctree.StmtOpaque, Site: f.Site, Row: row, Reason: why, Hides: true}}}
	if f.Result != nil && !f.Result.IsVoid() {
		b.List = append(b.List, &ctree.Stmt{Kind: ctree.StmtReturn, Site: f.Site,
			X: &ctree.Expr{Kind: ctree.ExprOpaque, Site: f.Site, Row: row, Reason: why, Type: f.Result}})
	}
	return b
}
