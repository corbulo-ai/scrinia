package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A package variable whose every writer the index states (variableWriters) holds, wherever code nobody has read may have
// run before the read, what one of those writers stored: nobody else can write it. So such a place is no break of the
// answer: the writers take its place, the initialiser, or the zero value the declaration leaves, among them (link's
// VGlobalInit). A write the path itself states after the call still replaces them: only the state the call or the
// function's callers leave is asked of the writers.
//
// That is which value the variable holds, not what an object it refers to holds: any code that has the object may change
// that. A question that reads the contents too says so (Desc.Contents), and such a place stays its break.

// viaVariableWriter is the edge kind from the state of a package variable to a value one of its own writers stores.
const viaVariableWriter = "what a writer of the package variable stored"

// variableWrites are a package variable's writers and whether they are every write of it.
type variableWrites struct {
	writers  []uint32
	stated   bool
	computed bool // its start is computed when its unit is initialised: code that runs earlier reads what was there before
}

// variableStated answers fact f's read of the state at memory node n from the writers of the package variable it reads,
// where they are all stated; false when they are not, or f reads no such variable.
func (r *run) variableStated(f fact) bool {
	gr := r.gr
	if r.d.Contents || gr.Kinds[f.node] != KindMemory {
		return false
	}
	d, ok := gr.variableRead(f.read)
	if !ok {
		return false
	}
	w, held := r.variables[d]
	if !held {
		w.writers, w.stated = r.statedWriters(d)
		w.computed = w.stated && gr.startComputed(d)
		if r.variables == nil {
			r.variables = map[uint32]variableWrites{}
		}
		r.variables[d] = w
	}
	if !w.stated || w.computed && gr.beforeStart(d, gr.readOf(f.read)) {
		return false
	}
	r.writtenBelow(f.node, f, w.writers, viaVariableWriter)
	return true
}

// variableRead is the one package variable that the read of carried id reads whole: no member of it is asked, since what
// it refers to is written by routes that no writer of the variable names.
func (gr *Graph) variableRead(id uint32) (uint32, bool) {
	rd := gr.readOf(id)
	if rd == noRead || int(rd) >= len(gr.Kinds) || gr.Kinds[rd] != KindValue || gr.Op[rd] != model.OpGlobalRead || gr.memberPath(id) != "" {
		return 0, false
	}
	keys := gr.keyNodes(rd)
	if len(keys) != 1 || gr.Kinds[keys[0]] != KindDecl || gr.Flags[keys[0]]&FlagGlobal == 0 {
		return 0, false
	}
	return keys[0], true
}

// statedWriters are the values that write package variable d, when they are every write of it: its writer set is closed,
// its start is one of them, and none sets a part of it only (a field of a struct variable: what the whole then holds is
// no one writer's).
func (r *run) statedWriters(d uint32) ([]uint32, bool) {
	gr := r.gr
	if gr.variableWriters(d) != model.ReasonInvalid {
		return nil, false
	}
	starts := false
	gr.Rev.Edges(d, graphaccess.FamLink, func(k uint32) { starts = starts || gr.Rev.Kind[k] == model.EdgeVGlobalInit })
	if !starts {
		return nil, false
	}
	var writers []uint32
	gr.globalWrites(d, func(wv uint32, whole bool) {
		if whole || gr.hasIn(wv, FamLibFlow) {
			writers = append(writers, wv)
		}
	})
	walk := newAnchorWalk()
	walk.ctx = r.ctx
	parts := false
	gr.rootedFieldWrites(d, walk, func(uint32) { parts = true })
	r.anchorSteps += walk.steps
	if walk.err != nil {
		r.fail(walk.err)
	}
	return writers, !parts && walk.err == nil
}

// startComputed reports whether code computes the start of package variable d: it is neither a literal, nor the zero
// value, nor a function.
func (gr *Graph) startComputed(d uint32) bool {
	computed := false
	gr.Rev.Edges(d, graphaccess.FamLink, func(k uint32) {
		if gr.Rev.Kind[k] != model.EdgeVGlobalInit {
			return
		}
		gr.writtenValues(gr.Rev.To[k], func(v uint32) {
			op := gr.Op[v]
			computed = computed || op != model.OpLiteral && op != model.OpZero && op != model.OpFuncRef && op != model.OpClosure
		})
	})
	return computed
}

