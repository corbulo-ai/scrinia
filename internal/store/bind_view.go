package store

import (
	"context"
	"fmt"
	"reflect"
)

// view makes rv (a table set of the binding's type) a view of section b, written by the layout the binding was made
// from: every stored leaf goes to the reader's leaf of its name. A column stored as the reader holds it shares b's
// memory; a column whose elements are laid out otherwise, or hold enum numbers that are not the reader's, is copied
// field by field. A stored leaf the reader does not know is skipped. A reader's leaf the section does not store is
// absent: a scalar is its none, and a column is as many none rows as the stored columns beside it in its struct have
// (when they all have one count: the struct is a table, and the column is a value the table's rows lack), else no
// rows. A none is zero but for a field of a model index type, which reads its own none (model.IndexNones): row 0 is
// a real reference. Generation.Stores tells an absent leaf from a stored one.
func (bd *binding) view(b []byte, rv reflect.Value) error {
	p := bd.p
	if !aligned(b) {
		return corrupt("%s section is not 8-aligned in memory", p.typ)
	}
	rows, head, err := storedRows(p, bd.cols, b)
	if err != nil {
		return err
	}
	if uint64(len(b)) < head+bd.scalars {
		return corrupt("%s section of %d bytes is shorter than its header", p.typ, len(b))
	}
	for _, l := range p.leaves {
		f := rv.FieldByIndex(l.index)
		f.Set(reflect.Zero(f.Type()))
	}
	for _, i := range bd.noneScalars { // a scalar the generation does not store: its none, never row 0
		l := p.leaves[i]
		setScalar(rv.FieldByIndex(l.index), l.none)
	}
	off := head
	for _, s := range bd.stored {
		if s.col {
			continue
		}
		if s.to >= 0 {
			l := p.leaves[s.to]
			buf := make([]byte, l.typ.Size())
			copy(buf, l.none) // a field the stored scalar lacks reads its none
			if err := moveFields(buf, b[off:off+s.size], s.moves); err != nil {
				return err
			}
			setScalar(rv.FieldByIndex(l.index), buf)
		}
		off += s.size
	}
	have := make([]uint64, len(p.leaves))
	ci := 0
	for _, s := range bd.stored {
		if !s.col {
			continue
		}
		n := rows[ci]
		ci++
		if n == 0 {
			continue
		}
		off = pad8(off)
		size := n * s.size // both below 2^32: no overflow
		if off > uint64(len(b)) || n > (uint64(len(b))-off)/s.size {
			return corrupt("%s: stored column %d of %d rows runs past the section", p.typ, ci-1, n)
		}
		if s.to >= 0 {
			l := p.leaves[s.to]
			have[s.to] = n
			f := rv.FieldByIndex(l.index)
			if s.same {
				setColumn(f, b[off:off+size], int(n))
			} else {
				f.Set(reflect.MakeSlice(f.Type(), int(n), int(n)))
				fillNones(f, l.none) // a field the stored elements lack reads its none
				dst, es := columnBytes(f), uint64(l.typ.Size())
				for r := uint64(0); r < n; r++ {
					if err := moveFields(dst[r*es:(r+1)*es], b[off+r*s.size:off+(r+1)*s.size], s.moves); err != nil {
						return err
					}
				}
			}
		}
		off += size
	}
	if off != uint64(len(b)) {
		return corrupt("%s section is %d bytes, its columns end at %d", p.typ, len(b), off)
	}
	for _, a := range bd.absent {
		f := rv.FieldByIndex(p.leaves[a.leaf].index)
		if n, table := tableRows(have, a.siblings); table {
			f.Set(reflect.MakeSlice(f.Type(), n, n))
			fillNones(f, p.leaves[a.leaf].none) // an index column reads its none on every row, never row 0
		}
	}
	return bd.mapSubs(rv)
}

// tableRows is the one row count the columns have that have rows; false when there is none or more than one.
func tableRows(have []uint64, cols []int) (int, bool) {
	n := uint64(0)
	for _, c := range cols {
		switch {
		case have[c] == 0 || have[c] == n:
		case n == 0:
			n = have[c]
		default:
			return 0, false
		}
	}
	return int(n), n > 0
}

