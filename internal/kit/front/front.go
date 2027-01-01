// Package front is the kit's one implementation of a language's steps (lang.Language, lang.Steps) for a language
// whose compiler adapter yields checked trees (kit/ctree): it plans the build unit, materialises the unit's files
// for the compiler, runs the language's emitter on every compiled file, writes each file's declarations and
// callables, lowers every body through kit/lower, and publishes the unit. A language supplies Hooks; it writes no
// steps, fragments, keys or publication of its own. Nothing here names a language.
package front

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Output is one compiled file's emitter output.
type Output struct {
	Path  string
	Bytes []byte
	// Decoded is what the language's Decoder made of Bytes, which are then nil; nil: Bytes are as the emitter wrote them
	Decoded any
	Err     error // the file did not compile: its own sub-unit fails with it, the unit's other files stand
}

// Compiler emits one file of a checkout materialised at dir. Emit is called for several files at once (the unit's
// files are emitted at the run's width): it keeps no state between calls. Its error is a *Rejected when the
// language's parser rejected the file, and the emitter's own failure otherwise.
type Compiler interface {
	Emit(ctx context.Context, dir, path string) ([]byte, error)
}

// Rejected is the error of an Emit whose file the language's own parser rejected: the file is not valid in its
// language, which the emitter states (Python's emitter by its exit status, clang's by the fatal mark of the tree it
// wrote). The file is then a failure of the input (parse recovery). Any other error of an Emit is the emitter's own
// failure (it crashed, was killed, or one of its checks failed): an internal failure of the indexer.
type Rejected struct {
	Err error
}

func (e *Rejected) Error() string { return e.Err.Error() }
func (e *Rejected) Unwrap() error { return e.Err }

// EmitMemory is what a language implements when one emit holds memory worth scheduling (a compiler process): the
// resident bytes of one Emit, a measured estimate. The unit's emits then run together only as far as the resolve
// memory budget holds them; a language without it is bounded by the run's width alone.
type EmitMemory interface {
	EmitMemory() int64
}

// Streamed is what a language implements when it reads its unit's emitter outputs one compiled file at a time
// (Reader). The kit then decodes each output in the unit of work that emitted it and releases its bytes there, and
// hands the files to the reader in path order: no output is held once it is decoded, and a decoded one only until
// the files before it are read. A language without it is handed every output of the unit at once (Hooks.Trees).
// The unit is charged what it holds as it reads (emit): each emit's estimate (EmitMemory) from its start until its
// adding, and what the reader keeps of the outputs added (Reader.Held) from then on; it stops at its budget
// (run.Spec.StopAtBudget) rather than hold more than its step's budget of the run's claim.
type Streamed interface {
	Reader() Reader
}

// Decoder is what a language that reads its unit's outputs together (no Streamed) implements when each output is first read
// into a form of its own, by itself. A batch's outputs (Batched) are then decoded where they are emitted, so side by side at
// the width of the emit's fan-out, and handed on in that form (Output.Decoded), their bytes released. Decode is called for
// several files at once; an output it cannot read is the language's to record in what it returns, which is not nil.
type Decoder interface {
	Decode(b []byte) any
}

// ConfigReader is a Reader that also reads the unit's build files (Configured): it is given them, by path, before the first
// output.
type ConfigReader interface {
	ReadConfig(config map[string][]byte)
}

// Unreadable is a Reader that can say, once its trees are made, which functions it read only in part, and the headers
// whose absence is why: the run's coverage states both (UnreadFunctions, AbsentHeader), and its last lines.
type Unreadable interface {
	Unreadable() (functions int, headers []string)
}

// The coverage lines of an Unreadable: the first's number is of functions, each of the second ends in a header's name.
const (
	UnreadFunctions = "functions with a part that was not read"
	AbsentHeader    = "header not found: "
)

// Reader reads one unit's emitter outputs into its checked trees.
type Reader interface {
	// Decode reads one compiled file's output and returns what adds it to the unit. It is called for several files
	// at once and changes nothing the reader holds; the function it returns is called once, in path order, never
	// beside another. An output that cannot be read is the reader's to record: its file's tree carries the reason
	// (ctree.File.Err), as with Hooks.Trees.
	Decode(o Output) (add func())
	// Trees is Hooks.Trees of the outputs added.
	Trees() ([]*ctree.File, error)
	// Held is the heap bytes the reader holds of the outputs added so far, a measured estimate the unit is charged
	// (emit): it grows with each output added and is called between adds, never beside one.
	Held() int64
}

