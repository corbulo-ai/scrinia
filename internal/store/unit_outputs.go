package store

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// A generation's unit-output table: every output its run's units settled to (run.Executor.EachOutput), by
// step and key, and the stored blob holding it, written as a named record of the generation before its pointer is
// published. A later run of the project reads its cache misses from it (BaseOutputs, run.Base): a pull request head
// reuses the main line's outputs whose inputs did not change, whatever the node-local cache still holds. An output
// that is a blob the store holds already (a part, an export, a derived part: the store's own address of it) is named
// by that blob; any other is packed, verbatim, as one section of a KindUnitOutputs pack (packs of at most
// capacity.PartBytes, the bytes one stored part may hold, so a pack is built in memory as a part is). Retention keeps
// the blobs a retained generation's table names (Dir.mark).

// UnitOutputsName is the record name of a generation's unit-output table.
const UnitOutputsName = "unit-outputs"

// wholeBlob is the section of a table row whose output is its blob itself.
const wholeBlob = ^uint32(0)

// unitOutput is one row of the table: the unit's step and key, the blob holding its output and the output's section
// there (wholeBlob: the blob is the output).
type unitOutput struct {
	stage   model.Stage
	key     run.Key
	blob    Addr
	section uint32
}

// unitOutputsMagic opens an encoded table; a row is the step (1 byte), the key, the blob and the section (little
// endian).
var unitOutputsMagic = []byte("okuo1\n")

const unitOutputRow = 1 + 32 + 32 + 4

func encodeUnitOutputs(rows []unitOutput) []byte {
	out := make([]byte, 0, len(unitOutputsMagic)+len(rows)*unitOutputRow)
	out = append(out, unitOutputsMagic...)
	for _, r := range rows {
		out = append(out, byte(r.stage))
		out = append(out, r.key[:]...)
		out = append(out, r.blob[:]...)
		out = binary.LittleEndian.AppendUint32(out, r.section)
	}
	return out
}

func decodeUnitOutputs(b []byte) ([]unitOutput, error) {
	if !bytes.HasPrefix(b, unitOutputsMagic) || (len(b)-len(unitOutputsMagic))%unitOutputRow != 0 {
		return nil, fmt.Errorf("%w: a unit-output table of %d bytes", ErrCorrupt, len(b))
	}
	b = b[len(unitOutputsMagic):]
	rows := make([]unitOutput, 0, len(b)/unitOutputRow)
	for ; len(b) > 0; b = b[unitOutputRow:] {
		var r unitOutput
		r.stage = model.Stage(b[0])
		copy(r.key[:], b[1:33])
		copy(r.blob[:], b[33:65])
		r.section = binary.LittleEndian.Uint32(b[65:69])
		rows = append(rows, r)
	}
	return rows, nil
}

// OutputTable writes a generation's unit-output table: Add each unit's output and AddSub each whole-generation unit's
// sub-unit's (a publication run's per-unit portion), then Finish under the generation's manifest. The two are written
// apart, in packs of their own: the sub-units' rows (UnitSubOutputsName) are read only from a repository's newest
// generation, and retention keeps their packs only while the generation is its repository's newest (Dir.mark), as it
// keeps its holds.
type OutputTable struct {
	src     Source
	project string
	base    *BaseOutputs
	limit   int
	units   tablePart
	subs    tablePart
	holds   map[Addr]bool // the blobs the outputs name that their reuse reads (Add's holds)
	// Packs and PackedBytes are the packs written and the bytes packed; Named the outputs named by a blob the store
	// held already; FromBase the outputs named by the base table's row; Superseded the base rows of a key whose output
	// this run wrote differently (a unit re-run past its key: Add); SubRows, SubPacks and SubPackedBytes are the
	// sub-units' share of them
	Packs, Named, FromBase, Superseded, SubRows, SubPacks int
	PackedBytes, SubPackedBytes                           int64
}

// tablePart is one of a table's two lists of rows (units', sub-units') with the pack being built for it.
type tablePart struct {
	rows    []unitOutput
	pack    *Builder
	pending []int // rows whose output is in the pack being built
	sub     bool
}

// NewOutputTable starts the unit-output table of a generation of project in src. base, when set, is the table the run
// read its cache misses from: an output it names is named by its row there, never stored again.
func NewOutputTable(src Source, project string, base *BaseOutputs) *OutputTable {
	return &OutputTable{src: src, project: project, base: base, holds: map[Addr]bool{}, limit: int(capacity.Constant(capacity.PartBytes)),
		subs: tablePart{sub: true}}
}