// startedBefore reports whether every way to read rd passes the write of variable d's start in the same callable, an
// initialiser: whatever ran before that write, the start replaced it.
func (gr *Graph) startedBefore(d, rd uint32) bool {
	f := gr.fns[gr.Owner[rd]]
	y, ok := blockOf(f.b, gr.Local(rd))
	if !ok || f.d == nil {
		return false
	}
	before := false
	gr.Rev.Edges(d, graphaccess.FamLink, func(k uint32) {
		w := gr.Rev.To[k]
		if gr.Rev.Kind[k] != model.EdgeVGlobalInit || gr.Owner[w] != gr.Owner[rd] {
			return
		}
		x, ok := blockOf(f.b, gr.Local(w))
		dom := &f.d.Dom
		before = before || ok && (x == y && w < rd ||
			x != y && dom.Pre[x] != model.NoIndex && dom.Pre[y] != model.NoIndex && dom.Pre[x] < dom.Pre[y] && dom.Post[y] < dom.Post[x])
	})
	return before
}

// beforeStart reports whether read rd may run before the start of variable d is computed.
func (gr *Graph) beforeStart(d, rd uint32) bool {
	if gr.reach == nil {
		return true
	}
	gr.initOnce.Do(func() {
		gr.initRuns = gr.runsAtInit()
		gr.lifeGrew(sliceHeadBytes + int64(cap(gr.initRuns)))
	})
	c := gr.Owner[rd]
	return (int(c) >= len(gr.initRuns) || gr.initRuns[c]) && !gr.startedBefore(d, rd)
}

// runsAtInit marks the callables that may read a variable before its start is computed.
//
// In a unit that states no order of its initialisers they are what the reach run says an initialiser reaches, and what
// code nobody has read may call back there. That code can call only what the initialisers made: a method of an object
// made or boxed there, or held by one, and a function value created there. What those call, make and create follows.
//
// In a unit that states the order (Graph.initOrdered) a variable's start is there for every function that an
// initialiser names, itself or through other functions. Only a method called through an object is named by nobody: the
// methods of what the initialisers make, and what those call.
func (gr *Graph) runsAtInit() []bool {
	a := gr.newRTA()
	methods := map[uint32][]uint32{}
	for c, t := range a.typeOf {
		methods[t] = append(methods[t], c)
	}
	ordered := func(c uint32) bool { return gr.Fn(c) && gr.initOrdered[gr.cl.Nodes.Unit[c]] }
	runs, named := make([]bool, len(gr.reach.Reached)), make([]bool, len(gr.reach.Reached))
	made := map[[2]uint32]bool{} // a type, and the unit whose code makes it
	var stack, names, types []uint32
	// own reports whether callable t may read what c's unit has yet to compute: one of another unit may not where units
	// state their order, since that unit was initialised before c's
	own := func(c, t uint32) bool {
		return !ordered(c) || gr.Fn(t) && gr.cl.Nodes.Unit[t] == gr.cl.Nodes.Unit[c]
	}
	// makes puts the methods of what c makes on the stack
	makes := func(c uint32) {
		if !gr.Fn(c) {
			return
		}
		types = append(types, a.makes[c]...)
		for _, b := range a.boxes[c] {
			types = append(types, b.n)
		}
		for len(types) > 0 {
			t := types[len(types)-1]
			types = types[:len(types)-1]
			k := [2]uint32{t, gr.cl.Nodes.Unit[c]}
			if made[k] {
				continue
			}
			made[k] = true
			for _, m := range methods[t] {
				if own(c, m) {
					stack = append(stack, m)
				}
			}
			for _, h := range a.contains[t] {
				types = append(types, h.n)
			}
		}
	}
	e := &gr.cl.Fwd
	for n, by := range gr.reach.Reached {
		switch c := uint32(n); {
		case ordered(c) && gr.isSynthetic(c):
			names = append(names, c)
		case !ordered(c) && by&model.CallableInit != 0:
			stack = append(stack, c)
		}
	}
	for len(names) > 0 {
		c := names[len(names)-1]
		names = names[:len(names)-1]
		if named[c] {
			continue
		}
		named[c] = true
		makes(c)
		for _, t := range e.To[e.Off[c]:e.Off[c+1]] {
			if own(c, t) {
				names = append(names, t)
			}
		}
	}
	for len(stack) > 0 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if runs[c] {
			continue
		}
		runs[c] = true
		makes(c)
		for _, t := range e.To[e.Off[c]:e.Off[c+1]] {
			if own(c, t) {
				stack = append(stack, t)
			}
		}
		gr.Fwd.Edges(c, FamOwns, func(o uint32) {
			gr.Fwd.Edges(gr.Fwd.To[o], FamRegistration, func(k uint32) { stack = append(stack, gr.Fwd.To[k]) })
		})
	}
	return runs
}
