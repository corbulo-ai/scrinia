package front

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Library code. A language on the kit that reads library source (Libraries) declares, beside the
// repository's unit, one unit per library file its repository code needs: the declarations needed and no body (a
// callable's body is not imported, model.DeclBodyNotImported), under the library origin (lang.UnitHead.Library).
// Nothing starts from library code: a library unit has no body section, no entry role and no initialisation. The
// language decides what is library code, which files are reached and what of each is needed; the kit emits the
// files it asks for, writes the units and keys the repository's unit by the libraries it may read. A language that
// also reads a library callable's code (LibrarySummaries) has its steps summarise the callables the repository's
// code names (lang.LibrarySummarizer).

// Libraries is a language on the kit that reads library source: third-party files of the checkout and the held
// source of the dependency versions its lockfiles select.
type Libraries interface {
	// AdvisoryLibrary is lang.LibraryAware's: the library a package an OSV report locks is in the language's units.
	AdvisoryLibrary(osvEcosystem, name, version string) (lib lang.Library, std, ok bool)
	// ToolVendored is lang.ToolVendored's: a file the language's tool rule ignores as vendored that it reads as
	// library code.
	ToolVendored(path string) bool
	// LibraryKey is what the unit's key holds of the libraries of run r: the identity and content hash of every
	// library the unit may read, so a unit of the run cache never stands for a library that changed.
	LibraryKey(r *LibraryRun) ([][]byte, error)
	// LibraryTrees is Trees (TreesWithFailures: failed are the files the emitter failed on) for a unit that reads
	// the libraries of run r: the repository's trees, their references into library code naming the library units'
	// declarations, and those units.
	LibraryTrees(ctx context.Context, outs []Output, failed []string, r *LibraryRun) (*LibraryRead, error)
	// PlannedLibraries are lang.LibraryPlanner's for a unit whose files the emitter gave outs (failed: the files it
	// failed on), read with the libraries of run r: the dependency versions the repository's imports look for in
	// the held directory, held or not, sorted, each once. Nothing is translated and no library file is emitted.
	PlannedLibraries(outs []Output, failed []string, r *LibraryRun) ([]lang.PlannedLibrary, error)
	// LibraryEcosystem is lang.LibraryPlanner's only one: the ecosystem of every version PlannedLibraries names.
	LibraryEcosystem() string
}

// PerRun is a language whose compiler reads the run's libraries itself (javac's class path): its hooks are made for each run, and
// LibraryKey, which a run calls before it compiles a file, says to them which libraries those are.
type PerRun interface {
	Libraries
	ForRun() Hooks
}

// PlansByManifests is a language whose manifests say which libraries the program uses, whatever its files import: none is compiled for
// the plan.
type PlansByManifests interface {
	Libraries
	PlannedByManifests(r *LibraryRun) ([]lang.PlannedLibrary, error)
	// LibraryEcosystems are the ecosystems of what it names, where they are more than LibraryEcosystem.
	LibraryEcosystems() []string
}

// LibrarySummaries is a language on the kit that reads the code of the library callables its repository code uses: the summary pass reads each through the neutral op summariser (lang.OpSummarizer).
type LibrarySummaries interface {
	Libraries
	// LibraryCode starts the reading of library callables' code for the summaries of run r. emitted is what the
	// unit's reading kept of the library files it emitted (LibraryRead.Emitted); nil when the unit was not read in
	// this run (its result came from the run cache).
	LibraryCode(r *LibraryRun, emitted any) (LibraryCode, error)
}

// LibraryCode reads library callables' code for the summaries of one run. One summary is read at a time.
type LibraryCode interface {
	// Source is the code of the library callables for one summary, read under ctx.
	Source(ctx context.Context) lang.SummarySource
	// Done releases what the summaries shared.
	Done()
}

