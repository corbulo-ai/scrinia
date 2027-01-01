package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A registration written in a function of the program's own (def include(app, router, *, prefix="", dependencies=None):
// app.include_router(router, prefix=prefix, dependencies=dependencies)) is given its path, its router and its lists by the calls of that
// function. Each call is read for itself: the router it passes with the path and the list it passes, never one call's router with
// another's path. What a call leaves out is the variable's default, a value of the function's own.

// passing reads what the calls of a function pass it.
type passing struct {
	gr     *Graph
	writes map[string][]written      // of every global of the program; a library's are not in it
	sites  map[uint32][]written      // the calls of a function
	by     map[[2]uint32]passedCalls // passedBy, by mount and maker
}

// passedCalls is an answer of passedBy.
type passedCalls struct {
	calls, maybe []written
	own          bool
}

func newPassing(gr *Graph) *passing {
	return &passing{gr: gr, writes: gr.globalWritesRead(), sites: map[uint32][]written{}, by: map[[2]uint32]passedCalls{}}
}

// globalWritesRead are the writes of every global of the program, by the global.
func (gr *Graph) globalWritesRead() map[string][]written {
	out := map[string][]written{}
	for _, f := range gr.fns {
		if f == nil || f.absent || gr.libraryNode(gr.Owner[f.block(0)]) {
			continue
		}
		gr.Stats.WrapWork.Add(1)
		for i, k := range f.b.Ops.Kind {
			if k == model.OpGlobalWrite {
				s := model.SymIx(f.b.Ops.A[i])
				id := symPkg(f.b, s) + "." + nameOfSym(f.b, s)
				out[id] = append(out[id], written{f, model.OpIx(i)})
			}
		}
	}
	return out
}

// written is the value of the global symbol s of b where the program writes it once.
func (p *passing) written(b *model.Body, s model.SymIx) (written, bool) {
	ws := p.writes[symPkg(b, s)+"."+nameOfSym(b, s)]
	if len(ws) != 1 {
		return written{}, false
	}
	return written{ws[0].f, model.OpIx(ws[0].f.b.Ops.B[ws[0].op])}, true
}

// one is the one op whose value v is, through variables and a global written once.
func (p *passing) one(v written) (written, bool) {
	for range ownDepth {
		p.gr.Stats.WrapWork.Add(1)
		xs := valuesIn(v.f.b, v.op)
		if len(xs) != 1 {
			return written{}, false
		}
		v.op = xs[0]
		if g, x, ok := p.result(v); ok {
			v = written{g, x}
			continue
		}
		if v.f.b.Ops.Kind[v.op] != model.OpGlobalRead {
			return v, true
		}
		w, ok := p.written(v.f.b, model.SymIx(v.f.b.Ops.A[v.op]))
		if !ok {
			return written{}, false
		}
		v = w
	}
	return written{}, false
}

// result is the value the one function of the program that call v runs returns, where it returns one value.
func (p *passing) result(v written) (*fnInfo, model.OpIx, bool) {
	if v.f.b.Ops.Kind[v.op] != model.OpCall {
		return nil, 0, false
	}
	var g *fnInfo
	several := false
	p.gr.Fwd.Edges(v.f.value(uint32(v.op)), graphaccess.FamLink, func(e uint32) {
		t := p.gr.Fwd.To[e]
		if !callKinds[p.gr.Fwd.Kind[e]] || p.gr.Kinds[t] != KindCallable {
			return
		}
		several = several || g != nil && p.gr.fns[t] != g || p.gr.fns[t] == nil
		g = p.gr.fns[t]
	})
	if several || g == nil || g.absent || p.gr.libraryNode(p.gr.Owner[g.block(0)]) {
		return nil, 0, false
	}
	out := returnedValues(g.b)
	if len(out) != 1 {
		return nil, 0, false
	}
	return g, out[0], true
}

