package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// call handles one call of the body: a builtin's writes and panics, an invoked function literal, a static callee
// (followed, stopped at its rule, or named), an interface method or a function value (a callback of the input it
// comes from, or open).
func (w *walk) call(c *ast.CallExpr) error {
	if w.isConversion(c) {
		return nil
	}
	switch w.builtin(c) {
	case "":
	case "panic":
		if w.emit {
			w.sum.panics = true
		}
		return nil
	case "copy":
		if len(c.Args) == 2 {
			w.store(&ast.StarExpr{X: c.Args[0]}, derived(w.eval(c.Args[1])), false)
		}
		return nil
	case "delete", "clear":
		if len(c.Args) > 0 {
			w.store(&ast.StarExpr{X: c.Args[0]}, srcs{}, false)
		}
		return nil
	case "print", "println": // the catalogue's builtin rules: written to standard error
		callee := lang.CalleeName{Pkg: "builtin", Name: w.builtin(c)}
		if es := w.sm.rules.RulesOf(callee, ""); len(es) > 0 {
			w.stop(callee)
			w.applyRule(c, calleeText(callee), callee.Name, nil, es, nil, c.Args)
		}
		return nil
	default:
		return nil
	}
	fun := ast.Unparen(c.Fun)
	if fl, ok := fun.(*ast.FuncLit); ok { // invoked where it is written: its parameters are the arguments
		w.invokeLit(fl, func(p int) srcs {
			if p < len(c.Args) {
				return w.eval(c.Args[p])
			}
			return srcs{}
		}, c, nil)
		return nil
	}
	obj, recv, args := w.callee(c)
	if obj != nil {
		return w.static(c, obj, recv, args)
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if s := w.info.Selections[sel]; s != nil && s.Kind() == types.MethodVal {
			if m, isFn := s.Obj().(*types.Func); isFn {
				w.dispatch(c, sel.X, ifaceMethod(m))
				return nil
			}
		}
		if id, isID := sel.X.(*ast.Ident); isID && id.Name == "C" && w.info.Uses[id] == nil {
			if w.followed(c, nil, c.Args) {
				w.openedAt(model.ReasonForeignCode, "C."+sel.Sel.Name, c)
			}
			return nil
		}
		if id, isID := sel.X.(*ast.Ident); isID {
			if pn, isPkg := w.info.Uses[id].(*types.PkgName); isPkg && w.info.Uses[sel.Sel] == nil {
				// a package the type check could not import: its code is not there
				callee := lang.CalleeName{Pkg: pn.Imported().Path(), Name: sel.Sel.Name}
				w.name(callee)
				if w.followed(c, nil, c.Args) {
					why, about := model.ReasonMissingDependency, "its package is not held"
					if hm, r, a, err := w.sm.resolveHeld(w.lp.mod, pn.Imported().Path()); err == nil && hm == nil {
						why, about = r, a
						if w.emit {
							w.sm.callIntoNotHeld(w.lp.mod, pn.Imported().Path(), w.where(c))
						}
					}
					w.opened(why, calleeText(callee)+": "+about)
				}
				return nil
			}
		}
	}
	if tv, ok := w.info.Types[fun]; !ok || tv.Type == nil || tv.Type == types.Typ[types.Invalid] {
		if w.followed(c, nil, c.Args) {
			w.openedAt(model.ReasonMissingType, "an untyped callee", c)
		}
		return nil
	}
	w.dispatch(c, fun, nil)
	return nil
}

// callee is a static call's callee (a function, a concrete method, a method expression's method; nil for any other
// call) with its receiver expression (nil for a function) and its arguments.
func (w *walk) callee(c *ast.CallExpr) (f *types.Func, recv ast.Expr, args []ast.Expr) {
	fun := ast.Unparen(c.Fun)
	if ix, ok := fun.(*ast.IndexExpr); ok { // an instantiation: f[T](…)
		fun = ix.X
	}
	if ix, ok := fun.(*ast.IndexListExpr); ok {
		fun = ix.X
	}
	switch x := fun.(type) {
	case *ast.Ident:
		if f, ok := w.info.Uses[x].(*types.Func); ok {
			return f.Origin(), nil, c.Args
		}
	case *ast.SelectorExpr:
		s := w.info.Selections[x]
		if s == nil { // a qualified identifier
			if f, ok := w.info.Uses[x.Sel].(*types.Func); ok {
				return f.Origin(), nil, c.Args
			}
			return nil, nil, nil
		}
		f, ok := s.Obj().(*types.Func)
		if !ok {
			return nil, nil, nil
		}
		if _, concrete := concreteRecv(f.Origin()); !concrete {
			return nil, nil, nil // an interface's method: a dispatch
		}
		switch s.Kind() {
		case types.MethodVal:
			return f.Origin(), x.X, c.Args
		case types.MethodExpr:
			if len(c.Args) == 0 {
				return nil, nil, nil
			}
			return f.Origin(), c.Args[0], c.Args[1:]
		case types.FieldVal:
		}
	}
	return nil, nil, nil
}

