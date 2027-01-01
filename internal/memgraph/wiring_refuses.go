package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Whether a function in front of a route can refuse the request, read off its own flow: a middleware that only logs is in front of
// a route as a check is, and is none.

// verdict is whether a function refuses, and where.
type verdict struct {
	refuses model.FrontRefuses
	at      []string // the places where it does, or where that is not known
}

type refuseKey struct {
	fn   uint32
	form fronts.Form
}

// refuses is the verdict of function h of form form, once for each.
func (c *wrapper) refuses(h uint32, fw fronts.Framework, form fronts.Form) verdict {
	k := refuseKey{h, form}
	if v, ok := c.verdicts[k]; ok {
		return v
	}
	c.verdicts[k] = verdict{refuses: model.FrontUnknown} // a recursion decides nothing
	v := c.refusesOf(h, fw, form)
	if c.spent() {
		v = verdict{refuses: model.FrontUnknown}
	}
	slices.Sort(v.at)
	v.at = slices.Compact(v.at)
	c.verdicts[k] = v
	return v
}

func (c *wrapper) refusesOf(h uint32, fw fronts.Framework, form fronts.Form) verdict {
	f := c.gr.fns[h]
	if f == nil || f.absent {
		return verdict{refuses: model.FrontUnknown}
	}
	var at []string
	if !fw.Unwinds {
		at = c.raisedAt(h)
	}
	unknown := []string{}
	if form == fronts.Next {
		a, u := c.endsBeforeNext(f, fw)
		at, unknown = append(at, a...), append(unknown, u...)
	}
	if form == fronts.Abort || form == fronts.Answers {
		at = append(at, c.answersAt(f, fw, form)...)
	}
	if form == fronts.Responds {
		a, u := c.respondsAt(h, fw, map[uint32]bool{})
		at, unknown = append(at, a...), append(unknown, u...)
	}
	if form == fronts.Returns || form == fronts.Truth {
		a, u := c.returnsAt(f, form)
		at, unknown = append(at, a...), append(unknown, u...)
	}
	if len(at) == 0 && len(unknown) == 0 && !(fw.Unwinds && form == fronts.Next) {
		unknown = c.handsOn(f, fw, map[*fnInfo]bool{})
	}
	switch {
	case len(at) > 0:
		return verdict{model.FrontYes, at}
	case len(unknown) > 0:
		return verdict{model.FrontUnknown, unknown}
	}
	return verdict{refuses: model.FrontNo}
}

// raiser is what one function has to do with a raise, read once: whether it raises itself, and its calls that let one of what they run out.
type raiser struct {
	own   []model.BlockIx
	calls []raisingCall
}

type raisingCall struct {
	op uint32
	to []uint32
}

// raiserOf is function h as one that raises; nil for one that is not read, or is a library's.
func (c *wrapper) raiserOf(h uint32) *raiser {
	if r, ok := c.raisers[h]; ok {
		return r
	}
	c.raisers[h] = nil
	f := c.gr.fns[h]
	if f == nil || f.absent || c.gr.libraryNode(h) {
		return nil
	}
	r := &raiser{}
	again := raisedAgain(f.b)
	for _, b := range f.raisesOut() {
		if !again[b] {
			r.own = append(r.own, b)
		}
	}
	r.own = append(r.own, rejects(f)...)
	c.raisers[h] = r
	if f.d.Head.Status != model.DeriveComplete {
		return r
	}
	rr := newRaiseRoutes(f, opBlocksOf(f.b))
	for i, k := range f.b.Ops.Kind {
		c.gr.Stats.WrapWork.Add(1)
		if k != model.OpCall || rr.opBlock[i] == model.NoIndex {
			continue
		}
		if _, _, protected := rr.at(uint32(i)); protected {
			// what an async function catches of its whole body it only turns into its promise's rejection
			if t := derive.CatcherOf(f.b, int(rr.opBlock[i])); t < 0 || !rejectsAt(f.b, uint32(t)) {
				continue
			}
		}
		if to := c.runsAt(f, model.OpIx(i)); len(to) > 0 {
			r.calls = append(r.calls, raisingCall{uint32(i), to})
		}
	}
	return r
}

// raisedAt are the places of function h where a raise of its own, or of a function of the repository it calls, leaves it.
func (c *wrapper) raisedAt(h uint32) []string {
	r := c.raiserOf(h)
	if r == nil {
		return nil
	}
	f := c.gr.fns[h]
	var out []string
	for _, b := range r.own {
		out = append(out, c.place(f.block(b)))
	}
	none := map[uint32]bool{}
	for _, call := range r.calls {
		if slices.ContainsFunc(call.to, func(t uint32) bool { return c.raisesWithout(t, h, none) }) {
			out = append(out, c.place(f.value(call.op)))
		}
	}
	return out
}

