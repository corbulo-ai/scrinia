package golang

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

func (f *fn) stmts(list []ast.Stmt) {
	for _, s := range list {
		if f.overBudget(s) {
			return
		}
		f.stmt(s, "")
	}
}

// stmt translates one statement; label is the label naming it, if any.
func (f *fn) stmt(s ast.Stmt, label string) {
	switch x := s.(type) {
	case *ast.LabeledStmt:
		f.labeled(x)
		return
	case *ast.EmptyStmt:
		f.row(rD14)
		return
	}
	f.b.Ensure()
	switch x := s.(type) {
	case *ast.BlockStmt:
		f.row(rD14)
		f.stmts(x.List)
	case *ast.ExprStmt:
		f.row(rS03)
		f.exprStmt(x.X)
	case *ast.DeclStmt:
		f.declStmt(x)
	case *ast.AssignStmt:
		f.assign(x)
	case *ast.IncDecStmt:
		f.incDec(x)
	case *ast.SendStmt:
		f.row(rS05)
		ch := f.expr(x.Chan)
		v := f.exprTo(x.Value, chanElem(f.t.info.TypeOf(x.Chan)))
		f.b.Ops().ChanSend(model.OpHead{Site: f.site(x), Prov: typedExact, Type: model.NoType, Panics: model.PanicSendOnClosed}, ch, v)
	case *ast.GoStmt:
		f.row(rS11)
		f.goDefer(x, x.Call, model.CallSpawn)
	case *ast.DeferStmt:
		f.row(rS11)
		f.goDefer(x, x.Call, model.CallDefer)
	case *ast.ReturnStmt:
		f.ret(x)
	case *ast.BranchStmt:
		f.branch(x)
	case *ast.IfStmt:
		f.ifStmt(x)
	case *ast.ForStmt:
		f.forStmt(x, label)
	case *ast.RangeStmt:
		f.rangeStmt(x, label)
	case *ast.SwitchStmt:
		f.switchStmt(x, label)
	case *ast.TypeSwitchStmt:
		f.typeSwitch(x, label)
	case *ast.SelectStmt:
		f.selectStmt(x, label)
	case *ast.BadStmt:
		f.row(rD14)
		f.b.OpaqueStmt(translate.OpaqueSpec{Row: rowByNo(rD14), Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery,
			Open: model.LayerControl | model.LayerValue | model.LayerCall, Site: f.site(x), Sym: model.NoSym}, syntaxOpen)
	default:
		f.fail("statement %T has no translation", s)
	}
}

// exprStmt translates an expression evaluated for its effects: a call (a panic ends the block).
func (f *fn) exprStmt(e ast.Expr) {
	if c, ok := unparen(e).(*ast.CallExpr); ok {
		f.call(c, model.CallPlain)
		return
	}
	f.expr(e)
}

func chanElem(t types.Type) types.Type {
	if c, ok := under(t).(*types.Chan); ok {
		return c.Elem()
	}
	return nil
}

// declStmt translates a local var declaration (types and constants declare nothing in a body).
func (f *fn) declStmt(d *ast.DeclStmt) {
	g, ok := d.Decl.(*ast.GenDecl)
	if !ok {
		return
	}
	if g.Tok != token.VAR {
		f.row(rD14)
		return
	}
	f.row(rS02)
	for _, sp := range g.Specs {
		vs := sp.(*ast.ValueSpec)
		var vals []model.ValIx
		var vtypes []types.Type
		for _, n := range vs.Names {
			obj := f.t.info.Defs[n]
			if obj == nil {
				// redeclared in its block (a type error): the initialiser still runs, nothing is defined
				vtypes = append(vtypes, nil)
				continue
			}
			vtypes = append(vtypes, obj.Type())
			if vs.Type != nil {
				f.declTypes[obj] = vs.Type
			}
		}
		switch {
		case len(vs.Values) == len(vs.Names):
			for i, e := range vs.Values {
				vals = append(vals, f.exprTo(e, vtypes[i]))
			}
		case len(vs.Values) == 1:
			vals = f.tuple(vs.Values[0], len(vs.Names))
		}
		for i, n := range vs.Names {
			obj := f.t.info.Defs[n]
			if n.Name == "_" && vals != nil {
				f.b.Ops().AddDiscard(vals[i]) // var _ = f(): its value is discarded by name
				continue
			}
			if obj == nil || n.Name == "_" {
				continue
			}
			var v model.ValIx
			if vals == nil {
				v = f.b.Ops().Zero(f.headT(n, f.typ(obj.Type()), f.provOf(obj.Type())))
			} else {
				v = vals[i]
			}
			l := f.declare(obj, model.LocalVar, n)
			f.inheritTag(l, v)
			sem, p := f.semantics(obj.Type())
			f.b.Ops().Define(model.OpHead{Site: f.site(n), Prov: p, Type: model.NoType}, sem, l, v)
		}
	}
}

