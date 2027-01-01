// Package heldfixture indexes a small hand-written checkout and holds its generation, handing a test the one way in
// (query.Reader). It is the one fixture loader of the index's readers: a consumer's test (a detector's) writes its
// program as a txtar archive, and the answer it expects from the program's source.
package heldfixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/config"
	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/ruby"
	"github.com/corbulo-ai/scrinia/internal/lang/ruby/rbemit"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/pipeline"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/registry"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Held is a held fixture: the reader over its one generation, and the units that failed while it was indexed (by
// step and unit name, sorted). A fixture whose open fact is a failed unit names it here; any other fixture has none.
type Held struct {
	Reader query.Reader
	Graph  *memgraph.Graph // the held graph Reader reads, for a test that runs a written query on it
	Failed []string
}

// Archive is a fixture archive's files (path → content) and its comment (fixture.Archive).
type Archive fixture.Archive

// Read reads the txtar archive at path (fixture.ReadArchive).
func Read(tb testing.TB, path string) Archive {
	tb.Helper()
	a, err := fixture.ReadArchive(path)
	if err != nil {
		tb.Fatalf("heldfixture: %v", err)
	}
	return Archive(a)
}

// Hold indexes files as one checkout, publishes its generation and holds it. A run that fails, a publication that
// does not happen or a load that fails fails the test; a unit that fails alone is reported in Failed. Java is not
// among its languages, as it is not among index-build's unless -java names a JDK: a .java file is a file no
// language claims (HoldJava indexes it).
func Hold(tb testing.TB, files map[string]string) *Held {
	tb.Helper()
	return hold(tb, files, Libs(tb))
}

// HoldLibraries is Hold with the libraries of its own in place of the fixtures' (Libs): their files by their path below the
// held directory ("go/example.com/a/@v/v1.0.0/a.go"), a version's VERIFIED stating the hash the checkout's lock has of it.
func HoldLibraries(tb testing.TB, files, libraries map[string]string) *Held {
	tb.Helper()
	dir := tb.TempDir()
	for p, c := range libraries {
		at := filepath.Join(dir, filepath.FromSlash(p))
		must(tb, "a library's directory", os.MkdirAll(filepath.Dir(at), 0o755))
		must(tb, "a library's file", os.WriteFile(at, []byte(c), 0o644))
	}
	return hold(tb, files, dir)
}

// HoldJava is Hold with Java among the languages, read with the machine's JDK 21 (JavaLanguages).
func HoldJava(tb testing.TB, files map[string]string) *Held {
	tb.Helper()
	jl, err := JavaLanguages()
	must(tb, "Java (a JDK 21 java on PATH)", err)
	return hold(tb, files, Libs(tb), jl...)
}

// HoldJavaLibraries is HoldJava with the libraries held below dir in place of the fixtures'.
func HoldJavaLibraries(tb testing.TB, files map[string]string, dir string) *Held {
	tb.Helper()
	jl, err := JavaLanguages()
	must(tb, "Java (a JDK 21 java on PATH)", err)
	return hold(tb, files, dir, jl...)
}

// HoldRuby is Hold with Ruby among the languages, read with the machine's Ruby of a release the front end is written for.
// Hold leaves it out as index-build does unless -ruby names an interpreter.
func HoldRuby(tb testing.TB, files map[string]string) *Held {
	tb.Helper()
	rl, err := rubyLangs()
	must(tb, "Ruby ("+rubyCommand+" on PATH)", err)
	return hold(tb, files, Libs(tb), rl...)
}

// HoldRubyFailing is HoldRuby where the translation of every method called name fails, as a defect of the front end makes
// it fail.
func HoldRubyFailing(tb testing.TB, files map[string]string, name string) *Held {
	tb.Helper()
	p, err := osexec.LookPath(rubyCommand)
	must(tb, "Ruby ("+rubyCommand+" on PATH)", err)
	rb, err := rbemit.New(context.Background(), p)
	must(tb, "Ruby's emitter", err)
	h, err := ruby.Hooks(rb)
	must(tb, "Ruby", err)
	l, err := front.New(failingRuby{h, name})
	must(tb, "Ruby on the kit", err)
	return hold(tb, files, Libs(tb), l)
}

// failingRuby is Ruby unable to translate the methods called name.
type failingRuby struct {
	*ruby.Language
	name string
}

func (f failingRuby) TreesFailed(outs []front.Output, failed []string, manifests map[string][]byte) ([]*ctree.File, error) {
	files, err := f.Language.TreesFailed(outs, failed, manifests)
	for _, file := range files {
		for _, t := range file.Types {
			for _, m := range t.Methods {
				if m.Name == f.name {
					m.Err = errors.New("no translation of its body")
				}
			}
		}
	}
	return files, err
}

// hold indexes files, their libraries held in directory held, with more among the languages.
func hold(tb testing.TB, files map[string]string, held string, more ...lang.Language) *Held {
	tb.Helper()
	ctx := context.Background()
	root := tb.TempDir()
	cfg := config.Config{Checkout: filepath.Join(root, "checkout"), Out: filepath.Join(root, "out"),
		Cache: filepath.Join(root, "cache"), Scratch: filepath.Join(root, "scratch"), Project: "p", Repository: "r",
		Commit: "c", Claim: claim, Width: 1, CacheBound: cacheBound, ScratchBound: scratchBound,
		Store: filepath.Join(root, "store"), Retain: 1}
	must(tb, "the configuration", cfg.Validate(capacity.MinClaimBytes()))
	langs, err := registry.Languages()
	must(tb, "the languages", err)
	if cFamily(files) {
		cl, err := clangLangs()
		must(tb, "C and C++ (clang 14 with its llvm-config on PATH)", err)
		langs = append(langs, cl...)
	}
	langs = append(langs, more...)
	if hasExt(files, ".py") {
		py, err := pythonLangs()
		must(tb, "Python (python3 on PATH)", err)
		langs = append(langs, py...)
	}
	formats, err := registry.Formats()
	must(tb, "the formats", err)
	cat, err := registry.Catalogue()
	must(tb, "the catalogue", err)
	lib, err := registry.Library(cat)
	must(tb, "the library", err)
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	must(tb, "the limits", err)
	exec, err := run.Open(cfg, lim, run.Options{Mode: run.ModeRun, Clock: fixedClock{}})
	must(tb, "opening the run", err)
	dir := store.Dir{Root: cfg.Store}
	pins, err := dir.OpenPins(cfg.Project)
	must(tb, "the pins", err)
	dir.Pins = pins
	pub := &store.Publication{Source: dir, Project: cfg.Project, Repository: cfg.Repository, Commit: cfg.Commit}
	// as index-build -libraries does: the fixtures' required modules declared from the declaration-only held modules
	// declgen writes (Libs)
	libs := &lang.Libraries{Held: held}
	_, runErr := pipeline.RunLibraries(ctx, exec, &source{files: files}, nil, lang.WithLibraries(langs, libs), formats, cat, lib, lim, pub,
		&pipeline.Libraries{Held: libs.Held})
	outcome := run.OutcomeCompleted
	if runErr != nil {
		outcome = run.OutcomeToolFailure
	}
	rep, err := exec.Close(outcome)
	must(tb, "closing the run", err)
	must(tb, "the run", runErr)
	must(tb, "closing the pins", pins.Close())
	h := &Held{}
	for _, s := range rep.Steps {
		if s.Failed > 0 {
			h.Failed = append(h.Failed, fmt.Sprintf("%v: %d failed", s.Stage, s.Failed))
		}
	}
	sort.Strings(h.Failed)
	p, err := store.Latest(ctx, dir, cfg.Project, cfg.Repository, 0)
	must(tb, "the published generation", err)
	g, err := store.OpenGeneration(ctx, dir, p)
	must(tb, "opening the generation", err)
	tb.Cleanup(func() {
		if err := g.Close(); err != nil {
			tb.Errorf("heldfixture: closing the generation: %v", err)
		}
	})
	gr, _, err := memgraph.Profile(ctx, g, lim, nil, nil)
	must(tb, "holding the generation", err)
	must(tb, "the held graph's schema", gr.CheckSchema())
	h.Reader, h.Graph = memgraph.NewReader(gr), gr
	return h
}

// Libs is the absolute held directory of the test fixtures' library modules (heldfixture/libs: declaration-only
// modules at the real module paths and versions the fixtures require, written by internal/internal/declgen).
func Libs(tb testing.TB) string {
	tb.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		tb.Fatal("heldfixture: no source path of its own")
	}
	if filepath.IsAbs(file) {
		return filepath.Join(filepath.Dir(file), "libs")
	}
	// Built with -trimpath: the path begins with the module's name, no folder is in it.
	dir, err := os.Getwd()
	if err != nil {
		tb.Fatalf("heldfixture: the folder the test runs in: %v", err)
	}
	libs, err := libsAbove(dir)
	if err != nil {
		tb.Fatal(err)
	}
	return libs
}

