package memgraph

import (
	"context"
	"math"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// anchorWalk is what an anchors walk is inside of: the package variables and fields whose loads it follows (decls)
// and the interior and read objects it has entered and not yet decided (objs), each with the order the walk entered
// it in. A walk that comes back to either is in a cycle, whose objects no finite key path anchors: it is open there.
//
// The walk anchors each object once (Tarjan's strongly connected components over the objects' parent sets): done are
// the objects it has decided. An object no cycle passes through is decided when it is anchored, its anchors a fact of
// the graph. The objects of one cycle (with every object entered after the first of them, stack) are decided
// together when the walk leaves that first one (low, the earliest entry a cycle below the object being anchored came
// back to, is not before its own): each is open, and the anchors listed for it are no complete list
// (anchorsReached lists them). Without it an object was anchored once per path to it: objects sharing their parent
// sets double the paths at every level (40 loads of either of two fields: 2^40 paths over 80 objects), and a cycle
// kept every object above it from being remembered: one write's 60 objects were anchored 1.76 billion times.
//
// ctx is the context of the question the walk is made for: the walk reads it at every interior or read object and
// stops when it has ended (err; the walk's answer is then no answer, its caller fails the question with err). A walk
// made for no question (declTaken, a predicate of the graph) has none.
//
// steps counts the objects the walk anchored, remembered ones included: the walk's work, which the question it is
// made for adds to its own (run.anchorSteps).
type anchorWalk struct {
	decls   map[uint32]int
	objs    map[anchorObj]int
	stack   []anchorObj
	done    map[anchorObj]anchors
	entered int
	low     int
	steps   int64
	ctx     context.Context
	err     error
}

// anchorObj is object m of function f.
type anchorObj struct {
	f *fnInfo
	m uint32
}

func newAnchorWalk() *anchorWalk {
	return &anchorWalk{decls: map[uint32]int{}, objs: map[anchorObj]int{}, done: map[anchorObj]anchors{}, low: noCycle}
}

// noCycle is an anchorWalk's low when no cycle came back above the object being anchored.
const noCycle = math.MaxInt

// ended reports whether the walk's question has ended (its context's error is kept in err).
func (w *anchorWalk) ended() bool {
	if w.err == nil && w.ctx != nil {
		w.err = w.ctx.Err()
	}
	return w.err != nil
}

// inDecl reports whether the walk is inside the loads of declaration d (a cycle: low is d's entry at most).
func (w *anchorWalk) inDecl(d uint32) bool {
	at, ok := w.decls[d]
	if ok {
		w.low = min(w.low, at)
	}
	return ok
}

// enterDecl marks declaration d's loads followed; leaveDecl unmarks them.
func (w *anchorWalk) enterDecl(d uint32) {
	w.entered++
	w.decls[d] = w.entered
}

func (w *anchorWalk) leaveDecl(d uint32) { delete(w.decls, d) }

// decide decides object at, the first object of its cycle the walk entered (or of none), with its anchors out: at
// alone takes out; the objects of a cycle, entered after it and not yet decided, are open.
func (w *anchorWalk) decide(at anchorObj, out anchors) {
	i := len(w.stack) - 1
	for w.stack[i] != at {
		i--
	}
	cycle := w.stack[i:]
	if len(cycle) == 1 {
		w.done[at] = out
	} else {
		for _, o := range cycle {
			w.done[o] = anchors{open: true, loaded: out.loaded}
		}
	}
	for _, o := range cycle {
		delete(w.objs, o)
	}
	w.stack = w.stack[:i]
}

// globalAnchors are the anchors of object m of f (see FamCellWrites); seen bounds the pointer loads followed and the
// parent chains of interior and read objects (a cycle is open).
func (gr *Graph) globalAnchors(f *fnInfo, m uint32, seen *anchorWalk) (out anchors) {
	x := f.x
	seen.steps++
	switch x.Objects.Kind[m] {
	case model.ObjGlobal:
		d, ok := gr.globalDecl(f, m)
		if !ok {
			return anchors{open: true}
		}
		return anchors{of: []anchor{{decl: d, fn: model.NoIndex, obj: model.NoIndex}}}
	case model.ObjAlloc, model.ObjStorage, model.ObjClosure:
		return anchors{of: []anchor{{decl: model.NoIndex, fn: gr.callableOf(f), obj: m}}}
	case model.ObjInterior, model.ObjRead:
		p := x.Objects.Parent[m]
		if p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
			return anchors{open: true}
		}
		at := anchorObj{f: f, m: m}
		if seen.ended() {
			return anchors{open: true}
		}
		if a, ok := seen.done[at]; ok {
			return a
		}
		if entered, ok := seen.objs[at]; ok {
			seen.low = min(seen.low, entered)
			return anchors{open: true} // its parents reach it again: a cycle of objects
		}
		seen.entered++
		own, above := seen.entered, seen.low
		seen.objs[at], seen.low = own, noCycle
		seen.stack = append(seen.stack, at)
		defer func() {
			if seen.low >= own && seen.err == nil {
				seen.decide(at, out) // no cycle below came back above m
			}
			seen.low = min(above, seen.low)
		}()
		for _, pm := range cellbind.Members(x, p) {
			pa := gr.globalAnchors(f, pm, seen)
			if x.Objects.Kind[m] == model.ObjInterior {
				step := string(rune(x.Objects.KeyKind[m])) + string(x.Objects.Key[m][:])
				pa.of = slices.Clone(pa.of)
				for i := range pa.of {
					pa.of[i].keys += step
				}
				out.add(pa)
				continue
			}
			out.add(gr.loadedAnchors(f, m, pa, seen))
		}
		return out
	case model.ObjParam:
		if instance(f.b, x, m) {
			return anchors{of: []anchor{{decl: model.NoIndex, fn: model.NoIndex, obj: model.NoIndex, inst: true}}}
		}
	case model.ObjCapture, model.ObjResult, model.ObjFunction, model.ObjBound, model.ObjUnbound, model.ObjInvalid:
		// given by a caller, a capture or a callee, or no storage: not an object any function names alike
	}
	return anchors{open: true}
}

// anchorsReached are the anchors, without their key paths, of the objects object m of f reaches through interior
// objects' parents: what an open answer of m lists (globalAnchors lists no complete set for an object of a cycle).
// Each object is read once; a read object's are its own answer's (none when it is open: what a pointer load gives
// from an object not known is not known). The answer is in the order the objects are reached.
func (gr *Graph) anchorsReached(f *fnInfo, m uint32, walk *anchorWalk) []anchor {
	x := f.x
	reached := map[uint32]bool{m: true}
	listed := map[anchor]bool{}
	var out []anchor
	for queue := []uint32{m}; len(queue) > 0 && !walk.ended(); queue = queue[1:] {
		o := queue[0]
		if x.Objects.Kind[o] == model.ObjInterior {
			walk.steps++
			if p := x.Objects.Parent[o]; p != model.SetID(model.NoIndex) && x.Sets.Reason[p] == model.ReasonInvalid {
				for _, pm := range cellbind.Members(x, p) {
					if !reached[pm] {
						reached[pm] = true
						queue = append(queue, pm)
					}
				}
			}
			continue
		}
		for _, a := range gr.globalAnchors(f, o, walk).of {
			a.keys = ""
			if !listed[a] {
				listed[a] = true
				out = append(out, a)
			}
		}
	}
	return out
}