// ret translates a return: values are converted to the result types; with named results they are assigned to
// the result variables first, which the return then delivers. In a callable with a defer statement the deferred
// calls run after the results are set and before they are delivered (cleanup).
func (f *fn) ret(r *ast.ReturnStmt) {
	f.row(rS12)
	var vals []model.ValIx
	switch {
	case len(r.Results) == 0:
	case len(r.Results) == 1 && len(f.rtypes) > 1:
		var ts []types.Type
		vals, ts = f.multi(r.Results[0], len(f.rtypes))
		for i := range vals {
			vals[i] = f.convertTo(r.Results[0], vals[i], ts[i], f.rtypes[i])
		}
	default:
		for i, e := range r.Results {
			var t types.Type
			if i < len(f.rtypes) {
				t = f.rtypes[i]
			}
			vals = append(vals, f.exprTo(e, t))
		}
	}
	if len(f.results) > 0 {
		for i, v := range vals {
			sem, p := f.semantics(f.rtypes[i])
			f.b.Ops().Assign(model.OpHead{Site: f.site(r), Prov: p, Type: model.NoType}, sem, f.results[i], v)
		}
		f.cleanup(r)
		vals = nil
		for i, l := range f.results {
			vals = append(vals, f.b.Ops().Use(f.headT(r, f.typ(f.rtypes[i]), f.provOf(f.rtypes[i])), l))
		}
	} else {
		f.cleanup(r)
	}
	f.b.Ops().Return(f.site(r), typedExact, vals...)
}

// tuple evaluates an expression yielding n values and extracts them in order.
func (f *fn) tuple(e ast.Expr, n int) []model.ValIx {
	vals, _ := f.multi(e, n)
	return vals
}

func (f *fn) branch(b *ast.BranchStmt) {
	f.row(rS13)
	label := ""
	if b.Label != nil {
		label = b.Label.Name
	}
	var to model.BlockIx
	var kind model.EdgeKind
	var err error
	switch b.Tok {
	case token.BREAK:
		to, err = f.b.BreakTarget(label)
		kind = model.EdgeCBreak
	case token.CONTINUE:
		to, err = f.b.ContinueTarget(label)
		kind = model.EdgeCContinue
	case token.GOTO:
		to, kind = f.b.LabelBlock(label), model.EdgeCGoto
	case token.FALLTHROUGH:
		to, kind = f.fall, model.EdgeCFallthrough
		if to == model.NoBlock {
			f.fail("fallthrough outside a switch clause")
			return
		}
	}
	if err != nil {
		f.fail("%v", err)
		return
	}
	f.b.Ops().Jump(f.site(b), typedExact, kind, to)
}

// labeled opens the label's block (reserved at its first mention), then the labeled statement.
func (f *fn) labeled(l *ast.LabeledStmt) {
	f.row(rS04)
	lb := f.b.LabelBlock(l.Label.Name)
	if f.b.Live() {
		f.b.Ops().Jump(f.site(l), typedExact, model.EdgeCNext, lb)
	}
	f.b.Start(lb)
	f.stmt(l.Stmt, l.Label.Name)
	f.b.Ops().AddRegion(model.RegionLabeled, lb, model.NoBlock, f.b.String(l.Label.Name), 0, f.site(l))
}
