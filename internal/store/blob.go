package store

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"reflect"
	"sync"
	"sync/atomic"
)

// Blob layout: a fixed header, the header CRC, a section directory of fixed entries, then the
// sections, each 8-aligned.
const (
	headerFixed = 52 // magic 8 · format u16 · kind u8 · flags u8 · sections u32 · language u16 · reserved u16 · layout 32
	dirEntry    = 32 // kind u16 · flags u16 · file u32 · key u32 · crc u32 · offset u64 · length u64
	flagLittle  = 1  // header flag: little-endian layout
)

// A blob of a format before unstampedFormat also carried the versions of the code that wrote it (model u32 at 16,
// language u16 at 20, catalogue stamp count u16 at 22, shape at 24, layout at 56, language version at 88, derive
// version at 120, then 8 bytes per catalogue stamp): its header is read past them (Parse).
const (
	unstampedFormat    = 184
	stampedHeaderFixed = 152
	stampedCatEntry    = 8
)

var magic = [8]byte{'O', 'K', 'I', 'D', 'X', 0, '\r', '\n'}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// Stamps are what a blob's header says of how its bytes are read: the language that wrote it and the layout of its
// sections. A blob carries no version of the code that wrote it: equal facts are equal bytes and one address
// whichever build wrote them, so the step after an edited stage reuses its units when the stage stores the same
// facts again. The units' keys hold the code versions; the generation's
// pointer holds the model, shape, layout and format of the build that published it.
type Stamps struct {
	Layout [32]byte // LayoutHash
	Lang   uint16   // language id (0 for language-neutral blobs)
}

// Entry is one section of a blob's directory.
type Entry struct {
	Kind   SectionKind
	Flags  uint16
	File   uint32 // file ordinal in its build unit (bodies, files), or 0
	Key    uint32 // callable row in its file, section ordinal, or 0
	CRC    uint32 // CRC-32C of the section bytes
	Offset uint64
	Length uint64
}

// Builder assembles one blob.
type Builder struct {
	kind     Kind
	stamps   Stamps
	sections []pending
}

type pending struct {
	e    Entry
	data []byte
}

// NewBuilder starts a blob of kind k.
func NewBuilder(k Kind, s Stamps) *Builder { return &Builder{kind: k, stamps: s} }

// Add encodes table set v as a section.
func (b *Builder) Add(kind SectionKind, file, key uint32, v any) error {
	data, err := EncodeSection(nil, v)
	if err != nil {
		return err
	}
	b.sections = append(b.sections, pending{Entry{Kind: kind, File: file, Key: key, CRC: crc32.Checksum(data, castagnoli)}, data})
	return nil
}

// AddNames adds this code's names section (SecNames): a manifest carries it, and every blob of its generation is
// read by it.
func (b *Builder) AddNames() {
	b.sections = append(b.sections, pending{Entry{Kind: SecNames, CRC: crc32.Checksum(ownNames, castagnoli)}, ownNames})
}

// AddRaw adds a section already encoded (copied verbatim from another blob, with its CRC).
func (b *Builder) AddRaw(e Entry, data []byte) {
	e.Offset, e.Length = 0, 0
	b.sections = append(b.sections, pending{e, data})
}

// Len is the size the blob will have.
func (b *Builder) Len() uint64 {
	n := pad8(uint64(headerFixed + 4))
	n += uint64(dirEntry * len(b.sections))
	for _, s := range b.sections {
		n = pad8(n) + uint64(len(s.data))
	}
	return n
}

// Bytes returns the blob.
func (b *Builder) Bytes() ([]byte, error) {
	nsec, err := u32(len(b.sections), "sections")
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, b.Len())
	out = append(out, magic[:]...)
	out = binary.LittleEndian.AppendUint16(out, FormatVersion)
	out = append(out, byte(b.kind), flagLittle)
	out = binary.LittleEndian.AppendUint32(out, nsec)
	out = binary.LittleEndian.AppendUint16(out, b.stamps.Lang)
	out = binary.LittleEndian.AppendUint16(out, 0)
	out = append(out, b.stamps.Layout[:]...)
	out = binary.LittleEndian.AppendUint32(out, crc32.Checksum(out, castagnoli))
	for len(out)%8 != 0 {
		out = append(out, 0)
	}
	dirAt := len(out)
	out = append(out, make([]byte, dirEntry*len(b.sections))...)
	for i, s := range b.sections {
		for len(out)%8 != 0 {
			out = append(out, 0)
		}
		e := s.e
		e.Offset, e.Length = uint64(len(out)), uint64(len(s.data))
		out = append(out, s.data...)
		putEntry(out[dirAt+dirEntry*i:], e)
	}
	return out, nil
}

