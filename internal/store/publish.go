package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Publication is one run's publishing context.
type Publication struct {
	Source     Source
	Project    string
	Repository string
	Commit     string
	// Base is the repository whose latest generation's unit-output table the run reads the outputs its cache does
	// not hold from (BaseOutputs); "" reads none
	Base string
}

// UnitOutput is one build unit's resolve output: a KindTypes blob holding a SecPublish section.
type UnitOutput struct {
	Name   string
	Output []byte
}

// Unit is a build unit's publication record, read from its resolve output.
type Unit struct {
	Name    string
	key     uint32 // the key of its SecPublish and SecLink sections in its resolve output (several units may share one)
	Rec     UnitRecord
	blob    *Blob
	derived []DerivedRef // per part: its derived blob
	across  []BlobRef    // per part: its across blob (zero when absent)
}

// Surface views the unit's type surface (section SecLink of its resolve output); ok is false when it has none.
func (u Unit) Surface() (*model.TypeSurface, bool, error) {
	i, ok := u.blob.Find(SecLink, 0, u.key)
	if !ok {
		return nil, false, nil
	}
	var s model.TypeSurface
	if err := u.blob.View(i, SecLink, &s); err != nil {
		return nil, false, fmt.Errorf("%s: %w", u.Name, err)
	}
	return &s, true, nil
}

// Identity is the unit's (import path, configuration, variant, directory).
func (u Unit) Identity() (path, config, variant, dir string) {
	return u.str(u.Rec.Head.ImportPath), u.str(u.Rec.Head.Config), u.str(u.Rec.Head.Variant), u.str(u.Rec.Head.Dir)
}

// SurfaceBytes is the raw section of the unit's surface, for keys (nil when it has none).
func (u Unit) SurfaceBytes() ([]byte, error) {
	i, ok := u.blob.Find(SecLink, 0, u.key)
	if !ok {
		return nil, nil
	}
	return u.blob.Section(i)
}

// published is a unit ready to publish.
type published = Unit

// ReadUnits reads the publication records of resolve outputs (units without one, a failed resolve, are
// skipped), checked and sorted by import path, configuration and variant.
func ReadUnits(units []UnitOutput) ([]Unit, error) {
	var recs []Unit
	for _, u := range units {
		b, err := Parse(u.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", u.Name, err)
		}
		// A resolve output publishes one build unit per SecPublish section, keyed as its SecLink section: most hold
		// one; a TypeScript resolve unit (an import cycle) one per owned file (D4), each named by its own head.
		var at []int
		for i, e := range b.Entries() {
			if e.Kind == SecPublish {
				at = append(at, i)
			}
		}
		for _, i := range at {
			p := Unit{Name: u.Name, key: b.Entries()[i].Key, blob: b}
			if err := b.View(i, SecPublish, &p.Rec); err != nil {
				return nil, fmt.Errorf("%s: %w", u.Name, err)
			}
			if err := checkRecord(&p.Rec); err != nil {
				return nil, fmt.Errorf("%s: %w", u.Name, err)
			}
			if len(at) > 1 {
				p.Name = p.str(p.Rec.Head.ImportPath) + " [" + p.str(p.Rec.Head.Config) + "]"
			}
			recs = append(recs, p)
		}
	}
	sort.Slice(recs, func(i, j int) bool { return unitLess(recs[i], recs[j]) })
	return recs, nil
}

func (u Unit) str(i model.StrIx) string { return u.Rec.Strings.At(i) }

// optStr is u.str(i), "" for NoStr.
func (u Unit) optStr(i model.StrIx) string {
	if i == model.NoStr {
		return ""
	}
	return u.str(i)
}