// Add records the output of the unit of step stage and key: by the base table's row when that row holds these very
// bytes (its blob is kept while a retained table names it), else by the blob the store holds of it, else packed. A
// key does not always name one output: a step whose reuse its Spec.Reuse decides beyond the key (link and derive
// across read the catalogue's rules outside it, checked against the digests their output recorded) re-runs a unit
// under the same key and writes another output, which the table names, never the base's. holds are the blobs the
// output names that its reuse reads (run.Spec.Holds): the generation keeps them while it is its repository's newest.
func (t *OutputTable) Add(ctx context.Context, stage model.Stage, key run.Key, output []byte, holds [][32]byte) error {
	for _, h := range holds {
		t.holds[Addr(h)] = true
	}
	return t.add(ctx, &t.units, stage, key, output)
}

// AddSub records the output of a whole-generation unit's sub-unit of step stage and key, as Add a unit's, in the
// sub-units' rows.
func (t *OutputTable) AddSub(ctx context.Context, stage model.Stage, key run.Key, output []byte) error {
	t.SubRows++
	return t.add(ctx, &t.subs, stage, key, output)
}

func (t *OutputTable) add(ctx context.Context, part *tablePart, stage model.Stage, key run.Key, output []byte) error {
	if t.base != nil {
		if r, ok := t.base.rows[run.StageKey{Stage: stage, Key: key}]; ok {
			prev, held, err := t.base.Output(stage, key)
			if err != nil {
				return err
			}
			if held && bytes.Equal(prev, output) {
				part.rows = append(part.rows, r)
				t.FromBase++
				return nil
			}
			t.Superseded++
		}
	}
	a := AddrOf(output)
	has, err := t.src.Has(ctx, t.project, a)
	if err != nil {
		return err
	}
	if has {
		part.rows = append(part.rows, unitOutput{stage: stage, key: key, blob: a, section: wholeBlob})
		t.Named++
		return nil
	}
	if part.pack != nil && len(part.pending) > 0 && int(part.pack.Len())+len(output) > t.limit {
		if err := t.flush(ctx, part); err != nil {
			return err
		}
	}
	if part.pack == nil {
		part.pack = NewBuilder(KindUnitOutputs, NewStamps(0))
	}
	section, err := u32(len(part.pending), "unit-output pack sections")
	if err != nil {
		return err
	}
	part.pack.AddRaw(Entry{Kind: SecUnitOutput, CRC: crc32.Checksum(output, castagnoli)}, output)
	part.rows = append(part.rows, unitOutput{stage: stage, key: key, section: section})
	part.pending = append(part.pending, len(part.rows)-1)
	t.PackedBytes += int64(len(output))
	if part.sub {
		t.SubPackedBytes += int64(len(output))
	}
	return nil
}

// flush stores the pack being built for part and names it in its rows.
func (t *OutputTable) flush(ctx context.Context, part *tablePart) error {
	if part.pack == nil {
		return nil
	}
	data, err := part.pack.Bytes()
	if err != nil {
		return err
	}
	a := AddrOf(data)
	if err := t.src.Put(ctx, t.project, a, bytes.NewReader(data)); err != nil {
		return err
	}
	for _, i := range part.pending {
		part.rows[i].blob = a
	}
	part.pack, part.pending = nil, nil
	t.Packs++
	if part.sub {
		t.SubPacks++
	}
	return nil
}

// Finish stores the last packs, the table, its sub-units' rows (UnitSubOutputsName, when it has any) and its holds
// (UnitHoldsName), named records of the generation whose manifest is at manifest. It returns the table's rows, the
// sub-units' included.
func (t *OutputTable) Finish(ctx context.Context, manifest Addr) (int, error) {
	for _, part := range []*tablePart{&t.units, &t.subs} {
		if err := t.flush(ctx, part); err != nil {
			return 0, err
		}
		slices.SortFunc(part.rows, func(a, b unitOutput) int {
			return cmp.Or(cmp.Compare(a.stage, b.stage), bytes.Compare(a.key[:], b.key[:]))
		})
	}
	if err := t.src.PutRecord(ctx, t.project, manifest, UnitOutputsName, encodeUnitOutputs(t.units.rows)); err != nil {
		return 0, err
	}
	if len(t.subs.rows) > 0 {
		if err := t.src.PutRecord(ctx, t.project, manifest, UnitSubOutputsName, encodeUnitOutputs(t.subs.rows)); err != nil {
			return 0, err
		}
	}
	held := make([]Addr, 0, len(t.holds))
	for a := range t.holds {
		held = append(held, a)
	}
	slices.SortFunc(held, func(a, b Addr) int { return bytes.Compare(a[:], b[:]) })
	return len(t.units.rows) + len(t.subs.rows), t.src.PutRecord(ctx, t.project, manifest, UnitHoldsName, encodeUnitHolds(held))
}