// returnedValues are the values b returns, of each of its returns.
func returnedValues(b *model.Body) []model.OpIx {
	var out []model.OpIx
	for blk, e := range b.Blocks.Exit {
		if e != model.ExitReturn {
			continue
		}
		sp := b.Blocks.Args[blk]
		for _, v := range b.Operands[sp.Off : sp.Off+sp.N] {
			if int(v) < len(b.Ops.Kind) {
				out = append(out, model.OpIx(v))
			}
		}
	}
	return out
}

// text is the constant text v is: a literal, the value of a global written once, or two such put together.
func (p *passing) text(v written, depth int) (string, bool) {
	if v.f == nil || depth > ownDepth {
		return "", false
	}
	b := v.f.b
	xs := valuesIn(b, v.op)
	if len(xs) != 1 {
		return "", false
	}
	p.gr.Stats.WrapWork.Add(1)
	x := xs[0]
	if l, ok := b.AsLiteral(x); ok {
		return litText(&b.Lits, &b.Strings, l.Lit())
	}
	switch k := b.Ops.Kind[x]; {
	case k == model.OpGlobalRead:
		if w, ok := p.written(b, model.SymIx(b.Ops.A[x])); ok {
			return p.text(w, depth+1)
		}
	case k == model.OpOperator && model.OperatorKind(b.Ops.Sub[x]) == model.OperatorAdd:
		l, ok := p.text(written{v.f, model.OpIx(b.Ops.A[x])}, depth+1)
		r, is := p.text(written{v.f, model.OpIx(b.Ops.B[x])}, depth+1)
		return l + r, ok && is
	}
	return "", false
}

// givenVar is a variable of a function that a call may give its value: a parameter (at is its position), or one a call gives by name
// alone (at NoIndex). def is its value where a call gives none; without one it has none.
type givenVar struct {
	name string
	at   uint32
	def  []model.OpIx
}

// givenVarOf is the variable of f that value v is a use of, when calls of f give it.
func givenVarOf(f *fnInfo, v model.OpIx) (givenVar, bool) {
	b := f.b
	for int(v) < len(b.Ops.Kind) && b.Ops.Kind[v] == model.OpConvert {
		v = model.OpIx(b.Ops.A[v])
	}
	if int(v) >= len(b.Ops.Kind) {
		return givenVar{}, false
	}
	if b.Ops.Kind[v] == model.OpParam {
		return givenVar{at: uint32(b.Ops.B[v])}, true
	}
	if b.Ops.Kind[v] != model.OpUse {
		return givenVar{}, false
	}
	return givenVarAt(f, uint32(b.Ops.A[v]))
}

// givenVarAt is the variable of f that is its local l, when calls of f give it.
func givenVarAt(f *fnInfo, l uint32) (givenVar, bool) {
	b := f.b
	if int(l) >= len(b.Locals.Name) || b.Locals.Name[l] == model.NoStr {
		return givenVar{}, false
	}
	out, given := givenVar{name: b.Strings.At(b.Locals.Name[l]), at: model.NoIndex}, false
	for i, k := range b.Ops.Kind {
		if k == model.OpUse && uint32(b.Ops.A[i]) == l {
			for _, x := range valuesIn(b, model.OpIx(i)) {
				switch k := b.Ops.Kind[x]; {
				case k == model.OpParam:
					out.at, given = uint32(b.Ops.B[x]), true
				case k == model.OpOpaqueValue:
					given = true // a parameter given by name alone
				default:
					out.def = append(out.def, x)
				}
			}
			break
		}
	}
	return out, given && len(out.def) <= 1
}

// callsOf are the calls of f.
func (p *passing) callsOf(f *fnInfo) []written {
	h := p.gr.Owner[f.block(0)]
	if out, ok := p.sites[h]; ok {
		return out
	}
	var out []written
	p.gr.Rev.Edges(h, graphaccess.FamLink, func(e uint32) {
		if !callKinds[p.gr.Rev.Kind[e]] || p.gr.Kinds[p.gr.Rev.To[e]] != KindValue {
			return
		}
		if g, i, ok := p.gr.opOf(p.gr.Rev.To[e]); ok && g.b.Ops.Kind[i] == model.OpCall {
			out = append(out, written{g, model.OpIx(i)})
		}
	})
	p.sites[h] = out
	return out
}

