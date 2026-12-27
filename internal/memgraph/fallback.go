package memgraph

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The fallback: an indirect call's link row names its fallback node (link's EdgeKFallback), the open
// marker of the repository callable values that could arrive when the callee value's flow cannot be followed, by a
// basis — the call's signature in Go, its argument count in a language of model.UnitArityCalls, and for a member
// call on a value of no established type the member's name besides — Open (OutsideCode). The node stores its rule
// and no value: the value-posting keys the rule reads (model.FallbackReads), each naming a value set the generation
// stores once (store.Generation.EachValuePostings). Three families carry it:
//   - FamFallbackOf: an indirect call → its fallback node (link's row re-shaped). No follow rule may step it (the
//     schema refuses it, famDecl.NoFollow): a trajectory never enters a fallback node from a call; a break's
//     candidate names the node, which a consumer asks from.
//   - FamFallbackReads: a fallback node → each value set its rule reads (KindValueSet: the callables posted under
//     one value-posting key).
//   - FamSetValue: a value set → each repository callable with a body posted under its key. A set is held once,
//     whatever number of fallback nodes read it: the held rows are (nodes × keys read) + (values posted), never
//     (nodes × values).
//
// What could arrive at a call is a question asked from its fallback node (queries/could-arrive.json): the values of
// the sets it reads, a value taken only where its forward trajectory escapes (D1.4b: a value every trajectory of
// which ends at known calls cannot arrive at an unknown site; the reach run's ReachRecord.Escapes, the held
// attribute escapes), a method of a set of methods posted by their name (the held attribute setOf) always: it is
// called through its object, not as a value taken, so no trajectory of a value of it narrows it.
const (
	FamFallbackOf graphaccess.Family = 76 + iota
	FamFallbackReads
)

// NodeValueSet is the Section kind of a value set: the callables posted under one value-posting key, which the
// fallback nodes reading the key select from.
const NodeValueSet query.NodeKind = "value-set"

// FamSetValue is a value set → each callable posted under its key (see above).
const FamSetValue graphaccess.Family = 79

// The values of the held attribute setOf: what a value set's values are.
const (
	setOfValuesTaken  uint32 = iota + 1 // callables whose value is taken
	setOfNamedMethods                   // methods posted by their declared name (model.FallbackReads.Methods)
)

func init() {
	Families = append(Families, FamFallbackOf, FamFallbackReads, FamSetValue)
	familyNames[FamFallbackOf] = "fallback-of"
	familyNames[FamFallbackReads] = "fallback-reads"
	familyNames[FamSetValue] = "set-value"
	registerAttrs(
		// setOf is what a value set's values are; not known (an absent break with the part's reason) where the set's
		// value-posting range part failed to merge, so no question reads such a set as empty
		&heldAttr{Name: "setOf", Carriers: kinds(KindValueSet),
			Vocab: func() map[string]uint32 {
				return map[string]uint32{"ValuesTaken": setOfValuesTaken, "NamedMethods": setOfNamedMethods}
			},
			Valid: func(v uint32) bool { return v == setOfValuesTaken || v == setOfNamedMethods },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				vs, ok := gr.valueSets[n]
				switch {
				case !ok || vs.absent != model.ReasonInvalid:
				case vs.methods:
					visit(setOfNamedMethods)
				default:
					visit(setOfValuesTaken)
				}
			},
			Unknown: func(gr *Graph, n uint32) model.Reason { return gr.valueSets[n].absent }},
	)
}

// fallbackKey is the declaration key of the fallback node of key k.
func fallbackKey(k model.KeyHash) DeclKey {
	return DeclKey{Unit: model.NoIndex, Ext: model.LinkUnitFallback, Key: k, Plane: KindFallback}
}

// valueSetKey is the declaration key of the value set of value-posting key k.
func valueSetKey(k model.KeyHash) DeclKey {
	return DeclKey{Unit: model.NoIndex, Ext: model.LinkUnitFallback, Key: k, Plane: KindValueSet}
}

