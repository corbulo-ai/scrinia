package memgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A find's group (SQL's GROUP BY … HAVING over the find's matches, evaluated in the held graph): the matches are
// grouped by a key, each group counted (its members, and with countDistinct the distinct values of a second key among
// them), and only the groups HAVING keeps are answered, with their members. A match of a group HAVING drops is never
// placed: the find of every field write of a repository, grouped by the field it writes, places the writes of the
// fields written by enough functions only.
//
// The key is a key a group or an in predicate reads (keys.go: file, unit, owner, callee, call-files, attr:<a>,
// name:<of>) or an edge shape, whose key is the node an edge of that shape from the match reaches (a field write's
// link → the field's declaration), keyed-by that node. A match with no value of the key is in the group of no key.
//
// What is not known of a node the graph holds is never a no. Each group's counts are a range: its members and their
// distinct values found, and at most those plus what is not known. A node of the find's kinds where its start
// predicate is undecided (its break) may be a member of the group its key names, which widens that range by one, and
// a match whose countDistinct value is not known widens its group's distinct range by one; such a node whose group key
// is not known, or a match left out undecided with no break (matchesOnly), may be in any group, so every range is open
// above. HAVING holds, fails or is undecided over the range; a group whose HAVING is undecided is answered beside
// those it keeps. A break at no node of the find's kinds (a unit that was not read) names nodes the graph does not
// hold: the answer carries it and is not complete, as a find's answer is, so a group it leaves out is not claimed to
// fail HAVING, and every group's countExact is no.

// FindGroup is a find's group: its key (By, or the node an edge of shape Edge reaches), the second key whose distinct
// values each group counts (CountDistinct, none: ""), and the predicate over a group's counts that keeps it (Having,
// nil: every group).
type FindGroup struct {
	By            string
	Edge          *HasEdge
	CountDistinct string
	Having        *NodePred
	// text is the key as written: the by attribute of each group (an edge shape's JSON)
	text string
}

// qFindGroup is a find's group as written: {"by": <key> | <edge shape>, "countDistinct": <key>, "having": <group
// predicate>}.
type qFindGroup struct {
	By            json.RawMessage `json:"by"`
	CountDistinct string          `json:"countDistinct"`
	Having        json.RawMessage `json:"having"`
}

// findGroup decodes a find's group.
func (s scope) findGroup(raw json.RawMessage) (*FindGroup, error) {
	var q qFindGroup
	if err := strict(raw, &q); err != nil {
		return nil, s.errf("group: %v (by, countDistinct and having)", err)
	}
	g := &FindGroup{text: string(q.By)}
	var by string
	switch err := json.Unmarshal(q.By, &by); {
	case len(q.By) == 0:
		return nil, s.errf("group: no key: by names one")
	case err == nil:
		if err := findGroupKey(by); err != nil {
			return nil, s.errf("group: by: %v", err)
		}
		g.By, g.text = by, by
	default:
		h, err := s.has(q.By)
		if err != nil {
			return nil, err
		}
		if h.To.Sub != nil || h.To.hasSub() {
			return nil, s.errf("group: by: an edge shape whose far node's predicate asks a sub-query keys no group")
		}
		g.Edge = &h
	}
	if q.CountDistinct != "" {
		if err := findGroupKey(q.CountDistinct); err != nil {
			return nil, s.errf("group: countDistinct: %v", err)
		}
		g.CountDistinct = q.CountDistinct
	}
	if len(q.Having) > 0 {
		p, err := s.pred(q.Having)
		if err != nil {
			return nil, err
		}
		if err := havingValid(&p, g.CountDistinct != ""); err != nil {
			return nil, s.errf("group: having: %v", err)
		}
		g.Having = &p
	}
	return g, nil
}

// findGroupKey reports why k is no key a find's group reads (nil: it is one): a key of the held graph's nodes, never
// a trajectory, a cohort or the node's kind (a find states its kinds).
func findGroupKey(k string) error {
	if k == query.GroupKind {
		return fmt.Errorf("kind keys no group of a find (its kinds are stated)")
	}
	if k == query.GroupCallFiles {
		return nil
	}
	h, err := keyAttrOf(k)
	switch {
	case err != nil:
		return err
	case h != nil && h.Carriers&kinds(KindGroup) != 0:
		return fmt.Errorf("%s is an attribute of a group answer's groups, no held node's", h.Name)
	}
	return nil
}

