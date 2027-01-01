package memgraph

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/activerecord"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Stored pointers that code follows one after the other: a domain names a project, the project a group, and what the domain is good for hangs on
// the group. Whoever moves the project changes that, and may never have seen the domain.
//
//   - step: store call b loads the row that column p of a row names which store call a loaded: b joins by p, or b asks for the key that p
//     refers to, and the value compared came out of a's rows as the member of the name of p (nextOf). One statement that joins by two
//     pointers takes both steps;
//   - a value is followed out of the function that loads it to its callers, and then down into what it is given to, never up again (rowsOf):
//     so a row is not taken for one that another caller had;
//   - movers: the store calls that write the second pointer in a row that stands. An insert makes a new row and moves nothing.
//
// A column of a name on an object that is not known may be one of these too: such writes are told apart (possible).

// pointers is one run of the question.
type pointers struct {
	gr      *Graph
	refs    map[uint32][]uint32     // column → the columns it refers to
	coll    map[uint32]uint32       // column → its table
	loads   map[uint32]*loaded      // store call → what it reads
	keyed   map[uint32][]comparedBy // value → the store calls that compare a column with it
	inside  map[uint32]*rowUse      // value a function has (a parameter's, a store call's, a call's result) → what it does with it
	next    map[uint32][]stepTo
	comes   map[uint32]map[uint32]bool // table → the functions that come to a store call on it
	jobs    map[uint32][]uint32        // function run later → the calls that hand it over
	routes  map[uint32]bool            // function that serves a route → something in front of each can refuse
	from    map[uint32]runFrom
	objects map[uint32]map[uint32]bool // write of an attribute → the tables its object is known to come out of
}

// loaded is a store call that reads rows.
type loaded struct {
	tables map[uint32]bool
	by     map[uint32]bool // the pointers it joins by
}

// comparedBy is a store call that reads rows of which column is a value.
type comparedBy struct{ call, column uint32 }

// stepTo is a store call reached, and the pointer it was reached by.
type stepTo struct{ call, by uint32 }

// rowUse is what a function does with a value: where a store call compares it, where it is handed on and given back, each with the member of it that
// was taken last ("": the value itself).
type rowUse struct {
	compared, to []rowPart
	back         []rowPart // result slots
}

type rowPart struct {
	node   uint32 // a value, a parameter's value, a result slot
	member string
}

// fewNames is how many tables may have a column of one name for an attribute of that name to say which table it is of, and how many such writes are
// told however many tables have it: in this many somebody looks for himself. More are counted, not listed.
const fewNames = 5

// ChangeablePointers answers query.ChangeablePointersAnswer for the files whose path begins with in ("": all).
func (r *reader) ChangeablePointers(ctx context.Context, in string) (*query.ChangeablePointersAnswer, error) {
	return r.gr.changeablePointers(ctx, in)
}

type pointerPair struct{ p, q uint32 }