// fallbackRows appends each fallback node's rows to the value sets its stored rule reads (Generation.Node), and each
// such set's rows to its values (the generation's value postings, read once). The nodes are visited in node order
// and a node's reads in stored order, then the sets' values in stored order: the rows' order is the held
// adjacency's order within the family, which must not change from load to load.
func (gr *Graph) fallbackRows(ctx context.Context, rows *[]row) error {
	var nodes []uint32
	keys := map[uint32]DeclKey{}
	for k, n := range gr.Decls {
		if k.Plane == KindFallback {
			nodes, keys[n] = append(nodes, n), k
		}
	}
	slices.Sort(nodes)
	sets := map[model.KeyHash]uint32{} // value-posting key → its set's node
	vt := &gr.g.Manifest.Values
	for _, n := range nodes {
		k := keys[n]
		nd, ok, err := gr.g.Node(ctx, store.NodeID{Kind: model.LinkUnitFallback, Key: k.Key})
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("memgraph: fallback node %x a link row names is not stored", k.Key[:4])
		}
		// nd.Cands is not held: a generation written at format 126 lists a fallback node's candidates in the node's
		// own rows and no value set. The held graph has no row for them; what could arrive is selected from the value
		// sets the node reads, and that generation states none, so the selection is empty there.
		gr.fallbacks[n] = fallbackInfo{basis: nd.Basis, arity: nd.Arity, name: nd.Name, compl: nd.Compl, reason: nd.Reason}
		for _, rd := range nd.Reads {
			s, held := sets[rd.Key]
			if !held {
				s = gr.intern(valueSetKey(rd.Key))
				sets[rd.Key] = s
				info := valueSetInfo{methods: rd.Methods}
				if i, found := vt.Part(rd.Key); found {
					if i >= len(vt.Absent) {
						return fmt.Errorf("%w: value-posting table columns differ", store.ErrCorrupt)
					}
					info.absent = vt.Absent[i]
				}
				gr.valueSets[s] = info
			} else if gr.valueSets[s].methods != rd.Methods {
				return fmt.Errorf("%w: value-posting key %x is read both as a set of methods by name and as a set of values taken", store.ErrCorrupt, rd.Key[:4])
			}
			*rows = append(*rows, row{from: n, to: s, fam: FamFallbackReads})
		}
	}
	if len(sets) == 0 {
		return nil
	}
	_, err := gr.g.EachValuePostings(ctx, func(_ int, p *model.ValuePostings) error {
		for lo := 0; lo < len(p.Sig); {
			hi := lo
			for hi < len(p.Sig) && p.Sig[hi] == p.Sig[lo] {
				hi++
			}
			if s, read := sets[p.Sig[lo]]; read {
				for _, v := range gr.g.SetValues(p, lo, hi) {
					if v.Unit == model.NoIndex {
						continue // a library function's value: a fallback selects from the repository's values
					}
					to, found := gr.repo[unitKey{v.Unit, v.Key}]
					if !found {
						// a declaration without a body (an interface's or abstract method read as a value): no call runs
						// it, the value's calls go through its dispatch node, whose candidates are values of their own
						continue
					}
					*rows = append(*rows, row{from: s, to: to, fam: FamSetValue})
				}
			}
			lo = hi
		}
		return nil
	})
	return err
}

// fallbackInfo is what a fallback node states: its basis and completeness.
type fallbackInfo struct {
	basis  model.FallbackBasis
	arity  uint32
	name   string // basis name-arity: the member's name
	compl  model.Completeness
	reason model.Reason
}

// valueSetInfo is what a held value set states beyond its values: whether they are methods posted by their declared
// name (model.FallbackReads.Methods), and why they are not known (the set's range part failed to merge; ReasonInvalid
// when they are).
type valueSetInfo struct {
	methods bool
	absent  model.Reason
}

// markerName is the readable name of fallback node or value set n.
func (gr *Graph) markerName(n uint32) string {
	if gr.Kinds[n] == KindValueSet {
		return gr.valueSetName(n)
	}
	return gr.fallbackName(n)
}

// fallbackName is fallback node n's readable name (store.FallbackName).
func (gr *Graph) fallbackName(n uint32) string {
	d, _ := gr.Decl(n)
	fb := gr.fallbacks[n]
	return store.FallbackName(fb.basis, fb.name, fb.arity, d.Key)
}

// valueSetName is value set n's readable name: what its values are, and its value-posting key's first bytes (the
// key is a digest: the fallback nodes reading the set state the rule that selects it).
func (gr *Graph) valueSetName(n uint32) string {
	d, _ := gr.Decl(n)
	what := "values taken"
	switch vs := gr.valueSets[n]; {
	case vs.absent != model.ReasonInvalid:
		what = "not stored: " + vs.absent.String()
	case vs.methods:
		what = "methods by name"
	}
	return fmt.Sprintf("value set %x (%s)", d.Key[:4], what)
}

// fallbackRule states fallback node n's selecting rule in words, for a break that names the node: which values
// could arrive at a call naming it. The values are not listed: the could-arrive question asked from the node lists
// them.
func (gr *Graph) fallbackRule(n uint32) string {
	fb := gr.fallbacks[n]
	const anyCount = "whatever number of parameters it declares"
	switch fb.basis {
	case model.FallbackSignature:
		return "an escaping function value of the call's signature could arrive"
	case model.FallbackArity:
		return "an escaping function value could arrive, " + anyCount
	case model.FallbackNameArity:
		return "an escaping function value, or a method named " + fb.name + ", could arrive, " + anyCount
	case model.FallbackInvalid:
	}
	return "the node states no rule"
}
