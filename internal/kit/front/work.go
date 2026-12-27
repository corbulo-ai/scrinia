package front

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/lower"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// TreesWithFailures is what a language implements when it must know the files its emitter failed on to read the
// others: TreesFailed is Trees given those files' paths too (an import of such a file names the repository's code,
// which is not translated, never a library's), and the manifests the unit read (Dependencies; nil when the language
// reads none), which a language may read declarations' facts from (which modules a distribution ships).
type TreesWithFailures interface {
	TreesFailed(outs []Output, failed []string, manifests map[string][]byte) ([]*ctree.File, error)
}

// Unread is what a language implements when a file it claims may have no tree because no unit of its compiler read
// it (a C/C++ header no compiled file includes, or whose includers failed): UnreadFile is the file-level record that
// says so, so the file is never an empty, complete file.
type Unread interface {
	UnreadFile(path string) ctree.FileOpaque
}

// secCounts is the kit's resolve record: the unit's coverage counters.
const secCounts = store.SecLanguage

var partCeiling = lang.PartCeiling()

// counts is the stored form of the counters.
type counts struct {
	Key     []model.StrIx
	N       []int64
	Strings model.Strings
}

// task is one callable with a body: its Callables row and where its body starts.
type task struct {
	row    uint32
	fn     *ctree.Func
	origin uint32
	name   string // the callable's name in the unit's file record
	body   *model.Body
	stats  lower.Stats
	fused  bool // its translation passed the MaxOpsPerCallable fuse: body is Absent (declWriter.absent)
}