// havingValid reports why p is no predicate over a group's counts: it tests count, and countDistinct when the group
// counts one (distinct), and their negation; any other field (a group's key, rank or countExact are not known until
// the groups are kept) is refused.
func havingValid(p *NodePred, distinct bool) error {
	rest := *p
	rest.Kinds, rest.Attrs, rest.Not, rest.NotKinds = nil, nil, nil, 0
	if !reflect.ValueOf(rest).IsZero() || len(p.Kinds) > 0 && !slices.Equal(p.Kinds, []Kind{KindGroup}) {
		return fmt.Errorf("a group's counts are tested by %s, %s and not", query.GroupAttrCount, query.GroupAttrCountDistinct)
	}
	for i := range p.Attrs {
		switch p.Attrs[i].Attr.Name {
		case query.GroupAttrCount:
		case query.GroupAttrCountDistinct:
			if !distinct {
				return fmt.Errorf("%s: the group states no countDistinct key", query.GroupAttrCountDistinct)
			}
		default:
			return fmt.Errorf("%s: a group's counts are tested by %s, %s and not", p.Attrs[i].Attr.Name, query.GroupAttrCount,
				query.GroupAttrCountDistinct)
		}
	}
	if p.Not != nil {
		return havingValid(p.Not, distinct)
	}
	return nil
}

// span is a count known to lie in [lo, hi] (hi math.MaxUint64: not bounded above).
type span struct{ lo, hi uint64 }

// having is whether p holds of a group whose member count and distinct count lie in the spans: decided when p holds
// for every count in them, or for none.
func having(p *NodePred, count, distinct span) (holds, decided bool) {
	all, none := true, false
	for i := range p.Attrs {
		a := &p.Attrs[i]
		s := count
		if a.Attr.Name == query.GroupAttrCountDistinct {
			s = distinct
		}
		lo, hi := uint64(a.Num.Lo), uint64(a.Num.Hi)
		if s.hi < lo || s.lo > hi {
			none = true
		}
		if s.lo < lo || s.hi > hi {
			all = false
		}
	}
	if none {
		return false, true
	}
	if p.Not != nil {
		h, d := having(p.Not, count, distinct)
		switch {
		case d && h:
			return false, true
		case !d:
			all = false
		}
	}
	return all, all
}

// findGroupKeys are a find group's key and countDistinct key, read at the held graph's nodes.
type findGroupKeys struct {
	key, distinct keyAt
}

// keysOf reads g's keys.
func (gr *Graph) keysOf(ctx context.Context, g *FindGroup) (findGroupKeys, error) {
	var ks findGroupKeys
	var err error
	if g.Edge != nil {
		ks.key = gr.edgeKey(g.Edge)
	} else if ks.key, err = gr.keyAtOf(ctx, g.By, true); err != nil {
		return ks, query.Refuse(query.InvalidArguments, fmt.Errorf("group: %w", err))
	}
	if g.CountDistinct != "" {
		if ks.distinct, err = gr.keyAtOf(ctx, g.CountDistinct, false); err != nil {
			return ks, query.Refuse(query.InvalidArguments, fmt.Errorf("group: countDistinct: %w", err))
		}
	}
	return ks, nil
}

// edgeKey is the key of the nodes edges of shape h from a node reach (each keyed-by its node, named when placed); not
// known where the far node's predicate is not decided at some edge's far node.
func (gr *Graph) edgeKey(h *HasEdge) keyAt {
	return func(n uint32) ([]groupKey, *undecided, error) {
		var out []groupKey
		var und *undecided
		code := gr.codeAt(n)
		gr.eachEdgeOf(h.Adj, h.Fam, &h.Edge, n, func(a *Adj, k uint32) {
			to := a.To[k]
			if !candidateRuns(a, k, code) || !a.HoldsEdge(&h.Edge, k) || !gr.reachesOwner(h, n, to) || !gr.eqHolds(h, n, to) {
				return
			}
			ok, u := gr.evalNode(&h.To, to, nil, code, nil)
			switch {
			case u != nil && !u.soft && und == nil:
				und = u
			case ok && u == nil:
				id := gr.NodeID(to)
				if !slices.ContainsFunc(out, func(x groupKey) bool { return x.id == id }) {
					out = append(out, groupKey{id: id, node: to, hasNode: true})
				}
			}
		})
		return out, und, nil
	}
}