// LibraryRun is what a run gives a language reading library source.
type LibraryRun struct {
	Libs      *lang.Libraries   // the run's held dependencies (nil: none)
	Checkout  []lang.File       // the checkout's library files the language claims, in path order
	Manifests map[string][]byte // the manifests and lockfiles present (Dependencies)
	Source    lang.Source       // reads the checkout
	emit      func(ctx context.Context, files []LibraryFile) ([]Output, error)
}

// LibraryFile names a library file to emit: a file under the absolute directory Dir of the machine (a held
// dependency's), or, with no Dir, a file of the checkout.
type LibraryFile struct {
	Dir  string
	Path string // slash-separated, relative to Dir or to the checkout
}

// Emit runs the language's emitter on files and returns their outputs in the order given. The files are emitted at
// the run's width, as the unit's own are; a file the language's parser rejects is its own output's error.
func (r *LibraryRun) Emit(ctx context.Context, files []LibraryFile) ([]Output, error) {
	return r.emit(ctx, files)
}

// LibraryRead is what a language read of a unit and its libraries.
type LibraryRead struct {
	Trees []*ctree.File  // the repository's trees, as Trees returns them
	Units []*LibraryUnit // the library units, each identity once
	// Demand are the library callables the repository's code names whose code the language can read: what the
	// summary pass summarises (LibrarySummaries).
	Demand []lang.LibraryCallable
	// Counts are coverage counters of the reading, by label, added to the unit's.
	Counts map[string]int64
	// Dependency is Dependencies.Dependency as the reading answers it (what the libraries read add to what the
	// manifests state: a package's dependency module known only from its held files); nil: the manifests' answer.
	Dependency func(pkg string) (Dependency, bool)
	// Published are the identities the repository's code imports the library units' declarations under, where they
	// differ from the units' own (lang.PublishedName), in the order of precedence: the catalogue's rules, which
	// name a library as its consumers import it, bind on the declarations by them (lang.Publisher).
	Published []lang.PublishedName
	// Emitted is what the reading keeps of the library files it emitted, for the summary pass of the same run: the
	// language gets it back in LibraryCode, so a library file is emitted once per run, whichever of the two reads
	// it first. It is the language's own value; the kit holds it until the run's summaries are done.
	Emitted any
}

// LibraryUnit is one unit of library code: one library file's needed declarations.
type LibraryUnit struct {
	ID      string       // the unit's identity: the package its declarations are named under (model.PackageID)
	Name    string       // its module name
	Dir     string       // the run path of its directory
	Library lang.Library // the dependency version it comes from
	File    lang.File    // the file as a file of the run: its run path, vendored
	Content []byte       // the file's bytes
	// Tree is the file's needed declarations, named under ID: no callable has a body (ctree.Func.NotImported, or a
	// declaration without one).
	Tree *ctree.File
}

// LibraryLanguage is a language on the kit that reads library source: it declares held dependencies
// (lang.LibraryAware) and the checkout's third-party code (lang.CheckoutLibraries, lang.ToolVendored).
type LibraryLanguage struct {
	*Language
}

// NewLibraries is the language of hooks h reading library source.
func NewLibraries(h Hooks) (*LibraryLanguage, error) {
	if _, ok := h.(Libraries); !ok {
		return nil, fmt.Errorf("%s reads no library source", h.Name())
	}
	if _, streamed := h.(Streamed); streamed {
		return nil, fmt.Errorf("%s: library source is not read beside a streamed reader", h.Name())
	}
	l, err := New(h)
	if err != nil {
		return nil, err
	}
	return &LibraryLanguage{Language: l}, nil
}

// WithLibraries returns the language declaring the held dependencies of libs (lang.LibraryAware).
func (l *LibraryLanguage) WithLibraries(libs *lang.Libraries) lang.Language {
	c := *l.Language
	c.libs = libs
	if p, ok := c.h.(PerRun); ok {
		c.h = p.ForRun()
	}
	return &LibraryLanguage{Language: &c}
}

