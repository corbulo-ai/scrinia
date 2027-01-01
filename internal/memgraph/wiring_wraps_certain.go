package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Whether a middleware item certainly stands in front of a route: its order against the route's on every path, and its path
// against the route's.

// stands reports whether item u of scope may stand in front of what the items anchors put on its router (in), and whether it
// does on every path of the program that registers them (sure). An item of scope Later must run before each anchor, one of
// scope Earlier after it, one of scope All before or after.
func (c *wrapper) stands(scope model.UseScope, u uint32, anchors []uint32) (in, sure bool) {
	in, sure = len(anchors) == 0, true
	for _, r := range anchors {
		before, decided := c.before(u, r)
		if decided && scope == model.UseScopeLater && !before || decided && scope == model.UseScopeEarlier && before {
			sure = false // not in front of what this anchor puts there
			continue
		}
		in = true
		sure = sure && (decided || scope == model.UseScopeAll) && c.certain(scope, u, r)
	}
	return in, sure
}

// certain reports whether no path registers r without u where the scope asks for it: in the nearest functions that run both, by
// the calls that stand for them; the functions between must run u on every path to their return.
func (c *wrapper) certain(scope model.UseScope, u, r uint32) bool {
	lu, lr := c.lifts(u), c.lifts(r)
	for d := 0; d <= len(lu)+len(lr); d++ {
		found := false
		for _, a := range lu {
			for _, b := range lr {
				if a.steps+b.steps != d || c.gr.Owner[a.node] != c.gr.Owner[b.node] {
					continue
				}
				found = true
				if a.node == b.node || !c.unavoidable(scope, a.node, b.node) {
					return false
				}
			}
		}
		if found {
			// each call below the one that stands for u: u, and the calls on the way, run whenever their function does
			for _, a := range lu {
				if a.steps < d && c.gr.Owner[a.node] != c.gr.Owner[r] && c.skipped(a.node) && !c.meets(a.node, lr) {
					return false
				}
			}
			return true
		}
	}
	// no function runs both (a controller's decorator, the application's start): in front whenever its function runs it
	return scope == model.UseScopeAll && !c.skipped(u)
}

// meets reports whether node n is in a function that also runs one of lr: then unavoidable has decided it.
func (c *wrapper) meets(n uint32, lr []lift) bool {
	for _, b := range lr {
		if c.gr.Owner[b.node] == c.gr.Owner[n] {
			return true
		}
	}
	return false
}

// opAt is the op of wiring node n in its function.
func (c *wrapper) opAt(n uint32) (*fnInfo, uint32) {
	f := c.gr.fns[c.gr.Owner[n]]
	return f, uint32(f.x.Wiring.Op[n-f.off[5]])
}

// unavoidable reports whether every path of the function of items u and r that runs r also runs u, before it (Later), after it
// (Earlier) or either way (All).
func (c *wrapper) unavoidable(scope model.UseScope, u, r uint32) bool {
	f, uo := c.opAt(u)
	_, ro := c.opAt(r)
	if uo == ro {
		return true
	}
	to := !c.reaches(f, model.NoIndex, ro, uo)    // no path to r without u
	after := !c.reaches(f, ro, model.NoIndex, uo) // no path from r to a return without u
	switch scope {
	case model.UseScopeLater:
		return to
	case model.UseScopeEarlier:
		return after
	case model.UseScopeAll:
		return to || after
	case model.UseScopeInvalid, model.UseScopeMade, model.UseScopeCall, model.UseScopeDecorated, model.UseScopeUnread, model.UseScopeHere, model.UseScopeParams:
	}
	return true
}

// skipped reports whether a path of item n's function comes to a return without n.
func (c *wrapper) skipped(n uint32) bool {
	f, op := c.opAt(n)
	return c.reaches(f, model.NoIndex, model.NoIndex, op)
}

// reaches reports whether a path of f from just after op from (NoIndex: from its entry) comes to op to (NoIndex: to a return)
// without running op avoid.
func (c *wrapper) reaches(f *fnInfo, from, to, avoid uint32) bool {
	b := f.b
	seen := make([]bool, len(b.Blocks.Ops))
	type at struct {
		blk int
		op  uint32
	}
	var queue []at
	if from == model.NoIndex {
		if len(seen) == 0 {
			return false
		}
		queue = append(queue, at{0, b.Blocks.Ops[0].Off})
		seen[0] = true
	} else if blk, ok := blockOf(b, from); ok {
		queue = append(queue, at{blk, from + 1})
	}
	for len(queue) > 0 {
		q := queue[0]
		queue = queue[1:]
		c.gr.Stats.WrapWork.Add(1)
		sp := b.Blocks.Ops[q.blk]
		end := sp.Off + sp.N
		hit := func(op uint32) bool { return op != model.NoIndex && op >= q.op && op < end }
		if hit(to) && (!hit(avoid) || to < avoid) {
			return true
		}
		if hit(avoid) {
			continue
		}
		if to == model.NoIndex && b.Blocks.Exit[q.blk] == model.ExitReturn {
			return true
		}
		ss := b.Blocks.Succs[q.blk]
		for k := ss.Off; k < ss.Off+ss.N; k++ {
			if t := int(b.Succs.To[k]); t < len(seen) && !seen[t] {
				seen[t] = true
				queue = append(queue, at{t, b.Blocks.Ops[t].Off})
			}
		}
	}
	return false
}

