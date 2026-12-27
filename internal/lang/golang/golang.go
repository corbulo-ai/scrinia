// Package golang is the Go language: which files are Go's, their class by the Go toolchain's own rules, and the
// resolution of Go packages (modules, workspaces, vendoring, build constraints, type-checking from the checkout's
// source in dependency order against the embedded standard library). Its compiler front end (go/parser,
// go/types) is Go's only parser (G1).
package golang

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/golang/stdlib"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// ID is the identity of the Go language.
const ID model.LanguageID = 1

// Vocabulary are the names of this language that shared packages must not contain (R2).
var Vocabulary = []string{"go", "golang"}

// Language is the Go language package.
type Language struct {
	version [32]byte
	std     *stdlib.Artifact
	goEnv   *env
	project lang.ProjectExports // the run's project: other repositories' published export data; nil outside a project run
	libs    *lang.Libraries     // the run's library slices (library.go); nil when the run imports none
	// checkout are the files the run's scope names third-party and withholds from the repository's source: a module
	// vendor tree among them is read as library code, its held source the checkout (held_tree.go).
	checkout []lang.File
}

// WithProject returns the language resolving the imports another repository of the run's project provides against
// that repository's published export data.
func (l *Language) WithProject(pe lang.ProjectExports) lang.Language {
	c := *l
	c.project = pe
	return &c
}

// New returns the Go language with its source-derived version and the embedded standard library.
func New() (*Language, error) {
	v, err := sourceVersion()
	if err != nil {
		return nil, err
	}
	std, err := stdlib.Load()
	if err != nil {
		return nil, fmt.Errorf("loading the standard-library artifact: %w", err)
	}
	e := &env{knownOS: set(std.Header.KnownOS), knownArch: set(std.Header.KnownArch),
		platforms: set(std.Header.Platforms), goVersion: std.Header.Go}
	return &Language{version: v, std: std, goEnv: e}, nil
}

func set(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func (l *Language) env() *env { return l.goEnv }

// ID is the language's identity.
func (*Language) ID() model.LanguageID { return ID }

// BlockingIO is true: Go library calls return when their work is done (lang.BlockingIO).
func (*Language) BlockingIO() bool { return true }

// UnsetField is zero: a variable, a composite literal's field and what new makes start as the zero value (lang.UnsetFields).
func (*Language) UnsetField() store.UnsetField { return store.UnsetZero }

// Name is the display name.
func (*Language) Name() string { return "Go" }

// ClaimsSince is the model version an index holds what the assertions of its tests claim since (lang.ClaimsSince).
func (*Language) ClaimsSince() int { return 252 }

// OwnEffects are the effects Go's own constructs carry (lang.OwnEffects): a go statement spawns (CallSpawn); a channel
// operation that needs a partner blocks (the sync run's EvBlocking).
func (*Language) OwnEffects() []model.LabelKind {
	return []model.LabelKind{model.LabelSpawn, model.LabelBlocking}
}

// OwnEvents are the concurrency events Go's own constructs are (lang.OwnEvents): a channel send, receive, range and
// close, and a go statement.
func (*Language) OwnEvents() []model.EventKind {
	return []model.EventKind{model.EventSend, model.EventReceive, model.EventRangeReceive, model.EventClose, model.EventSpawnStmt}
}

// Version is the hash of this package's non-test source with comments stripped (TR4).
func (l *Language) Version() [32]byte { return l.version }

// FileModules is false: a package is the unit, and every declaration of its files is named under its import path.
func (*Language) FileModules() bool { return false }

// EntryRuns says how the tool chain runs a callable of role: the runtime calls main once and each package initialiser once, in one goroutine (Go spec, "Program
// execution": initialisation "happens in a single goroutine, sequentially", then main.main is called); the test
// runner calls a top-level test, benchmark, fuzz target or example again for each -count and -cpu value, one at a
// time (testing@go1.25.7 src/testing/testing.go:2445-2500 runTests waits for each test's signal before the next;
// a test that calls t.Parallel runs beside others from that call on: the call's own event says so).
func (*Language) EntryRuns(role model.CallableRole) model.EntryRuns {
	switch role {
	case model.RoleMain, model.RoleInit:
		return model.RunsOnce
	case model.RoleTestEntry, model.RoleBenchmark, model.RoleFuzz, model.RoleExample:
		return model.RunsInTurn
	case model.RoleInvalid, model.RoleNone, model.RoleSynthetic:
	}
	return model.RunsUnstated
}

// Runtime reports whether pkg is the Go runtime: package runtime and the packages under internal/runtime/ and
// runtime/internal/.
func (*Language) Runtime(pkg string) bool {
	return pkg == "runtime" || strings.HasPrefix(pkg, "internal/runtime/") || strings.HasPrefix(pkg, "runtime/internal/")
}

// StandardPackages are the import paths of the standard library on every platform of the embedded artifact, with
// unsafe, sorted: the catalogue's Standard tier.
func (l *Language) StandardPackages() []string {
	seen := map[string]bool{"unsafe": true}
	for _, idx := range l.std.Header.Index {
		for p := range idx {
			seen[p] = true
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

var manifests = map[string]bool{"go.mod": true, "go.work": true, "go.sum": true}

// foreignExts are files the go command builds into a package beside Go source.
var foreignExts = map[string]bool{".s": true, ".syso": true}

// Claims reports whether p is a Go source file, a Go manifest, or a foreign file Go packages build.
func (*Language) Claims(p string) bool {
	base := path.Base(p)
	return strings.HasSuffix(base, ".go") || manifests[base] || strings.HasSuffix(p, "vendor/modules.txt") ||
		foreignExts[path.Ext(base)]
}

// Steps returns Go's contribution to a run.
func (l *Language) Steps() lang.Steps { return &steps{lang: l} }