// Batched is a language whose compiler reads a batch of the unit's files in one process: it resolves a file against
// the other files of its program, and its start costs more than one file's work (javac). The
// unit's compiled files are emitted in batches of contiguous paths (batches), each holding its estimate of the
// resolve memory budget while it runs.
type Batched interface {
	// BatchMemory is the resident bytes of one compiler process over n files, reading context files beside them for
	// their declarations: a measured estimate.
	BatchMemory(n, context int) int64
	// Context is the most files of the unit, materialised at dir, that a process reads beside its batch: the files
	// its compiler cannot find by a name it resolves, which every batch then reads, so a file's output does not
	// depend on the batch it is in.
	Context(dir string, unit []string) (int, error)
	// MinBatch is the fewest files worth a process of their own: the process's start against one file's work.
	MinBatch() int
	// EmitBatch emits paths, files of the checkout materialised at dir, in one compiler process holding at most mem
	// bytes, calling out with each file's output in paths' order. unit is every compiled file of the unit (where the
	// compiler finds what paths name). A file the language's parser rejected is its own
	// output's error (a *Rejected). EmitBatch's error is the process's own failure: every file of the batch it
	// handed out no output for fails with it.
	EmitBatch(ctx context.Context, dir string, unit, paths []string, mem int64, out func(path string, b []byte, err error) error) error
}

// Configured is a language whose build is configured by files of the checkout (C/C++'s compile_commands.json, its
// build files): Config names the paths to read for the unit's files (a missing one is absent), and Build makes the
// unit's compiler from what they hold. The configuration's bytes are part of the unit's key.
type Configured interface {
	Config(files []lang.File) []string
	Build(files []lang.File, config map[string][]byte) (Compiler, error)
}

// Dependencies is a language on the kit that reads its own manifests and lockfiles: the files it
// names are read with the unit (and hash into its key), give the module portion, and name the dependency module of
// each library package the unit's code refers to (its external import rows: link's demand list reads them).
type Dependencies interface {
	// Manifests are the checkout-relative paths of the manifests and lockfiles it may read, given its claimed files;
	// a path absent from the checkout is skipped.
	Manifests(files []string) []string
	// Modules is the module portion those files state (nil contents: none present).
	Modules(contents map[string][]byte) (*model.ModuleFacts, error)
	// Dependency is the dependency module library package pkg belongs to, at the selected version; ok false when
	// the files name none.
	Dependency(contents map[string][]byte, pkg string) (d Dependency, ok bool)
}

// NamesManifests is a language whose manifests name others (a pom its modules and its parent): paths that no file of the language
// stands below.
type NamesManifests interface {
	Dependencies
	// MoreManifests are the checkout-relative paths that the manifests read so far name; one that is read or absent is passed over.
	MoreManifests(contents map[string][]byte) []string
}

// Dependency is a dependency module at its selected version ("" when no lock entry selects one). Reason, when set,
// is why the package's declarations are not known though its module is (its code is foreign, its file was not
// read): the package's import row is Open with it.
type Dependency struct {
	Ecosystem, Name, Version string
	Reason                   model.Reason
}

