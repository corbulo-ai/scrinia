package memgraph

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Groups (every answer is a Section): an aggregate answer is a queryable scoped graph,
// never a bare number or table. Grouping an earlier answer adds one group node per key value — a node of the answer
// only (KindGroup), carrying its key, its member count and its rank in a stable order — with a member edge to each
// node it groups and a keyed-by edge to the key's held node where the key is one. The key is read from what the held
// graph holds (a callable's file node, a value's callable, a call's callee rows, a held attribute); nothing is
// computed at load and nothing is stored.

// groupKey is one value of a key at a node: its id (a held node's id, else its text; "" for no value), its
// text (a held node's Section name, an attribute's value as shown), its held node (keyed-by) and, for a numeric
// attribute, its number (a key order is numeric then).
type groupKey struct {
	id, text string
	node     uint32
	hasNode  bool
	to       []uint32 // nodes the group reaches by a target edge (a pair key's second node)
	num      uint64
	isNum    bool
}

var noKey = groupKey{text: query.GroupNoKey}

// grouping is one group under construction: its key and its members' ids, in the earlier answer's order; a
// trajectory's group also carries its own attributes and its start's node (keyed-by, beside its end's). A stored
// aggregate row's group (aggregate.go) carries its columns as attributes and states its count (count: the sites the
// row counts, nil: its members), or none (noCount: a row counting no one thing).
type grouping struct {
	key     groupKey
	members []string
	attrs   []query.Attr
	also    []uint32
	to      []uint32 // nodes the group reaches by a target edge (query.FamilyTarget), placed as keyed nodes are
	count   *uint64
	noCount bool
	// trail, on a trajectory group, its trajectory: the group's member edges are listed only when read
	// (query.Trail); members is then empty and count its stated count
	trail *query.Trail
}

// addGroups adds the groups ordered, in rank order, to answer out as group nodes of level (a group of a group answer
// is a level deeper), each identified by the answer that makes it (out's query hash: the groups of two group answers
// are two nodes, whatever their ranks, and an answer computed from this one holds the same node), each named by by and its key, with its count, its
// rank and countExact (out.Complete), its member edges and a keyed-by edge to its key's held node (placed in out
// when out does not hold it); its result gains them in rank order.
func (gr *Graph) addGroups(ctx context.Context, out *query.Section, by string, level int, ordered []*grouping) error {
	have := make(map[string]bool, len(out.Nodes))
	for i := range out.Nodes {
		have[out.Nodes[i].ID] = true
	}
	width := len(strconv.Itoa(len(ordered)))
	if len(out.Query.Hash) < groupTag {
		return fmt.Errorf("memgraph: a group answer with no query hash %q", out.Query.Hash)
	}
	for i, gp := range ordered {
		rank := i + 1
		// zero-padded: the answer's id order is its rank order
		id := fmt.Sprintf("grp%d:%s:%0*d", level, out.Query.Hash[:groupTag], width, rank)
		nd := query.Node{ID: id, Handle: query.Handle{Kind: query.HandleGroup, Generation: out.Query.Generation, ID: id}.String(),
			Kind: query.NodeGroup, Name: by + " " + gp.key.text, Attrs: []query.Attr{
				{Name: query.GroupAttrBy, Value: by}, {Name: query.GroupAttrKey, Value: gp.key.text},
				{Name: query.GroupAttrRank, Value: strconv.Itoa(rank)}}}
		if gp.trail != nil {
			t := *gp.trail
			t.Group = id
			out.Trails = append(out.Trails, t)
		}
		if !gp.noCount {
			count := uint64(len(gp.members))
			if gp.count != nil {
				count = *gp.count
			}
			nd.Attrs = append(nd.Attrs, query.Attr{Name: query.GroupAttrCount, Value: strconv.FormatUint(count, 10)},
				query.Attr{Name: query.GroupAttrCountExact, Value: yesNoName(out.Complete)})
		}
		nd.Attrs = append(nd.Attrs, gp.attrs...)
		nd.Attrs = gr.sortedAttrs(nd.Attrs)
		out.Nodes = append(out.Nodes, nd)
		have[id] = true
		out.Result = append(out.Result, id)
		for _, m := range gp.members {
			out.Edges = append(out.Edges, query.Edge{From: id, To: m, Kind: query.FamilyMember, Family: query.FamilyMember,
				Evidence: query.Exact})
		}
		keyed := gp.also
		if gp.key.hasNode {
			keyed = append([]uint32{gp.key.node}, keyed...)
		}
		for i, k := range append(keyed, gp.to...) {
			kid := gr.NodeID(k)
			if !have[kid] {
				kn, err := gr.place(ctx, k)
				if err != nil {
					return err
				}
				kn.Attrs = gr.sortedAttrs(kn.Attrs)
				out.Nodes = append(out.Nodes, kn)
				have[kid] = true
			}
			fam := query.FamilyKeyedBy
			if i >= len(keyed) {
				fam = query.FamilyTarget
			}
			out.Edges = append(out.Edges, query.Edge{From: id, To: kid, Kind: fam, Family: fam, Evidence: query.Exact})
		}
	}
	return nil
}

