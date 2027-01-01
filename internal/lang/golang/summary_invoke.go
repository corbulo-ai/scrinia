package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// actuals are the expressions call c hands input in of a callee of signature sig: the receiver, a parameter's
// argument, or every argument from the variadic parameter on (one spread slice).
func actuals(in int32, recv ast.Expr, args []ast.Expr, sig *types.Signature, spread bool) []ast.Expr {
	if in == model.InputReceiver {
		if recv == nil {
			return nil
		}
		return []ast.Expr{recv}
	}
	if in < 0 || int(in) >= len(args) {
		return nil
	}
	if sig != nil && sig.Variadic() && int(in) == sig.Params().Len()-1 && !spread {
		return args[in:]
	}
	return args[in : in+1]
}

func (w *walk) evalAll(es []ast.Expr) srcs {
	out := srcs{}
	for _, e := range es {
		out.add(w.eval(e), true)
	}
	return out
}

// compose applies the summary s of a followed library callee, k, at call c; member: k is of the recursive group whose
// rounds this walk is in, so s is k's summary so far and what else it states is taken when the group has settled
// (sumSearch.share).
func (w *walk) compose(c *ast.CallExpr, k sumKey, s *lang.LibrarySummary, member bool, recv ast.Expr, args []ast.Expr, sig *types.Signature) {
	spread := c.Ellipsis.IsValid()
	act := func(in int32) []ast.Expr { return actuals(in, recv, args, sig, spread) }
	for _, f := range s.Flows {
		w.result(c, int(f.To), w.evalAll(act(f.From)), f.How == model.HowCopy)
	}
	for _, wr := range s.Writes {
		if member && wr.From == model.InputNone {
			continue // taken when the group has settled
		}
		from := srcs{}
		if wr.From != model.InputNone {
			from = derived(w.evalAll(act(wr.From)))
		}
		for _, a := range act(wr.Below) {
			w.store(&ast.StarExpr{X: a}, from, false)
		}
	}
	for _, cb := range s.Callbacks {
		params := func(p int) srcs {
			out := srcs{}
			for _, a := range cb.Args {
				if int(a.Param) == p && a.From != model.InputNone {
					out.add(w.evalAll(act(a.From)), false)
				}
			}
			return out
		}
		results := map[int][]int{}
		for _, r := range cb.Results {
			results[int(r.Result)] = append(results[int(r.Result)], int(r.To))
		}
		for _, a := range act(cb.Input) {
			w.invokeValue(c, a, cb.Method, params, results, cb.Later, k.text())
		}
	}
	if !w.emit {
		return
	}
	in := func(i int32) map[int32]bool { return inputsOf(w.evalAll(act(i))) }
	if member {
		w.take(k, s, in, func(i int32) []int32 {
			var out []int32
			for _, a := range act(i) {
				out = append(out, w.below(&ast.StarExpr{X: a})...)
			}
			return out
		})
		return
	}
	w.sum.take(s, in)
}

// take records that this body states what its group's callable k, of summary s so far, does (below nil: its effects
// alone).
func (w *walk) take(k sumKey, s *lang.LibrarySummary, in func(int32) map[int32]bool, below func(int32) []int32) {
	t := taken{callee: k, in: map[int32]map[int32]bool{}, below: map[int32][]int32{}, effects: below == nil}
	add := func(i int32) {
		t.in[i] = in(i)
		if below != nil {
			t.below[i] = below(i)
		}
	}
	add(model.InputReceiver)
	for i := range int32(s.Params) {
		add(i)
	}
	w.taken = append(w.taken, t)
}