// given is the value variable v of f has in the call at: what the call passes, or its default.
func (p *passing) given(f *fnInfo, v givenVar, at written) (written, bool) {
	b, args := at.f.b, callArgs(at.f.b, at.op)
	if b.FirstSpread(at.op) >= 0 {
		return written{}, false
	}
	if i, ok := b.KeywordArg(at.op, v.name); ok && v.name != "" && int(i) < len(args) {
		return written{at.f, args[i]}, true
	}
	plain := len(args)
	if k := b.FirstKeyword(at.op); k >= 0 {
		plain = k
	}
	if v.at != model.NoIndex && int(v.at) < plain {
		return written{at.f, args[v.at]}, true
	}
	if len(v.def) == 1 {
		return written{f, v.def[0]}, true
	}
	return written{}, false
}

// passedBy are the calls that hand the function of item u, a mount of a router that is its parameter, the router maker m makes; own:
// the router is no parameter, so the item says all itself; maybe: the calls whose router is not known.
func (p *passing) passedBy(w *model.WiringRecord, u, m uint32) (calls, maybe []written, own bool) {
	k := [2]uint32{u, m}
	a, ok := p.by[k]
	if !ok {
		a.calls, a.maybe, a.own = p.readPassedBy(w, u, m)
		p.by[k] = a
	}
	return a.calls, a.maybe, a.own
}

func (p *passing) readPassedBy(w *model.WiringRecord, u, m uint32) (calls, maybe []written, own bool) {
	aw, i, ok := wiringRowOf(p.gr, w, u)
	if !ok || aw.HandlerSlot[i] == 0 {
		return nil, nil, true
	}
	f := p.gr.fns[w.Fn[u]]
	o, ok := f.b.CallOperand(aw.HandlerOp[i], aw.HandlerSlot[i])
	if !ok || o == model.NoOperand {
		return nil, nil, true
	}
	v, ok := givenVarOf(f, model.OpIx(o))
	if !ok {
		return nil, nil, true
	}
	mw, j, ok := wiringRowOf(p.gr, w, m)
	if !ok {
		return nil, p.callsOf(f), false
	}
	for _, at := range p.callsOf(f) {
		x, ok := p.given(f, v, at)
		if ok {
			x, ok = p.one(x)
		}
		if !ok {
			maybe = append(maybe, at)
			continue
		}
		if x.f == p.gr.fns[w.Fn[m]] && madeBy(x.f.b, x.op, mw.Op[j]) {
			calls = append(calls, at)
		}
	}
	return calls, maybe, false
}

// madeBy reports whether value x of b is what call op makes: its result, or, where the library's class is read from its source, the
// object that the call initialises.
func madeBy(b *model.Body, x, op model.OpIx) bool {
	if x == op {
		return true
	}
	o := b.Ops.B[op]
	return b.Ops.Kind[x] == model.OpConstructObject && o != model.NoOperand && slices.Contains(valuesIn(b, model.OpIx(o)), x)
}

// partsIn is what gives the open parts of a path of f their text (model.ResolveDynamic): a global written once, and a variable that
// the call at gives; at.f nil: no call is known.
func (p *passing) partsIn(f *fnInfo, at written) func(kind byte, ix uint32) (string, bool) {
	return func(kind byte, ix uint32) (string, bool) {
		switch {
		case kind == model.DynamicGlobal && int(ix) < len(f.b.Syms.Name):
			if v, ok := p.written(f.b, model.SymIx(ix)); ok {
				return p.text(v, 0)
			}
		case kind == model.DynamicLocal && at.f != nil:
			if v, ok := givenVarAt(f, ix); ok {
				if x, ok := p.given(f, v, at); ok {
					return p.text(x, 0)
				}
			}
		}
		return "", false
	}
}

