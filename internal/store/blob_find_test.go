package store

import (
	"hash/crc32"
	"testing"

	"github.com/stretchr/testify/require"
)

// sectionsBlob is a parsed blob of n body sections, section i of file i/100 with key i%100, each holding its own
// number, with one section of another kind first and a repeated (kind, file, key) last.
func sectionsBlob(t *testing.T, n int) *Blob {
	t.Helper()
	b := NewBuilder(KindBody, NewStamps(1))
	raw := func(kind SectionKind, file, key uint32, v byte) {
		data := []byte{v, 0, 0, 0, 0, 0, 0, 0}
		b.AddRaw(Entry{Kind: kind, File: file, Key: key, CRC: crc32.Checksum(data, castagnoli)}, data)
	}
	raw(SecDerived, 0, 0, 255)
	for i := 0; i < n; i++ {
		raw(SecBody, uint32(i/100), uint32(i%100), byte(i))
	}
	raw(SecBody, 0, 0, 254) // the same file and key as section 1: Find gives the first
	out, err := b.Bytes()
	require.NoError(t, err)
	p, err := Parse(out)
	require.NoError(t, err)
	return p
}

// TestBlobFindEverySection: Find gives each section by its kind, file and key (the first of a repeated one, none
// for a triple the directory lacks), and looking up every section of a blob reads its directory a bounded number
// of times, not once per lookup: a part holds one section per callable, and a load looks up every one of them, so
// a scan per lookup grows with the square of the part (147,632 bodies of one program: 82 s of scans). The reads
// counted for n lookups stay within three per section, at 1,000 sections and at 16,000.
func TestBlobFindEverySection(t *testing.T) {
	for _, n := range []int{1000, 16000} {
		p := sectionsBlob(t, n)
		for i := 0; i < n; i++ {
			j, ok := p.Find(SecBody, uint32(i/100), uint32(i%100))
			require.True(t, ok)
			require.Equal(t, i+1, j, "section %d is the first of its file and key", i)
			s, err := p.Section(j)
			require.NoError(t, err)
			require.Equal(t, byte(i), s[0])
		}
		j, ok := p.Find(SecDerived, 0, 0)
		require.True(t, ok)
		require.Equal(t, 0, j)
		_, ok = p.Find(SecBody, uint32(n), 0)
		require.False(t, ok, "no section of that file")
		_, ok = p.Find(SecAcross, 0, 0)
		require.False(t, ok, "no section of that kind")
		require.LessOrEqual(t, p.dirReads.Load(), int64(3*(n+2)), "directory entries read for %d lookups", n)
	}
}
