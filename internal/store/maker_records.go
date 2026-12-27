package store

import (
	"bytes"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// MakerPortion is one part's router makers: per wiring item that hands the router it makes to a function it invokes
// (a group: chi Route, Group) and whose function is one known callable, the item, keyed by that callable. The
// router a registration inside the callable is on is the callable's parameter Param; this row names the item that
// made it — the router's parent, whose path is its prefix. Sorted by key, then file, row and item.
type MakerPortion struct {
	Key   []model.KeyHash // the declaration key of the callable receiving the router
	Param []uint32        // which of its parameters the router is
	File  []uint32        // the making function's file: its ordinal in the unit
	Row   []uint32        // the making body's row in the file
	Op    []model.OpIx    // the making call
	Item  []uint32        // the making item's row in the body's AcrossWiring
}

// MakerTable is every router maker of the generation (in the manifest): the parts' portions merged by key, each row
// with its unit and part. The rows of a callable are a run found by a search on Key.
type MakerTable struct {
	Key   []model.KeyHash
	Param []uint32
	Unit  []uint32
	Part  []uint32 // row of PartTable
	File  []uint32
	Row   []uint32
	Op    []model.OpIx
	Item  []uint32
}

// Len is the portion's rows, or an error when its columns differ.
func (p *MakerPortion) Len() (int, error) {
	n := len(p.Key)
	if len(p.Param) != n || len(p.File) != n || len(p.Row) != n || len(p.Op) != n || len(p.Item) != n {
		return 0, corrupt("maker portion columns differ")
	}
	return n, nil
}

// makerTable merges the parts' maker portions by key, then unit, part and the portion's own order (a bounded merge): makers[unit][part] is a part's portion, nil when it has none.
func makerTable(partBase []uint32, makers [][]*MakerPortion, t *MakerTable) error {
	type run struct {
		p          *MakerPortion
		unit, part int
	}
	var runs []run
	var lens []int
	for ui := range makers {
		for k, p := range makers[ui] {
			if p == nil {
				continue
			}
			n, err := p.Len()
			if err != nil {
				return err
			}
			runs, lens = append(runs, run{p: p, unit: ui, part: k}), append(lens, n)
		}
	}
	var ferr error
	merge(lens, func(a, b cursor) bool {
		if c := bytes.Compare(runs[a.run].p.Key[a.row][:], runs[b.run].p.Key[b.row][:]); c != 0 {
			return c < 0
		}
		if a.run != b.run {
			return a.run < b.run
		}
		return a.row < b.row
	}, func(c cursor) {
		r := runs[c.run]
		p, i := r.p, c.row
		unit, err := u32(r.unit, "units")
		if err != nil && ferr == nil {
			ferr = err
		}
		part, err := u32(r.part, "parts")
		if err != nil && ferr == nil {
			ferr = err
		}
		t.Key, t.Param, t.Unit, t.Part = append(t.Key, p.Key[i]), append(t.Param, p.Param[i]), append(t.Unit, unit), append(t.Part, partBase[r.unit]+part)
		t.File, t.Row, t.Op, t.Item = append(t.File, p.File[i]), append(t.Row, p.Row[i]), append(t.Op, p.Op[i]), append(t.Item, p.Item[i])
	})
	return ferr
}
