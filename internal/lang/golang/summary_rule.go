package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ruleOf reports whether call c's callee is a static callee the catalogue rules, with its rules.
func (w *walk) ruleOf(c *ast.CallExpr) (bool, []lang.LibraryRule) {
	f, _, _ := w.callee(c)
	if f == nil || f.Pkg() == nil {
		return false, nil
	}
	rn, _ := concreteRecv(f)
	path := f.Pkg().Path()
	version := ""
	if !w.sm.p.lang.std.IsStd(path) {
		version = w.versionOf(path)
	}
	es := w.sm.rules.RulesOf(lang.CalleeName{Pkg: path, Recv: rn, Name: f.Name()}, version)
	return len(es) > 0, es
}

// applyRule applies a ruled callee's statement at call c: its flows to the call's results and
// below its arguments, its writes, its callbacks, its panics, and its labels as effects about the inputs its operand
// roles' operands carry. name is the callee's own name.
func (w *walk) applyRule(c *ast.CallExpr, by, name string, sig *types.Signature, es []lang.LibraryRule, recv ast.Expr, args []ast.Expr) {
	spread := c.Ellipsis.IsValid()
	at := func(e lang.RulePos) []ast.Expr {
		switch e.Kind {
		case model.PositionReceiver:
			if recv != nil {
				return []ast.Expr{recv}
			}
		case model.PositionArg:
			if e.LastFunc {
				for i := len(args) - 1; i >= 0; i-- {
					if tv, ok := w.info.Types[args[i]]; ok {
						if _, isSig := tv.Type.Underlying().(*types.Signature); isSig {
							return args[i : i+1]
						}
					}
				}
				return nil
			}
			if int(e.Index) < len(args) {
				if sig != nil && sig.Variadic() && int(e.Index) >= sig.Params().Len()-1 && !spread {
					return args[e.Index:]
				}
				return args[e.Index : e.Index+1]
			}
		case model.PositionInvalid, model.PositionResult, model.PositionWhole:
		}
		return nil
	}
	var roles []lang.RuleRole
	for _, e := range es {
		roles = append(roles, e.Roles...)
	}
	for _, e := range es {
		for _, f := range e.Flows {
			from := w.evalAll(at(f.From))
			if f.To.Kind == model.PositionResult {
				w.result(c, int(f.To.Index), from, f.Copy && f.From.Whole && f.To.Whole)
				continue
			}
			for _, a := range at(f.To) {
				w.store(&ast.StarExpr{X: a}, derived(from), false)
			}
		}
		for _, x := range e.Writes {
			for _, a := range at(x) {
				w.store(&ast.StarExpr{X: a}, srcs{}, false)
			}
		}
		for i := range e.Callbacks {
			cb := &e.Callbacks[i]
			params := func(p int) srcs {
				if p >= len(cb.Params) || cb.Params[p] == nil {
					return srcs{}
				}
				return derived(w.evalAll(at(*cb.Params[p])))
			}
			results := map[int][]int{}
			for r, to := range cb.Results {
				if to != nil && to.Kind == model.PositionResult {
					results[r] = append(results[r], int(to.Index))
				}
			}
			for _, a := range at(cb.Function) {
				w.invokeValue(c, a, cb.Method, params, results, cb.Later, by)
			}
		}
		if w.emit && e.Panics {
			w.sum.panics = true
		}
	}
	if !w.emit {
		return
	}
	for _, e := range es {
		for _, l := range e.Labels {
			l = w.effectOn(l, recv, name)
			about := false
			for _, r := range roles {
				if r.At.Kind != model.PositionReceiver && r.At.Kind != model.PositionArg {
					continue
				}
				for in, whole := range inputsOf(w.evalAll(at(r.At))) {
					w.sum.effects[lang.SummaryEffect{Label: l, Role: wholeRole(r.Role, whole), Input: in}] = true
					about = true
				}
			}
			if !about {
				w.sum.effects[lang.SummaryEffect{Label: l, Input: model.InputNone}] = true
			}
		}
	}
}
