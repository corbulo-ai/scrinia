package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The keys a group (group.go) and an in predicate (in.go) read at the held graph's nodes: one implementation.

// keyAttrOf is the held attribute key by reads (attr:<a>, or name:<of>'s attribute), nil for a key of held nodes
// (file, unit, owner, callee), or why by names no key.
func keyAttrOf(by string) (*heldAttr, error) {
	switch by {
	case query.GroupFile, query.GroupUnit, query.GroupOwner, query.GroupCallee, query.GroupCallFiles:
		return nil, nil
	}
	attr, ok := strings.CutPrefix(by, query.GroupAttrPrefix)
	if !ok {
		of, isName := strings.CutPrefix(by, query.GroupNamePrefix)
		src := nameSources[of]
		if !isName || src == nil {
			return nil, fmt.Errorf("%q is no key: file, unit, owner, callee, call-files, kind, attr:<held attribute> or name:<of>", by)
		}
		attr = src.attr
	}
	h := heldAttrs[attr]
	switch {
	case h == nil:
		return nil, fmt.Errorf("%q is no held attribute", attr)
	case h.Prefix:
		return nil, fmt.Errorf("%s is matched by prefix and repeats a key shown elsewhere: key by file", attr)
	case h.RunCarriers != 0:
		return nil, fmt.Errorf("%s is decoded from the stored rows only when a predicate tests it, not held as a key", attr)
	}
	return h, nil
}

// keyAtOf is key by read from the held graph at its nodes: a held node's file, unit, owner or callee, or a held
// attribute's values as shown. named: each key carries its text (a held node's Section name); else only its id,
// which is all an in predicate compares.
func (gr *Graph) keyAtOf(ctx context.Context, by string, named bool) (keyAt, error) {
	h, err := keyAttrOf(by)
	if err != nil {
		return nil, err
	}
	if h == nil && by == query.GroupCallFiles {
		return gr.callFilesKey(ctx, named), nil
	}
	if h == nil {
		step := map[string]func(n uint32, visit func(uint32)){query.GroupFile: gr.fileKey, query.GroupUnit: gr.unitKey,
			query.GroupOwner: gr.ownerKey, query.GroupCallee: gr.calleeKey}[by]
		var open func(n uint32) *undecided
		if by == query.GroupCallee {
			open = gr.calleeOpen // the callees stored are keys of n; others may be
		}
		return func(n uint32) ([]groupKey, *undecided, error) {
			var out []groupKey
			var err error
			step(n, func(k uint32) {
				id := gr.NodeID(k)
				if err != nil || slices.ContainsFunc(out, func(x groupKey) bool { return x.id == id }) {
					return
				}
				key := groupKey{id: id, node: k, hasNode: true}
				if named {
					nd, perr := gr.placed(ctx, k)
					if perr != nil {
						err = perr
						return
					}
					key.text = nd.Name
				}
				out = append(out, key)
			})
			if open != nil {
				return out, open(n), err
			}
			return out, nil, err
		}, nil
	}
	if h.Carriers&kinds(KindGroup) != 0 {
		return nil, fmt.Errorf("%s is an attribute of a group answer's groups, no held node's", h.Name)
	}
	var table heldNameTable
	for _, t := range heldNameTables() {
		if t.attr == h {
			table = t
		}
	}
	return func(n uint32) ([]groupKey, *undecided, error) {
		if h.Carriers&kinds(gr.Kinds[n]) == 0 {
			return nil, nil, nil
		}
		if h.Unknown != nil {
			if why := h.Unknown(gr, n); why != model.ReasonInvalid {
				return nil, &undecided{kind: "absent", reason: why, detail: h.Name + " is not known"}, nil
			}
		}
		var out []groupKey
		err := gr.shownValues(table, n, func(v string) {
			if !slices.ContainsFunc(out, func(x groupKey) bool { return x.text == v }) {
				out = append(out, attrKey(v, h.Num != nil))
			}
		})
		var open *undecided
		if h.Open != nil {
			open = h.Open(gr, n, nil) // the values shown are keys of n; others may be
		}
		if open != nil && h.OpenHides {
			return nil, open, err // an open set gives no key
		}
		return out, open, err
	}, nil
}

