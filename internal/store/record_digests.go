package store

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Record digests: every record a project's store holds,
// each digested so that two builds, or two runs, whose records state the same facts give the same digest.
// Repeatability is answers, not bytes. What a build's code version moves without moving what a record says is left
// out or replaced:
//   - a blob's header (its stamps carry code versions: its language's and derive's, codeversion) is not digested,
//     only its directory's kind, flags, file and key and its sections, and a stamp a record repeats is replaced by
//     its field's name;
//   - a blob's address (sha256 of its bytes, header included) where a record names it is replaced by the named
//     blob's own record digest, so a reference is equal when what it names is;
//   - a stand-in the caller gives (a run's unit keys, which hash the code version of their step, by the step and
//     name of their unit) replaces those 32 bytes the same way;
//   - a named record's code-version suffix (below.<16 bytes of hex>) is dropped from its name;
//   - a blob held whole in a section (a unit output in its pack) is digested as a blob, so its header and its
//     directory's checksums do not enter.
// A typed record (typedSections) is digested by its fields, as values: a string by its text (never its index in
// the record's pool, which moves with every string added before it), a counter by its label, a 32-byte value as
// above. Its fields that are no fact are left out by name (varyingCounters, the size record's flate column), and
// the rows a run fills nondeterministically are digested apart as known unstable, each with its filed issue
// (KnownUnstable). Any other byte is digested as stored: a record that differs between two runs of the same build
// is a determinism finding, never noise to filter.

// RecordDigests are the digests of every record of one project's store.
type RecordDigests struct {
	Sections []SectionDigest  // per blob kind and section kind, in that order
	Fields   []FieldDigest    // per field of a typed record (typedSections), by blob kind, section kind and field
	Named    []NamedDigest    // per named record of the generation, by name
	Outputs  []OutputDigest   // per row of the generation's unit-output table, in its order
	Unstable []UnstableDigest // per known-unstable record (KnownUnstable) the store holds rows of, by issue
}

// FieldDigest is one field of the typed records of one kind in the blobs of one kind, as SectionDigest: how many
// and the digest of their sorted digests.
type FieldDigest struct {
	Blob    Kind
	Section SectionKind
	Field   string
	Count   int
	Digest  [32]byte
}

// UnstableDigest is the rows of one known-unstable record (KnownUnstable) the typed records hold: how many and the
// digest of their sorted digests.
type UnstableDigest struct {
	Unstable Unstable
	Count    int
	Digest   [32]byte
}

// Unstable is a record a run fills nondeterministically: a unit's output (Unit, its step and name as the run's
// ledger gives them) and the coverage rows it reaches (labels starting with Coverage). Its filed issue names the
// cause; a digest keeps its rows apart, so a difference in them is reported as this record's and never as the
// coverage table's, and the entry is removed when the issue is fixed.
type Unstable struct {
	Issue    int
	Unit     string
	Coverage string
	Why      string
}

// KnownUnstable are the records a run fills nondeterministically, each with its issue.
var KnownUnstable = []Unstable{{Issue: 1796, Unit: "Link params",
	Coverage: "member calls on a parameter left open: a caller's parameter is open",
	Why:      "a parameter takes the open reason of the first open dependency its map's iteration order gives (the link parameter-class fixpoint)"}}

// varyingCounters are the counters a typed record's digest leaves out: each is no fact of the code. The flate
// counts are the compressed sizes of stored bytes that hold the code version of the build that wrote them (a blob's
// header stamps, and the address of a blob it names: a derived blob names its part, whose header is stamped), so
// two builds deriving the same facts count different sizes.
var varyingCounters = []run.Counter{run.CountDerivedFlate, run.CountLinkBlobFlate}

// typedSections are the records digested by their fields (typedDigest): those holding counters, the size record
// (its flate column: varyingCounters' reason), the derive across output (its reuse digests: typedWriter.value) and
// the manifest (its coverage table; its strings shift when one coverage label does).
var typedSections = map[SectionKind]func() any{
	SecManifest:      func() any { return new(ManifestRecord) },
	SecSizes:         func() any { return new(SizeRecord) },
	SecDerivedRecord: func() any { return new(DerivedRecord) },
	SecLinkOutput:    func() any { return new(LinkOutput) },
	SecCalls:         func() any { return new(CallsOutput) },
	SecNodesOutput:   func() any { return new(NodesOutput) },
	SecAccessors:     func() any { return new(AccessorOutput) },
	SecAcrossOutput:  func() any { return new(AcrossOutput) },
}

