package memgraph

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Procedures: a library gives the program one object, made once (fronts.Procedures.Maker), and every route is a value built on a member
// of it by a chain of calls, each of which gives back a new builder (t.procedure.use(logs).input(schema).query(handler)). Its name is the
// member of the object it stands in, where that object is made a router, below the names of the routers that hold that one. What runs in
// front of it are the functions its chain was given by then, those of the builders it starts from first. The chain is read backward from
// the program's own values: that the object is the library's is proven by the import, never by the names of the methods.

// procedures reads them.
type procedures struct {
	gr *Graph
	c  *wrapper
	// builders are the chains found, by the value they end in
	builders map[callKey]*builder
	routers  map[callKey]*procedureRouter
}

// builder is a chain of calls from the library's object to one value, outermost last.
type builder struct {
	of    *fronts.Procedures
	steps []builderStep
	name  string // the last variable of the program it went through: protectedProcedure
}

// builderStep is a member of the value before it, called (call) or read.
type builderStep struct {
	name string
	call ownPlace // of no function where it is read only
}

// procedureRouter is an object made a router.
type procedureRouter struct {
	at      callKey
	members []routerMember
	parents []routerMember // the routers that hold it: value is the parent's call
	open    bool           // some of its members are not known
}

type routerMember struct {
	name  string
	value ownPlace
}

// newReading is a wrapper that reads functions in front of routes which no wiring item is of.
func (gr *Graph) newReading() *wrapper {
	return &wrapper{gr: gr, place: func(n uint32) string {
		at, err := gr.placeText(context.Background(), n)
		if err != nil {
			return ""
		}
		return at
	}, verdicts: map[refuseKey]verdict{}, raisers: map[uint32]*raiser{}, quiet: map[uint32]bool{}, until: math.MaxInt64, pass: newPassing(gr)}
}

// value is the one op that v is made by: through variables, a global written once, one imported from another module, and a function of
// the program that returns one value, whose parameters are then what the call gave it. name is the first global, or function, it went
// through: what the program calls it where v is.
func (p *procedures) value(v ownPlace) (out ownPlace, name string, ok bool) { return p.made(v, true) }

// made is value, which where into is false stops at a call of a function of the program.
func (p *procedures) made(v ownPlace, into bool) (out ownPlace, name string, ok bool) {
	for range ownDepth {
		if v.f == nil {
			return ownPlace{}, "", false
		}
		xs := valuesIn(v.f.b, v.x)
		if len(xs) != 1 {
			return ownPlace{}, "", false
		}
		v.x = xs[0]
		b := v.f.b
		k := b.Ops.Kind[v.x]
		if k == model.OpGlobalRead || k == model.OpFuncRef && b.Ops.B[v.x] == model.NoOperand {
			sym := model.SymIx(b.Ops.A[v.x])
			if w, is := p.c.pass.written(b, sym); is {
				name = cmp.Or(name, nameOfSym(b, sym))
				v = ownPlace{f: w.f, x: w.op}
				continue
			}
		}
		if k == model.OpParam && v.in != nil && model.ParamKind(b.Ops.Sub[v.x]) == model.ParamPositional {
			if args, n := callArgs(v.in.f.b, v.in.c), int(b.Ops.B[v.x]); n < len(args) {
				v = ownPlace{v.in.f, args[n], v.in.in}
				continue
			}
		}
		if g, x, is := p.c.pass.result(written{v.f, v.x}); is && into {
			name = cmp.Or(name, nameOfSym(b, calledSym(b, v.x)))
			v = ownPlace{g, x, &ownCall{v.f, v.x, v.in}}
			continue
		}
		return v, name, true
	}
	return ownPlace{}, "", false
}

// builderOf is the chain that value v ends, nil where it is none of a library's stated.
func (p *procedures) builderOf(v ownPlace, depth int) *builder {
	v, name, ok := p.value(v)
	if !ok || depth > ownDepth {
		return nil
	}
	if v.in != nil { // what it is depends on the call
		return named(p.readBuilder(v, depth), name)
	}
	k := callKey{p.c.idOf(v.f), v.x}
	if b, was := p.builders[k]; was {
		return named(b, name)
	}
	p.builders[k] = nil // a value made of itself
	p.builders[k] = p.readBuilder(v, depth)
	return named(p.builders[k], name)
}

// named is b under the name of the variable it was reached by, where that is nearer than its own.
func named(b *builder, name string) *builder {
	if b == nil || name == "" {
		return b
	}
	return &builder{of: b.of, steps: b.steps, name: name}
}