// Step plans the Publish step: one unit per build unit putting its parts into the source,
// then one generation unit merging the directories and writing the manifest. Units without a publication record
// are skipped (a failed resolve unit). The pointer is written by Commit after the step, last.
// derived gives each unit's derived blobs, one per part, and links what the Link step left, both in recs order;
// modules are the languages' module portions; census is every row of the census, in path order: the
// file table holds each, and the manifest records how many were indexed (for the next generation's guard);
// failures are every unit of the run that failed alone: the failure table holds each; langs names every language
// and format of the run: the language table holds them.
func (pb Publication) Step(recs []Unit, derived [][]DerivedRef, links *LinkResult, modules []*model.ModuleFacts, coverage []run.CoverageLine,
	census Census, failures []Failure, langs []LanguageName) (run.Step, error) {
	if len(derived) != len(recs) || len(links.Directory) != len(recs) || len(links.Links) != len(recs) || len(links.LinkShards) != len(recs) ||
		len(links.CallFwd) != len(recs) || len(links.CallRev) != len(recs) || len(links.Across) != len(recs) || len(links.AcrossAbsent) != len(recs) ||
		len(links.Aggregate) != len(recs) || len(links.AggregateAbsent) != len(recs) {
		return run.Step{}, fmt.Errorf("%d units but %d derived lists, %d directories, %d links", len(recs), len(derived),
			len(links.Directory), len(links.Links))
	}
	for i := range recs {
		recs[i].derived = derived[i]
		np := len(recs[i].Rec.Parts.Addr)
		if len(recs[i].derived) != np || len(links.LinkShards[i]) != np || len(links.Directory[i]) != np || len(links.Across[i]) != np ||
			len(links.AcrossAbsent[i]) != np {
			return run.Step{}, fmt.Errorf("%s: %d parts but %d derived blobs, %d links parts, %d directories, %d across blobs", recs[i].Name, np,
				len(recs[i].derived), len(links.LinkShards[i]), len(links.Directory[i]), len(links.Across[i]))
		}
		for k, r := range links.AcrossAbsent[i] {
			if (r == model.ReasonInvalid) == (links.Across[i][k].Addr == Addr{}) {
				return run.Step{}, fmt.Errorf("%s part %d: an across blob must exist exactly when its facts are not absent", recs[i].Name, k)
			}
		}
		if (links.AggregateAbsent[i] == model.ReasonInvalid) == (links.Aggregate[i] == Addr{}) {
			return run.Step{}, fmt.Errorf("%s: an aggregate portion must exist exactly when it is not absent", recs[i].Name)
		}
		recs[i].across = links.Across[i]
	}
	st := run.Step{Stage: model.StagePublish, Memory: capacity.ResolveMemory}
	for _, r := range recs {
		r := r
		var parts []byte
		var all []Addr
		if x := r.Rec.Export.Addr; x != (Addr{}) {
			parts, all = append(parts, x[:]...), append(all, x)
		}
		for k, a := range r.Rec.Parts.Addr {
			parts = append(append(append(parts, a[:]...), r.derived[k].Addr[:]...), r.across[k].Addr[:]...)
			all = append(all, a)
			if r.derived[k].Absent == model.ReasonInvalid {
				all = append(all, r.derived[k].Addr)
			}
			if x := r.across[k].Addr; x != (Addr{}) {
				all = append(all, x)
			}
		}
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitBuildUnit, Name: r.Name},
			Cost: capacity.Constant(capacity.PartBytes) * 2,
			Key:  func([]run.Result) (run.Key, error) { return run.KeyOf([]byte("put"), parts), nil },
			Work: func(ctx context.Context, u run.Unit, _ []run.Result) ([]byte, error) { return pb.put(ctx, u, r) },
			Reuse: func([]byte) (run.ReuseCheck, error) {
				ok, err := pb.hasAll(context.Background(), all...)
				return run.GoneUnless(ok, nil), err
			},
		})
	}
	deps := make([]int, len(recs))
	for i := range deps {
		deps[i] = i
	}
	st.Units = append(st.Units, run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: pb.Repository + "@" + pb.Commit},
		Deps: deps,
		Key: func(ds []run.Result) (run.Key, error) {
			parts := [][]byte{[]byte("generation"), []byte(pb.Project), []byte(pb.Repository), []byte(pb.Commit)}
			for _, c := range census.Files {
				parts = append(parts, []byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%d\x00%d\x00%d\x00%s", c.Path, c.Lang, c.Class, c.Skip, c.Size, c.Scope, c.ScopeEntry, c.Dialect)), c.Content[:])
			}
			parts = append(parts, census.Scope.Digest[:])
			for _, e := range census.Scope.Entries {
				parts = append(parts, []byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%d\x00%d", e.Repository, e.Pattern, e.Component, e.Kind, e.Origin, e.Refused)))
			}
			for _, a := range links.Addrs() {
				parts = append(parts, a[:])
			}
			for _, r := range recs {
				parts = append(parts, r.blob.Bytes())
				for _, d := range r.derived {
					parts = append(parts, d.Addr[:])
				}
			}
			for _, c := range coverage {
				parts = append(parts, []byte(fmt.Sprintf("%d %s %d", c.Stage, c.Label, c.N)))
			}
			for _, mf := range modules {
				parts = append(parts, fmt.Appendf(nil, "%v", *mf))
			}
			for _, f := range failures {
				parts = append(parts, f.keyText())
			}
			for _, l := range langs {
				parts = append(parts, fmt.Appendf(nil, "language %d %q %v %v", l.ID, l.Name, l.Profile, l.Dialects))
			}
			return run.KeyOf(parts...), nil
		},
		Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
			return pb.generation(ctx, recs, links, modules, coverage, census, failures, langs)
		},
		Reuse: func(out []byte) (run.ReuseCheck, error) {
			if len(out) != 32 {
				return run.StaleUnless(false), nil
			}
			ok, err := pb.hasAll(context.Background(), Addr(out))
			return run.GoneUnless(ok, nil), err
		},
	})
	return st, nil
}

