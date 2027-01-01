package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A dispatch call binds a candidate for the objects of the candidate's implementer types that reach its receiver
// (dispatchArrive). The candidate's receiver takes those objects, not every object the call's receiver holds: an
// object of another type runs its own type's candidate there, never this one. Before, the call's whole receiver
// flowed into every candidate it bound: an interface with n implementations, called on a value holding one object of
// each, made each implementation's receiver hold all n objects, and every method each calls on its receiver took
// them on (Keycloak's Java head: 295M members held by vars). A candidate a node stores with no implementer type
// (one a class written without a name runs, a closure that is its own type's member) runs for any receiver: its
// receiver takes every object. A creation not told apart by type (nil, an object of a type not stated, a function
// value, a container) may run any candidate: every candidate's receiver takes it.
//
// An object none of whose types the call's nodes store a candidate for, where the language checks the receiver's type
// and the object's type states its whole supertype chain in the graph (every base resolved to a repository type, at
// any depth), is of no type the receiver can be: it reached the receiver through a place the run does not tell apart
// (a cast, a container, a field of a wider type), and runs nothing here. A subtype the index does not hold (a node
// open for a parse recovery, a missing type) is never its type: the repository declares its type, so that openness
// opens the call, not this object's binding. Where a base of its type is not stated (a library type, a dependency
// missing, a type not resolved: chainOpen), the language does not check the type (the call's row is open for that) or
// the object's class may take its bases at run time (a node open for dynamic code), what it runs is not known: every
// candidate's receiver takes it, judged on the object's final types at the fixed point (recvUnmatched), as a call is
// opened for such an object (openUnmatched), since a conversion may give it a matching type later.
//
// A receiver var handing objects to candidates is a source: its members are indexed by their types, so an object
// arriving goes to the receivers of the candidates its types run (one lookup per type and node), and a candidate bound
// later takes the objects of the types that run it, never a scan of the source per candidate.

// vfRecvSrc is a receiver var handing its objects to dispatch candidates' receivers.
type vfRecvSrc struct {
	byType map[model.KeyHash][]uint32 // its objects of a named type, by each type they are of
	other  []uint32                   // its members not told apart by type
	sets   []*vfRecvSet               // the candidates' receivers, per nodes of the calls binding them
}

// vfRecvSet is a source's candidates' receivers at calls naming nodes: candidate → its receiver var.
type vfRecvSet struct {
	nodes   []uint32
	to      map[uint32]int32
	owners  map[model.KeyHash]bool // the classes declaring a candidate of nodes (inSubtree), listed once
	any     bool                   // what an object of no type the nodes store runs is not known (unknownRuns): every candidate takes it
	pending []uint32               // objects of no type the nodes store a candidate for when they arrived: judged at the fixed point
	loose   []uint32               // objects judged so: every candidate's receiver takes them
}

