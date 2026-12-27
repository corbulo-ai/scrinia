package cfamily

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// global is a variable of static storage the program owns (file scope, a static member, a static local), and the
// write of its initialiser at file scope (nil: none, or a static local's, written where it is declared:
// StaticInit). A variable with internal linkage is not exported.
func (c *Ctx) global(d *Decl) (*ctree.Global, *ctree.Stmt) {
	at := ctree.Site{Start: d.S, End: d.E}
	g := &ctree.Global{Name: c.GlobalName(d.Self), Type: c.declared(d.T, d.Invalid), Exported: !d.Self.Internal, Outside: !d.Self.Internal, Site: at}
	if !d.StaticLocal { // a static local is its function's: no other code names it
		g.Visibility = c.visibility(d)
	}
	g.ReadOnly = d.T != nil && d.T.Const
	if d.Init == nil || d.StaticLocal || d.Invalid || d.BadRef || d.ArmsDiffer {
		// no initialiser, or one that is not the source's or that the file's arms give differently: none is written

		return g, nil
	}
	w := c.globalWrite(d.Self, d.T, d.Init, at)
	if y := w.X.Y; y != nil && y.Kind == ctree.ExprLit {
		g.Value = y // initialised with a literal: the value its declaration states
	}
	return g, w
}

// visibility is a function's or variable's visibility: a class member's access (protected is Internal: the class and
// those derived from it); outside every class its linkage (internal, static or in an anonymous namespace: Private to
// its translation unit; external: Public).
func (c *Ctx) visibility(d *Decl) model.Visibility {
	if d.Access != AccessNone {
		v, ok := d.Access.visibility()
		if !ok {
			c.Fail("%s: access %q is none the emitter writes", d.Self.Q, d.Access)
		}
		return v
	}
	if d.Self.Internal {
		return model.VisibilityPrivate
	}
	return model.VisibilityPublic
}

// fieldVisibility is a field's access (a C struct's is public, as clang reads it); none where the emitter wrote none.
func (c *Ctx) fieldVisibility(owner string, f Field) model.Visibility {
	v, ok := f.Access.visibility()
	if !ok && f.Access != AccessNone {
		c.Fail("%s.%s: access %q is none the emitter writes", owner, f.Name, f.Access)
	}
	return v
}

// GlobalName is the name of the variable of static storage r names: its qualified name, and for one with internal
// linkage that several translation units declare (internalVars) its translation unit's too: two files'
// static int n are two variables, one per translation unit, never one.
func (c *Ctx) GlobalName(r *Ref) string {
	if r.Internal && c.statics[r.Q] {
		return DefinedIn(r.Q, c.unit)
	}
	return r.Q
}

// globalWrite is the write of value n to the global r names.
func (c *Ctx) globalWrite(r *Ref, t *Type, n *Node, at ctree.Site) *ctree.Stmt {
	target := &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: c.Type(t), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: c.GlobalName(r)}}
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, Row: RowStaticInit,
		X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Row: RowStaticInit, Type: c.Type(t), Target: target, Y: c.Value(n)}}
}

// StaticInit is a static local's initialiser where it is declared: it runs on the first pass only, which the
// function's own facts do not decide, so it is a write under a condition not known (the earlier value survives the
// other passes).
func (c *Ctx) StaticInit(v Var) *ctree.Stmt {
	at := ctree.Site{Start: v.S, End: v.E}
	if v.Init == nil || v.Ref == nil {
		return &ctree.Stmt{Kind: ctree.StmtNull, Site: at}
	}
	first := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: RowStaticInit, Reason: model.ReasonDynamicCode,
		Type: ctree.Basic(model.BasicBool, 0)}
	return &ctree.Stmt{Kind: ctree.StmtIf, Site: at, Row: RowStaticInit, X: first, Then: c.globalWrite(v.Ref, v.T, v.Init, at)}
}

// initializer is a file's initialiser: the writes of its variables' initial values, run once before main.
func initializer(path string, list []*ctree.Stmt) *ctree.Func {
	return &ctree.Func{Name: "init:" + path, Kind: model.CallablePackageInit, Role: model.RoleInit, Result: ctree.Void(),
		Site: ctree.Site{}, Body: &ctree.Stmt{Kind: ctree.StmtBlock, List: list}}
}
