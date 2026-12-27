package memgraph

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The in predicate (a comparison is attributes plus
// engine support, and the consumer does the comparing). A user's query names earlier answers it is given
// (query.Written.In) and tests, at any node a find or a follow tests, whether the node is in one of them — by
// identity, or by a key it shares with a node of it: the same file, unit, owner, callee, held attribute value or
// name. The answer is a set the predicate reads; nothing is copied into the held graph and nothing is computed at
// load.
//
// Completeness: what an incomplete answer holds it found, so a node in it is in it (the predicate holds, a witness);
// a node not in it may be in what it did not reach, so the predicate never refutes there: it does not hold and
// neither does its negation (a soft undecided, held.go), and the new answer carries that answer's breaks and
// frontier, so it is incomplete and says where. A member of the answer whose key is not known (its stored row is
// absent) gives no key and makes the set incomplete in the same way, with a break at the member; a node whose own key
// is not known is an ordinary undecided predicate, a break at the node.

// inKeyNode is the in key of identity: the node itself is a member of the answer.
const inKeyNode = "node"

// inName is what an answer is named in a query: a letter, then letters, digits, "_" or "-".
var inName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// InPred is the in predicate: the node is a member of earlier answer Answer — one of its results (Over
// query.GroupOverResult, the default) or any of its nodes (query.GroupOverNodes) — itself (Key inKeyNode, the
// default), or it shares a value of Key with a member: query.GroupFile, GroupUnit, GroupOwner, GroupCallee, a held
// attribute (attr:<a>) or a held name (name:<of>, then the node's basis is name).
type InPred struct {
	Answer string
	Over   string
	Key    string
	// PerStart: the answer is a follow from the same starts, in the same order, and each start is tested against
	// what that answer reaches from its own start (perstart.go)
	PerStart bool
	set      *inSet // bound by bindIn before the question runs
}

func (p *InPred) byName() bool { return strings.HasPrefix(p.Key, query.GroupNamePrefix) }

// boundByName reports whether p decides a node by an in predicate (its own, its negation's, an edge shape's target's)
// whose bound answer rests on a name match: the node it holds on rests on that name too.
func (p *NodePred) boundByName() bool {
	if p == nil {
		return false
	}
	if (p.In != nil && p.In.set != nil && p.In.set.byName) || p.Not.boundByName() {
		return true
	}
	// the four lists in turn, with no list of lists made: a tabulation asks this of every node it keeps
	return hasBoundByName(p.Has) || hasBoundByName(p.HasNot) || hasBoundByName(p.DefHasNot) || hasBoundByName(p.DefHas)
}

// hasBoundByName reports an edge shape of l whose far node's predicate is bound by name.
func hasBoundByName(l []HasEdge) bool {
	for i := range l {
		if l[i].To.boundByName() {
			return true
		}
	}
	return false
}

// inSet is an earlier answer as one in predicate reads it: its members (key node) or its members' key ids, whether
// it is complete as read (the answer is, and every member's key is known), and the breaks of the members whose key is
// not known. err is the first error reading a key during the question (an index defect): the question fails with it.
type inSet struct {
	id       string // name, over and key
	answer   *query.Section
	key      string
	nodes    map[uint32]bool
	at       keyAt
	keys     map[string]bool
	complete bool
	// byName: a member rests on a name match (basis name), so a node chosen by its membership does too
	byName bool
	breaks []ResBreak
	mu     sync.Mutex
	err    error
}

func (s *inSet) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
}

func (s *inSet) failed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// inPred decodes an in field: an answer's name, or {"answer", "over", "key"}.
func (s scope) inPred(raw json.RawMessage) (*InPred, error) {
	if s.d.user == "" || s.defs.name != s.d.user {
		return nil, s.errf("in: an in predicate names an earlier answer, which only a user's query is given")
	}
	p := &InPred{}
	var name string
	if err := json.Unmarshal(raw, &name); err == nil {
		p.Answer = name
	} else {
		var q struct {
			Answer string `json:"answer"`
			Over   string `json:"over"`
			Key    string `json:"key"`
			Per    string `json:"per"`
		}
		if err := strict(raw, &q); err != nil {
			return nil, s.errf("in: %v (an answer's name, or answer, over, key and per)", err)
		}
		p.Answer, p.Over, p.Key = q.Answer, q.Over, q.Key
		switch q.Per {
		case "":
		case "start":
			p.PerStart = true
		default:
			return nil, s.errf("in: per %q is not start", q.Per)
		}
	}
	if !inName.MatchString(p.Answer) {
		return nil, s.errf("in: %q is no answer name (a letter, then letters, digits, _ or -)", p.Answer)
	}
	switch p.Over {
	case "":
		p.Over = query.GroupOverResult
	case query.GroupOverResult, query.GroupOverNodes:
	default:
		return nil, s.errf("in: over %q is not %s or %s", p.Over, query.GroupOverResult, query.GroupOverNodes)
	}
	switch p.Key {
	case "":
		p.Key = inKeyNode
	case inKeyNode:
	case query.GroupKind:
		return nil, s.errf("in: key kind joins on no fact (test the node's kind with kinds)")
	default:
		h, err := keyAttrOf(p.Key)
		if err != nil {
			return nil, s.errf("in: %v", err)
		}
		if h != nil && h.Carriers&kinds(KindGroup) != 0 {
			return nil, s.errf("in: %s is an attribute of a group answer's groups, no held node's", h.Name)
		}
	}
	return p, nil
}

