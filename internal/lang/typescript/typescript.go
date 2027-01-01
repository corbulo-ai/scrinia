// Package typescript is the TypeScript/JavaScript language: which files are its, their
// class by the tools' own rules, one dialect per file (typescript, tsx, javascript, declaration), the header facts
// of each file read with the vendored tree-sitter grammars, the manifests (package.json, tsconfig and jsconfig,
// workspaces, lockfiles) and module resolution per configuration, and the resolve plan: one unit per
// strongly connected component of the import graph of each configuration, in dependency order.
package typescript

import (
	"encoding/hex"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stdlib"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// ID is the identity of the TypeScript/JavaScript language.
const ID model.LanguageID = 2

// Vocabulary are the names of this language that shared packages must not contain (R2). "ts" and "node" are left
// out: they are shared identifiers.
var Vocabulary = []string{"js", "jsx", "tsx", "typescript", "javascript", "tsconfig", "npm"}

// Language is the TypeScript/JavaScript language package.
type Language struct {
	version  [32]byte
	grammars *grammars
	stubs    *stubIndex // the npm stubs (nil in a stub build, which must not read an earlier artifact)
	std      *stdIndex  // the Standard types (nil in a build of the artifacts)
	// libs are the run's held dependencies and checkout the third-party files of the checkout the language reads as
	// library code (library.go); neither for a language no run has configured.
	libs     *lang.Libraries
	checkout []lang.File
	// seen are the library files the last plan over a held directory read (library_ahead.go).
	seen *seenLibraries
	// puts are the library calls that write a field by its name, by the call's name (put.go)
	puts map[string][]Put
}

// New returns the language with its grammars bound to the runtime, its source- and grammar-derived version and the
// embedded artifacts. puts are the library calls that write a field by its name.
func New(puts ...Put) (*Language, error) {
	l, err := NewWithStandard()
	if err != nil {
		return nil, err
	}
	a, err := stubs.Load()
	if err != nil {
		return nil, fmt.Errorf("loading the npm stub artifact: %w", err)
	}
	if l.stubs, err = newStubIndex(a); err != nil {
		return nil, err
	}
	l.setPuts(puts)
	return l, nil
}

// NewWithStandard returns the language with the Standard types artifact and without the npm stubs: what the stub
// generator translates with (the stubs it generates must not depend on earlier ones; their globals resolve as a
// consumer's do).
func NewWithStandard() (*Language, error) {
	l, err := NewWithoutArtifacts()
	if err != nil {
		return nil, err
	}
	sa, err := stdlib.Load()
	if err != nil {
		return nil, fmt.Errorf("loading the Standard types artifact: %w", err)
	}
	if l.std, err = newStdIndex(sa); err != nil {
		return nil, err
	}
	return l, nil
}

// NewWithoutArtifacts returns the language without the embedded artifacts: what the Standard types generator
// translates with (what it generates must not depend on an earlier artifact).
func NewWithoutArtifacts() (*Language, error) {
	g, err := loadGrammars()
	if err != nil {
		return nil, fmt.Errorf("binding the grammars: %w", err)
	}
	v, err := sourceVersion(g)
	if err != nil {
		return nil, err
	}
	return &Language{version: v, grammars: g, seen: &seenLibraries{}}, nil
}

// ID is the language's identity.
func (*Language) ID() model.LanguageID { return ID }

// UnsetField is absent: an object has only the properties written into it (lang.UnsetFields).
func (*Language) UnsetField() store.UnsetField { return store.UnsetAbsent }

// Name is the display name.
func (*Language) Name() string { return "TypeScript/JavaScript" }

// ClaimsSince is the model version an index holds what the assertions of its tests claim since (lang.ClaimsSince).
func (*Language) ClaimsSince() int { return 252 }

// Version is the hash of this package's non-test source (comments stripped), the shared language source, the
// translate helpers and every grammar's fingerprint (TR4). The embedded artifacts are not in it: a unit's key holds
// the Standard types digest through its configuration and each stub record it imports through its resolutions.
func (l *Language) Version() [32]byte { return l.version }

// Translator is Version in hex: the translator an embedded artifact records it was translated by (stdlib and stubs
// Header.Translator), as provenance only. A stub or Standard types build translates under no version (BuildStubs,
// BuildStandard), so the records hold none, and an artifact recording another translator is read as it is: a
// front-end change reaches the artifacts when tsstubgen regenerates them, a deliberate act.
func (l *Language) Translator() string { return hex.EncodeToString(l.version[:]) }

// Steps returns the language's contribution to a run.
func (l *Language) Steps() lang.Steps { return &steps{lang: l} }

// Runtime reports false for every module: no module a TypeScript or JavaScript program imports is code the engine
// implements below the language. The engine's built-ins (globalThis, the standard lib files, node: modules) are
// declared by the Standard types artifact and stated by the catalogue's Standard tier, never ReasonRuntime.
func (*Language) Runtime(string) bool { return false }

// FileModules is true: an ES module is a file, and a declaration's symbol names its declaring file, also when an
// import cycle makes several files one resolve unit named by its first member.
func (*Language) FileModules() bool { return true }

// EntryRuns states that a module initialiser (RoleInit) and the program's entry module (RoleMain) run once per
// program — a module is evaluated once per loader. The language states no test, benchmark, fuzz or example roles:
// the runners that call those are libraries, whose catalogue rules state their entries.
func (*Language) EntryRuns(role model.CallableRole) model.EntryRuns {
	switch role {
	case model.RoleMain, model.RoleInit:
		return model.RunsOnce
	case model.RoleInvalid, model.RoleNone, model.RoleTestEntry, model.RoleBenchmark, model.RoleFuzz, model.RoleExample, model.RoleSynthetic:
	}
	return model.RunsUnstated
}