// SectionDigest is every section of one kind in the blobs of one kind: how many and the digest of their sorted
// digests (a multiset: the blobs' and sections' order and addresses do not enter it).
type SectionDigest struct {
	Blob    Kind
	Section SectionKind
	Count   int
	Digest  [32]byte
}

// NamedDigest is one named record of the generation, its name without its code-version suffix.
type NamedDigest struct {
	Name   string
	Digest [32]byte
}

// OutputDigest is one unit output the generation's unit-output table names: its step, its key and its bytes' digest.
type OutputDigest struct {
	Stage  model.Stage
	Key    run.Key
	Digest [32]byte
}

// DigestRecords digests every record of project's store: each blob, the named records of the generation at manifest
// and the unit outputs its table names. standIns replace those 32-byte values where a record holds them (see above).
// The store holds the one generation it is run on: every blob of the project is digested, so a store holding several
// generations digests their blobs together. The unit-output table and its packs are not reported as records of their
// own: they hold the unit outputs, each reported as its own (Outputs).
func (d Dir) DigestRecords(ctx context.Context, project string, manifest Addr, standIns map[[32]byte][32]byte) (*RecordDigests, error) {
	c := &recordCanon{d: d, project: project, stand: map[[32]byte][32]byte{}, memo: map[Addr][32]byte{},
		busy: map[Addr]bool{}, sections: map[secGroup][][32]byte{}, fields: map[fieldGroup][][32]byte{},
		unstable: map[int][][32]byte{}, filter: make([]uint64, 1<<(filterBits-6))}
	blobs, err := d.blobAddrs(project)
	if err != nil {
		return nil, err
	}
	if c.names, err = d.manifestNames(project, manifest); err != nil {
		return nil, err
	}
	c.blobs = make(map[Addr]bool, len(blobs))
	for _, a := range blobs {
		c.blobs[a] = true
		c.stand[a] = [32]byte{} // set: a blob's own digest, computed when first named
		c.mark(a)
	}
	if err := c.stamps(blobs); err != nil {
		return nil, err
	}
	for k, v := range standIns {
		if _, ok := c.stand[k]; ok {
			return nil, fmt.Errorf("stand-in %x is a blob address", k)
		}
		c.stand[k] = v
		c.mark(k)
	}
	for _, a := range blobs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := c.blob(a); err != nil {
			return nil, err
		}
	}
	out := &RecordDigests{}
	for g, ds := range c.sections {
		out.Sections = append(out.Sections, SectionDigest{Blob: g.blob, Section: g.section, Count: len(ds), Digest: multiset(ds)})
	}
	slices.SortFunc(out.Sections, func(a, b SectionDigest) int {
		return cmp.Or(cmp.Compare(a.Blob, b.Blob), cmp.Compare(a.Section, b.Section))
	})
	for g, ds := range c.fields {
		out.Fields = append(out.Fields, FieldDigest{Blob: g.blob, Section: g.section, Field: g.field, Count: len(ds), Digest: multiset(ds)})
	}
	slices.SortFunc(out.Fields, func(a, b FieldDigest) int {
		return cmp.Or(cmp.Compare(a.Blob, b.Blob), cmp.Compare(a.Section, b.Section), cmp.Compare(a.Field, b.Field))
	})
	for _, u := range KnownUnstable {
		if ds := c.unstable[u.Issue]; len(ds) > 0 {
			out.Unstable = append(out.Unstable, UnstableDigest{Unstable: u, Count: len(ds), Digest: multiset(ds)})
		}
	}
	names, err := d.Records(ctx, project, manifest)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		data, ok, err := d.Record(ctx, project, manifest, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("record %s listed and gone", name)
		}
		var dg [32]byte
		switch name {
		case UnitOutputsName, UnitSubOutputsName: // the units' outputs and the publication portions', each by its key
			outs, err := c.outputs(data)
			if err != nil {
				return nil, fmt.Errorf("record %s: %w", name, err)
			}
			out.Outputs = append(out.Outputs, outs...)
			continue
		case UnitHoldsName:
			held, err := decodeUnitHolds(data)
			if err != nil {
				return nil, err
			}
			ds := make([][32]byte, len(held))
			for i, a := range held {
				if ds[i], err = c.blob(a); err != nil {
					return nil, fmt.Errorf("record %s: %w", name, err)
				}
			}
			dg = multiset(ds)
		default:
			if dg, err = c.bytes(data, false); err != nil {
				return nil, fmt.Errorf("record %s: %w", name, err)
			}
		}
		out.Named = append(out.Named, NamedDigest{Name: unsuffixed(name), Digest: dg})
	}
	slices.SortFunc(out.Named, func(a, b NamedDigest) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// filterBits is the size of the first-bytes filter of the values replaced (2^24 bits, 2 MiB): an offset whose first
// three bytes no replaced value starts with is not looked up.
const filterBits = 24

type secGroup struct {
	blob    Kind
	section SectionKind
}

type fieldGroup struct {
	blob    Kind
	section SectionKind
	field   string
}

// recordCanon digests records with their replaced values (DigestRecords).
type recordCanon struct {
	d        Dir
	project  string
	blobs    map[Addr]bool
	stand    map[[32]byte][32]byte // the replaced values: blob addresses (filled as digested) and the caller's stand-ins
	memo     map[Addr][32]byte
	busy     map[Addr]bool // the blobs being digested: one naming itself through others is a cycle
	sections map[secGroup][][32]byte
	fields   map[fieldGroup][][32]byte
	unstable map[int][][32]byte // the known-unstable rows by issue (KnownUnstable)
	names    *Names             // the generation's names (its manifest's), a typed record is read by; nil: this code's
	filter   []uint64
}

// parse is Parse of a blob of the project's store, one of another layout bound to the names the store keeps for that
// layout (Dir.Names): a store is digested whatever layout wrote it ("Versions
// are the consumer's concern"), as a run reads it (UseNames). A layout whose names the store does not keep stays
// unbound: its sections give *UnboundError, naming the layout.
func (c *recordCanon) parse(data []byte) (*Blob, error) {
	b, err := Parse(data)
	if err != nil || !b.foreign || b.bound {
		return b, err
	}
	text, err := c.d.Names(b.Stamps.Layout)
	if errors.Is(err, ErrNotFound) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	n, err := parseNames(text)
	if err != nil {
		return nil, fmt.Errorf("the names of layout %x: %w", b.Stamps.Layout[:8], err)
	}
	b.names, b.bound = n, true
	return b, nil
}

func filterAt(b []byte) uint32 { return uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2]) }

