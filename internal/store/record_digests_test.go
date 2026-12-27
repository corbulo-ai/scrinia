package store

import (
	"context"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// digestBuild is what one build (or one run) stores of one checkout in the stores of these tests: its code version
// (the stamps, the record suffix and the unit keys hash it), the derived facts it makes, the flate size it counts
// (a size of bytes holding its code version: varyingCounters) and the open reasons a nondeterministic unit gave its
// parameters (KnownUnstable), by count.
type digestBuild struct {
	version string
	facts   string
	flate   int64
	open    map[string]int64
}

// rawBlob is a blob of kind with stamps from version and the given sections (kind, bytes).
func rawBlob(t *testing.T, kind Kind, version string, sections ...any) []byte {
	t.Helper()
	b := NewBuilder(kind, digestStamps(version))
	for i := 0; i < len(sections); i += 2 {
		data := sections[i+1].([]byte)
		b.AddRaw(Entry{Kind: sections[i].(SectionKind), CRC: crc32.Checksum(data, castagnoli)}, data)
	}
	out, err := b.Bytes()
	require.NoError(t, err)
	return out
}

func digestStamps(version string) Stamps {
	st := NewStamps(1)
	if l, ok := digestLayouts[version]; ok {
		st.Layout = l
	}
	return st
}

// digestLayouts are the versions whose blobs another layout wrote (by this code's names, kept in the store under
// that layout: writeDigestStore), by that layout.
var digestLayouts = map[string][32]byte{"other layout": {9}}

// typedBlob is a blob of kind with stamps from version holding one typed record v in a section of kind sec.
func typedBlob(t *testing.T, kind Kind, version string, sec SectionKind, v any) []byte {
	t.Helper()
	b := NewBuilder(kind, digestStamps(version))
	require.NoError(t, b.Add(sec, 0, 0, v))
	out, err := b.Bytes()
	require.NoError(t, err)
	return out
}

// openLabel is a coverage label of the link params unit's open reasons (KnownUnstable).
func openLabel(why string) string { return "member calls on a parameter left open: " + why }

// writeDigestStore writes one generation as build b stores it: a body part, its derived blob (naming the part), a
// unit-output pack holding the translate unit's output (a blob naming the part), a derive part's record (naming the
// derived blob, with its counters) and a publish unit's size record, the unit-output table (translate, the derive
// record and publish: packed; derive: the derived blob), a below record naming the part, and the manifest (naming
// the part and the derived blob, with coverage rows). It returns the store, the manifest and the stand-ins of the
// unit keys.
func writeDigestStore(t *testing.T, b digestBuild) (Dir, Addr, map[[32]byte][32]byte) {
	t.Helper()
	d := Dir{Root: t.TempDir()}
	put := func(data []byte) Addr {
		a := AddrOf(data)
		p := d.blobPath("p", a)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, data, 0o644))
		return a
	}
	if l, ok := digestLayouts[b.version]; ok {
		require.NoError(t, os.MkdirAll(filepath.Dir(d.namesPath(l)), 0o755))
		require.NoError(t, os.WriteFile(d.namesPath(l), ownNames, 0o644))
	}
	part := put(rawBlob(t, KindBody, b.version, SecBody, []byte("body of f")))
	derived := put(rawBlob(t, KindDerived, b.version, SecDerivedOf, part[:], SecDerived, []byte(b.facts)))
	translated := rawBlob(t, KindFragment, b.version, SecPublish, append([]byte("translate output naming "), part[:]...))
	keyT, keyD := run.KeyOf([]byte("translate"), []byte(b.version)), run.KeyOf([]byte("derive"), []byte(b.version))
	keyR, keyP := run.KeyOf([]byte("derive record"), []byte(b.version)), run.KeyOf([]byte("publish"), []byte(b.version))
	counts := run.Counts{}
	counts.Add(run.CountDerivedBytes, "", 100)
	counts.Add(run.CountDerivedFlate, "", b.flate)
	rec := &DerivedRecord{Head: DerivedRef{Addr: derived, Key: Addr(keyD)}}
	var err error
	rec.Counts, err = CounterRowsOf(counts, model.NewInterner(&rec.Strings))
	require.NoError(t, err)
	derivedRec := typedBlob(t, KindFragment, b.version, SecDerivedRecord, rec)
	sizes := typedBlob(t, KindFragment, b.version, SecSizes, &SizeRecord{Blobs: SizeBlobRows{Kind: []Kind{KindDerived},
		Count: []uint64{1}, Raw: []uint64{100}, Flate: []uint64{uint64(b.flate)}, Max: []uint64{100}}})
	pack := put(rawBlob(t, KindUnitOutputs, "", SecUnitOutput, translated, SecUnitOutput, derivedRec, SecUnitOutput, sizes))
	m := &ManifestRecord{Parts: PartTable{Addr: []Addr{part}, Size: []uint64{9}, Unit: []uint32{0}, Derived: []Addr{derived}}}
	in := model.NewInterner(&m.Strings)
	m.Head.Project, m.Head.Repository, m.Head.Commit = in.Intern("p"), in.Intern("r"), in.Intern("c")
	cover := func(st model.Stage, label string, n int64) {
		m.Coverage.Stage, m.Coverage.Label, m.Coverage.N = append(m.Coverage.Stage, st), append(m.Coverage.Label, in.Intern(label)), append(m.Coverage.N, n)
	}
	whys := slices.Sorted(maps.Keys(b.open))
	for _, why := range whys { // interned before the other labels: those move with them
		cover(model.StageLink, openLabel(why), b.open[why])
	}
	cover(model.StageLink, openLabel("no caller"), 3)
	cover(model.StageDerive, run.CountDerivedFlate.Label(""), b.flate)
	cover(model.StageDerive, run.CountDerivedBytes.Label(""), 100)
	manifest := put(typedBlob(t, KindManifest, b.version, SecManifest, m))
	rows := []unitOutput{{stage: model.StageTranslate, key: keyT, blob: pack, section: 0},
		{stage: model.StageDerive, key: keyD, blob: derived, section: wholeBlob},
		{stage: model.StageDerive, key: keyR, blob: pack, section: 1},
		{stage: model.StagePublish, key: keyP, blob: pack, section: 2}}
	rd := d.recordDir("p", manifest)
	require.NoError(t, os.MkdirAll(rd, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(rd, UnitOutputsName), encodeUnitOutputs(rows), 0o644))
	suffix := fmt.Sprintf("%x", sha256.Sum256([]byte(b.version)))[:32]
	below := rawBlob(t, KindGenBelow, b.version, SecPublish, append([]byte("below naming "), part[:]...))
	require.NoError(t, os.WriteFile(filepath.Join(rd, "below."+suffix), below, 0o644))
	standIns := map[[32]byte][32]byte{}
	for k, name := range map[run.Key]string{keyT: "Translate f", keyD: "Derive f#0", keyR: "Derive record f#0", keyP: "Publish f"} {
		standIns[[32]byte(k)] = sha256.Sum256([]byte("unit " + name))
	}
	return d, manifest, standIns
}

