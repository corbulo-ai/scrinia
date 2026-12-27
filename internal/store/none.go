package store

import (
	"bytes"
	"fmt"
	"reflect"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// indexNones are the model's index types with their none value (model.IndexNones).
var indexNones = func() map[reflect.Type]uint64 {
	out := map[reflect.Type]uint64{}
	for _, v := range model.IndexNones() {
		out[reflect.TypeOf(v)] = reflect.ValueOf(v).Uint()
	}
	return out
}()

var nones sync.Map // reflect.Type → []byte (nil: every field's none is zero)

// noneOf is the bytes an element or scalar of type t holds where the generation stores none of it: every field of a
// model index type its none (model.IndexNones), every other field zero. nil when that is all zeros.
func noneOf(t reflect.Type) []byte {
	if b, ok := nones.Load(t); ok {
		return b.([]byte)
	}
	b := make([]byte, t.Size())
	if !putNones(b, t) {
		b = nil
	}
	nones.Store(t, b)
	return b
}

// noneTag is the struct tag that declares a plain unsigned field or column an index whose none is all ones
// (model.NoIndex): a row or position for which 0 is a real value. Where a generation does not store it, it reads none.
const noneTag = "index"

// leafNone is the none of a column element or scalar of type t declared by struct field f (leaf.none).
func leafNone(f reflect.StructField, t reflect.Type) ([]byte, error) {
	switch f.Tag.Get("none") {
	case "":
		return noneOf(t), nil
	case noneTag:
		switch t.Kind() {
		case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return bytes.Repeat([]byte{0xff}, int(t.Size())), nil
		}
		return nil, fmt.Errorf("none:%q on %v, which is not an unsigned integer", noneTag, t)
	default:
		return nil, fmt.Errorf("none:%q is not a none this store knows (only %q)", f.Tag.Get("none"), noneTag)
	}
}

// putNones writes the none of every index-typed (or none:"index"-tagged) field of t into b (t's bytes); false when t
// has none.
func putNones(b []byte, t reflect.Type) bool {
	if v, ok := indexNones[t]; ok {
		putUint(b, v)
		return true
	}
	if t.Kind() != reflect.Struct {
		return false
	}
	has := false
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		fb := b[f.Offset : f.Offset+f.Type.Size()]
		if f.Tag.Get("none") == noneTag {
			for j := range fb {
				fb[j] = 0xff
			}
			has = true
			continue
		}
		has = putNones(fb, f.Type) || has
	}
	return has
}

// fillNones sets every row of column f (a slice) to none (its leaf's: leaf.none), when that is not all zeros.
func fillNones(f reflect.Value, none []byte) {
	if none == nil || f.Len() == 0 {
		return
	}
	dst := columnBytes(f)
	for r := 0; r < len(dst); r += len(none) {
		copy(dst[r:], none)
	}
}