// raisesWithout reports whether a raise leaves function t, its own or one of what it calls, other than by way of h, which asks: what h
// raises itself is told of h. none are the functions found to raise nothing so, for all questions of one h; c.quiet those that raise
// nothing by any way, for every h. Each function is looked at once, whatever the number of ways that lead to it.
func (c *wrapper) raisesWithout(t, h uint32, none map[uint32]bool) bool {
	seen, met := map[uint32]bool{t: true}, t == h
	for todo := []uint32{t}; len(todo) > 0 && !c.spent(); {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		c.gr.Stats.WrapWork.Add(1)
		if n == h || none[n] || c.quiet[n] {
			met = met || n == h || none[n] && !c.quiet[n]
			continue
		}
		r := c.raiserOf(n)
		if r == nil {
			continue
		}
		if len(r.own) > 0 {
			return true
		}
		for _, call := range r.calls {
			for _, m := range call.to {
				c.gr.Stats.WrapWork.Add(1)
				if !seen[m] {
					seen[m] = true
					todo = append(todo, m)
				}
			}
		}
	}
	if c.over {
		return false
	}
	for n := range seen {
		if none[n] = true; !met {
			c.quiet[n] = true
		}
	}
	return false
}

// raisedAgain are the blocks where what no handler of a try statement names leaves it: written nowhere, and no answer of the program's.
func raisedAgain(b *model.Body) map[model.BlockIx]bool {
	again := map[model.BlockIx]bool{}
	for h := range b.Blocks.Exit {
		if to, _, ok := otherClass(b, model.BlockIx(h)); ok && b.Blocks.Exit[to] == model.ExitPanic {
			again[to] = true
		}
	}
	return again
}

// otherClass is where block h, a handler's test of the class raised, goes for one of another class, and the class it names.
func otherClass(b *model.Body, h model.BlockIx) (to model.BlockIx, class string, ok bool) {
	if int(h) >= len(b.Blocks.Exit) || !classTested(b, h) || b.Blocks.Succs[h].N != 2 {
		return 0, "", false
	}
	to = model.BlockIx(b.Succs.To[b.Blocks.Succs[h].Off+1])
	for range b.Blocks.Exit { // over blocks that only lead on
		if int(to) >= len(b.Blocks.Exit) || b.Blocks.Exit[to] != model.ExitJump || b.Blocks.Ops[to].N != 0 || b.Blocks.Succs[to].N != 1 {
			break
		}
		to = model.BlockIx(b.Succs.To[b.Blocks.Succs[to].Off])
	}
	test, _ := b.AsTypeAssert(model.OpIx(b.Operands[b.Blocks.Args[h].Off]))
	for t, n := test.Asserted(), 0; class == "" && t != model.NoType && int(t) < len(b.Types.Kind) && n < 4; t, n = b.Types.Elem[t], n+1 {
		class = lastName(b, b.Types.Sym[t])
	}
	return to, class, int(to) < len(b.Blocks.Exit)
}

// letsThrough reports whether the handlers from block h on leave some usual exception uncaught: except ValueError, not except Exception.
func letsThrough(b *model.Body, h model.BlockIx) bool {
	for range b.Blocks.Exit {
		to, class, ok := otherClass(b, h)
		if !ok {
			return int(h) < len(b.Blocks.Exit) && b.Blocks.Exit[h] == model.ExitPanic && raisedAgain(b)[h]
		}
		if slices.Contains(fronts.Widest, class) {
			return false
		}
		h = to
	}
	return false
}

// rejects are the blocks of f that raise where the language turns what leaves the function into the rejection of what it returned
// (an async function: the raise runs into a block that calls Promise.reject).
func rejects(f *fnInfo) []model.BlockIx {
	b := f.b
	var out []model.BlockIx
	e := &f.d.Edges
	for i, k := range e.Kind {
		if from := e.From[i]; k == model.EdgeCPanic && int(from) < len(b.Blocks.Exit) && b.Blocks.Exit[from] == model.ExitPanic && e.To[i] != model.NoIndex && rejectsAt(b, e.To[i]) {
			out = append(out, model.BlockIx(from))
		}
	}
	return out
}

// rejectsAt reports whether block blk of b calls Promise.reject.
func rejectsAt(b *model.Body, blk uint32) bool {
	if int(blk) >= len(b.Blocks.Ops) {
		return false
	}
	sp := b.Blocks.Ops[blk]
	for i := sp.Off; i < sp.Off+sp.N; i++ {
		if b.Ops.Kind[i] == model.OpCall {
			if s := calledSym(b, model.OpIx(i)); lastName(b, s) == "reject" && symRecv(b, s) == "PromiseConstructor" {
				return true
			}
		}
	}
	return false
}

// calleesOf are the functions call i of f runs, by its stored rows: of a method each that may run, and the library's function it names.
func (c *wrapper) calleesOf(f *fnInfo, i model.OpIx) []uint32 {
	var out []uint32
	add := func(t uint32) {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	n := f.value(uint32(i))
	c.gr.callTargetsOf(n, add)
	if len(out) > 0 {
		return out
	}
	c.gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if t := c.gr.Fwd.To[e]; callKinds[c.gr.Fwd.Kind[e]] && c.gr.Kinds[t] == KindCallable {
			add(t)
		}
	})
	return out
}

// runsAt are the functions call i of f runs: by its stored rows, a function written in f that a variable holds (const check = (u) => …;
// check(url)), or what the function called to make the callee returns (verifyAuth(modes)(req, res, done)).
func (c *wrapper) runsAt(f *fnInfo, i model.OpIx) []uint32 {
	if out := c.calleesOf(f, i); len(out) > 0 {
		return out
	}
	x := f.b.Ops.A[i]
	if f.b.Ops.Kind[i] != model.OpCall || x == model.NoOperand || int(x) >= len(f.b.Ops.Kind) {
		return nil
	}
	var out []uint32
	for _, y := range valuesIn(f.b, model.OpIx(x)) {
		if k := f.b.Ops.Kind[y]; k == model.OpClosure || k == model.OpFuncRef {
			for _, g := range c.closureOf(f, y) {
				if h := c.idOf(g); !slices.Contains(out, h) {
					out = append(out, h)
				}
			}
			continue
		}
		if f.b.Ops.Kind[y] != model.OpCall || y >= i {
			continue
		}
		for _, t := range c.calleesOf(f, y) {
			g := c.gr.fns[t]
			if g == nil || g.absent || c.gr.libraryNode(t) {
				continue
			}
			for _, m := range c.returnedClosures(g) {
				out = append(out, c.idOf(m))
			}
		}
	}
	return out
}