// groupTag is how many hex digits of the answer's query hash a group id carries: 64 bits tell the group answers of
// one generation apart.
const groupTag = 16

// Group groups earlier answer s by g's key (query.Reader.Group).
func (r *reader) Group(ctx context.Context, s *query.Section, g query.GroupSpec) (*query.Section, error) {
	return r.gr.group(ctx, s, g)
}

func (gr *Graph) group(ctx context.Context, s *query.Section, g query.GroupSpec) (*query.Section, error) {
	return gr.groupWith(ctx, s, g, nil, "")
}

// groupWith is group, a cohort keyed by sigs when set (cohortGroups); named, when set, names s in place of its
// AnswerHash (a Run's whole answer, by query.RunName).
func (gr *Graph) groupWith(ctx context.Context, s *query.Section, g query.GroupSpec, sigs map[string]map[string]bool, named string) (*query.Section, error) {
	s, err := query.Materialized(s) // a group answer of a group answer reads its groups' members
	if err != nil {
		return nil, err
	}
	g, err = g.Normal()
	if err != nil {
		return nil, err
	}
	var key keyFunc
	focus, cohort := query.CohortKey(g.By)
	if cohort && focus != "" {
		if _, ok := endNames[focus]; !ok {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("group: %s: %q is no end name", g.By, focus))
		}
	}
	if g.By != query.GroupEnd && g.By != query.GroupStartEnd && !cohort {
		if key, err = gr.groupKeyOf(ctx, g.By); err != nil {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("group: %w", err))
		}
	}
	if s.Query.Generation != gr.g.Pointer.Manifest {
		return nil, fmt.Errorf("%w: an answer of generation %s, the one read is %s", query.ErrStale, s.Query.Generation,
			gr.g.Pointer.Manifest)
	}
	earlier := named
	if earlier == "" {
		if earlier, err = query.AnswerHash(s); err != nil {
			return nil, err
		}
	}
	spec, err := json.Marshal(g)
	if err != nil {
		return nil, fmt.Errorf("memgraph: encoding a group spec: %w", err)
	}
	sum := sha256.Sum256([]byte(string(query.AskGroup) + "\x00" + earlier + "\x00" + string(spec)))
	out := &query.Section{Query: query.Query{Ask: query.AskGroup, Name: string(query.AskGroup), Hash: hex.EncodeToString(sum[:]),
		Starts: []string{}, Generation: s.Query.Generation, Filters: query.Filters{NodeKinds: []query.NodeKind{}, EdgeKinds: []string{}},
		Of: []string{earlier}, Group: &g}, TestCodeLeftOut: s.TestCodeLeftOut, UndecidedLeftOut: s.UndecidedLeftOut,
		Nodes: slices.Clone(s.Nodes), Edges: slices.Clone(s.Edges), Result: []string{}, Breaks: slices.Clone(s.Breaks),
		Frontier: slices.Clone(s.Frontier)}

	byID := make(map[string]*query.Node, len(s.Nodes))
	for i := range s.Nodes {
		byID[s.Nodes[i].ID] = &s.Nodes[i]
	}
	members := s.Result
	if g.Over == query.GroupOverNodes {
		members = make([]string, len(s.Nodes))
		for i := range s.Nodes {
			members[i] = s.Nodes[i].ID
		}
	}
	groups := map[string]*grouping{}
	switch {
	case cohort:
		if groups, err = gr.cohortGroups(s, g.By, sigs); err != nil {
			return nil, err
		}
		members = nil
	case key == nil:
		if groups, err = gr.trajectoryGroups(s, g.By); err != nil {
			return nil, err
		}
		members = nil
	}
	for _, id := range members {
		nd, ok := byID[id]
		if !ok {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("the earlier answer: result %s is none of its nodes", id))
		}
		ks, und, err := key(nd)
		if err != nil {
			return nil, err
		}
		if und != nil {
			// the member's key is not known, or only some of its values are (an open set): it could be in any other
			// group, so every count is a lower bound (the answer is incomplete and says where), never a guess; it
			// joins only the groups of the values it holds, never the group of no key
			n, err := gr.NodeOf(id)
			if err != nil {
				return nil, query.Refuse(query.UnknownSubject, fmt.Errorf("the earlier answer: %w", err))
			}
			joins := ": the node joins no group"
			if len(ks) > 0 {
				joins = ": the node joins only the groups of the values it holds"
			}
			out.Breaks = append(out.Breaks, gr.sectionBreak(ResBreak{At: n, Kind: und.kind, Reason: und.reason,
				Detail: und.detail + joins, Paths: 1, Far: n, NoneStored: true}))
			if len(ks) == 0 {
				continue
			}
		}
		if len(ks) == 0 {
			ks = []groupKey{noKey}
		}
		for _, k := range ks {
			gp := groups[k.id]
			if gp == nil {
				gp = &grouping{key: k, to: k.to}
				groups[k.id] = gp
			}
			gp.members = append(gp.members, id) // a node's keys are distinct, and an answer's ids are
		}
	}
	ordered := make([]*grouping, 0, len(groups))
	for _, gp := range groups {
		ordered = append(ordered, gp)
	}
	slices.SortFunc(ordered, groupOrder(g))
	out.Complete = s.Complete && len(out.Breaks) == len(s.Breaks)
	// a group of a group answer is a level deeper
	level := 1
	for i := range s.Nodes {
		if answerLocal(s.Nodes[i]) {
			var l int
			if _, err := fmt.Sscanf(s.Nodes[i].ID, "grp%d:", &l); err != nil {
				return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("the earlier answer: group id %q", s.Nodes[i].ID))
			}
			level = max(level, l+1)
		}
	}
	if err := gr.addGroups(ctx, out, g.By, level, ordered); err != nil {
		return nil, err
	}
	query.Order(out)
	return out, nil
}

func yesNoName(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// groupOrder is g's stable order of groups: by count or by key (numerically when both keys are numbers), in g's
// direction; ties by the key's id, ascending; the group of no key last.
func groupOrder(g query.GroupSpec) func(a, b *grouping) int {
	return func(a, b *grouping) int {
		if (a.key.id == "") != (b.key.id == "") {
			if a.key.id == "" {
				return 1
			}
			return -1
		}
		var c int
		switch {
		case g.Order == query.GroupOrderCount:
			c = cmp.Compare(a.size(), b.size())
		case a.key.isNum && b.key.isNum:
			c = cmp.Compare(a.key.num, b.key.num)
		default:
			c = cmp.Compare(a.key.text, b.key.text)
		}
		if g.Direction == query.GroupDesc {
			c = -c
		}
		return cmp.Or(c, cmp.Compare(a.key.id, b.key.id))
	}
}

// size is how many nodes group gp groups: its stated count, else its members.
func (gp *grouping) size() uint64 {
	if gp.count != nil {
		return *gp.count
	}
	return uint64(len(gp.members))
}