// unitLine is the name digestLines gives the output of the unit the stand-in of name stands for.
func unitLine(stage model.Stage, name string) string {
	return fmt.Sprintf("unit %s %x", stage, sha256.Sum256([]byte("unit "+name)))
}

// digestLines are a store's record digests by name, unit outputs named by their key's stand-in.
func digestLines(t *testing.T, b digestBuild) map[string][32]byte {
	t.Helper()
	d, manifest, standIns := writeDigestStore(t, b)
	ds, err := d.DigestRecords(context.Background(), "p", manifest, standIns)
	require.NoError(t, err)
	out := map[string][32]byte{}
	for _, s := range ds.Sections {
		out[fmt.Sprintf("section %s/%d", s.Blob, s.Section)] = s.Digest
	}
	for _, f := range ds.Fields {
		out[fmt.Sprintf("field %s/%d.%s", f.Blob, f.Section, f.Field)] = f.Digest
	}
	for _, n := range ds.Named {
		out["named "+n.Name] = n.Digest
	}
	for _, o := range ds.Outputs {
		out[fmt.Sprintf("unit %s %x", o.Stage, standIns[[32]byte(o.Key)])] = o.Digest
	}
	for _, u := range ds.Unstable {
		out[fmt.Sprintf("unstable #%d", u.Unstable.Issue)] = u.Digest
	}
	return out
}