// WithCheckoutLibraries returns the language reading the checkout's third-party files as library code
// (lang.CheckoutLibraries).
func (l *LibraryLanguage) WithCheckoutLibraries(files []lang.File) lang.Language {
	c := *l.Language
	c.checkout = files
	return &LibraryLanguage{Language: &c}
}

// ToolVendored reports a tool-ignored vendored file the language reads as library code (lang.ToolVendored).
func (l *LibraryLanguage) ToolVendored(p string) bool { return l.h.(Libraries).ToolVendored(p) }

// AdvisoryLibrary is the library a package an OSV report locks is in the language's units (lang.LibraryAware).
func (l *LibraryLanguage) AdvisoryLibrary(eco, name, version string) (lang.Library, bool, bool) {
	return l.h.(Libraries).AdvisoryLibrary(eco, name, version)
}

// Steps returns the language's contribution to a run: with the library summary pass when the language reads
// library callables' code.
func (l *LibraryLanguage) Steps() lang.Steps {
	s := &librarySteps{steps: &steps{l: l.Language}}
	if _, ok := l.h.(LibrarySummaries); ok {
		return &summarySteps{librarySteps: s}
	}
	return s
}

// librarySteps are the steps of a language that reads library source: steps stating the published names of its
// library units' declarations (lang.Publisher).
type librarySteps struct {
	*steps
}

// secPublished is a resolve unit output's record of published names (LibraryRead.Published).
const secPublished = secCounts + 2

// publishedRecord is the stored form of the published names, in order.
type publishedRecord struct {
	Pkg, Path, Module, Base, Name []model.StrIx
	Strings                       model.Strings
}

// addPublished writes the unit's published names, in the order given.
func addPublished(b *store.Builder, names []lang.PublishedName) error {
	if len(names) == 0 {
		return nil
	}
	r := &publishedRecord{}
	in := model.NewInterner(&r.Strings)
	for _, n := range names {
		r.Pkg, r.Path = append(r.Pkg, in.Intern(n.Pkg)), append(r.Path, in.Intern(n.Path))
		r.Module, r.Base, r.Name = append(r.Module, in.Intern(n.Module)), append(r.Base, in.Intern(n.Base)), append(r.Name, in.Intern(n.Name))
	}
	return b.Add(secPublished, 0, 0, r)
}

// PublishedNames are the published identities of the library declarations of the run's unit (lang.Publisher): the
// record its resolve output holds, in the language's order.
func (s *librarySteps) PublishedNames(resolved []run.Result) ([]lang.PublishedName, error) {
	var out []lang.PublishedName
	for _, r := range resolved {
		if r.State == run.StateFailed || r.Output == nil {
			continue
		}
		b, err := store.Parse(r.Output)
		if err != nil {
			return nil, fmt.Errorf("published names: %w", err)
		}
		k, ok := b.First(secPublished)
		if !ok {
			continue
		}
		var p publishedRecord
		if err := b.View(k, secPublished, &p); err != nil {
			return nil, fmt.Errorf("published names: %w", err)
		}
		n := len(p.Pkg)
		for _, col := range [][]model.StrIx{p.Path, p.Module, p.Base, p.Name} {
			if len(col) != n {
				return nil, fmt.Errorf("published names: %w: columns differ", store.ErrCorrupt)
			}
		}
		at := p.Strings.At
		for i := 0; i < n; i++ {
			out = append(out, lang.PublishedName{Pkg: at(p.Pkg[i]), Path: at(p.Path[i]), Module: at(p.Module[i]), Base: at(p.Base[i]), Name: at(p.Name[i])})
		}
	}
	return out, nil
}