// handsOn are the calls of f, and of the functions written in it, by which it gives the request, or something of it, to code that is
// not read and that may raise, where nothing of f catches it: jwt.decode(token), req.jwtVerify(). One that logs, a language's own
// library and a method of the request's own package are none.
func (c *wrapper) handsOn(f *fnInfo, fw fronts.Framework, on map[*fnInfo]bool) []string {
	if on[f] || c.spent() {
		return nil
	}
	on[f] = true
	var out []string
	for _, g := range c.inner(f) {
		pass, _, _ := c.passing(g, fw)
		b := g.b
		blocks := opBlocksOf(b)
		for i, k := range b.Ops.Kind {
			op := model.OpIx(i)
			if k != model.OpCall && k != model.OpOpaqueCall || pass[uint32(i)] || blocks[i] == model.NoIndex ||
				slices.Contains(c.gr.labels[g.value(uint32(i))], model.LabelLog) {
				continue
			}
			c.gr.Stats.WrapWork.Add(1)
			read, unread := false, false // a function of the program: it may give it on in its turn
			for _, t := range c.runsAt(g, op) {
				if h := c.gr.fns[t]; h != nil && !h.absent && !c.gr.libraryNode(t) {
					read, unread = true, unread || len(c.handsOn(h, fw, on)) > 0
				}
			}
			if read && !unread {
				continue
			}
			s, given, declared := model.NoSym, callArgs(b, op), true
			if k == model.OpCall {
				s = calledSym(b, op)
				if x := b.Ops.A[i]; x != model.NoOperand && int(x) < len(b.Ops.Kind) {
					// the package itself declares it: another adds its own to the same type (req.jwtVerify)
					t := b.Ops.Type[x]
					declared = t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] != model.TypeUnresolved
				}
			} else {
				s = b.Opaques.Sym[b.Ops.A[i]]
			}
			if r := b.Ops.B[i]; r != model.NoOperand && int(r) < len(b.Ops.Kind) {
				given = append(given, model.OpIx(r))
			}
			pkg := symPkg(b, s)
			if !read && standardPkg(pkg) || !read && pkg == "" && slices.Contains(fronts.Plain, lastName(b, s)) {
				continue
			}
			if t := derive.CatcherOf(b, int(blocks[i])); t >= 0 && !rejectsAt(b, uint32(t)) && !letsThrough(b, model.BlockIx(t)) {
				continue // it is caught: what the handler does is read
			}
			for _, v := range given {
				if t, is := c.ofRequest(b, v); is && (read || t == "" || t != pkg || !declared) {
					out = append(out, c.place(g.value(uint32(i))))
					break
				}
			}
		}
	}
	return out
}

// ofRequest reports whether value v of b is, or was made of, what its function was given, and the package of the type of that.
func (c *wrapper) ofRequest(b *model.Body, v model.OpIx) (pkg string, is bool) {
	seen := map[model.OpIx]bool{}
	for todo := []model.OpIx{v}; len(todo) > 0; {
		x := todo[0]
		todo = todo[1:]
		if int(x) >= len(b.Ops.Kind) || seen[x] {
			continue
		}
		seen[x] = true
		c.gr.Stats.WrapWork.Add(1)
		if t, is := givenType(b, x); is && !c.nextLike(b, x) {
			return t, true
		}
		switch k := b.Ops.Kind[x]; {
		case k == model.OpFieldRead || k == model.OpConvert || k == model.OpAwait || k == model.OpExtract:
			todo = append(todo, model.OpIx(b.Ops.A[x]))
		case k == model.OpElemRead || k == model.OpOperator:
			todo = append(todo, model.OpIx(b.Ops.A[x]), model.OpIx(b.Ops.B[x]))
		case k == model.OpCall || k == model.OpOpaqueCall:
			if r := b.Ops.B[x]; r != model.NoOperand {
				todo = append(todo, model.OpIx(r))
			}
			todo = append(todo, callArgs(b, x)...)
		case k == model.OpUse || k == model.OpMerge:
			todo = append(todo, valuesIn(b, x)...)
		}
	}
	return "", false
}

// standardPkg reports whether pkg is a language's own library, whose functions refuse no request.
func standardPkg(pkg string) bool {
	if pkg == "globalThis" || strings.HasPrefix(pkg, "node:") || pkg == "core" || pkg == "alloc" || pkg == "std" || pkg == "py:builtins" {
		return true
	}
	first, _, _ := strings.Cut(pkg, "/")
	return pkg != "" && !strings.ContainsAny(first, ".:") && !strings.Contains(pkg, "-") && pkg != "python" && strings.ToLower(pkg) == pkg && goStandard[first]
}

