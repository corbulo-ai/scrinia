package ctree

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// testExt is a language's own construct (Ext) with a field of its own.
type testExt struct{ form uint8 }

func (testExt) Lower(Lowerer, *Expr) model.ValIx { return 0 }

// fill sets every field reachable from v to a non-zero value, nodes to depth levels (a pointer to a node, a slice of
// one element), and returns v.
func fill(v reflect.Value, depth int) {
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(3)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(3)
	case reflect.String:
		v.SetString("s")
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			fill(v.Field(i), depth)
		}
	case reflect.Pointer:
		if depth == 0 {
			return
		}
		p := reflect.New(v.Type().Elem())
		fill(p.Elem(), depth-1)
		v.Set(p)
	case reflect.Slice:
		if depth == 0 {
			return
		}
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fill(s.Index(0), depth-1)
		v.Set(s)
	case reflect.Interface:
		switch v.Type() {
		case errorType:
			v.Set(reflect.ValueOf(errors.New("e")))
		case reflect.TypeFor[Ext]():
			v.Set(reflect.ValueOf(testExt{form: 1}))
		}
	}
}

// leaves lists every settable scalar reachable from v (with its path), each a field a translation may read.
func leaves(v reflect.Value, path string, out *[]func() (string, func())) {
	switch v.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.String:
		f := v
		*out = append(*out, func() (string, func()) {
			old := reflect.New(f.Type()).Elem()
			old.Set(f)
			switch f.Kind() {
			case reflect.Bool:
				f.SetBool(!f.Bool())
			case reflect.String:
				f.SetString(f.String() + "x")
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				f.SetInt(f.Int() + 1)
			default:
				f.SetUint(f.Uint() + 1)
			}
			return path, func() { f.Set(old) }
		})
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				leaves(v.Field(i), path+"."+v.Type().Field(i).Name, out)
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			leaves(v.Elem(), path, out)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			leaves(v.Index(i), fmt.Sprintf("%s[%d]", path, i), out)
		}
	}
}

// TestDigestMovesWithEveryField: a tree with every field of every node set; changing any one field of it, anywhere,
// changes its digest, and changing it back restores it. A field the digest skipped would let a file whose tree changed
// keep its earlier translation.
func TestDigestMovesWithEveryField(t *testing.T) {
	f := &File{}
	fill(reflect.ValueOf(f).Elem(), 4)
	base, err := Digest(f)
	require.NoError(t, err)
	var muts []func() (string, func())
	leaves(reflect.ValueOf(f), "File", &muts)
	require.Greater(t, len(muts), 300, "the filled tree reaches every node type")
	for _, m := range muts {
		path, undo := m()
		d, err := Digest(f)
		require.NoError(t, err, path)
		require.NotEqual(t, base, d, "changing %s leaves the digest", path)
		undo()
	}
	again, err := Digest(f)
	require.NoError(t, err)
	require.Equal(t, base, again)
}

// TestDigestIsSharing: two trees holding equal values are equal only when they share them the same way: a type held
// once by two fields is not two equal types.
func TestDigestIsSharing(t *testing.T) {
	shared := Named("T")
	one := &File{Globals: []*Global{{Name: "a", Type: shared}, {Name: "b", Type: shared}}}
	two := &File{Globals: []*Global{{Name: "a", Type: Named("T")}, {Name: "b", Type: Named("T")}}}
	alsoTwo := &File{Globals: []*Global{{Name: "a", Type: Named("T")}, {Name: "b", Type: Named("T")}}}
	d1, err := Digest(one)
	require.NoError(t, err)
	d2, err := Digest(two)
	require.NoError(t, err)
	d3, err := Digest(alsoTwo)
	require.NoError(t, err)
	require.NotEqual(t, d1, d2, "shared and unshared types digest alike")
	require.Equal(t, d2, d3, "two trees built alike digest differently")
}

// TestDigestErrorsAndExtensions: an error is digested by its text alone; a language's own construct by its type and
// its fields.
func TestDigestErrorsAndExtensions(t *testing.T) {
	a, err := Digest(&File{Err: errors.New("x: bad")})
	require.NoError(t, err)
	b, err := Digest(&File{Err: fmt.Errorf("x: %w", errors.New("bad"))})
	require.NoError(t, err)
	c, err := Digest(&File{Err: errors.New("x: worse")})
	require.NoError(t, err)
	require.Equal(t, a, b)
	require.NotEqual(t, a, c)

	e1, err := Digest(&File{Globals: []*Global{{Value: &Expr{Ext: testExt{form: 1}}}}})
	require.NoError(t, err)
	e2, err := Digest(&File{Globals: []*Global{{Value: &Expr{Ext: testExt{form: 2}}}}})
	require.NoError(t, err)
	require.NotEqual(t, e1, e2, "an extension's own field is not digested")
}
