package memgraph

import (
	"cmp"
	"reflect"
	"regexp/syntax"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Keyed starts. A question with no starts tests its start predicate at
// every node of the generation. Where the predicate names keys — a held key attribute's (a call's callees: callee),
// a name of the start node itself (ownNameCands: a callable by its name, by its file's path),
// or a stored edge to a node whose name a name predicate matches (detect.LinkedCalls: a call's link edge to a
// callable whose key a pattern matches), or an edge to a node so keyed (detect.OperandsAt: an operand of a call of
// a callee) — the nodes it can hold at, or be undecided at, are read from key indexes held with the graph, and only
// they are tested, in node order, by the same predicate. Every other node fails one of the predicate's parts, so the
// answer and the breaks the predicate records (an open callee set's: evalAttr) are the scan's.
//
// The indexes are lifetime caches of the graph (life_charge.go): made as a question first asks for one, charged as
// they are made, and dropped with the caller memo when the adjacency they were read from changes (forgetKeyIndexes).

// keyEntry is one (key, node) row of a key index.
type keyEntry struct {
	key  string
	node uint32
}

// attrKeyIndex is a key attribute's keys over the nodes of the kinds it is read at, sorted by key then node: the nodes
// holding a key are one binary search away. undecided are the nodes where a predicate on the attribute is not
// decided (its value unknown, or its values an open set: evalAttr), in node order: a predicate on the attribute
// records its break there, so they are tested too.
type attrKeyIndex struct {
	rows      []keyEntry  // keysByName: the keys; keysBySuffix: each key reversed
	hashed    []hashEntry // keysHashed
	undecided []uint32
}

// keyOrder is how a key index holds its keys.
type keyOrder uint8

const (
	// keysHashed: their hashes (an attribute predicate looks its keys up exactly: hashes sort several times faster)
	keysHashed keyOrder = iota
	// keysByName: the keys themselves, in key order (a name predicate matches them exactly, by prefix or by a
	// pattern's literal prefixes)
	keysByName
	// keysBySuffix: each key reversed, in that order (a name predicate whose pattern ends in literal text, anchored at
	// the end: a callable's name and its last dotted parts, gql's named)
	keysBySuffix
)

// ownedKey names the targets of one family's edges in one direction of the kinds that hold their owner's name.
type ownedKey struct {
	fam   graphaccess.Family
	adj   Adjacency
	kinds kindSet
}

// keyIndexes are the graph's key indexes: per held attribute and the kinds it is read at, and per family edge
// direction the targets of the kinds holding their owner's name (ownedTargets).
type keyIndexes struct {
	mu    sync.Mutex
	attrs map[keyIndexKey]*attrKeyIndex
	owned map[ownedKey][]ownedEntry
	bytes int64
}

type keyIndexKey struct {
	attr  string
	kinds kindSet
	order keyOrder
	// ops: the index reads only the values at these ops (a predicate's own ops field, which rejects any other node
	// before its attributes are read: evalFields), as their decimal list; "" reads every node of its kinds
	ops string
}

// hashEntry is one (key hash, node) row of a key index looked up exactly.
type hashEntry struct {
	hash uint64
	node uint32
}

// keyHash is the 64-bit FNV-1a hash of key k: a key index's exact lookup reads the nodes of its hash, a superset of
// those holding k (the predicate tests each).
func keyHash(k string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(k); i++ {
		h ^= uint64(k[i])
		h *= 1099511628211
	}
	return h
}

var (
	keyEntryBytes   = int64(reflect.TypeFor[keyEntry]().Size())
	hashEntryBytes  = int64(reflect.TypeFor[hashEntry]().Size())
	ownedEntryBytes = int64(reflect.TypeFor[ownedEntry]().Size())
	idBytes         = int64(reflect.TypeFor[uint32]().Size())
)

// keyIndexOf is attribute h's key index over the nodes of kinds ks (ks within h's carriers), made at its first ask.
// Safe for concurrent questions: made outside the lock, the same by every making.
func (gr *Graph) keyIndexOf(h *heldAttr, ks kindSet, order keyOrder, ops []model.OpKind) *attrKeyIndex {
	ops = slices.Clone(ops)
	slices.Sort(ops)
	ops = slices.Compact(ops)
	var opsKey strings.Builder
	for _, o := range ops {
		opsKey.WriteString(strconv.Itoa(int(o)))
		opsKey.WriteByte(' ')
	}
	ik := keyIndexKey{h.Name, ks, order, opsKey.String()}
	at := NodePred{Ops: ops} // the nodes the predicate's ops admit (none given: every node)
	m := &gr.keyIdx
	m.mu.Lock()
	x := m.attrs[ik]
	m.mu.Unlock()
	if x != nil {
		return x
	}
	x = &attrKeyIndex{}
	var v uint32
	// one visit for every node (a closure made per node was a fifth of the index's making on Sentry)
	var keyBytes int64 // the reversed keys' own bytes (the keys themselves are the graph's)
	visit := func(key string) { x.hashed = append(x.hashed, hashEntry{keyHash(key), v}) }
	switch order {
	case keysByName:
		visit = func(key string) { x.rows = append(x.rows, keyEntry{key, v}) }
	case keysBySuffix:
		visit = func(key string) {
			x.rows = append(x.rows, keyEntry{reversed(key), v})
			keyBytes += int64(len(key))
		}
	case keysHashed:
	}
	for n, k := range gr.Kinds {
		if ks&kinds(k) == 0 || len(ops) > 0 && !gr.evalFields(&at, uint32(n), nil, ProductionCode, nil) {
			continue
		}
		v = uint32(n)
		if h.Unknown != nil && h.Unknown(gr, v) != model.ReasonInvalid || h.Open != nil && h.Open(gr, v, nil) != nil {
			x.undecided = append(x.undecided, v)
		}
		h.names(gr, v, visit)
	}
	slices.SortFunc(x.rows, func(a, b keyEntry) int { return cmp.Or(strings.Compare(a.key, b.key), cmp.Compare(a.node, b.node)) })
	slices.SortFunc(x.hashed, func(a, b hashEntry) int { return cmp.Or(cmp.Compare(a.hash, b.hash), cmp.Compare(a.node, b.node)) })
	m.mu.Lock()
	defer m.mu.Unlock()
	if held := m.attrs[ik]; held != nil {
		return held
	}
	if m.attrs == nil {
		m.attrs = map[keyIndexKey]*attrKeyIndex{}
	}
	m.attrs[ik] = x
	n := int64(cap(x.rows))*keyEntryBytes + keyBytes + int64(cap(x.hashed))*hashEntryBytes + int64(cap(x.undecided))*idBytes
	m.bytes += n
	gr.lifeGrew(n)
	gr.prof.Count("key indexes made", 1)
	return x
}

// ownedEntry is a target of a family's edges and the callable owning it (its name's carrier: carrierAt).
type ownedEntry struct {
	owner, node uint32
}

// ownedTargets are the targets of family fam's edges in direction adj of kinds ks (a name's fromOwner kinds: the
// nodes holding their owner's name) that a callable owns, sorted by owner then node: a name's matching callables
// name their owned targets by one binary search each. Made at its first ask.
func (gr *Graph) ownedTargets(fam graphaccess.Family, adj Adjacency, ks kindSet) []ownedEntry {
	ok := ownedKey{fam, adj, ks}
	m := &gr.keyIdx
	m.mu.Lock()
	xs, held := m.owned[ok]
	m.mu.Unlock()
	if held {
		return xs
	}
	back := gr.adj(opposite(adj)) // the edges into a target, from its sources
	for t, k := range gr.Kinds {
		if ks&kinds(k) == 0 {
			continue
		}
		if c, owned := gr.carrierAt(0, ks, uint32(t)); owned {
			into := false
			back.Edges(uint32(t), fam, func(uint32) { into = true })
			if into {
				xs = append(xs, ownedEntry{c, uint32(t)})
			}
		}
	}
	slices.SortFunc(xs, func(a, b ownedEntry) int { return cmp.Or(cmp.Compare(a.owner, b.owner), cmp.Compare(a.node, b.node)) })
	m.mu.Lock()
	defer m.mu.Unlock()
	if held, ok2 := m.owned[ok]; ok2 {
		return held
	}
	if m.owned == nil {
		m.owned = map[ownedKey][]ownedEntry{}
	}
	m.owned[ok] = xs
	n := int64(cap(xs)) * ownedEntryBytes
	m.bytes += n
	gr.lifeGrew(n)
	return xs
}

// ownedBy appends the targets of xs (sorted by owner) that callable c owns.
func ownedBy(xs []ownedEntry, c uint32, out []uint32) []uint32 {
	i := sort.Search(len(xs), func(i int) bool { return xs[i].owner >= c })
	for ; i < len(xs) && xs[i].owner == c; i++ {
		out = append(out, xs[i].node)
	}
	return out
}

// forgetKeyIndexes drops the key indexes, and the nodes shown last: the adjacency or the call facts they were read from changed.
func (gr *Graph) forgetKeyIndexes() {
	m := &gr.keyIdx
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attrs, m.owned = nil, nil
	gr.lifeGrew(-m.bytes) // returned at the next charge
	m.bytes = 0
	gr.shown.drop(gr)
}

// exact appends the nodes holding key k (an index of hashes: those holding a key of k's hash).
func (x *attrKeyIndex) exact(k string, out []uint32) []uint32 {
	if x.rows == nil {
		h := keyHash(k)
		i := sort.Search(len(x.hashed), func(i int) bool { return x.hashed[i].hash >= h })
		for ; i < len(x.hashed) && x.hashed[i].hash == h; i++ {
			out = append(out, x.hashed[i].node)
		}
		return out
	}
	i := sort.Search(len(x.rows), func(i int) bool { return x.rows[i].key >= k })
	for ; i < len(x.rows) && x.rows[i].key == k; i++ {
		out = append(out, x.rows[i].node)
	}
	return out
}

// matching is the nodes holding a key that starts with one of prefixes and that p matches. A key many nodes hold (the
// callee of many calls) is matched once: its rows follow one another.
func (x *attrKeyIndex) matching(p *NamePred, prefixes []string) []uint32 {
	var out []uint32
	for _, pre := range prefixes {
		i := sort.Search(len(x.rows), func(i int) bool { return x.rows[i].key >= pre })
		last, match, first := "", false, true
		for ; i < len(x.rows) && strings.HasPrefix(x.rows[i].key, pre); i++ {
			if k := x.rows[i].key; first || k != last {
				last, match, first = k, p.matches(k), false
			}
			if match {
				out = append(out, x.rows[i].node)
			}
		}
	}
	return out
}

// ending is the nodes of a suffix index (keysBySuffix) holding a key that p matches and that ends with one of
// sufs' texts, or is one exactly where it is whole.
func (x *attrKeyIndex) ending(p *NamePred, sufs []litSuffix) []uint32 {
	var out []uint32
	for _, s := range sufs {
		r := reversed(s.text)
		i := sort.Search(len(x.rows), func(i int) bool { return x.rows[i].key >= r })
		last, match, first := "", false, true
		for ; i < len(x.rows) && strings.HasPrefix(x.rows[i].key, r); i++ {
			if s.whole && len(x.rows[i].key) != len(r) {
				break // the key equal to r sorts first among those it starts
			}
			if k := x.rows[i].key; first || k != last {
				last, match, first = k, p.matches(reversed(k)), false
			}
			if match {
				out = append(out, x.rows[i].node)
			}
		}
	}
	return out
}

// reversed is k's bytes in reverse order (a suffix index's key: a key ending in a text starts with its reversal).
func reversed(k string) string {
	b := make([]byte, len(k))
	for i := 0; i < len(k); i++ {
		b[len(k)-1-i] = k[i]
	}
	return string(b)
}

// startCands are the only nodes question d, asked with no starts over the whole generation, can start at or record a
// start predicate's break at, sorted (ok false: no part of its start predicate is keyed; every node is tested).
func (gr *Graph) startCands(d *Desc) ([]uint32, bool) {
	if !keyedStarts {
		return nil, false
	}
	return gr.predCands(&d.StartWhen, d.StartKinds, true)
}

// keyedStarts: a question with no starts tests only its keyed candidates (startCands); a test turns it off to compare
// the answers with the scan's (ScanEveryStart).
var keyedStarts = true

// predCands are, sorted and once each, a superset of the nodes at which predicate p holds, and where breaks is set
// (p is a question's own: run.holds records a break where it is undecided) of those where it is undecided, read from
// the key indexes through the narrowest keyed part of p (ok false: none is keyed). An edge shape's far predicate
// holds only where it is decided (Graph.has), so its undecided nodes are no targets.
func (gr *Graph) predCands(p *NodePred, startKinds []Kind, breaks bool) ([]uint32, bool) {
	var best []uint32
	found := false
	take := func(c []uint32, ok bool) {
		if ok && (!found || len(c) < len(best)) {
			best, found = c, true
		}
	}
	for i := range p.Attrs {
		take(gr.attrCands(&p.Attrs[i], p.Ops, breaks))
	}
	for i := range p.Has {
		if p.Has[i].To.Sub == nil {
			take(gr.hasCands(&p.Has[i]))
		}
	}
	ks := kinds(p.Kinds...)
	if len(p.Kinds) == 0 {
		ks = kinds(startKinds...)
	}
	for i := range p.Names {
		take(gr.ownNameCands(&p.Names[i], ks, breaks))
	}
	return best, found
}

// ownNameCands are the nodes of kinds ks (a question's start kinds, or its predicate's own) that may hold a name
// name predicate p matches, read from a key index of the name's attribute, and with breaks those where the attribute
// is undecided (evalName records the open set's break there). Placed — read from an index, never by testing every
// node — are these patterns (case not folded):
//   - exact: the key itself (keysByName);
//   - prefix, and a regular expression anchored at its start whose matches all start with literal text (gql's in: a
//     path's prefix, `^dir/`): the keys under each literal prefix (keysByName, regexPrefixes);
//   - a regular expression anchored at its end whose matches all end with literal text (gql's named: a name and its
//     last dotted parts, `(^|[/.])T\.get$`): the keys ending with each literal suffix, or equal to one where the
//     pattern anchors it at the start too (keysBySuffix, regexSuffixes).
//   - a pattern with no literal start or end (gql's Contains: `^[^(]*get`) and a substring: every key, each matched once
//     whatever the number of nodes that hold it (keysByName).
//
// A folded match is not placed (ok false): every node is tested. Neither is a name the start kinds hold from their owner (an operation by its function's name: the nodes a
// callable owns are no keys of the index), nor one with a narrowing of its own (field, variable, type, route).
func (gr *Graph) ownNameCands(p *NamePred, ks kindSet, breaks bool) ([]uint32, bool) {
	src := p.src
	if src.has != nil || src.also != nil || p.Fold || ks == 0 || ks&src.fromOwner != 0 {
		return nil, false
	}
	h := heldAttrs[src.attr]
	if h.Keys == nil {
		return nil, false
	}
	ks &= src.carriers // a node of any other kind holds no name of src: the predicate fails there
	if ks == 0 {
		return []uint32{}, true
	}
	var out []uint32
	var x *attrKeyIndex
	switch p.Match {
	case MatchExact:
		x = gr.keyIndexOf(h, ks, keysByName, nil)
		out = x.exact(p.Text, nil)
	case MatchPrefix:
		x = gr.keyIndexOf(h, ks, keysByName, nil)
		out = x.matching(p, []string{p.Text})
	case MatchRegex:
		if pre := regexPrefixes(p.Text); !slices.Contains(pre, "") {
			x = gr.keyIndexOf(h, ks, keysByName, nil)
			out = x.matching(p, pre)
			break
		}
		if suf, ok := regexSuffixes(p.Text); ok {
			x = gr.keyIndexOf(h, ks, keysBySuffix, nil)
			out = x.ending(p, suf)
			break
		}
		x = gr.keyIndexOf(h, ks, keysByName, nil)
		out = x.matching(p, []string{""})
	case MatchSubstring:
		x = gr.keyIndexOf(h, ks, keysByName, nil)
		out = x.matching(p, []string{""})
	case MatchInvalid:
		return nil, false
	}
	if breaks {
		out = append(out, x.undecided...)
	}
	return sortedOnce(out), true
}

// attrCands are the nodes holding one of a's keys, and with breaks those where a is undecided (evalAttr), for a key
// attribute read at the node itself and matched exactly: any other node of a carrier kind holds no key a lists and
// is decided. ops are the predicate's own ops: a node at another op fails it before a is read (evalFields).
func (gr *Graph) attrCands(a *AttrPred, ops []model.OpKind, breaks bool) ([]uint32, bool) {
	h := a.Attr
	if h.Keys == nil || h.Prefix || h.FromOwner != 0 || h.RunCarriers != 0 || len(a.Keys) == 0 {
		return nil, false
	}
	x := gr.keyIndexOf(h, h.Carriers, keysHashed, ops)
	var out []uint32
	if breaks {
		out = slices.Clone(x.undecided)
	}
	for _, k := range a.Keys {
		out = x.exact(k, out)
	}
	return sortedOnce(out), true
}

// hasCands are the sources of the edges of shape h into the nodes its far predicate may hold at: the stored edges
// (and a channel send's view edges, sentThroughCopy) read backwards from those targets. A family a question reads
// through a view or its own indirect edges (keyedFamily) is not narrowed.
func (gr *Graph) hasCands(h *HasEdge) ([]uint32, bool) {
	if !keyedFamily(h.Fam) {
		return nil, false
	}
	targets, ok := gr.predCands(&h.To, nil, false)
	if !ok {
		targets, ok = gr.nameCands(h)
	}
	if !ok {
		return nil, false
	}
	back := gr.adj(opposite(h.Adj))
	var out []uint32
	for _, t := range targets {
		back.Edges(t, h.Fam, func(k uint32) { out = append(out, back.To[k]) })
	}
	if h.Fam == graphaccess.FamLink && gr.chanSendOps != nil {
		// the view of a send through a copy of a channel: chanOpSentTo forward, chanSendOps backward
		views := gr.chanSendOps
		if h.Adj == In {
			views = gr.chanOpSentTo
		}
		for _, t := range targets {
			out = append(out, views[t]...)
		}
	}
	return sortedOnce(out), true
}

// nameCands are the targets of edge shape h whose name h's far predicate may match: the carriers of a name it reads
// whose key matches (a key index of the name's attribute), and every target of the family of a kind holding its
// owner's name (the name's fromOwner kinds: the predicate tests it).
func (gr *Graph) nameCands(h *HasEdge) ([]uint32, bool) {
	for i := range h.To.Names {
		p := &h.To.Names[i]
		src := p.src
		if src.has != nil || src.also != nil {
			continue
		}
		x := gr.keyIndexOf(heldAttrs[src.attr], src.carriers, keysByName, nil)
		var out []uint32
		switch {
		case p.Match == MatchExact && !p.Fold:
			out = x.exact(p.Text, out)
		case p.Match == MatchPrefix && !p.Fold:
			out = x.matching(p, []string{p.Text})
		case p.Match == MatchRegex && !p.Fold:
			out = x.matching(p, regexPrefixes(p.Text))
		default:
			out = x.matching(p, []string{""})
		}
		if src.fromOwner != 0 {
			// a node a matching callable owns holds its name, and one a modifier's body owns the name of the callable
			// whose body it is (holdsName): the owned targets of the matching callables and of the bodies of them
			matched := sortedOnce(out) // the matching carriers
			owners := slices.Clone(matched)
			for b, f := range gr.inlineOwner {
				if _, in := slices.BinarySearch(matched, f); in {
					owners = append(owners, b) // b is a body callable: the owner of its nodes
				}
			}
			owners = sortedOnce(owners)
			out = matched
			owned := gr.ownedTargets(h.Fam, h.Adj, src.fromOwner)
			for _, c := range owners {
				out = ownedBy(owned, c, out)
			}
			if h.Fam == graphaccess.FamLink {
				views := gr.chanOpSentTo // the targets of the view edges (hasCands)
				if h.Adj == Out {
					views = gr.chanSendOps
				}
				for t := range views {
					if c, ok := gr.carrierAt(0, src.fromOwner, t); ok {
						if _, in := slices.BinarySearch(owners, c); in {
							out = append(out, t)
						}
					}
				}
			}
		}
		return sortedOnce(out), true
	}
	return nil, false
}

// keyedFamily reports whether a has edge of family fam is read by its stored rows alone, so its sources are its
// targets' rows read backwards: not a view family eachEdge makes (FamDeclRead, FamGuardOf, FamNearestGuard, FamExitGuard,
// FamIdentity, FamElemsWrite, the dispatched rows of FamArg and FamRet, the calls through a field of FamCreationCall) nor one a question adds indirect edges to
// (indirectEdges: FamArg, FamRet, FamCalleeValue, FamCreatedCallee, FamYield). FamLink's channel views are read
// backwards by hasCands.
func keyedFamily(fam graphaccess.Family) bool {
	switch fam {
	case FamDeclRead, FamGuardOf, FamNearestGuard, FamExitGuard, FamIdentity, FamElemsWrite, FamArg, FamRet, FamCalleeValue,
		FamCreatedCallee, FamYield, FamCreationCall:
		return false
	}
	return true
}

// opposite is the other direction of the adjacency.
func opposite(a Adjacency) Adjacency {
	if a == In {
		return Out
	}
	return In
}

// sortedOnce sorts xs and drops repeats.
func sortedOnce(xs []uint32) []uint32 {
	slices.Sort(xs)
	return slices.Compact(xs)
}

// regexPrefixes are literal prefixes one of which every key regular expression text matches starts with (a whole
// match is anchored at the text's start, `^`): the literal alternatives of `^(a|b)$`, the package prefix of a library
// key pattern. [""] where none is known: every key is tested.
func regexPrefixes(text string) []string {
	re, err := syntax.Parse(text, syntax.Perl)
	if err != nil {
		return []string{""} // compiled at decode: not reached
	}
	if re.Op != syntax.OpConcat || len(re.Sub) == 0 || re.Sub[0].Op != syntax.OpBeginText {
		return []string{""}
	}
	ps, _ := litPrefixes(&syntax.Regexp{Op: syntax.OpConcat, Sub: re.Sub[1:]})
	for _, p := range ps {
		if p == "" {
			return []string{""}
		}
	}
	return ps
}

// litSuffix is literal text every match through one branch of a pattern ends with; whole: the match is that text
// exactly (the pattern anchors it at the start too).
type litSuffix struct {
	text  string
	whole bool
}

// regexSuffixes are the literal suffixes one of which every match of key regular expression text ends with (a whole
// match is anchored at the text's end, `$`): `(^|[/.])get$` ends with ".get" or "/get" or is "get". ok false where
// some match may end in any text: every key is tested.
func regexSuffixes(text string) (sufs []litSuffix, ok bool) {
	re, err := syntax.Parse(text, syntax.Perl)
	if err != nil {
		return nil, false // compiled at decode: not reached
	}
	if re.Op != syntax.OpConcat || len(re.Sub) == 0 || re.Sub[len(re.Sub)-1].Op != syntax.OpEndText {
		return nil, false
	}
	sufs, _ = litSuffixesOf(&syntax.Regexp{Op: syntax.OpConcat, Sub: re.Sub[:len(re.Sub)-1]})
	for _, s := range sufs {
		if s.text == "" && !s.whole {
			return nil, false
		}
	}
	return sufs, true
}

// maxCharClass bounds the characters of a class a suffix is expanded over ([/.] is two).
const maxCharClass = 16

// litSuffixesOf are the literal suffixes one of which every match of re ends with; open: some match through re may
// go on before it (a suffix of the text before re is not known), so a concatenation stops extending at re. A suffix
// whole is a match of the whole key: the pattern is anchored at the start there (`^`).
func litSuffixesOf(re *syntax.Regexp) (sufs []litSuffix, open bool) {
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return []litSuffix{{}}, true
		}
		return []litSuffix{{text: string(re.Rune)}}, false
	case syntax.OpEmptyMatch:
		return []litSuffix{{}}, false
	case syntax.OpBeginText:
		return []litSuffix{{whole: true}}, false
	case syntax.OpCharClass:
		var rs []rune
		for i := 0; i+1 < len(re.Rune); i += 2 {
			for r := re.Rune[i]; r <= re.Rune[i+1]; r++ {
				if rs = append(rs, r); len(rs) > maxCharClass {
					return []litSuffix{{}}, true
				}
			}
		}
		for _, r := range rs {
			sufs = append(sufs, litSuffix{text: string(r)})
		}
		return sufs, false
	case syntax.OpCapture:
		return litSuffixesOf(re.Sub[0])
	case syntax.OpAlternate:
		for _, s := range re.Sub {
			ss, o := litSuffixesOf(s)
			sufs = append(sufs, ss...)
			open = open || o
		}
		if len(sufs) > maxPrefixes {
			return []litSuffix{{}}, true
		}
		return sufs, open
	case syntax.OpConcat:
		sufs = []litSuffix{{}}
		for i := len(re.Sub) - 1; i >= 0; i-- {
			before, o := litSuffixesOf(re.Sub[i])
			if len(sufs)*len(before) > maxPrefixes {
				return sufs, true
			}
			next := make([]litSuffix, 0, len(sufs)*len(before))
			for _, a := range sufs {
				if a.whole { // anchored at the start already: nothing comes before it
					next = append(next, a)
					continue
				}
				for _, b := range before {
					next = append(next, litSuffix{text: b.text + a.text, whole: b.whole})
				}
			}
			sufs = next
			if o {
				return sufs, true
			}
		}
		return sufs, false
	}
	return []litSuffix{{}}, true
}