// differing are the names whose digest differs between a and b (or that one lacks).
func differing(a, b map[string][32]byte) []string {
	var out []string
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			out = append(out, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// TestDigestRecords_codeVersionAlone: two builds storing the same facts under different code versions (stamps, blob
// addresses, unit keys, record suffixes all differ) digest every record the same.
func TestDigestRecords_codeVersionAlone(t *testing.T) {
	a := digestLines(t, digestBuild{version: "main", facts: "facts of f", flate: 40})
	b := digestLines(t, digestBuild{version: "branch", facts: "facts of f", flate: 40})
	for _, k := range []string{fmt.Sprintf("section manifest/%d", SecManifest), fmt.Sprintf("field manifest/%d.Coverage", SecManifest),
		"named below", unitLine(model.StageDerive, "Derive record f#0"), unitLine(model.StagePublish, "Publish f")} {
		require.Contains(t, a, k)
	}
	require.NotContains(t, a, "named "+UnitOutputsName) // its rows are the unit lines
	require.Empty(t, differing(a, b))
}

// TestDigestRecords_anotherLayout: a store another layout wrote (the base build of a record-equality run, after a
// layout change) is digested by the names the store keeps for that layout, and its records digest as this code's
// do. Before, its typed sections were read unbound and the digest failed (*UnboundError).
func TestDigestRecords_anotherLayout(t *testing.T) {
	a := digestLines(t, digestBuild{version: "main", facts: "facts of f", flate: 40})
	b := digestLines(t, digestBuild{version: "other layout", facts: "facts of f", flate: 40})
	require.Empty(t, differing(a, b))
}

// TestDigestRecords_firesOnPlantedDifference: a build whose one derived record differs (under another code version)
// is reported at exactly that record: its section group and its unit's output, and the records that name it (the
// derive part's record and the manifest's part table, so the manifest); the body part, the translate output, the
// publish output, the below record and the manifest's other fields are equal.
func TestDigestRecords_firesOnPlantedDifference(t *testing.T) {
	a := digestLines(t, digestBuild{version: "main", facts: "facts of f", flate: 40})
	b := digestLines(t, digestBuild{version: "branch", facts: "other facts of f", flate: 40})
	require.ElementsMatch(t, []string{
		fmt.Sprintf("section derived/%d", SecDerived),       // the planted record
		unitLine(model.StageDerive, "Derive f#0"),           // its unit's output
		unitLine(model.StageDerive, "Derive record f#0"),    // the derive part's record names the derived blob
		fmt.Sprintf("field manifest/%d.Parts", SecManifest), // the manifest's part table names it
		fmt.Sprintf("section manifest/%d", SecManifest),     // so the manifest
	}, differing(a, b))
}

// TestDigestRecords_sizesAreNoFact: two builds whose records differ only in the flate sizes they count (a derive
// part's counter, a publish unit's size record, the manifest's coverage row of that counter: compressed bytes that
// hold the build's code version) digest every record the same.
func TestDigestRecords_sizesAreNoFact(t *testing.T) {
	a := digestLines(t, digestBuild{version: "main", facts: "facts of f", flate: 40})
	b := digestLines(t, digestBuild{version: "branch", facts: "facts of f", flate: 41})
	require.Empty(t, differing(a, b))
}

// TestDigestRecords_unstableRowsApart: two runs whose known-unstable coverage rows differ (the same open parameters
// under other reasons: one label fewer, so every label interned after it has another index in the manifest's pool)
// differ in that known-unstable record alone; the manifest, its coverage table and every other record are equal.
func TestDigestRecords_unstableRowsApart(t *testing.T) {
	nested := "a caller's parameter is open (a caller's parameter is open (no caller))"
	a := digestLines(t, digestBuild{version: "main", facts: "facts of f", flate: 40,
		open: map[string]int64{"a caller's parameter is open (no caller)": 12, nested: 1}})
	b := digestLines(t, digestBuild{version: "main", facts: "facts of f", flate: 40,
		open: map[string]int64{"a caller's parameter is open (no caller)": 13}})
	require.Equal(t, []string{fmt.Sprintf("unstable #%d", KnownUnstable[0].Issue)}, differing(a, b))
}

// TestDigestRecords_reuseDigestsAreNoFact: two derive across outputs whose catalogue-lookup and node-read digests
// differ (a rule's text moved, its answers did not) digest the same; one whose lookup keys differ does not.
func TestDigestRecords_reuseDigestsAreNoFact(t *testing.T) {
	digest := func(key, dg byte) [32]byte {
		o := &AcrossOutput{Lookups: AcrossLookups{Key: []model.KeyHash{{key}}, Digest: []model.KeyHash{{dg}}}}
		in := model.NewInterner(&o.Strings)
		o.Nodes = AcrossNodeReads{Pkg: []model.StrIx{in.Intern("p")}, Type: []model.StrIx{in.Intern("I")}, Digest: []model.KeyHash{{dg}}}
		b, err := Parse(typedBlob(t, KindFragment, "v", SecAcrossOutput, o))
		require.NoError(t, err)
		c := &recordCanon{stand: map[[32]byte][32]byte{}, filter: make([]uint64, 1<<(filterBits-6))}
		h := sha256.New()
		require.NoError(t, c.typedDigest(h, b, 0, new(AcrossOutput), false))
		return [32]byte(h.Sum(nil))
	}
	require.Equal(t, digest(1, 1), digest(1, 2))
	require.NotEqual(t, digest(1, 1), digest(2, 1))
}
