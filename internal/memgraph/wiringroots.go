package memgraph

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The wiring run's walks after the trajectories (wiringrun.go): whether a maker's mounts are all known, and the
// roots of every item over the on-router and mounted-by hops.

// routerUses is, per router maker item of makers, whether every forward trajectory of the router it makes is known
// (value-calls from the values FamMakes names): only then is "the maker is mounted nowhere else" decided. A break
// where the value meets a call whose catalogue rule is a wiring rule (a registration on the router, a mount or a
// serve of it: an item of that call other than a Pass) is no unknown use: the rule states what the call does with
// the router, and the item is the use. A call with no wiring rule (a Pass: the router handed to code the catalogue has
// no rule for) is one. handed are the items whose handler operand is a value the trajectory meets at such a break:
// the router reaches them as their handler, so each must name the maker among its mounted makers (WiringRun checks
// it once every item's handler answer is known); a use met elsewhere is a registration on the router.
//
// Every maker's trajectories are one tabulation (wholeTab): a maker's answer is its own run's, and the trajectories
// several makers share (a router mounted on another runs through the rest of the mounting function) are walked once.
// A maker whose trajectories reach a fact whose indirect edges are its entry's sites' is answered by its own run
// (alone counts them). Those runs are independent questions over the held graph, which questions share: they run
// concurrently through the capacity fan-out at the unit's width (lim), each holding only its own run, and their
// answers are read in maker order, so the record does not depend on the width.
//
// Past RouterUsesWork no maker's uses are known, and each is Open (Budget): the rest of the wiring run does not wait for them.
func (gr *Graph) routerUses(ctx context.Context, lim *capacity.Limits, d *Desc, makers []uint32) (uses []routerUse, facts []int64, work int64, alone int, err error) {
	starts := make([][]uint32, len(makers))
	for i, m := range makers {
		gr.Fwd.Edges(m, FamMakes, func(e uint32) { starts[i] = append(starts[i], gr.Fwd.To[e]) })
	}
	fuse := lim.Get(capacity.RouterUsesWork)
	if usesFuse != 0 {
		fuse.Value = usesFuse
	}
	tab, facts, work, err := gr.wholeTab(ctx, d, starts, gr.wiringRuleBreak, &fuse)
	var tripped *capacity.FuseError
	if errors.As(err, &tripped) {
		// what was found so far may lack a use of any router: none is stated, and whether each is mounted elsewhere is open
		uses = make([]routerUse, len(makers))
		for i := range uses {
			uses[i] = routerUse{compl: model.CompletenessOpen, why: model.ReasonBudget, kind: wiringUsesUnread}
		}
		gr.prof.Count("router makers whose uses are not read", int64(len(makers)))
		return uses, make([]int64, len(makers)), tripped.At, 0, nil
	}
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("memgraph: the wiring run's router uses: %w", err)
	}
	var pending []int // the makers answered alone, in maker order
	for i := range makers {
		if tab[i].pend {
			pending = append(pending, i)
		}
	}
	units := make([]capacity.Unit, len(pending))
	for k, i := range pending {
		units[k] = capacity.Unit{Name: "router uses of " + gr.NodeID(makers[i])}
	}
	runs := make([]*Result, len(makers))
	prog := gr.progress(ctx, "router makers run alone", len(pending))
	err = capacity.Ordered(ctx, lim, capacity.QuestionMemory, "wiring router makers", units, nil,
		func(ctx context.Context, k int) (*Result, error) {
			i := pending[k]
			res, err := gr.Run(ctx, d, starts[i])
			if err != nil {
				return nil, fmt.Errorf("memgraph: the wiring run's uses of %s: %w", gr.NodeID(makers[i]), err)
			}
			return res, nil
		},
		func(k int, res *Result) error {
			i := pending[k]
			runs[i] = res
			return prog.Item(func() (string, error) { return gr.NodeID(makers[i]), nil })
		})
	if err != nil {
		return nil, nil, 0, 0, err
	}
	out := make([]routerUse, len(makers))
	for i := range makers {
		a := tab[i]
		if res := runs[i]; res != nil {
			alone++
			work += res.work
			a = wholeAns{ruled: &nameSet{m: map[uint32]bool{}}}
			for _, b := range res.Breaks {
				if gr.wiringRuleBreak(b) {
					a.ruled.m[b.At] = true
				} else {
					a.open.add(model.CompletenessOpen, b.Reason, kindOfBreak(b))
				}
			}
		}
		u := &out[i]
		for _, at := range sortedSet(a.ruled.m) {
			gr.Rev.Edges(at, FamHandlerOperand, func(e uint32) { u.handed = append(u.handed, gr.Rev.To[e]) })
		}
		slices.Sort(u.handed)
		u.handed = slices.Compact(u.handed)
		u.compl = model.CompletenessExact
		if a.open.open {
			u.compl, u.why, u.kind = model.CompletenessOpen, a.open.reason, a.open.kind
		}
	}
	return out, facts, work, alone, nil
}

