package store

import (
	"reflect"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// subCol is a Sub column of the reader: a byte per row whose enum is named by the kind in the column beside it (an
// op's schema's Sub enum, a declaration's DeclSubEnum), so its numbers are mapped by name per row.
type subCol struct {
	sub, kind int      // the reader's leaves
	byKind    []*remap // per reader kind value: the map of its Sub enum, nil when its numbers are the reader's
}

// subEnumOf is, per enum naming the kinds of a table with a Sub column, the Sub enum of each kind value (indexed by
// the kind).
var subEnumOf = map[string]func() []model.SubEnum{
	"OpKind": func() []model.SubEnum {
		out := make([]model.SubEnum, len(model.OpKindValues())+1)
		for _, k := range model.OpKindValues() {
			if s, ok := model.OpSchemaOf(k); ok {
				out[k] = s.Sub
			}
		}
		return out
	},
	"DeclKind": func() []model.SubEnum {
		out := make([]model.SubEnum, len(model.DeclKindValues())+1)
		for _, k := range model.DeclKindValues() {
			out[k] = model.DeclSubEnum(k)
		}
		return out
	},
}

// bindSubs finds the reader's Sub columns the generation stores whose enums' stored numbers are not all the
// reader's: a one-byte column named Sub beside a column named Kind or Op of an enum subEnumOf knows.
func (n *Names) bindSubs(p *plan, found []bool) []subCol {
	var out []subCol
	for i, l := range p.leaves {
		if !l.col || !found[i] || l.typ.Kind() != reflect.Uint8 || enumTypes[l.typ] != "" || p.typ.FieldByIndex(l.index).Name != "Sub" {
			continue
		}
		parent := l.index[:len(l.index)-1]
		for j, k := range p.leaves {
			name := p.typ.FieldByIndex(k.index).Name
			enumOf := subEnumOf[enumTypes[k.typ]]
			if !k.col || !found[j] || enumOf == nil || name != "Kind" && name != "Op" || !slices.Equal(k.index[:len(k.index)-1], parent) {
				continue
			}
			enums := enumOf()
			sc := subCol{sub: i, kind: j, byKind: make([]*remap, len(enums))}
			mapped := false
			for kv, e := range enums {
				if e == model.SubNone || e == model.SubInvalid {
					continue
				}
				if r, ok := n.remapOf(e.String(), ownEnums[e.String()].names, false); ok && r != nil {
					sc.byKind[kv], mapped = r, true
				}
			}
			if mapped {
				out = append(out, sc)
			}
		}
	}
	return out
}

// mapSubs maps the Sub columns of rv, viewed, by name: each row's number by the Sub enum of the row's kind (the
// reader's kind, already mapped). A mapped column is a copy. A stored form the reader does not know of an enum the
// load interprets is refused (*UnknownKindError).
func (bd *binding) mapSubs(rv reflect.Value) error {
	for _, sc := range bd.subs {
		sf, kf := rv.FieldByIndex(bd.p.leaves[sc.sub].index), rv.FieldByIndex(bd.p.leaves[sc.kind].index)
		n := sf.Len()
		if n == 0 || kf.Len() != n {
			continue
		}
		kinds, ks := columnBytes(kf), bd.p.leaves[sc.kind].typ.Size()
		out := reflect.MakeSlice(sf.Type(), n, n)
		dst := columnBytes(out)
		copy(dst, columnBytes(sf))
		for r := 0; r < n; r++ {
			k := readUint(kinds[uintptr(r)*ks:], ks)
			if k < uint64(len(sc.byKind)) && sc.byKind[k] != nil {
				if err := sc.byKind[k].unknown(uint64(dst[r])); err != nil {
					return err
				}
				putUint(dst[r:r+1], sc.byKind[k].apply(uint64(dst[r])))
			}
		}
		sf.Set(out)
	}
	return nil
}