func (gr *Graph) changeablePointers(ctx context.Context, in string) (*query.ChangeablePointersAnswer, error) {
	ans := &query.ChangeablePointersAnswer{}
	if gr.persist.rec == nil {
		return ans, nil
	}
	t := &pointers{gr: gr, refs: map[uint32][]uint32{}, coll: map[uint32]uint32{}, loads: map[uint32]*loaded{}, keyed: map[uint32][]comparedBy{}, inside: map[uint32]*rowUse{},
		next: map[uint32][]stepTo{}, comes: map[uint32]map[uint32]bool{}, from: map[uint32]runFrom{}, objects: map[uint32]map[uint32]bool{}}
	t.readColumns()
	ans.References = len(t.refs)
	t.readLoads()
	t.readEntries()
	reads, followed, err := t.pairs(ctx)
	if err != nil {
		return nil, err
	}
	ans.Followed = followed
	movers, possible := t.movers(), t.possible()
	handle := func(n uint32) string { return gr.handle(n).String() }
	rows := map[uint32]*query.ChangeablePointer{}
	for k, rs := range reads {
		h := query.HangingPointer{Column: gr.persistName(k.p), From: query.ReadFromChecked}
		jobs := map[uint32]bool{}
		for _, r := range slices.SortedFunc(maps.Keys(rs), func(a, b [2]uint32) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) }) {
			if in != "" {
				if _, file, _, err := gr.callableNames(ctx, gr.Owner[r[0]]); err != nil {
					return nil, err
				} else if !strings.HasPrefix(file, in) {
					continue
				}
			}
			h.Reads = append(h.Reads, query.PointerRead{First: handle(r[0]), Second: handle(r[1])})
			from := t.runFrom(gr.Owner[r[0]])
			if placeOrder[from.place] < placeOrder[h.From] {
				h.From = from.place
			}
			for j := range from.jobs {
				jobs[j] = true
			}
		}
		if len(h.Reads) == 0 {
			continue
		}
		for _, j := range slices.Sorted(maps.Keys(jobs)) {
			h.Enqueued = append(h.Enqueued, handle(j))
		}
		sees := t.comesTo(t.coll[k.p])
		for _, m := range movers[k.q] {
			if !sees[gr.Owner[m]] {
				h.Unseen++
			}
		}
		row := rows[k.q]
		if row == nil {
			row = &query.ChangeablePointer{Column: gr.persistName(k.q)}
			for _, m := range movers[k.q] {
				row.Movers = append(row.Movers, handle(m))
			}
			name := plainName(t.columnName(k.q))
			for f := range t.coll {
				if plainName(t.columnName(f)) == name {
					row.Namesakes++
				}
			}
			for _, m := range possible[name] {
				switch of, err := t.rowsOf(ctx, m); {
				case err != nil:
					return nil, err
				case of[t.coll[k.q]]:
					row.Setters = append(row.Setters, handle(m))
				default:
					row.Possible = append(row.Possible, handle(m))
				}
			}
			if row.Namesakes > fewNames && len(row.Possible) > fewNames {
				row.Possible, row.PossibleLeftOut = nil, len(row.Possible)
			}
			rows[k.q] = row
		}
		row.Hanging = append(row.Hanging, h)
	}
	for _, row := range rows {
		slices.SortFunc(row.Hanging, func(a, b query.HangingPointer) int {
			return cmp.Or(cmp.Compare(placeOrder[a.From], placeOrder[b.From]), cmp.Compare(len(b.Reads), len(a.Reads)), cmp.Compare(a.Column, b.Column))
		})
		ans.Rows = append(ans.Rows, *row)
	}
	slices.SortFunc(ans.Rows, func(a, b query.ChangeablePointer) int {
		return cmp.Or(cmp.Compare(changed(a), changed(b)), cmp.Compare(len(b.Hanging), len(a.Hanging)), cmp.Compare(a.Column, b.Column))
	})
	return ans, nil
}

// changed is 0 for a pointer that something is known to change, 1 for one that something may, 2 for one that one of many
// writes may that are only counted, 3 for one of which nothing is known to: a row that
// is made once and stays where it is.
func changed(r query.ChangeablePointer) int {
	switch {
	case len(r.Movers)+len(r.Setters) > 0:
		return 0
	case len(r.Possible) > 0:
		return 1
	case r.PossibleLeftOut > 0:
		return 2
	}
	return 3
}

// placeOrder is the order of the places a read is run from, the least guarded first.
var placeOrder = map[query.ReadFrom]int{query.ReadFromJob: 0, query.ReadFromOpen: 1, query.ReadFromUnknown: 2, query.ReadFromChecked: 3}