func (p *procedures) readBuilder(v ownPlace, depth int) *builder {
	b := v.f.b
	member, call := v.x, model.NoOp
	if b.Ops.Kind[v.x] == model.OpCall {
		if b.Ops.A[v.x] == model.NoOperand {
			return nil
		}
		member, call = model.OpIx(b.Ops.A[v.x]), v.x
	}
	if int(member) >= len(b.Ops.Kind) {
		return nil
	}
	var on model.Operand
	var sym model.SymIx
	switch k := b.Ops.Kind[member]; {
	case k == model.OpFieldRead:
		on, sym = b.Ops.A[member], model.SymIx(b.Ops.B[member])
	case k == model.OpFuncRef && b.Ops.B[member] != model.NoOperand:
		on, sym = b.Ops.B[member], model.SymIx(b.Ops.A[member])
	case k == model.OpFuncRef && call != model.NoOp && b.Ops.B[call] != model.NoOperand: // of a type that is known: the call has the receiver
		on, sym = b.Ops.B[call], model.SymIx(b.Ops.A[member])
	case k == model.OpGlobalRead || k == model.OpFuncRef:
		s := model.SymIx(b.Ops.A[member])
		for i := range fronts.Procedural {
			if of := &fronts.Procedural[i]; of.Maker.Name == lastName(b, s) && strings.HasPrefix(symPkg(b, s), of.Maker.Pkg) {
				return &builder{of: of}
			}
		}
		if call != model.NoOp { // what is called is a member kept in a variable: export const createRouter = t.router
			if in := p.builderOf(v.at(member), depth+1); in != nil && len(in.steps) > 0 && in.steps[len(in.steps)-1].call.f == nil {
				last := len(in.steps) - 1
				return &builder{of: in.of, steps: append(slices.Clone(in.steps[:last]), builderStep{in.steps[last].name, v}), name: in.name}
			}
		}
		return nil
	default:
		return nil
	}
	if on == model.NoOperand || int(on) >= len(b.Ops.Kind) {
		return nil
	}
	in := p.builderOf(v.at(model.OpIx(on)), depth+1)
	if in == nil {
		return nil
	}
	s := builderStep{name: lastName(b, sym)}
	if call != model.NoOp {
		s.call = v
	}
	return &builder{of: in.of, steps: append(slices.Clone(in.steps), s), name: in.name}
}

// last is the last step of b, where it is a call.
func (b *builder) last() (builderStep, bool) {
	if b == nil || len(b.steps) == 0 || b.steps[len(b.steps)-1].call.f == nil {
		return builderStep{}, false
	}
	return b.steps[len(b.steps)-1], true
}

// routes are the program's procedures, as routes.
func (p *procedures) routes() []*ownRoute {
	p.builders, p.routers = map[callKey]*builder{}, map[callKey]*procedureRouter{}
	var ends []ownPlace
	var order []callKey
	for _, f := range p.gr.fns {
		if f == nil || f.absent || p.gr.libraryNode(p.c.idOf(f)) {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall || f.b.Ops.A[i] == model.NoOperand {
				continue
			}
			args := callArgs(f.b, model.OpIx(i))
			if len(args) == 0 {
				continue
			}
			at := ownPlace{f: f, x: model.OpIx(i)}
			end := slices.ContainsFunc(fronts.Procedural, func(of fronts.Procedures) bool { _, is := of.Ends[calledName(f.b, at.x)]; return is })
			ak := f.b.Ops.Kind[source(f.b, args[0])]
			if !end && ak != model.OpConstructObject && ak != model.OpGlobalRead {
				continue // no router is made of it
			}
			b := p.builderOf(at, 0)
			s, ok := b.last()
			if !ok || s.call != at {
				continue
			}
			switch key := p.key(at); {
			case s.name == b.of.Router || s.name == b.of.Merge:
				p.routers[key] = p.router(at, key, s.name == b.of.Merge)
				order = append(order, key)
			case end:
				ends = append(ends, at)
			}
		}
	}
	names := map[callKey][]routerMember{} // a procedure → the routers it stands in, by its name there
	var out []*ownRoute
	for _, k := range order {
		for _, m := range p.routers[k].members {
			v, _, ok := p.value(m.value)
			if !ok {
				continue
			}
			up := routerMember{m.name, ownPlace{f: p.gr.fns[k.fn], x: k.op}}
			if r, is := p.routers[p.key(v)]; is {
				r.parents = append(r.parents, up)
			} else if at, _, ok := p.made(m.value, false); v.in == nil || ok && at == v {
				names[p.key(v)] = append(names[p.key(v)], up)
			} else if ok { // made by a function of the program for this member: the route is where that is called
				if b := p.builderOf(v, 0); b.ends() {
					out = append(out, p.route(at, b, []routerMember{up}))
				}
			}
		}
	}
	for _, e := range ends {
		out = append(out, p.route(e, p.builderOf(e, 0), names[p.key(e)]))
	}
	return out
}

