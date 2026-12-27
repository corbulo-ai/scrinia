package memgraph

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The held attributes (steps 4.5–4.10): facts of the stored tables a written query tests as node
// predicate fields. One table names them, so decoding, the schema check (S3 carriers, the names S11 counts), the
// conformance check (no value on a non-carrier) and the unknown-value check (lane rule 1) are written once.

// AttrPred is a predicate field over one held attribute (heldAttrs): the node holds some value in Vals (an enum
// attribute; a bit attribute holds when its value shares a listed bit), some key in Keys (a key attribute: exact
// stable keys, never a pattern; a prefix attribute: keys starting with one, the scope's own form), or a number in
// Num's range (a numeric attribute).
type AttrPred struct {
	Attr *heldAttr
	Vals []uint32
	Keys []string
	Num  NumPred
	// keySet is Keys as a set, for a key attribute matched exactly: a node's key is looked up, not compared with
	// every key listed (a find of the string literals spelling 8,567 member names compared each literal with all of
	// them: 21 s on ca4be0fc gen 11).
	keySet map[string]struct{}
}

// hasKey reports whether exact key k is one of a's Keys.
func (a *AttrPred) hasKey(k string) bool {
	if a.keySet != nil {
		_, ok := a.keySet[k]
		return ok
	}
	return slices.Contains(a.Keys, k)
}

// keyPred is the predicate over key attribute h holding a key among keys.
func keyPred(h *heldAttr, keys []string) AttrPred {
	a := AttrPred{Attr: h, Keys: keys}
	if !h.Prefix {
		a.keySet = make(map[string]struct{}, len(keys))
		for _, k := range keys {
			a.keySet[k] = struct{}{}
		}
	}
	return a
}

// NumPred is a numeric attribute's range, both ends inclusive: written {gt, ge, lt, le, eq}, every one stated must
// hold.
type NumPred struct {
	Lo, Hi uint32
}

func (p NumPred) holds(v uint32) bool { return p.Lo <= v && v <= p.Hi }

// heldAttr is one attribute of the held graph read from the stored tables the load holds: its predicate field's key, the node kinds carrying it, the model enum naming its values, and the stored
// column it reads. Each and Keys visit nothing on a node of another kind (CheckSchema proves it on every fixture
// generation); a stored enum value Valid rejects fails the load (checkHeldAttrs, lane rule 1).
type heldAttr struct {
	Name     string
	Carriers kindSet
	// FromOwner are the kinds that hold the attribute's value of their owner callable (owner_attrs.go): Each, Keys
	// and Has are read at the owner, never at the node, so they visit nothing on these kinds.
	FromOwner kindSet
	// Vocab names the values (the model enum's String() names); nil for a key attribute.
	Vocab func() map[string]uint32
	// Bits: a value is a bit set (a node holds when its value shares a bit the predicate lists).
	Bits bool
	// Valid is the model's own check of a stored value (an unknown value is an error, never a default).
	Valid func(v uint32) bool
	Each  func(gr *Graph, n uint32, visit func(v uint32))
	Keys  func(gr *Graph, n uint32, visit func(k string))
	// Named are further keys of a key attribute's nodes that a predicate finds the node by and that the attribute does not
	// show (a callee's published name: calleePublished shows it). Every match of a key reads both (names).
	Named func(gr *Graph, n uint32, visit func(k string))
	// Key is a key attribute's one key at a node, when it holds at most one: registerAttrs makes Keys of it, and a
	// name predicate reads it with no visit closure (one allocation per node tested otherwise).
	Key func(gr *Graph, n uint32) (string, bool)
	// EmptyKey: a key attribute whose keys may be the empty string (a literal's text, ""): a predicate may ask it.
	// Any other attribute's empty key names nothing and is refused.
	EmptyKey bool
	// Prefix: a key attribute a predicate matches by prefix (the scope's form: a directory and what is under it);
	// it repeats a key the node shows elsewhere, so it is not shown.
	Prefix bool
	// Num is a numeric attribute's value at n (ok false: n holds none).
	Num func(gr *Graph, n uint32) (v uint32, ok bool)
	// RunCarriers are the kinds whose value the question's run decodes from the stored rows when the predicate is
	// tested (RunHolds: a value's line, from its op's site and its file's line starts); the graph form of Holds
	// cannot read it, so the schema check refuses the attribute on these kinds where that form reads the predicate.
	RunCarriers kindSet
	RunHolds    func(r *run, n uint32, p NumPred) bool
	// Has: whether node n, of a carrier kind, carries the attribute (nil: every node of a carrier kind); a negation
	// holds only on nodes carrying every attribute it names.
	Has func(gr *Graph, n uint32) bool
	// Unknown is why n's value is not known (its stored row is absent): the predicate is undecided there, an absent
	// break (ReasonInvalid: known).
	Unknown func(gr *Graph, n uint32) model.Reason
	// Open is why n's values are an open set (nil: they are every value it has): the values it holds hold, and a
	// value it does not hold is not decided there — the predicate and its negation are undecided with this break,
	// and a group puts n in the groups of the values it holds, never the group of no value.
	// vals are the values a predicate asks (nil: any value, a group's key). With OpenHides, an open set decides
	// nothing: no value holds there (the predicate and its negation are undecided) and n joins no group.
	Open      func(gr *Graph, n uint32, vals []uint32) *undecided
	OpenHides bool
	// Reasons: the attribute's values are model.Reason values (why a set is open) and setClosed: a break may take its
	// reason from it (BreakRule.FromAttr).
	Reasons bool
	// Joined: the values are a join of other held rows the reader makes when the attribute is tested (no stored enum
	// column), so the load's check of stored values (checkHeldAttrs) has none to read; they are tested after the
	// load, once the edges they join over are held.
	Joined bool
	// Asked: a predicate tests the attribute and no node shows it: a scope every list tests, on every row of an answer,
	// would add to each answer what its rows' files say, and one read over a node's edges costs that per row.
	Asked bool
}