// inKinds narrows the kinds a predicate's node can be by its in key's carriers: a held attribute or name is carried
// by some kinds only (S3, as for the attribute's own predicate). Identity and the structural keys narrow nothing: a
// node with no value of one simply shares none.
func inKinds(p *InPred, ks kindSet, bad []string) (narrowed kindSet, why []string) {
	h, err := keyAttrOf(p.Key)
	if p.Key == inKeyNode || err != nil || h == nil {
		return ks, bad
	}
	c := h.Carriers
	if of, ok := strings.CutPrefix(p.Key, query.GroupNamePrefix); ok {
		c = nameSources[of].carriers
	}
	if ks&c == 0 {
		return ks, append(bad, fmt.Sprintf("in key %s (carried by %s) on %s", p.Key, c, ks))
	}
	return ks & c, bad
}

// evalIn is whether node n satisfies p, or a soft undecided where n is in none of p's members but the answer is not
// complete; a hard undecided where n shares no key it holds and its own keys are not known or are an open set.
func (gr *Graph) evalIn(p *InPred, n uint32) (bool, *undecided) {
	set := p.set // bound: a question with an unbound in predicate is refused before it runs (observed)
	if set.key == inKeyNode {
		if set.nodes[n] {
			return true, nil
		}
	} else {
		ks, und, err := set.at(n)
		if err != nil {
			set.fail(err)
			return false, nil
		}
		for _, k := range ks {
			if set.keys[k.id] {
				return true, nil // a key n holds is shared, open set or not
			}
		}
		if und != nil {
			return false, und
		}
	}
	if !set.complete {
		return false, &undecided{soft: true}
	}
	return false, nil
}

// inPreds are the in predicates of every node predicate of d, each once.
func inPreds(d *Desc) []*InPred {
	var out []*InPred
	eachPred(d, func(p *NodePred) {
		if p.In != nil && !slices.Contains(out, p.In) {
			out = append(out, p.In)
		}
	})
	return out
}

// eachPred visits every node predicate of d, those of its negations and of its edge shapes' far nodes too.
func eachPred(d *Desc, visit func(p *NodePred)) {
	var pred func(p *NodePred)
	pred = func(p *NodePred) {
		if p == nil {
			return
		}
		visit(p)
		pred(p.Not)
		for _, l := range [][]HasEdge{p.Has, p.HasNot, p.DefHasNot, p.DefHas} {
			for i := range l {
				pred(&l[i].To)
			}
		}
	}
	pred(&d.StartWhen)
	pred(&d.OtherwiseWhen)
	pred(d.OtherwiseUnless)
	pred(d.Narrow.Where)
	pred(d.Barrier)
	for i := range d.Rules {
		pred(&d.Rules[i].From)
		pred(&d.Rules[i].To)
	}
	for i := range d.Ends {
		pred(&d.Ends[i].When)
	}
	for i := range d.Breaks {
		pred(&d.Breaks[i].When)
		for j := range d.Breaks[i].Candidates {
			pred(&d.Breaks[i].Candidates[j].To)
		}
	}
}