func putEntry(b []byte, e Entry) {
	binary.LittleEndian.PutUint16(b[0:], uint16(e.Kind))
	binary.LittleEndian.PutUint16(b[2:], e.Flags)
	binary.LittleEndian.PutUint32(b[4:], e.File)
	binary.LittleEndian.PutUint32(b[8:], e.Key)
	binary.LittleEndian.PutUint32(b[12:], e.CRC)
	binary.LittleEndian.PutUint64(b[16:], e.Offset)
	binary.LittleEndian.PutUint64(b[24:], e.Length)
}

// Blob is a parsed blob over its bytes (a mapping or a buffer); views of its sections share them.
type Blob struct {
	data    []byte
	Kind    Kind
	Format  uint16
	Stamps  Stamps
	entries []Entry
	crcOK   []atomic.Bool
	foreign bool   // written by another layout: its sections are read only by names
	bound   bool   // the names it is read by are settled (names, or nil: this code's own)
	names   *Names // the names a foreign blob's sections are read by
	// byKey is the directory by (kind, file, key), made by the first Find; dirReads counts the directory entries
	// Find has read: what its lookups cost, whatever the machine
	byKeyOnce sync.Once
	byKey     map[dirKey]int
	dirReads  atomic.Int64
}

// Parse checks a blob's header and directory (O(header + directory)): magic, byte order, header CRC, every section
// inside the blob, ascending, aligned and disjoint. Section bytes are checked on first use. A blob of any format from
// NamedFormat on and any model version is read ("Versions are the consumer's
// concern"); an older one is refused (*UnnamedError). One another layout wrote is foreign: its sections are read
// by the names of its layout, bound here from the run's store (UseNames) or by its generation (Generation.bind).
func Parse(data []byte) (*Blob, error) {
	if !littleEndian() {
		return nil, ErrHostOrder
	}
	if len(data) < headerFixed+4 || [8]byte(data[:8]) != magic {
		return nil, corrupt("not a blob (%d bytes, bad magic or header)", len(data))
	}
	b := &Blob{data: data, Format: binary.LittleEndian.Uint16(data[8:]), Kind: Kind(data[10])}
	if b.Format < NamedFormat {
		return nil, &UnnamedError{Format: int(b.Format)}
	}
	if data[11]&flagLittle == 0 {
		return nil, ErrHostOrder
	}
	nsec := uint64(binary.LittleEndian.Uint32(data[12:]))
	st := &b.Stamps
	end := headerFixed
	if b.Format < unstampedFormat {
		if len(data) < stampedHeaderFixed+4 {
			return nil, corrupt("stamped header of %d bytes runs past the blob", stampedHeaderFixed)
		}
		ncat := int(binary.LittleEndian.Uint16(data[22:]))
		st.Lang = binary.LittleEndian.Uint16(data[20:])
		copy(st.Layout[:], data[56:88])
		end = stampedHeaderFixed + stampedCatEntry*ncat
		if len(data) < end+4 {
			return nil, corrupt("header of %d catalogue stamps runs past the blob", ncat)
		}
	} else {
		st.Lang = binary.LittleEndian.Uint16(data[16:])
		copy(st.Layout[:], data[20:52])
	}
	if crc32.Checksum(data[:end], castagnoli) != binary.LittleEndian.Uint32(data[end:]) {
		return nil, corrupt("header checksum mismatch")
	}
	b.foreign = st.Layout != layout
	dirAt := pad8(uint64(end + 4))
	if nsec > (uint64(len(data))-dirAt)/dirEntry || dirAt > uint64(len(data)) {
		return nil, corrupt("directory of %d sections runs past the blob", nsec)
	}
	prev := dirAt + nsec*dirEntry
	for i := uint64(0); i < nsec; i++ {
		d := data[dirAt+i*dirEntry:]
		e := Entry{Kind: SectionKind(binary.LittleEndian.Uint16(d)), Flags: binary.LittleEndian.Uint16(d[2:]),
			File: binary.LittleEndian.Uint32(d[4:]), Key: binary.LittleEndian.Uint32(d[8:]), CRC: binary.LittleEndian.Uint32(d[12:]),
			Offset: binary.LittleEndian.Uint64(d[16:]), Length: binary.LittleEndian.Uint64(d[24:])}
		if e.Offset%8 != 0 || e.Offset < prev || e.Offset > uint64(len(data)) || e.Length > uint64(len(data))-e.Offset {
			return nil, corrupt("section %d (offset %d, length %d) is outside, overlapping or misaligned", i, e.Offset, e.Length)
		}
		prev = e.Offset + e.Length
		b.entries = append(b.entries, e)
	}
	b.crcOK = make([]atomic.Bool, len(b.entries))
	if b.foreign {
		if err := b.bindStored(); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// namedStamp is a version a blob's header holds, by what it is the version of.
type namedStamp struct {
	field string
	v     [32]byte
}

// writtenVersions are the versions of the code that wrote a blob of a format before unstampedFormat (its shape,
// language version and derive version, at their header offsets); none for a later format, which carries none.
func (b *Blob) writtenVersions() []namedStamp {
	if b.Format >= unstampedFormat {
		return nil
	}
	return []namedStamp{{"shape", [32]byte(b.data[24:56])}, {fmt.Sprintf("language %d", b.Stamps.Lang), [32]byte(b.data[88:120])},
		{"derive", [32]byte(b.data[120:152])}}
}

// Entries returns the section directory.
func (b *Blob) Entries() []Entry { return b.entries }

// Size is the blob's length in bytes.
func (b *Blob) Size() int { return len(b.data) }

// Bytes returns the blob's bytes (shared).
func (b *Blob) Bytes() []byte { return b.data }

// Section returns section i's bytes, checking its CRC on first use. The sections of a foreign blob no names are
// bound to are not read (*UnboundError).
func (b *Blob) Section(i int) ([]byte, error) {
	if b.foreign && !b.bound {
		return nil, &UnboundError{Layout: b.Stamps.Layout}
	}
	return b.section(i)
}

func (b *Blob) section(i int) ([]byte, error) {
	if i < 0 || i >= len(b.entries) {
		return nil, corrupt("no section %d of %d", i, len(b.entries))
	}
	e := b.entries[i]
	s := b.data[e.Offset : e.Offset+e.Length]
	if !b.crcOK[i].Load() {
		if crc32.Checksum(s, castagnoli) != e.CRC {
			return nil, corrupt("section %d (%d) checksum mismatch", i, e.Kind)
		}
		b.crcOK[i].Store(true)
	}
	return s, nil
}

// View makes *out a view of section i, which must be of kind k.
func (b *Blob) View(i int, k SectionKind, out any) error {
	if i < 0 || i >= len(b.entries) || b.entries[i].Kind != k {
		return corrupt("section %d is not a section of kind %d", i, k)
	}
	s, err := b.Section(i)
	if err != nil {
		return err
	}
	if b.names == nil {
		return ViewSection(s, out)
	}
	rv := reflect.ValueOf(out)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("store: View needs a non-nil pointer, got %T", out)
	}
	bd, err := b.names.bind(rv.Elem().Type())
	if err != nil {
		return err
	}
	if bd == nil {
		return ViewSection(s, out)
	}
	return bd.view(s, rv.Elem())
}

// OwnSection is section i as this code's layout holds it, with its directory entry: the stored bytes when this layout
// wrote the blob, or a section of a model table set (SecFile, SecBody, SecUnit, SecDerived, SecAcross) of a blob another
// layout wrote, read by that layout's names (View: a leaf it does not store reads its none) and encoded again. What a
// unit copies from a reused output into a blob it writes goes through here: the blob it writes is stamped with this
// layout, so a section copied verbatim from another layout would be read with the wrong columns.
func (b *Blob) OwnSection(i int) (Entry, []byte, error) {
	if i < 0 || i >= len(b.entries) {
		return Entry{}, nil, corrupt("no section %d of %d", i, len(b.entries))
	}
	e := b.entries[i]
	s, err := b.Section(i)
	if err != nil {
		return Entry{}, nil, err
	}
	t, set := sectionTypes[e.Kind]
	if !b.foreign || !set {
		// a language's own section is in no store layout: the language version in its key and stamp covers it
		return e, s, nil
	}
	v := reflect.New(t)
	if err := b.View(i, e.Kind, v.Interface()); err != nil {
		return Entry{}, nil, err
	}
	data, err := EncodeSection(nil, v.Interface())
	if err != nil {
		return Entry{}, nil, err
	}
	e.CRC, e.Offset, e.Length = crc32.Checksum(data, castagnoli), 0, uint64(len(data))
	return e, data, nil
}

// ownNames reads the names section the blob carries (a manifest's); found is false when it carries none.
func (b *Blob) ownNames() (n *Names, found bool, err error) {
	i, ok := b.First(SecNames)
	if !ok {
		return nil, false, nil
	}
	s, err := b.section(i)
	if err != nil {
		return nil, false, err
	}
	n, err = parseNames(s)
	return n, true, err
}

// Find returns the first section of kind k with the given file and key.
//
// The directory is read once, on the first lookup, into an index by (kind, file, key): a part holds one section per
// callable and a load looks up every one, so a scan per lookup cost the square of the part's sections.
func (b *Blob) Find(k SectionKind, file, key uint32) (int, bool) {
	b.byKeyOnce.Do(func() {
		b.byKey = make(map[dirKey]int, len(b.entries))
		for j, e := range b.entries {
			b.dirReads.Add(1)
			dk := dirKey{e.Kind, e.File, e.Key}
			if _, dup := b.byKey[dk]; !dup { // the first section of a repeated triple stands
				b.byKey[dk] = j
			}
		}
	})
	j, ok := b.byKey[dirKey{k, file, key}]
	return j, ok
}

// dirKey is what Find looks a section up by.
type dirKey struct {
	kind      SectionKind
	file, key uint32
}

// First returns the first section of kind k.
func (b *Blob) First(k SectionKind) (int, bool) {
	for j, e := range b.entries {
		if e.Kind == k {
			return j, true
		}
	}
	return 0, false
}
