package query

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

// Set operations over answers (every answer is a Section, a comparison included). Each takes two or
// more answers of one generation and answers a Section whose Query.Of names its inputs, in order, by AnswerHash. No
// input is changed. One implementation (Combine) serves the three; they differ in the result, the nodes kept and the
// completeness rule:
//
//   - AskUnion: the results of any input; every input's nodes and edges. Complete only when every input is.
//   - AskIntersect: the results of every input; each input's nodes but its results the intersection does not hold, and
//     its edges between the nodes it keeps, so each result keeps its witness in each input. Complete when every input
//     is, or when one complete input C has each of its results in every other
//     input: the intersection is then exactly C's results, and an incomplete input that reached more could add no
//     result outside C nor remove one of C's (an incomplete answer's results are found, never guessed: its breaks and
//     frontier only hold back what it did not reach). Nothing weaker is taken as proof.
//   - AskMinus: the first input's results that are no result of any other; the first input's nodes but the results it
//     removed, and its edges between the nodes it keeps. Complete only when every input is: a result another input
//     did not reach would be removed too.
//
// An incomplete answer carries the breaks and frontier of every input, each once, with the nodes they stand at. A
// group node's id names the group answer that made it (memgraph's addGroups), so the groups of two group answers are
// two nodes and one id in two inputs is one group, which answers computed from one group answer share.

// Combine is the set operation op names (AskUnion, AskIntersect or AskMinus) over ins.
func Combine(op Ask, ins ...*Section) (*Section, error) {
	ops := make([]*Operand, len(ins))
	for i, s := range ins {
		o, err := NewOperand(s)
		if err != nil {
			return nil, err
		}
		ops[i] = o
	}
	return CombineOperands(op, ops...)
}

// An Operand is an answer read as an input of a set operation: its AnswerHash, its results as a set and its nodes by
// id, read once. One answer combined with many others (a find of every production function intersected with each
// test's walk) is read once, not once per combination; a combination's own work is then in proportion to what the
// others hold and what it answers.
type Operand struct {
	s       *Section
	hash    string
	results map[string]bool
	nodes   map[string]int // node id → the index of its first node in s.Nodes
}

// NewOperand reads s as a set operation's input. s is not changed after (AnswerHash orders it first).
func NewOperand(s *Section) (*Operand, error) { return operandOf(s, AnswerHash) }

// NewOperandNamed is NewOperand of an answer that its query names (RunName): the whole answer of a written query, or of a set
// operation on answers so named, whose query's hash names its inputs. It is not encoded to be named.
func NewOperandNamed(s *Section) (*Operand, error) {
	return operandOf(s, func(s *Section) (string, error) {
		Order(s)
		return RunName(s.Query)
	})
}

func operandOf(s *Section, name func(*Section) (string, error)) (*Operand, error) {
	s, err := Materialized(s) // a set operation reads the answer's groups with their members
	if err != nil {
		return nil, err
	}
	h, err := name(s)
	if err != nil {
		return nil, err
	}
	o := &Operand{s: s, hash: h, results: make(map[string]bool, len(s.Result)), nodes: make(map[string]int, len(s.Nodes))}
	for _, id := range s.Result {
		o.results[id] = true
	}
	for i := range s.Nodes {
		if _, ok := o.nodes[s.Nodes[i].ID]; !ok {
			o.nodes[s.Nodes[i].ID] = i
		}
	}
	return o, nil
}

// CombineOperands is Combine over answers already read as operands.
func CombineOperands(op Ask, ins ...*Operand) (*Section, error) {
	switch op {
	case AskUnion, AskIntersect, AskMinus:
		return combine(op, ins)
	}
	return nil, Refuse(InvalidArguments, fmt.Errorf("%q is no set operation: intersect, union or minus", op))
}

