package store

import (
	"bytes"
	"container/heap"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// cursor is the head of one sorted run in a k-way merge.
type cursor struct{ run, row int }

type mergeHeap struct {
	c    []cursor
	less func(a, b cursor) bool
}

func (h *mergeHeap) Len() int           { return len(h.c) }
func (h *mergeHeap) Less(i, j int) bool { return h.less(h.c[i], h.c[j]) }
func (h *mergeHeap) Swap(i, j int)      { h.c[i], h.c[j] = h.c[j], h.c[i] }
func (h *mergeHeap) Push(x any)         { h.c = append(h.c, x.(cursor)) }
func (h *mergeHeap) Pop() any {
	x := h.c[len(h.c)-1]
	h.c = h.c[:len(h.c)-1]
	return x
}

// merge emits the rows of sorted runs in order: a bounded merge holding one cursor per run, whatever the
// number of rows. Ties keep run order (runs are units in unit order), so the output is deterministic.
func merge(lens []int, less func(a, b cursor) bool, emit func(cursor)) {
	h := &mergeHeap{less: func(a, b cursor) bool {
		if less(a, b) {
			return true
		}
		if less(b, a) {
			return false
		}
		return a.run < b.run
	}}
	for r, n := range lens {
		if n > 0 {
			h.c = append(h.c, cursor{r, 0})
		}
	}
	heap.Init(h)
	for h.Len() > 0 {
		c := h.c[0]
		emit(c)
		if c.row+1 < lens[c.run] {
			h.c[0] = cursor{c.run, c.row + 1}
			heap.Fix(h, 0)
		} else {
			heap.Pop(h)
		}
	}
}

// LinkResult is what the Link step left for publication, every blob already in the source: per unit (in recs
// order) its outgoing links shards (part by part; LinkShards says how many each part has) and per part its
// directory blob, its call-layer portions; the incoming links blobs; the node portions and the range parts of the
// value index and of the nodes.
type LinkResult struct {
	Links      [][]Addr
	LinkShards [][]uint32
	Directory  [][]Addr
	In         InTable // Target and Source are rows of recs
	CallFwd    []Addr
	CallRev    [][]Addr // per unit its reverse call-layer shards
	// CallAbsent is, per unit, why its call-layer portions are absent (its link or its calls unit failed).
	CallAbsent []model.Reason
	// Nodes is, per unit, its node portion (zero when it declares no repository interface); NodesAbsent why it is
	// absent (its nodes unit failed).
	Nodes       []Addr
	NodesAbsent []model.Reason
	// Across is, per unit and part, its across blob (derive across), settled in the run cache
	// as a Publish sub-unit; AcrossAbsent why it is absent (the part's derive across unit failed), ReasonInvalid
	// when it exists.
	Across       [][]BlobRef
	AcrossAbsent [][]model.Reason
	// Entries is, per unit and part, its entry portion (derive across's, of its wiring items); nil when the part has
	// no across facts.
	Entries [][]*EntryPortion
	// Makers is, per unit and part, its router-maker portion; nil likewise.
	Makers [][]*MakerPortion
	// LinkAbsent is, per unit, why its link facts are absent (its link scan or link unit failed: no links, directory
	// or call-layer blobs); ReasonInvalid when they exist.
	LinkAbsent []model.Reason
	// FieldSets is, per unit, its field accessor sets' blob (its accessor unit's output); FieldSetsAbsent why it is
	// absent (its accessor unit failed), ReasonInvalid when it exists.
	FieldSets       []Addr
	FieldSetsAbsent []model.Reason
	// Aggregate is, per unit, its aggregate portion (its link unit's output); AggregateAbsent why it is absent (its
	// link scan or link unit failed), ReasonInvalid when it exists.
	Aggregate       []Addr
	AggregateAbsent []model.Reason
	Index           RangeTable
	Consts          RangeTable // the constant postings' range parts
	NodeRanges      RangeTable
	Layouts         RangeTable // the layout postings' range parts
	Hierarchy       RangeTable // the hierarchy postings' range parts
	Values          RangeTable // the value postings' range parts: the value sets the fallback nodes select from
	Callables       []uint32   // per unit, its callables the link names (its scan's; a unit whose scan failed: all its bodies)
}

// Addrs lists every blob of the result (for reuse checks and retention).
func (l *LinkResult) Addrs() []Addr {
	var out []Addr
	as := [][]Addr{l.CallFwd, l.In.Addr, l.FieldSets, l.Nodes, l.Index.Addr, l.NodeRanges.Addr, l.Layouts.Addr, l.Aggregate, l.Consts.Addr, l.Hierarchy.Addr, l.Values.Addr}
	for _, as := range append(as, l.CallRev...) {
		for _, a := range as {
			if a != (Addr{}) { // a failed unit's or range's blob is absent
				out = append(out, a)
			}
		}
	}
	for i := range l.Links {
		out = append(append(out, l.Links[i]...), l.Directory[i]...)
		for k := range l.Across[i] {
			if l.AcrossAbsent[i][k] == model.ReasonInvalid { // a failed part has none
				out = append(out, l.Across[i][k].Addr)
			}
		}
	}
	return out
}

// generation writes the manifest (unit table with each unit's parts, directory and links; the path table; the
// coverage) and stores it; its output is the manifest's address.
func (pb Publication) generation(ctx context.Context, recs []published, links *LinkResult, modules []*model.ModuleFacts, coverage []run.CoverageLine,
	census Census, failures []Failure, langs []LanguageName) ([]byte, error) {
	indexed := 0
	for _, c := range census.Files {
		if c.Skip == model.SkipIndexed {
			indexed++
		}
	}
	m := &ManifestRecord{}
	mi := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: mi.Intern(pb.Project), Repository: mi.Intern(pb.Repository), Commit: mi.Intern(pb.Commit),
		Format: FormatVersion, Model: model.ModelVersion}
	ix, err := u32(indexed, "files indexed")
	if err != nil {
		return nil, err
	}
	m.Head.Indexed = ix
	mods, err := mergeModules(modules, mi, m)
	if err != nil {
		return nil, err
	}
	m.In, m.Index, m.NodeRanges, m.Layouts, m.Consts = links.In, links.Index, links.NodeRanges, links.Layouts, links.Consts
	m.Hierarchy, m.Values = links.Hierarchy, links.Values
	partBase := make([]uint32, len(recs))
	for ui, r := range recs {
		first, err := u32(len(m.Parts.Addr), "parts")
		if err != nil {
			return nil, err
		}
		partBase[ui] = first
		unit, err := u32(ui, "units")
		if err != nil {
			return nil, err
		}
		var unitBytes uint64
		if len(links.LinkShards[ui]) != len(r.Rec.Parts.Addr) {
			return nil, corrupt("unit %d has links shards for %d of its %d parts", ui, len(links.LinkShards[ui]), len(r.Rec.Parts.Addr))
		}
		shard := 0
		for k, a := range r.Rec.Parts.Addr {
			m.Parts.Addr, m.Parts.Size, m.Parts.Unit = append(m.Parts.Addr, a), append(m.Parts.Size, r.Rec.Parts.Size[k]), append(m.Parts.Unit, unit)
			m.Parts.Derived = append(m.Parts.Derived, r.derived[k].Addr)
			m.Parts.DerivedAbsent = append(m.Parts.DerivedAbsent, r.derived[k].Absent)
			ns := int(links.LinkShards[ui][k])
			if shard+ns > len(links.Links[ui]) {
				return nil, corrupt("unit %d part %d names links shards past its list", ui, k)
			}
			lf, err := u32(len(m.Links.Addr), "links shards")
			if err != nil {
				return nil, err
			}
			m.Links.Addr = append(m.Links.Addr, links.Links[ui][shard:shard+ns]...)
			m.Parts.LinkFirst, m.Parts.LinkCount = append(m.Parts.LinkFirst, lf), append(m.Parts.LinkCount, links.LinkShards[ui][k])
			shard += ns
			m.Parts.Directory = append(m.Parts.Directory, links.Directory[ui][k])
			m.Parts.Across, m.Parts.AcrossAbsent = append(m.Parts.Across, links.Across[ui][k].Addr), append(m.Parts.AcrossAbsent, links.AcrossAbsent[ui][k])
			unitBytes += r.Rec.Parts.Size[k]
		}
		count, err := u32(len(r.Rec.Parts.Addr), "parts")
		if err != nil {
			return nil, err
		}
		files, err := u32(len(r.Rec.Files.Path), "files")
		if err != nil {
			return nil, err
		}
		if len(links.Callables) != len(recs) {
			return nil, corrupt("link callable counts for %d of %d units", len(links.Callables), len(recs))
		}
		t := &m.Units
		t.addIdentity(mi, r)
		mrow, err := mods.unitModule(r.optStr(r.Rec.Head.Module))
		if err != nil {
			return nil, err
		}
		t.Module = append(t.Module, mrow)
		t.Origin, t.Library = append(t.Origin, r.Rec.Head.Origin), append(t.Library, r.libraryRef(mi))
		if err := externalRows(mi, mods, r, unit, &m.External); err != nil {
			return nil, err
		}
		t.Lang, t.PartFirst, t.PartCount = append(t.Lang, r.Rec.Head.Lang), append(t.PartFirst, first), append(t.PartCount, count)
		t.Files, t.Callables, t.Bytes = append(t.Files, files), append(t.Callables, links.Callables[ui]), append(t.Bytes, unitBytes)
		rf, err := u32(len(m.Rev.Addr), "reverse call-layer shards")
		if err != nil {
			return nil, err
		}
		rc, err := u32(len(links.CallRev[ui]), "reverse call-layer shards")
		if err != nil {
			return nil, err
		}
		m.Rev.Addr = append(m.Rev.Addr, links.CallRev[ui]...)
		t.CallFwd, t.RevFirst, t.RevCount = append(t.CallFwd, links.CallFwd[ui]), append(t.RevFirst, rf), append(t.RevCount, rc)
		t.CallAbsent, t.Nodes, t.NodesAbsent = append(t.CallAbsent, links.CallAbsent[ui]), append(t.Nodes, links.Nodes[ui]), append(t.NodesAbsent, links.NodesAbsent[ui])
		t.LinkAbsent, t.Export = append(t.LinkAbsent, links.LinkAbsent[ui]), append(t.Export, r.Rec.Export.Addr)
		t.FieldSets, t.FieldSetsAbsent = append(t.FieldSets, links.FieldSets[ui]), append(t.FieldSetsAbsent, links.FieldSetsAbsent[ui])
		t.Aggregate, t.AggregateAbsent = append(t.Aggregate, links.Aggregate[ui]), append(t.AggregateAbsent, links.AggregateAbsent[ui])
		if gr := &r.Rec.Generated; len(gr.Input) != len(gr.File) || len(gr.Basis) != len(gr.File) || len(gr.Compl) != len(gr.File) || len(gr.Reason) != len(gr.File) {
			return nil, corrupt("unit %d: generated-from columns differ", ui)
		}
		for k, f := range r.Rec.Generated.File {
			gt, gr := &m.Generated, &r.Rec.Generated
			gt.Unit, gt.File, gt.Input = append(gt.Unit, unit), append(gt.File, f), append(gt.Input, mi.Intern(r.str(gr.Input[k])))
			gt.Basis, gt.Compl, gt.Reason = append(gt.Basis, gr.Basis[k]), append(gt.Compl, gr.Compl[k]), append(gt.Reason, gr.Reason[k])
		}
		for k, l := range r.Rec.Coverage.Label {
			c := &m.UnitCoverage
			c.Unit, c.Label, c.N = append(c.Unit, unit), append(c.Label, mi.Intern(r.str(l))), append(c.N, r.Rec.Coverage.N[k])
		}
	}
	for _, c := range coverage {
		m.Coverage.Stage, m.Coverage.Label, m.Coverage.N = append(m.Coverage.Stage, c.Stage), append(m.Coverage.Label, mi.Intern(c.Label)), append(m.Coverage.N, c.N)
	}
	scopeTable(census.Scope, mi, &m.Scope)
	dialects, err := dialectTable(langs, m, mi)
	if err != nil {
		return nil, err
	}
	if err := fileTable(recs, partBase, census.Files, dialects, &m.Files); err != nil {
		return nil, err
	}
	if err := failureTable(failures, len(recs), mi, &m.Failures); err != nil {
		return nil, err
	}
	if err := languageTable(langs, m, mi); err != nil {
		return nil, err
	}
	if err := entryTable(recs, partBase, links.Entries, &m.Entries); err != nil {
		return nil, err
	}
	if err := makerTable(partBase, links.Makers, &m.Makers); err != nil {
		return nil, err
	}
	portions, demand, err := pb.aggregates(ctx, links)
	if err != nil {
		return nil, err
	}
	m.Aggregate = foldAggregates(portions)
	if m.Aggregate.Demand, err = foldDemand(demand, mi); err != nil {
		return nil, err
	}
	mb := NewBuilder(KindManifest, NewStamps(0))
	if err := mb.Add(SecManifest, 0, 0, m); err != nil {
		return nil, err
	}
	mb.AddNames()
	manifest, err := mb.Bytes()
	if err != nil {
		return nil, err
	}
	if err := pb.Source.Put(ctx, pb.Project, AddrOf(manifest), bytes.NewReader(manifest)); err != nil {
		return nil, &run.ToolError{Err: err}
	}
	ma := AddrOf(manifest)
	return ma[:], nil
}