// pairs are the store calls by which code goes through pointer p and then through q, and how many pointers it follows at all.
func (t *pointers) pairs(ctx context.Context) (map[pointerPair]map[[2]uint32]bool, int, error) {
	reads := map[pointerPair]map[[2]uint32]bool{}
	followed := map[uint32]bool{}
	note := func(p, q, a, b uint32) {
		if t.coll[p] == t.coll[q] || !t.leads(p, q) {
			return // a tree: a row of the table names another
		}
		k := pointerPair{p, q}
		if reads[k] == nil {
			reads[k] = map[[2]uint32]bool{}
		}
		reads[k][[2]uint32{a, b}] = true
	}
	for _, a := range slices.Sorted(maps.Keys(t.loads)) {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		l := t.loads[a]
		for p := range l.by {
			followed[p] = true
			for q := range l.by {
				note(p, q, a, a)
			}
			for _, s := range t.nextOf(a) {
				note(p, s.by, a, s.call)
			}
		}
		for _, s := range t.nextOf(a) {
			followed[s.by] = true
			if l.by[s.by] {
				continue
			}
			for _, u := range t.nextOf(s.call) {
				note(s.by, u.by, s.call, u.call)
			}
			for q := range t.loads[s.call].by {
				note(s.by, q, s.call, s.call)
			}
		}
	}
	return reads, len(followed), nil
}

// runFrom is from where a function is run: the least guarded place, and the calls that hand over the jobs among them.
type runFrom struct {
	place query.ReadFrom
	jobs  map[uint32]bool
}

// readEntries reads which functions are jobs, by the calls of a library that hand work over (LabelSchedule; what registers a route runs a function later too, and is
// none), and which serve a route, by whether something in front
// of it can refuse.
func (t *pointers) readEntries() {
	gr := t.gr
	t.jobs, t.routes = map[uint32][]uint32{}, map[uint32]bool{}
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil || gr.testCode(uint32(c)) {
			continue
		}
		l := &f.x.Library
		for r := range l.Call {
			if l.End[r] != model.EndCallback || !slices.Contains(gr.labels[f.value(uint32(l.Call[r]))], model.LabelSchedule) {
				continue
			}
			v, ok := f.b.CallOperand(l.Call[r], l.To[r])
			if !ok || int(v) >= len(f.b.Ops.Kind) {
				continue
			}
			gr.Fwd.Edges(f.value(uint32(v)), graphaccess.FamLink, func(e uint32) {
				g := gr.Fwd.To[e]
				if gr.Kinds[g] != KindCallable {
					return
				}
				by := t.jobs[g]
				if uint32(gr.cl.Nodes.Flags[c])&entryKindBits["Init"] == 0 { // what runs as the program starts makes the job known, it wants nothing done
					by = append(by, f.value(uint32(l.Call[r])))
				}
				t.jobs[g] = by
			})
		}
	}
	for n, k := range gr.Kinds {
		if k != KindWiring {
			continue
		}
		w, i, ok := gr.wiringOf(uint32(n))
		if !ok || w.Entry[i] == model.EntryInvalid {
			continue
		}
		guarded := false
		if x, ok := gr.wiringItem(uint32(n)); ok && gr.wiring.rec != nil && int(x) < len(gr.wiring.rec.Front) {
			w := gr.wiring.rec
			for k := w.Front[x].Off; k < w.Front[x].Off+w.Front[x].N; k++ {
				guarded = guarded || w.FrontRefuse[k] == model.FrontYes
			}
		}
		gr.Fwd.Edges(uint32(n), FamHandler, func(e uint32) {
			g := gr.Fwd.To[e]
			if gr.Kinds[g] != KindCallable {
				return
			}
			switch {
			case gr.routeHandlers[g] && w.Entry[i] == model.EntryHTTPRoute:
				before, seen := t.routes[g]
				t.routes[g] = guarded && (before || !seen)
			case w.Entry[i] == model.EntryConsumer || w.Entry[i] == model.EntryScheduled:
				t.jobs[g] = append(t.jobs[g], []uint32{}...)
			}
		})
	}
}

