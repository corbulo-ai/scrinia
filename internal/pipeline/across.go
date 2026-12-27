package pipeline

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// acrossAll runs the derive across step over the parts, their derived blobs and their link
// shards, and records each part's across blob, or why it is absent, in lr; it returns the step's counters (nil when
// only planned). A part unit fails alone (a unit whose link facts are absent fails each of its parts with their
// reason): its bodies' across facts are Absent with the failure's reason.
func acrossAll(ctx context.Context, exec *run.Executor, recs []store.Unit, derived [][]store.DerivedRef, lr *store.LinkResult,
	rd store.Reader, langs []lang.Language, formats []lang.Format, lib *across.Library, routes catalog.UnitFileRoutes, failed *failureLog) ([]run.CoverageLine, error) {
	src, err := newAcrossSource(recs, derived, lr, langs, formats)
	if err != nil {
		return nil, err
	}
	st, err := across.Step(across.StepInput{Source: src, Library: lib, Reader: rd, Routes: routes,
		Present: func(key, addr store.Addr) (bool, error) { return rd.Present(ctx, exec.Output, key, addr) }})
	if err != nil {
		return nil, err
	}
	res, err := exec.Step(ctx, st)
	if err != nil || planned(res) {
		return nil, err
	}
	lr.Across, lr.AcrossAbsent = make([][]store.BlobRef, len(recs)), make([][]model.Reason, len(recs))
	lr.Entries, lr.Makers = make([][]*store.EntryPortion, len(recs)), make([][]*store.MakerPortion, len(recs))
	totals := run.Counts{}
	totals.Add(run.CountAcrossUnitsFailed, "", 0)
	i := 0
	for u := range recs {
		for range recs[u].Rec.Parts.Addr {
			r := res[i]
			i++
			if r.State == run.StateFailed {
				failed.add(r, nil, []int{u})
				lr.Across[u], lr.AcrossAbsent[u] = append(lr.Across[u], store.BlobRef{}), append(lr.AcrossAbsent[u], r.Err.Reason)
				lr.Entries[u], lr.Makers[u] = append(lr.Entries[u], nil), append(lr.Makers[u], nil)
				totals.Add(run.CountAcrossUnitsFailed, r.Err.Class.String()+" "+r.Err.Reason.String(), 1)
				continue
			}
			o, err := store.ReadAcrossOutput(r.Output)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", r.ID.Name, err)
			}
			lr.Across[u], lr.AcrossAbsent[u] = append(lr.Across[u], o.Head), append(lr.AcrossAbsent[u], model.ReasonInvalid)
			lr.Entries[u], lr.Makers[u] = append(lr.Entries[u], &o.Entries), append(lr.Makers[u], &o.Makers)
			c, err := o.Counts.Counts(&o.Strings)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", r.ID.Name, err)
			}
			totals.Merge(c)
		}
	}
	if i != len(res) {
		return nil, fmt.Errorf("derive across: %d results for %d parts", len(res), i)
	}
	largestGroup(totals)
	return totals.Lines(), nil
}

// largestGroup keeps, of the parts' largest function groups, the largest (each part counts its own, by label).
func largestGroup(c run.Counts) {
	most := int64(-1)
	for k, n := range c {
		if k.Counter == run.CountAcrossWorkMax {
			most = max(most, n)
		}
	}
	for k, n := range c {
		if k.Counter == run.CountAcrossWorkMax && n < most {
			delete(c, k)
		}
	}
}

// acrossSource is the derive across step's Source over the stages' results: per build unit its record, derived
// blobs and outgoing link shards (split per part), its LinkAbsent and its language.
type acrossSource struct {
	recs    []store.Unit
	derived [][]store.DerivedRef
	lr      *store.LinkResult
	langs   []unitLang // per unit its language, or its format
	shards  [][][]store.Addr
	byPath  map[string][]int // module path → the units declaring under it (link.ModuleUnits)
}

// unitLang is what derive across asks of a unit's language.
type unitLang interface {
	Runtime(pkg string) bool
	EntryRuns(role model.CallableRole) model.EntryRuns
}

// dataLang is a data file's unit: a format's file holds no callable, so no call of it reaches a runtime and nothing
// of it is run by a runner.
type dataLang struct{}

func (dataLang) Runtime(string) bool                          { return false }
func (dataLang) EntryRuns(model.CallableRole) model.EntryRuns { return model.RunsUnstated }