// Hooks are what a language on the kit supplies. It compiles its files either itself (a Compiler) or through the
// compiler its build configuration makes (Configured).
type Hooks interface {
	ID() model.LanguageID
	Name() string
	// Package is the identity of the build unit every repository declaration of the language is named under.
	Package() string
	// Code is the version of the code the language runs (codeversion: its package's closure, the kit's included,
	// with any package it composes that its own does not import): its version.
	Code() ([32]byte, error)
	// Emitter is the identity of the compiler and emitter the language runs (part of its version).
	Emitter() []byte
	Claims(path string) bool
	Classify(path string, content []byte) (lang.Classification, error)
	// Compiled reports whether a claimed file is compiled on its own (a translation input), not only included.
	Compiled(path string) bool
	// Trees reads the emitter outputs of the unit's compiled files into one checked tree per file that declares
	// anything, each declaration once (a header's declarations are read from every file including it).
	Trees(outs []Output) ([]*ctree.File, error)
	// Rows is the language's construct table.
	Rows() []translate.Row
	// FunctionRow is the row of Rows of a function definition: the anchor of the Absent body stored for a callable
	// whose translation passed the MaxOpsPerCallable fuse.
	FunctionRow() uint16
	Runtime(pkg string) bool
	EntryRuns(role model.CallableRole) model.EntryRuns
	// Profile is what the language does where languages differ (lang.Language).
	Profile() model.Profile
	// Access is what the language's files state of their declarations' visibility (model.FileHeader.Access):
	// DeclaredAccessStated, each callable, type, field and global the language gives one carries its Visibility
	// (ctree); DeclaredAccessNone, the language declares none and every Visibility is zero.
	Access() model.DeclaredAccess
}

// RecordValues is a language whose classes are held by value (C and C++): a value of a class type is the object
// itself, never a reference to one. The types the kit spells for its classes (a method's receiver, a class's
// definitions, its bases) are then the ones its trees give them (ctree.TypeRef.Value).
type RecordValues interface {
	RecordValues() bool
}

// Language is a language on the kit.
type Language struct {
	h       Hooks
	version [32]byte
	rows    map[uint16]translate.Row
	// the run's library code, of a language that reads it (LibraryLanguage): its held dependencies and the
	// checkout's third-party files
	libs     *lang.Libraries
	checkout []lang.File
}

// recordValues reports whether l's classes are held by value (RecordValues).
func (l *Language) recordValues() bool {
	r, ok := l.h.(RecordValues)
	return ok && r.RecordValues()
}

// New is the language of hooks h, its version derived from the code it runs (Hooks.Code: the kit, the shared
// language code and the translate helpers are in its closure) and its emitter's identity.
func New(h Hooks) (*Language, error) {
	_, compiles := h.(Compiler)
	_, batched := h.(Batched)
	if _, configured := h.(Configured); !compiles && !configured && !batched {
		return nil, fmt.Errorf("%s compiles its files neither itself nor through a build configuration", h.Name())
	}
	code, err := h.Code()
	if err != nil {
		return nil, fmt.Errorf("%s code version: %w", h.Name(), err)
	}
	hs := sha256.New()
	hs.Write([]byte("code\n"))
	hs.Write(code[:])
	hs.Write(h.Emitter())
	var v [32]byte
	copy(v[:], hs.Sum(nil))
	rows := map[uint16]translate.Row{}
	for _, r := range h.Rows() {
		if _, dup := rows[r.No]; dup || r.No == 0 {
			return nil, fmt.Errorf("%s: construct row %d is zero or repeated", h.Name(), r.No)
		}
		rows[r.No] = r
	}
	return &Language{h: h, version: v, rows: rows}, nil
}

// ID is the language's identity.
func (l *Language) ID() model.LanguageID { return l.h.ID() }

// UnsetField is what the hooks state an unset field holds (lang.UnsetFields); unstated where they do not.
func (l *Language) UnsetField() store.UnsetField {
	if u, ok := l.h.(lang.UnsetFields); ok {
		return u.UnsetField()
	}
	return store.UnsetInvalid
}

// Name is its display name.
func (l *Language) Name() string { return l.h.Name() }

// Version is its version.
func (l *Language) Version() [32]byte { return l.version }

// Claims reports whether path is the language's.
func (l *Language) Claims(path string) bool { return l.h.Claims(path) }

// Classify classifies a claimed file.
func (l *Language) Classify(path string, content []byte, _ lang.Tree) (lang.Classification, error) {
	return l.h.Classify(path, content)
}

// IncludedOnly reports a claimed file that is no translation input: it is read where a compiled file includes it
// (lang.Included).
func (l *Language) IncludedOnly(path string) bool { return l.h.Claims(path) && !l.h.Compiled(path) }

// Runtime reports the language's runtime packages.
func (l *Language) Runtime(pkg string) bool { return l.h.Runtime(pkg) }

// EntryRuns states how often an entry of role runs.
func (l *Language) EntryRuns(role model.CallableRole) model.EntryRuns { return l.h.EntryRuns(role) }

