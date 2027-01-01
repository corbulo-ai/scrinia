package memgraph

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// putHere puts item u of scope Here with what its call is written in: the innermost registration of its function whose call holds
// it; else the function whose declaration does (a parameter's default, or its annotation, runs where the function is declared). One
// that a module variable holds (CurrentUser = Annotated[User, Depends(current_user)]) is with everything that reads the variable.
func (c *wrapper) putHere(u uint32) {
	f, op := c.opAt(c.node[u])
	if c.putAt(u, f, op) {
		return
	}
	at := f.b.Ops.Site[op]
	for i, k := range f.b.Ops.Kind {
		c.gr.Stats.WrapWork.Add(1)
		if s := f.b.Ops.Site[i]; k != model.OpGlobalWrite || s.Start > at.Start || s.End < at.End {
			continue
		}
		for _, d := range c.writtenDecls(f.value(uint32(i))) {
			c.gr.Fwd.Edges(d, graphaccess.FamLink, func(e uint32) {
				c.readAt(u, c.gr.Fwd.To[e], c.gr.Fwd.Kind[e])
			})
			c.gr.Rev.Edges(d, graphaccess.FamLink, func(e uint32) {
				c.readAt(u, c.gr.Rev.To[e], c.gr.Rev.Kind[e])
			})
		}
		return
	}
	if c.putLocal(u, f, op) || c.putPassed(u, f, op) {
		return
	}
	fw := f.x.Wiring.Framework[c.node[u]-f.off[5]]
	c.loose[fw] = append(c.loose[fw], u)
}

// putLocal puts item u, whose value a local variable of f holds, with what the variable is written in where it is read.
func (c *wrapper) putLocal(u uint32, f *fnInfo, op uint32) bool {
	b := f.b
	at := b.Ops.Site[op]
	writes := map[model.Operand]int{}
	for i, k := range b.Ops.Kind {
		if k == model.OpDefine || k == model.OpAssign {
			writes[b.Ops.A[i]]++
		}
	}
	for i, k := range b.Ops.Kind {
		if s := b.Ops.Site[i]; k != model.OpDefine && k != model.OpAssign || s.Start > at.Start || s.End < at.End {
			continue
		}
		found := false
		c.unsure[u] = writes[b.Ops.A[i]] > 1 || c.reaches(f, model.NoIndex, model.NoIndex, op)
		for j, k := range b.Ops.Kind {
			c.gr.Stats.WrapWork.Add(1)
			if k == model.OpUse && b.Ops.A[j] == b.Ops.A[i] {
				found = c.putAt(u, f, uint32(j)) || c.putPassed(u, f, uint32(j)) || found
			}
		}
		return found
	}
	return false
}

// readAt puts item u with what value node n, a read of the variable that holds it, is written in.
func (c *wrapper) readAt(u, n uint32, k model.EdgeKind) {
	if k != model.EdgeVGlobalRead || c.gr.Kinds[n] != KindValue {
		return
	}
	if f, op, ok := c.gr.opOf(n); ok {
		c.putAt(u, f, op)
	}
}

// writtenDecls are the declarations global write node n writes.
func (c *wrapper) writtenDecls(n uint32) []uint32 {
	var out []uint32
	add := func(to uint32, k model.EdgeKind) {
		if declWriteKinds[k] && c.gr.Kinds[to] == KindDecl && !slices.Contains(out, to) {
			out = append(out, to)
		}
	}
	c.gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) { add(c.gr.Fwd.To[e], c.gr.Fwd.Kind[e]) })
	c.gr.Rev.Edges(n, graphaccess.FamLink, func(e uint32) { add(c.gr.Rev.To[e], c.gr.Rev.Kind[e]) })
	return out
}