// callFilesKey is the call-files key (query.GroupCallFiles) at call value n: one key per file of a repository
// callable its call rows reach (a callable itself, or each candidate of a dispatch node a row names: this.peek()
// in TypeScript names Box.peek's dispatch node, which has no file of its own), paired with n's own file
// ("from → to"), keyed by the first and reaching the second; undecided where n's callees are open (the callees
// stored give keys; others may be). A pair a dispatch candidate makes is a key of its own (its id ends in
// query.CallFilesDispatch): the call may run that file's code, it does not name it, so a pair of files can be two groups,
// the calls naming the callee and the calls that may dispatch to it (every implementer of io.Writer in the
// generation is a candidate of sha256's Write). A candidate in test code is no key of production code's call.
func (gr *Graph) callFilesKey(ctx context.Context, named bool) keyAt {
	return func(n uint32) ([]groupKey, *undecided, error) {
		if gr.Kinds[n] != KindValue {
			return nil, nil, nil
		}
		var from uint32
		var hasFrom bool
		gr.fileKey(n, func(f uint32) { from, hasFrom = f, true })
		if !hasFrom {
			return nil, nil, nil
		}
		var out []groupKey
		var err error
		callerTest := gr.testCode(n)
		gr.callTargetsVia(n, func(c uint32, dispatch bool) {
			if dispatch && !callerTest && gr.testCode(c) {
				return // a test type is a candidate of production code's call only inside a test binary
			}
			gr.fileKey(c, func(to uint32) {
				id := gr.NodeID(from) + ">" + gr.NodeID(to)
				if dispatch {
					id += query.CallFilesDispatch
				}
				if err != nil || slices.ContainsFunc(out, func(x groupKey) bool { return x.id == id }) {
					return
				}
				k := groupKey{id: id, node: from, hasNode: true, to: []uint32{to}}
				if named {
					fn, ferr := gr.placed(ctx, from)
					tn, terr := gr.placed(ctx, to)
					if err = cmp.Or(ferr, terr); err != nil {
						return
					}
					k.text = fn.Name + " → " + tn.Name
					if dispatch {
						k.text += query.CallFilesDispatch
					}
				}
				out = append(out, k)
			})
		})
		return out, gr.calleeOpen(n), err
	}
}

// EdgeEq is an edge shape's join condition (HasEdge.Eq): the node the shape is tested at holds a value of key From
// that the node its edge reaches holds of key To (SQL's JOIN … ON a.x = b.y over the edge's two ends). Two keys are
// equal as an in predicate's are (a held node's id, an attribute's value), so two attributes compare by the
// strings they hold: a member write whose value is a literal of its own member's name is
// {"family": "operand", "adj": "in", "edge": {"slot": [2]}, "to": {"ops": ["Literal"]}, "eq": {"from": "attr:field",
// "to": "attr:lit"}}. Only a key every node decides is compared (eqKeyValid): an unknown value would read as unequal.
type EdgeEq struct {
	From, To string
}

// eqKeyValid reports why key k is no key an edge shape compares (nil: it is one): file, unit, owner, or a held key
// attribute whose values every carrier states (no unknown value, no open set). A callee (an open dispatch), a
// numeric or enum attribute, a name or a key matched by prefix is refused.
func eqKeyValid(k string) error {
	switch k {
	case query.GroupFile, query.GroupUnit, query.GroupOwner:
		return nil
	case "":
		return fmt.Errorf("no key: file, unit, owner or attr:<a held key attribute>")
	}
	if !strings.HasPrefix(k, query.GroupAttrPrefix) {
		return fmt.Errorf("%q is no key an edge compares: file, unit, owner or attr:<a held key attribute>", k)
	}
	h, err := keyAttrOf(k)
	switch {
	case err != nil:
		return err
	case h.Carriers&kinds(KindGroup) != 0:
		return fmt.Errorf("%s is an attribute of a group answer's groups, no held node's", h.Name)
	case h.Keys == nil:
		return fmt.Errorf("%s is no key attribute (its values are numbers or names of a set)", h.Name)
	case h.Unknown != nil || h.Open != nil:
		return fmt.Errorf("%s may be unknown or an open set at a node, where an equality is not decided", h.Name)
	}
	return nil
}

// eqKeyAt is key k's reading (eqKeyValid holds for k), made once per graph.
func (gr *Graph) eqKeyAt(k string) keyAt {
	if at, ok := gr.eqKeys.Load(k); ok {
		return at.(keyAt)
	}
	at, err := gr.keyAtOf(context.Background(), k, false) // unnamed: no key is placed, so no context is read
	if err != nil {
		panic("memgraph: eq key " + k + " passed eqKeyValid and reads no key: " + err.Error())
	}
	got, _ := gr.eqKeys.LoadOrStore(k, at)
	return got.(keyAt)
}

// eqHolds reports whether an edge of shape h from node n to node to satisfies its Eq (none: it does).
func (gr *Graph) eqHolds(h *HasEdge, n, to uint32) bool {
	if h.Eq == nil {
		return true
	}
	from := gr.eqKeyValues(h.Eq.From, n)
	if len(from) == 0 {
		return false
	}
	for _, k := range gr.eqKeyValues(h.Eq.To, to) {
		if slices.ContainsFunc(from, func(x groupKey) bool { return x.id == k.id }) {
			return true
		}
	}
	return false
}

// eqKeyValues are key k's values at node n: eqKeyValid admits only keys that are decided at every node and read no
// failing row, so an undecided value or an error is a broken invariant.
func (gr *Graph) eqKeyValues(k string, n uint32) []groupKey {
	ks, und, err := gr.eqKeyAt(k)(n)
	if err != nil || und != nil {
		panic(fmt.Sprintf("memgraph: eq key %s at node %d is not decided (%v, %v): eqKeyValid admitted it", k, n, und, err))
	}
	return ks
}