// covers reports whether the path item u is under covers every full path of route x (known false: not decided). An item under
// no path covers all.
func (c *wrapper) covers(u, x uint32) (covers, known bool) {
	w := c.w
	aw, i, ok := c.row(u)
	if !ok || aw.Join[i] == model.PathJoinInvalid {
		return true, true
	}
	texts := func(n uint32) []string {
		var out []string
		for _, t := range w.FullText[w.Full[n].Off : w.Full[n].Off+w.Full[n].N] {
			out = append(out, w.Strings.At(t))
		}
		return out
	}
	under, paths := texts(u), texts(x)
	if len(under) == 0 || len(paths) == 0 {
		return false, false
	}
	some, none := false, false
	for _, p := range paths {
		yes, open := false, false
		for _, t := range under {
			c.gr.Stats.WrapWork.Add(1)
			cov, dec := pathUnder(p, t)
			yes, open = yes || cov && dec, open || !dec
		}
		if !yes && open {
			return false, false
		}
		some, none = some || yes, none || !yes
	}
	return some, some != none
}

// pathUnder reports whether every request to a route of path p is to a path below under, segment by segment (known false: a
// segment that is no constant on either side decides it, or p goes on inside the last segment).
func pathUnder(p, under string) (covers, known bool) {
	us := strings.Split(strings.Trim(under, "/"), "/")
	ps := strings.Split(strings.Trim(p, "/"), "/")
	if len(us) == 1 && us[0] == "" {
		return true, true
	}
	open := false
	for i, u := range us {
		if i >= len(ps) {
			// the route's path ends above it; a last segment that stands for any rest may go below
			return false, !strings.Contains(ps[len(ps)-1], "*") && !strings.Contains(p, model.DynamicPart)
		}
		switch {
		case !plainSegment(u) || !plainSegment(ps[i]):
			open = true
		case strings.EqualFold(u, ps[i]):
		case i == len(us)-1 && strings.HasPrefix(ps[i], u):
			open = true // some routers match a prefix of text, not of segments
		default:
			return false, true
		}
	}
	return !open, !open
}

// plainSegment reports whether segment s stands for its own text: no parameter, wildcard, pattern or part not known.
func plainSegment(s string) bool { return !strings.ContainsAny(s, ":*?+(){}[]<>\\^$|") }

// onlyUnder says that item u is in front of the route only where the program registers it, and where that is decided; otherwise, where
// no one branch decides it, in the words given.
func (c *wrapper) onlyUnder(u uint32, otherwise string) string {
	name, at := c.itemName(u), c.condition(u)
	said, _, _ := strings.Cut(otherwise, ": ")
	switch {
	case at != "" && name != "":
		return said + ": " + name + ", under the condition at " + at
	case at != "":
		return said + ": under the condition at " + at
	case name != "":
		return otherwise + ": " + name
	}
	return otherwise
}

// itemName is the name of what item u registers; "" where it has none.
func (c *wrapper) itemName(u uint32) string {
	aw, i, ok := c.row(u)
	if !ok {
		return ""
	}
	f := c.gr.fns[c.w.Fn[u]]
	o, ok := operandAt(f.b, aw.HandlerOp[i], aw.HandlerSlot[i])
	if !ok {
		return ""
	}
	name, _ := c.dotted(f, o)
	if name == "" {
		return ""
	}
	return name[strings.LastIndexByte(name, '.')+1:]
}

// condition is where it is decided whether item u is registered: the last branch of its function before it of which one side comes to
// it and the other does not; "" where there is none (a function that is called on some ways only, an order that is not known).
func (c *wrapper) condition(u uint32) string {
	f, op := c.opAt(c.node[u])
	b := f.b
	to, ok := blockOf(b, op)
	if !ok {
		return ""
	}
	comes := func(from int) bool {
		seen := map[int]bool{from: true}
		for todo := []int{from}; len(todo) > 0; {
			x := todo[0]
			todo = todo[1:]
			c.gr.Stats.WrapWork.Add(1)
			if x == to {
				return true
			}
			ss := b.Blocks.Succs[x]
			for k := ss.Off; k < ss.Off+ss.N; k++ {
				if t := int(b.Succs.To[k]); !seen[t] {
					seen[t] = true
					todo = append(todo, t)
				}
			}
		}
		return false
	}
	best, at := model.NoOperand, uint32(0)
	for x, e := range b.Blocks.Exit {
		ss, as := b.Blocks.Succs[x], b.Blocks.Args[x]
		if e != model.ExitBranch || ss.N != 2 || as.N == 0 {
			continue
		}
		v := b.Operands[as.Off]
		if int(v) >= len(b.Ops.Kind) || comes(int(b.Succs.To[ss.Off])) == comes(int(b.Succs.To[ss.Off+1])) {
			continue
		}
		if s := b.Ops.Site[v].Start; best == model.NoOperand || s > at {
			best, at = v, s
		}
	}
	if best == model.NoOperand {
		return ""
	}
	return c.place(f.value(uint32(best)))
}
