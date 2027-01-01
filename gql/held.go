package gql

import (
	"reflect"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// HeldAnswers are the answers earlier documents on one generation left for later documents to read again. A list read
// page by page is one answer: each page is a document, and every document made the whole answer again to slice one
// page out of it, so reading a list of n rows in pages of p cost n/p whole answers (the functions of a generation of
// 146,000 parts: 58 pages of about 28 s each). A document that answers a page with rows after it leaves the list's
// answer, with what it built to read it (its rows, its edge index, its name, its members index), and the next page
// takes it instead of making it again: a list read page by page is made once.
//
// An answer taken is the taking document's alone until it leaves it again: two documents never read one answer at
// once, so what a document builds on an answer it reads (an index made on first use) is never built twice at once. A
// document that finds no answer held makes it, as every document did before; the answer is the same either way (a
// recipe on one generation answers one answer).
//
// The caller decides what to hold and charges it (Bytes) to its own memory: a held answer is the graph service's
// claim, not the document's.
type HeldAnswers interface {
	// Take removes and returns the answer held for recipe key; nil when none is.
	Take(key string) *HeldAnswer
	// Leave is given, once the document has answered, each list it paged with rows after its page, the lists that
	// list is nested in, and the answers its rows read beside it (the callable index callees are read from).
	Leave(a *HeldAnswer)
}

// HeldAnswer is one answer held between documents: its recipe's key, the engine answer, what documents built to read
// it, and its estimated bytes.
type HeldAnswer struct {
	key     string
	sec     *query.Section
	wrapped *section
	operand *query.Operand
	hash    string
	members *query.MembersIndex
	configs []query.ConfigEnd
	trails  *query.TrailIndex
	bytes   int64
}

// Key is the answer's recipe key: the answer of one recipe on one generation.
func (a *HeldAnswer) Key() string { return a.key }

// Bytes is what holding the answer keeps live, estimated (heldAnswerBytes).
func (a *HeldAnswer) Bytes() int64 { return a.bytes }

// take installs the answer held for key in the runner, as if the runner had made it: nil when none is held.
func (rn *runner) take(key string) *query.Section {
	if rn.store == nil {
		return nil
	}
	a := rn.store.Take(key)
	if a == nil {
		return nil
	}
	s := a.sec
	rn.held[key], rn.heldSet[s] = s, true
	if a.wrapped != nil {
		rn.wrapped[s] = a.wrapped
	}
	if a.operand != nil {
		rn.operands[s] = a.operand
	}
	if a.hash != "" {
		rn.hashes[s] = a.hash
	}
	if a.members != nil {
		rn.members[s] = a.members
	}
	if a.configs != nil {
		rn.configs[s] = a.configs
	}
	if a.trails != nil {
		rn.trails[s] = a.trails
	}
	return s
}

// leave gives the store every answer the document paged with rows after its page (rn.paged), each with what the
// runner built to read it. It runs once the document has answered: the runner reads none of them after.
func (rn *runner) leave() {
	if rn.store == nil || len(rn.paged) == 0 {
		return
	}
	for key := range rn.paged {
		s, ok := rn.held[key]
		if !ok {
			continue // paged answers are held answers (page.go answer); one not held is not left
		}
		a := &HeldAnswer{key: key, sec: s, wrapped: rn.wrapped[s], operand: rn.operands[s], hash: rn.hashes[s],
			members: rn.members[s], configs: rn.configs[s], trails: rn.trails[s]}
		a.bytes = heldAnswerBytes(a)
		rn.store.Leave(a)
	}
}

// The estimate's parts. A struct is counted at its size; a string or slice at its header plus its bytes; an index
// entry (a map's key, its value and the map's slack at its load factor) at indexEntryBytes, which covers a string key
// header (16), a value up to a slice header (24) and a Go map's overhead per entry at its lowest load (about 2x).
const (
	indexEntryBytes = 2 * (16 + 24 + 8)
)

// The sizes of the items an answer lists, each without its strings.
var (
	stringHeaderBytes = sizeOf[string]()
	pointerBytes      = sizeOf[uintptr]()
	sectionSize       = sizeOf[query.Section]()
	nodeSize          = sizeOf[query.Node]()
	attrSize          = sizeOf[query.Attr]()
	edgeSize          = sizeOf[query.Edge]()
	breakSize         = sizeOf[query.Break]()
	frontierSize      = sizeOf[query.Frontier]()
	trailSize         = sizeOf[query.Trail]()
	configEndSize     = sizeOf[query.ConfigEnd]()
	configValueSize   = sizeOf[query.ConfigValue]()
	configAbsentSize  = sizeOf[query.ConfigAbsent]()
)

func sizeOf[T any]() int64 { return int64(reflect.TypeFor[T]().Size()) }

// heldAnswerBytes estimates what holding a keeps live: its answer's nodes, edges, results, breaks and frontier with
// their strings, and each index built on it. Strings an answer shares with the held generation are counted as its
// own, so the estimate is over, never under (TestHeldAnswerBytes_coverTheHeap measures it).
func heldAnswerBytes(a *HeldAnswer) int64 {
	s := a.sec
	n := sectionBytes(s) + s.Routes.Bytes()
	nodes, edges := int64(len(s.Nodes)), int64(len(s.Edges))
	if a.wrapped != nil {
		n += nodes * indexEntryBytes // byID
		if a.wrapped.from != nil {
			n += int64(len(a.wrapped.from))*indexEntryBytes + edges*pointerBytes
		}
		n += int64(len(a.wrapped.res)) * pointerBytes
	}
	if a.operand != nil {
		n += (int64(len(s.Result)) + nodes) * indexEntryBytes
		if len(s.Trails) > 0 {
			n += sectionBytes(s) // a set operation reads the answer with its trails listed: a copy (query.Materialized)
		}
	}
	n += int64(len(a.hash))
	if a.members != nil {
		// groups, members, nodes, from, breaks and frontier: an entry per node, group and edge at most for each
		n += (2*nodes+edges+int64(len(s.Breaks))+int64(len(s.Frontier))+int64(len(s.Result)))*indexEntryBytes + edges*pointerBytes
	}
	for _, c := range a.configs {
		n += configEndSize + int64(len(c.End)+len(c.Field)+len(c.Key)+len(c.Unknown))
		for _, v := range c.Values {
			n += configValueSize + int64(len(v.Value)+len(v.Path)+len(v.Scope))
		}
		for _, ab := range c.Absent {
			n += configAbsentSize + int64(len(ab.Path)+len(ab.Reason))
		}
	}
	if a.trails != nil {
		// its node index, forward and reverse adjacency, reached sets and edge positions: an entry per node and two
		// positions per edge for each
		n += 4*nodes*indexEntryBytes + 4*edges*pointerBytes
	}
	return n
}

// nodeBytes is what a node of an answer holds.
func nodeBytes(nd *query.Node) int64 {
	n := nodeSize + int64(len(nd.ID)+len(nd.Handle)+len(nd.Kind)+len(nd.Name)+len(nd.File)+len(nd.Basis))
	n += int64(cap(nd.Attrs)) * attrSize // the list was grown: what it has room for is held too
	for _, at := range nd.Attrs {
		n += int64(len(at.Name) + len(at.Value))
	}
	return n
}

// sectionBytes is what answer s holds: each list's items at their size with their strings.
func sectionBytes(s *query.Section) int64 {
	n := sectionSize
	for i := range s.Nodes {
		n += nodeBytes(&s.Nodes[i])
	}
	for i := range s.Edges {
		n += edgeBytes(&s.Edges[i])
	}
	for _, r := range s.Result {
		n += stringHeaderBytes + int64(len(r))
	}
	for i := range s.Breaks {
		b := &s.Breaks[i]
		n += breakSize + int64(len(b.At)+len(b.Kind)+len(b.Reason)+len(b.Detail)+len(b.Far)+len(b.FarKey))
		for j := range b.Candidates {
			n += edgeBytes(&b.Candidates[j])
		}
	}
	for i := range s.Frontier {
		f := &s.Frontier[i]
		n += frontierSize + int64(len(f.At)+len(f.Handle))
	}
	for i := range s.Trails {
		t := &s.Trails[i]
		n += trailSize + int64(len(t.Group)+len(t.By)+len(t.Start)+len(t.End))
	}
	return n
}

func edgeBytes(e *query.Edge) int64 {
	return edgeSize + int64(len(e.From)+len(e.To)+len(e.Kind)+len(e.Family)+len(e.EdgeKind)+
		len(e.Evidence)+len(e.Handle)+len(e.Crossed)+len(e.Form))
}