// PlannedLibraries are the dependency versions the unit's imports look for in the held directory
// (lang.LibraryPlanner): once Resolve planned the unit, its files are emitted — the kit's parse step reads nothing,
// so the imports are known only from the emitter's trees — and the language reads their imports. The run's build
// emits them again in its resolve unit. None when the run reads no library.
func (s *librarySteps) PlannedLibraries(ctx context.Context) ([]lang.PlannedLibrary, error) {
	lh := s.libraries()
	if lh == nil || len(s.files) == 0 {
		return nil, nil
	}
	if s.src == nil {
		return nil, fmt.Errorf("%s: libraries planned before the resolve step", s.l.h.Name())
	}
	if m, ok := lh.(PlansByManifests); ok {
		return m.PlannedByManifests(s.libraryRun(s.src, nil))
	}
	outs, err := s.emit(ctx, nil, s.src, nil)
	if err != nil {
		return nil, err
	}
	var good []Output
	var failed []string
	for _, o := range outs {
		if o.Err != nil {
			failed = append(failed, o.Path)
			continue
		}
		good = append(good, o)
	}
	return lh.PlannedLibraries(good, failed, s.libraryRun(s.src, nil))
}

// LibraryEcosystems is the language's one (lang.LibraryPlanner).
func (s *librarySteps) LibraryEcosystems() []string {
	if m, ok := s.l.h.(PlansByManifests); ok {
		return m.LibraryEcosystems()
	}
	return []string{s.l.h.(Libraries).LibraryEcosystem()}
}

// libraries is the language's library reading for this run; nil when the language reads none or the run has none.
func (s *steps) libraries() Libraries {
	lh, ok := s.l.h.(Libraries)
	if !ok || s.l.libs == nil && len(s.l.checkout) == 0 {
		return nil
	}
	return lh
}

// libraryRun is the run as the language's library reading sees it; emit runs the unit's compiler on library files.
func (s *steps) libraryRun(src lang.Source, emit func(ctx context.Context, files []LibraryFile) ([]Output, error)) *LibraryRun {
	return &LibraryRun{Libs: s.l.libs, Checkout: s.l.checkout, Manifests: s.manifests, Source: src, emit: emit}
}

// libraryEmitter emits library files with the unit's compiler: a held file where it is, a checkout file from a
// copy under a directory of its own, removed by close.
type libraryEmitter struct {
	s    *steps
	ru   run.Unit // keeps each library file's emit record (emitRecorded); nil: none kept (the summary pass, a test)
	src  lang.Source
	comp Compiler
	dir  string // where checkout library files are written for the compiler; "" until one is
}

// emitOne is the compiler's emit of library file p under dir, reused from its emit record when the language emits a
// file alone (EmitsAlone) and le has a run unit: a library file is emitted as a repository file is, by its path and
// content, so a run whose libraries did not change emits none of them again (Sentry's main run and pull request head
// each emitted every library file the unit reads: 2m10s and 3m24s).
func (le *libraryEmitter) emitOne(ctx context.Context, dir, p string) ([]byte, error) {
	alone, ok := le.s.l.h.(EmitsAlone)
	if le.ru == nil || !ok {
		return le.comp.Emit(ctx, dir, p)
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		return nil, &run.ToolError{Err: fmt.Errorf("reading library file %s: %w", p, err)}
	}
	key := le.s.emitKey(p, model.Hash(sha256.Sum256(b)), alone)
	return emitRecorded(ctx, le.ru, "library emit "+p, key, func() ([]byte, error) { return le.comp.Emit(ctx, dir, p) })
}

func (le *libraryEmitter) close() error {
	if le.dir == "" {
		return nil
	}
	return os.RemoveAll(le.dir)
}