// libsAbove is the libs directory of the checkout that dir lies in: a test runs in its package's folder, below the
// module's root.
func libsAbove(dir string) (string, error) {
	for at := dir; ; at = filepath.Dir(at) {
		libs := filepath.Join(at, "internal", "heldfixture", "libs")
		if info, err := os.Stat(libs); err == nil && info.IsDir() {
			return libs, nil
		}
		if at == filepath.Dir(at) {
			return "", fmt.Errorf("heldfixture: no internal/heldfixture/libs in %s or above it", dir)
		}
	}
}

// HoldArchive reads the archive at path and holds it.
func HoldArchive(tb testing.TB, path string) (*Held, Archive) {
	tb.Helper()
	a := Read(tb, path)
	return Hold(tb, a.Files), a
}

// HoldArchiveJava reads the archive at path and holds it with Java among the languages (HoldJava).
func HoldArchiveJava(tb testing.TB, path string) (*Held, Archive) {
	tb.Helper()
	a := Read(tb, path)
	return HoldJava(tb, a.Files), a
}

// cFamilyExts are the file extensions of C and C++ source and headers: a fixture holding one is indexed with the
// two clang languages too (index-build adds them only where a clang toolchain is configured).
var cFamilyExts = map[string]bool{".c": true, ".h": true, ".cc": true, ".cpp": true, ".cxx": true, ".hpp": true, ".hh": true}