func (c *recordCanon) mark(v [32]byte) {
	i := filterAt(v[:])
	c.filter[i>>6] |= 1 << (i & 63)
}

// stamps adds the code versions the blobs' headers carry (their shape, layout, language and derive stamps) as
// replaced values: a record repeating one (a derive output naming the derive version it was made by) holds the
// version, not what it says. Each stands in as its field and, for a language's, the language.
func (c *recordCanon) stamps(blobs []Addr) error {
	for _, a := range blobs {
		data, err := os.ReadFile(c.d.blobPath(c.project, a))
		if err != nil {
			return fmt.Errorf("reading blob %s: %w", a, err)
		}
		if len(data) < len(magic) || [8]byte(data[:8]) != magic {
			continue
		}
		b, err := c.parse(data)
		if err != nil {
			return fmt.Errorf("blob %s: %w", a, err)
		}
		for _, v := range append(b.writtenVersions(), namedStamp{"layout", b.Stamps.Layout}) {
			if v.v == ([32]byte{}) || c.blobs[Addr(v.v)] {
				continue
			}
			c.stand[v.v] = sha256.Sum256([]byte("stamp\x00" + v.field))
			c.mark(v.v)
		}
	}
	return nil
}

// blob is the digest of the stored blob at a, digesting it (and its sections into their groups) on first use.
func (c *recordCanon) blob(a Addr) ([32]byte, error) {
	if dg, ok := c.memo[a]; ok {
		return dg, nil
	}
	if !c.blobs[a] {
		return [32]byte{}, fmt.Errorf("%w: blob %s is named and not stored", ErrNotFound, a)
	}
	if c.busy[a] {
		return [32]byte{}, corrupt("blob %s names itself", a)
	}
	c.busy[a] = true
	data, err := os.ReadFile(c.d.blobPath(c.project, a))
	if err != nil {
		return [32]byte{}, fmt.Errorf("reading blob %s: %w", a, err)
	}
	dg, err := c.bytes(data, true)
	if err != nil {
		return [32]byte{}, fmt.Errorf("blob %s: %w", a, err)
	}
	delete(c.busy, a)
	c.memo[a], c.stand[a] = dg, dg
	return dg, nil
}