// work builds the unit: the emitter outputs (read file by file as they are emitted when the language is Streamed,
// else all together), one checked tree per file, each file's declarations and bodies as
// translate sub-units, the unit fragment and the publication record.
func (s *steps) work(ctx context.Context, ru run.Unit, src lang.Source) ([]byte, error) {
	var rd Reader
	if st, ok := s.l.h.(Streamed); ok {
		rd = st.Reader()
	}
	phase := ru.Profile().Phase // its phases
	end := phase("emit")
	outs, err := s.emit(ctx, ru, src, rd)
	if err != nil {
		return nil, err
	}
	end()
	failed := map[string]error{}
	var good []Output
	for _, o := range outs {
		if o.Err != nil {
			failed[o.Path] = o.Err
			continue
		}
		good = append(good, o)
	}
	var trees []*ctree.File
	var libRead *LibraryRead
	tf, withFailed := s.l.h.(TreesWithFailures)
	failedPaths := func() []string {
		paths := make([]string, 0, len(failed))
		for p := range failed {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		return paths
	}
	lh := s.libraries()
	reading := "checked trees"
	if rd == nil && lh != nil {
		reading = "libraries" // the held libraries are read, and the checked trees with them
	}
	end = phase(reading)
	switch {
	case rd != nil:
		trees, err = rd.Trees() // every output was added as its file was emitted
	case lh != nil:
		if libRead, err = s.readLibraries(ctx, ru, lh, src, good, failedPaths()); err == nil {
			trees = libRead.Trees
		} else if ctx.Err() != nil {
			return nil, ctx.Err() // cancelled while a library file was emitted: no failure of the unit
		}
	case withFailed:
		trees, err = tf.TreesFailed(good, failedPaths(), s.manifests)
	default:
		trees, err = s.l.h.Trees(good)
	}
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonInternalFailure, "reading the emitter output: %v", err)
	}
	end()
	end = phase("translate")
	byPath := map[string]*ctree.File{}
	for _, t := range trees {
		if byPath[t.Path] != nil {
			return nil, fmt.Errorf("two checked trees for %s", t.Path)
		}
		byPath[t.Path] = t
	}
	pkg := s.l.h.Package()
	up := lang.NewUnitParts(lang.UnitHead{ID: pkg, Label: pkg, Config: "default", Name: pkg, Lang: s.l.h.ID()}, s.l.stamps(), partCeiling)
	var dependency func(pkg string) (Dependency, bool)
	if libRead != nil {
		dependency = libRead.Dependency
	}
	s.externalRows(up, trees, dependency)
	total := lang.NewCounters()
	var sets *methodSets
	if m, ok := s.l.h.(MethodSets); ok {
		sets = &methodSets{pkg: pkg, byName: m.MembersByName(), declared: map[string]bool{}}
	}
	var files []*lang.UnitFile
	for _, f := range s.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		content, err := src.Read(f.Path)
		if err != nil {
			return nil, &run.ToolError{Err: err}
		}
		uf, err := newUnitFile(f, len(files), content)
		if err != nil {
			return nil, err
		}
		files = append(files, uf)
		tree := byPath[f.Path]
		delete(byPath, f.Path) // the file's tree is held by this pass alone: it is freed once its fragment and bodies are written
		if tree == nil {
			tree = &ctree.File{Path: f.Path}
			if u, ok := s.l.h.(Unread); ok {
				tree.Opaque = []ctree.FileOpaque{u.UnreadFile(f.Path)}
			}
		}
		dw := &declWriter{ru: ru, l: s.l, pkg: pkg, file: f, content: content}
		if tn, ok := s.l.h.(TagNames); ok {
			dw.tags = tn.TagNames()
		}
		for _, o := range tree.Opaque { // the file's not-modelled parts outside every callable
			total.NotModeled[s.l.rows[o.Row].Name]++
			total.Opaque[o.Reason.String()]++
		}
		ft, err := s.translateFile(ru, dw, tree, failed[f.Path], &total)
		if err != nil {
			return nil, err
		}
		if ft.decl.State == run.StateFailed {
			// the file fails alone: the unit's record names it (store.FailedRows), so its absence is the
			// generation's and every answer that could hold its facts says so
			total.Calls[lang.TranslateFailures]++
			uf.Failed = append(uf.Failed, ft.decl)
			continue
		}
		uf.Subs = append(uf.Subs, ft.decl)
		if sets != nil {
			sets.add(tree)
		}
		for k, row := range ft.names.Row {
			uf.Names[row] = ft.names.Strings.At(ft.names.Name[k])
			uf.LineOf[row] = ft.names.Line[k]
		}
		if !ft.hasBodies {
			continue
		}
		if ft.bodies.State == run.StateFailed {
			total.Calls[lang.TranslateFailures]++
			uf.Failed = append(uf.Failed, ft.bodies)
			continue
		}
		uf.Subs = append(uf.Subs, ft.bodies)
	}
	end()
	defer phase("fragment")()
	v := s.l.Version()
	unitRes, err := ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitBuildUnit, Name: pkg},
		run.KeyOf([]byte("unit fragment"), v[:], []byte(pkg)), func() ([]byte, error) { return s.unitFragment(pkg) })
	if err != nil {
		return nil, err
	}
	if unitRes.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
	}
	rec, err := up.Publish(ru, files, unitRes, total.Coverage())
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindTypes, s.l.stamps())
	var libCounts map[string]int64
	if libRead != nil {
		libCounts = libRead.Counts
	}
	if err := b.Add(secCounts, 0, 0, countsOf(&total, libCounts)); err != nil {
		return nil, err
	}
	if err := b.Add(store.SecPublish, 0, 0, rec); err != nil {
		return nil, err
	}
	if sets != nil {
		if surf := sets.surface(); surf != nil { // the repository unit's type surface, keyed as its publication record
			if err := b.Add(store.SecLink, 0, 0, surf); err != nil {
				return nil, err
			}
		}
	}
	if libRead == nil {
		return b.Bytes()
	}
	// the library units, in identity order: each a publication record of its own after the repository unit's
	units := append([]*LibraryUnit(nil), libRead.Units...)
	sort.Slice(units, func(i, j int) bool { return units[i].ID < units[j].ID })
	for k, lu := range units {
		if k > 0 && units[k-1].ID == lu.ID {
			return nil, fmt.Errorf("two library units of identity %q (%s, %s)", lu.ID, units[k-1].File.Path, lu.File.Path)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lrec, err := s.libraryUnit(ru, lu)
		if err != nil {
			return nil, err
		}
		if err := b.Add(store.SecPublish, 0, uint32(k+1), lrec); err != nil {
			return nil, err
		}
	}
	if err := addDemand(b, libRead.Demand); err != nil {
		return nil, err
	}
	if err := addPublished(b, libRead.Published); err != nil {
		return nil, err
	}
	s.emitted = libRead.Emitted
	return b.Bytes()
}

// readLibraries reads the unit's trees and its libraries (Libraries.LibraryTrees), emitting the library files the
// language asks for with the unit's compiler.
func (s *steps) readLibraries(ctx context.Context, ru run.Unit, lh Libraries, src lang.Source, good []Output, failed []string) (_ *LibraryRead, err error) {
	comp, err := s.compiler()
	if err != nil {
		return nil, err
	}
	le := &libraryEmitter{s: s, ru: ru, src: src, comp: comp}
	defer func() { err = errors.Join(err, le.close()) }()
	return lh.LibraryTrees(ctx, good, failed, s.libraryRun(src, le.emit))
}