// recvInto hands candidate tf's receiver what receiver var from holds at a dispatch call naming nodes: the objects
// that run tf there. Each object is held once, in the candidate's receiver: no var stands between.
// sites are the value nodes of the calls binding tf through from (none: a hub's calls whose receiver is not known).
func (vf *valueFlow) recvInto(from int32, tf *fnInfo, nodes, sites []uint32) {
	t := vf.gr.Owner[tf.value(0)]
	if !vf.typedNodes(nodes) || vf.oneCandidate(nodes) {
		// every object reaching a call whose nodes store no candidate by type (each runs for any receiver) runs every
		// candidate; one reaching a call of one candidate runs it (or runs what the index does not know, and is handed
		// it as well): no object is held back, so none is indexed
		vf.flow(from, vf.v(tf.value(tf.recv)))
		vf.done.recvWhole++
		return
	}
	src := vf.recvSource(from)
	var set *vfRecvSet
	for _, s := range src.sets {
		if slices.Equal(s.nodes, nodes) {
			set = s
			break
		}
	}
	if set == nil {
		set = &vfRecvSet{nodes: nodes, to: map[uint32]int32{}, any: vf.unknownRuns(nodes, sites, true)}
		vf.done.recvFiltered++
		src.sets = append(src.sets, set)
		vf.bytes += 96 + 4*int64(len(nodes))
		vf.holdUnmatched(set, vf.vars[from].set)
	}
	if _, ok := set.to[t]; ok {
		return
	}
	to := vf.v(tf.value(tf.recv))
	set.to[t] = to
	vf.bytes += 16
	vf.steps++ // an edge made is work
	vf.add(to, src.other...)
	vf.add(to, set.loose...)
	// read from the stored candidate rows, not the nodes' lists (vfNode): a node is listed once an object of a type it
	// stores arrives (dispatchArrive), never for a binding alone (bindAll binds every candidate of nodes no object
	// of such a type may reach)
	gr := vf.gr
	if slices.ContainsFunc(nodes, func(x uint32) bool { return gr.candUntyped[[2]uint32{x, t}] }) {
		vf.add(to, vf.vars[from].set...)
	} else {
		for _, x := range nodes {
			for _, rt := range gr.candRecv[[2]uint32{x, t}] {
				vf.steps++ // a type looked up is work
				vf.add(to, src.byType[rt]...)
			}
		}
	}
	if r := vf.vars[from].why; r != model.ReasonInvalid {
		vf.setOpen(to, r)
	}
}

// typedNodes reports whether one of nodes stores a candidate for an implementer type (gr.candRecv).
func (vf *valueFlow) typedNodes(nodes []uint32) bool {
	return slices.ContainsFunc(nodes, func(x uint32) bool { return vf.typedNode[x] })
}

// oneCandidate reports whether nodes store one repository candidate between them.
func (vf *valueFlow) oneCandidate(nodes []uint32) bool {
	one := uint32(0)
	seen := false
	for _, x := range nodes {
		for _, tf := range vf.hub(x).cands {
			c := vf.gr.Owner[tf.value(0)]
			if seen && c != one {
				return false
			}
			one, seen = c, true
		}
	}
	return true
}

// recvSource is var from as a source, its members indexed once.
func (vf *valueFlow) recvSource(from int32) *vfRecvSrc {
	if src := vf.vars[from].src; src != nil {
		return src
	}
	src := &vfRecvSrc{byType: map[model.KeyHash][]uint32{}}
	vf.vars[from].src = src
	vf.bytes += 96
	vf.recvIndex(src, vf.vars[from].set)
	return src
}

// recvIndex indexes members d of a source by their types.
func (vf *valueFlow) recvIndex(src *vfRecvSrc, d []uint32) {
	for _, c := range d {
		if !vf.named[c] {
			src.other = append(src.other, c)
			vf.bytes += 4
			continue
		}
		for _, rt := range vf.types[c] {
			src.byType[rt] = append(src.byType[rt], c)
			vf.bytes += 4
		}
	}
}

// carryRecv hands members d, new in source src, to the receivers of the candidates they run.
func (vf *valueFlow) carryRecv(src *vfRecvSrc, d []uint32) {
	vf.recvIndex(src, d)
	for _, set := range src.sets {
		for _, c := range d {
			if !vf.named[c] {
				for _, to := range set.to {
					vf.add(to, c)
				}
				continue
			}
			for _, x := range set.nodes {
				nd := vf.node(x)
				for _, t := range nd.untyped {
					if to, ok := set.to[t]; ok {
						vf.add(to, c)
					}
				}
				for _, rt := range vf.types[c] {
					vf.recvOfType(set, nd, rt, c)
				}
			}
		}
		vf.holdUnmatched(set, d)
	}
}

// matchedAt reports whether one of named object c's types is one a node of nodes stores a candidate for.
func (vf *valueFlow) matchedAt(c uint32, nodes []uint32) bool {
	for _, x := range nodes {
		nd := vf.node(x)
		for _, rt := range vf.types[c] {
			if len(nd.byType[rt]) > 0 {
				return true
			}
		}
	}
	return false
}