// invokeValue is a callee's invocation of the function (or the interface method m of the value) a holds: a function
// literal of the body runs with the parameters params gives (its results reaching the call's result slots results
// names); a value carrying the repository's values is a callback of each input it carries; any other value is
// library code the summary does not read (open).
func (w *walk) invokeValue(c *ast.CallExpr, a ast.Expr, m *lang.CalleeName, params func(int) srcs, results map[int][]int, later bool, by string) {
	if fl, ok := ast.Unparen(a).(*ast.FuncLit); ok && m == nil {
		w.invokeLit(fl, params, c, results)
		return
	}
	if err := w.concreteEffects(a, m, params); err != nil && w.err == nil {
		w.err = err
	}
	s := w.eval(a)
	if len(s) == 0 {
		w.openedAt(model.ReasonOpenDispatch, by+" invokes a library value", c)
		return
	}
	nparams := 0
	if tv, ok := w.info.Types[a]; ok {
		if m == nil {
			if sig, isSig := tv.Type.Underlying().(*types.Signature); isSig {
				nparams = sig.Params().Len()
			}
		} else if obj, _, _ := types.LookupFieldOrMethod(tv.Type, true, nil, m.Name); obj != nil {
			if sig, isSig := obj.Type().(*types.Signature); isSig {
				nparams = sig.Params().Len()
			}
		}
	}
	for _, in := range s.sorted() { // in input order: callbacks are numbered as created
		if in >= cbBase {
			w.openedAt(model.ReasonOpenDispatch, by+" invokes a value a repository callback returned", c)
			continue
		}
		cb, idx := w.callback(c, in, m, later || w.inGo[c])
		for p := 0; p < nparams; p++ {
			ps := params(p)
			for from := range inputsOf(ps) {
				cb.args[[2]int32{int32(p), from}] = true
			}
		}
		for r, tos := range results {
			for _, to := range tos {
				w.result(c, to, srcs{cbBase + int32(idx)*64 + int32(r): false}, false)
			}
		}
	}
}

// callback is the callback row of call c invoking input in, its method m (nil: the input itself), and the row's index
// (created on first use).
func (w *walk) callback(c *ast.CallExpr, in int32, m *lang.CalleeName, later bool) (cb *cbInfo, idx int) {
	k := callbackKey{call: c, input: in, function: m == nil, later: later}
	if m != nil {
		k.method = *m
	}
	if i, ok := w.cbAt[k]; ok {
		return w.cbs[i], i
	}
	cb, idx = &cbInfo{input: in, method: m, args: map[[2]int32]bool{}, later: later}, len(w.cbs)
	w.cbAt[k] = idx
	w.cbs = append(w.cbs, cb)
	w.changed = true
	return cb, idx
}

// invokeLit runs function literal fl with parameters params: each parameter gains what params gives it; its results
// reach call c's result slots results names (all of them, slot for slot, when results is nil).
func (w *walk) invokeLit(fl *ast.FuncLit, params func(int) srcs, c *ast.CallExpr, results map[int][]int) {
	p := 0
	for _, f := range fl.Type.Params.List {
		n := len(f.Names)
		if n == 0 {
			n = 1
		}
		for i := 0; i < n; i++ {
			if i < len(f.Names) {
				w.bind(w.info.Defs[f.Names[i]], params(p), false)
			}
			p++
		}
	}
	for r, s := range w.litRet[fl] {
		if results == nil {
			w.result(c, r, s, true)
			continue
		}
		for _, to := range results[r] {
			w.result(c, to, s, false)
		}
	}
}