// goStandard are the first parts of the paths of Go's own packages a middleware uses.
var goStandard = map[string]bool{"bufio": true, "bytes": true, "context": true, "crypto": true, "encoding": true, "errors": true,
	"fmt": true, "hash": true, "io": true, "log": true, "maps": true, "math": true, "mime": true, "net": true, "os": true, "path": true,
	"reflect": true, "regexp": true, "runtime": true, "slices": true, "sort": true, "strconv": true, "strings": true, "sync": true, "time": true, "unicode": true}

// givenType reports whether value v of b is what its function was given itself, no part of it, and the package of its type.
func givenType(b *model.Body, v model.OpIx) (pkg string, is bool) {
	for _, x := range valuesIn(b, v) {
		if k := b.Ops.Kind[x]; k != model.OpParam && k != model.OpCaptureIn {
			continue
		}
		for t, n := b.Ops.Type[x], 0; t != model.NoType && int(t) < len(b.Types.Kind) && n < 4; t, n = b.Types.Elem[t], n+1 {
			if s := b.Types.Sym[t]; s != model.NoSym {
				return symPkg(b, s), true
			}
		}
		return "", true
	}
	return "", false
}

// inner are the functions the request runs of middleware f: those it makes and returns (func(next) { return func(w, r) {…} }), or f.
func (c *wrapper) inner(f *fnInfo) []*fnInfo {
	var out []*fnInfo
	seen := map[*fnInfo]bool{f: true}
	for todo := []*fnInfo{f}; len(todo) > 0; {
		g := todo[0]
		todo = todo[1:]
		var made []*fnInfo
		if !c.goesOn(g) { // one that calls the next itself is what runs: a function in what it returns is a helper's
			made = c.returnedClosures(g)
		}
		if len(made) == 0 {
			out = append(out, g)
		}
		for _, m := range made {
			if !seen[m] {
				seen[m] = true
				todo = append(todo, m)
			}
		}
	}
	return out
}

// returnedClosures are the functions written in g that it returns, itself or in a conversion or a call (http.HandlerFunc(f), wraps(h)(f)),
// or those that the function of the program it calls for its result returns (return around(f, log=True)). Each once, in the order they are
// come to.
//
// Every function is read once: what it returns is kept. Functions that call one another for their results return the same, all that any of
// them does, and are settled together (Tarjan's components): each by itself, read anew from every caller, takes time without end in a
// program whose calls go through interfaces with many implementations.
func (c *wrapper) returnedClosures(g *fnInfo) []*fnInfo {
	if r := c.returns[g]; r != nil && r.settled {
		return r.out
	}
	return c.returnsOf(g).out
}

// returns is what a function returns (returnedClosures): index and low are those of its component while that is being settled.
type returns struct {
	out        []*fnInfo
	index, low int
	settled    bool
}

// returnsOf reads function g, and settles its component where g is the first of it.
func (c *wrapper) returnsOf(g *fnInfo) *returns {
	r := &returns{index: len(c.returns)}
	r.low = r.index
	if c.returns == nil {
		c.returns = map[*fnInfo]*returns{}
	}
	c.returns[g] = r
	c.returning = append(c.returning, g)
	at := len(c.returning) - 1
	r.out = eachOnce(c.returnedBy(g, r))
	if r.low != r.index {
		return r
	}
	of := slices.Clone(c.returning[at:])
	c.returning = c.returning[:at]
	if len(of) > 1 {
		var all []*fnInfo
		for _, h := range of {
			all = append(all, c.returns[h].out...)
		}
		all = eachOnce(all)
		for _, h := range of {
			c.returns[h].out = all
		}
	}
	for _, h := range of {
		c.returns[h].settled = true
	}
	return r
}

func eachOnce(fs []*fnInfo) []*fnInfo {
	seen := make(map[*fnInfo]bool, len(fs))
	return slices.DeleteFunc(fs, func(f *fnInfo) bool {
		was := seen[f]
		seen[f] = true
		return was
	})
}

// returnedBy reads the body of g for returnsOf.
func (c *wrapper) returnedBy(g *fnInfo, r *returns) []*fnInfo {
	b := g.b
	var out []*fnInfo
	seen := map[model.OpIx]bool{}
	var from func(v model.OpIx)
	from = func(v model.OpIx) {
		for _, x := range valuesIn(b, v) {
			c.gr.Stats.WrapWork.Add(1)
			if seen[x] {
				continue
			}
			seen[x] = true
			switch k := b.Ops.Kind[x]; {
			case k == model.OpClosure || k == model.OpFuncRef:
				c.gr.Fwd.Edges(g.value(uint32(x)), graphaccess.FamLink, func(e uint32) {
					t := c.gr.Fwd.To[e]
					if c.gr.Kinds[t] == KindCallable && c.gr.fns[t] != nil && !c.gr.fns[t].absent && !c.gr.libraryNode(t) && (k == model.OpClosure || c.writtenIn(t, g)) {
						out = append(out, c.gr.fns[t])
					}
				})
			case k == model.OpCall:
				// what a function of the program makes of its arguments is what it returns, not what it was given
				had := len(out)
				for _, t := range c.calleesOf(g, x) {
					h := c.gr.fns[t]
					if h == nil || h.absent || c.gr.libraryNode(t) {
						continue
					}
					of := c.returns[h]
					if of == nil {
						of = c.returnsOf(h)
					}
					if !of.settled {
						r.low = min(r.low, of.low)
					}
					out = append(out, of.out...)
				}
				if len(out) > had {
					continue
				}
				for _, a := range callArgs(b, x) {
					from(a)
				}
			}
		}
	}
	for blk, e := range b.Blocks.Exit {
		if e != model.ExitReturn {
			continue
		}
		sp := b.Blocks.Args[blk]
		for _, v := range b.Operands[sp.Off : sp.Off+sp.N] {
			if int(v) < len(b.Ops.Kind) {
				from(model.OpIx(v))
			}
		}
	}
	return out
}