// moveFields copies the fields of stored element src into the reader's element dst, mapping enum numbers by name
// and zero-extending a field stored narrower than the reader's. A stored kind the reader does not know is refused
// (*UnknownKindError).
func moveFields(dst, src []byte, moves []move) error {
	for _, m := range moves {
		if m.remap == nil && m.wide == m.size { // the stored bytes as they are (an array field may be any length)
			copy(dst[m.to:m.to+m.size], src[m.from:m.from+m.size])
			continue
		}
		x := readUint(src[m.from:], uintptr(m.size))
		if m.remap != nil {
			if err := m.remap.unknown(x); err != nil {
				return err
			}
			x = m.remap.apply(x)
		}
		putUint(dst[m.to:m.to+m.wide], x)
	}
	return nil
}

// StoresIn reports whether part (a row of the manifest's part table) stores leaf of set: whether every blob of the
// part (its fragments, derived facts, directory and across facts, those it has) was written by a layout that stores
// it. leaf is a column or scalar by its dotted field path from the table set ("AcrossFacts.Access.Call"; a field of a
// column's element struct as "Set.Column/Field") of the table set set is a value of. A generation may mix layouts (a
// part reused from an earlier run keeps the layout that wrote it): where a part's layout lacks the leaf, its values
// read as their none there, so a consumer that reads part by part asks per part. A record read alone answers by its
// own blob (readRecordStored).
func (g *Generation) StoresIn(ctx context.Context, part uint32, set any, leaf string) (bool, error) {
	t, err := leafSet(set, leaf)
	if err != nil {
		return false, err
	}
	ps := &g.Manifest.Parts
	if int(part) >= len(ps.Addr) {
		return false, corrupt("no part %d of %d", part, len(ps.Addr))
	}
	blobs := []func() (*Mapped, error){
		func() (*Mapped, error) { return g.part(ctx, part) },
		func() (*Mapped, error) { return g.partBlob(ctx, part, ps.Derived, g.derived) },
		func() (*Mapped, error) { return g.partBlob(ctx, part, ps.Across, g.acrosses) },
		func() (*Mapped, error) {
			if int(part) >= len(ps.Directory) || ps.Directory[part] == (Addr{}) {
				return nil, nil
			}
			return g.mapView(ctx, ps.Directory[part])
		},
	}
	for _, open := range blobs {
		m, err := open()
		if err != nil {
			return false, err
		}
		if m == nil {
			continue
		}
		if has, err := storesBy(m.names, t, leaf); err != nil || !has {
			return false, err
		}
	}
	return true, nil
}

// partBlob maps part's blob of addrs (a column of the part table) once; nil when the part has none (its unit failed).
func (g *Generation) partBlob(ctx context.Context, part uint32, addrs []Addr, cache map[uint32]*Mapped) (*Mapped, error) {
	if int(part) >= len(addrs) || addrs[part] == (Addr{}) {
		return nil, nil
	}
	return g.mapPart(ctx, part, addrs, cache)
}

// leafSet is the table set type of set, once leaf is known to be one of its leaves.
func leafSet(set any, leaf string) (reflect.Type, error) {
	t := reflect.Indirect(reflect.ValueOf(set)).Type()
	p, err := planOf(t)
	if err != nil {
		return nil, err
	}
	for _, l := range p.leaves {
		if l.name == leaf || len(leaf) > len(l.name) && leaf[:len(l.name)+1] == l.name+"/" {
			return t, nil
		}
	}
	return nil, fmt.Errorf("store: %v has no leaf %s", t, leaf)
}

// storesBy reports whether names n (nil: this code's own) store leaf of table set t.
func storesBy(n *Names, t reflect.Type, leaf string) (bool, error) {
	if n == nil {
		return true, nil
	}
	bd, err := n.bind(t)
	if err != nil || bd == nil {
		return err == nil, err
	}
	for _, l := range bd.lacks {
		if l == leaf {
			return false, nil
		}
	}
	return true, nil
}