// bytes digests a record's bytes: a blob by its directory and sections (each section's digest added to its group
// when grouped, a stored blob's), anything else whole.
func (c *recordCanon) bytes(data []byte, grouped bool) ([32]byte, error) {
	h := sha256.New()
	if len(data) < len(magic) || [8]byte(data[:8]) != magic {
		h.Write([]byte("raw\x00"))
		if err := c.write(h, data); err != nil {
			return [32]byte{}, err
		}
		return [32]byte(h.Sum(nil)), nil
	}
	b, err := c.parse(data)
	if err != nil {
		return [32]byte{}, err
	}
	h.Write([]byte{'b', 'l', 'o', 'b', 0, byte(b.Kind)})
	for i, e := range b.entries {
		s, err := b.section(i)
		if err != nil {
			return [32]byte{}, err
		}
		sh := sha256.New()
		var head [12]byte
		binary.LittleEndian.PutUint16(head[0:], uint16(e.Kind))
		binary.LittleEndian.PutUint16(head[2:], e.Flags)
		binary.LittleEndian.PutUint32(head[4:], e.File)
		binary.LittleEndian.PutUint32(head[8:], e.Key)
		sh.Write(head[:])
		if len(s) >= len(magic) && [8]byte(s[:8]) == magic { // a blob held whole (a unit output in its pack)
			nd, err := c.bytes(s, false)
			if err != nil {
				return [32]byte{}, fmt.Errorf("section %d: %w", i, err)
			}
			sh.Write(nd[:])
		} else if typed, ok := typedSections[e.Kind]; ok {
			if err := c.typedDigest(sh, b, i, typed(), grouped); err != nil {
				return [32]byte{}, fmt.Errorf("section %d: %w", i, err)
			}
		} else if err := c.write(sh, s); err != nil {
			return [32]byte{}, fmt.Errorf("section %d: %w", i, err)
		}
		sd := [32]byte(sh.Sum(nil))
		h.Write(sd[:])
		if grouped && b.Kind != KindUnitOutputs { // a pack's sections are unit outputs, each reported as its own
			g := secGroup{blob: b.Kind, section: e.Kind}
			c.sections[g] = append(c.sections[g], sd)
		}
	}
	return [32]byte(h.Sum(nil)), nil
}

// write writes s to h with every replaced value in it written as its replacement.
func (c *recordCanon) write(h hash.Hash, s []byte) error {
	from := 0
	for i := 0; i+32 <= len(s); i++ {
		f := filterAt(s[i:])
		if c.filter[f>>6]&(1<<(f&63)) == 0 {
			continue
		}
		v := [32]byte(s[i : i+32])
		r, ok := c.stand[v]
		if !ok {
			continue
		}
		if c.blobs[Addr(v)] {
			var err error
			if r, err = c.blob(Addr(v)); err != nil {
				return err
			}
		}
		h.Write(s[from:i])
		h.Write(r[:])
		i += 31
		from = i + 1
	}
	h.Write(s[from:])
	return nil
}