// emit runs the compiler on files, at the run's width, and returns the outputs in the order given.
func (le *libraryEmitter) emit(ctx context.Context, files []LibraryFile) ([]Output, error) {
	s := le.s
	var cost int64
	if m, ok := s.l.h.(EmitMemory); ok {
		cost = m.EmitMemory()
	}
	units := make([]capacity.Unit, len(files))
	dirs := make([]string, len(files))
	for i, f := range files {
		units[i] = capacity.Unit{Name: f.Path, Cost: cost}
		dirs[i] = f.Dir
		if f.Dir != "" {
			continue
		}
		if le.dir == "" {
			d, err := os.MkdirTemp("", "scrinia-kit-library-")
			if err != nil {
				return nil, err
			}
			le.dir = d
		}
		b, err := le.src.Read(f.Path)
		if err != nil {
			return nil, &run.ToolError{Err: err}
		}
		p := filepath.Join(le.dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return nil, err
		}
		dirs[i] = le.dir
	}
	outs := make([]Output, 0, len(files))
	err := capacity.Ordered(ctx, s.lim, capacity.ResolveMemory, s.l.h.Name()+" library emit", units, nil,
		func(ctx context.Context, i int) (Output, error) {
			b, err := le.emitOne(ctx, dirs[i], files[i].Path)
			if cerr := ctx.Err(); cerr != nil {
				return Output{}, cerr
			}
			return Output{Path: files[i].Path, Bytes: b, Err: err}, nil // a file that does not compile fails alone
		},
		func(_ int, o Output) error {
			outs = append(outs, o)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return outs, nil
}

// libraryUnit writes library unit lu: its file's declarations as a translate sub-unit, its unit fragment, and its
// publication record under the library origin.
func (s *steps) libraryUnit(ru run.Unit, lu *LibraryUnit) (*store.UnitRecord, error) {
	if lu.Tree == nil || lu.Tree.Path != lu.File.Path {
		return nil, fmt.Errorf("library unit %s: its tree is not its file's", lu.File.Path)
	}
	uf, err := newUnitFile(lu.File, 0, lu.Content)
	if err != nil {
		return nil, err
	}
	dw := &declWriter{ru: ru, l: s.l, pkg: lu.ID, file: lu.File, content: lu.Content}
	if tn, ok := s.l.h.(TagNames); ok {
		dw.tags = tn.TagNames()
	}
	// the declarations are keyed by what they are made of, as a repository file's are (translateFile): the tree's
	// digest, never the resolve unit's key
	td, err := ctree.Digest(lu.Tree)
	if err != nil {
		return nil, fmt.Errorf("library unit %s: the checked tree: %w", lu.File.Path, err)
	}
	v := s.l.Version()
	total := lang.NewCounters()
	res, err := ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitFile, Name: lu.File.Path},
		run.KeyOf([]byte("library decl"), v[:], []byte(lu.ID), []byte(lu.File.Path), lu.File.Content[:], []byte(lu.File.Class.String()), td[:]),
		func() ([]byte, error) {
			if lu.Tree.Err != nil {
				return nil, run.Fail(run.ClassDeterministic, model.ReasonInternalFailure, "reading the emitter output: %v", lu.Tree.Err)
			}
			frag, tasks, err := dw.fragment(lu.Tree)
			if err == nil && len(tasks) > 0 { // a defect of the language: it stops the run, as no unit's failure
				return nil, &run.ToolError{Err: fmt.Errorf("library unit %s: %d of its callables have a body (no library body is stored)", lu.File.Path, len(tasks))}
			}
			return frag, err
		})
	if err != nil {
		return nil, err
	}
	if res.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
		uf.Failed = append(uf.Failed, res)
	} else {
		uf.Subs = append(uf.Subs, res)
	}
	unitRes, err := ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitBuildUnit, Name: lu.File.Path + " [library]"},
		run.KeyOf([]byte("library unit fragment"), v[:], []byte(lu.ID)), func() ([]byte, error) { return s.unitFragment(lu.ID) })
	if err != nil {
		return nil, err
	}
	if unitRes.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
	}
	lib := lu.Library
	up := lang.NewUnitParts(lang.UnitHead{ID: lu.ID, Label: lu.File.Path, Config: "default", Name: lu.Name, Dir: lu.Dir, Lang: s.l.h.ID(),
		Library: &lib}, s.l.stamps(), partCeiling)
	return up.Publish(ru, []*lang.UnitFile{uf}, unitRes, total.Coverage())
}