// heldAttrs are every held attribute, by predicate field key; each group's file appends its own (columns.go: N4).
var heldAttrs = map[string]*heldAttr{}

func registerAttrs(as ...*heldAttr) {
	for _, a := range as {
		if heldAttrs[a.Name] != nil {
			panic("memgraph: held attribute " + a.Name + " registered twice")
		}
		if a.Key != nil {
			if a.Keys != nil {
				panic("memgraph: held attribute " + a.Name + " states both Key and Keys")
			}
			key := a.Key
			a.Keys = func(gr *Graph, n uint32, visit func(string)) {
				if k, ok := key(gr, n); ok {
					visit(k)
				}
			}
		}
		heldAttrs[a.Name] = a
	}
}

// names visits every key a predicate on key attribute h finds node n by: the keys it shows (Keys), then Named's.
func (h *heldAttr) names(gr *Graph, n uint32, visit func(k string)) {
	h.Keys(gr, n, visit)
	if h.Named != nil {
		h.Named(gr, n, visit)
	}
}

// enumVocab is a model enum's names inverted over its values (plus extra named values the column stores, such as
// an Invalid that means "unknown").
func enumVocab[T interface {
	~uint8 | ~uint16 | ~uint32
	fmt.Stringer
}](vals []T, extra ...T) func() map[string]uint32 {
	return sync.OnceValue(func() map[string]uint32 { // built once: the names are read per node, never written
		m := map[string]uint32{}
		for _, v := range append(append([]T{}, vals...), extra...) {
			m[v.String()] = uint32(v)
		}
		return m
	})
}

// bitVocab names each single bit of a model bit set whose Valid accepts it.
func bitVocab[T interface {
	~uint8 | ~uint16 | ~uint32
	fmt.Stringer
}](valid func(T) bool) func() map[string]uint32 {
	return sync.OnceValue(func() map[string]uint32 { // built once: the names are read per node, never written
		m := map[string]uint32{}
		for b := T(1); b != 0 && valid(b); b <<= 1 {
			m[b.String()] = uint32(b)
		}
		return m
	})
}

