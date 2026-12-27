package store

import (
	"crypto/sha256"
	"encoding/binary"
	"hash/crc32"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// earlierLayout is an earlier layout of table set t: this code's names without column drop (a column added since),
// and the section of v as that layout encodes it (EncodeSection without the column).
func earlierLayout(t *testing.T, typ reflect.Type, drop string, v reflect.Value) (names, section []byte) {
	t.Helper()
	p, err := planOf(typ)
	require.NoError(t, err)
	var dropped *storedLeaf
	for _, l := range leavesOf(p) {
		if l.name == drop {
			dropped = &l
		}
	}
	require.NotNil(t, dropped, "no column %s", drop)
	lines := strings.Split(string(ownNames), "\n")
	set, removed := "", false
	var kept []string
	for _, l := range lines {
		if strings.HasPrefix(l, "set ") {
			set = strings.Fields(l)[1]
		}
		if set == typ.String() && l == dropped.line(typ.Name()) && !removed {
			removed = true
			continue
		}
		kept = append(kept, l)
	}
	require.True(t, removed)

	cols := p.cols - 1
	out := binary.LittleEndian.AppendUint32(nil, uint32(cols))
	bits := make([]byte, bitmapBytes(cols))
	var counts []byte
	var with []reflect.Value
	ci := 0
	for _, l := range p.leaves {
		if !l.col || l.name == drop {
			continue
		}
		c := v.FieldByIndex(l.index)
		if c.Len() > 0 {
			bits[ci/8] |= 1 << (ci % 8)
			counts = binary.LittleEndian.AppendUint32(counts, uint32(c.Len()))
			with = append(with, c)
		}
		ci++
	}
	out = append(append(out, bits...), counts...)
	for _, l := range p.leaves {
		if !l.col {
			out = appendScalar(out, v.FieldByIndex(l.index))
		}
	}
	for _, c := range with {
		for len(out)%8 != 0 {
			out = append(out, 0)
		}
		out = append(out, columnBytes(c)...)
	}
	return []byte(strings.Join(kept, "\n")), out
}

// rowsInEveryColumn is a value of table set typ with two zero rows in every column.
func rowsInEveryColumn(t *testing.T, typ reflect.Type) reflect.Value {
	t.Helper()
	p, err := planOf(typ)
	require.NoError(t, err)
	v := reflect.New(typ).Elem()
	for _, l := range p.leaves {
		if l.col {
			f := v.FieldByIndex(l.index)
			f.Set(reflect.MakeSlice(f.Type(), 2, 2))
		}
	}
	return v
}

// TestAPartOfAnEarlierLayoutIsReadInEverySectionAndColumn: for every table set a part holds (sectionTypes) and every
// column of it, a part written by the layout before that column was added (one column fewer: the FileFragment of
// format 182 had 139 where 183 has 140, Decls.Match) is read by its names wherever a unit reuses it: Publish's size
// record counts its columns as it states them (before, it counted them by this code's layout and failed: "section
// has 139 columns, the layout has 140"), and OwnSection gives the section in this layout, reading as the part does by
// its names.
func TestAPartOfAnEarlierLayoutIsReadInEverySectionAndColumn(t *testing.T) {
	layouts := map[[32]byte][]byte{}
	UseNames(func(l [32]byte) ([]byte, error) {
		if n, ok := layouts[l]; ok {
			return n, nil
		}
		return nil, ErrNotFound
	})
	t.Cleanup(func() { namesLookup.Store(nil); parsedNames.Clear() })
	for kind, typ := range sectionTypes {
		p, err := planOf(typ)
		require.NoError(t, err)
		for _, l := range p.leaves {
			if !l.col {
				continue
			}
			v := rowsInEveryColumn(t, typ)
			names, section := earlierLayout(t, typ, l.name, v)
			layout := sha256.Sum256(names)
			layouts[layout] = names
			st := NewStamps(1)
			st.Layout = layout
			b := NewBuilder(KindBody, st)
			b.AddRaw(Entry{Kind: kind, File: 1, Key: 2, CRC: crc32c(section)}, section)
			data, err := b.Bytes()
			require.NoError(t, err)
			blob, err := Parse(data)
			require.NoError(t, err, "%s without %s", typ, l.name)
			require.True(t, blob.foreign)

			z := newSizer()
			require.NoError(t, z.blob(blob), "%s without %s: the size record", typ, l.name)
			require.Nil(t, z.cols[l.name], "%s: a column the layout does not store has no size", l.name)
			for _, o := range p.leaves {
				if o.col && o.name != l.name {
					require.Equal(t, uint64(2), z.cols[o.name][0], "%s without %s: rows of %s", typ, l.name, o.name)
				}
			}

			byNames := reflect.New(typ)
			require.NoError(t, blob.View(0, kind, byNames.Interface()), "%s without %s", typ, l.name)
			e, own, err := blob.OwnSection(0)
			require.NoError(t, err, "%s without %s", typ, l.name)
			require.Equal(t, Entry{Kind: kind, File: 1, Key: 2, CRC: crc32c(own), Length: uint64(len(own))}, e)
			got := reflect.New(typ)
			require.NoError(t, ViewSection(own, got.Interface()), "%s without %s: OwnSection is this layout's", typ, l.name)
			require.Equal(t, byNames.Interface(), got.Interface(), "%s without %s: OwnSection reads as the part does by its names", typ, l.name)
		}
	}
}

// TestOwnSectionOfThisLayoutIsTheStoredBytes: a section this layout wrote is given as stored.
func TestOwnSectionOfThisLayoutIsTheStoredBytes(t *testing.T) {
	b := NewBuilder(KindBody, NewStamps(1))
	require.NoError(t, b.Add(SecBody, 3, 4, sampleBody(t)))
	data, err := b.Bytes()
	require.NoError(t, err)
	blob, err := Parse(data)
	require.NoError(t, err)
	e, own, err := blob.OwnSection(0)
	require.NoError(t, err)
	stored, err := blob.Section(0)
	require.NoError(t, err)
	require.Equal(t, blob.Entries()[0], e)
	require.Equal(t, stored, own)
}

func crc32c(b []byte) uint32 { return crc32.Checksum(b, castagnoli) }
