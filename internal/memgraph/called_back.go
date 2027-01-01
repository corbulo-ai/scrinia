package memgraph

import (
	"encoding/hex"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/catalog/stdlib"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// calledBack are, by stable key, the functions of the program that a call into code outside could run on what it is handed: a set calls
// hashCode of its elements, a sort its comparator, a text what toString gives. It is asked of a call and never held, and it is no relation:
// no path follows it, for that such a function runs is not known.
//
// What is handed are the arguments and the object called on, each by what is known of it:
//
//   - a function made there: that function;
//   - any other value by its type, and by the types that one is made with (a Set<Key> holds keys): every method of such a type of the
//     program and of those derived from it; of a library's type what the program has for it (a comparator's functions, for a Comparator);
//   - and whatever object it is, the methods that libraries call on objects they know nothing of (stdlib.OnAnyObject: to compare, to order, to
//     write them), of every type of the program: what a list holds is not always in its type;
//   - a function that comes from elsewhere: any that the program makes a value.
//
// An object that is written into a text is handed in the same way, to what makes the text.
//
// A function that a rule says the call runs is none of them: the paths go into it.
//
// Two things are not seen: what an object of a library was given before (a map made with a comparator), at a later call on it; and that a
// value of no stated type is a function. It is taken for an object.
func init() {
	registerAttrs(&heldAttr{Name: "calledBack", Carriers: kinds(KindValue), Asked: true, Joined: true, Keys: func(gr *Graph, n uint32, visit func(string)) {
		for _, x := range gr.calledBackAt(n) {
			visit(hex.EncodeToString(gr.cl.Nodes.Key[x][:]))
		}
	}})
}

// calledBack is what the attribute calledBack is made of, built where it is first asked.
type calledBack struct {
	once    sync.Once
	methods map[string][]uint32 // the methods with a body, by the key of their type
	nodes   map[string][]uint32 // the dispatch nodes, by the key of theirs
	named   map[uint32]string   // the key of a type's declaration
	values  []uint32            // the functions that the program makes values
	any     []uint32            // the methods that libraries call on any object
	mu      sync.Mutex
	of      map[string][]uint32 // by the key of a type
}

func (gr *Graph) calledBackOf() *calledBack {
	c := &gr.back
	c.once.Do(func() {
		c.methods, c.nodes, c.named, c.of = map[string][]uint32{}, map[string][]uint32{}, map[uint32]string{}, map[string][]uint32{}
		for k, n := range gr.typeByKey {
			if n != noType {
				c.named[n] = k
			}
		}
		for n, k := range gr.Kinds {
			x := uint32(n)
			if k != KindCallable {
				continue
			}
			if gr.Fn(x) {
				made := gr.sigClosures[x]
				gr.Rev.Edges(x, graphaccess.FamLink, func(e uint32) {
					made = made || callKinds[gr.Rev.Kind[e]] && gr.Rev.Aux[e]&model.AuxCreation != 0
				})
				if made {
					c.values = append(c.values, x)
				}
			}
			t, ok := gr.recvType(x)
			if !ok {
				continue
			}
			t, _, _ = strings.Cut(t, "[")
			switch {
			case gr.Fn(x):
				c.methods[t] = append(c.methods[t], x)
				if l, ok := gr.languageOf(x); ok && stdlib.OnAnyObject(gr.langNames[l], gr.ownName(x)) {
					c.any = append(c.any, x)
				}
			case x < uint32(len(gr.cl.Nodes.Kind)) && gr.cl.Nodes.Kind[x] == model.LinkUnitDispatch:
				c.nodes[t] = append(c.nodes[t], x)
			}
		}
		c.values, c.any = sortedUnique(c.values), sortedUnique(c.any)
	})
	return c
}

func sortedUnique(xs []uint32) []uint32 {
	slices.Sort(xs)
	return slices.Compact(xs)
}

// runnableOn are the functions of the program that code which has a value of type t could run on it.
func (gr *Graph) runnableOn(t string) []uint32 {
	c := gr.calledBackOf()
	t, _, _ = strings.Cut(t, "[")
	c.mu.Lock()
	defer c.mu.Unlock()
	if out, ok := c.of[t]; ok {
		return out
	}
	out := slices.Clone(c.methods[t])
	if d, ok := gr.typeByKey[t]; ok && d != noType {
		seen := map[uint32]bool{d: true}
		for next := []uint32{d}; len(next) > 0; next = next[1:] {
			for _, fam := range []graphaccess.Family{graphaccess.FamLink, FamImplements} {
				gr.Rev.Edges(next[0], fam, func(e uint32) {
					k := gr.Rev.Kind[e]
					if s := gr.Rev.To[e]; !seen[s] && (fam == FamImplements || k == model.EdgeTInherits || k == model.EdgeTImplements || k == model.EdgeTEmbeds) {
						seen[s] = true
						next = append(next, s)
						out = append(out, c.methods[c.named[s]]...)
					}
				})
			}
		}
	}
	for _, x := range c.nodes[t] {
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
			if to := gr.Fwd.To[r]; gr.Fn(to) {
				out = append(out, to)
			}
		})
	}
	c.of[t] = sortedUnique(out)
	return c.of[t]
}