// undecided is why a predicate neither holds nor fails at a node: the break the question records there (its kind,
// reason and detail). A soft one records no break: the predicate does not hold and its negation does not either,
// because the answer it rests on is incomplete and says so itself (an in predicate on an incomplete answer: in.go).
type undecided struct {
	kind   string
	reason model.Reason
	detail string
	soft   bool
}

// evalAttr is whether node n satisfies a, or why that is not decided (n's value is unknown). r is the question's
// run, which reads the attributes decoded when tested (RunCarriers); without it such an attribute does not hold.
func (gr *Graph) evalAttr(a *AttrPred, n uint32, r *run) (bool, *undecided) {
	h := a.Attr
	n, ok := gr.attrAt(h, n)
	if !ok {
		return false, nil
	}
	k := kinds(gr.Kinds[n])
	if h.Unknown != nil {
		if why := h.Unknown(gr, n); why != model.ReasonInvalid {
			return false, &undecided{kind: "absent", reason: why, detail: h.Name + " is not known"}
		}
	}
	if h.RunCarriers&k != 0 {
		return r != nil && h.RunHolds(r, n, a.Num), nil
	}
	if h.Num != nil {
		v, ok := h.Num(gr, n)
		return ok && a.Num.holds(v), nil
	}
	if h.Open != nil && h.OpenHides {
		if u := h.Open(gr, n, a.Vals); u != nil {
			return false, u
		}
	}
	if gr.holdsAttr(a, n) {
		return true, nil
	}
	if h.Open != nil {
		if u := h.Open(gr, n, a.Vals); u != nil {
			return false, u
		}
	}
	return false, nil
}

// carries reports whether node n carries attribute h (a negation's carrier rule).
func (gr *Graph) carries(h *heldAttr, n uint32) bool {
	n, ok := gr.attrAt(h, n)
	return ok && (h.Has == nil || h.Has(gr, n))
}

func (gr *Graph) holdsAttr(a *AttrPred, n uint32) bool {
	h := a.Attr
	n, ok := gr.attrAt(h, n)
	if !ok {
		return false
	}
	found := false
	if h.Keys != nil {
		h.names(gr, n, func(k string) {
			if h.Prefix {
				found = found || prefixed(a.Keys, k)
			} else {
				found = found || a.hasKey(k)
			}
		})
		return found
	}
	var mask uint32
	for _, v := range a.Vals {
		mask |= v
	}
	h.Each(gr, n, func(v uint32) {
		if h.Bits {
			found = found || v&mask != 0
		} else {
			found = found || in(a.Vals, v)
		}
	})
	return found
}

// HasEdge is the shape of an edge a node predicate asks for.
type HasEdge struct {
	Fam  graphaccess.Family
	Adj  Adjacency
	Edge EdgePred
	To   NodePred
	// ToOwner: the edge reaches the callable that owns the node (its stored owner), so a find asks for a call whose
	// callee is its own function instead of reading every call's callees and owners to join them.
	ToOwner bool
	// Eq: the node and the node the edge reaches share a value of a key, each read by its own key (keys.go,
	// EdgeEq): the join condition of the edge's two ends, as ToOwner is one.
	Eq *EdgeEq
}

// EdgePred is a predicate over an edge's attributes.
type EdgePred struct {
	Kinds []model.EdgeKind
	// NotKinds: the edge's Kind is none of these (the rows of a call resolved by its function value carry
	// KFuncValue; the direct link rows carry VArgParam and the dispatch rows KInterface).
	NotKinds []model.EdgeKind
	Aux      []uint32 // the edge's Aux is one of these
	// AuxAll: every bit set in the edge's Aux; AuxNone: none of these bits.
	AuxAll  uint32
	AuxNone uint32
	AuxEnd  []model.LibraryEnd
	Flag    Tri // Yes: Flag != 0
	Slot    []uint32
	Exact   Tri // Compl is Exact (Yes) or not (No)
	// SlotIsLast: an operand row at its user's last operand position (Yes) or not (No): FamOperand's Flag (rows.go),
	// the last operand of a concatenation (what the composed text ends with).
	SlotIsLast Tri
	// Narrow: the edge's target's callable is one the sub-query at the edge's site (its Slot) names (a candidate
	// edge of a dispatch or function-value call, narrowed by what its receiver or callee can be).
	Narrow *SubQuery
}