// runFrom is from where callable c is run, up its callers as far as a job or what serves a route.
func (t *pointers) runFrom(c uint32) runFrom {
	if got, ok := t.from[c]; ok {
		return got
	}
	gr := t.gr
	out := runFrom{place: query.ReadFromUnknown, jobs: map[uint32]bool{}}
	checked := false
	least := func(p query.ReadFrom) {
		if placeOrder[p] < placeOrder[out.place] {
			out.place = p
		}
	}
	seen, queue := map[uint32]bool{c: true}, []uint32{c}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if by, ok := t.jobs[n]; ok {
			least(query.ReadFromJob)
			for _, j := range by {
				out.jobs[j] = true
			}
			continue // who hands it over is another place
		}
		if guarded, ok := t.routes[n]; ok {
			if guarded {
				checked = true
			} else {
				least(query.ReadFromOpen)
			}
		}
		gr.eachEdge(&gr.Rev, n, graphaccess.FamCall, func(a *Adj, e uint32) {
			if m := a.To[e]; gr.Kinds[m] == KindCallable && !seen[m] && !gr.testCode(m) {
				seen[m] = true
				queue = append(queue, m)
			}
		})
	}
	if out.place == query.ReadFromUnknown && checked {
		out.place = query.ReadFromChecked
	}
	t.from[c] = out
	return out
}

func (t *pointers) readColumns() {
	gr := t.gr
	for n, k := range gr.Kinds {
		switch c := uint32(n); k {
		case KindCollection:
			gr.Fwd.Edges(c, FamCollField, func(e uint32) { t.coll[gr.Fwd.To[e]] = c })
		case KindStoreField:
			gr.Fwd.Edges(c, FamStoreRef, func(e uint32) { t.refs[c] = append(t.refs[c], gr.Fwd.To[e]) })
		default:
		}
	}
}

// leads reports whether the row that pointer p names has pointer q.
func (t *pointers) leads(p, q uint32) bool {
	return p != q && len(t.refs[q]) > 0 && slices.ContainsFunc(t.refs[p], func(to uint32) bool { return t.coll[to] == t.coll[q] })
}

func (t *pointers) readLoads() {
	gr := t.gr
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil || gr.testCode(uint32(c)) {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall {
				continue
			}
			n := f.value(uint32(i))
			l := &loaded{tables: map[uint32]bool{}, by: map[uint32]bool{}}
			gr.Fwd.Edges(n, FamStoreTouch, func(e uint32) {
				if gr.Fwd.Aux[e]&(1<<uint32(model.StoreModeRead)) != 0 {
					l.tables[gr.Fwd.To[e]] = true
				}
			})
			if len(l.tables) == 0 {
				continue
			}
			gr.Fwd.Edges(n, FamStoreUse, func(e uint32) {
				p, aux := gr.Fwd.To[e], gr.Fwd.Aux[e]
				if aux&(1<<uint32(model.StoreRoleKey)|1<<uint32(model.StoreRoleFilter)) == 0 {
					return
				}
				if l.tables[t.coll[p]] && slices.ContainsFunc(t.refs[p], func(to uint32) bool { return to != p && t.coll[to] != t.coll[p] && l.tables[t.coll[to]] }) {
					l.by[p] = true
				}
				if s := gr.Fwd.Slot[e]; aux&(1<<uint32(model.StoreRoleKey)) != 0 && s != model.NoIndex {
					if v, ok := f.b.CallOperand(model.OpIx(i), s); ok && int(v) < len(f.b.Ops.Kind) {
						for _, v := range t.listed(f, uint32(v), aux>>20) {
							t.keyed[v] = append(t.keyed[v], comparedBy{n, p})
						}
					}
				}
			})
			t.loads[n] = l
		}
	}
}

// listed is value v of f, or the element of the list literal that v is which place names: one more than its index (0: v itself).
func (t *pointers) listed(f *fnInfo, v, place uint32) []uint32 {
	if place == 0 || f.b.Ops.Kind[v] != model.OpConstructCollection {
		return []uint32{f.value(v)}
	}
	var out []uint32
	t.gr.Rev.Edges(f.value(v), FamPutInto, func(e uint32) { out = append(out, t.gr.Rev.To[e]) })
	if int(place) <= len(out) && len(out) > 0 {
		return out[place-1 : place]
	}
	return out
}

