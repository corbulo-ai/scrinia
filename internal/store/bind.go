package store

import (
	"reflect"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// remap maps a stored enum number (or a stored bit set) to the reader's by name: to[stored value] is the reader's
// value (to[stored bit position] the reader's bit), 0 for a name the reader does not know.
type remap struct {
	bits bool
	to   []uint64
	// kind: the enum is one the reader must interpret to hold the graph (structuralEnums); a stored value whose name
	// the reader does not know is then no zero value but a refusal naming enum and names[value].
	kind  bool
	enum  string
	names []string
}

// structuralEnums are the enums whose stored values the load interprets to hold the graph at all: an op's kind and
// the forms its rules switch on, an edge's and a call-layer node's kind, what a derived or aggregate row is keyed
// by. A stored name of one of them that the reader does not know is refused (UnknownKindError), never read as zero.
var structuralEnums = map[string]bool{"OpKind": true, "LinkUnitKind": true, "EdgeKind": true, "DeriveStatus": true,
	"PassKind": true, "CallCensusKind": true, "LabelKind": true, "ObjectForm": true, "CollectionForm": true,
	"ConvertKind": true, "SignatureBasis": true}

// unknown is the refusal of stored value x of a structural enum when the reader knows no value of its name.
func (r *remap) unknown(x uint64) error {
	if r.kind && x != 0 && x < uint64(len(r.to)) && r.to[x] == 0 {
		return &UnknownKindError{Enum: r.enum, Name: r.names[x]}
	}
	return nil
}

func (r *remap) apply(x uint64) uint64 {
	if !r.bits {
		if x < uint64(len(r.to)) {
			return r.to[x]
		}
		return 0
	}
	var out uint64
	for i := 0; i < len(r.to) && x>>i != 0; i++ {
		if x>>i&1 != 0 {
			out |= r.to[i]
		}
	}
	return out
}

// remapOf is the map from stored enum name's numbers to the reader's enum own; nil when every stored number is the
// reader's number of the same name (nothing to map). ok is false when the stored names are not known.
func (n *Names) remapOf(stored string, own []string, bits bool) (r *remap, ok bool) {
	e, has := n.enums[stored]
	if !has || e.bits != bits {
		return nil, false
	}
	same := true
	r = &remap{bits: bits, to: make([]uint64, len(e.names)), kind: !bits && structuralEnums[stored], enum: stored, names: e.names}
	for i, name := range e.names {
		if name == "" {
			continue
		}
		j := slices.Index(own, name)
		if j < 0 {
			same = false // a name the reader does not know: its number maps to the zero value
			continue
		}
		if r.to[i] = uint64(j); bits {
			r.to[i] = 1 << j
		}
		same = same && j == i
	}
	if same {
		return nil, true
	}
	return r, true
}

// move copies one stored field of an element into the reader's element: size stored bytes into the reader's wide
// bytes (wide > size: a narrower stored enum or bit set, zero-extended).
type move struct {
	from, to, size, wide uint64
	remap                *remap
}

// boundLeaf is one stored leaf bound to the reader's leaf of the same name.
type boundLeaf struct {
	col   bool
	size  uint64 // stored bytes of one element or of the scalar
	to    int    // the reader's leaf (index in its plan); -1 when the reader knows no leaf of that name
	same  bool   // the stored bytes are the reader's: a column is viewed in place
	moves []move // otherwise: the fields both know, by name
}

// binding is a stored table set bound to the reader's table-set type by name.
type binding struct {
	p       *plan
	stored  []boundLeaf // in stored order
	cols    int         // stored columns
	scalars uint64      // stored scalar bytes
	lacks   []string    // the reader's leaves ("Set.Field") and element fields ("Set.Field/Path") the generation does not store
	absent  []absentCol // the reader's columns the generation does not store
	// noneScalars are the reader's scalars the generation does not store whose none is not zero (noneOf)
	noneScalars []int
	subs        []subCol // the reader's Sub columns whose numbers are mapped per row
}

// absentCol is a reader's column the generation does not store, with the reader's columns beside it in its struct.
type absentCol struct {
	leaf     int
	siblings []int
}

var ownEnums = func() map[string]storedEnum {
	out := map[string]storedEnum{}
	for _, e := range model.Enums() {
		out[e.Name] = storedEnum{bits: e.Bits, names: e.Names}
	}
	return out
}()

// bind returns type t's binding to the stored set of its name; nil when the stored layout of the set is the
// reader's own (the section is read as written).
func (n *Names) bind(t reflect.Type) (*binding, error) {
	if b, ok := n.binds.Load(t); ok {
		return b.(*binding), nil
	}
	p, err := planOf(t)
	if err != nil {
		return nil, err
	}
	stored, ok := n.sets[t.String()]
	if !ok {
		// A language's own section set (its header record, its surfaces) is in no store layout and its names are not
		// the store's (the store keeps the names of storedSets): its layout is the language's, in the key of every
		// unit that writes or reads it (the language version) and in the blob's LangVersion stamp, so a blob of
		// another store layout holds it as this code writes it. A set of the store's own layout the names omit is
		// corrupt.
		if storedSet[t] {
			return nil, corrupt("the generation's names hold no table set %v", t)
		}
		n.binds.Store(t, (*binding)(nil))
		return nil, nil
	}
	own := leavesOf(p)
	bd := &binding{p: p}
	identity := len(stored) == len(own)
	found := make([]bool, len(own))
	for i, s := range stored {
		bl := boundLeaf{col: s.col, size: s.size, to: slices.IndexFunc(own, func(o storedLeaf) bool { return o.name == s.name && o.col == s.col })}
		if s.col {
			bd.cols++
		} else {
			bd.scalars += s.size
		}
		if bl.to >= 0 {
			found[bl.to] = true
			bl.same, bl.moves = n.bindFields(&s, &own[bl.to], &bd.lacks)
		}
		identity = identity && bl.to == i && bl.same
		bd.stored = append(bd.stored, bl)
	}
	for i, o := range own {
		if found[i] {
			continue
		}
		bd.lacks = append(bd.lacks, o.name)
		if o.col {
			bd.absent = append(bd.absent, absentCol{leaf: i, siblings: siblings(p, i, found)})
		} else if p.leaves[i].none != nil {
			bd.noneScalars = append(bd.noneScalars, i)
		}
	}
	bd.subs = n.bindSubs(p, found)
	if identity && len(bd.subs) == 0 {
		bd = nil
	}
	n.binds.Store(t, bd)
	return bd, nil
}

// siblings are the stored columns of plan p that are fields of the struct column i is a field of.
func siblings(p *plan, i int, found []bool) []int {
	var out []int
	parent := p.leaves[i].index[:len(p.leaves[i].index)-1]
	for j, l := range p.leaves {
		if l.col && found[j] && slices.Equal(l.index[:len(l.index)-1], parent) {
			out = append(out, j)
		}
	}
	return out
}

// bindFields binds stored leaf s to the reader's leaf o field by field: same when the stored bytes are the reader's
// (every field at its place, every enum number the reader's), the moves otherwise. A reader's field the stored
// element lacks, or holds in another width or as another enum, is added to lacks.
func (n *Names) bindFields(s, o *storedLeaf, lacks *[]string) (same bool, moves []move) {
	same = s.size == o.size && len(s.fields) == len(o.fields)
	for i, of := range o.fields {
		j := slices.IndexFunc(s.fields, func(f storedField) bool { return f.path == of.path })
		// an enum or bit set stored narrower than the reader holds it is widened (its numbers are unsigned and
		// mapped by name below); any other width change is a field the reader lacks
		widened := j >= 0 && of.enum != "" && s.fields[j].size < of.size
		if j < 0 || s.fields[j].size != of.size && !widened || of.enum != "" && s.fields[j].enum != of.enum {
			*lacks = append(*lacks, fieldName(o.name, of.path))
			same = false
			continue
		}
		sf := s.fields[j]
		m := move{from: sf.off, to: of.off, size: sf.size, wide: of.size}
		if of.enum != "" {
			r, ok := n.remapOf(sf.enum, ownEnums[of.enum].names, ownEnums[of.enum].bits)
			if !ok {
				*lacks = append(*lacks, fieldName(o.name, of.path))
				same = false
				continue
			}
			m.remap = r
		}
		same = same && j == i && sf.off == of.off && m.remap == nil && !widened
		moves = append(moves, m)
	}
	return same, moves
}

// unread lists what the stored table set of type t holds that this reader's t does not read: a stored leaf of no
// reader leaf of its name, and in a leaf both know a stored field the reader's element lacks or holds in another
// width (an enum stored narrower is widened, and read). Empty when a reader of the set by these names reads every
// stored column, scalar and field: what a collection needs before it trusts the addresses it reads from a manifest
// another version wrote.
func (n *Names) unread(t reflect.Type) ([]string, error) {
	p, err := planOf(t)
	if err != nil {
		return nil, err
	}
	stored, ok := n.sets[t.String()]
	if !ok {
		return nil, corrupt("the generation's names hold no table set %v", t)
	}
	own := leavesOf(p)
	var out []string
	for _, s := range stored {
		j := slices.IndexFunc(own, func(o storedLeaf) bool { return o.name == s.name && o.col == s.col })
		if j < 0 {
			out = append(out, s.name)
			continue
		}
		for _, sf := range s.fields {
			k := slices.IndexFunc(own[j].fields, func(f storedField) bool { return f.path == sf.path })
			if k < 0 {
				out = append(out, fieldName(s.name, sf.path))
				continue
			}
			if of := own[j].fields[k]; sf.size != of.size && (of.enum == "" || sf.size > of.size) {
				out = append(out, fieldName(s.name, sf.path))
			}
		}
	}
	return out, nil
}

func fieldName(leaf, path string) string {
	if path == "" {
		return leaf
	}
	return leaf + "/" + path
}