// putAt puts item u with what op of f is written in; ok false when that is no registration and no function's declaration.
func (c *wrapper) putAt(u uint32, f *fnInfo, op uint32) (ok bool) {
	at := f.b.Ops.Site[op]
	best, found := uint32(0), false
	var size uint32
	for k := range f.x.Wiring.Op {
		c.gr.Stats.WrapWork.Add(1)
		kind := f.x.Wiring.Kind[k]
		if kind != model.ItemRoute && kind != model.ItemRouter && kind != model.ItemMount && kind != model.ItemGroup && kind != model.ItemWith {
			continue
		}
		o := uint32(f.x.Wiring.Op[k])
		s := f.b.Ops.Site[o]
		x, ok := c.item[f.off[5]+uint32(k)]
		if !ok || o == op || s.Start > at.Start || s.End < at.End || s == at {
			continue
		}
		if n := s.End - s.Start; !found || n < size {
			best, size, found = x, n, true
		}
	}
	put := func(m map[uint32][]uint32, k uint32) {
		if !slices.Contains(m[k], u) {
			m[k] = append(m[k], u)
		}
	}
	if found {
		// several items of one call (a route of several methods): each has it
		aw, i, _ := c.row(best)
		for k := range f.x.Wiring.Op {
			if x, ok := c.item[f.off[5]+uint32(k)]; ok && f.x.Wiring.Op[k] == aw.Op[i] && f.x.Wiring.Kind[k] != model.ItemUse {
				put(c.here, x)
			}
		}
		return true
	}
	if h, ok := c.declaredAround(f, f.value(op)); ok {
		put(c.hereIn, h)
		return true
	}
	return false
}

// declaredAround is the innermost function the program declares, other than f, on whose lines wiring node n is.
func (c *wrapper) declaredAround(f *fnInfo, n uint32) (uint32, bool) {
	path, text, _ := strings.Cut(c.place(n), ":")
	line, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return 0, false // it has no place
	}
	var spans []callableSpan
	for _, s := range c.gr.fileSpans(path) {
		c.gr.Stats.WrapWork.Add(1)
		if !s.synthetic && c.gr.fns[s.node] != f {
			spans = append(spans, s)
		}
	}
	return innermost(spans, uint32(line))
}

// handlersOf are the callables the handler of item x is known to be.
func (c *wrapper) handlersOf(x uint32) []uint32 {
	var out []uint32
	c.gr.Fwd.Edges(c.node[x], FamHandler, func(e uint32) {
		if t := c.gr.Fwd.To[e]; c.gr.Kinds[t] == KindCallable {
			out = append(out, t)
		}
	})
	sp := c.w.Handlers[x]
	return append(out, c.w.HandlerTo[sp.Off:sp.Off+sp.N]...)
}

// addFronts keeps what is in front of route x on one of its routers: what is so on each.
func (c *wrapper) addFronts(x uint32, fs []front) {
	was, again := c.fronts[x]
	if !again {
		c.fronts[x] = fs
		return
	}
	c.fronts[x] = slices.DeleteFunc(slices.Clone(was), func(f front) bool {
		return !slices.ContainsFunc(fs, func(g front) bool { return g.fn == f.fn && g.name == f.name })
	})
}

// writtenHere are the items us, written in something of the route, that certainly are; the others are stated in facts.
func (c *wrapper) writtenHere(us []uint32, facts *chainFacts) []uint32 {
	var out []uint32
	for _, u := range us {
		if c.unsure[u] {
			c.uncertain(facts, u, "in front on some of the ways the program is set up, not on all")
			continue
		}
		out = append(out, u)
	}
	return out
}

// idOf is the callable node of f.
func (c *wrapper) idOf(f *fnInfo) uint32 { return c.gr.Owner[f.block(0)] }

// noteExtractors states on the chain of a route of scope Params each parameter of its handler whose type the repository declares:
// the framework makes the value from the request by code of the type, before the handler, and that code may refuse the request. A library's type around one of the repository (Json<Body>, State<Db>) is the library's.
func (c *wrapper) noteExtractors(x uint32, facts *chainFacts) {
	gr := c.gr
	for _, h := range c.handlersOf(x) {
		f := gr.fns[h]
		if f == nil || f.absent {
			continue
		}
		for _, pos := range f.positions {
			c.gr.Stats.WrapWork.Add(1)
			t := f.b.Ops.Type[f.params[pos]]
			if t == model.NoType || int(t) >= len(f.b.Types.Kind) {
				continue
			}
			if d, ok := gr.typeByKey[f.typeKeys()[t]]; ok && d != noType && f.b.Types.Kind[t] == model.TypeNamed {
				facts.add(model.CompletenessOpen, c.place(h)+": parameter "+strconv.FormatUint(uint64(pos)+1, 10)+
					" is made from the request by code of its own type, which may refuse it before the handler; what it checks is not listed")
			}
		}
	}
}