func combine(op Ask, operands []*Operand) (*Section, error) {
	if len(operands) < 2 {
		return nil, Refuse(InvalidArguments, fmt.Errorf("%s takes two or more answers, not %d", op, len(operands)))
	}
	ins := make([]*Section, len(operands))
	for i, o := range operands {
		ins[i] = o.s
	}
	gen := ins[0].Query.Generation
	for _, s := range ins[1:] {
		if s.Query.Generation != gen {
			// one of the two is not the generation the other was read from: never re-resolved
			return nil, fmt.Errorf("%w: %s of answers of generations %s and %s", ErrStale, op, gen, s.Query.Generation)
		}
	}
	of := make([]string, len(ins))
	text := string(op)
	for i, o := range operands {
		of[i] = o.hash
		text += "\x00" + o.hash
	}
	sum := sha256.Sum256([]byte(text))
	out := &Section{Query: Query{Ask: op, Name: string(op), Hash: hex.EncodeToString(sum[:]), Starts: []string{},
		Generation: gen, Of: of}, Nodes: []Node{}, Edges: []Edge{}, Result: []string{}, Breaks: []Break{}, Frontier: []Frontier{}}
	results := make([]map[string]bool, len(ins))
	for i, o := range operands {
		results[i] = o.results
		out.TestCodeLeftOut = max(out.TestCodeLeftOut, o.s.TestCodeLeftOut)    // at least: inputs may share hops (no hop is named)
		out.UndecidedLeftOut = max(out.UndecidedLeftOut, o.s.UndecidedLeftOut) // at least, as for the hops
	}
	inAll := func(id string, skip int) bool {
		for i := range ins {
			if i != skip && !results[i][id] {
				return false
			}
		}
		return true
	}
	inAny := func(id string, from int) bool {
		for i := from; i < len(ins); i++ {
			if results[i][id] {
				return true
			}
		}
		return false
	}

	held := map[string]int{} // node id → its index in out.Nodes
	addNode := func(n Node) {
		if i, ok := held[n.ID]; ok {
			out.Nodes[i] = mergeNode(out.Nodes[i], n)
			return
		}
		held[n.ID] = len(out.Nodes)
		n.Attrs = slices.Clone(n.Attrs)
		out.Nodes = append(out.Nodes, n)
	}
	edges := map[Edge]bool{}
	addEdge := func(e Edge) {
		if !edges[e] {
			edges[e] = true
			out.Edges = append(out.Edges, e)
		}
	}
	switch op {
	case AskMinus:
		removed := map[string]bool{}
		for _, id := range ins[0].Result {
			if inAny(id, 1) {
				removed[id] = true
				continue
			}
			out.Result = append(out.Result, id)
		}
		// a result kept because no answer that rests on a name match holds it rests on that match too
		byName := false
		for _, s := range ins[1:] {
			byName = byName || slices.ContainsFunc(s.Nodes, func(n Node) bool { return n.Basis == BasisName && slices.Contains(s.Result, n.ID) })
		}
		kept := map[string]bool{}
		for _, id := range out.Result {
			kept[id] = true
		}
		for _, n := range ins[0].Nodes {
			if !removed[n.ID] {
				if byName && kept[n.ID] {
					n.Basis = BasisName
				}
				addNode(n)
			}
		}
		for _, e := range ins[0].Edges {
			if _, ok := held[e.From]; ok {
				if _, ok := held[e.To]; ok {
					addEdge(e)
				}
			}
		}
	case AskUnion, AskIntersect:
		seen := map[string]bool{}
		for i, s := range ins {
			// an intersection's input's results it does not hold (read off the sets, nothing built per input)
			dropped := func(id string) bool { return op == AskIntersect && results[i][id] && !inAll(id, i) }
			for _, id := range s.Result {
				if !dropped(id) && !seen[id] {
					seen[id] = true
					out.Result = append(out.Result, id)
				}
			}
			for _, n := range s.Nodes {
				if !dropped(n.ID) {
					addNode(n)
				}
			}
			for _, e := range s.Edges {
				if !dropped(e.From) && !dropped(e.To) {
					addEdge(e)
				}
			}
		}
	}

	out.Complete = true
	for _, s := range ins {
		out.Complete = out.Complete && s.Complete
	}
	if op == AskIntersect && !out.Complete {
		for i, s := range ins {
			if s.Complete && !slices.ContainsFunc(s.Result, func(id string) bool { return !inAll(id, i) }) {
				out.Complete = true // the intersection is exactly s's results: no input can add or take one
				break
			}
		}
	}
	if !out.Complete {
		// a break or frontier node minus removed, or one of a later input's only, is a node of the answer
		keep := func(id string) { // the node as the first input holding it holds it
			if _, ok := held[id]; ok {
				return
			}
			for _, o := range operands {
				if k, ok := o.nodes[id]; ok {
					addNode(o.s.Nodes[k])
					return
				}
			}
		}
		breaks, frontier := NewBreakSet(nil), map[Frontier]bool{}
		for _, s := range ins {
			for _, br := range s.Breaks {
				keep(br.At)
				if breaks.Add(br) {
					out.Breaks = append(out.Breaks, br)
				}
			}
			for _, f := range s.Frontier {
				keep(f.At)
				if !frontier[f] {
					frontier[f] = true
					out.Frontier = append(out.Frontier, f)
				}
			}
		}
	}
	Order(out)
	return out, nil
}

// mergeNode is one node as two answers hold it: its place is one (its id names it in one generation), its attributes
// the union of both (an answer adds its own, such as the end it reached), its basis name if either rests on a name.
func mergeNode(a, b Node) Node {
	for _, x := range b.Attrs {
		if !slices.Contains(a.Attrs, x) {
			a.Attrs = append(a.Attrs, x)
		}
	}
	slices.SortFunc(a.Attrs, func(x, y Attr) int { return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.Value, y.Value)) })
	if b.Basis == BasisName {
		a.Basis = BasisName
	}
	return a
}
