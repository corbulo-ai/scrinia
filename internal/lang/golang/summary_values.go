package golang

import (
	"go/ast"
	"go/token"
	"go/types"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// srcs are the sources reaching a value, each with whether it reaches unchanged.
type srcs map[int32]bool

// add adds o's sources (unchanged only when copyOK and unchanged in o); it reports whether s changed.
func (s srcs) add(o srcs, copyOK bool) bool {
	changed := false
	for in, c := range o {
		c = c && copyOK
		old, ok := s[in]
		switch {
		case !ok:
			s[in], changed = c, true
		case old && !c:
			s[in], changed = false, true
		}
	}
	return changed
}

func derived(o srcs) srcs {
	out := srcs{}
	out.add(o, false)
	return out
}

// bind adds s to variable o's sources.
func (w *walk) bind(o types.Object, s srcs, copyOK bool) {
	if o == nil {
		return
	}
	v := w.vars[o]
	if v == nil {
		v = srcs{}
		w.vars[o] = v
	}
	if v.add(s, copyOK) {
		w.changed = true
	}
}

func (w *walk) assign(x *ast.AssignStmt) {
	cp := x.Tok == token.ASSIGN || x.Tok == token.DEFINE
	if len(x.Lhs) > 1 && len(x.Rhs) == 1 {
		for i, l := range x.Lhs {
			w.store(l, w.tuple(x.Rhs[0], i), cp)
		}
		return
	}
	for i, l := range x.Lhs {
		if i >= len(x.Rhs) {
			break
		}
		s := w.eval(x.Rhs[i])
		if !cp {
			s = derived(s).union(w.eval(l))
		}
		w.store(l, s, cp)
	}
}

func (s srcs) union(o srcs) srcs {
	out := srcs{}
	out.add(s, true)
	out.add(o, true)
	return out
}

// tuple is the sources of result i of a multi-valued expression (a call, a comma-ok form).
func (w *walk) tuple(e ast.Expr, i int) srcs {
	e = ast.Unparen(e)
	if c, ok := e.(*ast.CallExpr); ok && !w.isConversion(c) && w.builtin(c) == "" {
		w.eval(c)
		return w.callRes[c][i]
	}
	if i == 0 {
		return w.eval(e)
	}
	return srcs{} // the ok of a comma-ok form
}

// store writes s into the location l: a variable gains it; a location below a variable (a field, an element, what a
// pointer points at) is a write below every input that variable carries, and the variable's object carries s.
func (w *walk) store(l ast.Expr, s srcs, cp bool) {
	l = ast.Unparen(l)
	if id, ok := l.(*ast.Ident); ok {
		if id.Name == "_" {
			return
		}
		o := w.info.Defs[id]
		if o == nil {
			o = w.info.Uses[id]
		}
		if v, isVar := o.(*types.Var); isVar && !w.global(v) {
			w.bind(v, s, cp)
		}
		return
	}
	root := w.rootOf(l)
	if root == nil {
		return
	}
	w.bind(root, s, false) // the object below the variable now holds s
	if w.emit {
		for _, in := range w.below(l) {
			if len(inputsOf(s)) == 0 {
				w.sum.writes[[2]int32{in, model.InputNone}] = true
			}
			for from := range inputsOf(s) {
				w.sum.writes[[2]int32{in, from}] = true
			}
		}
	}
}

// below are the inputs a store into location l, below a variable, writes below: those the variable carries.
func (w *walk) below(l ast.Expr) []int32 {
	root := w.rootOf(l)
	if root == nil {
		return nil
	}
	var out []int32
	for in := range w.vars[root] {
		if in < cbBase {
			out = append(out, in)
		}
	}
	return out
}

// inputsOf are the inputs among s (a callback's result is no input).
func inputsOf(s srcs) srcs {
	out := srcs{}
	for in, c := range s {
		if in < cbBase {
			out[in] = c
		}
	}
	return out
}

// global reports whether v is a package-level variable (a library global: never the repository's value).
func (w *walk) global(v *types.Var) bool { return v.Parent() != nil && v.Parent() == v.Pkg().Scope() }

// rootOf is the local variable a location expression is below; nil for a global or an unknown root.
func (w *walk) rootOf(e ast.Expr) types.Object {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			o := w.info.Uses[x]
			if o == nil {
				o = w.info.Defs[x]
			}
			if v, ok := o.(*types.Var); ok && !w.global(v) {
				return v
			}
			return nil
		case *ast.SelectorExpr:
			if sel := w.info.Selections[x]; sel == nil {
				return nil // a qualified identifier: another package's variable
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.TypeAssertExpr:
			e = x.X
		case *ast.CallExpr:
			return nil
		default:
			return nil
		}
	}
}

func (w *walk) typeSwitch(x *ast.TypeSwitchStmt) {
	var s srcs
	switch a := x.Assign.(type) {
	case *ast.AssignStmt:
		if ta, ok := a.Rhs[0].(*ast.TypeAssertExpr); ok {
			s = w.eval(ta.X)
		}
	case *ast.ExprStmt:
		return
	}
	for _, c := range x.Body.List {
		if o := w.info.Implicits[c]; o != nil {
			w.bind(o, s, true)
		}
	}
}

