package store

import (
	"encoding/binary"
	"fmt"
	"reflect"
)

// Section layout: u32 column count · one bit per column, set when the column has rows (in
// column order, low bit first, padded to 4 bytes) · u32 row count per column that has rows · the scalars in field
// order · padding to 8 · each column that has rows, 8-aligned, its elements back to back. A column without rows
// costs its bit: most bodies leave most of a table set's columns empty.

func pad8(n uint64) uint64 { return (n + 7) &^ 7 }

// EncodeSection appends table set v (a struct, or a pointer to one) in its stored layout.
func EncodeSection(dst []byte, v any) ([]byte, error) {
	rv := reflect.Indirect(reflect.ValueOf(v))
	p, err := planOf(rv.Type())
	if err != nil {
		return nil, err
	}
	start := len(dst)
	cols := make([]reflect.Value, 0, p.cols)
	n, err := u32(p.cols, p.typ.String()+" columns")
	if err != nil {
		return nil, err
	}
	dst = binary.LittleEndian.AppendUint32(dst, n)
	bits := make([]byte, bitmapBytes(p.cols))
	var counts []byte
	ci := 0
	for _, l := range p.leaves {
		if !l.col {
			continue
		}
		c := rv.FieldByIndex(l.index)
		rows, err := u32(c.Len(), l.name)
		if err != nil {
			return nil, err
		}
		if rows > 0 {
			bits[ci/8] |= 1 << (ci % 8)
			counts = binary.LittleEndian.AppendUint32(counts, rows)
			cols = append(cols, c)
		}
		ci++
	}
	dst = append(append(dst, bits...), counts...)
	for _, l := range p.leaves {
		if !l.col {
			dst = appendScalar(dst, rv.FieldByIndex(l.index))
		}
	}
	for _, c := range cols {
		for uint64(len(dst)-start)%8 != 0 {
			dst = append(dst, 0)
		}
		dst = append(dst, columnBytes(c)...)
	}
	return dst, nil
}

// bitmapBytes is the size of the has-rows bitmap of cols columns: one bit each, padded to 4 bytes.
func bitmapBytes(cols int) int { return (cols + 31) / 32 * 4 }

// sectionRows reads the head of section b of plan p: the row count of every column (0 for a column without its
// bit) and where the scalars start. Nothing is read outside b.
func sectionRows(p *plan, b []byte) (rows []uint64, head uint64, err error) {
	return storedRows(p, p.cols, b)
}

// storedRows is sectionRows for a section stored with cols columns (the reader's own count, or the count of the
// layout the section was written by).
func storedRows(p *plan, cols int, b []byte) (rows []uint64, head uint64, err error) {
	bm := uint64(bitmapBytes(cols))
	if uint64(len(b)) < 4+bm {
		return nil, 0, corrupt("%s section of %d bytes is shorter than its header", p.typ, len(b))
	}
	if got := binary.LittleEndian.Uint32(b); uint64(got) != uint64(cols) {
		return nil, 0, corrupt("%s section has %d columns, the layout has %d", p.typ, got, cols)
	}
	rows = make([]uint64, cols)
	head = 4 + bm
	for i := range rows {
		if b[4+i/8]&(1<<(i%8)) == 0 {
			continue
		}
		if uint64(len(b)) < head+4 {
			return nil, 0, corrupt("%s section of %d bytes is shorter than its row counts", p.typ, len(b))
		}
		rows[i] = uint64(binary.LittleEndian.Uint32(b[head:]))
		if rows[i] == 0 {
			return nil, 0, corrupt("%s section marks column %d as having rows and counts none", p.typ, i)
		}
		head += 4
	}
	return rows, head, nil
}

func readUint(b []byte, size uintptr) uint64 {
	var x uint64
	for i := uintptr(0); i < size; i++ {
		x |= uint64(b[i]) << (8 * i)
	}
	return x
}

// ViewSection makes *out (a pointer to a table set) a view of section bytes b: every column shares b's memory,
// scalars are copied. b must be the exact section (its length is checked against the row counts) and 8-aligned.
// A malformed section is ErrCorrupt; nothing is read outside b.
func ViewSection(b []byte, out any) error {
	rv := reflect.ValueOf(out)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("store: ViewSection needs a non-nil pointer, got %T", out)
	}
	rv = rv.Elem()
	p, err := planOf(rv.Type())
	if err != nil {
		return err
	}
	if !aligned(b) {
		return corrupt("%s section is not 8-aligned in memory", p.typ)
	}
	rows, head, err := sectionRows(p, b)
	if err != nil {
		return err
	}
	if uint64(len(b)) < head+uint64(p.scalars) {
		return corrupt("%s section of %d bytes is shorter than its header", p.typ, len(b))
	}
	off := head
	for _, l := range p.leaves {
		if l.col {
			continue
		}
		size := uint64(l.typ.Size())
		setScalar(rv.FieldByIndex(l.index), b[off:off+size])
		off += size
	}
	ci := 0
	for _, l := range p.leaves {
		if !l.col {
			continue
		}
		n := rows[ci]
		ci++
		if n == 0 {
			setColumn(rv.FieldByIndex(l.index), nil, 0)
			continue
		}
		off = pad8(off)
		size := n * uint64(l.typ.Size()) // ≤ 2^32 × 2^16: no overflow
		if off > uint64(len(b)) || size > uint64(len(b))-off {
			return corrupt("%s: column %s of %d rows runs past the section", p.typ, l.name, n)
		}
		setColumn(rv.FieldByIndex(l.index), b[off:off+size], int(n))
		off += size
	}
	if off != uint64(len(b)) {
		return corrupt("%s section is %d bytes, its columns end at %d", p.typ, len(b), off)
	}
	return nil
}

func setScalar(v reflect.Value, b []byte) {
	switch v.Kind() {
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(readUint(b, v.Type().Size()))
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(signExtend(readUint(b, v.Type().Size()), v.Type().Size()))
	default:
		for i := 0; i < v.Len(); i++ {
			v.Index(i).SetUint(uint64(b[i]))
		}
	}
}

func signExtend(x uint64, size uintptr) int64 {
	shift := 64 - 8*size
	return int64(x<<shift) >> shift
}
