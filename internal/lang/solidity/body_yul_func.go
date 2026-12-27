package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// yulUserCall calls Yul function name (the innermost block defining it): its closure, its results a tuple of words.
func (x *bx) yulUserCall(c, fn treesitter.Node, name string, args []treesitter.Node) model.ValIx {
	var def treesitter.Node
	found := false
	for i := len(x.yulFns) - 1; i >= 0 && !found; i-- {
		def, found = x.yulFns[i][name]
	}
	if !found {
		x.fail("line %d: Yul function %s is not defined", x.w.line(c.Start()), name)
		return model.NoOp
	}
	k, ok := x.yulTask(def)
	if !ok {
		return model.NoOp
	}
	tk := x.file.tasks[k]
	var vals []model.ValIx
	for _, a := range args {
		vals = append(vals, x.yulWord(a, x.yulExpr(a)))
	}
	ps, rs := yulSignature(x.w, def)
	ft := &st{k: kFunc, nres: len(rs)}
	for range ps {
		ft.mems = append(ft.mems, tWord)
	}
	res := make([]*st, len(rs))
	for i := range rs {
		ft.mems, res[i] = append(ft.mems, tWord), tWord
	}
	sym := translate.SymSpec{Kind: model.SymFunction, Pkg: x.p.pkg(x.f), Recv: tk.key, Ord: uint32(tk.step)}
	cl := x.typedV(x.b.Ops().Closure(model.OpHead{Site: x.site(fn), Prov: syn, Type: x.p.intern(ft, x.b)}, x.b.Sym(sym)), ft)
	rt := resultType(res)
	h := x.head(c, rt)
	h.Prov = resolved
	return x.typedV(x.b.Ops().Call(h, model.CallPlain, cl, model.NoOp, vals...), rt)
}

// yulTask is the task of Yul function definition def.
func (x *bx) yulTask(def treesitter.Node) (int, bool) {
	for i, t := range x.file.tasks {
		if t.kind == taskYul && t.start == def.Start() && t.end == def.End() {
			return i, true
		}
	}
	x.fail("line %d: Yul function was not declared", x.w.line(def.Start()))
	return 0, false
}

// yulDefine translates a Yul function's body where the enclosing block defines it: a body of its own (the
// callable's closure), counted there and not in this body.
func (x *bx) yulDefine(def treesitter.Node) {
	k, ok := x.yulTask(def)
	if !ok {
		return
	}
	x.marks[[2]uint32{def.Start(), def.End()}] = mark{skip: true}
	tk := x.file.tasks[k]
	c := newBx(x.p, x.f, x.w, x.fl, x.nodes, tk)
	c.file, c.ix = x.file, k
	c.yulFns = append([]map[string]treesitter.Node(nil), x.yulFns...) // the functions of the enclosing blocks
	if err := c.finish(c.translateYulFunc(def)); err != nil {
		x.fail("%s: %w", tk.name, err)
	}
}

// the end return the results.
func (x *bx) translateYulFunc(def treesitter.Node) (*model.Body, error) {
	x.push()
	x.b.Start(x.b.Block())
	x.roots = append(x.roots, def)
	ps, rs := yulSignature(x.w, def)
	for i, p := range ps {
		l := x.bind(x.w.text(p), tWord, model.LocalParam, p)
		x.typedV(x.b.Ops().Param(x.head(p, tWord), model.ParamPositional, l.ix, uint32(i)), tWord)
	}
	for _, r := range rs {
		l := x.bind(x.w.text(r), tWord, model.LocalResult, r)
		z := x.typedV(x.b.Ops().Zero(x.head(r, tWord)), tWord)
		x.b.Ops().Define(x.stmt(r, syn), model.AssignCopy, l.ix, z)
		x.yulResults = append(x.yulResults, l)
	}
	ns := x.named(def)
	body := ns[len(ns)-1]
	x.yulStatements(x.named(body))
	if x.b.Live() {
		x.yulReturn(x.closing(body))
	}
	x.pop()
	if x.err != nil {
		return nil, x.err
	}
	return x.b.Finish()
}

// yulLeave is `leave`: the Yul function returns its results.
func (x *bx) yulLeave(s treesitter.Node) {
	if x.tk.kind != taskYul {
		x.fail("line %d: leave outside a Yul function", x.w.line(s.Start()))
		return
	}
	x.yulReturn(s)
}

// yulReturn returns the Yul function's result variables.
func (x *bx) yulReturn(at treesitter.Node) {
	vals := make([]model.ValIx, len(x.yulResults))
	for i, l := range x.yulResults {
		vals[i] = x.typedV(x.b.Ops().Use(x.head(at, tWord), l.ix), tWord)
	}
	x.b.Ops().Return(x.site(at), syn, vals...)
}