func cFamily(files map[string]string) bool {
	for name := range files {
		if cFamilyExts[filepath.Ext(name)] {
			return true
		}
	}
	return false
}

func hasExt(files map[string]string, ext string) bool {
	for name := range files {
		if filepath.Ext(name) == ext {
			return true
		}
	}
	return false
}

// pythonLangs is Python on the kit, run by the machine's python3 (index-build adds it only where -python names one).
var pythonLangs = sync.OnceValues(func() ([]lang.Language, error) {
	p, err := osexec.LookPath("python3")
	if err != nil {
		return nil, err
	}
	return registry.PythonLanguages(context.Background(), p)
})

// rubyCommand is the interpreter Ruby is read with.
const rubyCommand = "ruby3.4"

// rubyLangs is Ruby on the kit, run by the machine's rubyCommand.
var rubyLangs = sync.OnceValues(func() ([]lang.Language, error) {
	p, err := osexec.LookPath(rubyCommand)
	if err != nil {
		return nil, err
	}
	return registry.RubyLanguages(context.Background(), p)
})

// JavaLanguages is Java on the kit, read with the machine's JDK 21 (index-build adds it only where -java names one),
// its emitter compiled once into the tests' emitter directory (EmitterDir).
var JavaLanguages = sync.OnceValues(func() ([]lang.Language, error) {
	p, err := osexec.LookPath("java")
	if err != nil {
		return nil, err
	}
	if p, err = filepath.Abs(p); err != nil {
		return nil, err
	}
	dir, err := EmitterDir()
	if err != nil {
		return nil, err
	}
	return registry.JavaLanguages(context.Background(), p, dir)
})

// clangLangs are C and C++ on the kit, run by the machine's clang with the emitter built once per process.
var clangLangs = sync.OnceValues(func() ([]lang.Language, error) {
	var paths []string
	for _, name := range []string{"clang-14", "clang++-14", "llvm-config-14"} {
		p, err := osexec.LookPath(name)
		if err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	dir, err := EmitterDir()
	if err != nil {
		return nil, err
	}
	return registry.ClangLanguages(context.Background(), paths[0], paths[1], paths[2], dir)
})

// EmitterDir is the directory tests build the clang emitter plugin into and find it in: the user's cache directory,
// so one build (about 30 s) serves every test process whatever temporary directory the process runs under (the
// e2e package runs on a memory filesystem of its own: TestMain).
func EmitterDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("the user cache directory the clang emitter is built in: %w", err)
	}
	return filepath.Join(cache, "scrinia-emitters"), nil
}

// The fixture run's claim and bounds: a fixture checkout is a handful of small files.
const (
	claim        = 1 << 28
	cacheBound   = 1 << 40
	scratchBound = 1 << 30
)

