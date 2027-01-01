package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/pathlang"
)

// Endpoints of a library's router (fronts.EndpointRouters): the calls that make them are found by their form (own_routes.go), as a
// program has functions of its own around the library's. That they are the library's is proven by what those functions call. What the one
// router they are given to runs before them stands in its options.

// endpointRouter is the router of a program's endpoints: what runs before them, by path, and what of it is not known.
type endpointRouter struct {
	of     *fronts.EndpointRouter
	first  []front
	before []pathFront
	open   []string
}

// endpointRouters are the routers of the libraries the program has one of, by library. Of one with several it is not known which
// endpoint is on which.
func (p *procedures) endpointRouters() map[string]*endpointRouter {
	out := map[string]*endpointRouter{}
	for _, f := range p.gr.fns {
		if f == nil || f.absent || p.gr.libraryNode(p.c.idOf(f)) {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall {
				continue
			}
			s := calledSym(f.b, model.OpIx(i))
			for n := range fronts.EndpointRouters {
				of := &fronts.EndpointRouters[n]
				if lastName(f.b, s) != of.Router || !strings.HasPrefix(symPkg(f.b, s), of.Pkg) {
					continue
				}
				at := ownPlace{f: f, x: model.OpIx(i)}
				if out[of.Library] != nil {
					out[of.Library] = &endpointRouter{of: of, open: []string{p.c.place(f.value(uint32(i))) + ": one of several routers: which of them has this endpoint is not read, nor what it runs first"}}
					continue
				}
				out[of.Library] = p.endpointRouter(at, of)
			}
		}
	}
	return out
}

func (p *procedures) endpointRouter(at ownPlace, of *fronts.EndpointRouter) *endpointRouter {
	r := &endpointRouter{of: of}
	here := p.c.place(at.f.value(uint32(at.x)))
	args := callArgs(at.f.b, at.x)
	if len(args) == 0 {
		return r
	}
	rd := &ownReader{Graph: p.gr, left: ownWork}
	if o := rd.ownSource(at.at(args[0]), 0); o.f == nil || o.f.b.Ops.Kind[o.x] != model.OpConstructObject {
		r.open = append(r.open, here+": the router is given what the program makes of its endpoints; what that puts before them (a hook) is not read")
	}
	if len(args) < 2 {
		return r
	}
	rd.left = ownWork
	o := rd.ownSource(at.at(args[1]), 0)
	if o.f == nil || o.f.b.Ops.Kind[o.x] != model.OpConstructObject {
		r.open = append(r.open, here+": the options of the router are not read")
		return r
	}
	if v, ok := rd.ownMember(o, of.First, 0); ok {
		place := p.c.place(v.f.value(uint32(v.x)))
		if h, is := rd.functionValue(v, 0); is && h != model.NoIndex {
			r.first = append(r.first, front{fn: h, at: place, held: of.First, v: p.c.refuses(h, fronts.Framework{}, fronts.Responds)})
		} else {
			r.open = append(r.open, place+": what the router runs first is not read")
		}
	}
	list, ok := rd.ownMember(o, of.Before, 0)
	if !ok {
		return r
	}
	if list = rd.ownSource(list, 0); list.f == nil || list.f.b.Ops.Kind[list.x] != model.OpConstructCollection {
		r.open = append(r.open, here+": its "+of.Before+" is not read")
		return r
	}
	b := list.f.b
	for i := range b.Ops.Kind {
		if b.Ops.Kind[i] == model.OpCopyElems && b.Ops.A[i] == model.Operand(list.x) {
			r.open = append(r.open, p.c.place(list.f.value(uint32(i)))+": more that is put into its "+of.Before+" from elsewhere is not read: for which paths it runs, and what it does")
			continue
		}
		w, ok := b.AsElemWrite(model.OpIx(i))
		if !ok || b.Ops.A[i] != model.Operand(list.x) {
			continue
		}
		rd.left = ownWork
		place := p.c.place(list.f.value(uint32(w.Value())))
		e := rd.ownSource(list.at(model.OpIx(w.Value())), 0)
		if e.f == nil {
			r.open = append(r.open, place+": an element of its "+of.Before+" is not read")
			continue
		}
		one := pathFront{file: place, always: pathlang.Union(), asking: pathlang.Union()}
		if v, ok := rd.ownMember(e, of.Path, 0); ok {
			if t, constant := rd.ownText(v, 0); constant {
				if l, ok := pathlang.Wildcards(t); ok {
					one.always = l
				} else {
					one.unread = place + ": the path " + t + " is not read"
				}
			} else {
				one.unread = place + ": a path that is no constant is not read"
			}
		}
		if v, ok := rd.ownMember(e, of.Function, 0); ok {
			p.inList(v, place, &one.fronts)
		}
		if len(one.fronts) == 0 {
			one.open = []string{place + ": what its " + of.Before + " runs is not read"}
		}
		r.before = append(r.before, one)
	}
	return r
}