func (p *procedures) key(v ownPlace) callKey { return callKey{p.c.idOf(v.f), v.x} }

// ends reports whether b is a procedure: its last call gives it the function that serves it.
func (b *builder) ends() bool {
	s, ok := b.last()
	if !ok {
		return false
	}
	_, is := b.of.Ends[s.name]
	return is
}

// router reads the members of the object, or of the routers, that call at makes a router of.
func (p *procedures) router(at ownPlace, key callKey, merge bool) *procedureRouter {
	r := &procedureRouter{at: key}
	for _, a := range callArgs(at.f.b, at.x) {
		if merge {
			r.members = append(r.members, routerMember{"", at.at(a)})
			continue
		}
		rd := &ownReader{Graph: p.gr, left: ownWork}
		rd.eachMember(rd.ownSource(at.at(a), 0), 0, func(name string, v ownPlace) {
			if name == spreadMember || v.f == nil {
				r.open = true
				return
			}
			r.members = append(r.members, routerMember{name, v})
		})
	}
	return r
}

// pathsOf are the names of a member of routers in, each below those of the routers that hold them.
func (p *procedures) pathsOf(in []routerMember, seen map[callKey]bool) []string {
	var out []string
	for _, m := range in {
		k := p.key(m.value)
		r := p.routers[k]
		if r == nil || seen[k] {
			continue
		}
		if len(r.parents) == 0 {
			out = append(out, m.name)
			continue
		}
		seen[k] = true
		for _, up := range p.pathsOf(r.parents, seen) {
			out = append(out, strings.Trim(up+"."+m.name, "."))
		}
		delete(seen, k)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// route is the procedure that chain b ends, which stands in routers in and is written at end.
func (p *procedures) route(end ownPlace, b *builder, in []routerMember) *ownRoute {
	s, _ := b.last()
	r := &ownRoute{call: end.f.value(uint32(end.x)), methods: []model.RequestMethod{b.of.Ends[s.name]}, handler: model.NoIndex, library: b.of.Library}
	r.paths = p.pathsOf(in, map[callKey]bool{})
	if len(r.paths) > 0 {
		r.path = r.paths[0]
	}
	rd := &ownReader{Graph: p.gr, left: ownWork}
	args := callArgs(s.call.f.b, s.call.x)
	for i := len(args) - 1; i >= 0 && r.handler == model.NoIndex; i-- {
		if h, ok := rd.functionValue(s.call.at(args[i]), 0); ok {
			r.handler = h
		}
	}
	if b.name != "" {
		r.options = append(r.options, "builder="+lastPart(b.name))
	}
	r.fronts, r.open = p.inFront(b, 0)
	return r
}

// lastPart is the last part of a dotted name.
func lastPart(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }

// inFront are the functions the calls of chain b put in front of what is built on it, in the order they run, and what is not known.
func (p *procedures) inFront(b *builder, depth int) (out []front, open []string) {
	for _, s := range b.steps {
		if s.call.f == nil || s.name != b.of.Use && !slices.Contains(b.of.Joins, s.name) {
			continue
		}
		at := p.c.place(s.call.f.value(uint32(s.call.x)))
		for _, a := range callArgs(s.call.f.b, s.call.x) {
			fs, why := p.given(s.call.at(a), at, b.of, depth)
			out, open = append(out, fs...), append(open, why...)
		}
	}
	return out, open
}

// given are the functions in front that value a stands for: one written there, one a call made a middleware of, or those of a builder
// that is joined.
func (p *procedures) given(a ownPlace, at string, of *fronts.Procedures, depth int) (out []front, open []string) {
	unknown := []string{at + ": what it puts in front is not known"}
	if depth > ownDepth {
		return nil, unknown
	}
	if in := p.builderOf(a, 0); in != nil {
		s, called := in.last()
		if called && s.name == of.Middleware {
			for _, x := range callArgs(s.call.f.b, s.call.x) {
				fs, why := p.given(s.call.at(x), at, of, depth+1)
				for i := range fs {
					fs[i].held = cmp.Or(fs[i].held, lastPart(in.name))
				}
				out, open = append(out, fs...), append(open, why...)
			}
			return out, open
		}
		return p.inFront(in, depth+1) // another builder, or a middleware with more behind it (.unstable_pipe)
	}
	v, name, ok := p.value(a)
	if !ok {
		return nil, unknown
	}
	if k := v.f.b.Ops.Kind[v.x]; k == model.OpClosure || k == model.OpFuncRef {
		for _, g := range p.c.closureOf(v.f, v.x) {
			if h := p.c.idOf(g); !p.gr.libraryNode(h) {
				out = append(out, front{fn: h, at: at, v: p.c.refuses(h, fronts.Framework{NextMember: of.Next}, fronts.Next), held: lastPart(name)})
			}
		}
		if len(out) > 0 {
			return out, nil
		}
		s := model.SymIx(v.f.b.Ops.A[v.x])
		if k == model.OpFuncRef {
			return []front{p.c.libraryFront(libraryName(symPkg(v.f.b, s), symRecv(v.f.b, s), nameOfSym(v.f.b, s)), at)}, nil
		}
	}
	return nil, unknown
}

// inOptions adds the functions in the lists that an options object of a registration holds ({ method, use: [member] }): each written
// there, in a variable, or given to a call that makes what stands in the list (createMiddleware(async (ctx) => …)). That a list of
// functions in a route's options runs before its handler is read off the form, as the route itself is.
func (p *procedures) inOptions(o ownPlace, depth int, out *[]front) {
	rd := &ownReader{Graph: p.gr, left: ownWork}
	o = rd.ownSource(o, 0)
	if o.f == nil || depth > ownDepth {
		return
	}
	b := o.f.b
	switch k := b.Ops.Kind[o.x]; {
	case k == model.OpConstructObject:
		rd.eachMember(o, 0, func(_ string, v ownPlace) { p.inOptions(v, depth+1, out) })
	case k == model.OpConstructCollection && depth > 0:
		for i := range b.Ops.Kind {
			w, ok := b.AsElemWrite(model.OpIx(i))
			if !ok || b.Ops.A[i] != model.Operand(o.x) {
				continue
			}
			p.inListAt(o.at(model.OpIx(w.Value())), p.c.place(o.f.value(uint32(w.Value()))), depth, out)
		}
	}
}

// inList adds what value el of such a list puts in front, written at place.
func (p *procedures) inList(el ownPlace, place string, out *[]front) { p.inListAt(el, place, 0, out) }

func (p *procedures) inListAt(el ownPlace, place string, depth int, out *[]front) {
	rd := &ownReader{Graph: p.gr, left: ownWork}
	if at, _, ok := p.made(el, false); ok && at.in == nil && at.f.b.Ops.Kind[at.x] == model.OpParam {
		// given to the function the route is registered in: what its one call gives it
		if calls := p.c.pass.callsOf(at.f); len(calls) == 1 {
			el = ownPlace{at.f, at.x, &ownCall{calls[0].f, calls[0].op, nil}}
		}
	}
	at := el
	if v, _, ok := p.value(el); ok { // what a function of the program makes, never what it was given for that: originCheck((ctx) => ctx.query.url)
		at = v
	}
	h, is := rd.functionValue(at, 0)
	if e := rd.ownSource(el, 0); !is && e.f != nil && e.f.b.Ops.Kind[e.x] == model.OpConstructObject {
		// what a function of the program makes of it: { run: fn }. Of several (a condition, a handler) none is told to run.
		n := 0
		rd.eachMember(e, 0, func(_ string, v ownPlace) {
			if g, fn := rd.functionValue(v, 0); fn {
				h, n = g, n+1
			}
		})
		is = n == 1
	}
	if !is {
		return
	}
	made, name, ok := p.made(el, false)
	if ok && name == "" && made.f.b.Ops.Kind[made.x] == model.OpCall {
		if _, own := p.gr.onlyCallee(made); own { // made for this route by a function of the program: referenceMiddleware(options, "cancel")
			name = nameOfSym(made.f.b, calledSym(made.f.b, made.x))
		}
	}
	name = lastPart(name)
	for m, n := made, 0; ok && m.f.b.Ops.Kind[m.x] == model.OpCall && n < ownDepth; n++ {
		// what makes it may be given a list of its own, which runs before it: createMiddleware({ use: [session] }, async (ctx) => …)
		for _, a := range callArgs(m.f.b, m.x) {
			if x := rd.ownSource(m.at(a), 0); x.f != nil && x.f.b.Ops.Kind[x.x] == model.OpConstructObject {
				p.inOptions(x, depth+1, out)
			}
		}
		g, x, is := p.c.pass.result(written{m.f, m.x})
		if !is {
			break
		}
		m, _, ok = p.made(ownPlace{g, x, &ownCall{m.f, m.x, m.in}}, false)
	}
	if h == model.NoIndex {
		*out = append(*out, front{fn: h, name: cmp.Or(name, "function"), at: place, v: verdict{refuses: model.FrontUnknown}})
		return
	}
	form := fronts.Raises
	if g := p.gr.fns[h]; g != nil && !g.absent && len(g.positions) > 1 && slices.ContainsFunc(g.positions, func(at uint32) bool { return p.c.nextLike(g.b, model.OpIx(g.params[at])) }) {
		form = fronts.Next // it is given what comes next
	}
	*out = append(*out, front{fn: h, at: place, v: p.c.refuses(h, fronts.Framework{}, form), held: name})
}