// fileTable merges the units' file rows by path (a bounded merge), with the census rows no unit published.
func fileTable(recs []published, partBase []uint32, census []CensusFile, dialects map[dialectKey]uint32, files *FileTable) error {
	lens := make([]int, len(recs)+1)
	published := map[string]bool{}
	scopes := make(map[string]*CensusFile, len(census)) // a published file's scope decision is its census row's
	for i := range census {
		scopes[census[i].Path] = &census[i]
	}
	for i := range recs {
		lens[i] = len(recs[i].Rec.Files.Path)
		for _, p := range recs[i].Rec.Files.Path {
			published[recs[i].str(p)] = true
		}
	}
	var rest []CensusFile
	for _, c := range census {
		if !published[c.Path] {
			rest = append(rest, c)
		}
	}
	lens[len(recs)] = len(rest)
	// a unit lists its files in its language's own order (a Rust crate by its modules), and a file's ordinal is its
	// place there: a run of the merge reads them by path
	byPath := make([][]int, len(recs))
	for i := range recs {
		order := make([]int, len(recs[i].Rec.Files.Path))
		for k := range order {
			order[k] = k
		}
		at := func(k int) string { return recs[i].str(recs[i].Rec.Files.Path[k]) }
		slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(at(a), at(b)) })
		byPath[i] = order
	}
	path := func(c cursor) string {
		if c.run == len(recs) {
			return rest[c.row].Path
		}
		return recs[c.run].str(recs[c.run].Rec.Files.Path[byPath[c.run][c.row]])
	}
	var ferr error
	conv64 := func(n int64, path string) uint32 {
		if n < 0 || n > int64(^uint32(0)) {
			if ferr == nil {
				ferr = fmt.Errorf("%s: %d bytes do not fit the file table", path, n)
			}
			return 0
		}
		u, err := u32(int(n), "file size")
		if err != nil && ferr == nil {
			ferr = err
		}
		return u
	}
	conv := func(n int, what string) uint32 {
		u, err := u32(n, what)
		if err != nil && ferr == nil {
			ferr = err
		}
		return u
	}
	// dialect is the dialect table's row of the dialect name of language l that the file at path p is stated to be
	// written in (NoIndex: none stated)
	dialect := func(l model.LanguageID, name, p string) uint32 {
		if name == "" {
			return model.NoIndex
		}
		row, ok := dialects[dialectKey{lang: l, name: name}]
		if !ok {
			if ferr == nil {
				ferr = fmt.Errorf("%s is of dialect %s, which language %d does not declare", p, name, l)
			}
			return model.NoIndex
		}
		return row
	}
	fin := model.NewInterner(&files.Strings)
	files.RolesStated = 1
	merge(lens, func(a, b cursor) bool { return path(a) < path(b) }, func(c cursor) {
		if c.run == len(recs) {
			r := &rest[c.row]
			size := conv64(r.Size, r.Path)
			files.Path, files.Unit, files.Part, files.File = append(files.Path, fin.Intern(r.Path)), append(files.Unit, model.NoIndex),
				append(files.Part, model.NoIndex), append(files.File, model.NoIndex)
			files.Class, files.Size, files.Content = append(files.Class, r.Class), append(files.Size, size), append(files.Content, r.Content)
			files.Lines, files.NonBlank = append(files.Lines, 0), append(files.NonBlank, 0)
			files.Skip, files.Lang = append(files.Skip, r.Skip), append(files.Lang, r.Lang)
			files.Scope, files.ScopeEntry = append(files.Scope, r.Scope), append(files.ScopeEntry, r.ScopeEntry)
			files.Conventions, files.Dialect = append(files.Conventions, r.Conventions), append(files.Dialect, dialect(r.Lang, r.Dialect, r.Path))
			return
		}
		c.row = byPath[c.run][c.row]
		r := &recs[c.run]
		f := &r.Rec.Files
		files.Path, files.Unit = append(files.Path, fin.Intern(r.str(f.Path[c.row]))), append(files.Unit, conv(c.run, "units"))
		files.Part, files.File = append(files.Part, partBase[c.run]+f.Part[c.row]), append(files.File, conv(c.row, "files"))
		class, skip := f.Class[c.row], model.SkipIndexed
		scope, entry := model.FileScopeInvalid, model.NoIndex
		var conv model.FileRoles
		// the dialect the file's content states (lang.UnitFile.Dialect); where it states none, the one its path does
		of := model.NoIndex
		if c.row < len(f.Dialect) {
			of = dialect(model.LanguageID(r.Rec.Head.Lang), r.str(f.Dialect[c.row]), r.str(f.Path[c.row]))
		}
		if cf := scopes[r.str(f.Path[c.row])]; cf != nil {
			scope, entry, conv = cf.Scope, cf.ScopeEntry, cf.Conventions
			if of == model.NoIndex {
				of = dialect(cf.Lang, cf.Dialect, cf.Path)
			}
			if cf.Skip == model.SkipScopeThirdParty {
				// third-party code the scope withheld from the repository's reading, read by a language as library
				// code (lang.CheckoutLibraries): the file stays the withheld third-party file it is, published by the
				// library unit that read it, never a file of the repository's source
				class, skip = cf.Class, cf.Skip
				if r.Rec.Head.Origin != model.CodeOriginLibrary && ferr == nil {
					ferr = fmt.Errorf("%w: %s is third-party code the scope withheld, published by repository unit %d", ErrCorrupt, cf.Path, c.run)
				}
			}
		}
		files.Class, files.Size, files.Content = append(files.Class, class), append(files.Size, f.Size[c.row]), append(files.Content, f.Content[c.row])
		files.Lines, files.NonBlank = append(files.Lines, f.Lines[c.row]), append(files.NonBlank, f.NonBlank[c.row])
		files.Skip, files.Lang = append(files.Skip, skip), append(files.Lang, model.LanguageID(r.Rec.Head.Lang))
		files.Scope, files.ScopeEntry = append(files.Scope, scope), append(files.ScopeEntry, entry)
		files.Conventions, files.Dialect = append(files.Conventions, conv), append(files.Dialect, of)
	})
	return ferr
}

// externalRows appends unit r's external imports (number unit) to the manifest's table, each with its module row.
func externalRows(mi *model.Interner, mods *moduleIndex, r published, unit uint32, t *ExternalTable) error {
	e := &r.Rec.External
	n := len(e.Path)
	if len(e.Module) != n || len(e.Exact) != n || len(e.Required) != n || len(e.DepKind) != n || len(e.DepManifest) != n ||
		len(e.DepEcosystem) != n || len(e.DepName) != n || len(e.DepVersion) != n || len(e.DepLocation) != n || len(e.Compl) != n || len(e.Reason) != n {
		return corrupt("unit %d: external import columns differ", unit)
	}
	for i, p := range e.Path {
		dep, err := mods.external(r, i)
		if err != nil {
			return err
		}
		t.Unit, t.Path, t.Dep = append(t.Unit, unit), append(t.Path, mi.Intern(r.str(p))), append(t.Dep, dep)
		t.Compl, t.Reason = append(t.Compl, e.Compl[i]), append(t.Reason, e.Reason[i])
	}
	return nil
}