// onto puts before route r what the router runs before it.
func (e *endpointRouter) onto(r *ownRoute) {
	own := r.fronts
	r.library, r.fronts, r.open = e.of.Library, slices.Clone(e.first), slices.Clone(e.open)
	for i := range e.before {
		one := &ownRoute{path: r.path}
		e.before[i].onto(one)
		r.fronts, r.open, r.left = append(r.fronts, one.fronts...), append(r.open, one.open...), append(r.left, one.left...)
	}
	r.fronts = append(r.fronts, own...)
}

// libraryOf is the library of fronts.EndpointRouters that function h makes an endpoint with: itself, or by a function or a variable of
// the program that it calls; "" for none.
func (p *procedures) libraryOf(h uint32, seen map[uint32]bool) string {
	f := p.gr.fns[h]
	if f == nil || f.absent || seen[h] || len(seen) > ownDepth {
		return ""
	}
	seen[h] = true
	for i, k := range f.b.Ops.Kind {
		if k != model.OpCall {
			continue
		}
		if l := p.makes(ownPlace{f: f, x: model.OpIx(i)}, 0); l != "" {
			return l
		}
		for _, t := range p.c.calleesOf(f, model.OpIx(i)) {
			if p.gr.libraryNode(t) {
				continue
			}
			if l := p.libraryOf(t, seen); l != "" {
				return l
			}
		}
	}
	return ""
}

// makes is the library whose function call c is of, by its name, a member of it, or a variable that holds what one of these gave.
func (p *procedures) makes(c ownPlace, depth int) string {
	b := c.f.b
	x := b.Ops.A[c.x]
	if x == model.NoOperand || int(x) >= len(b.Ops.Kind) || depth > ownDepth {
		return ""
	}
	is := func(s model.SymIx) string {
		for _, of := range fronts.EndpointRouters {
			if s != model.NoSym && strings.HasPrefix(symPkg(b, s), of.Pkg) && (lastName(b, s) == of.Endpoint || strings.HasPrefix(symRecv(b, s), of.Endpoint) || strings.HasSuffix(symRecv(b, s), of.Endpoint)) {
				return of.Library
			}
		}
		return ""
	}
	if l := is(calledSym(b, c.x)); l != "" {
		return l
	}
	if r := b.Ops.B[c.x]; r != model.NoOperand && int(r) < len(b.Ops.Kind) && (b.Ops.Kind[r] == model.OpGlobalRead || b.Ops.Kind[r] == model.OpFuncRef) { // createEndpoint.create(…)
		if l := is(model.SymIx(b.Ops.A[r])); l != "" {
			return l
		}
	}
	if v, _, ok := p.made(c.at(model.OpIx(x)), false); ok && v != c && v.f.b.Ops.Kind[v.x] == model.OpCall { // const make = createEndpoint.create(…)
		return p.makes(v, depth+1)
	}
	return ""
}