// eval is the sources of expression e.
func (w *walk) eval(e ast.Expr) srcs {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		o := w.info.Uses[x]
		if o == nil {
			o = w.info.Defs[x]
		}
		if v, ok := o.(*types.Var); ok && !w.global(v) {
			return w.vars[v]
		}
		return srcs{}
	case *ast.BasicLit:
		return srcs{}
	case *ast.SelectorExpr:
		if sel := w.info.Selections[x]; sel != nil {
			return derived(w.eval(x.X))
		}
		return srcs{} // a qualified identifier: another package's object
	case *ast.IndexExpr:
		if tv, ok := w.info.Types[x.X]; ok && tv.IsValue() {
			if _, isSig := tv.Type.Underlying().(*types.Signature); !isSig {
				return derived(w.eval(x.X))
			}
		}
		return srcs{}
	case *ast.IndexListExpr:
		return srcs{}
	case *ast.SliceExpr:
		return derived(w.eval(x.X))
	case *ast.StarExpr:
		return derived(w.eval(x.X))
	case *ast.UnaryExpr:
		return derived(w.eval(x.X))
	case *ast.BinaryExpr:
		return derived(w.eval(x.X).union(w.eval(x.Y)))
	case *ast.TypeAssertExpr:
		return w.eval(x.X)
	case *ast.CompositeLit:
		out := srcs{}
		for _, el := range x.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				out.add(w.eval(kv.Key), false)
				el = kv.Value
			}
			out.add(w.eval(el), false)
		}
		return out
	case *ast.FuncLit:
		return w.captured(x)
	case *ast.CallExpr:
		return w.evalCall(x)
	case *ast.KeyValueExpr:
		return w.eval(x.Value)
	}
	return srcs{}
}

// captured are the sources of the variables a function literal refers to from outside it (a closure carries them).
func (w *walk) captured(fl *ast.FuncLit) srcs {
	out := srcs{}
	ast.Inspect(fl.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if v, isVar := w.info.Uses[id].(*types.Var); isVar && !w.global(v) && (v.Pos() < fl.Pos() || v.Pos() >= fl.End()) {
				out.add(w.vars[v], false)
			}
		}
		return true
	})
	return out
}

// evalCall is the sources of a call's first result (a conversion's operand, a builtin's operands).
func (w *walk) evalCall(c *ast.CallExpr) srcs {
	if w.isConversion(c) {
		if len(c.Args) == 1 {
			return derived(w.eval(c.Args[0]))
		}
		return srcs{}
	}
	switch b := w.builtin(c); b {
	case "":
	case "append", "min", "max", "complex", "real", "imag", "len", "cap":
		out := srcs{}
		for _, a := range c.Args {
			out.add(w.eval(a), false)
		}
		return out
	default:
		return srcs{}
	}
	return w.callRes[c][0]
}

func (w *walk) isConversion(c *ast.CallExpr) bool {
	tv, ok := w.info.Types[c.Fun]
	return ok && tv.IsType()
}

// builtin is the name of the builtin c calls; "" for any other call.
func (w *walk) builtin(c *ast.CallExpr) string {
	if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok {
		if b, ok := w.info.Uses[id].(*types.Builtin); ok {
			return b.Name()
		}
	}
	return ""
}

// implicitPanic records the panics evaluating n may raise: a dereference, an index of a slice, an array through a
// pointer or a string, a slice expression, a single-valued type assertion, an integer division or remainder, a field
// read through a pointer.
func (w *walk) implicitPanic(n ast.Node) {
	if !w.emit {
		return
	}
	switch x := n.(type) {
	case *ast.StarExpr:
		if tv, ok := w.info.Types[x]; ok && tv.IsValue() {
			w.sum.panics = true
		}
	case *ast.IndexExpr:
		if tv, ok := w.info.Types[x.X]; ok && tv.IsValue() {
			if _, isMap := tv.Type.Underlying().(*types.Map); !isMap {
				if _, isSig := tv.Type.Underlying().(*types.Signature); !isSig {
					w.sum.panics = true
				}
			}
		}
	case *ast.SliceExpr:
		w.sum.panics = true
	case *ast.TypeAssertExpr:
		w.sum.panics = true // a comma-ok form cannot panic; counted the same: may
	case *ast.BinaryExpr:
		if x.Op == token.QUO || x.Op == token.REM {
			if tv, ok := w.info.Types[x.Y]; ok && tv.Value == nil {
				if b, isBasic := tv.Type.Underlying().(*types.Basic); isBasic && b.Info()&types.IsInteger != 0 {
					w.sum.panics = true
				}
			}
		}
	case *ast.SelectorExpr:
		if sel := w.info.Selections[x]; sel != nil && sel.Kind() == types.FieldVal && sel.Indirect() {
			w.sum.panics = true
		}
	}
}

// sorted are s's sources in order.
func (s srcs) sorted() []int32 {
	out := make([]int32, 0, len(s))
	for in := range s {
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// wholeRole is the role an input takes to an effect's operand it reaches (whole: unchanged). A role naming the whole
// operand — the request's URL, the request object, its method — holds only for an input that is that operand
// unchanged: an input that is one part of it ("/v1/kv/" + key) is not the URL, and the network run would read the
// part as the whole URL. Such an input keeps the effect (its label, about the input) with no role. Other roles (a
// query, a path, a command) hold for any part.
func wholeRole(r model.EffectRole, whole bool) model.EffectRole {
	if whole {
		return r
	}
	if r == model.EffectURL || r == model.EffectRequest || r == model.EffectMethod {
		return model.EffectRoleInvalid
	}
	return r
}