// writtenIn reports whether function t is written inside g (Python's def in a def is a function reference there).
func (c *wrapper) writtenIn(t uint32, g *fnInfo) bool {
	return c.idOf(g) != t && strings.HasPrefix(c.gr.keys[t], c.gr.keys[c.idOf(g)]+"#")
}

// valuesIn are the ops value v of b can be, seen through conversions, locals and merges.
func valuesIn(b *model.Body, v model.OpIx) []model.OpIx {
	var out []model.OpIx
	seen := map[model.OpIx]bool{}
	for todo := []model.OpIx{v}; len(todo) > 0; {
		x := todo[0]
		todo = todo[1:]
		if int(x) >= len(b.Ops.Kind) || seen[x] {
			continue
		}
		seen[x] = true
		switch k := b.Ops.Kind[x]; {
		case k == model.OpConvert:
			todo = append(todo, model.OpIx(b.Ops.A[x]))
		case k == model.OpMerge:
			sp := b.Ops.Extra[x]
			for n, o := range b.Operands[sp.Off : sp.Off+sp.N] { // pairs: the block it comes from, the value
				if n%2 == 1 {
					todo = append(todo, model.OpIx(o))
				}
			}
		case k == model.OpUse:
			given := false
			for i, d := range b.Ops.Kind {
				if (d == model.OpDefine || d == model.OpAssign) && b.Ops.A[i] == b.Ops.A[x] {
					todo, given = append(todo, model.OpIx(b.Ops.B[i])), true
				}
				if (d == model.OpParam || d == model.OpCaptureIn) && b.Ops.A[i] == b.Ops.A[x] {
					todo, given = append(todo, model.OpIx(i)), true
				}
			}
			if !given {
				out = append(out, x)
			}
		default:
			out = append(out, x)
		}
	}
	return out
}

// wasGiven reports whether value v of b is what the function was given: a parameter, a variable of the function around it, or the
// attribute a class keeps what comes next in.
func wasGiven(b *model.Body, v model.Operand) bool {
	if v == model.NoOperand || int(v) >= len(b.Ops.Kind) {
		return false
	}
	for _, x := range valuesIn(b, model.OpIx(v)) {
		switch k := b.Ops.Kind[x]; {
		case k == model.OpParam || k == model.OpCaptureIn:
			return true
		case k == model.OpFieldRead:
			if slices.Contains(fronts.PassFields, lastName(b, model.SymIx(b.Ops.B[x]))) {
				return true
			}
		case k == model.OpFuncRef:
			if slices.Contains(fronts.PassFields, lastName(b, model.SymIx(b.Ops.A[x]))) {
				return true
			}
		}
	}
	return false
}

func nameOfSym(b *model.Body, s model.SymIx) string {
	if s == model.NoSym || int(s) >= len(b.Syms.Name) || b.Syms.Name[s] == model.NoStr {
		return ""
	}
	return b.Strings.At(b.Syms.Name[s])
}

// lastName is a symbol's name without what it is a member of.
func lastName(b *model.Body, s model.SymIx) string {
	n := nameOfSym(b, s)
	return n[strings.LastIndexByte(n, '.')+1:]
}

// symPkg is the package of symbol s as the catalogue names it: a held library's file by its package or module.
func symPkg(b *model.Body, s model.SymIx) string { return catalogued(filePkg(b, s)) }

// catalogued is a held library's file as the catalogue names the package: @lib/npm/@nestjs/core@7.0.5/index.d.ts is npm:@nestjs/core,
// @lib/pypi/starlette@1.6.0/starlette/routing.py is py:starlette.routing; anything else is itself.
func catalogued(pkg string) string {
	rest, ok := strings.CutPrefix(pkg, "@lib/")
	if !ok {
		return pkg
	}
	eco, rest, _ := strings.Cut(rest, "/")
	at := strings.Index(rest[min(1, len(rest)):], "@") + 1 // not the one a scope starts with
	if at <= 0 {
		return pkg
	}
	name, file := rest[:at], ""
	if _, f, ok := strings.Cut(rest[at:], "/"); ok {
		file = f
	}
	switch eco {
	case "npm":
		return "npm:" + name
	case "pypi":
		file, _, _ = strings.Cut(file, ".py")
		file = strings.TrimPrefix(strings.TrimSuffix(file, "/__init__"), "src/")
		return "py:" + strings.ReplaceAll(file, "/", ".")
	}
	return pkg
}

func filePkg(b *model.Body, s model.SymIx) string {
	if s == model.NoSym || int(s) >= len(b.Syms.Pkg) || b.Syms.Pkg[s] == model.NoStr {
		return ""
	}
	return b.Strings.At(b.Syms.Pkg[s])
}