// dispatch handles a call through an interface method or a function value fun: a callback of each input the value
// carries (the repository's own implementation answers it at link time); open when the call is followed and the
// value carries none.
func (w *walk) dispatch(c *ast.CallExpr, fun ast.Expr, m *lang.CalleeName) {
	if id, ok := ast.Unparen(fun).(*ast.Ident); ok && m == nil {
		if lits := w.localLits(id); len(lits) > 0 {
			for _, fl := range lits {
				w.invokeLit(fl, func(p int) srcs {
					if p < len(c.Args) {
						return w.eval(c.Args[p])
					}
					return srcs{}
				}, c, nil)
			}
			return
		}
	}
	s := w.eval(fun)
	follow := w.followed(c, nil, c.Args)
	if w.emit {
		w.sum.panics = true // a nil function value or interface panics when called
	}
	w.contractEffects(m)
	if len(s) == 0 {
		if follow {
			w.openedAt(model.ReasonOpenDispatch, "a call of a library value", c)
		}
		return
	}
	for _, in := range s.sorted() { // in input order: callbacks are numbered as created
		if in >= cbBase {
			w.openedAt(model.ReasonOpenDispatch, "a call of a value a repository callback returned", c)
			continue
		}
		cb, idx := w.callback(c, in, m, w.inGo[c])
		for p, a := range c.Args {
			for from := range inputsOf(w.eval(a)) {
				cb.args[[2]int32{int32(p), from}] = true
			}
		}
		n := 1
		if tv, ok := w.info.Types[c]; ok {
			if t, isTuple := tv.Type.(*types.Tuple); isTuple {
				n = t.Len()
			}
		}
		for r := 0; r < n; r++ {
			w.result(c, r, srcs{cbBase + int32(idx)*64 + int32(r): false}, false)
		}
	}
}

// contractEffects adds the effects a contract rule states of interface method m, whichever implementation the call runs: a client that
// hands a request to its transport uses the network.
func (w *walk) contractEffects(m *lang.CalleeName) {
	if !w.emit || m == nil || m.Recv == "" {
		return
	}
	version := ""
	if !w.sm.p.lang.std.IsStd(m.Pkg) {
		version = w.versionOf(m.Pkg)
	}
	for _, r := range w.sm.rules.RulesOf(*m, version) {
		if !r.Contract {
			continue
		}
		for _, l := range r.Labels {
			w.sum.effects[lang.SummaryEffect{Label: l, Input: model.InputNone}] = true
		}
	}
}

// localLits are the function literals local variable id is assigned in the body (a closure called by name).
func (w *walk) localLits(id *ast.Ident) []*ast.FuncLit {
	v, ok := w.info.Uses[id].(*types.Var)
	if !ok || w.global(v) || isInput(w.inputs, v) {
		return nil
	}
	return w.litsOf[v]
}

func isInput(inputs map[types.Object]int32, v types.Object) bool {
	_, ok := inputs[v]
	return ok
}

// ifaceMethod is an interface method's catalogue identity: its interface's package and name ("" for an unnamed
// interface), its name.
func ifaceMethod(m *types.Func) *lang.CalleeName {
	out := &lang.CalleeName{Name: m.Name()}
	if m.Pkg() != nil {
		out.Pkg = m.Pkg().Path()
	}
	if sig, ok := m.Type().(*types.Signature); ok && sig.Recv() != nil {
		if n, isNamed := types.Unalias(sig.Recv().Type()).(*types.Named); isNamed {
			out.Recv = n.Obj().Name()
		}
	}
	return out
}

// implements reports whether t is of the interface that declares method m, so that m invoked on a value of type t is t's
// method of that name. A callback of an input may be of what lies below it, of another type: pflag's FlagUsages calls
// String on the values of its flag set's flags, and the set's own String(name, value, usage) is no fmt.Stringer's.
func (w *walk) implements(t types.Type, m *lang.CalleeName) bool {
	scope := types.Universe
	if m.Pkg != "" {
		p := importedBy(w.lp.pkg, m.Pkg)
		if p == nil {
			return false
		}
		scope = p.Scope()
	}
	o, ok := scope.Lookup(m.Recv).(*types.TypeName)
	if !ok {
		return false
	}
	i, ok := o.Type().Underlying().(*types.Interface)
	return ok && (types.Implements(t, i) || types.Implements(types.NewPointer(t), i))
}

// importedBy is the package at path among p and what it imports, directly or through others (nil when none is).
func importedBy(p *types.Package, path string) *types.Package {
	seen, next := map[*types.Package]bool{p: true}, []*types.Package{p}
	for len(next) > 0 {
		p, next = next[0], next[1:]
		if p.Path() == path {
			return p
		}
		for _, i := range p.Imports() {
			if !seen[i] {
				seen[i] = true
				next = append(next, i)
			}
		}
	}
	return nil
}