// option is a list of middleware that registration item m is given by keyword: what it is, and how it is named.
type option struct {
	value written
	name  string
}

// optionsGiven are the lists of middleware registration item m is given, none where it is given no value.
func (c *wrapper) optionsGiven(m uint32) []option {
	aw, i, ok := c.row(m)
	if !ok {
		return nil
	}
	names := fronts.Of(aw.Framework[i]).Options
	if len(names) == 0 {
		return nil
	}
	f, op := c.opOfItem(m)
	ca, args := &f.b.CallArgs, callArgs(f.b, op)
	var out []option
	for r, o := range ca.Op {
		if o == op && ca.Form[r] == model.ArgKeyword && slices.Contains(names, f.b.Keyword(r)) && int(ca.Index[r]) < len(args) {
			out = append(out, option{written{f, args[ca.Index[r]]}, f.b.Keyword(r)})
		}
	}
	return out
}

// nothing reports whether v is the language's nothing.
func (p *passing) nothing(v written) bool {
	v, ok := p.one(v)
	if !ok {
		return false
	}
	l, is := v.f.b.AsLiteral(v.op)
	return is && int(l.Lit()) < len(v.f.b.Lits.Kind) && v.f.b.Lits.Kind[l.Lit()] == model.LitNil
}

// noteOptions states on the chain that what registration item m is given as its list of middleware is not read.
func (c *wrapper) noteOptions(m uint32, facts *chainFacts) {
	c.readGlobalWrites()
	for _, o := range c.optionsGiven(m) {
		c.noteOption(m, o, o.value, facts)
	}
}

func (c *wrapper) noteOption(m uint32, o option, v written, facts *chainFacts) {
	if c.pass.nothing(v) {
		return
	}
	if _, whole := c.listed(ownPlace{f: v.f, x: v.op}, 0); !whole {
		facts.add(model.CompletenessOpen, c.place(c.node[m])+": what it is given as "+o.name+" is not read whole")
	}
}

// passedOptions are the items in the lists that the calls passing the router of maker m to mount give the mount, and states what is not
// read of them; sure: each stands in front of every route of that router, as the router is mounted there by one call.
func (c *wrapper) passedOptions(mount, m uint32, facts *chainFacts) (items []uint32, sure bool) {
	c.readGlobalWrites()
	p := c.pass
	calls, maybe, own := p.passedBy(c.w, mount, m)
	if own {
		c.noteOptions(mount, facts)
		return nil, true
	}
	for _, o := range c.optionsGiven(mount) {
		v, is := givenVarOf(o.value.f, o.value.op)
		if !is {
			c.noteOption(mount, o, o.value, facts)
			continue
		}
		if len(calls)+len(maybe) == 0 {
			c.noteOption(mount, o, o.value, facts)
		}
		for _, at := range maybe { // a call that gives none puts nothing in front, whatever its router is
			if x, ok := p.given(o.value.f, v, at); !ok || !p.nothing(x) {
				facts.add(model.CompletenessOpen, c.place(at.f.value(uint32(at.op)))+": in front only where the router it is given is the route's, which is not known")
			}
		}
		for _, at := range calls {
			x, ok := p.given(o.value.f, v, at)
			if !ok {
				c.noteOption(mount, o, o.value, facts)
				continue
			}
			c.noteOption(mount, o, x, facts)
			for _, u := range c.passed[callKey{c.idOf(at.f), at.op}] {
				if !slices.Contains(items, u) {
					items = append(items, u)
				}
			}
		}
	}
	return items, len(calls) == 1
}

// putPassed puts item u, written at op of f in a call of a function of the program that gives it to a registration as its middleware,
// with that call; where the registration is a route, or the function hands it on to another that registers one, with the route, of
// which it is then not known that each call gives it.
func (c *wrapper) putPassed(u uint32, f *fnInfo, op uint32) bool {
	at := f.b.Ops.Site[op]
	best, size, found := uint32(0), uint32(0), false
	for i, k := range f.b.Ops.Kind {
		c.gr.Stats.WrapWork.Add(1)
		s := f.b.Ops.Site[i]
		if k != model.OpCall || uint32(i) == op || s.Start > at.Start || s.End < at.End || s == at {
			continue
		}
		if n := s.End - s.Start; !found || n < size {
			best, size, found = uint32(i), n, true
		}
	}
	if !found {
		return false
	}
	call := written{f, model.OpIx(best)}
	return c.handedOn(u, call, at, call, map[uint32]bool{})
}