// Held is how many distinct blobs the table's outputs name that their reuse reads (the holds record's).
func (t *OutputTable) Held() int { return len(t.holds) }

// unitOutputBlobs are the blobs the unit-output table of the generation at manifest names (none when it has none);
// newest adds what only a repository's newest generation keeps: the blobs its sub-units' rows name
// (UnitSubOutputsName) and the blobs its outputs name that their reuse reads (UnitHoldsName).
func unitOutputBlobs(ctx context.Context, src Source, project string, manifest Addr, newest bool) ([]Addr, error) {
	names := []string{UnitOutputsName}
	if newest {
		names = append(names, UnitSubOutputsName)
	}
	var out []Addr
	for _, name := range names {
		data, ok, err := src.Record(ctx, project, manifest, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		rows, err := decodeUnitOutputs(data)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, r.blob)
		}
	}
	if !newest {
		return out, nil
	}
	data, ok, err := src.Record(ctx, project, manifest, UnitHoldsName)
	if err != nil || !ok {
		return out, err
	}
	held, err := decodeUnitHolds(data)
	if err != nil {
		return nil, err
	}
	return append(out, held...), nil
}

// UnitSubOutputsName is the record name of a generation's rows of its whole-generation units' sub-units (the
// publication runs' per-unit portions: run.Executor.EachSubOutput), the outputs a pull request head indexed with no
// cache of its base reads from the main line's newest generation instead of redoing them. Only a main-line
// generation writes it, and retention keeps the packs it names only while the generation is its repository's newest or
// a reader holds it (Dir.mark), so a repository keeps one generation's: a head's base is always its main line's newest.
const UnitSubOutputsName = "unit-sub-outputs"

// UnitHoldsName is the record name of the blobs a generation's unit outputs name beyond their own bytes that a later
// run's reuse of them reads (run.Spec.Holds: a link scan's scan, a link unit's portions). No manifest names them, so
// without it a sweep deletes them and every such unit of the next run runs again under an unchanged key. Retention
// keeps them for the newest generation of each repository and for a generation a reader holds, never for an older
// one (Dir.mark).
const UnitHoldsName = "unit-output-holds"

// unitHoldsMagic opens an encoded holds record: the addresses, sorted and distinct, 32 bytes each.
var unitHoldsMagic = []byte("okuh1\n")

func encodeUnitHolds(as []Addr) []byte {
	out := make([]byte, 0, len(unitHoldsMagic)+len(as)*len(Addr{}))
	out = append(out, unitHoldsMagic...)
	for _, a := range as {
		out = append(out, a[:]...)
	}
	return out
}

func decodeUnitHolds(b []byte) ([]Addr, error) {
	if !bytes.HasPrefix(b, unitHoldsMagic) || (len(b)-len(unitHoldsMagic))%len(Addr{}) != 0 {
		return nil, fmt.Errorf("%w: a unit-output holds record of %d bytes", ErrCorrupt, len(b))
	}
	b = b[len(unitHoldsMagic):]
	out := make([]Addr, 0, len(b)/len(Addr{}))
	for ; len(b) > 0; b = b[len(Addr{}):] {
		out = append(out, Addr(b[:len(Addr{})]))
	}
	return out, nil
}

// BaseOutputs is an earlier generation's unit-output table read as a run's base (run.Base): the output of a step and
// key the run cache does not hold. A blob it names that is gone (retention dropped the generation since) is no
// output: the unit runs, and Gone counts it. Each blob is opened once, outside the table's lock: the run's units read
// their outputs concurrently, at its width, rather than one open after another behind one lock. A pack is
// read in one sequential pass when it is opened (Mapped.ReadAhead), so the outputs read out of it after, in any order,
// are resident: one read per pack, not a page fault per output (on a node whose page cache does not hold the base's
// packs, a step's thousands of outputs read one fault at a time cost about as much as recomputing them).
type BaseOutputs struct {
	src     Source
	project string
	Pointer Pointer
	rows    map[run.StageKey]unitOutput
	mu      sync.Mutex
	open    map[Addr]*openBlob
	gone    int64
	// packReads and packBytes are the packs read in one pass and their bytes (ReadAhead)
	packReads, packBytes atomic.Int64
}