func must(tb testing.TB, what string, err error) {
	tb.Helper()
	if err != nil {
		tb.Fatalf("heldfixture: %s: %v", what, err)
	}
}

// fixedClock is the fixture run's clock: a fixed instant, so nothing a fixture holds depends on when it ran.
type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Unix(0, 0).UTC() }

// source is a checkout held in memory.
type source struct{ files map[string]string }

func (s *source) Entries(context.Context) ([]discover.Entry, error) {
	out := make([]discover.Entry, 0, len(s.files))
	for p, b := range s.files {
		out = append(out, discover.Entry{Path: p, Kind: discover.EntryRegular, Size: int64(len(b))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (s *source) Read(p string) ([]byte, error) {
	b, ok := s.files[p]
	if !ok {
		return nil, fmt.Errorf("heldfixture: no file %s: %w", p, fs.ErrNotExist)
	}
	return []byte(b), nil
}

// Glob lists the archives matching pattern under dir (sorted); none fails the test.
func Glob(tb testing.TB, dir, pattern string) []string {
	tb.Helper()
	m, err := filepath.Glob(filepath.Join(dir, pattern))
	must(tb, "listing "+dir, err)
	if len(m) == 0 {
		tb.Fatalf("heldfixture: no fixture %s in %s", pattern, dir)
	}
	sort.Strings(m)
	return m
}

// Name is a fixture's name: its file name without the .txtar extension.
func Name(path string) string { return strings.TrimSuffix(filepath.Base(path), ".txtar") }

// Blocked is the index gap a fixture states it waits on (fixture.ParseBlocked; "" for none). A test skips it,
// naming the gap.
func (a Archive) Blocked() string { return fixture.ParseBlocked(a.Comment) }

// KnownFailure is the issue a fixture states its detector answers wrongly today ("known-failure: #<issue> <why>" in
// its comment; "" for none): its wants are the source's answer, and the fix of the issue gives it. A test runs it,
// skips it naming the issue while the detector's answer differs, and fails once they agree, so the fix deletes the
// line (and its entry in the conformance walk ratchet, testdata/walk-ratchet.txt). A known-failure line without an
// issue number and a reason fails the test.
func (a Archive) KnownFailure(tb testing.TB) string {
	tb.Helper()
	issue, err := fixture.ParseKnownFailure(a.Comment)
	must(tb, "the known-failure line", err)
	return issue
}

// Today are the answers a fixture stating a known failure says its detector gives today (fixture.ParseToday); one
// stating none fails the test.
func (a Archive) Today(tb testing.TB) []Want {
	tb.Helper()
	ws, err := fixture.ParseToday(a.Comment)
	must(tb, "the today lines", err)
	return ws
}

// Want is one answer a fixture states in its archive comment (fixture.Want).
type Want = fixture.Want

// Wants are the answers the archive's comment states (fixture.ParseWants); a fixture stating none fails the test.
func (a Archive) Wants(tb testing.TB) []Want {
	tb.Helper()
	ws, err := fixture.ParseWants(a.Comment)
	must(tb, "the want lines", err)
	return ws
}

// WantLines are the answers ws as lines (fixture.WantLines): what Lines gives for candidates that match them.
func WantLines(ws []Want) []string { return fixture.WantLines(ws) }

// Lines describes each candidate as a want line does (fixture.CandidateLines), sorted.
func Lines[C json.Marshaler](tb testing.TB, cs []C, ws []Want) []string {
	tb.Helper()
	records := make([]json.RawMessage, 0, len(cs))
	for _, cand := range cs {
		b, err := cand.MarshalJSON()
		must(tb, "writing a candidate", err)
		records = append(records, b)
	}
	out, err := fixture.CandidateLines(records, ws)
	must(tb, "reading the candidates", err)
	return out
}

// Ruled are the callees the index catalogue rules, as (module, receiver type, name) triples, sorted: the exact
// library identities a detector-side table is checked against.
func Ruled(tb testing.TB) [][3]string {
	tb.Helper()
	cat, err := registry.Catalogue()
	must(tb, "the catalogue", err)
	var out [][3]string
	for _, c := range cat.Ruled() {
		out = append(out, [3]string{c.Pkg, c.Recv, c.Name})
	}
	slices.SortFunc(out, func(a, b [3]string) int {
		return strings.Compare(a[0]+"\x00"+a[1]+"\x00"+a[2], b[0]+"\x00"+b[1]+"\x00"+b[2])
	})
	return out
}
