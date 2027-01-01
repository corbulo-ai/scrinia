package c

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// runTimeBranch is an if consteval (C++23, n.Consteval) as a run of the program executes it: its branch b taken
// outside constant evaluation, the other being compile-time only (none: an empty statement). It has no condition to
// branch on: clang writes none (ClickHouse's StringViewHash.h branched on the no-index sentinel).
func runTimeBranch(c *cfamily.Ctx, n, b *cfamily.Node) *ctree.Stmt {
	if b == nil {
		return &ctree.Stmt{Kind: ctree.StmtNull, Site: cfamily.Site(n)}
	}
	return c.Stmt(b)
}

// WithPrelude puts a statement's initialiser and condition variable (C++17 if (init; cond), if (T x = e)) before it,
// in a block that scopes them: they run once, before the statement.
func WithPrelude(c *cfamily.Ctx, n *cfamily.Node, s *ctree.Stmt) *ctree.Stmt {
	if n.Init == nil && n.CondVar == nil {
		return s
	}
	b := &ctree.Stmt{Kind: ctree.StmtBlock, Site: cfamily.Site(n)}
	for _, p := range []*cfamily.Node{n.Init, n.CondVar} {
		if p != nil {
			b.List = append(b.List, c.Stmt(p))
		}
	}
	b.List = append(b.List, s)
	return b
}

// loop is a while or a for (init, inc). One whose condition declares a variable (C++ while (T x = e)) declares it
// anew on every pass, before the test ([stmt.while]: the loop is the block { T x = e; if (x) body else leave } run
// again and again): the kit's loop has no test of its own then, and each pass is that block.
func loop(c *cfamily.Ctx, n *cfamily.Node, kind ctree.StmtKind) *ctree.Stmt {
	s := &ctree.Stmt{Kind: kind, Site: cfamily.Site(n), Init: c.Stmt(n.Init), Post: c.Expr(n.Inc)}
	if n.CondVar == nil {
		s.X, s.Body = c.Expr(n.Cond), c.Stmt(n.Body)
		return s
	}
	at := cfamily.Site(n.CondVar)
	s.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: cfamily.Site(n), List: []*ctree.Stmt{c.Stmt(n.CondVar),
		{Kind: ctree.StmtIf, Site: at, X: c.Expr(n.Cond), Then: c.Stmt(n.Body), Else: &ctree.Stmt{Kind: ctree.StmtBreak, Site: at}}}}
	return s
}

// switchStmt is a switch over its condition; its case labels stand anywhere in its body (clang's CaseStmt and
// DefaultStmt, nested as written).
func switchStmt(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	return WithPrelude(c, n, &ctree.Stmt{Kind: ctree.StmtSwitch, Site: cfamily.Site(n), X: c.Expr(n.Cond), Body: c.Stmt(n.Body)})
}

// caseStmt is a case label with its value. A GNU case range (case 1 ... 5) is a label whose test is not modelled:
// its value is an opaque value of both bounds, so the arm stays reachable and nothing about the range is claimed.
func caseStmt(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	v := c.Expr(n.Value)
	if n.RHS != nil {
		v = &ctree.Expr{Kind: ctree.ExprOpaque, Site: cfamily.Site(n), Row: c.RowNo(n.C), Reason: model.ReasonUnsupportedConstruct,
			Type: v.Type, Args: []*ctree.Expr{v, c.Expr(n.RHS)}}
	}
	return &ctree.Stmt{Kind: ctree.StmtCase, Site: cfamily.Site(n), X: v, Body: c.Stmt(n.Body)}
}