// unknownRuns reports whether what an object of no type nodes store a candidate for runs at a call of sites naming them
// is not known: a node open for dynamic code (a class whose bases are computed at run time), or a call row open for a
// reason other than the node's own (the language does not check the receiver's type, a stub, a missing type:
// rowOpen). counted: the reason is counted (recvUnknown).
func (vf *valueFlow) unknownRuns(nodes, sites []uint32, counted bool) bool {
	gr := vf.gr
	why := ""
	for _, x := range nodes {
		if !closedCompl(gr.cl.Nodes.Compl[x]) && gr.cl.Nodes.Reason[x] == model.ReasonDynamicCode {
			why = "node " + gr.cl.Nodes.Reason[x].String()
			break
		}
	}
	for _, v := range sites {
		if why != "" {
			break
		}
		if r, open := rowOpen(gr, v); open && r != model.ReasonOpenDispatch {
			why = "row " + r.String()
		}
	}
	if why != "" && counted {
		if vf.done.recvUnknown == nil {
			vf.done.recvUnknown = map[string]int64{}
		}
		vf.done.recvUnknown[why]++
	}
	return why != ""
}

// holdUnmatched keeps the named objects of d no type of which set's nodes store a candidate for, when what they run
// there is not known, to be judged at the fixed point (recvUnmatched).
func (vf *valueFlow) holdUnmatched(set *vfRecvSet, d []uint32) {
	for _, c := range d {
		if !vf.named[c] || vf.matchedAt(c, set.nodes) {
			continue
		}
		switch {
		case set.any || vf.chainOpenObj(c):
		case vf.inSubtree(set, c):
			// the hierarchy places it under the dispatched type but its node stores no candidate for its type: an index
			// gap in the node's candidates, counted so a run names it
			vf.done.recvSubtreeGap++
		default:
			continue
		}
		if len(set.pending) == 0 {
			vf.recvHeld = append(vf.recvHeld, set)
		}
		set.pending = append(set.pending, c)
		vf.bytes += 4
	}
}

// recvUnmatched hands every candidate's receiver of each set the objects that reached it of no type its nodes store
// a candidate for, on their final types (a conversion may have given one since), and reports whether it handed one.
func (vf *valueFlow) recvUnmatched() bool {
	handed := false
	sets := vf.recvHeld
	vf.recvHeld = nil
	for _, set := range sets {
		for _, c := range set.pending {
			if vf.matchedAt(c, set.nodes) {
				continue // a conversion gave it a type the nodes store: it went to those candidates (recvTyped)
			}
			set.loose = append(set.loose, c)
			vf.done.recvHanded++
			for _, to := range set.to {
				vf.add(to, c)
				handed = true
			}
		}
		set.pending = nil
	}
	return handed
}

// recvOfType hands object c, of type rt, to the receivers in set of the candidates node nd stores for rt.
func (vf *valueFlow) recvOfType(set *vfRecvSet, nd *vfNode, rt model.KeyHash, c uint32) {
	vf.steps++ // a type looked up is work
	for _, t := range nd.byType[rt] {
		if to, ok := set.to[t]; ok {
			vf.add(to, c)
		}
	}
}