// ownName is the name of callable n without its type and its parameters.
func (gr *Graph) ownName(n uint32) string {
	name := query.WithoutParams(gr.keys[n])
	return name[strings.LastIndexAny(name, "./:")+1:]
}

// calledBackAt are the functions that node n could run so; none where it is no call into code outside.
func (gr *Graph) calledBackAt(n uint32) []uint32 {
	f, i, ok := gr.opOf(n)
	if !ok {
		return nil
	}
	var out []uint32
	b := f.b
	written := false // the language makes a text of an object
	if call := gr.Op[n] == model.OpCall || gr.Op[n] == model.OpOpaqueCall; call && !gr.runsOutside(n) {
		return nil
	} else if !call {
		if gr.Op[n] != model.OpConvert || model.ConvertKind(b.Ops.Sub[i]) != model.ConvertCoerce {
			return nil
		}
		written = true
	}
	gr.Rev.Edges(f.value(i), graphaccess.FamOperand, func(e uint32) {
		if r := model.OperandRole(gr.Rev.Aux[e]); !written && r != model.RoleArg && r != model.RoleReceiver {
			return
		}
		_, v, ok := gr.opOf(gr.Rev.To[e])
		if !ok || gr.Owner[gr.Rev.To[e]] != gr.Owner[n] {
			return
		}
		x := uint32(source(b, model.OpIx(v)))
		made := false
		gr.Fwd.Edges(f.value(x), graphaccess.FamLink, func(k uint32) {
			if callKinds[gr.Fwd.Kind[k]] && gr.Fwd.Aux[k]&model.AuxCreation != 0 && gr.Fn(gr.Fwd.To[k]) {
				made, out = true, append(out, gr.Fwd.To[k])
			}
		})
		if made {
			return
		}
		t := b.Ops.Type[x]
		if t == model.NoType || int(t) >= len(b.Types.Kind) {
			out = append(out, gr.calledBackOf().any...)
			return
		}
		kind, basic := b.Types.Kind[t], b.Types.Basic[t]
		if kind == model.TypeFunc {
			out = append(out, gr.calledBackOf().values...)
			return
		}
		if kind == model.TypeBasic && basic != model.BasicAny && basic != model.BasicObject && basic != model.BasicUnknown {
			return
		}
		names, _ := namedTypes(&b.Types, &b.TypeMembers, t, func(s model.SymIx) (string, bool) { return symKey(b, s) })
		own := len(names) > 0
		for _, k := range names {
			_, declared := gr.ownTypes.types[k]
			own = own && declared
			out = append(out, gr.runnableOn(k)...)
		}
		if !own { // it may hold, or be, an object of any type
			out = append(out, gr.calledBackOf().any...)
		}
	})
	// a function that a rule says the call runs is followed there: nothing of it is left to chance
	stated := map[uint32]bool{}
	gr.Fwd.Edges(n, FamCallbackEntry, func(e uint32) { stated[gr.Owner[gr.Fwd.To[e]]] = true })
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if gr.Fwd.Kind[e] != model.EdgeKCallback || gr.Fwd.Aux[e]&model.AuxCreation != 0 {
			return
		}
		if x := gr.Fwd.To[e]; gr.Kinds[x] == KindCallable && gr.Fn(x) {
			stated[x] = true
		} else if gr.Kinds[x] == KindCallable {
			gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) { stated[gr.Fwd.To[r]] = true })
		}
	})
	return slices.DeleteFunc(sortedUnique(out), func(x uint32) bool { return stated[x] })
}

// runsOutside reports whether call n may run code outside: a library's function, what a library has for a type of its own, or a callee that
// is not known. A call of a type of the program runs code of the program, or of a module that knows it.
func (gr *Graph) runsOutside(n uint32) bool {
	rows, outside := false, false
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if k := gr.Fwd.Kind[e]; !callKinds[k] || k == model.EdgeKCallback || gr.Fwd.Aux[e]&model.AuxCreation != 0 {
			return
		}
		rows = true
		if gr.Kinds[x] == KindCallable && !gr.Fn(x) {
			_, typed := gr.recvType(x)
			outside = outside || gr.cl.Nodes.Kind[x] != model.LinkUnitDispatch || !typed || gr.libraryType(x)
		}
	})
	return outside || !rows
}
