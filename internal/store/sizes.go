package store

import (
	"bytes"
	"compress/flate"
	"reflect"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// sectionTypes are the table sets a part's sections hold, by kind (for per-column sizes, and the sections a unit
// copies from a reused output: Blob.OwnSection).
var sectionTypes = map[SectionKind]reflect.Type{SecFile: reflect.TypeOf(model.FileFragment{}),
	SecBody: reflect.TypeOf(model.Body{}), SecUnit: reflect.TypeOf(model.UnitFragment{}),
	SecDerived: reflect.TypeOf(model.Derived{}), SecAcross: reflect.TypeOf(model.AcrossFacts{})}

// sizer accumulates stored sizes: per blob kind (raw and flate level 1, the durable-storage estimate) and per
// column of the model's sections.
type sizer struct {
	blobs map[Kind]*[4]uint64 // count, raw, flate, max
	cols  map[string]*[2]uint64
}

func newSizer() *sizer { return &sizer{blobs: map[Kind]*[4]uint64{}, cols: map[string]*[2]uint64{}} }

func (z *sizer) blob(b *Blob) error {
	var c bytes.Buffer
	w, err := flate.NewWriter(&c, flate.BestSpeed)
	if err != nil {
		return err
	}
	if _, err := w.Write(b.Bytes()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	r := z.blobs[b.Kind]
	if r == nil {
		r = &[4]uint64{}
		z.blobs[b.Kind] = r
	}
	n := uint64(b.Size())
	r[0], r[1], r[2], r[3] = r[0]+1, r[1]+n, r[2]+uint64(c.Len()), max(r[3], n)
	for i, e := range b.Entries() {
		t, ok := sectionTypes[e.Kind]
		if !ok {
			continue
		}
		s, err := b.Section(i)
		if err != nil {
			return err
		}
		if err := z.columns(t, s, b.names); err != nil {
			return err
		}
	}
	return nil
}

// columns adds a section's rows and bytes per column, from its row counts (no view needed), each column as the layout
// that wrote the section states it: names n (nil: this code's own). A part reused from an earlier run keeps the
// layout that wrote it, and its row counts are of that layout's columns.
func (z *sizer) columns(t reflect.Type, s []byte, n *Names) error {
	p, err := planOf(t)
	if err != nil {
		return err
	}
	if n == nil {
		rows, _, err := sectionRows(p, s)
		if err != nil {
			return err
		}
		ci := 0
		for _, l := range p.leaves {
			if l.col {
				z.addColumn(l.name, rows[ci], uint64(l.typ.Size()))
				ci++
			}
		}
		return nil
	}
	leaves, ok := n.sets[t.String()]
	if !ok {
		return corrupt("the blob's names hold no table set %v", t)
	}
	var cols []storedLeaf
	for _, l := range leaves {
		if l.col {
			cols = append(cols, l)
		}
	}
	rows, _, err := storedRows(p, len(cols), s)
	if err != nil {
		return err
	}
	for i, l := range cols {
		z.addColumn(l.name, rows[i], l.size)
	}
	return nil
}

// addColumn counts rows of column name, each of size bytes.
func (z *sizer) addColumn(name string, rows, size uint64) {
	r := z.cols[name]
	if r == nil {
		r = &[2]uint64{}
		z.cols[name] = r
	}
	r[0], r[1] = r[0]+rows, r[1]+rows*size
}

func (z *sizer) record() *SizeRecord {
	r := &SizeRecord{}
	in := model.NewInterner(&r.Strings)
	var kinds []Kind
	for k := range z.blobs {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i] < kinds[j] })
	for _, k := range kinds {
		v := z.blobs[k]
		b := &r.Blobs
		b.Kind, b.Count, b.Raw, b.Flate, b.Max = append(b.Kind, k), append(b.Count, v[0]), append(b.Raw, v[1]), append(b.Flate, v[2]), append(b.Max, v[3])
	}
	var names []string
	for n := range z.cols {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c := &r.Columns
		c.Name, c.Rows, c.Bytes = append(c.Name, in.Intern(n)), append(c.Rows, z.cols[n][0]), append(c.Bytes, z.cols[n][1])
	}
	return r
}

// add folds another record in.
func (z *sizer) add(r *SizeRecord) error {
	for i, k := range r.Blobs.Kind {
		if i >= len(r.Blobs.Count) || i >= len(r.Blobs.Raw) || i >= len(r.Blobs.Flate) || i >= len(r.Blobs.Max) {
			return corrupt("size record columns differ in length")
		}
		v := z.blobs[k]
		if v == nil {
			v = &[4]uint64{}
			z.blobs[k] = v
		}
		v[0], v[1], v[2], v[3] = v[0]+r.Blobs.Count[i], v[1]+r.Blobs.Raw[i], v[2]+r.Blobs.Flate[i], max(v[3], r.Blobs.Max[i])
	}
	for i, n := range r.Columns.Name {
		if i >= len(r.Columns.Rows) || i >= len(r.Columns.Bytes) || int(n) >= r.Strings.Len() {
			return corrupt("size record columns differ in length")
		}
		name := r.Strings.At(n)
		v := z.cols[name]
		if v == nil {
			v = &[2]uint64{}
			z.cols[name] = v
		}
		v[0], v[1] = v[0]+r.Columns.Rows[i], v[1]+r.Columns.Bytes[i]
	}
	return nil
}

// SizesOf reads the stored sizes a put unit counted.
func SizesOf(out []byte) (*SizeRecord, error) {
	b, err := Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(SecSizes)
	if !ok {
		return nil, corrupt("no sizes")
	}
	var r SizeRecord
	return &r, b.View(i, SecSizes, &r)
}