// outputs digests the unit-output table's rows: each row's output.
func (c *recordCanon) outputs(data []byte) ([]OutputDigest, error) {
	rows, err := decodeUnitOutputs(data)
	if err != nil {
		return nil, err
	}
	out := make([]OutputDigest, 0, len(rows))
	for _, r := range rows {
		var dg [32]byte
		if r.section == wholeBlob {
			if dg, err = c.blob(r.blob); err != nil {
				return nil, err
			}
		} else {
			if dg, err = c.packed(r.blob, r.section); err != nil {
				return nil, err
			}
		}
		out = append(out, OutputDigest{Stage: r.stage, Key: r.key, Digest: dg})
	}
	return out, nil
}

// packed is the digest of section i of the unit-output pack at a: the output's bytes alone, digested as a record (an
// output that is a blob by its directory and sections).
func (c *recordCanon) packed(a Addr, i uint32) ([32]byte, error) {
	if _, err := c.blob(a); err != nil { // the pack is a stored blob: digested with the rest
		return [32]byte{}, err
	}
	data, err := os.ReadFile(c.d.blobPath(c.project, a))
	if err != nil {
		return [32]byte{}, fmt.Errorf("reading pack %s: %w", a, err)
	}
	b, err := c.parse(data)
	if err != nil {
		return [32]byte{}, err
	}
	s, err := b.section(int(i))
	if err != nil {
		return [32]byte{}, fmt.Errorf("pack %s: %w", a, err)
	}
	return c.bytes(s, false)
}

// multiset is the digest of digests taken as a multiset: sorted, then hashed.
func multiset(ds [][32]byte) [32]byte {
	s := slices.Clone(ds)
	slices.SortFunc(s, func(a, b [32]byte) int { return bytes.Compare(a[:], b[:]) })
	h := sha256.New()
	for _, d := range s {
		h.Write(d[:])
	}
	return [32]byte(h.Sum(nil))
}

// unsuffixed is a record name without its code-version suffix: the hex after its last dot (16 bytes: record names
// carry the leading half of their code's closure).
func unsuffixed(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return name
	}
	if b, err := hex.DecodeString(name[i+1:]); err == nil && len(b) == 16 {
		return name[:i]
	}
	return name
}

// blobAddrs are the addresses of every blob the project's store holds, sorted.
func (d Dir) blobAddrs(project string) ([]Addr, error) {
	var out []Addr
	root := filepath.Join(d.Root, project, "blob")
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		a, err := ParseAddr(e.Name())
		if err != nil {
			return fmt.Errorf("%s in the blob directory: %w", p, err)
		}
		out = append(out, a)
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("listing the blobs of %s: %w", project, err)
	}
	slices.SortFunc(out, func(a, b Addr) int { return bytes.Compare(a[:], b[:]) })
	return out, nil
}

// manifestNames are the names the generation at manifest states (its SecNames section): a typed record of a store
// another layout wrote is read by them. Nil when the manifest states none (this code's own layout).
func (d Dir) manifestNames(project string, manifest Addr) (*Names, error) {
	data, err := os.ReadFile(d.blobPath(project, manifest))
	if err != nil {
		return nil, fmt.Errorf("reading manifest %s: %w", manifest, err)
	}
	b, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("manifest %s: %w", manifest, err)
	}
	n, _, err := b.ownNames()
	if err != nil {
		return nil, fmt.Errorf("manifest %s: %w", manifest, err)
	}
	return n, nil
}

var (
	strIxType       = reflect.TypeFor[model.StrIx]()
	stringsType     = reflect.TypeFor[model.Strings]()
	counterRowsType = reflect.TypeFor[CounterRows]()
	coverageType    = reflect.TypeFor[CoverageTable]()
	unitCovType     = reflect.TypeFor[UnitCoverageTable]()
	sizeBlobsType   = reflect.TypeFor[SizeBlobRows]()
	lookupsType     = reflect.TypeFor[AcrossLookups]()
	nodeReadsType   = reflect.TypeFor[AcrossNodeReads]()
)