// calledSym is the symbol call c names (NoSym: none).
func calledSym(b *model.Body, c model.OpIx) model.SymIx {
	x := b.Ops.A[c]
	if x == model.NoOperand || int(x) >= len(b.Ops.Kind) {
		return model.NoSym
	}
	if k := b.Ops.Kind[x]; k == model.OpFuncRef {
		return model.SymIx(b.Ops.A[x])
	} else if k == model.OpFieldRead {
		return model.SymIx(b.Ops.B[x])
	}
	return model.NoSym
}

// opaqueCallee is the value an opaque call calls.
func opaqueCallee(b *model.Body, c model.OpIx) model.Operand {
	if v := b.Ops.B[c]; v != model.NoOperand {
		return v
	}
	if sp := b.Ops.Extra[c]; sp.N > 0 {
		return b.Operands[sp.Off]
	}
	return model.NoOperand
}

// passing are the calls of g by which the request goes on; handed those that give what comes next to another function, by what is
// known of that: the request goes on inside it, or is refused there, or that is not known.
func (c *wrapper) passing(g *fnInfo, fw fronts.Framework) (pass map[uint32]bool, refused, open []string) {
	b := g.b
	pass = map[uint32]bool{}
	own := ""
	if k := c.gr.keys[c.idOf(g)]; !strings.ContainsAny(k, "#") {
		own = k[strings.LastIndexByte(k, '.')+1:]
	}
	for i, k := range b.Ops.Kind {
		c.gr.Stats.WrapWork.Add(1)
		op := model.OpIx(i)
		if k == model.OpOpaqueCall {
			// a call whose callee has no type: self.get_response(request)
			// or the method of the class it extends that it stands in front of: super().dispatch(request)
			if fw.Rules != nil && slices.Contains(fw.Rules.Passes, lastName(b, b.Opaques.Sym[b.Ops.A[i]])) {
				pass[uint32(i)] = true
				continue
			}
			if v := opaqueCallee(b, op); wasGiven(b, v) && b.Opaques.Sym[b.Ops.A[i]] == model.NoSym || own != "" && lastName(b, b.Opaques.Sym[b.Ops.A[i]]) == own {
				pass[uint32(i)] = true
			}
			continue
		}
		if k != model.OpCall {
			continue
		}
		s := calledSym(b, op)
		if wasGiven(b, b.Ops.A[i]) || memberGiven(b, b.Ops.A[i], fw.NextMember) || fw.Inside && ofMaking(b, b.Ops.A[i]) || own != "" && lastName(b, s) == own && b.Ops.B[i] != model.NoOperand && !slices.Contains(c.calleesOf(g, op), c.idOf(g)) || isPass(b, s) {
			if args := callArgs(b, op); fw.ErrorNext && len(args) == 1 && wasGiven(b, b.Ops.A[i]) {
				refused = append(refused, c.place(g.value(uint32(i)))) // next(err)
			}
			pass[uint32(i)] = true
			continue
		}
		for n, a := range callArgs(b, op) {
			for _, x := range valuesIn(b, a) {
				ak := b.Ops.Kind[x]
				if ak == model.OpClosure {
					// a function that goes on, given to a call: jwt.verify(token, key, (err) => { …; next() })
					for _, t := range c.closureOf(g, x) {
						if p, r, o := c.passing(t, fw); len(p) > 0 {
							pass[uint32(i)] = true
							refused, open = append(refused, r...), append(open, o...)
							refused = append(refused, c.returnsWithout(t, p)...)
						}
					}
				}
				if (ak == model.OpParam || ak == model.OpCaptureIn) && c.nextLike(b, x) {
					// what comes next is given to another function: next, handler
					pass[uint32(i)] = true
					ts := c.calleesOf(g, op)
					for _, t := range ts {
						if v := c.refuses(t, fw, fronts.Next); v.refuses == model.FrontYes {
							refused = append(refused, c.place(g.value(uint32(i))))
						} else if v.refuses == model.FrontUnknown {
							open = append(open, c.place(g.value(uint32(i))))
						}
					}
					if len(ts) == 0 {
						open = append(open, c.place(g.value(uint32(i))))
					}
					_ = n
				}
			}
		}
	}
	return pass, refused, open
}

// memberGiven reports whether operand v of b is member name of what the function was given: opts.next, ({ next }) => next. "" is none.
func memberGiven(b *model.Body, v model.Operand, name string) bool {
	if name == "" || v == model.NoOperand || int(v) >= len(b.Ops.Kind) {
		return false
	}
	return slices.ContainsFunc(valuesIn(b, model.OpIx(v)), func(x model.OpIx) bool {
		switch k := b.Ops.Kind[x]; {
		case k == model.OpFieldRead:
			return lastName(b, model.SymIx(b.Ops.B[x])) == name && wasGiven(b, b.Ops.A[x])
		case k == model.OpFuncRef && b.Ops.B[x] != model.NoOperand:
			return lastName(b, model.SymIx(b.Ops.A[x])) == name && wasGiven(b, b.Ops.B[x])
		}
		return false
	})
}

// ofMaking reports whether operand v of b is read out of what the function was made with (a variable of the function around it):
// handlers[req.method], config.fn.
func ofMaking(b *model.Body, v model.Operand) bool {
	for range ownDepth {
		if v == model.NoOperand || int(v) >= len(b.Ops.Kind) {
			return false
		}
		xs := valuesIn(b, model.OpIx(v))
		if slices.ContainsFunc(xs, func(x model.OpIx) bool { return b.Ops.Kind[x] == model.OpCaptureIn }) {
			return true
		}
		i := slices.IndexFunc(xs, func(x model.OpIx) bool { k := b.Ops.Kind[x]; return k == model.OpFieldRead || k == model.OpElemRead })
		if i < 0 {
			return false
		}
		v = b.Ops.A[xs[i]]
	}
	return false
}

