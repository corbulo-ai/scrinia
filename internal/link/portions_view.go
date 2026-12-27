package link

import (
	"bytes"
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// portionView is a mapped blob of portions or of one range part: whichever of its sections it holds.
type portionView struct {
	m        *store.Mapped
	consts   *model.ConstPostings
	methods  *model.MethodPostings
	values   *model.ValuePostings
	reqs     *model.NodeRequests
	keys     *model.IndexKeys
	layouts  *model.LayoutPostings
	hier     *model.HierarchyPostings
	taken    *model.ValuesTaken
	digests  *model.PortionDigests
	nodes    *model.NodePortion
	index    *model.GenIndex
	tables   *model.LinkOutputTables
	incoming *store.IncomingList
}

// openPortions maps blob a and views its sections.
func openPortions(ctx context.Context, rd store.Reader, a store.Addr) (*portionView, error) {
	m, err := rd.Source.Open(ctx, rd.Project, a)
	if err != nil {
		return nil, fmt.Errorf("opening portion blob %s: %w", a, err)
	}
	v := &portionView{m: m}
	for i, e := range m.Entries() {
		var err error
		switch e.Kind {
		case store.SecMethodPostings:
			v.methods = &model.MethodPostings{}
			err = m.View(i, e.Kind, v.methods)
		case store.SecValuePostings:
			v.values = &model.ValuePostings{}
			err = m.View(i, e.Kind, v.values)
		case store.SecConstPostings:
			v.consts = &model.ConstPostings{}
			err = m.View(i, e.Kind, v.consts)
		case store.SecNodeRequests:
			v.reqs = &model.NodeRequests{}
			err = m.View(i, e.Kind, v.reqs)
		case store.SecIndexKeys:
			v.keys = &model.IndexKeys{}
			err = m.View(i, e.Kind, v.keys)
		case store.SecLayoutPostings:
			v.layouts = &model.LayoutPostings{}
			err = m.View(i, e.Kind, v.layouts)
		case store.SecHierarchyPostings:
			v.hier = &model.HierarchyPostings{}
			err = m.View(i, e.Kind, v.hier)
		case store.SecValuesTaken:
			v.taken = &model.ValuesTaken{}
			err = m.View(i, e.Kind, v.taken)
		case store.SecPortionDigests:
			v.digests = &model.PortionDigests{}
			err = m.View(i, e.Kind, v.digests)
		case store.SecNodePortion:
			v.nodes = &model.NodePortion{}
			err = m.View(i, e.Kind, v.nodes)
		case store.SecGenIndex:
			v.index = &model.GenIndex{}
			err = m.View(i, e.Kind, v.index)
		case store.SecLinkTables:
			v.tables = &model.LinkOutputTables{}
			err = m.View(i, e.Kind, v.tables)
		case store.SecIncoming:
			v.incoming = &store.IncomingList{}
			err = m.View(i, e.Kind, v.incoming)
		default:
			err = fmt.Errorf("%w: portion blob %s holds section %d", store.ErrCorrupt, a, e.Kind)
		}
		if err != nil {
			return nil, fmt.Errorf("viewing portion blob %s: %w", a, err)
		}
	}
	return v, nil
}

func (v *portionView) close() error { return v.m.Close() }

// takenRow is a repository callable whose value a unit takes.
type takenRow struct {
	id  unitID
	key model.KeyHash
}

// valuesTaken is the unit's values-taken portion: the repository callables whose value it takes, by target unit.
func valuesTaken(rows []takenRow) *model.ValuesTaken {
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if idLess(a.id, b.id) || idLess(b.id, a.id) {
			return idLess(a.id, b.id)
		}
		return bytes.Compare(a.key[:], b.key[:]) < 0
	})
	vt := &model.ValuesTaken{}
	in := model.NewInterner(&vt.Strings)
	ut := newUnitTable(&vt.Units, in)
	for i, r := range rows {
		if i > 0 && r == rows[i-1] {
			continue
		}
		vt.Target, vt.Key = append(vt.Target, ut.row(r.id)), append(vt.Key, r.key)
	}
	return vt
}
