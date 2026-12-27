package golang

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ret records a return: of the body itself (its results' flows), or of a function literal (what invoking it gives).
func (w *walk) ret(x *ast.ReturnStmt) {
	lit := w.enclosingLit(x)
	vals := make([]srcs, 0, len(x.Results))
	if len(x.Results) == 0 && lit == nil {
		for _, o := range w.results {
			vals = append(vals, w.vars[o])
		}
	}
	if len(x.Results) == 1 {
		if c, ok := ast.Unparen(x.Results[0]).(*ast.CallExpr); ok && w.resultCount() > 1 && !w.isConversion(c) && w.builtin(c) == "" {
			w.eval(c)
			for i := 0; i < w.resultCount(); i++ {
				vals = append(vals, w.callRes[c][i])
			}
		}
	}
	if len(vals) == 0 {
		for _, r := range x.Results {
			vals = append(vals, w.eval(r))
		}
	}
	if lit != nil {
		rs := w.litRet[lit]
		if rs == nil {
			rs = map[int]srcs{}
			w.litRet[lit] = rs
		}
		for i, v := range vals {
			if rs[i] == nil {
				rs[i] = srcs{}
			}
			if rs[i].add(v, true) {
				w.changed = true
			}
		}
		return
	}
	if !w.emit {
		return
	}
	for slot, v := range vals {
		for in, cp := range v {
			if in >= cbBase {
				cb, res := (in-cbBase)/64, (in-cbBase)%64
				w.sum.cbRes[[3]int32{cb, res, int32(slot)}] = true
				continue
			}
			how := model.HowDerived
			if cp {
				how = model.HowCopy
			}
			k := [2]int32{in, int32(slot)}
			if old, ok := w.sum.flows[k]; !ok || old == model.HowCopy && how == model.HowDerived {
				w.sum.flows[k] = how
			}
		}
	}
}

func (w *walk) resultCount() int {
	if f, ok := w.info.Defs[w.fd.Name].(*types.Func); ok {
		return f.Type().(*types.Signature).Results().Len()
	}
	return 0
}

// enclosingLit is the innermost function literal holding n; nil when n is the body's own.
func (w *walk) enclosingLit(n ast.Node) *ast.FuncLit {
	var found *ast.FuncLit
	for _, fl := range w.lits { // in source order: a literal inside another comes after it
		if fl.Pos() <= n.Pos() && n.End() <= fl.End() {
			found = fl
		}
	}
	return found
}

// backward marks out the values reaching a return of the body or a write below an input or an out variable, and the
// arguments a followed callee's flows carry into an out result.
func (w *walk) backward() {
	mark := func(e ast.Expr) {}
	mark = func(e ast.Expr) {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			if v, ok := w.info.Uses[x].(*types.Var); ok && !w.global(v) && !w.outVars[v] {
				w.outVars[v], w.changed = true, true
			}
		case *ast.SelectorExpr:
			if w.info.Selections[x] != nil {
				mark(x.X)
			}
		case *ast.IndexExpr:
			mark(x.X)
		case *ast.SliceExpr:
			mark(x.X)
		case *ast.StarExpr:
			mark(x.X)
		case *ast.UnaryExpr:
			mark(x.X)
		case *ast.BinaryExpr:
			mark(x.X)
			mark(x.Y)
		case *ast.TypeAssertExpr:
			mark(x.X)
		case *ast.CompositeLit:
			for _, el := range x.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					el = kv.Value
				}
				mark(el)
			}
		case *ast.CallExpr:
			if w.isConversion(x) || w.builtin(x) != "" {
				for _, a := range x.Args {
					mark(a)
				}
				return
			}
			if !w.outCalls[x] {
				w.outCalls[x], w.changed = true, true
			}
		}
	}
	ast.Inspect(w.fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ReturnStmt:
			if w.enclosingLit(x) == nil {
				for _, r := range x.Results {
					mark(r)
				}
			}
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				var rhs ast.Expr
				switch {
				case i < len(x.Rhs) && len(x.Lhs) == len(x.Rhs):
					rhs = x.Rhs[i]
				case len(x.Rhs) == 1:
					rhs = x.Rhs[0]
				default:
					continue
				}
				if id, ok := ast.Unparen(l).(*ast.Ident); ok {
					o := w.info.Defs[id]
					if o == nil {
						o = w.info.Uses[id]
					}
					if o != nil && w.outVars[o] {
						mark(rhs)
					}
					continue
				}
				if r := w.rootOf(l); r != nil && (w.outVars[r] || len(inputsOf(w.vars[r])) > 0) {
					mark(rhs)
				}
			}
		}
		return true
	})
	for _, o := range w.results {
		if o != nil && !w.outVars[o] {
			w.outVars[o], w.changed = true, true
		}
	}
	// a followed callee's result that is out makes out the arguments its flows carry to that result
	for c, s := range w.callees {
		if !w.outCalls[c] {
			continue
		}
		ci := w.shapes[c]
		for _, f := range s.Flows {
			for _, a := range actuals(f.From, ci.recv, ci.args, ci.sig, c.Ellipsis.IsValid()) {
				mark(a)
			}
		}
	}
}

// neverReturns reports whether the body never returns normally: no return statement of its own, and its last
// statement terminates (a panic, a callee that never returns, an endless loop with no break, an empty select).
func (w *walk) neverReturns() bool {
	returns := false
	ast.Inspect(w.fd.Body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			returns = true
		}
		return !returns
	})
	return !returns && w.terminates(w.fd.Body)
}

func (w *walk) terminates(s ast.Stmt) bool {
	switch x := s.(type) {
	case *ast.BlockStmt:
		return len(x.List) > 0 && w.terminates(x.List[len(x.List)-1])
	case *ast.ExprStmt:
		c, ok := ast.Unparen(x.X).(*ast.CallExpr)
		if !ok {
			return false
		}
		if w.builtin(c) == "panic" {
			return true
		}
		if s := w.callees[c]; s != nil && s.NoReturn {
			return true
		}
		if ruled, es := w.ruleOf(c); ruled {
			for _, e := range es {
				if e.NoReturn {
					return true
				}
			}
		}
		return false
	case *ast.IfStmt:
		return x.Else != nil && w.terminates(x.Body) && w.terminates(x.Else)
	case *ast.ForStmt:
		if x.Cond != nil {
			return false
		}
		brk := false
		ast.Inspect(x.Body, func(n ast.Node) bool {
			switch b := n.(type) {
			case *ast.FuncLit, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
				return n == x.Body
			case *ast.BranchStmt:
				brk = brk || b.Tok == token.BREAK || b.Tok == token.GOTO
			}
			return true
		})
		return !brk
	case *ast.SelectStmt:
		return len(x.Body.List) == 0
	case *ast.LabeledStmt:
		return w.terminates(x.Stmt)
	}
	return false
}
