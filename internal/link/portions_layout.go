package link

import (
	"bytes"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// layoutPostings are the unit's layout rows (model.LayoutPostings) from its fragment's type layouts: one row per
// (type, member), a type that holds nothing one row with the zero member, sorted by type then member.
func layoutPostings(u *model.UnitFragment) *model.LayoutPostings {
	out := &model.LayoutPostings{}
	if u == nil {
		return out
	}
	type row struct {
		typ, member model.KeyHash
		why         model.Reason
	}
	var rows []row
	l := &u.Layouts
	for i, t := range l.Type {
		sp := l.Inside[i]
		if sp.N == 0 {
			rows = append(rows, row{typ: t, why: l.Reason[i]})
		}
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			rows = append(rows, row{typ: t, member: l.Member[k], why: l.Reason[i]})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if c := bytes.Compare(rows[i].typ[:], rows[j].typ[:]); c != 0 {
			return c < 0
		}
		return bytes.Compare(rows[i].member[:], rows[j].member[:]) < 0
	})
	for i, r := range rows {
		if i > 0 && rows[i-1].typ == r.typ && rows[i-1].member == r.member {
			continue // two local types of one spelling in two functions share no key; equal rows are one
		}
		out.Type, out.Member, out.Reason = append(out.Type, r.typ), append(out.Member, r.member), append(out.Reason, r.why)
	}
	return out
}