// requiredTexts are texts one of which every match of re holds: the longest literal of a sequence, the literals of every
// branch. nil where none is known. Looking a key for them is many times cheaper than matching it.
func requiredTexts(re *syntax.Regexp) []string {
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase == 0 {
			return []string{string(re.Rune)}
		}
	case syntax.OpCapture, syntax.OpPlus:
		return requiredTexts(re.Sub[0])
	case syntax.OpAlternate:
		var out []string
		for _, s := range re.Sub {
			ts := requiredTexts(s)
			if ts == nil {
				return nil
			}
			out = append(out, ts...)
		}
		if len(out) <= maxCharClass { // more are as dear to look for as the match
			return out
		}
	case syntax.OpConcat:
		var best []string
		shortest := 0
		for _, s := range re.Sub {
			ts := requiredTexts(s)
			if ts == nil {
				continue
			}
			n := len(slices.MinFunc(ts, func(a, b string) int { return len(a) - len(b) }))
			if n > shortest {
				best, shortest = ts, n
			}
		}
		return best
	}
	return nil
}

// maxPrefixes bounds the literal prefixes litPrefixes expands to; past it the prefixes so far stand (each is still
// a prefix of every match through it).
const maxPrefixes = 4096

// litPrefixes are strings one of which every match of re starts with; whole: every match is one of them exactly.
func litPrefixes(re *syntax.Regexp) (ps []string, whole bool) {
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return []string{""}, false
		}
		return []string{string(re.Rune)}, true
	case syntax.OpEmptyMatch, syntax.OpEndText:
		return []string{""}, true
	case syntax.OpCapture:
		return litPrefixes(re.Sub[0])
	case syntax.OpAlternate:
		whole = true
		for _, s := range re.Sub {
			sp, w := litPrefixes(s)
			ps = append(ps, sp...)
			whole = whole && w
		}
		if len(ps) > maxPrefixes {
			return []string{""}, false
		}
		return ps, whole
	case syntax.OpConcat:
		ps = []string{""}
		for _, s := range re.Sub {
			sp, w := litPrefixes(s)
			if len(ps)*len(sp) > maxPrefixes {
				return ps, false
			}
			next := make([]string, 0, len(ps)*len(sp))
			for _, a := range ps {
				for _, b := range sp {
					next = append(next, a+b)
				}
			}
			ps = next
			if !w {
				return ps, false
			}
		}
		return ps, true
	}
	return []string{""}, false
}
