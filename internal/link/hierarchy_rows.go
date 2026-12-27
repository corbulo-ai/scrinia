package link

import (
	"bytes"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// hierRow is one hierarchy posting of the unit (model.HierarchyPostings); its Unit is the unit itself.
type hierRow struct {
	key    model.KeyHash
	kind   model.HierarchyKind
	sub    model.KeyHash
	owner  model.KeyHash
	noBody uint8
	hides  uint8
	reason model.Reason
	order  uint32
	tkey   model.KeyHash // HierarchyContract of a class: its type key
}

// hierarchyPostings is the unit's hierarchy-posting portion: its rows sorted by key, kind, then sub-declaration.
func (l *linker) hierarchyPostings() *model.HierarchyPostings {
	rows := append([]hierRow(nil), l.hier...)
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if c := bytes.Compare(a.key[:], b.key[:]); c != 0 {
			return c < 0
		}
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		return bytes.Compare(a.sub[:], b.sub[:]) < 0
	})
	p := &model.HierarchyPostings{}
	in := model.NewInterner(&p.Strings)
	ut := newUnitTable(&p.Units, in)
	self := ut.row(l.lk.unitID(l.self))
	for i, r := range rows {
		if i > 0 && r == rows[i-1] {
			continue
		}
		p.Key, p.Kind, p.Unit, p.Sub = append(p.Key, r.key), append(p.Kind, r.kind), append(p.Unit, self), append(p.Sub, r.sub)
		p.Owner, p.NoBody, p.Reason = append(p.Owner, r.owner), append(p.NoBody, r.noBody), append(p.Reason, r.reason)
		p.Hides, p.Order, p.TypeKey = append(p.Hides, r.hides), append(p.Order, r.order), append(p.TypeKey, r.tkey)
	}
	return p
}