// Profile is the language's profile, as its package declares it.
func (l *Language) Profile() model.Profile { return l.h.Profile() }

// Dialects are the dialects the hooks declare a profile for (lang.Dialects); none where they declare none.
func (l *Language) Dialects() []lang.Dialect {
	if d, ok := l.h.(lang.Dialects); ok {
		return d.Dialects()
	}
	return nil
}

// DialectOf is the dialect the hooks say the file at path is compiled as (lang.Dialects); "" where they say none.
func (l *Language) DialectOf(path string) string {
	if d, ok := l.h.(lang.Dialects); ok {
		return d.DialectOf(path)
	}
	return ""
}

// FileModules is false for every language on the kit: its declarations are named under the one program package
// (Hooks.Package; declWriter writes every file's under it), never under a file's path.
func (l *Language) FileModules() bool { return false }

// Steps returns the language's contribution to a run.
func (l *Language) Steps() lang.Steps { return &steps{l: l} }

func (l *Language) stamps() store.Stamps { return store.NewStamps(uint16(l.h.ID())) }

type steps struct {
	l         *Language
	files     []lang.File          // every claimed file, in path order
	byPath    map[string]lang.File // files by path
	lim       *capacity.Limits     // the run's limits: the width and memory budget the unit's emits run under
	admitted  int64                // what admission holds for the unit (capacity.Held of its cost): its charge before it grows
	config    map[string][]byte    // the build configuration files present (Configured)
	manifests map[string][]byte    // the manifests and lockfiles present (Dependencies)
	libKey    [][]byte             // what the unit's key holds of the run's libraries (Libraries.LibraryKey)
	src       lang.Source          // reads the checkout: the source Resolve planned the unit over
	emitted   any                  // what the unit's library reading kept of the files it emitted (LibraryRead.Emitted)
	processes atomic.Int64         // the compiler processes this unit's emit started (a Batched language's)
}

// Parse has no per-file work: the compiler reads a file together with what it includes, inside the resolve unit.
// Each file's unit records its identity so a changed file changes the run's parse results.
func (s *steps) Parse(files []lang.File, _ lang.Source, _ *capacity.Limits) run.Step {
	st := run.Step{Stage: model.StageParse, Memory: capacity.DiscoverMemory}
	for _, f := range files {
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageParse, Kind: run.UnitFile, Name: f.Path},
			Cost: f.Size,
			Key: func([]run.Result) (run.Key, error) {
				v := s.l.Version()
				return run.KeyOf(v[:], []byte(f.Path), f.Content[:]), nil
			},
			Work: func(context.Context, run.Unit, []run.Result) ([]byte, error) {
				return append([]byte(nil), f.Content[:]...), nil
			},
			PlanRuns: true,
		})
	}
	return st
}

// noFile reports a read of a build configuration or manifest path that holds no such file: nothing is there, or
// a directory is (liboqs's scripts/copy_from_upstream/CMakeLists.txt is a directory of CMake fragments, not the
// directory's build script).
func noFile(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, lang.ErrDirectory)
}