// bodies stores the lowered callables of one file, each under its Callables row, and the file's translation counters
// (total: the file's own, fresh), so a reuse of the file adds them too (translateFile).
func (s *steps) bodies(tasks []task, total *lang.Counters) ([]byte, error) {
	b := store.NewBuilder(store.KindFragment, s.l.stamps())
	for _, tk := range tasks {
		if err := b.Add(store.SecBody, 0, tk.row, tk.body); err != nil {
			return nil, err
		}
		total.CountBody(tk.body)
		if tk.fused { // the callable's translation failed at the fuse: one truncated callable, one failed translation
			total.Truncated++
			total.Calls[lang.TranslateFailures]++
		}
		lang.AddCounts(total.Rows, tk.stats.Rows)
		for row, n := range tk.stats.Opaque {
			total.NotModeled[s.l.rows[row].Name] += n
		}
	}
	if err := b.Add(secFileCounts, 0, 0, countsOfFile(total)); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// unitFragment is the unit's own fragment: its identity.
func (s *steps) unitFragment(pkg string) ([]byte, error) {
	frag, err := translate.NewUnit(s.l.h.ID(), pkg, "").Finish()
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindFragment, s.l.stamps())
	if err := b.Add(store.SecUnit, 0, 0, frag); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// countsOf is the unit's coverage rows (the shared counters') and its not-modelled occurrences by construct row
// ("not-modelled construct: <row>"), so a report names what the language left open, not only why; library are the
// counters of the unit's library reading (LibraryRead.Counts), by label.
func countsOf(c *lang.Counters, library map[string]int64) *counts {
	r := &counts{}
	in := model.NewInterner(&r.Strings)
	cov := c.Coverage()
	for k, n := range c.NotModeled {
		cov["not-modelled construct: "+k] += n
	}
	for k, n := range library {
		cov[k] += n
	}
	for _, k := range sortedKeys(cov) {
		r.Key, r.N = append(r.Key, in.Intern(k)), append(r.N, cov[k])
	}
	return r
}

func sortedKeys(m map[string]int64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func newUnitFile(f lang.File, ord int, content []byte) (*lang.UnitFile, error) {
	o, err := lang.Offset32(ord)
	if err != nil {
		return nil, err
	}
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, err
	}
	lines, err := lang.Offset32(len(lang.LineStarts(content)))
	if err != nil {
		return nil, err
	}
	return &lang.UnitFile{File: f, Ord: o, Size: size, Lines: lines, NonBlank: lang.NonBlankLines(content),
		Names: map[uint32]string{}, LineOf: map[uint32]uint32{}}, nil
}

func lineOf(content []byte, off uint32) uint32 {
	n := uint32(1)
	for i := uint32(0); i < off && int(i) < len(content); i++ {
		if content[i] == '\n' {
			n++
		}
	}
	return n
}

func sourceHash(content []byte, s ctree.Site) model.Hash {
	end := min(int(s.End), len(content))
	start := min(int(s.Start), end)
	return sha256.Sum256(content[start:end])
}

// Coverage sums the units' counters into the run report's lines, each prefixed with the language's name.
func (s *steps) Coverage(resolved []run.Result) ([]run.CoverageLine, error) {
	sum := map[string]int64{}
	for _, r := range resolved {
		if r.State == run.StateFailed {
			sum["resolve units failed: "+r.Err.Reason.String()]++
			continue
		}
		b, err := store.Parse(r.Output)
		if err != nil {
			return nil, err
		}
		i, ok := b.First(secCounts)
		if !ok {
			return nil, fmt.Errorf("%w: a resolve output without its counters", store.ErrCorrupt)
		}
		var c counts
		if err := b.View(i, secCounts, &c); err != nil {
			return nil, err
		}
		if len(c.Key) != len(c.N) {
			return nil, fmt.Errorf("%w: counter columns differ", store.ErrCorrupt)
		}
		for k := range c.Key {
			if int(c.Key[k]) >= c.Strings.Len() {
				return nil, fmt.Errorf("%w: counter key %d", store.ErrCorrupt, c.Key[k])
			}
			sum[c.Strings.At(c.Key[k])] += c.N[k]
		}
	}
	var out []run.CoverageLine
	for _, k := range sortedKeys(sum) {
		out = append(out, run.CoverageLine{Stage: model.StageResolve, Label: s.l.h.Name() + " " + k, N: sum[k]})
	}
	return out, nil
}

// emitFailure is the failure of file path whose Emit returned err: a file its language's parser rejected (Rejected)
// is a failure of the input, parse recovery; any other error is the emitter's own, an internal failure of the
// indexer.
func emitFailure(path string, err error) *run.UnitError {
	var rej *Rejected
	if errors.As(err, &rej) {
		return run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", path, err)
	}
	return run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: the emitter failed: %v", path, err)
}
