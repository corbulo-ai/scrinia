// Package lang is the interface every language package implements, and the language-neutral vocabulary discover
// and the pipeline use to talk to them. Nothing here names a language.
package lang

import (
	"context"
	"errors"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
	"io"
	"path"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// ExplainBody is one body of an explained function group, with what derivation needs of its declaration.
type ExplainBody struct {
	Name  string      // callable name in its unit
	Body  *model.Body // the body
	Ord   uint32      // closure ordinal; 0 for the top-level callable
	Lines uint32      // source lines it spans
	// Nesting is its nesting depth (model.Callables.Nesting).
	Nesting uint32
}

// ErrExplainTarget is returned by Explain when the target names no callable (the error lists the candidates).
var ErrExplainTarget = errors.New("no such explain target")

// Role is what a claimed file is to its language.
type Role uint8

// File roles.
const (
	RoleInvalid  Role = iota // zero value
	RoleSource               // source the language translates
	RoleManifest             // a manifest the language reads (module file, workspace file, vendor list)
	RoleForeign              // a file of another language built together with this one's units (assembly, C)
	RoleData                 // a data file a format reads: no build unit
)

// Ignored says why a claimed file is not part of any build unit.
type Ignored uint8

// Reasons a claimed file is ignored.
const (
	NotIgnored         Ignored = iota // part of the build
	IgnoredByToolRule                 // the language's build tool ignores it (for example a directory it skips by name)
	IgnoredNotLanguage                // the path is one the language claims, but the content is none of the language's (a JSON file at an ABI path that holds no ABI): the next that claims the path is asked
	IgnoredMinified                   // minified or bundled code: not the repository's source, read as library code where the repository's code uses it
)

// Classification is a language's verdict on one file it claims.
type Classification struct {
	Class   model.CodeClass // class by the language's own rules
	Hints   model.PathHints // language-specific path conventions observed (merged with discover's)
	Role    Role            // what the file is to the language
	Ignored Ignored         // why it is outside every build unit, if it is
	// KnownForm, with IgnoredNotLanguage, says the content was recognised as a form no language or format reads (an INI
	// file named like an environment file, a template before it is rendered): no other claimer is asked, for whom it could
	// only be a file it fails to read.
	KnownForm bool
}

// Tree is the checkout as discover sees it: which paths exist. Classification may depend on a file's
// neighbours (a module's vendor list decides whether a vendor directory is vendored code).
type Tree interface {
	Exists(path string) bool
}

// File is one claimed file of the census.
type File struct {
	Path    string          // slash-separated path relative to the checkout
	Size    int64           // bytes
	Content model.Hash      // SHA-256 of the bytes
	Class   model.CodeClass // its class
	Role    Role            // its role
}

// Source reads files of the checkout.
type Source interface {
	Read(path string) ([]byte, error)
}

// ErrDirectory is a Source's error for a path that holds a directory, not a file (a directory named
// CMakeLists.txt): no file is there.
var ErrDirectory = errors.New("a directory, not a file")

// Steps are the units a language contributes to a run, step by step. The pipeline runs Parse, then hands its
// results to Resolve to plan the resolve step.
type Steps interface {
	// Parse returns the per-file step that extracts each source file's header facts.
	Parse(files []File, src Source, lim *capacity.Limits) run.Step
	// Resolve plans the resolve step from the parse results (in the order of the files given to Parse).
	Resolve(ctx context.Context, files []File, parsed []run.Result, src Source, lim *capacity.Limits) (run.Step, error)
	// Coverage summarises the language's resolve results for the run report.
	Coverage(resolved []run.Result) ([]run.CoverageLine, error)
	// UnitFiles are the checkout paths of the files resolve unit i (of the step Resolve planned) publishes, in path
	// order: what a failure of the unit leaves unpublished (the manifest's failure table names them).
	UnitFiles(i int) ([]string, error)
	// Modules returns, after Resolve, the language's module portion of the generation: the
	// repository modules its manifests declare, the dependency versions they build with, and their requirements;
	// nil when the language reads no manifest.
	Modules() (*model.ModuleFacts, error)
	// Focus restricts a planned resolve step to what translating target needs ("file" or "file:function"): the
	// units that own the file and their dependencies, the owners re-run so their translation is captured. It
	// reports false when the language does not own the file.
	Focus(resolve run.Step, target string) (run.Step, bool, error)
	// Explain writes the captured translation of the focused target in the canonical notation.
	// After each body it calls annotate with the function group (the callable and its closures) and the body's
	// position in it, so the pipeline can add what it derives.
	Explain(w io.Writer, annotate func(w io.Writer, group []ExplainBody, i int) error) error
}

// UnruledCallsOpen is implemented by a language whose catalogue states the effects of only some library calls, so
// that a call of its code into library code no rule describes may have any effect, even of a kind its coverage lists
// (Rust: std's files, processes, environment and sockets are labelled, most crates' calls are not): an effect
// question is open at such a call (store.LanguageTable.UnruledOpen).
type UnruledCallsOpen interface {
	UnruledCallsOpen() bool
}

// OwnEffects is implemented by a language whose own constructs carry an effect label, beside its catalogue's rules
// (Go's go statement: Spawn, a call mode the front end states): the language's effect coverage includes them.
type OwnEffects interface {
	OwnEffects() []model.LabelKind
}

// BlockingIO is implemented by a language whose library calls return when their work is done (Go, Python, C and
// C++): a call whose rule sleeps, does network or store I/O, takes a lock or waits for a group, a signal or a resource
// blocks its caller (model.LabelBlocking, labelled at load). In a language whose such calls return a promise or future
// at once (JavaScript, TypeScript, async Rust) they do not; only a rule's own LabelBlocking says a call blocks there
// (store.LanguageTable.BlockingIO).
type BlockingIO interface {
	BlockingIO() bool
}

// UnsetFields is implemented by a language that states what a field holds which nothing set as its object was made
// (store.LanguageTable.Unset).
type UnsetFields interface {
	UnsetField() store.UnsetField
}

// ClaimsSince is implemented by a language of whose assertions some catalogue rule says what they claim (catalog.Claim): the
// first model version an index holds those claims in. An index made before lacks them; one of another language made then
// does not.
type ClaimsSince interface {
	ClaimsSince() int
}

// OwnEvents is implemented by a language whose own constructs are concurrency events, beside its catalogue's rules
// (Go's channel operations and go statement): the language's synchronisation coverage includes them.
type OwnEvents interface {
	OwnEvents() []model.EventKind
}

// Dialect is one dialect of a language that states a profile of its own: the name its package declares and what
// it does where languages differ.
type Dialect struct {
	Name    string
	Profile model.Profile
}

// Dialects is implemented by a language whose files are written in one of several dialects that differ in a row of
// the profile (C and C++, files of one program; TypeScript and JavaScript; Solidity before and from the compiler
// that checks arithmetic): each dialect states its own profile, and the language's Profile is the rows they all
// state alike. A file's dialect is told by its path (DialectOf) or, where only its content tells it, stated by the
// language on the unit's file (UnitFile.Dialect); a file neither tells a dialect for follows the language's
// Profile.
type Dialects interface {
	// Dialects are the language's dialects, in the language's own order; none for a language of one dialect.
	Dialects() []Dialect
	// DialectOf is the name of the dialect the path of the file says it is written in; "" where the path says none
	// (a header, compiled as each file including it is; a language whose files' content says it).
	DialectOf(path string) string
}

// Language is one language package.
type Language interface {
	// ID is the language's identity, declared by the language package.
	ID() model.LanguageID
	// Name is the language's display name in reports.
	Name() string
	// Version is derived from the language package's own source (TR4): any change re-runs its files' units.
	Version() [32]byte
	// Claims reports whether path belongs to the language (source, manifest or foreign file).
	Claims(path string) bool
	// Classify classifies a claimed file from its path and content.
	Classify(path string, content []byte, tree Tree) (Classification, error)
	// Steps returns the language's contribution to a run.
	Steps() Steps
	// Runtime reports whether the package with import path pkg is the language's runtime: code the runtime
	// implements below the language (scheduler, memory manager, its assembly). A call into it is an open call unless a
	// catalogue rule states the callee (ReasonRuntime).
	Runtime(pkg string) bool
	// EntryRuns says, of a callable the language's tool chain or runtime calls as role, whether its activations may
	// run at once: the spawn fact of a caller no index holds.
	EntryRuns(role model.CallableRole) model.EntryRuns
	// FileModules reports whether the language names a declaration under the path of the file declaring it (a
	// module is a file), so a build unit of several files declares under each member file's path as well as its
	// own import path; false when every declaration of a unit is named under the unit's import path.
	FileModules() bool
	// Profile is what the language does where languages differ: each row as the language's own
	// reference states it, a row it does not state left at its zero value. It names no library.
	Profile() model.Profile
}

// Identity is what names a language or format and classifies the files it claims.
type Identity interface {
	ID() model.LanguageID
	Name() string
	Version() [32]byte
	Classify(path string, content []byte, tree Tree) (Classification, error)
}

// Included is a language some of whose files are never read on their own, only where another file includes them (a
// C header). A file of the repository that includes one is not valid without it, so such a file of a tree the run's
// scope names third-party stays readable — its declarations are read where they are included — while the tree's
// files that are read on their own are withheld.
type Included interface {
	// IncludedOnly reports whether a claimed file is read only where another file includes it.
	IncludedOnly(path string) bool
}

// Claimer is what discover asks of every language and format: its identity, and which files it claims.
type Claimer interface {
	Identity
	Claims(path string) bool
}

// ContentClaimer is implemented by a claimer that claims some paths only to look at what the files hold: a name with no ending may
// be a shell script's. Such a file no claimer finds its own has no language: its path said nothing of this one.
type ContentClaimer interface {
	Claimer
	ClaimsByContent(path string) bool
}

// SchemaReader is implemented by a format whose files state persisted schema (a SQL migration's statements):
// Schema adds the file's schema steps to its fragment (model.SchemaSteps), beside the key trees Read gives. A
// statement it cannot read is a step saying so, never an error of the file.
type SchemaReader interface {
	Schema(f File, content []byte, b *model.FileBuilder) error
}

// StatementReader is the one format whose statements the code of a program sends too.
type StatementReader interface {
	// StatementSteps are the schema steps one statement makes, the way Schema reads a file's: for a statement the
	// code runs (CREATE TABLE IF NOT EXISTS at a program's start), which the persisted-data run applies at its call.
	StatementSteps(st sqlread.Statement) []model.SchemaStepSpec
}

// Records are the document rules of a data format a language applies to a file it reads itself: a tool's record of a
// deployed contract that also holds the contract's ABI is one file with one owner, whose fragment holds both. Digest is of
// the rules: it is part of the file's key.
type Records struct {
	Digest run.Key
	// Add adds to fragment b of file f, of these bytes, what the rules read in it. beside is the text of a file of the
	// record's directory.
	Add func(b *model.FileBuilder, f File, content []byte, beside func(name string) (string, bool)) error
}

// RecordsDir is the directory hardhat-deploy keeps its records in, each at deployments/<network>/<name>.json (hardhat-deploy
// v0.12.4, DeploymentsManager.ts saveDeployment).
const RecordsDir = "deployments"

// RecordFile reports a file that may hold a record beside what its language reads of it (Records), by its path: which files
// of a language a reader of the records opens.
func RecordFile(p string) bool {
	return path.Ext(p) == ".json" && path.Base(path.Dir(path.Dir(p))) == RecordsDir
}

// ClusterList reports a file that lists, by cluster, the addresses of the programs of the directory it is in, by its path.
func ClusterList(p string) bool { return path.Base(p) == "Anchor.toml" }

// ProgramKey is the path of the key file whose address a deploy with the tool of the list at path p puts program name at, whatever the list
// and the program's code say (anchor 0.31.1: anchor deploy).
func ProgramKey(p, name string) string {
	return path.Join(path.Dir(p), "target/deploy", name+"-keypair.json")
}

// RecordReader is implemented by the steps of a language that reads such files. The pipeline hands it the rules before
// Resolve; without them (a library's checkout) the file's records are not read.
type RecordReader interface {
	// RecordFormat names the data format the records are written in.
	RecordFormat() string
	ReadRecords(r Records)
}

// Format is one data-file format package: a file reader beside the languages, for files that hold no
// function (an env file, YAML, a Dockerfile). It has no build unit, resolve, focus or entry roles: each claimed file
// is one unit of its own. The format reads the syntax into a key tree; what a document means to a tool is the
// catalogue's (catalog.DocRule), applied to the tree by the pipeline.
type Format interface {
	// Claimer: ID is the format's identity, declared by the format package (in the languages' ID space); Name its
	// name in reports and in the catalogue's document-kind rules; Version derived from its own source; Claims asked
	// after every language.
	Claimer
	// Read reads one file's documents into key trees. A file it cannot read is an error the unit fails with
	// (run.Fail with the reason and position), never a partial reading.
	Read(f File, content []byte) (*DataFile, error)
}