// isPass reports whether a call of symbol s lets the request through.
func isPass(b *model.Body, s model.SymIx) bool {
	return slices.ContainsFunc(fronts.Passes, func(p fronts.Callee) bool {
		return p.Name == lastName(b, s) && strings.HasPrefix(symPkg(b, s), p.Pkg)
	})
}

// goesOn reports whether g itself lets the request through by one of the libraries' calls for it.
func (c *wrapper) goesOn(g *fnInfo) bool {
	for i, k := range g.b.Ops.Kind {
		c.gr.Stats.WrapWork.Add(1)
		if k == model.OpCall && isPass(g.b, calledSym(g.b, model.OpIx(i))) {
			return true
		}
	}
	return false
}

// nextLike reports whether parameter or captured variable x of b is a function, or is called next.
func (c *wrapper) nextLike(b *model.Body, x model.OpIx) bool {
	if t := b.Ops.Type[x]; t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeFunc {
		return true
	}
	l := b.Ops.A[x]
	if int(l) >= len(b.Locals.Name) || b.Locals.Name[l] == model.NoStr {
		return false
	}
	name := strings.ToLower(b.Strings.At(b.Locals.Name[l]))
	return name == "next" || name == "call_next" || name == "handler"
}

func (c *wrapper) closureOf(g *fnInfo, x model.OpIx) []*fnInfo {
	var out []*fnInfo
	c.gr.Fwd.Edges(g.value(uint32(x)), graphaccess.FamLink, func(e uint32) {
		if t := c.gr.Fwd.To[e]; c.gr.Kinds[t] == KindCallable && c.gr.fns[t] != nil && !c.gr.fns[t].absent {
			out = append(out, c.gr.fns[t])
		}
	})
	return out
}

// endsBeforeNext are the places where middleware f ends the request: where a function the request runs of it returns on a path that
// has not gone on; unknown those where that is not known.
func (c *wrapper) endsBeforeNext(f *fnInfo, fw fronts.Framework) (at, unknown []string) {
	inner := c.inner(f)
	for _, g := range inner {
		pass, refused, open := c.passing(g, fw)
		at, unknown = append(at, refused...), append(unknown, open...)
		if g == f && len(pass) == 0 && c.returnsGiven(f) {
			continue // func(next) { return next }
		}
		at = append(at, c.returnsWithout(g, pass)...)
	}
	return at, unknown
}

// returnsGiven reports whether f returns what it was given at its every return.
func (c *wrapper) returnsGiven(f *fnInfo) bool {
	found := false
	for blk, e := range f.b.Blocks.Exit {
		if e != model.ExitReturn {
			continue
		}
		sp := f.b.Blocks.Args[blk]
		if sp.N == 0 || !wasGiven(f.b, f.b.Operands[sp.Off]) {
			return false
		}
		found = true
	}
	return found
}

// returnsWithout are the places of g where it returns on a path without one of the calls pass.
func (c *wrapper) returnsWithout(g *fnInfo, pass map[uint32]bool) []string {
	b := g.b
	if len(b.Blocks.Ops) == 0 {
		return nil
	}
	var out []string
	seen := make([]bool, len(b.Blocks.Ops))
	seen[0] = true
	for todo := []int{0}; len(todo) > 0; {
		blk := todo[0]
		todo = todo[1:]
		c.gr.Stats.WrapWork.Add(1)
		sp := b.Blocks.Ops[blk]
		passed, before := false, false // before: a call of the block may raise before the request goes on
		for i := sp.Off; i < sp.Off+sp.N && !passed; i++ {
			passed = pass[i]
			before = before || !passed && (b.Ops.Kind[i] == model.OpCall || b.Ops.Kind[i] == model.OpOpaqueCall)
		}
		if before {
			// what is caught before the request went on ends it if the handler does
			if t := derive.CatcherOf(b, blk); t >= 0 && t < len(seen) && !seen[t] && !rejectsAt(b, uint32(t)) {
				seen[t] = true
				todo = append(todo, t)
			}
		}
		if passed {
			continue
		}
		if b.Blocks.Exit[blk] == model.ExitReturn && b.Blocks.Flags[blk]&model.BlockRecovered == 0 {
			out = append(out, c.place(g.block(model.BlockIx(blk))))
			continue
		}
		ss := b.Blocks.Succs[blk]
		for k := ss.Off; k < ss.Off+ss.N; k++ {
			if t := int(b.Succs.To[k]); t < len(seen) && !seen[t] {
				seen[t] = true
				todo = append(todo, t)
			}
		}
	}
	return out
}

// answersAt are the places where f, or a function written in it, calls one of its framework's aborts (Abort) or answers through what
// it was given beside the request (Answers: reply.send, reply.code(401).send).
func (c *wrapper) answersAt(f *fnInfo, fw fronts.Framework, form fronts.Form) []string {
	var out []string
	gs := c.inner(f)
	for _, g := range gs {
		for i, k := range g.b.Ops.Kind {
			c.gr.Stats.WrapWork.Add(1)
			if k != model.OpCall {
				continue
			}
			name := lastName(g.b, calledSym(g.b, model.OpIx(i)))
			if form == fronts.Abort && slices.Contains(fw.Aborts, name) || form == fronts.Answers && (name == "send" || name == "redirect") {
				out = append(out, c.place(g.value(uint32(i))))
				continue
			}
			for _, t := range c.runsAt(g, model.OpIx(i)) { // a helper that aborts
				if t != c.idOf(g) && !c.gr.libraryNode(t) && c.refuses(t, fw, form).refuses == model.FrontYes {
					out = append(out, c.place(g.value(uint32(i))))
				}
			}
		}
	}
	return out
}