// recvTyped hands creation c, given type rt after it reached sources (a conversion), to the receivers of the
// candidates rt runs: the sources holding it are the receivers of the dispatch calls it reached (holders) and the
// hubs of those calls whose receiver is not known (bindAll).
func (vf *valueFlow) recvTyped(c uint32, rt model.KeyHash) {
	if !vf.named[c] {
		return
	}
	seen := map[int32]bool{}
	one := func(x int32) {
		if seen[x] {
			return
		}
		seen[x] = true
		src := vf.vars[x].src
		if src == nil {
			return
		}
		src.byType[rt] = append(src.byType[rt], c)
		vf.bytes += 4
		for _, set := range src.sets {
			for _, n := range set.nodes {
				vf.recvOfType(set, vf.node(n), rt, c)
			}
			vf.holdUnmatched(set, []uint32{c}) // its new type's chain may not be stated whole
		}
	}
	for _, h := range vf.holders[c] {
		one(vf.sites[h].on)
		for _, m := range vf.sites[h].dgroup.sites {
			if !vf.sites[m].all {
				continue
			}
			for _, x := range vf.siteNodes(&vf.sites[m]) {
				if hb, ok := vf.hubs[x]; ok {
					if a, ok := hb.args[model.NoIndex]; ok {
						one(a)
					}
				}
			}
		}
	}
}

// rowMembers are the members of receiver argument row a (its call's nodes set), on their final types: the objects of
// its var that run its callee there. Whether its call's row leaves what an object of no stored type runs unknown is
// read once per row, not per object.
func (vf *valueFlow) rowMembers(a vfArg) []uint32 {
	unknown := vf.unknownRuns(a.nodes, []uint32{a.site}, false)
	var out []uint32
	for _, c := range vf.vars[a.x].set {
		switch {
		case !vf.named[c]:
			out = append(out, c)
		case vf.matchedAt(c, a.nodes):
			if vf.runsMatched(c, a.callee, a.nodes) {
				out = append(out, c)
			}
		case unknown || vf.chainOpenObj(c) || vf.inSubtree(&vfRecvSet{nodes: a.nodes}, c):
			out = append(out, c)
		}
	}
	return out
}

// vfRowKey names a receiver row's set: its var, its callee, its call's nodes and whether its call's row leaves what
// an object of no stored type runs unknown.
type vfRowKey struct {
	x       int32
	callee  uint32
	nodes   string
	unknown bool
}

// rowSet is receiver argument row a's interned set (setOf of its rowMembers), made once per var, callee, nodes and
// row: the calls of one receiver var name the same (Polygon's record phase judged each call's alone, 2.8 s to 23 s).
func (vf *valueFlow) rowSet(a vfArg, setOf func([]uint32) uint32) uint32 {
	b := make([]byte, 0, 4*len(a.nodes))
	for _, x := range a.nodes {
		b = append(b, byte(x>>24), byte(x>>16), byte(x>>8), byte(x))
	}
	k := vfRowKey{x: a.x, callee: a.callee, nodes: string(b), unknown: vf.unknownRuns(a.nodes, []uint32{a.site}, false)}
	if id, ok := vf.rowSets[k]; ok {
		return id
	}
	members := vf.rowMembers(a)
	slices.Sort(members)
	id := setOf(slices.Compact(members))
	if vf.rowSets == nil {
		vf.rowSets = map[vfRowKey]uint32{}
	}
	vf.rowSets[k] = id
	return id
}

// runsMatched reports whether named object c, of a type nodes store a candidate for, runs candidate t at them.
func (vf *valueFlow) runsMatched(c, t uint32, nodes []uint32) bool {
	for _, x := range nodes {
		nd := vf.node(x)
		if slices.Contains(nd.untyped, t) {
			return true
		}
		for _, rt := range vf.types[c] {
			if slices.Contains(nd.byType[rt], t) {
				return true
			}
		}
	}
	return false
}

// chainOpenObj reports whether a type named object c is of states a supertype chain the graph does not hold whole:
// a base of its declaration, at any depth, is open (a library type, a dependency missing, a type not resolved: the
// HierarchyBase or HierarchySub row states why), or, in a language whose classes the hierarchy states (classLangs),
// its type has no declaration among the rows (a class written without a name, a type the rows do not key): its bases
// are not stated, so not stated whole. A type of a language stating no class hierarchy (Go: a method set is stated
// whole, and an interface it satisfies is matched by it) has none.
func (vf *valueFlow) chainOpenObj(c uint32) bool {
	for _, t := range vf.types[c] {
		d, ok := vf.chains.declOf[t]
		if !ok {
			if l, known := vf.gr.languageOf(c); !known || vf.chains.classLangs[l] {
				return true
			}
			continue
		}
		if vf.chains.open(d) {
			return true
		}
	}
	return false
}