// DeclStmt declares its variables in order; a static local (storage that outlives the call) is not modelled.
func DeclStmt(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	s := &ctree.Stmt{Kind: ctree.StmtBlock, Site: cfamily.Site(n), Group: true}
	for _, v := range n.Vars {
		at := ctree.Site{Start: v.S, End: v.E}
		if v.Static { // a static local: a global of the program (declared with the file), initialised on the first pass
			s.List = append(s.List, c.StaticInit(v))
			continue
		}
		if typeDecls[v.Kind] { // a type the function declares: nothing runs
			s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtNull, Site: at})
			continue
		}
		if v.Kind != "Var" {
			s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: c.RowNo("DeclStmt"), Reason: model.ReasonUnsupportedConstruct,
				Exprs: c.Exprs([]*cfamily.Node{v.Init})})
			continue
		}
		lc := &ctree.Local{Name: v.Name, ID: ctree.LocalID(v.Local), Type: c.Type(v.T), Init: c.Value(v.Init), Site: at}
		if cfamily.IsRecord(v.T) {
			self := &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: lc.Type, Local: lc.ID}
			switch {
			case lc.Init == nil:
				lc.Init = c.Fresh(v.T, at) // a record held by value: its storage, its fields unset
			case cfamily.Into(lc.Init, cfamily.Addr(self)):
				// an initialiser run in the variable's own storage, through its address ([dcl.init]/17.6.1: no
				// temporary): an aggregate's members over the fresh storage; a constructor, which gives the object
				// every value it holds, on storage holding none before it
				lc.Construct, lc.Init = lc.Init, nil
				if lc.Construct.Kind != ctree.ExprConstruct {
					lc.Init = c.Fresh(v.T, at)
				}
			}
		}
		if sized := sizedArray(c, v, at); sized != nil {
			lc.Init, lc.Type = sized, sized.Type
		} else if buffer(v.T) {
			lc.Init = storage(lc, at)
			lc.Type = ctree.PointerTo(lc.Type.Elem)
		}
		s.List = append(s.List, &ctree.Stmt{Kind: ctree.StmtLocal, Site: at, Local: lc})
	}
	return s
}

// sizedArray is the value of the variable v where the length of its array is computed as the declaration runs (int a[n]; C11 6.7.6.2): a
// reference to storage made in that length, as of a buffer (storage). A length that is not greater than zero is undefined, as an index out
// of range is. nil: v is no such array.
func sizedArray(c *cfamily.Ctx, v cfamily.Var, at ctree.Site) *ctree.Expr {
	if len(v.Lengths) == 0 {
		return nil
	}
	of := func(t *ctree.TypeRef, n *cfamily.Node, at ctree.Site) *ctree.Expr {
		e := &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: t, Heap: true}
		if n != nil {
			e.Length, e.Panics = c.Value(n), c.MayFail(model.PanicMakeSize)
		}
		return e
	}
	elem := c.Type(v.T).Elem
	out := of(ctree.PointerTo(elem), v.Lengths[0], at)
	in := out
	for _, n := range v.Lengths[1:] { // an array of arrays: one inner array, at its length, stands for all
		if n != nil {
			at = cfamily.Site(n)
		}
		in.Args = []*ctree.Expr{of(elem, n, at)}
		in, elem = in.Args[0], elem.Elem
	}
	return out
}

// buffer reports the type of an array of bytes: a text, or what is read and sent.
func buffer(t *cfamily.Type) bool {
	if t == nil || t.Elem == nil || t.Class != "ConstantArray" && t.Class != "VariableArray" {
		return false
	}
	return t.Elem.Builtin == "char" || t.Elem.Builtin == "unsigned char" || t.Elem.Builtin == "signed char"
}

// storage is the value of the variable lc, a buffer: a reference to storage made where it is declared, with what its initialiser puts there. An
// array is never passed or assigned as a whole (C11 6.3.2.1): used as a value it is the address of its first element, and what is written
// through that, here or in a function given it, is written into the variable.
func storage(lc *ctree.Local, at ctree.Site) *ctree.Expr {
	switch x := lc.Init; {
	case x == nil:
		return &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: lc.Type, Heap: true}
	case x.Kind == ctree.ExprCollection:
		x.Heap = true
		return x
	case x.Kind == ctree.ExprLit: // a string's characters are the elements
		return &ctree.Expr{Kind: ctree.ExprCollection, Site: x.Site, Type: lc.Type, Heap: true, Args: []*ctree.Expr{x}}
	default:
		return x
	}
}

// typeDecls are the declarations a declaration statement may hold that declare a type or a name, not storage.
var typeDecls = map[string]bool{"Typedef": true, "TypeAlias": true, "Record": true, "CXXRecord": true, "Enum": true,
	"StaticAssert": true, "Using": true, "UsingDirective": true, "UsingShadow": true, "NamespaceAlias": true}
