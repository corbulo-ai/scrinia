package ctree

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"math"
	"reflect"
	"sync"
)

// Digest is the canonical digest of a checked tree: every field of every node it reaches, by value, and its shape as
// a graph (a node reached a second time is written as a reference to its first visit, so two trees of equal digest
// hold equal values shared the same way). It is what the kit keys a file's translation on (kit/front): the tree is
// every input of that translation the language's version, the package and the file do not already name, so a file
// whose tree is unchanged is not translated again, whatever else of its unit changed.
//
// A field holding an error is digested by its text (the failure a file's translation records). An interface field
// (Ext) is digested by its dynamic type's name and its value. A map, function or channel anywhere in the tree is an
// error: it has no canonical order or value, so a tree holding one cannot be keyed by its content.
func Digest(f *File) ([32]byte, error) {
	d := &digester{h: sha256.New(), seen: map[ptrKey]uint64{}}
	if err := d.value(reflect.ValueOf(f)); err != nil {
		return [32]byte{}, err
	}
	d.flush()
	var out [32]byte
	copy(out[:], d.h.Sum(nil))
	return out, nil
}

// ptrKey is a node by its address and type: a struct and its first field share an address. The tree is held while
// it is digested, so an address names one node throughout.
type ptrKey struct {
	at uintptr
	t  reflect.Type
}

type digester struct {
	h    hash.Hash
	buf  []byte
	seen map[ptrKey]uint64 // each pointer visited, by its visit's ordinal
}

const digestBuf = 64 << 10

func (d *digester) flush() {
	d.h.Write(d.buf)
	d.buf = d.buf[:0]
}

func (d *digester) uint(v uint64) {
	d.buf = binary.AppendUvarint(d.buf, v)
	if len(d.buf) >= digestBuf {
		d.flush()
	}
}

func (d *digester) bytes(b []byte) {
	d.uint(uint64(len(b)))
	d.buf = append(d.buf, b...)
	if len(d.buf) >= digestBuf {
		d.flush()
	}
}

func (d *digester) str(s string) {
	d.uint(uint64(len(s)))
	d.buf = append(d.buf, s...)
	if len(d.buf) >= digestBuf {
		d.flush()
	}
}

var errorType = reflect.TypeFor[error]()

// typeNames are the names interface values are digested under, by dynamic type (its package path and name).
var typeNames sync.Map

func typeName(t reflect.Type) string {
	if n, ok := typeNames.Load(t); ok {
		return n.(string)
	}
	n := t.PkgPath() + "." + t.String()
	typeNames.Store(t, n)
	return n
}

// value writes v. Every kind is prefixed by nothing but what tells its encodings apart where they could meet: a
// pointer's nil, first visit or reference, an interface's nil or dynamic type, a slice's length.
func (d *digester) value(v reflect.Value) error {
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			d.uint(1)
		} else {
			d.uint(0)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		d.uint(uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		d.uint(v.Uint())
	case reflect.Float32, reflect.Float64:
		d.uint(math.Float64bits(v.Float()))
	case reflect.String:
		d.str(v.String())
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			d.bytes(v.Bytes())
			return nil
		}
		n := v.Len()
		d.uint(uint64(n))
		for i := 0; i < n; i++ {
			if err := d.value(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := d.value(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if err := d.value(v.Field(i)); err != nil {
				return fmt.Errorf("%s.%s: %w", v.Type().Name(), v.Type().Field(i).Name, err)
			}
		}
	case reflect.Pointer:
		if v.IsNil() {
			d.uint(0)
			return nil
		}
		k := ptrKey{v.Pointer(), v.Type()}
		if at, ok := d.seen[k]; ok {
			d.uint(1)
			d.uint(at)
			return nil
		}
		d.seen[k] = uint64(len(d.seen))
		d.uint(2)
		return d.value(v.Elem())
	case reflect.Interface:
		if v.IsNil() {
			d.uint(0)
			return nil
		}
		if v.Type() == errorType && v.CanInterface() {
			// an error is its text: what a translation records of it (its wrapping is no fact)
			d.uint(1)
			d.str(v.Interface().(error).Error())
			return nil
		}
		d.uint(2)
		e := v.Elem()
		d.str(typeName(e.Type()))
		return d.value(e)
	default:
		return fmt.Errorf("a %s has no canonical digest", v.Kind())
	}
	return nil
}