// nextOf are the store calls that load a row which a pointer in the rows of call a names.
func (t *pointers) nextOf(a uint32) []stepTo {
	if got, ok := t.next[a]; ok {
		return got
	}
	gr := t.gr
	found := map[stepTo]bool{}
	tables := t.loads[a].tables
	hit := func(at rowPart) {
		for _, k := range t.keyed[at.node] {
			if k.call == a {
				continue
			}
			if at.member == "" && tables[t.coll[k.column]] { // the row itself, whose association is asked for
				for q := range t.loads[k.call].by {
					if t.coll[q] == t.coll[k.column] {
						found[stepTo{k.call, q}] = true
					}
				}
			}
			for q := range t.refs {
				if tables[t.coll[q]] && at.member != "" && plainName(at.member) == plainName(t.columnName(q)) && slices.Contains(t.refs[q], k.column) {
					found[stepTo{k.call, q}] = true
				}
			}
		}
	}
	type state struct {
		rowPart
		down bool
	}
	seen, queue := map[state]bool{}, []state{{rowPart: rowPart{node: a}}}
	seen[queue[0]] = true
	push := func(s state) {
		if !seen[s] {
			seen[s] = true
			queue = append(queue, s)
		}
	}
	last := func(s state, m string) string {
		if m != "" {
			return m
		}
		return s.member
	}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		p := t.insideOf(s.node)
		for _, c := range p.compared {
			hit(rowPart{c.node, last(s, c.member)})
		}
		for _, c := range p.to {
			push(state{rowPart{c.node, last(s, c.member)}, true})
		}
		if s.down {
			continue
		}
		for _, c := range p.back {
			gr.eachEdge(&gr.Fwd, c.node, FamRet, func(a *Adj, e uint32) {
				if v := a.To[e]; gr.Kinds[v] == KindValue && !gr.testCode(v) {
					push(state{rowPart{v, last(s, c.member)}, false})
				}
			})
		}
	}
	out := slices.SortedFunc(maps.Keys(found), func(a, b stepTo) int { return cmp.Or(cmp.Compare(a.call, b.call), cmp.Compare(a.by, b.by)) })
	t.next[a] = out
	return out
}

// insideOf is what the function that has value v does with it.
func (t *pointers) insideOf(v uint32) *rowUse {
	if got, ok := t.inside[v]; ok {
		return got
	}
	gr := t.gr
	out := &rowUse{}
	t.inside[v] = out
	f, _, ok := gr.opOf(v)
	if !ok || f.absent || f.x == nil {
		return out
	}
	seen, queue := map[rowPart]bool{{v, ""}: true}, []rowPart{{v, ""}}
	push := func(n uint32, member string) {
		if s := (rowPart{n, member}); gr.Kinds[n] == KindValue && gr.Owner[n] == gr.Owner[v] && !seen[s] {
			seen[s] = true
			queue = append(queue, s)
		}
	}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		for _, fam := range []graphaccess.Family{graphaccess.FamDefUse, graphaccess.FamMerge, FamLibFlow} {
			gr.Fwd.Edges(s.node, fam, func(e uint32) { push(gr.Fwd.To[e], s.member) })
		}
		gr.Fwd.Edges(s.node, graphaccess.FamOperand, func(e uint32) {
			u := gr.Fwd.To[e]
			if gr.Kinds[u] != KindValue {
				return
			}
			_, w, _ := gr.opOf(u)
			switch role := model.OperandRole(gr.Fwd.Aux[e]); {
			case role == model.RoleFlow:
				push(u, s.member)
			case role == model.RoleStored && (f.b.Ops.Kind[w] == model.OpDefine || f.b.Ops.Kind[w] == model.OpAssign):
				push(u, s.member)
				direct := false
				gr.Fwd.Edges(u, graphaccess.FamDefUse, func(uint32) { direct = true })
				if !direct { // a local whose address is taken: its uses read memory
					for _, v := range usesOfLocals(f, map[model.LocalIx]bool{model.LocalIx(f.b.Ops.A[w]): true}) {
						push(v, s.member)
					}
				}
			case role == model.RoleBase && f.b.Ops.Kind[w] == model.OpFieldRead:
				name, _ := gr.memberName(u)
				push(u, name)
			case role == model.RoleBase && f.b.Ops.Kind[w] == model.OpElemRead:
				push(u, s.member)
			case role == model.RoleReceiver && f.b.Ops.Kind[w] == model.OpCall:
				for _, v := range t.filled(f, w) {
					push(v, "")
				}
			}
		})
		if len(t.keyed[s.node]) > 0 {
			out.compared = append(out.compared, s)
		}
		gr.eachEdge(&gr.Fwd, s.node, FamArg, func(a *Adj, e uint32) { out.to = append(out.to, rowPart{a.To[e], s.member}) })
		gr.Fwd.Edges(s.node, FamReturn, func(e uint32) { out.back = append(out.back, rowPart{gr.Fwd.To[e], s.member}) })
	}
	return out
}