// handedOn is putPassed for what is written at site at of the function of call: first is the call u is written in.
func (c *wrapper) handedOn(u uint32, call written, at model.Site, first written, seen map[uint32]bool) (put bool) {
	n := call.f.value(uint32(call.op))
	if seen[n] || len(seen) > ownDepth {
		return false
	}
	seen[n] = true
	for _, h := range c.calleesOf(call.f, call.op) {
		g := c.gr.fns[h]
		if g == nil || g.absent || g.x == nil || c.gr.libraryNode(h) {
			continue
		}
		// gets reports whether value v of g is the variable that the call gives what stands at the site
		gets := func(v model.OpIx) bool {
			o, is := givenVarOf(g, v)
			if !is {
				return false
			}
			x, ok := c.pass.given(g, o, call)
			if !ok || x.f != call.f || int(x.op) >= len(x.f.b.Ops.Site) {
				return false
			}
			s := x.f.b.Ops.Site[x.op]
			return s.Start <= at.Start && at.End <= s.End
		}
		for k, kind := range g.x.Wiring.Kind {
			x, ok := c.item[g.off[5]+uint32(k)]
			if !ok || kind != model.ItemMount && kind != model.ItemRoute {
				continue
			}
			for _, o := range c.optionsGiven(x) {
				switch {
				case !gets(o.value.op):
				case kind == model.ItemRoute:
					c.unsure[u], put = true, true
					if !slices.Contains(c.here[x], u) {
						c.here[x] = append(c.here[x], u)
					}
				case call == first:
					key := callKey{c.idOf(call.f), call.op}
					c.passed[key], put = append(c.passed[key], u), true
				}
			}
		}
		for i, k := range g.b.Ops.Kind {
			if k != model.OpCall {
				continue
			}
			for _, a := range callArgs(g.b, model.OpIx(i)) {
				if gets(a) {
					put = c.handedOn(u, written{g, model.OpIx(i)}, g.b.Ops.Site[a], first, seen) || put
				}
			}
		}
	}
	return put
}