// newAcrossSource is the source over recs; a unit of a language or format the run has none of, or whose link
// shards do not cover its parts, is corrupt.
func newAcrossSource(recs []store.Unit, derived [][]store.DerivedRef, lr *store.LinkResult, langs []lang.Language, formats []lang.Format) (*acrossSource, error) {
	if len(derived) != len(recs) || len(lr.Links) != len(recs) || len(lr.LinkShards) != len(recs) || len(lr.LinkAbsent) != len(recs) {
		return nil, fmt.Errorf("%w: %d units but %d derived lists and %d links lists", store.ErrCorrupt, len(recs), len(derived), len(lr.Links))
	}
	if len(lr.Nodes) != len(recs) || len(lr.NodesAbsent) != len(recs) || len(lr.NodeRanges.Absent) != len(lr.NodeRanges.Addr) {
		return nil, fmt.Errorf("%w: %d units but %d node portions", store.ErrCorrupt, len(recs), len(lr.Nodes))
	}
	byPath, err := link.ModuleUnits(recs, fileModules(langs, formats))
	if err != nil {
		return nil, err
	}
	s := &acrossSource{recs: recs, derived: derived, lr: lr, langs: make([]unitLang, len(recs)), shards: make([][][]store.Addr, len(recs)),
		byPath: byPath}
	byID := map[model.LanguageID]unitLang{}
	for _, l := range langs {
		byID[l.ID()] = l
	}
	for _, f := range formats {
		byID[f.ID()] = dataLang{}
	}
	for u := range recs {
		l, ok := byID[model.LanguageID(recs[u].Rec.Head.Lang)]
		if !ok {
			return nil, fmt.Errorf("%w: unit %s is of language %d, which the run has none of", store.ErrCorrupt, recs[u].Name, recs[u].Rec.Head.Lang)
		}
		s.langs[u] = l
		np := len(recs[u].Rec.Parts.Addr)
		if len(derived[u]) != np {
			return nil, fmt.Errorf("%w: %s has %d parts but %d derived blobs", store.ErrCorrupt, recs[u].Name, np, len(derived[u]))
		}
		if lr.LinkAbsent[u] != model.ReasonInvalid {
			s.shards[u] = make([][]store.Addr, np) // its parts' units fail with the reason; they read no shard
			continue
		}
		if len(lr.LinkShards[u]) != np {
			return nil, fmt.Errorf("%w: %s has %d parts but links shards for %d", store.ErrCorrupt, recs[u].Name, np, len(lr.LinkShards[u]))
		}
		at := 0
		for _, n := range lr.LinkShards[u] {
			if at+int(n) > len(lr.Links[u]) {
				return nil, fmt.Errorf("%w: %s names links shards past its list", store.ErrCorrupt, recs[u].Name)
			}
			s.shards[u] = append(s.shards[u], lr.Links[u][at:at+int(n)])
			at += int(n)
		}
	}
	return s, nil
}

func (s *acrossSource) Units() int { return len(s.recs) }

func (s *acrossSource) Name(u int) string { return s.recs[u].Name }

func (s *acrossSource) Parts(u int) int { return len(s.recs[u].Rec.Parts.Addr) }

func (s *acrossSource) Part(u, k int) across.PartRefs {
	p, d := &s.recs[u].Rec.Parts, s.derived[u][k]
	return across.PartRefs{Body: store.BlobRef{Addr: p.Addr[k], Key: p.Key[k]}, Derived: store.BlobRef{Addr: d.Addr, Key: d.Key},
		DerivedAbsent: d.Absent, Links: s.shards[u][k], Size: p.Size[k]}
}

func (s *acrossSource) LinkAbsent(u int) model.Reason { return s.lr.LinkAbsent[u] }

// LibraryRuntime reports whether library package pkg is the runtime of unit u's language.
func (s *acrossSource) LibraryRuntime(u int, pkg string) bool { return s.langs[u].Runtime(pkg) }

// EntryRuns is what unit u's language says of a callable its runner calls as role.
func (s *acrossSource) EntryRuns(u int, role model.CallableRole) model.EntryRuns {
	return s.langs[u].EntryRuns(role)
}

// Library reports whether unit u is a library slice's.
func (s *acrossSource) Library(u int) bool {
	return s.recs[u].Rec.Head.Origin == model.CodeOriginLibrary
}

// Path is unit u's import path.
func (s *acrossSource) Path(u int) string {
	path, _, _, _ := s.recs[u].Identity()
	return path
}

// InterfaceNodes are the node portions holding interface pkg.typ's nodes: its package's units' when the repository
// declares pkg, else the node range part of its request key.
func (s *acrossSource) InterfaceNodes(pkg, typ string) ([]store.Addr, model.Reason) {
	if us, ok := s.byPath[pkg]; ok {
		var out []store.Addr
		for _, u := range us {
			if r := s.lr.NodesAbsent[u]; r != model.ReasonInvalid {
				return nil, r
			}
			if a := s.lr.Nodes[u]; a != (store.Addr{}) {
				out = append(out, a)
			}
		}
		return out, model.ReasonInvalid
	}
	r := &s.lr.NodeRanges
	i, ok := r.Part(store.InterfaceRequestKey(pkg, typ))
	if !ok {
		return nil, model.ReasonInvalid
	}
	if a := r.Absent[i]; a != model.ReasonInvalid {
		return nil, a
	}
	return []store.Addr{r.Addr[i]}, model.ReasonInvalid
}