// Resolve plans one build unit holding every file of the language.
func (s *steps) Resolve(_ context.Context, files []lang.File, parsed []run.Result, src lang.Source, lim *capacity.Limits) (run.Step, error) {
	if len(parsed) != len(files) {
		return run.Step{}, fmt.Errorf("resolve: %d parse results for %d files", len(parsed), len(files))
	}
	s.lim, s.src = lim, src
	s.files = append([]lang.File(nil), files...)
	sort.Slice(s.files, func(i, j int) bool { return s.files[i].Path < s.files[j].Path })
	s.config = map[string][]byte{}
	if c, ok := s.l.h.(Configured); ok {
		for _, p := range c.Config(s.files) {
			b, err := src.Read(p)
			switch {
			case noFile(err):
			case err != nil:
				return run.Step{}, fmt.Errorf("reading build configuration %s: %w", p, err)
			default:
				s.config[p] = b
			}
		}
	}
	s.manifests = map[string][]byte{}
	if d, ok := s.l.h.(Dependencies); ok {
		paths := make([]string, len(s.files))
		for i, f := range s.files {
			paths[i] = f.Path
		}
		if err := s.readManifests(src, d, d.Manifests(paths)); err != nil {
			return run.Step{}, err
		}
	}
	st := run.Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory}
	if len(files) == 0 {
		return st, nil
	}
	s.libKey = nil
	if lh := s.libraries(); lh != nil {
		key, err := lh.LibraryKey(s.libraryRun(src, nil))
		if err != nil {
			return run.Step{}, fmt.Errorf("the libraries of the run: %w", err)
		}
		s.libKey = append([][]byte{[]byte("libraries")}, key...)
	}
	var cost int64
	for _, f := range s.files {
		cost += f.Size
	}
	s.admitted = capacity.Held(lim, capacity.ResolveMemory, cost)
	_, streamed := s.l.h.(Streamed)
	st.Units = append(st.Units, run.Spec{
		ID:   run.UnitID{Step: model.StageResolve, Kind: run.UnitBuildUnit, Name: s.l.h.Package()},
		Cost: cost,
		// a Streamed language's unit is charged what it holds as it reads (emit): past its budget it stops, naming
		// the claim it needs, rather than run beyond the run's claim
		StopAtBudget: streamed,
		// the key holds every file: its reuse on a change is its files' sub-units, kept with the generation
		SubsKept: true,
		Key:      func([]run.Result) (run.Key, error) { return s.unitKey(), nil },
		Work:     func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) { return s.work(ctx, ru, src) },
	})
	return st, nil
}

// readManifests reads the manifests at paths, and those that they name (NamesManifests).
func (s *steps) readManifests(src lang.Source, d Dependencies, paths []string) error {
	named, _ := d.(NamesManifests)
	tried := map[string]bool{}
	for len(paths) > 0 {
		read := false
		for _, p := range paths {
			if tried[p] {
				continue
			}
			tried[p] = true
			b, err := src.Read(p)
			switch {
			case noFile(err):
			case err != nil:
				return fmt.Errorf("reading manifest %s: %w", p, err)
			default:
				s.manifests[p], read = b, true
			}
		}
		if named == nil || !read {
			return nil
		}
		paths = named.MoreManifests(s.manifests)
	}
	return nil
}

// unitKey is the unit's key: the language's own version and every file the unit holds. No stored version (model shape,
// store layout): an output another layout wrote is read by name.
func (s *steps) unitKey() run.Key {
	v := s.l.Version()
	parts := [][]byte{v[:], []byte(s.l.h.Package())}
	for _, f := range s.files {
		parts = append(parts, []byte(f.Path), f.Content[:], []byte(f.Class.String()))
	}
	for _, p := range sortedConfig(s.config) {
		h := sha256.Sum256(s.config[p])
		parts = append(parts, []byte("config"), []byte(p), h[:])
	}
	for _, p := range sortedConfig(s.manifests) {
		h := sha256.Sum256(s.manifests[p])
		parts = append(parts, []byte("manifest"), []byte(p), h[:])
	}
	parts = append(parts, s.libKey...)
	return run.KeyOf(parts...)
}

// UnitFiles are the unit's files.
func (s *steps) UnitFiles(i int) ([]string, error) {
	if i != 0 || len(s.files) == 0 {
		return nil, fmt.Errorf("unit files of resolve unit %d: no such unit", i)
	}
	out := make([]string, 0, len(s.files))
	for _, f := range s.files {
		out = append(out, f.Path)
	}
	return out, nil
}

// Modules is the module portion of a language reading its manifests (Dependencies); none otherwise.
func (s *steps) Modules() (*model.ModuleFacts, error) {
	d, ok := s.l.h.(Dependencies)
	if !ok || len(s.manifests) == 0 {
		return nil, nil
	}
	return d.Modules(s.manifests)
}

// Focus: the kit has no focused translation yet; asking for one fails loudly.
func (s *steps) Focus(run.Step, string) (run.Step, bool, error) {
	return run.Step{}, false, fmt.Errorf("%s: focus is not built on the kit", s.l.h.Name())
}

// Explain: see Focus.
func (s *steps) Explain(io.Writer, func(io.Writer, []lang.ExplainBody, int) error) error {
	return fmt.Errorf("%s: explain is not built on the kit", s.l.h.Name())
}

func sortedConfig(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