// findGroups answers find d's group (d.Group) over its run's result res: the groups HAVING keeps or does not decide,
// in count order, each with its member edges and its key's node, and their members placed; no other match is placed.
func (gr *Graph) findGroups(ctx context.Context, res *Result) (*query.Section, error) {
	d := res.Desc
	g := d.Group
	ks, err := gr.keysOf(ctx, g)
	if err != nil {
		return nil, err
	}
	type acc struct {
		key       groupKey
		members   []uint32
		distinct  map[string]bool
		unknownDV uint64 // members whose countDistinct value is not known
	}
	groups := map[string]*acc{}
	var order []string
	var brks []ResBreak
	// a match left out undecided with no break may be a member of any group
	open := res.UndecidedLeftOut > 0
	maybe := map[string]uint64{} // a group key's id → the nodes where the start predicate is undecided that it keys
	for _, b := range res.Breaks {
		if !in(d.StartKinds, gr.Kinds[b.At]) {
			continue // no node of the find's kinds: the answer carries it, incomplete
		}
		keys, und, err := ks.key(b.At)
		if err != nil {
			return nil, err
		}
		if und != nil {
			open = true
		}
		if len(keys) == 0 && und == nil {
			keys = []groupKey{noKey}
		}
		for _, k := range keys {
			maybe[k.id]++
		}
	}
	for _, n := range res.Starts {
		keys, und, err := ks.key(n)
		if err != nil {
			return nil, err
		}
		if und != nil {
			// the match could be in any group: every count is open above, never a guess; it joins only the groups
			// of the values it holds, never the group of no key
			open = true
			joins := ": the node joins no group"
			if len(keys) > 0 {
				joins = ": the node joins only the groups of the values it holds"
			}
			brks = append(brks, ResBreak{At: n, Kind: und.kind, Reason: und.reason, Detail: und.detail + joins, Paths: 1, Far: n, NoneStored: true})
			if len(keys) == 0 {
				continue
			}
		}
		if len(keys) == 0 {
			keys = []groupKey{noKey}
		}
		var dv []groupKey
		dvKnown := true
		if ks.distinct != nil {
			var dund *undecided
			if dv, dund, err = ks.distinct(n); err != nil {
				return nil, err
			}
			if dund != nil {
				dvKnown = false
				brks = append(brks, ResBreak{At: n, Kind: dund.kind, Reason: dund.reason,
					Detail: dund.detail + ": its countDistinct value is not known", Paths: 1, Far: n, NoneStored: true})
			}
		}
		for _, k := range keys {
			a := groups[k.id]
			if a == nil {
				a = &acc{key: k, distinct: map[string]bool{}}
				groups[k.id] = a
				order = append(order, k.id)
			}
			a.members = append(a.members, n)
			for _, v := range dv {
				a.distinct[v.id] = true
			}
			if !dvKnown {
				a.unknownDV++ // may be a value none of its members holds
			}
		}
	}
	var kept []*grouping
	keep := map[uint32]bool{}
	decidedAll := true
	for _, id := range order {
		a := groups[id]
		count := span{lo: uint64(len(a.members)), hi: uint64(len(a.members)) + maybe[id]}
		dist := span{lo: uint64(len(a.distinct)), hi: uint64(len(a.distinct)) + a.unknownDV + maybe[id]}
		if open {
			count.hi, dist.hi = math.MaxUint64, math.MaxUint64
		}
		holds, decided := true, true
		if g.Having != nil {
			holds, decided = having(g.Having, count, dist)
		}
		if decided && !holds {
			continue
		}
		decidedAll = decidedAll && decided
		gp := &grouping{key: a.key, to: a.key.to}
		if a.key.hasNode && a.key.text == "" {
			nd, err := gr.placed(ctx, a.key.node)
			if err != nil {
				return nil, err
			}
			gp.key.text = nd.Name
		}
		if g.CountDistinct != "" {
			gp.attrs = []query.Attr{{Name: query.GroupAttrCountDistinct, Value: strconv.Itoa(len(a.distinct))}}
		}
		for _, m := range a.members {
			keep[m] = true
		}
		kept = append(kept, gp)
	}
	// the answer of the kept members alone: a match of no kept group is never placed
	trimmed := *res
	trimmed.Starts = slices.DeleteFunc(slices.Clone(res.Starts), func(n uint32) bool { return !keep[n] })
	trimmed.Nodes = slices.DeleteFunc(slices.Clone(res.Nodes), func(n uint32) bool { return !keep[n] })
	trimmed.Breaks = append(slices.Clone(res.Breaks), brks...)
	out, err := gr.Section(ctx, &trimmed)
	if err != nil {
		return nil, err
	}
	out.Complete = out.Complete && decidedAll
	out.Result = []string{}
	for _, gp := range kept {
		for _, a := range groups[gp.key.id].members {
			gp.members = append(gp.members, gr.NodeID(a))
		}
	}
	// Reader.Group's default order: by count, descending, ties by the key's id
	slices.SortFunc(kept, groupOrder(query.GroupSpec{Order: query.GroupOrderCount, Direction: query.GroupDesc}))
	if err := gr.addGroups(ctx, out, g.text, 1, kept); err != nil {
		return nil, err
	}
	query.Order(out)
	return out, nil
}