func unitLess(a, b published) bool {
	ka := [4]string{a.str(a.Rec.Head.ImportPath), a.str(a.Rec.Head.Config), a.str(a.Rec.Head.Variant), a.str(a.Rec.Head.Dir)}
	kb := [4]string{b.str(b.Rec.Head.ImportPath), b.str(b.Rec.Head.Config), b.str(b.Rec.Head.Variant), b.str(b.Rec.Head.Dir)}
	for i := range ka {
		if ka[i] != kb[i] {
			return ka[i] < kb[i]
		}
	}
	return false
}

func (pb Publication) hasAll(ctx context.Context, as ...Addr) (bool, error) {
	for _, a := range as {
		ok, err := pb.Source.Has(ctx, pb.Project, a)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// put stores a unit's parts (fetching each from the run cache, where translate settled it) and returns the sizes
// of all of them.
func (pb Publication) put(ctx context.Context, u run.Unit, r published) ([]byte, error) {
	z := newSizer()
	if x := r.Rec.Export; x.Addr != (Addr{}) {
		if err := pb.putOne(ctx, u, z, r.Name, "export "+r.Name, x.Addr, x.Key, true); err != nil {
			return nil, err
		}
	}
	for k, a := range r.Rec.Parts.Addr {
		if err := pb.putOne(ctx, u, z, r.Name, fmt.Sprintf("%s#%d", r.Name, k), a, r.Rec.Parts.Key[k], false); err != nil {
			return nil, err
		}
		if d := r.derived[k]; d.Absent == model.ReasonInvalid { // a failed derive part has no blob
			if err := pb.putOne(ctx, u, z, r.Name, fmt.Sprintf("derived %s#%d", r.Name, k), d.Addr, d.Key, false); err != nil {
				return nil, err
			}
		}
		if x := r.across[k]; x.Addr != (Addr{}) { // a failed derive across part has no blob
			if err := pb.putOne(ctx, u, z, r.Name, fmt.Sprintf("across facts %s#%d", r.Name, k), x.Addr, x.Key, false); err != nil {
				return nil, err
			}
		}
	}
	out := NewBuilder(KindFragment, NewStamps(0))
	if err := out.Add(SecSizes, 0, 0, z.record()); err != nil {
		return nil, err
	}
	return out.Bytes()
}

// putOne stores one blob of a unit (fetching it back from the run cache, where it was settled as a Publish
// sub-unit, when the source lacks it) and counts its size, and whether this unit wrote it; a shared blob (export
// data, content-addressed across units) is never counted as written.
func (pb Publication) putOne(ctx context.Context, u run.Unit, z *sizer, unit, sub string, a, key Addr, shared bool) error {
	has, err := pb.Source.Has(ctx, pb.Project, a)
	if err != nil {
		return &run.ToolError{Err: err}
	}
	if has {
		m, err := pb.Source.Open(ctx, pb.Project, a)
		if err != nil {
			return err
		}
		err = z.blob(m.Blob)
		if cerr := m.Close(); err == nil {
			err = cerr
		}
		return err
	}
	data, err := Fetch(u, sub, key)
	if err != nil {
		return err
	}
	if AddrOf(data) != a {
		return fmt.Errorf("%w: cached %s of %s", ErrAddress, sub, unit)
	}
	b, err := Parse(data)
	if err != nil {
		return err
	}
	if err := z.blob(b); err != nil {
		return err
	}
	if err := pb.Source.Put(ctx, pb.Project, a, bytes.NewReader(data)); err != nil {
		return &run.ToolError{Err: err}
	}
	if !shared {
		// what this run wrote is its report's (run.Unit.Wrote), never the size record's: the unit's output is a
		// function of its inputs. A blob several units may share (export data is content-addressed: two
		// configurations of one package export the same bytes) is written by whichever unit gets there first and
		// counted as no unit's write (R6). Its sizes are counted either way.
		return errors.Join(u.Wrote(run.CountPartBlobsWritten, 1), u.Wrote(run.CountPartBytesWritten, int64(len(data))))
	}
	return nil
}

// ErrLost is the error of a blob missing from both the store and the run cache: only re-running its producer
// brings it back (the pipeline does, once, before deriving).
var ErrLost = errors.New("blob lost from both the store and the run cache")

// Reader reads blobs a run settled or published: the run cache first (a blob of this run not yet published),
// then the store (its durable home).
type Reader struct {
	Source  Source
	Project string
}

// Read returns blob addr (settled under key as Publish sub-unit name) and the function that releases it.
func (r Reader) Read(ctx context.Context, u run.Unit, name string, key, addr Addr) (*Blob, func() error, error) {
	out, ok, err := u.Cached(model.StagePublish, run.Key(key))
	if err != nil {
		return nil, nil, err
	}
	if ok && AddrOf(out) == addr { // an entry holding other bytes is not the blob: the store's copy is read
		b, err := Parse(out)
		return b, func() error { return nil }, err
	}
	has, err := r.Source.Has(ctx, r.Project, addr)
	if err != nil {
		return nil, nil, &run.ToolError{Err: err}
	}
	if !has {
		return nil, nil, run.Fail(run.ClassTransient, model.ReasonInternalFailure, "%s: %v", name, ErrLost)
	}
	m, err := r.Source.Open(ctx, r.Project, addr)
	if err != nil {
		return nil, nil, err
	}
	return m.Blob, m.Close, nil
}

// Present reports whether blob addr is in the store or settled in the run cache under key. The store is asked first
// (a lookup; a published blob is read from it, never from the cache). A cached entry whose bytes have another address
// is not the blob (other bytes were settled under the key): absent, so its producer runs again.
func (r Reader) Present(ctx context.Context, cached Cached, key, addr Addr) (bool, error) {
	has, err := r.Source.Has(ctx, r.Project, addr)
	if err != nil || has {
		return has, err
	}
	out, ok, err := cached(model.StagePublish, run.Key(key))
	return ok && AddrOf(out) == addr, err
}

// Cached reads a settled output of step from the run cache (run.Executor.Output).
type Cached func(step model.Stage, key run.Key) ([]byte, bool, error)

// libraryRef is the unit's library reference re-interned into the manifest's strings (NoStr stays NoStr).
func (u Unit) libraryRef(mi *model.Interner) LibraryRef {
	re := func(x model.StrIx) model.StrIx {
		if x == model.NoStr {
			return model.NoStr
		}
		return mi.Intern(u.str(x))
	}
	l := u.Rec.Head.Library
	return LibraryRef{Ecosystem: re(l.Ecosystem), Module: re(l.Module), Version: re(l.Version), Hash: re(l.Hash)}
}
