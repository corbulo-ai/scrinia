package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// leaf is one stored field of a table set: a column (a slice of fixed-size elements) or a scalar (a fixed-size
// field stored once).
type leaf struct {
	index []int        // field index path from the table set
	name  string       // dotted field path, for errors and the layout hash
	col   bool         // a column
	typ   reflect.Type // the element type (column) or the field type (scalar)
	// none is what one element (column) or the scalar holds where a generation stores none of it (noneOf, or all ones
	// for a field tagged none:"index"); nil when that is all zeros. It is no part of the layout.
	none []byte
}

// plan is the stored layout of one table-set type: its leaves in field order. Columns are stored after the
// scalars, each 8-aligned; a section stores one bit per column and a row count per column that has rows.
type plan struct {
	typ     reflect.Type
	leaves  []leaf
	cols    int
	scalars uintptr // bytes of all scalars
}

var plans sync.Map // reflect.Type → *plan

// planOf returns the plan of table-set type t (a struct), building it once.
func planOf(t reflect.Type) (*plan, error) {
	if p, ok := plans.Load(t); ok {
		return p.(*plan), nil
	}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("store: %v is not a struct", t)
	}
	p := &plan{typ: t}
	if err := p.walk(t, nil, t.Name()); err != nil {
		return nil, err
	}
	plans.Store(t, p)
	return p, nil
}

func (p *plan) walk(t reflect.Type, index []int, prefix string) error {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			return fmt.Errorf("store: %s.%s is unexported", prefix, f.Name)
		}
		idx := append(append([]int(nil), index...), i)
		name := prefix + "." + f.Name
		switch {
		case f.Type.Kind() == reflect.Slice:
			if err := checkElement(f.Type.Elem()); err != nil {
				return fmt.Errorf("store: column %s: %w", name, err)
			}
			none, err := leafNone(f, f.Type.Elem())
			if err != nil {
				return fmt.Errorf("store: column %s: %w", name, err)
			}
			p.leaves = append(p.leaves, leaf{index: idx, name: name, col: true, typ: f.Type.Elem(), none: none})
			p.cols++
		case f.Type.Kind() == reflect.Struct:
			if err := p.walk(f.Type, idx, name); err != nil {
				return err
			}
		default:
			if err := checkScalar(f.Type); err != nil {
				return fmt.Errorf("store: scalar %s: %w", name, err)
			}
			none, err := leafNone(f, f.Type)
			if err != nil {
				return fmt.Errorf("store: scalar %s: %w", name, err)
			}
			p.leaves = append(p.leaves, leaf{index: idx, name: name, typ: f.Type, none: none})
			p.scalars += f.Type.Size()
		}
	}
	return nil
}

// checkScalar accepts a fixed-size integer or a byte array (stored field by field, so padding never matters).
func checkScalar(t reflect.Type) error {
	switch t.Kind() {
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return nil
	case reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return nil
		}
	}
	return fmt.Errorf("%v is not a fixed-size integer or byte array", t)
}

// checkElement accepts a column element: fixed size, no pointers and no padding anywhere (a view reinterprets the
// stored bytes as the element type, so every byte must be a field byte).
func checkElement(t reflect.Type) error {
	switch t.Kind() {
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return nil
	case reflect.Array:
		return checkElement(t.Elem())
	case reflect.Struct:
		var sum uintptr
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if err := checkElement(f.Type); err != nil {
				return fmt.Errorf("%v.%s: %w", t, f.Name, err)
			}
			if f.Offset != sum {
				return fmt.Errorf("%v has padding before %s", t, f.Name)
			}
			sum += f.Type.Size()
		}
		if sum != t.Size() {
			return fmt.Errorf("%v has trailing padding", t)
		}
		return nil
	}
	return fmt.Errorf("%v is not a fixed-size, pointer-free type", t)
}

// describe is the plan's line in the layout hash: every leaf with its kind, type, size and alignment, and the
// fields of its element (name, offset, size, enum).
func (p *plan) describe() string {
	var sb strings.Builder
	sb.WriteString("set " + p.typ.String() + "\n")
	for _, l := range p.leaves {
		kind := "scalar"
		if l.col {
			kind = "column"
		}
		fmt.Fprintf(&sb, "  %s %s %s size %d align %d", kind, l.name, l.typ.String(), l.typ.Size(), l.typ.Align())
		for _, f := range shapeOf(l.typ) {
			fmt.Fprintf(&sb, " %s:%d:%d:%s", f.path, f.off, f.size, f.enum)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// layoutOf hashes the plans of the given table-set types (in order) with the header and directory widths and names,
// the names text those types are stated by (namesText). The names are hashed because a blob of a layout is read by
// that layout's names (Dir.PutNames keeps one text per layout): a names change that leaves every plan as it was (an
// enum or bit set gaining a value name) is a new layout, so the names of the layout an earlier generation was written
// by stay kept beside the new ones and each generation is read by its own.
func layoutOf(names []byte, types ...reflect.Type) (string, error) {
	h := sha256.New()
	line := fmt.Sprintf("header %d directory %d\n", headerFixed, dirEntry)
	h.Write([]byte(line))
	for _, t := range types {
		p, err := planOf(t)
		if err != nil {
			return "", err
		}
		h.Write([]byte(p.describe()))
	}
	h.Write(names)
	return hex.EncodeToString(h.Sum(nil)), nil
}