// filled are the uses of the locals whose addresses call c of f is given, where a library's method is called on rows: rows.Scan(&p.ID, &p.GroupID)
// makes p the row.
func (t *pointers) filled(f *fnInfo, c uint32) []uint32 {
	gr := t.gr
	own := false
	gr.bindCallees(f.value(c), func(callee) { own = true })
	if own {
		return nil
	}
	o := &f.b.Ops
	locals := map[model.LocalIx]bool{}
	address := func(v uint32) {
		for int(v) < len(o.Kind) && o.Kind[v] == model.OpAddrField {
			v = uint32(o.A[v])
		}
		if int(v) < len(o.Kind) && o.Kind[v] == model.OpAddrLocal {
			locals[model.LocalIx(o.A[v])] = true
		}
	}
	for _, s := range shapeOf(f.b, c, false).args {
		v, ok := f.b.CallOperand(model.OpIx(c), s)
		if !ok || int(v) >= len(o.Kind) {
			continue
		}
		address(uint32(v))
		if o.Kind[v] == model.OpConstructCollection {
			gr.Rev.Edges(f.value(uint32(v)), graphaccess.FamOperand, func(e uint32) {
				if g, i, ok := gr.opOf(gr.Rev.To[e]); ok && g == f {
					for int(i) < len(o.Kind) && o.Kind[i] == model.OpConvert {
						i = uint32(o.A[i])
					}
					address(i)
				}
			})
		}
	}
	return usesOfLocals(f, locals)
}

func usesOfLocals(f *fnInfo, locals map[model.LocalIx]bool) []uint32 {
	var out []uint32
	for i, k := range f.b.Ops.Kind {
		if k == model.OpUse && locals[model.LocalIx(f.b.Ops.A[i])] {
			out = append(out, f.value(uint32(i)))
		}
	}
	return out
}

// movers are, by column, the store calls that write it in a row that stands.
func (t *pointers) movers() map[uint32][]uint32 {
	gr := t.gr
	out := map[uint32][]uint32{}
	for q := range t.refs {
		gr.Rev.Edges(q, FamStoreUse, func(e uint32) {
			n, aux := gr.Rev.To[e], gr.Rev.Aux[e]
			if gr.testCode(n) {
				return
			}
			updates := aux&(1<<uint32(model.StoreRoleUpsert)) != 0
			gr.Fwd.Edges(n, FamStoreTouch, func(k uint32) {
				updates = updates || gr.Fwd.To[k] == t.coll[q] && gr.Fwd.Aux[k]&(1<<uint32(model.StoreModeUpdate)) != 0 && aux&(1<<uint32(model.StoreRoleWritten)) != 0
			})
			if updates && !slices.Contains(out[q], n) {
				out[q] = append(out[q], n)
			}
		})
		slices.Sort(out[q])
	}
	return out
}