// typedDigest digests section i of b, a record of v's type, by its fields: each top-level field's digest into h and,
// when grouped (a stored blob's), into its field group. Strings are read through the record's own pool.
func (c *recordCanon) typedDigest(h hash.Hash, b *Blob, i int, v any, grouped bool) error {
	if b.names == nil && c.names != nil {
		b.names, b.bound = c.names, true
	}
	if err := b.View(i, b.entries[i].Kind, v); err != nil {
		return err
	}
	rv := reflect.ValueOf(v).Elem()
	var pool *model.Strings
	for f := 0; f < rv.NumField(); f++ {
		if rv.Field(f).Type() == stringsType {
			pool = rv.Field(f).Addr().Interface().(*model.Strings)
		}
	}
	w := typedWriter{c: c, pool: pool, grouped: grouped}
	for f := 0; f < rv.NumField(); f++ {
		if rv.Field(f).Type() == stringsType {
			continue
		}
		fh := sha256.New()
		if err := w.value(fh, rv.Field(f)); err != nil {
			return fmt.Errorf("field %s: %w", rv.Type().Field(f).Name, err)
		}
		fd := [32]byte(fh.Sum(nil))
		h.Write([]byte(rv.Type().Field(f).Name))
		h.Write(fd[:])
		if grouped {
			g := fieldGroup{blob: b.Kind, section: b.entries[i].Kind, field: rv.Type().Field(f).Name}
			c.fields[g] = append(c.fields[g], fd)
		}
	}
	return nil
}

// typedWriter writes a typed record's values (typedDigest).
type typedWriter struct {
	c       *recordCanon
	pool    *model.Strings
	grouped bool
}

func writeU64(h hash.Hash, n uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], n)
	h.Write(b[:])
}

func writeText(h hash.Hash, s string) {
	writeU64(h, uint64(len(s)))
	h.Write([]byte(s))
}

// text is string i of the record's pool; ok is false when the record has no pool or i is not in it (a sentinel).
func (w *typedWriter) text(i model.StrIx) (string, bool) {
	if w.pool == nil || int(i) >= w.pool.Len() {
		return "", false
	}
	return w.pool.At(i), true
}

func (w *typedWriter) writeStr(h hash.Hash, i model.StrIx) {
	if s, ok := w.text(i); ok {
		h.Write([]byte{1})
		writeText(h, s)
		return
	}
	h.Write([]byte{0})
	writeU64(h, uint64(i))
}