// usesFuse, when set (tests only), is the value of RouterUsesWork.
var usesFuse int64

// wrapsFuse, when set (tests only), is the value of WrapsWork.
var wrapsFuse int64

// routerUse is one maker's router uses (routerUses): whether its mounts are all known (compl, Open with the least
// unknown use's reason and kind) and the items its router reaches as their handler.
type routerUse struct {
	compl  model.Completeness
	why    model.Reason
	kind   string
	handed []uint32
}

// wiringRuleBreak reports whether break b stands where a router value meets a call with a wiring rule: a call
// without a rule for the value (no_rule, its far key the call), or a library cell the call writes the value into
// (state_at_call at the value, every library row writing it of such a call; or at the memory the call defines).
func (gr *Graph) wiringRuleBreak(b ResBreak) bool {
	switch b.Kind {
	case "no_rule":
		return gr.wiringRuleCall(b.Far)
	case "state_at_call":
		if gr.Kinds[b.At] == KindMemory {
			mk, ref, _, _ := gr.MemNode(b.At)
			f := gr.fns[gr.Owner[b.At]]
			return mk == model.MemDef && f != nil && ref < uint32(len(f.b.Ops.Kind)) && gr.wiringRuleCall(f.value(ref))
		}
		calls := 0
		ok := true
		gr.Rev.Edges(b.At, graphaccess.FamLibrary, func(e uint32) {
			if model.LibraryEnd(gr.Rev.Aux[e]>>24) == model.EndMemory {
				calls++
				ok = ok && gr.wiringRuleCall(gr.Rev.To[e])
			}
		})
		return calls > 0 && ok
	}
	return false
}

// wiringRuleCall reports whether value v is a call that has a wiring item other than a Pass (its catalogue rule is
// a wiring rule).
func (gr *Graph) wiringRuleCall(v uint32) bool {
	if gr.Kinds[v] != KindValue || gr.Op[v] != model.OpCall {
		return false
	}
	f := gr.fns[gr.Owner[v]]
	if f == nil || f.x == nil {
		return false
	}
	w := &f.x.Wiring
	op := model.OpIx(gr.Local(v))
	for i := uint32(0); i < f.n[5]; i++ {
		if w.Op[i] == op && w.Kind[i] != model.ItemPass {
			return true
		}
	}
	return false
}

// wiringRoot is one item's roots.
type wiringRoot struct {
	to     []uint32 // maker references, ascending
	compl  model.Completeness
	reason model.Reason
	kind   string
	cycle  uint8
}

// openPart is the Open part of a walk's completeness: whether some hop is Open, with the least of its breaks by
// kind, then reason.
type openPart struct {
	open   bool
	reason model.Reason
	kind   string
}

func (o *openPart) add(c model.Completeness, reason model.Reason, kind string) {
	if c != model.CompletenessOpen {
		return
	}
	if !o.open || kind < o.kind || kind == o.kind && reason < o.reason {
		o.open, o.reason, o.kind = true, reason, kind
	}
}