// possible are, by the plain name of a pointer, the writes that may be one of it: o.group = g sets group_id.
func (t *pointers) possible() map[string][]uint32 {
	all := t.gr.writesByName()
	out := map[string][]uint32{}
	for q := range t.refs {
		name := plainName(t.columnName(q))
		out[name] = writesOf(all, name)
	}
	return out
}

// writesOf are the writes of all that may be one of the column with plain name name: those of its own name, and, of a reference, of what it refers to.
func writesOf(all map[string][]uint32, name string) []uint32 {
	out := slices.Clone(all[name])
	if it, ref := strings.CutSuffix(name, "id"); ref && it != "" {
		for _, n := range all[it] {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// writesByName are, by plain name, the writes of a member or an attribute on an object whose class is not known, o.group = g, and the calls on one
// that save a record and are given it by name, o.update!(group: g).
func (gr *Graph) writesByName() map[string][]uint32 {
	out := map[string][]uint32{}
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil || gr.testCode(uint32(c)) {
			continue
		}
		for r, op := range f.b.CallArgs.Op { // file.update!(package_id: p), where update! is not known
			name := plainName(f.b.Keyword(r))
			if name == "" || int(op) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[op] != model.OpOpaqueCall || ofReceiver(f, uint32(op)) ||
				!slices.Contains(activerecord.Saving, opaqueName(f, uint32(op))) {
				continue // (where(package_id: p) changes nothing)
			}
			if n := f.value(uint32(op)); !slices.Contains(out[name], n) {
				out[name] = append(out[name], n)
			}
		}
		for i, k := range f.b.Ops.Kind {
			n, name := f.value(uint32(i)), ""
			switch {
			case k == model.OpFieldWrite:
				if outside, ok := gr.fieldOutside(n); ok && !outside {
					continue // of a type of the program
				}
				if b := uint32(f.b.Ops.A[i]); b < uint32(len(f.b.Ops.Kind)) && f.b.Ops.Kind[b] == model.OpConstructObject {
					continue // a new object is put together: no row that stands
				}
				name, _ = gr.memberName(n)
			case k == model.OpOpaqueCall:
				set, is := strings.CutSuffix(opaqueName(f, uint32(i)), "=")
				if !is || ofReceiver(f, uint32(i)) {
					continue // (of the object itself, as in an alias of the writer: its class is the one the method is in)
				}
				name = set
			default:
				continue
			}
			if name = plainName(name); name != "" && !slices.Contains(out[name], n) {
				out[name] = append(out[name], n)
			}
		}
	}
	return out
}

// PossibleWriters answers query.PossibleWriters for the field of handle h; byName are WritesByName's.
func (r *reader) PossibleWriters(ctx context.Context, h string, byName map[string][]uint32) (*query.PossibleWriters, error) {
	gr := r.gr
	n, err := gr.nodeOfHandle(h)
	if err != nil {
		return nil, err
	}
	out := &query.PossibleWriters{}
	if gr.persist.rec == nil || gr.Kinds[n] != KindStoreField {
		return out, nil
	}
	t := &pointers{gr: gr, refs: map[uint32][]uint32{}, coll: map[uint32]uint32{}, objects: map[uint32]map[uint32]bool{}}
	t.readColumns()
	name := plainName(t.columnName(n))
	for f := range t.coll {
		if plainName(t.columnName(f)) == name {
			out.Namesakes++
		}
	}
	for _, m := range writesOf(byName, name) {
		of, err := t.rowsOf(ctx, m)
		if err != nil {
			return nil, err
		}
		if len(of) == 0 || of[t.coll[n]] { // of another table's row it is none
			out.Calls = append(out.Calls, gr.handle(m).String())
		}
	}
	return out, nil
}

// WritesByName are the writes by the name that they set, on objects of which it is not known what they are.
func (r *reader) WritesByName(context.Context) (map[string][]uint32, error) {
	return r.gr.writesByName(), nil
}

// ofReceiver reports whether call i of f is on the object that f is a method of.
func ofReceiver(f *fnInfo, i uint32) bool {
	v, ok := f.b.CallOperand(model.OpIx(i), 1)
	if !ok || int(v) >= len(f.b.Ops.Kind) {
		return false
	}
	if k := f.b.Ops.Kind[v]; k == model.OpParam {
		return model.ParamKind(f.b.Ops.Sub[v]) == model.ParamReceiver
	} else if k != model.OpUse {
		return false
	}
	set, got := cellbind.OriginSet(f.x, uint32(v), 0)
	return got && cellbind.AllMembers(f.x, set, func(m uint32) bool {
		op := uint32(f.x.Objects.Op[m])
		return f.x.Objects.Kind[m] == model.ObjParam && op < uint32(len(f.b.Ops.Kind)) && model.ParamKind(f.b.Ops.Sub[op]) == model.ParamReceiver
	})
}

// rowsOf are the tables out of which a known way brings the object that write m sets an attribute of: where its value comes from, asked as any
// question for origins is. There may be other ways that are not known.
func (t *pointers) rowsOf(ctx context.Context, m uint32) (map[uint32]bool, error) {
	if got, ok := t.objects[m]; ok {
		return got, nil
	}
	gr := t.gr
	f, i, _ := gr.opOf(m)
	v := f.b.Ops.A[i] // of a field write
	if f.b.Ops.Kind[i] != model.OpFieldWrite {
		v, _ = f.b.CallOperand(model.OpIx(i), 1)
	}
	out := map[uint32]bool{}
	t.objects[m] = out
	if int(v) >= len(f.b.Ops.Kind) {
		return out, nil
	}
	d, err := Query("origins")
	if err != nil {
		return nil, err
	}
	res, err := gr.Run(ctx, d, []uint32{f.value(uint32(v))})
	if err != nil {
		return nil, err
	}
	for end := range res.Ends {
		if c, ok := t.coll[end]; ok {
			out[c] = true
		}
	}
	return out, nil
}

// opaqueName is the name that call i of f calls, whose callee is not known.
func opaqueName(f *fnInfo, i uint32) string {
	r := uint32(f.b.Ops.A[i])
	if r >= uint32(len(f.b.Opaques.Sym)) || f.b.Opaques.Sym[r] == model.NoSym {
		return ""
	}
	s := f.b.Syms.Name[f.b.Opaques.Sym[r]]
	if s == model.NoStr {
		return ""
	}
	return f.b.Strings.At(s)
}

// comesTo are the functions that come to a store call on table c, by what they call.
func (t *pointers) comesTo(c uint32) map[uint32]bool {
	if got, ok := t.comes[c]; ok {
		return got
	}
	gr := t.gr
	out := map[uint32]bool{}
	var queue []uint32
	push := func(n uint32) {
		if n != model.NoIndex && !out[n] {
			out[n] = true
			queue = append(queue, n)
		}
	}
	gr.Rev.Edges(c, FamStoreTouch, func(e uint32) { push(gr.Owner[gr.Rev.To[e]]) })
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		gr.eachEdge(&gr.Rev, n, graphaccess.FamCall, func(a *Adj, e uint32) {
			if m := a.To[e]; gr.Kinds[m] == KindCallable {
				push(m)
			}
		})
	}
	t.comes[c] = out
	return out
}

// columnName is the name of column f without its table.
func (t *pointers) columnName(f uint32) string {
	name := t.gr.persistName(f)
	return name[strings.LastIndexByte(name, '.')+1:]
}

// plainName is name as its parts are, however they are joined: project_id, projectId and ProjectID are one.
func plainName(name string) string { return strings.ToLower(strings.ReplaceAll(name, "_", "")) }