// attrs takes the held attributes' keys (heldAttrs) out of a node predicate object, decoded in key order, and
// returns the rest for the strict decode of the other fields.
func (s scope) attrs(raw json.RawMessage) (json.RawMessage, []AttrPred, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw, nil, s.errf("node predicate: %s given%s", jsonShape(raw), predHint(raw, err))
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if heldAttrs[k] != nil {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return raw, nil, nil
	}
	sort.Strings(keys)
	var out []AttrPred
	for _, k := range keys {
		h := heldAttrs[k]
		if s.d != nil {
			s.d.readAttr(k)
		}
		a := AttrPred{Attr: h}
		var err error
		switch {
		case h.Num != nil || h.RunHolds != nil:
			a.Num, err = numOf(s, m[k], k)
		case h.Keys != nil:
			var ks []string
			ks, err = keysOf(s, m[k], k, h.EmptyKey)
			a = keyPred(h, ks)
		default:
			a.Vals, err = names(s, m[k], k, h.Vocab())
		}
		if err != nil {
			return raw, nil, err
		}
		if h.Num == nil && h.RunHolds == nil && len(a.Vals)+len(a.Keys) == 0 {
			return raw, nil, s.errf("%s: an empty list holds for no node; leave the field out", k)
		}
		out = append(out, a)
		delete(m, k)
	}
	rest, err := json.Marshal(m)
	if err != nil {
		return raw, nil, s.errf("node predicate: %v", err)
	}
	return rest, out, nil
}

// keysOf decodes a key attribute's list of exact keys; the empty key only when empty allows it.
func keysOf(s scope, raw json.RawMessage, field string, empty bool) ([]string, error) {
	if err := s.listShape(raw, field); err != nil {
		return nil, err
	}
	var out []string
	err := s.each(raw, func(_ scope, it json.RawMessage) error {
		var k string
		if err := json.Unmarshal(it, &k); err != nil || k == "" && !empty {
			return s.errf("%s: a key expected, got %s", field, it)
		}
		out = append(out, k)
		return nil
	})
	return out, err
}

// numOf decodes a numeric attribute's range {gt, ge, lt, le, eq}: at least one bound, each a whole number, and a
// range some number is in.
func numOf(s scope, raw json.RawMessage, field string) (NumPred, error) {
	var b struct {
		Gt *uint32 `json:"gt"`
		Ge *uint32 `json:"ge"`
		Lt *uint32 `json:"lt"`
		Le *uint32 `json:"le"`
		Eq *uint32 `json:"eq"`
	}
	p := NumPred{Lo: 0, Hi: math.MaxUint32}
	if err := strict(raw, &b); err != nil {
		return p, s.errf("%s: a range {gt, ge, lt, le, eq} of whole numbers expected: %v", field, err)
	}
	if b.Gt == nil && b.Ge == nil && b.Lt == nil && b.Le == nil && b.Eq == nil {
		return p, s.errf("%s: a range states gt, ge, lt, le or eq", field)
	}
	empty := false
	if b.Gt != nil {
		empty = empty || *b.Gt == math.MaxUint32
		p.Lo = max(p.Lo, *b.Gt+1)
	}
	if b.Ge != nil {
		p.Lo = max(p.Lo, *b.Ge)
	}
	if b.Lt != nil {
		empty = empty || *b.Lt == 0
		p.Hi = min(p.Hi, *b.Lt-1)
	}
	if b.Le != nil {
		p.Hi = min(p.Hi, *b.Le)
	}
	if b.Eq != nil {
		p.Lo, p.Hi = max(p.Lo, *b.Eq), min(p.Hi, *b.Eq)
	}
	if empty || p.Lo > p.Hi {
		return p, s.errf("%s: the range holds for no number; leave the field out", field)
	}
	return p, nil
}
