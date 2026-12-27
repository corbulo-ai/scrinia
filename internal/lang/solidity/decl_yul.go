package solidity

import (
	"crypto/sha256"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// yulKey is the receiver key a callable's Yul functions are declared under: its member key, then ".yul".
func yulKey(key string) string { return key + ".yul" }

// yulFuncs are the Yul function definitions in a callable's syntax, in preorder (source order): the k-th is the
// callable's Yul function k (1-based). Nested definitions count in the same order.
func yulFuncs(w *walker, n treesitter.Node) []treesitter.Node {
	var out []treesitter.Node
	var walk func(n treesitter.Node)
	walk = func(n treesitter.Node) {
		if w.kind(n) == "yul_function_definition" {
			out = append(out, n)
		}
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok {
				walk(c)
			}
		}
	}
	walk(n)
	return out
}

// yulSignature is a Yul function's parameters and results (Solidity documentation, "Yul": function f(a, b) -> c, d):
// the identifiers before and after the arrow.
func yulSignature(w *walker, def treesitter.Node) (params, results []treesitter.Node) {
	arrow, named := false, 0
	for i := range def.ChildCount() {
		c, ok := def.Child(i)
		if !ok {
			continue
		}
		switch {
		case !c.IsNamed() && w.text(c) == "->":
			arrow = true
		case w.kind(c) == "yul_identifier":
			named++
			if named == 1 {
				continue // the function's name
			}
			if arrow {
				results = append(results, c)
			} else {
				params = append(params, c)
			}
		}
	}
	return params, results
}

// yulClosures declares the Yul functions of callable d (task task, member key key): each a closure of the callable
// (Callable.Closure, parent the callable, receiver key yulKey(key), ordinal k), its parameters and results words,
// with its Callables row and its task (translated when the body reaches its definition). A Yul function sees no
// variable outside it ("Yul": "functions ... cannot access variables declared outside of that function").
func (dw *declWriter) yulClosures(d model.DeclIx, n treesitter.Node, task int, key string) {
	word := dw.elementary("uint256")
	for k, def := range yulFuncs(dw.w, n) {
		ord := uint32(k + 1)
		ps, rs := yulSignature(dw.w, def)
		var s sig
		for _, p := range ps {
			s.params = append(s.params, sigItem{name: dw.w.text(p), typ: word, at: p})
		}
		for _, r := range rs {
			s.results = append(s.results, sigItem{name: dw.w.text(r), typ: word, at: r})
		}
		ds := model.DeclSpec{Kind: model.DeclCallable, Sub: uint8(model.CallableClosure), Parent: d, Name: model.NoStr,
			Recv: dw.fb.OptString(yulKey(key)), Ord: ord, Type: dw.funcType(s), Site: site(def), Cond: model.NoCond,
			Value: model.NoLit, Target: model.NoSym, Flags: model.DeclHasBody, Prov: model.Prov(model.BasisSyntax, model.CompletenessExact),
			Key: model.StableKey{Package: dw.path, Receiver: yulKey(key), Ordinal: ord}.Hash()}
		c := dw.fb.AddDecl(ds)
		h := sha256.Sum256(dw.w.t.Text(def))
		row := uint32(len(dw.fb.Fragment().Callables.Decl))
		dw.fb.AddCallable(c, def.Start(), h, h, model.RoleNone, 0)
		pt := dw.tasks[task]
		dw.tasks = append(dw.tasks, bodyTask{row: row, name: pt.name + ".yul" + strconv.Itoa(int(ord)), line: dw.w.line(def.Start()),
			kind: taskYul, start: def.Start(), end: def.End(), origin: def.Start(), contract: pt.contract, ckind: pt.ckind,
			fn: pt.fn, parent: task, step: int(ord), key: yulKey(key)})
	}
}