// concreteEffects adds the effects of method m invoked on value a when a's static type is concrete (no interface): the
// method that runs is known though the value is an input of the summary (sqlx's DB.GetContext hands its receiver to
// GetContext, which calls q.QueryRowxContext on it: (*DB).QueryRowxContext runs, and runs database/sql's QueryContext
// with the query). That method's effects — its rule's, or its own summary's — are about the inputs its receiver (a)
// and its parameters (params) are here. The callback the invocation is stays: what the method does with values is
// still the caller's to follow; only its effects are stated here.
func (w *walk) concreteEffects(a ast.Expr, m *lang.CalleeName, params func(int) srcs) error {
	if !w.emit || m == nil {
		return nil
	}
	tv, ok := w.info.Types[a]
	if !ok || tv.Type == nil || types.IsInterface(tv.Type) {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(tv.Type, true, nil, m.Name)
	f, ok := obj.(*types.Func)
	if !ok || f.Pkg() == nil || !w.implements(tv.Type, m) {
		return nil
	}
	in := func(i int32) srcs {
		switch {
		case i == model.InputReceiver:
			return w.eval(a)
		case i < 0:
			return srcs{}
		default:
			return params(int(i))
		}
	}
	add := func(label model.LabelKind, role model.EffectRole, from srcs) {
		ins := inputsOf(from)
		if len(ins) == 0 {
			w.sum.effects[lang.SummaryEffect{Label: label, Role: role, Input: model.InputNone}] = true
		}
		for i, whole := range ins {
			w.sum.effects[lang.SummaryEffect{Label: label, Role: wholeRole(role, whole), Input: i}] = true
		}
	}
	path := f.Pkg().Path()
	rn, _ := concreteRecv(f)
	callee := lang.CalleeName{Pkg: path, Recv: rn, Name: f.Name()}
	std := w.sm.p.lang.std.IsStd(path)
	version := ""
	if !std {
		version = w.versionOf(path)
	}
	if es := w.sm.rules.RulesOf(callee, version); len(es) > 0 {
		for _, e := range es {
			for _, l := range e.Labels {
				l = w.effectOn(l, a, f.Name())
				about := false
				for _, es2 := range es {
					for _, r := range es2.Roles {
						var i int32
						switch r.At.Kind {
						case model.PositionReceiver:
							i = model.InputReceiver
						case model.PositionArg:
							i = int32(r.At.Index)
						case model.PositionInvalid, model.PositionResult, model.PositionWhole:
							continue
						}
						add(l, r.Role, in(i))
						about = true
					}
				}
				if !about {
					w.sum.effects[lang.SummaryEffect{Label: l, Input: model.InputNone}] = true
				}
			}
		}
		return nil
	}
	if std {
		return nil
	}
	mod := w.lp.mod
	if path != w.key.path {
		hm, _, _, err := w.sm.resolveHeld(w.lp.mod, path)
		if err != nil {
			return err
		}
		if hm == nil {
			return nil // its package is not held: its effects are not known (the callback stays open)
		}
		mod = hm
	}
	k := sumKey{module: mod.src, version: mod.version, path: path, config: w.key.config, recv: rn, name: f.Name()}
	var s *lang.LibrarySummary
	d, member := w.stack.on[k]
	if member {
		w.met[k] = true
		if d < w.hit {
			w.hit = d
		}
		if s = w.stack.sofar[k]; s == nil {
			return nil // the group's first walk: nothing of the callee is known yet
		}
	} else {
		var hit int
		var err error
		if s, hit, err = w.sm.summary(w.ctx, k, mod, w.lp.cfg, w.stack); err != nil {
			return err
		}
		if hit < w.hit {
			w.hit = hit
		}
	}
	ins := func(i int32) map[int32]bool { return inputsOf(in(i)) }
	if member {
		w.take(k, s, ins, nil)
		return nil
	}
	w.sum.takeEffects(s.Effects, ins)
	return nil
}