// openBlob is a blob of the table opened once for every output it holds: its first reader opens it, the others wait
// for that open.
type openBlob struct {
	once sync.Once
	m    *Mapped
	err  error
}

// OpenBaseOutputs reads the unit-output table of repository's latest generation of project, whatever layout wrote
// it: an output of another layout is read by its layout's names (UseNames). It returns nil and why when there is none
// to read: no generation, or one published with no table.
func OpenBaseOutputs(ctx context.Context, src Source, project, repository string) (*BaseOutputs, string, error) {
	ps, err := src.Pointers(ctx, project, repository)
	if err != nil {
		return nil, "", err
	}
	if len(ps) == 0 {
		return nil, "no generation of " + repository, nil
	}
	p := ps[len(ps)-1]
	ma, err := ParseAddr(p.Manifest)
	if err != nil {
		return nil, "", err
	}
	data, ok, err := src.Record(ctx, project, ma, UnitOutputsName)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, fmt.Sprintf("%s generation %d has no unit-output table", repository, p.Generation), nil
	}
	rows, err := decodeUnitOutputs(data)
	if err != nil {
		return nil, "", err
	}
	// the sub-units' rows, read from the newest generation alone (the one retention keeps their packs for)
	if data, ok, err := src.Record(ctx, project, ma, UnitSubOutputsName); err != nil {
		return nil, "", err
	} else if ok {
		subs, err := decodeUnitOutputs(data)
		if err != nil {
			return nil, "", err
		}
		rows = append(rows, subs...)
	}
	b := &BaseOutputs{src: src, project: project, Pointer: p, rows: make(map[run.StageKey]unitOutput, len(rows)), open: map[Addr]*openBlob{}}
	for _, r := range rows {
		b.rows[run.StageKey{Stage: r.stage, Key: r.key}] = r
	}
	return b, "", nil
}

// Output is the output of the unit of step stage and key (run.Base): a copy, so the run cache holds its own.
func (b *BaseOutputs) Output(stage model.Stage, key run.Key) (output []byte, ok bool, err error) {
	r, ok := b.rows[run.StageKey{Stage: stage, Key: key}]
	if !ok {
		return nil, false, nil
	}
	b.mu.Lock()
	if b.open == nil {
		b.mu.Unlock()
		return nil, false, errors.New("the base generation's unit outputs are closed")
	}
	ob, ok := b.open[r.blob]
	if !ok {
		ob = &openBlob{}
		b.open[r.blob] = ob
	}
	b.mu.Unlock()
	ob.once.Do(func() {
		if ob.m, ob.err = b.src.Open(context.Background(), b.project, r.blob); ob.err != nil || r.section == wholeBlob {
			return // a blob that is the output is read whole, in one pass, by its copy below
		}
		var n int64
		if n, ob.err = ob.m.ReadAhead(); ob.err == nil {
			b.packReads.Add(1)
			b.packBytes.Add(n)
		}
	})
	if errors.Is(ob.err, ErrNotFound) {
		b.mu.Lock()
		b.gone++
		b.mu.Unlock()
		return nil, false, nil
	}
	if ob.err != nil {
		return nil, false, ob.err
	}
	if r.section == wholeBlob {
		return bytes.Clone(ob.m.Bytes()), true, nil
	}
	// a pack's sections are outputs as written (raw blobs), no table set: they are read whatever layout wrote the pack
	s, err := ob.m.section(int(r.section))
	if err != nil {
		return nil, false, err
	}
	return bytes.Clone(s), true, nil
}

// PackReads is how many packs the run read, each in one pass, and their bytes.
func (b *BaseOutputs) PackReads() (packs, read int64) { return b.packReads.Load(), b.packBytes.Load() }

// Gone is how many outputs the table named whose blob the store no longer holds.
func (b *BaseOutputs) Gone() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.gone
}

// Close unmaps the blobs read.
func (b *BaseOutputs) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var errs []error
	for _, ob := range b.open {
		ob.once.Do(func() {}) // an open in flight ends first: Close is called once the run's units have settled
		if ob.m != nil {
			errs = append(errs, ob.m.Close())
		}
	}
	b.open = nil
	return errors.Join(errs...)
}