// bindIn binds d's in predicates to the answers given, by name: every answer a predicate names must be given and
// every answer given named, each of the generation read (another is stale, never re-resolved). d's Hash then covers
// the answers (each by its AnswerHash), so a frontier handle of its answer continues only with the same answers.
func (gr *Graph) bindIn(ctx context.Context, d *Desc, given map[string]*query.Section) error {
	preds := inPreds(d)
	named := map[string]bool{}
	for _, p := range preds {
		named[p.Answer] = true
		if given[p.Answer] == nil {
			return query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: in names answer %q, which is not given", d.Name, p.Answer))
		}
	}
	names := slices.Sorted(maps.Keys(given))
	for _, n := range names {
		if !named[n] {
			return query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: answer %q is given, and no in predicate names it", d.Name, n))
		}
		if g := given[n].Query.Generation; g != gr.g.Pointer.Manifest {
			return fmt.Errorf("%w: answer %q is of generation %s, the one read is %s", query.ErrStale, n, g, gr.g.Pointer.Manifest)
		}
	}
	if len(preds) == 0 {
		return nil
	}
	sets := map[string]*inSet{}
	for _, p := range preds {
		id := p.Answer + "\x00" + p.Over + "\x00" + p.Key
		if sets[id] == nil {
			set, err := gr.inSetOf(ctx, id, given[p.Answer], p.Over, p.Key)
			if err != nil {
				return fmt.Errorf("query %s: answer %q: %w", d.Name, p.Answer, err)
			}
			sets[id] = set
		}
		p.set = sets[id]
	}
	d.In = map[string]string{}
	text := d.Hash
	for _, n := range names {
		h, err := query.AnswerHash(given[n])
		if err != nil {
			return err
		}
		d.In[n] = h
		text += "\x00" + n + "=" + h
	}
	sum := sha256.Sum256([]byte(text))
	d.Hash = hex.EncodeToString(sum[:])
	d.ins = slices.SortedFunc(maps.Values(sets), func(a, b *inSet) int { return cmp.Compare(a.id, b.id) })
	return nil
}

// inSetOf is answer s read for an in predicate over its results or nodes by key.
func (gr *Graph) inSetOf(ctx context.Context, id string, s *query.Section, over, key string) (*inSet, error) {
	set := &inSet{id: id, answer: s, key: key, complete: s.Complete}
	byID := make(map[string]*query.Node, len(s.Nodes))
	for i := range s.Nodes {
		byID[s.Nodes[i].ID] = &s.Nodes[i]
	}
	members := s.Result
	if over == query.GroupOverNodes {
		members = make([]string, len(s.Nodes))
		for i := range s.Nodes {
			members[i] = s.Nodes[i].ID
		}
	}
	if key == inKeyNode {
		set.nodes = map[uint32]bool{}
	} else {
		at, err := gr.keyAtOf(ctx, key, false)
		if err != nil {
			return nil, query.Refuse(query.InvalidArguments, err)
		}
		set.at, set.keys = at, map[string]bool{}
	}
	for _, m := range members {
		nd, ok := byID[m]
		if !ok {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("result %s is none of its nodes", m))
		}
		set.byName = set.byName || nd.Basis == query.BasisName
		if answerLocal(*nd) {
			if over == query.GroupOverResult {
				return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("its results are groups, no node of the held graph: "+
					"read its members (over %s)", query.GroupOverNodes))
			}
			continue // a group is no node of the held graph; its members are nodes of the answer
		}
		n, err := gr.NodeOf(m)
		if err != nil {
			return nil, query.Refuse(query.UnknownSubject, err)
		}
		if set.nodes != nil {
			set.nodes[n] = true
			continue
		}
		ks, und, err := set.at(n)
		if err != nil {
			return nil, err
		}
		if und != nil {
			// a key not known gives none; an open set gives the values it holds, and the set is incomplete either way
			set.complete = false
			joins := ": the node gives no key to join on"
			if len(ks) > 0 {
				joins = ": the node gives only the keys it holds"
			}
			set.breaks = append(set.breaks, ResBreak{At: n, Kind: und.kind, Reason: und.reason,
				Detail: und.detail + joins, Paths: 1, Far: n, NoneStored: true})
		}
		for _, k := range ks {
			set.keys[k.id] = true
		}
	}
	return set, nil
}

// carryIn adds to Section s what the in predicates' answers did not reach, as carryEarlier does for an answer a
// question ran on: their breaks and frontier, and the breaks of members whose key is not known. It fails with the
// first error a key read met during the question.
func (gr *Graph) carryIn(s *query.Section, d *Desc, add func(uint32) (string, error)) (bool, error) {
	complete := true
	for _, set := range d.ins {
		if err := set.failed(); err != nil {
			return false, err
		}
		complete = complete && set.complete
		if err := gr.carryEarlier(s, set.answer, add); err != nil {
			return false, err
		}
		breaks := query.NewBreakSet(s.Breaks) // the breaks s holds, the earlier answer's carried
		for _, b := range set.breaks {
			if _, err := add(b.At); err != nil {
				return false, err
			}
			qb := gr.sectionBreak(b)
			if breaks.Add(qb) {
				s.Breaks = append(s.Breaks, qb)
			}
		}
	}
	return complete, nil
}