// returned are the values that return of value v gives: of an async function what its promise resolves to.
func returned(b *model.Body, v model.OpIx) []model.OpIx {
	var out []model.OpIx
	for _, x := range valuesIn(b, v) {
		if args := callArgs(b, x); b.Ops.Kind[x] == model.OpCall && len(args) == 1 {
			switch s := calledSym(b, x); {
			case symRecv(b, s) != "PromiseConstructor":
			case lastName(b, s) == "resolve":
				out = append(out, valuesIn(b, args[0])...)
				continue
			case lastName(b, s) == "reject":
				continue // what is raised in it, which rejects has
			}
		}
		out = append(out, x)
	}
	return out
}

// respondsAt are the places where function h returns an answer of its own, which ends the request, and those where that is not known:
// what a library's function gives back. What lets the request through (fronts.Framework.Lets) and nothing are none.
func (c *wrapper) respondsAt(h uint32, fw fronts.Framework, on map[uint32]bool) (at, unknown []string) {
	f := c.gr.fns[h]
	if on[h] || f == nil || f.absent {
		return nil, nil
	}
	on[h] = true
	b := f.b
	for blk, e := range b.Blocks.Exit {
		sp := b.Blocks.Args[blk]
		if e != model.ExitReturn || sp.N == 0 {
			continue
		}
		where := c.place(f.block(model.BlockIx(blk)))
		vs := returned(b, model.OpIx(b.Operands[sp.Off]))
		for n := 0; n < len(vs); n++ {
			c.gr.Stats.WrapWork.Add(1)
			x := vs[n]
			k := b.Ops.Kind[x]
			if k == model.OpAwait { // const answer = await check(req); if (answer) return answer
				for _, y := range valuesIn(b, model.OpIx(b.Ops.A[x])) {
					if !slices.Contains(vs, y) {
						vs = append(vs, y)
					}
				}
				continue
			}
			if k == model.OpOpaqueValue || k == model.OpLiteral {
				continue // nothing, or what the library takes for it
			}
			if k == model.OpParam || k == model.OpCaptureIn {
				continue // the request itself, handed on
			}
			if k != model.OpCall && k != model.OpOpaqueCall {
				if k == model.OpConstructObject {
					at = append(at, where)
				} else {
					unknown = append(unknown, where)
				}
				continue
			}
			s := calledSym(b, x)
			if k == model.OpOpaqueCall {
				s = b.Opaques.Sym[b.Ops.A[x]]
			}
			lets, of := lastName(b, s) == fw.Lets.Name, strings.HasPrefix(symPkg(b, s), fw.Lets.Pkg)
			if k == model.OpCall && !of { // NextResponse.next of a value whose type is not known is read by what it is called on
				if r := b.Ops.B[x]; r != model.NoOperand && int(r) < len(b.Ops.Kind) && b.Ops.Kind[r] == model.OpGlobalRead {
					of = strings.HasPrefix(symPkg(b, model.SymIx(b.Ops.A[r])), fw.Lets.Pkg)
				}
			}
			if lets && of {
				continue
			}
			if of {
				at = append(at, where) // NextResponse.redirect, .json, .rewrite
				continue
			}
			own := false
			for _, t := range c.runsAt(f, x) {
				if g := c.gr.fns[t]; g != nil && !g.absent && !c.gr.libraryNode(t) {
					a, u := c.respondsAt(t, fw, on)
					own, at, unknown = true, append(at, a...), append(unknown, u...)
				}
			}
			if !own {
				unknown = append(unknown, where)
			}
		}
	}
	return at, unknown
}

// returnsAt are the places where f returns something that refuses: anything but nothing (Returns), anything but true (Truth).
func (c *wrapper) returnsAt(f *fnInfo, form fronts.Form) (at, unknown []string) {
	b := f.b
	for blk, e := range b.Blocks.Exit {
		if e != model.ExitReturn {
			continue
		}
		sp := b.Blocks.Args[blk]
		where := c.place(f.block(model.BlockIx(blk)))
		if sp.N == 0 {
			if form == fronts.Truth {
				at = append(at, where)
			}
			continue
		}
		for _, x := range returned(b, model.OpIx(b.Operands[sp.Off])) {
			l, isLit := b.AsLiteral(x)
			if !isLit {
				if form == fronts.Returns && b.Ops.Kind[x] == model.OpOpaqueValue {
					continue // no value: the end of a function without a return
				}
				at = append(at, where)
				continue
			}
			kind := model.LitInvalid
			text := ""
			if v := l.Lit(); int(v) < len(b.Lits.Kind) {
				kind = b.Lits.Kind[v]
				text, _ = litText(&b.Lits, &b.Strings, v)
			}
			if form == fronts.Returns && kind != model.LitNil || form == fronts.Truth && !strings.EqualFold(text, "true") {
				at = append(at, where)
			}
		}
	}
	return at, unknown
}