// resolved is path text t of item x: each open part that is known from outside the function, where the router of maker m reaches the
// item (m NoIndex: the item's own path). One text for each call that gives one.
func (fp *fullPaths) resolved(x, m uint32, t string) []string {
	if !strings.Contains(t, "<dynamic:") {
		return []string{t}
	}
	f := fp.gr.fns[fp.w.Fn[x]]
	calls := []written{{}}
	if m != model.NoIndex {
		if by, _, own := fp.pass.passedBy(fp.w, x, m); !own && len(by) > 0 {
			calls = by
		}
	}
	var out []string
	for _, at := range calls {
		s, _ := model.ResolveDynamic(t, fp.pass.partsIn(f, at))
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// inner is a function that stands in others put around it; sure: each of them takes over its parameters (fronts.Framework.Copies).
type inner struct {
	fn   uint32
	sure bool
}

// copiedFrom are the functions of the program that the handler of route x was put around (@wrapper below the route's decorator).
func (c *wrapper) copiedFrom(x uint32) []inner {
	aw, i, ok := c.row(x)
	if !ok {
		return nil
	}
	copies := fronts.Of(aw.Framework[i]).Copies
	f := c.gr.fns[c.w.Fn[x]]
	o, ok := operandAt(f.b, aw.HandlerOp[i], aw.HandlerSlot[i])
	if len(copies) == 0 || !ok {
		return nil
	}
	v, sure := o, true
	for depth := 0; depth < ownDepth; depth++ {
		c.gr.Stats.WrapWork.Add(1)
		xs := valuesIn(f.b, v)
		if len(xs) != 1 {
			return nil
		}
		y := xs[0]
		switch k := f.b.Ops.Kind[y]; {
		case k == model.OpFuncRef || k == model.OpClosure:
			if depth == 0 {
				return nil // the handler itself
			}
			var out []inner
			for _, g := range c.closureOf(f, y) {
				out = append(out, inner{c.idOf(g), sure})
			}
			return out
		case k == model.OpCall:
			args := callArgs(f.b, y)
			if len(args) != 1 {
				return nil
			}
			sure = sure && c.takesOver(f, y, copies)
			v = args[0]
		default:
			return nil
		}
	}
	return nil
}

// takesOver reports whether each function that call op of f may run, or one written in it, calls one of copies.
func (c *wrapper) takesOver(f *fnInfo, op model.OpIx, copies []string) bool {
	return c.takesOverIn(f, op, copies, 0)
}

func (c *wrapper) takesOverIn(f *fnInfo, op model.OpIx, copies []string, depth int) bool {
	hs := c.calleesOf(f, op)
	if a := f.b.Ops.A[op]; len(hs) == 0 && a != model.NoOperand { // what is called is in a variable
		for _, y := range valuesIn(f.b, model.OpIx(a)) {
			for _, g := range c.closureOf(f, y) {
				hs = append(hs, c.idOf(g))
			}
		}
	}
	for _, h := range hs {
		g := c.gr.fns[h]
		if g == nil || g.absent {
			return false
		}
		if !slices.ContainsFunc(append([]*fnInfo{g}, c.inner(g)...), func(g *fnInfo) bool {
			for i, k := range g.b.Ops.Kind {
				if k == model.OpCall {
					s := calledSym(g.b, model.OpIx(i))
					if slices.Contains(copies, libraryName(symPkg(g.b, s), symRecv(g.b, s), nameOfSym(g.b, s))) {
						return true
					}
				}
			}
			for _, v := range returnedValues(g.b) { // return around(f, log=True): what it gives back another function made
				for _, y := range valuesIn(g.b, v) {
					if depth < ownDepth && g.b.Ops.Kind[y] == model.OpCall && c.takesOverIn(g, y, copies, depth+1) {
						return true
					}
				}
			}
			return false
		}) {
			return false
		}
	}
	return len(hs) > 0
}

// mayMount reports whether mount u is given a router that is not known, and is no parameter whose calls say it: which of those it is
// found with it mounts is open.
func (p *passing) mayMount(w *model.WiringRecord, u uint32) bool {
	if int(u) >= len(w.HandlerCompl) || w.HandlerCompl[u] != model.CompletenessOpen {
		return false
	}
	aw, i, ok := wiringRowOf(p.gr, w, u)
	if !ok || aw.HandlerSlot[i] == 0 {
		return false
	}
	f := p.gr.fns[w.Fn[u]]
	o, ok := f.b.CallOperand(aw.HandlerOp[i], aw.HandlerSlot[i])
	if !ok || o == model.NoOperand {
		return false
	}
	if _, given := givenVarOf(f, model.OpIx(o)); given {
		return false
	}
	_, one := p.one(written{f, model.OpIx(o)})
	return !one
}

// dropSelfMounts takes from each maker's mounts the items on that maker's own router: a router serves itself under no path. Such a mount
// is a meeting of many values where the program reads a handler from a module it loads by name. One in a function that a call gives
// the router (include(a, b) and include(b, c) make b both) stays.
func (gr *Graph) dropSelfMounts(rec *model.WiringRecord, on, mounts [][]uint32) {
	var p *passing
	for m, us := range mounts {
		mounts[m] = slices.DeleteFunc(us, func(u uint32) bool {
			if !slices.Contains(on[u], uint32(m)) {
				return false
			}
			if p == nil {
				p = newPassing(gr)
			}
			calls, _, own := p.passedBy(rec, u, uint32(m))
			return own || len(calls) == 0
		})
	}
}
