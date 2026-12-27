package model

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStableKeyHash(t *testing.T) {
	var conds Conds
	var strs Strings
	in := NewInterner(&strs)
	conds.Op = append(conds.Op, CondAtom)
	conds.Atom = append(conds.Atom, in.Intern("linux"))
	conds.Args = append(conds.Args, Span{})
	linux, err := CanonicalCond(&conds, &strs, 0)
	require.NoError(t, err)
	require.Equal(t, []byte{2, 0, 5, 'l', 'i', 'n', 'u', 'x'}, linux)

	base := StableKey{Package: "example.com/p", Name: "Handle", Receiver: "*Server", Ordinal: 2}
	tests := []struct {
		name string
		key  StableKey
		want string // first 16 bytes of SHA-256 over the length-prefixed encoding, computed outside Go
	}{
		{name: "method without condition", key: base, want: "f60b4c6681e3f8076fb827d00f7e49b8"},
		{name: "method under a build condition", key: func() StableKey { k := base; k.Cond = linux; return k }(),
			want: "0f1d5483a724b533413365576798568b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := tt.key.Hash()
			require.Equal(t, tt.want, hex.EncodeToString(h[:]))
		})
	}
}

func TestStableKeyHash_fieldsAreSeparated(t *testing.T) {
	a := StableKey{Package: "p", Name: "ab", Receiver: "c"}
	b := StableKey{Package: "p", Name: "a", Receiver: "bc"}
	require.NotEqual(t, a.Hash(), b.Hash())
	c := a
	c.Ordinal = 1
	require.NotEqual(t, a.Hash(), c.Hash())
}

func TestCanonicalCond_andIsOrderFree(t *testing.T) {
	var strs Strings
	in := NewInterner(&strs)
	build := func(first, second string) []byte {
		c := Conds{
			Op:       []CondOp{CondAtom, CondAtom, CondAnd},
			Atom:     []StrIx{in.Intern(first), in.Intern(second), NoStr},
			Args:     []Span{{}, {}, {Off: 0, N: 2}},
			Children: []CondIx{0, 1},
		}
		b, err := CanonicalCond(&c, &strs, 2)
		require.NoError(t, err)
		return b
	}
	require.Equal(t, build("linux", "amd64"), build("amd64", "linux"))
	none, err := CanonicalCond(&Conds{}, &strs, NoCond)
	require.NoError(t, err)
	require.Nil(t, none)
}

// A condition's length prefixes hold an atom name or child encoding of at most 65,535 bytes and at most 255
// children; one more fails with ErrTooLarge instead of truncating the prefix, so two conditions never encode alike.
// The control just below each limit encodes, and its prefix states the exact length or count.
func TestCanonicalCond_lengthPrefixesAreChecked(t *testing.T) {
	atom := func(name string) (*Conds, *Strings) {
		var strs Strings
		c := &Conds{Op: []CondOp{CondAtom}, Atom: []StrIx{NewInterner(&strs).Intern(name)}, Args: []Span{{}}}
		return c, &strs
	}
	t.Run("atom name of 65,535 bytes encodes", func(t *testing.T) {
		c, s := atom(strings.Repeat("a", 65535))
		b, err := CanonicalCond(c, s, 0)
		require.NoError(t, err)
		require.Equal(t, []byte{byte(CondAtom), 0xff, 0xff}, b[:3])
		require.Len(t, b, 3+65535)
	})
	t.Run("atom name of 65,536 bytes fails", func(t *testing.T) {
		c, s := atom(strings.Repeat("a", 65536))
		_, err := CanonicalCond(c, s, 0)
		require.ErrorIs(t, err, ErrTooLarge)
	})
	or := func(children int) (*Conds, *Strings) {
		var strs Strings
		in := NewInterner(&strs)
		c := &Conds{}
		for i := 0; i < children; i++ {
			c.Op, c.Atom, c.Args = append(c.Op, CondAtom), append(c.Atom, in.Intern(fmt.Sprintf("t%d", i))), append(c.Args, Span{})
			c.Children = append(c.Children, CondIx(i))
		}
		c.Op, c.Atom = append(c.Op, CondOr), append(c.Atom, NoStr)
		c.Args = append(c.Args, Span{Off: 0, N: uint32(children)})
		return c, &strs
	}
	t.Run("255 children encode", func(t *testing.T) {
		c, s := or(255)
		b, err := CanonicalCond(c, s, CondIx(255))
		require.NoError(t, err)
		require.Equal(t, []byte{byte(CondOr), 255}, b[:2])
	})
	t.Run("256 children fail", func(t *testing.T) {
		c, s := or(256)
		_, err := CanonicalCond(c, s, CondIx(256))
		require.ErrorIs(t, err, ErrTooLarge)
	})
	not := func(name string) (*Conds, *Strings) {
		var strs Strings
		c := &Conds{Op: []CondOp{CondAtom, CondNot}, Atom: []StrIx{NewInterner(&strs).Intern(name), NoStr},
			Args: []Span{{}, {Off: 0, N: 1}}, Children: []CondIx{0}}
		return c, &strs
	}
	t.Run("child encoding of 65,535 bytes encodes", func(t *testing.T) {
		c, s := not(strings.Repeat("a", 65535-3)) // op byte, 2-byte length, name
		b, err := CanonicalCond(c, s, 1)
		require.NoError(t, err)
		require.Equal(t, []byte{byte(CondNot), 1, 0xff, 0xff}, b[:4])
	})
	t.Run("child encoding of 65,536 bytes fails", func(t *testing.T) {
		c, s := not(strings.Repeat("a", 65536-3))
		_, err := CanonicalCond(c, s, 1)
		require.ErrorIs(t, err, ErrTooLarge)
	})
}

func TestPackageID(t *testing.T) {
	require.Equal(t, "example.com/m", PackageID("example.com/m", "a", false), "one directory declares the path: the import path")
	require.Equal(t, "example.com/m\x00a", PackageID("example.com/m", "a", true))
	require.NotEqual(t, PackageID("example.com/m", "a", true), PackageID("example.com/m", "b", true))
	require.Equal(t, "example.com/m", PackageImportPath(PackageID("example.com/m", "a", true)))
	require.Equal(t, "example.com/m", PackageImportPath("example.com/m"))
	require.NotEqual(t, StableKey{Package: PackageID("example.com/m", "a", true), Name: "Set"}.Hash(),
		StableKey{Package: PackageID("example.com/m", "b", true), Name: "Set"}.Hash())
}