// handed reports whether a call is handed a repository value (its receiver or an argument carries a source).
func (w *walk) handed(recv ast.Expr, args []ast.Expr) bool {
	if recv != nil && len(w.eval(recv)) > 0 {
		return true
	}
	for _, a := range args {
		if len(w.eval(a)) > 0 {
			return true
		}
	}
	return false
}

// followed reports whether the line follows call c: handed a repository value, or its result is out. It records the
// decision (a new one is a change of the pass).
func (w *walk) followed(c *ast.CallExpr, recv ast.Expr, args []ast.Expr) bool {
	f := w.handed(recv, args) || w.outCalls[c]
	if f && !w.follow[c] {
		w.follow[c], w.changed = true, true
	}
	return f
}

// result adds s to result slot k of call c.
func (w *walk) result(c *ast.CallExpr, k int, s srcs, cp bool) {
	rs := w.callRes[c]
	if rs == nil {
		rs = map[int]srcs{}
		w.callRes[c] = rs
	}
	if rs[k] == nil {
		rs[k] = srcs{}
	}
	if rs[k].add(s, cp) {
		w.changed = true
	}
}

// static handles a call of a function or a concrete method.
func (w *walk) static(c *ast.CallExpr, f *types.Func, recv ast.Expr, args []ast.Expr) error {
	if f.Pkg() == nil {
		return nil
	}
	path := f.Pkg().Path()
	rn, _ := concreteRecv(f)
	callee := lang.CalleeName{Pkg: path, Recv: rn, Name: f.Name()}
	name := calleeText(callee)
	sig, _ := f.Type().(*types.Signature)
	std := w.sm.p.lang.std.IsStd(path)
	version := ""
	if !std {
		version = w.versionOf(path)
	}
	es := w.sm.rules.RulesOf(callee, version)
	follow := w.followed(c, recv, args)
	labelled, stated := false, false
	for _, e := range es {
		labelled = labelled || len(e.Labels) > 0
		stated = stated || e.HasSummary
	}
	switch {
	case len(es) > 0: // §2 stops 1–3: a rule (an effect when it labels the call)
		if !follow && !labelled {
			w.name(callee)
			return nil
		}
		w.stop(callee)
		w.applyRule(c, name, f.Name(), sig, es, recv, args)
		if std && follow && !stated {
			w.opened(model.ReasonStdUnruled, name+": its rules state no values")
		}
		return nil
	case std:
		if follow {
			w.stop(callee)
			w.opened(model.ReasonStdUnruled, name)
		} else {
			w.name(callee)
		}
		return nil
	}
	if !follow {
		w.name(callee)
		return nil
	}
	m := w.lp.mod
	if path != w.key.path {
		hm, why, about, err := w.sm.resolveHeld(w.lp.mod, path)
		if err != nil {
			return err
		}
		if hm == nil {
			w.name(callee)
			w.opened(why, name+": "+about)
			return nil
		}
		m = hm
	}
	k := sumKey{module: m.src, version: m.version, path: path, config: w.key.config, recv: rn, name: f.Name()}
	s := w.callees[c]
	d, member := w.stack.on[k]
	if member {
		w.met[k] = true
		if d < w.hit {
			w.hit = d
		}
		w.opened(model.ReasonNotBuilt, name+": recursion (its summary is the one being computed)")
		w.name(callee)
		if s == nil {
			if s = w.stack.sofar[k]; s == nil {
				return nil // the group's first walk: nothing of the callee is known yet
			}
			w.callees[c], w.shapes[c] = s, callShape{recv: recv, args: args, sig: sig}
			w.changed = true
		}
	} else if s == nil {
		var hit int
		var err error
		s, hit, err = w.sm.summary(w.ctx, k, m, w.lp.cfg, w.stack)
		if err != nil {
			return err
		}
		if hit < w.hit {
			w.hit = hit
		}
		w.callees[c], w.shapes[c] = s, callShape{recv: recv, args: args, sig: sig}
		w.changed = true
	}
	w.compose(c, k, s, member, recv, args, sig)
	return nil
}

// callShape is a static call's receiver, arguments and callee signature.
type callShape struct {
	recv ast.Expr
	args []ast.Expr
	sig  *types.Signature
}

// versionOf is the held version of the module providing package path for this body's module ("" when none).
func (w *walk) versionOf(path string) string {
	if hm, _, _, err := w.sm.resolveHeld(w.lp.mod, path); err == nil && hm != nil {
		return hm.version
	}
	return ""
}

// calleeText names a callee in an open reason's about: "<package>.<name>", "<package>.<receiver>.<name>".
func calleeText(c lang.CalleeName) string {
	if c.Recv != "" {
		return c.Pkg + "." + c.Recv + "." + c.Name
	}
	return c.Pkg + "." + c.Name
}

// stop records a callee the walk reached and stopped at (its rule, or an unruled standard-library callee).
func (w *walk) stop(c lang.CalleeName) {
	if w.emit {
		w.sum.stop[c] = true
	}
}

// name records a callee the walk did not follow.
func (w *walk) name(c lang.CalleeName) {
	if w.emit {
		w.sum.named[c] = true
	}
}