// classLanguages records the languages whose objects' types the hierarchy rows key (a creation of a type with a
// declaration among them): there a type with none is a class whose bases are not stated. Read once the constraints
// have typed every creation, before the run binds anything, so every decision reads the same set.
func (vf *valueFlow) classLanguages() {
	vf.chains.classLangs = map[model.LanguageID]bool{}
	for c, ts := range vf.types {
		for _, t := range ts {
			if _, ok := vf.chains.declOf[t]; ok {
				if l, known := vf.gr.languageOf(c); known {
					vf.chains.classLangs[l] = true
				}
				break
			}
		}
	}
}

// vfChains are the generation's supertype chains: per type key its declaration, per declaration its bases and
// whether one of its own base rows is open, read once from the hierarchy postings.
type vfChains struct {
	declOf     map[model.KeyHash]model.KeyHash
	classLangs map[model.LanguageID]bool // languages whose object types the hierarchy rows key (classLanguages)
	bases      map[model.KeyHash][]model.KeyHash
	ownerOf    map[model.KeyHash][]model.KeyHash // method declaration → the classes declaring it (HierarchyMethod rows)
	derived    map[model.KeyHash]bool            // the declarations that another names as a base
	opened     map[model.KeyHash]bool            // a base row of the declaration is open
	memo       map[model.KeyHash]uint8           // 1: being decided, 2: whole, 3: open
}

