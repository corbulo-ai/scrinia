package memgraph

import (
	"cmp"
	pathpkg "path"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A route's full path: its path joined with every prefix above it, outermost first — the path of each
// Group, Route or Sub item that made the router it is registered on, and the path of each item that mounts that
// router (a Mount, a Use with a prefix, a route whose handler value is a router), up to a router nothing mounts.
// It is a join of stored rows (each item's Path and Join in its AcrossWiring, the on-router and mounted-by rows of the
// wiring record), computed once by the wiring run at publication (fullPathRecord, memoised per router) and stored in
// the record's Full columns, which a load reads (holdFullPaths); never per question, never at a load. It is no fact
// of a function (the prefixes are other functions' items, which a function's own facts cannot name): the
// generation's wiring record holds it.
//
// Every distinct chain of makers and mounts gives one value: a router mounted twice gives its routes two full paths,
// both true. A path that is no constant where it is given (stored NoStr with a join) is written as dynamicPart, or
// with it in the place of its parts that are none (AcrossWiring.PathParts), and makes the values Open (dynamic_name); a router whose on-router or mounted-by rows are Open, whose maker this load
// does not hold, or which is mounted under itself makes them Open with that break. An Open set's values are
// candidates: each holds, and a value it does not hold is not decided.

// dynamicPart stands in a full path for a path or prefix, or the part of one, that is no constant where it is given.
const dynamicPart = model.DynamicPart

func init() {
	registerAttrs(
		&heldAttr{Name: "fullPath", Carriers: kinds(KindWiring), Has: (*Graph).wiringJoins, Joined: true,
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if x, ok := gr.wiringItem(n); ok && gr.wiringJoins(n) {
					for _, p := range gr.wiring.full[x].texts {
						visit(p)
					}
				}
			},
			Unknown: (*Graph).wiringUnknown,
			Open: func(gr *Graph, n uint32, _ []uint32) *undecided {
				if x, ok := gr.wiringItem(n); ok && gr.wiringJoins(n) {
					return gr.wiring.full[x].open
				}
				return nil
			}},
		&heldAttr{Name: "fullPathCompleteness", Carriers: kinds(KindWiring), Has: (*Graph).wiringJoins, Joined: true,
			Vocab: enumVocab(model.CompletenessValues()),
			Valid: func(v uint32) bool { return model.Completeness(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if x, ok := gr.wiringItem(n); ok && gr.wiringJoins(n) {
					visit(uint32(gr.wiring.full[x].completeness()))
				}
			},
			Unknown: (*Graph).wiringUnknown},
	)
}

// prefixes are the full paths (or full prefixes) of a router or an item: the distinct texts, sorted; whether the root
// (no prefix at all: a router nothing mounts, a process-wide router) is one of them; and why the set is open (nil:
// every value it has).
type prefixes struct {
	texts []string
	root  bool
	open  *undecided
}

func (p prefixes) completeness() model.Completeness {
	switch {
	case p.open != nil:
		return model.CompletenessOpen
	case len(p.texts) == 1 && !p.root:
		return model.CompletenessExact
	}
	return model.CompletenessClosedSet
}

// wiringJoins reports whether wiring node n carries a full path: an item of the held record whose rule joins its
// path with a router's prefix. With no record held, every wiring item does (its value is not known).
func (gr *Graph) wiringJoins(n uint32) bool {
	if gr.Kinds[n] != KindWiring {
		return false
	}
	x, ok := gr.wiringItem(n)
	if !ok {
		return gr.wiring.rec == nil || gr.wiring.item == nil
	}
	w, i, ok := gr.wiringRow(x)
	return ok && (w.Join[i] != model.PathJoinInvalid || heldRoute(w, i))
}

// wiringRow is record item x's AcrossWiring and row (ok false: its callable is not held, a per-scope load).
func (gr *Graph) wiringRow(x uint32) (*model.AcrossWiring, uint32, bool) {
	return wiringRowOf(gr, gr.wiring.rec, x)
}

// wiringRowOf is item x of wiring record w: its AcrossWiring and row (ok false: its callable is not held or has no
// across facts).
func wiringRowOf(gr *Graph, w *model.WiringRecord, x uint32) (*model.AcrossWiring, uint32, bool) {
	f := gr.fns[w.Fn[x]]
	if f == nil || f.x == nil {
		return nil, 0, false
	}
	return &f.x.Wiring, w.Row[x], true
}

// fullPathRecord computes the full paths of every item of wiring record w whose rule joins its path with a router's
// prefix (or that is a held route), whose item x is wiring node node[x] of this graph (the wiring run's, which holds
// every item), and stores them in w's Full columns; intern puts a text or a break into w's strings.
func (gr *Graph) fullPathRecord(w *model.WiringRecord, node []uint32, intern func(string) model.StrIx) {
	fp := &fullPaths{gr: gr, w: w, node: node, memo: map[uint32]*prefixes{}, busy: map[uint32]bool{}, own: map[uint32][]uint32{},
		openOwn: map[model.FrameworkID]uint32{}, pass: newPassing(gr)}
	for x := range w.Fn {
		aw, i, ok := fp.row(uint32(x))
		if !ok || aw.Kind[i] != model.ItemPrefix {
			continue
		}
		for _, m := range w.OnTo[w.On[x].Off : w.On[x].Off+w.On[x].N] {
			fp.own[m] = append(fp.own[m], uint32(x))
		}
		if w.OnCompl[x] == model.CompletenessOpen || w.OnCompl[x] == model.CompletenessInvalid {
			fp.openOwn[aw.Framework[i]] = uint32(x) // on routers not all known: any of its framework's may have it
		}
	}
	for x := range w.Fn {
		var p prefixes
		aw, i, ok := fp.row(uint32(x))
		if ok && (heldRoute(aw, i) || aw.Join[i] != model.PathJoinInvalid) {
			// a held route's router is the object holding it, which it makes: its path, if it names one, is joined
			// under where that object is mounted (routerOf)
			p = fp.item(uint32(x), fp.routerOf(uint32(x)))
		}
		w.Full = append(w.Full, model.Span{Off: uint32(len(w.FullText)), N: uint32(len(p.texts))})
		for _, t := range p.texts {
			w.FullText = append(w.FullText, intern(t))
		}
		var root uint8
		if p.root {
			root = 1
		}
		w.FullRoot = append(w.FullRoot, root)
		kind, why, detail := model.NoStr, model.ReasonInvalid, model.NoStr
		if p.open != nil {
			kind, why, detail = intern(p.open.kind), p.open.reason, intern(p.open.detail)
		}
		w.FullOpenKind, w.FullOpenReason, w.FullOpenDetail = append(w.FullOpenKind, kind), append(w.FullOpenReason, why), append(w.FullOpenDetail, detail)
	}
}

// holdFullPaths holds every record item's full paths as the wiring run stored them (fullPathRecord), after the items
// are numbered to their nodes. A record stored before its Full columns states none: each item's full path is Open
// (fullPathNotStored), never computed here.
func (gr *Graph) holdFullPaths() {
	w := gr.wiring.rec
	if w == nil {
		return
	}
	n := len(w.Fn)
	gr.wiring.full = make([]prefixes, n)
	if len(w.Full) != n || len(w.FullRoot) != n || len(w.FullOpenKind) != n || len(w.FullOpenReason) != n || len(w.FullOpenDetail) != n {
		for x := range w.Fn {
			if gr.wiring.node[x] != model.NoIndex {
				gr.wiring.full[x] = prefixes{open: fullPathNotStored}
			}
		}
		return
	}
	for x := range w.Fn {
		if gr.wiring.node[x] == model.NoIndex {
			continue
		}
		p := prefixes{root: w.FullRoot[x] == 1}
		for _, t := range w.FullText[w.Full[x].Off : w.Full[x].Off+w.Full[x].N] {
			p.texts = append(p.texts, w.Strings.At(t))
		}
		if k := w.FullOpenKind[x]; k != model.NoStr {
			p.open = &undecided{kind: w.Strings.At(k), reason: w.FullOpenReason[x], detail: w.Strings.At(w.FullOpenDetail[x])}
		}
		gr.wiring.full[x] = p
	}
}

// fullPathNotStored is the full path of an item of a generation whose wiring record was stored before the full paths
// were (an old generation, read as stored): not stated.
var fullPathNotStored = &undecided{kind: "absent", reason: model.ReasonNotBuilt,
	detail: "fullPath is not stored in this generation's wiring record (stored before full paths were)"}

// fullPaths is the wiring run's computation of the full paths: the prefixes of each maker reference, memoised.
type fullPaths struct {
	gr   *Graph
	w    *model.WiringRecord
	node []uint32 // each record item's wiring node
	memo map[uint32]*prefixes
	busy map[uint32]bool // the maker references whose prefixes are being computed (a router mounted under itself)
	// own are the router's own prefix items (model.ItemPrefix) on each maker reference; openOwn, per framework, one
	// such item whose routers are not all known
	own     map[uint32][]uint32
	openOwn map[model.FrameworkID]uint32
	pass    *passing
}

// row is record item x's AcrossWiring and row (ok false: its callable has no across facts).
func (fp *fullPaths) row(x uint32) (*model.AcrossWiring, uint32, bool) {
	return wiringRowOf(fp.gr, fp.w, x)
}

// open is the undecided of an Open answer stored in the record for the full path: its break kind and reason.
func (fp *fullPaths) open(c model.Completeness, why model.Reason, kind model.StrIx) *undecided {
	return wiringOpenIn(fp.w, "fullPath", c, why, kind)
}

// routerOf are the prefixes of the router item x is registered on: those of every maker its on-router rows name,
// open when the rows are. An item on no router that makes a router others mount (a held route, a sub-router a free
// function makes) is where those mount it: its maker's prefixes; any other item on no router (a constructor) is at
// the root.
func (fp *fullPaths) routerOf(x uint32) prefixes {
	w := fp.w
	if w.OnCompl[x] == model.CompletenessInvalid && w.Mounts[x].N > 0 {
		return fp.maker(x)
	}
	if w.OnCompl[x] == model.CompletenessInvalid || fp.rootRouter(x) {
		return prefixes{root: true}
	}
	var out prefixes
	out.open = fp.open(w.OnCompl[x], w.OnReason[x], w.OnKind[x])
	for _, m := range w.OnTo[w.On[x].Off : w.On[x].Off+w.On[x].N] {
		out = union(out, fp.maker(m))
	}
	return out
}

// rootRouter reports whether item x is registered on a value whose static type the catalogue states is always a root
// router (AcrossWiring.Default 2: gin's Engine): its prefix is the root whatever object the value is, so a router
// read from state the question does not follow (a struct field set in another function) still has its prefix.
func (fp *fullPaths) rootRouter(x uint32) bool {
	aw, i, ok := fp.row(x)
	return ok && aw.Default[i] == 2
}

// maker are the prefixes of the router maker reference m makes: the root's for a process-wide router; else its own
// path under the router its item is on (a Group, Route or Sub item), each mount's path under the router the mount is
// on, and the root's when a server serves it or nothing mounts it. A maker whose mounts are not all known is open.
func (fp *fullPaths) maker(m uint32) prefixes {
	w := fp.w
	if int(m) >= len(w.Fn) {
		return prefixes{root: true}
	}
	if p, ok := fp.memo[m]; ok {
		return *p
	}
	if fp.busy[m] {
		return prefixes{open: &undecided{kind: "not_modelled", reason: model.ReasonNotBuilt,
			detail: "fullPath: a router mounted under itself has a full path through each round of the cycle; those are not listed"}}
	}
	fp.busy[m] = true
	fp.gr.Stats.FullPathWork.Add(1)
	var out prefixes
	parent := w.OnCompl[m] != model.CompletenessInvalid
	if parent {
		out = union(out, fp.item(m, fp.routerOf(m)))
	}
	mounts := w.MountBy[w.Mounts[m].Off : w.Mounts[m].Off+w.Mounts[m].N]
	for _, u := range mounts {
		out = union(out, fp.itemFor(u, m, fp.routerOf(u)))
	}
	// a mount that is given a router the program does not say (of a module loaded by name) may mount another: this one may be a root
	perhaps := func(u uint32) bool { return fp.pass.mayMount(w, u) }
	if w.Served[m] == 1 || !parent && !slices.ContainsFunc(mounts, func(u uint32) bool { return !perhaps(u) }) {
		out = union(out, fp.rootPrefix(m))
	}
	if aw, i, ok := fp.row(m); ok && aw.Kind[i] == model.ItemRouter && aw.Join[i] != model.PathJoinInvalid {
		out = fp.item(m, out) // a router made with a prefix of its own (APIRouter(prefix="/v1")), wherever it is mounted
	}
	out.open = cmp.Or(out.open, fp.open(w.Nowhere[m], w.NowhereReason[m], w.NowhereKind[m]))
	delete(fp.busy, m)
	fp.memo[m] = &out
	return out
}

// rootPrefix is the prefix maker m's router has where it is a root (served, or mounted by nothing): a router maker
// whose row states a path (a list of held routes, Django's URL configuration, served under its root resolver's "/")
// has that path; any other has none.
func (fp *fullPaths) rootPrefix(m uint32) prefixes {
	aw, i, ok := fp.row(m)
	if ok {
		if p, has := fp.ownPrefix(m, aw.Framework[i]); has {
			return p
		}
	}
	if !ok || aw.Kind[i] != model.ItemRouter || aw.Path[i] == model.NoStr || aw.Join[i] != model.PathJoinInvalid { // one that is joined: maker does it
		return prefixes{root: true}
	}
	return prefixes{texts: []string{fp.gr.fns[fp.w.Fn[m]].x.Strings.At(aw.Path[i])}}
}

// ownPrefix is the prefix maker m's router (of framework fw) has where it is a root by its own prefix items
// (model.ItemPrefix): the one item's path when exactly one is on m alone; the root stays a candidate when an item may
// be on another router instead; open when several are on it (the one set last wins, an order not read), when one's
// path is no constant, or when an item of fw is on routers not all known. has false: no such item concerns m.
func (fp *fullPaths) ownPrefix(m uint32, fw model.FrameworkID) (p prefixes, has bool) {
	w := fp.w
	xs := fp.own[m]
	if o, open := fp.openOwn[fw]; open && !slices.Contains(xs, o) {
		p.root, p.open = true, &undecided{kind: "not_modelled", reason: model.ReasonNotBuilt,
			detail: "fullPath: " + fp.gr.NodeID(fp.node[o]) + " sets a prefix on a router not known"}
		has = true
	}
	for _, x := range xs {
		has = true
		aw, i, ok := fp.row(x)
		if !ok {
			p.open = cmp.Or(p.open, &undecided{kind: "absent", reason: model.ReasonNotBuilt, detail: "fullPath names a prefix this per-scope load does not hold"})
			continue
		}
		if w.On[x].N > 1 {
			p.root = true // the item is on one of several routers: this one may have no prefix
		}
		p.open = cmp.Or(p.open, fp.open(w.OnCompl[x], w.OnReason[x], w.OnKind[x]))
		if aw.Path[i] == model.NoStr {
			p.open = cmp.Or(p.open, &undecided{kind: "dynamic_name", reason: model.ReasonDynamicName,
				detail: "fullPath: the prefix " + fp.gr.NodeID(fp.node[x]) + " sets is no constant where it is given"})
			continue
		}
		p.texts = append(p.texts, fp.gr.fns[w.Fn[x]].x.Strings.At(aw.Path[i]))
	}
	if len(xs) > 1 {
		p.open = cmp.Or(p.open, &undecided{kind: "not_modelled", reason: model.ReasonNotBuilt,
			detail: "fullPath: several prefixes are set on one router; the one set last applies, an order not read"})
	}
	return union(prefixes{}, p), has
}

// item are item x's path joined by its rule's join with each prefix of under (the router it is registered on): the
// path alone under the root; under no prefix change when the item names no path (With, a Group without one); open
// with dynamic_name when its path is no constant.
func (fp *fullPaths) item(x uint32, under prefixes) prefixes {
	return fp.itemFor(x, model.NoIndex, under)
}

// itemFor is item, of a mount x where it puts the router of maker m (NoIndex: of no one router).
func (fp *fullPaths) itemFor(x, m uint32, under prefixes) prefixes {
	fp.gr.Stats.FullPathWork.Add(1)
	aw, i, ok := fp.row(x)
	if !ok {
		return prefixes{open: &undecided{kind: "absent", reason: model.ReasonNotBuilt, detail: "fullPath names a maker this per-scope load does not hold"}}
	}
	j := aw.Join[i]
	if j == model.PathJoinInvalid {
		return under
	}
	paths := []string{dynamicPart}
	if aw.Path[i] != model.NoStr {
		paths[0] = fp.gr.fns[fp.w.Fn[x]].x.Strings.At(aw.Path[i])
	} else {
		if int(i) < len(aw.PathParts) && aw.PathParts[i] != model.NoStr {
			paths = fp.resolved(x, m, fp.gr.fns[fp.w.Fn[x]].x.Strings.At(aw.PathParts[i]))
		}
		if slices.ContainsFunc(paths, func(p string) bool { return strings.Contains(p, dynamicPart) }) {
			under.open = cmp.Or(under.open, &undecided{kind: "dynamic_name", reason: model.ReasonDynamicName,
				detail: "fullPath: the path of " + fp.gr.NodeID(fp.node[x]) + " is no constant where it is given"})
		}
	}
	out := prefixes{open: under.open}
	for _, path := range paths {
		if under.root {
			out.texts = append(out.texts, path)
		}
		for _, p := range under.texts {
			out.texts = append(out.texts, joinPath(j, p, path))
		}
	}
	return union(prefixes{}, out)
}

// union is the prefixes of a and b: every text of either, sorted and distinct, the root when either has it, and the
// first one's reason to be open.
func union(a, b prefixes) prefixes {
	seen := map[string]bool{}
	var texts []string
	for _, t := range append(append([]string{}, a.texts...), b.texts...) {
		if !seen[t] {
			seen[t] = true
			texts = append(texts, t)
		}
	}
	sort.Strings(texts)
	return prefixes{texts: texts, root: a.root || b.root, open: cmp.Or(a.open, b.open)}
}

// joinPath is the catalogue's path join j of prefix and path (model.PathJoin; catalog/wiring.go states each rule).
func joinPath(j model.PathJoin, prefix, path string) string {
	switch j {
	case model.JoinAbsolute:
		return path
	case model.JoinConcat:
		return prefix + path
	case model.JoinConcatTrimmed:
		return strings.TrimRight(prefix, "/") + path
	case model.JoinSlashTrimmed:
		if path == "" {
			return prefix
		}
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		return strings.TrimRight(prefix, "/") + path
	case model.JoinClean:
		if path == "" {
			return prefix
		}
		joined := pathpkg.Join(prefix, path)
		if strings.HasSuffix(path, "/") && !strings.HasSuffix(joined, "/") {
			joined += "/"
		}
		return joined
	case model.JoinNest:
		if path == "/" {
			return prefix
		}
		return prefix + path
	case model.PathJoinInvalid:
	}
	return prefix
}