// value writes v: a string index as its text, a 32-byte value as write replaces it, a table of rows that are no fact
// (varyingCounters, the flate column) without them, a known-unstable coverage row into its issue's rows.
func (w *typedWriter) value(h hash.Hash, v reflect.Value) error {
	switch v.Type() {
	case strIxType:
		w.writeStr(h, v.Interface().(model.StrIx))
		return nil
	case stringsType:
		return nil
	case counterRowsType:
		return w.counters(h, v.Addr().Interface().(*CounterRows))
	case coverageType:
		t := v.Addr().Interface().(*CoverageTable)
		if len(t.Label) != len(t.Stage) || len(t.N) != len(t.Stage) {
			return corrupt("coverage columns differ")
		}
		return w.coverage(h, len(t.Stage), func(r int) (model.Stage, bool) { return t.Stage[r], true },
			func(r int) model.StrIx { return t.Label[r] }, func(r int) int64 { return t.N[r] },
			func(h hash.Hash, r int) { h.Write([]byte{byte(t.Stage[r])}) })
	case unitCovType:
		t := v.Addr().Interface().(*UnitCoverageTable)
		if len(t.Label) != len(t.Unit) || len(t.N) != len(t.Unit) {
			return corrupt("unit coverage columns differ")
		}
		return w.coverage(h, len(t.Unit), func(int) (model.Stage, bool) { return 0, false },
			func(r int) model.StrIx { return t.Label[r] }, func(r int) int64 { return t.N[r] },
			func(h hash.Hash, r int) { writeU64(h, uint64(t.Unit[r])) })
	case sizeBlobsType: // the flate column: varyingCounters' reason
		t := v.Addr().Interface().(*SizeBlobRows)
		return w.columns(h, t.Kind, t.Count, t.Raw, t.Max)
	// A derive across part's output holds, per catalogue lookup and per node portion it read, the digest of what it
	// read: the run reuses the output while each is what its source gives now. A catalogue rule's digest moves with
	// the rule's text (code) whether or not an answer does, and the facts made from it are the across blob's,
	// compared on their own; the digests are left out, the keys and the interfaces read are kept.
	case lookupsType:
		return w.columns(h, v.Addr().Interface().(*AcrossLookups).Key)
	case nodeReadsType:
		t := v.Addr().Interface().(*AcrossNodeReads)
		return w.columns(h, t.Pkg, t.Type)
	}
	switch v.Kind() {
	case reflect.Struct:
		for f := 0; f < v.NumField(); f++ {
			if err := w.value(h, v.Field(f)); err != nil {
				return err
			}
		}
	case reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 && v.Len() == 32 {
			var a [32]byte
			reflect.Copy(reflect.ValueOf(&a).Elem(), v)
			return w.c.write(h, a[:])
		}
		for j := 0; j < v.Len(); j++ {
			if err := w.value(h, v.Index(j)); err != nil {
				return err
			}
		}
	case reflect.Slice:
		writeU64(h, uint64(v.Len()))
		for j := 0; j < v.Len(); j++ {
			if err := w.value(h, v.Index(j)); err != nil {
				return err
			}
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		writeU64(h, uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		writeU64(h, v.Uint())
	case reflect.Bool:
		if v.Bool() {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
	case reflect.Float32, reflect.Float64:
		writeU64(h, math.Float64bits(v.Float()))
	case reflect.String:
		writeText(h, v.String())
	default:
		return fmt.Errorf("a stored %s is not digested", v.Type())
	}
	return nil
}

// columns writes the given columns of a table whose other columns are no fact.
func (w *typedWriter) columns(h hash.Hash, cols ...any) error {
	for _, col := range cols {
		if err := w.value(h, reflect.ValueOf(col)); err != nil {
			return err
		}
	}
	return nil
}

// counters writes counter rows as (label, count), without varyingCounters' rows.
func (w *typedWriter) counters(h hash.Hash, r *CounterRows) error {
	if len(r.Detail) != len(r.Counter) || len(r.N) != len(r.Counter) {
		return corrupt("counter columns differ")
	}
	n := 0
	for i, k := range r.Counter {
		if slices.Contains(varyingCounters, k) {
			continue
		}
		detail, ok := w.text(r.Detail[i])
		if !ok {
			return corrupt("counter row %d: detail %d", i, r.Detail[i])
		}
		writeText(h, k.Label(detail))
		writeU64(h, uint64(r.N[i]))
		n++
	}
	writeU64(h, uint64(n))
	return nil
}

// coverage writes a coverage table's rows (key writes a row's step or unit): without a varying counter's rows, and
// with a known-unstable row (KnownUnstable's Coverage) digested into its issue's rows instead.
func (w *typedWriter) coverage(h hash.Hash, rows int, stage func(int) (model.Stage, bool), label func(int) model.StrIx,
	count func(int) int64, key func(hash.Hash, int)) error {
	n := 0
	for r := 0; r < rows; r++ {
		text, ok := w.text(label(r))
		if !ok {
			return corrupt("coverage row %d: label %d", r, label(r))
		}
		if varyingRow(stage, r, text) {
			continue
		}
		into := h
		var issue int
		for _, u := range KnownUnstable {
			if u.Coverage != "" && strings.HasPrefix(text, u.Coverage) {
				issue = u.Issue
				into = sha256.New()
			}
		}
		key(into, r)
		writeText(into, text)
		writeU64(into, uint64(count(r)))
		if issue == 0 {
			n++
		} else if w.grouped {
			w.c.unstable[issue] = append(w.c.unstable[issue], [32]byte(into.Sum(nil)))
		}
	}
	writeU64(h, uint64(n))
	return nil
}

// varyingRow reports whether coverage row r (its label text) is a varying counter's: of the row's step, or, for a
// table without steps (a unit's), of the counter's own.
func varyingRow(stage func(int) (model.Stage, bool), r int, text string) bool {
	for _, k := range varyingCounters {
		st, ok := stage(r)
		if !ok {
			st = k.Stage()
		}
		if _, is := k.Counts(st, text); is {
			return true
		}
	}
	return false
}