// wiringRoots are the roots of every item (index < n) over the parent graph — an item's makers (on), a maker's
// mounting items (mounts) — folded into strongly connected components (a router mounted under itself): a
// component's roots are the roots of the components it leads to, and its own makers that are roots (a process-wide
// router, a constructor nothing mounts or one a Serve item serves; a cycle with no way out is its own root). It is
// complete when every hop on every walk is (on-router not Open, every maker's "mounted nowhere else" decided).
func (gr *Graph) wiringRoots(n uint32, defaults int, on [][]uint32, onC []model.Completeness, onR []model.Reason, onK []string,
	mounts [][]uint32, served []uint8, maker []bool, nowhere []model.Completeness, nowhereR []model.Reason, nowhereK []string) []wiringRoot {
	total := int(n) + defaults
	parents := func(x int) []uint32 {
		if x >= int(n) {
			return nil
		}
		return append(append([]uint32{}, on[x]...), mounts[x]...)
	}
	// selfRoot: a process-wide router; a maker with no router of its own (a constructor) that nothing mounts or a
	// Serve item serves
	selfRoot := func(x int) bool {
		if x >= int(n) {
			return true
		}
		return maker[x] && onC[x] == model.CompletenessInvalid && (len(mounts[x]) == 0 || served[x] == 1)
	}
	comp := make([]int, total)
	for i := range comp {
		comp[i] = -1
	}
	type compInfo struct {
		roots []uint32
		open  openPart
		cycle bool
	}
	var comps []compInfo
	idx, low := make([]int, total), make([]int, total)
	onStack := make([]bool, total)
	var stack []int
	clock := 0
	// closeComp folds the component x roots (low[x] == idx[x]) off the stack.
	closeComp := func(x int) {
		var members []int
		for {
			m := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[m] = false
			comp[m] = len(comps)
			members = append(members, m)
			if m == x {
				break
			}
		}
		var ci compInfo
		ci.cycle = len(members) > 1
		set := map[uint32]bool{}
		for _, m := range members {
			if m < int(n) {
				ci.open.add(onC[m], onR[m], onK[m])
				if maker[m] {
					ci.open.add(nowhere[m], nowhereR[m], nowhereK[m])
				}
			}
			if selfRoot(m) {
				set[uint32(m)] = true
			}
			for _, p := range parents(m) {
				if int(p) == m {
					ci.cycle = true
				}
				pc := comp[p]
				if pc < 0 || pc == len(comps) {
					continue // a member of this component
				}
				o := &comps[pc]
				for _, r := range o.roots {
					set[r] = true
				}
				if o.open.open {
					ci.open.add(model.CompletenessOpen, o.open.reason, o.open.kind)
				}
				ci.cycle = ci.cycle || o.cycle
			}
		}
		if len(set) == 0 && ci.cycle {
			// a cycle with no way out: its makers that make a router of their own are its roots (folded)
			for _, m := range members {
				if m >= int(n) || maker[m] && onC[m] == model.CompletenessInvalid {
					set[uint32(m)] = true
				}
			}
		}
		for r := range set {
			ci.roots = append(ci.roots, r)
		}
		slices.Sort(ci.roots)
		comps = append(comps, ci)
	}
	// visit is Tarjan's walk from x, iterative (a mount chain's length is the program's): each frame is a
	// node and the position of the next parent it tries.
	type frame struct {
		x, next int
		ps      []uint32
	}
	enter := func(x int) frame {
		clock++
		idx[x], low[x] = clock, clock
		stack = append(stack, x)
		onStack[x] = true
		return frame{x: x, ps: parents(x)}
	}
	visit := func(x int) {
		walk := []frame{enter(x)}
		for len(walk) > 0 {
			f := &walk[len(walk)-1]
			if f.next < len(f.ps) {
				p := int(f.ps[f.next])
				f.next++
				switch {
				case idx[p] == 0:
					walk = append(walk, enter(p))
				case onStack[p]:
					low[f.x] = min(low[f.x], idx[p])
				}
				continue
			}
			x := f.x
			walk = walk[:len(walk)-1]
			if low[x] == idx[x] {
				closeComp(x)
			}
			if len(walk) > 0 {
				up := walk[len(walk)-1].x
				low[up] = min(low[up], low[x])
			}
		}
	}
	out := make([]wiringRoot, n)
	for x := 0; x < int(n); x++ {
		if onC[x] == model.CompletenessInvalid && !maker[x] {
			continue // no router: an item that registers nothing on one (a configuration bind)
		}
		if idx[x] == 0 {
			visit(x)
		}
		ci := &comps[comp[x]]
		rt := wiringRoot{to: ci.roots}
		switch {
		case ci.open.open:
			rt.compl, rt.reason, rt.kind = model.CompletenessOpen, ci.open.reason, ci.open.kind
		case len(ci.roots) > 1:
			rt.compl = model.CompletenessClosedSet
		default:
			rt.compl = model.CompletenessExact
		}
		if ci.cycle {
			rt.cycle = 1
		}
		out[x] = rt
	}
	return out
}