// loadChains reads the hierarchy postings' class contracts (type key → declaration), base rows and subtype rows.
func (vf *valueFlow) loadChains(ctx context.Context) error {
	ch := vfChains{declOf: map[model.KeyHash]model.KeyHash{}, bases: map[model.KeyHash][]model.KeyHash{}, ownerOf: map[model.KeyHash][]model.KeyHash{},
		derived: map[model.KeyHash]bool{}, opened: map[model.KeyHash]bool{}, memo: map[model.KeyHash]uint8{}}
	hidden := map[string]int64{}
	_, err := vf.gr.g.EachHierarchyPostings(ctx, func(p *model.HierarchyPostings) error {
		for r, kind := range p.Kind {
			switch kind {
			case model.HierarchyContract:
				if tk := p.TypeKey[r]; tk != (model.KeyHash{}) {
					ch.declOf[tk] = p.Key[r]
				}
			case model.HierarchyBase, model.HierarchyBefore: // Key's base Sub, or Reason why it is not stated
				if p.Sub[r] != (model.KeyHash{}) {
					ch.derived[p.Sub[r]] = true // also where what that base has above it isn't known
				}
				if p.Reason[r] != model.ReasonInvalid || p.Sub[r] == (model.KeyHash{}) {
					ch.opened[p.Key[r]] = true
					continue
				}
				ch.bases[p.Key[r]] = append(ch.bases[p.Key[r]], p.Sub[r])
			case model.HierarchySub: // Sub inherits from Key, or Reason why the language does not establish it
				ch.derived[p.Key[r]] = true
				if p.Reason[r] != model.ReasonInvalid {
					ch.opened[p.Sub[r]] = true
					continue
				}
				ch.bases[p.Sub[r]] = append(ch.bases[p.Sub[r]], p.Key[r])
			case model.HierarchyMethod: // class Owner declares method Sub
				ch.ownerOf[p.Sub[r]] = append(ch.ownerOf[p.Sub[r]], p.Owner[r])
			case model.HierarchyHidden:
				// a unit whose code may declare what the index does not see opens every nominal node (link
				// nominalNode): counted by unit and reason, so a run states why its nodes are open
				if u := p.Unit[r]; int(u) < len(p.Units.Path) {
					hidden[p.Reason[r].String()+" "+p.Strings.At(p.Units.Path[u])+" "+p.Strings.At(p.Units.Dir[u])]++
				}
			case model.HierarchyInvalid, model.HierarchyOverride, model.HierarchyComputed,
				model.HierarchyMember, model.HierarchySlot, model.HierarchyImpl:
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("value flow: supertype chains: %w", err)
	}
	vf.chains = ch
	for _, k := range slices.Sorted(maps.Keys(hidden)) {
		vf.gr.prof.Count("value-flow hierarchy hidden by "+k, hidden[k])
	}
	return nil
}

// open reports whether declaration d's supertype chain is not stated whole. The chain is followed with an explicit
// stack (its depth is the hierarchy's); a base already being decided is a cycle the type checker rejects
// and adds nothing.
func (ch *vfChains) open(d model.KeyHash) bool {
	if m := ch.memo[d]; m >= 2 {
		return m == 3
	}
	type frame struct {
		d    model.KeyHash
		next int
		open bool // a base's chain is open
	}
	stack := []frame{{d: d}}
	ch.memo[d] = 1
	for len(stack) > 0 {
		f := &stack[len(stack)-1]
		var done uint8
		switch bs := ch.bases[f.d]; {
		case f.open || ch.opened[f.d]:
			done = 3
		case f.next < len(bs):
			b := bs[f.next]
			f.next++
			switch ch.memo[b] {
			case 0:
				ch.memo[b] = 1
				stack = append(stack, frame{d: b})
			case 3:
				f.open = true
			}
			continue // a base being decided (a cycle) or whole adds nothing
		default:
			done = 2
		}
		ch.memo[f.d] = done
		stack = stack[:len(stack)-1]
		if done == 3 && len(stack) > 0 {
			stack[len(stack)-1].open = true
		}
	}
	return ch.memo[d] == 3
}

// inSubtree reports whether named object c's stated chain reaches a class that declares a candidate of set's nodes, or
// a base of one: by the hierarchy the object may be of the type the call dispatches over, though the nodes store no candidate for its
// type (a class the node's own resolution did not place: a linearisation the index could not form, a base it did not
// read), so what it runs there is not known and every candidate's receiver takes it. An object whose chain reaches
// none of them is of no type the receiver can be.
func (vf *valueFlow) inSubtree(set *vfRecvSet, c uint32) bool {
	if set.owners == nil {
		set.owners = map[model.KeyHash]bool{}
		var stack []model.KeyHash
		for _, x := range set.nodes {
			for _, tf := range vf.hub(x).cands {
				for _, o := range vf.chains.ownerOf[vf.gr.cl.Nodes.Key[vf.gr.Owner[tf.value(0)]]] {
					if !set.owners[o] {
						set.owners[o] = true
						stack = append(stack, o)
					}
				}
			}
		}
		// and their bases at any depth: the type the call dispatches over is one of them (an interface whose method
		// has no body declares no candidate)
		for len(stack) > 0 {
			o := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, b := range vf.chains.bases[o] {
				if !set.owners[b] {
					set.owners[b] = true
					stack = append(stack, b)
				}
			}
		}
		vf.bytes += 48 * int64(len(set.owners))
	}
	for _, t := range vf.types[c] {
		if d, ok := vf.chains.declOf[t]; ok && vf.chains.reaches(d, set.owners) {
			return true
		}
	}
	return false
}

// reaches reports whether declaration d or a base of it at any depth is one of classes (an explicit stack: the
// chain's depth is the hierarchy's; a declaration met twice adds nothing).
func (ch *vfChains) reaches(d model.KeyHash, classes map[model.KeyHash]bool) bool {
	seen := map[model.KeyHash]bool{d: true}
	stack := []model.KeyHash{d}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if classes[x] {
			return true
		}
		for _, b := range ch.bases[x] {
			if !seen[b] {
				seen[b] = true
				stack = append(stack, b)
			}
		}
	}
	return false
}
