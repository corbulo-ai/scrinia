package indexer

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/config"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/scope"
)

// Config is one indexing run's configuration. Every path is absolute and clean, and no two of Checkout, Out, Cache,
// Scratch and Store are the same directory or nested in each other. There are no defaults: Validate names every
// field left unset.
type Config struct {
	Checkout     string // the checkout to index; read only
	Out          string // the run directory: ledger, lease, report; one per run identity (project, repository, commit)
	Cache        string // the content-addressed cache root; the run uses Cache/<Project>
	Scratch      string // the scratch root; the run uses one directory under it
	Store        string // the store root: blobs and generation pointers, per project
	Project      string // the project the repository belongs to (nothing is shared between projects)
	Repository   string // the store repository the generation is published under
	Commit       string // the commit identity of the checkout, given by the caller
	Claim        int64  // memory claim in bytes; changes scheduling only
	Width        int    // CPU width: units of work that may run at once
	CacheBound   int64  // bytes the project cache may hold before eviction
	ScratchBound int64  // bytes the run's scratch may hold
	Retain       int    // generations kept per repository by retention (at least 1)
	GC           bool   // apply retention after publishing
	StoreBound   int64  // with GC: bytes the project's retained generations may hold (the newest is always kept)

	// BaseRepository is the store repository whose latest generation's unit-output table the run reads the outputs
	// its cache does not hold from (a pull request's run: the project's main line); "" is Repository itself.
	BaseRepository string

	// Python is the interpreter Python files are read with; without it Python files are claimed by no language
	// (the census counts them so).
	Python string
	// ClangCC, ClangCXX and LLVMConfig are the clang toolchain C and C++ are indexed with: all three or none.
	ClangCC, ClangCXX, LLVMConfig string
	// Java is the java program of the JDK Java files are read with (absolute); without it Java files are claimed by
	// no language.
	Java string
	// Ruby is the Ruby interpreter Ruby files are read with (absolute); without it Ruby files are claimed by no
	// language.
	Ruby string

	// Libraries is the held directory of fetched dependency sources (absolute and clean; libfetch writes it): a
	// dependency version held there is declared from its source and each callable the repository calls is summarised
	// from it. Unset: no library code is read.
	Libraries string
	// OSVReport is the osv-scanner JSON report over the checkout's lockfiles: each advisory is stored on the library
	// code it names, with the repository's calls that reach it through their summaries, and a held
	// version it lists as a malicious package is refused. Unset: no advisory is stored.
	OSVReport string

	// Scope is the scope the checkout is read under: per repository, its components and what each tree that is not
	// hand-written production source is (third-party code, build output and what is not code are not read; generated,
	// test and tooling trees are the repository's code with that class). It is part of the run's identity: the same
	// commit under another scope is another generation. Unset: every file is read by its language's own rules.
	Scope *scope.Scope

	// Submodules are the checkout's submodules and the commits git records for them (SubmodulesOf): what names the
	// code of a library kept as a submodule the checkout does not hold. None for a checkout git keeps no submodule of.
	Submodules Submodules

	// CompositionNotes are what composing the project's repositories into the checkout decided and left out
	// (Composition.Notes): the run states each as a line of its coverage. None for a checkout no composition made.
	CompositionNotes []string

	// ProjectLink publishes the project manifest (every repository's latest generation and the module map) after
	// the repository's generation is published.
	ProjectLink bool

	// Mode is how the cache is treated; the zero value is ModeRun.
	Mode Mode
	// From is, with ModeFromStep, the first step whose cache is ignored.
	From Step
	// Until, when set, is the last step run: nothing is published, the ledger and the report are kept.
	Until Step

	// Now is the process's clock: event times, the report's durations and the stall watch. Stored results never
	// depend on it.
	Now func() time.Time
}

// Mode is how a run treats cached results.
type Mode uint8

// The modes.
const (
	ModeRun         Mode = iota // run or resume: reuse every cached output and failure
	ModeRetryFailed             // as ModeRun, but re-run units whose cached result is a failure
	ModeFromStep                // as ModeRun, but ignore the cache of Config.From and every later step
	ModePlan                    // report what would be reused and what would run; write nothing
)

// Step is a step of an indexing run, by its name: discover, parse, resolve, translate, derive, link or across.
// Translate runs inside resolve units, so a run stopped at resolve or at translate stops at the same point.
type Step string

// steps are the steps From and Until name.
var steps = map[Step]model.Stage{"discover": model.StageDiscover, "parse": model.StageParse,
	"resolve": model.StageResolve, "translate": model.StageTranslate, "derive": model.StageDerive,
	"link": model.StageLink, "across": model.StageAcross}

// ErrStep is wrapped by the refusal of a step name that is not a step.
var ErrStep = errors.New("want discover, parse, resolve, translate, derive, link or across")

func (s Step) stage() (model.Stage, error) {
	st, ok := steps[s]
	if !ok {
		return 0, fmt.Errorf("step %q: %w", string(s), ErrStep)
	}
	return st, nil
}

// Validate reports every missing or inconsistent field.
func (c Config) Validate() error {
	var errs []error
	if err := c.internal().Validate(capacity.MinClaimBytes()); err != nil {
		errs = append(errs, err)
	}
	if set := countSet(c.ClangCC, c.ClangCXX, c.LLVMConfig); set != 0 && set != 3 {
		errs = append(errs, errClang)
	}
	if !(&lang.Libraries{Held: c.Libraries}).Valid() {
		errs = append(errs, fmt.Errorf("libraries %q must be a clean absolute path", c.Libraries))
	}
	if c.Scope != nil {
		if err := c.Scope.Validate(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := c.Submodules.validate(); err != nil {
		errs = append(errs, err)
	}
	if c.Now == nil {
		errs = append(errs, errors.New("a clock (Now) is required"))
	}
	switch c.Mode {
	case ModeRun, ModeRetryFailed, ModePlan:
		if c.From != "" {
			errs = append(errs, errors.New("from names a step only with ModeFromStep"))
		}
	case ModeFromStep:
		if _, err := c.From.stage(); err != nil {
			errs = append(errs, fmt.Errorf("from: %w", err))
		}
	default:
		errs = append(errs, fmt.Errorf("mode %d is not a mode", c.Mode))
	}
	if c.Until != "" {
		if _, err := c.Until.stage(); err != nil {
			errs = append(errs, fmt.Errorf("until: %w", err))
		}
	}
	return errors.Join(errs...)
}

// errClang is a partial clang toolchain.
var errClang = errors.New("the clang C driver, C++ driver and llvm-config are given together or not at all")

func countSet(vs ...string) int {
	n := 0
	for _, v := range vs {
		if v != "" {
			n++
		}
	}
	return n
}

// RunDiskDirs are the directories a run of c adds to on the node's volume: its scratch (removed when it closes), its
// project's cache (held to CacheBound while the run writes) and its project's store (the generation it publishes; the
// project's retention sweeps it after). A caller measures the run's disk from them.
func (c Config) RunDiskDirs() (scratch, cache, store string) {
	i := c.internal()
	return i.RunScratch(), i.ProjectCache(), filepath.Join(c.Store, c.Project)
}

// internal is the run configuration the index takes.
func (c Config) internal() config.Config {
	digest := ""
	if c.Scope != nil {
		d := c.Scope.Digest()
		digest = hex.EncodeToString(d[:])
	}
	return config.Config{Scope: digest, Checkout: c.Checkout, Out: c.Out, Cache: c.Cache, Scratch: c.Scratch, Project: c.Project,
		Repository: c.Repository, Commit: c.Commit, Claim: c.Claim, Width: c.Width, CacheBound: c.CacheBound,
		ScratchBound: c.ScratchBound, Store: c.Store, Retain: c.Retain, GC: c.GC, StoreBound: c.StoreBound}
}

// options are the run's options for c (validated) delivering to sink.
func (c Config) options(sink run.Sink) (run.Options, error) {
	opt := run.Options{Mode: run.ModeRun, Clock: clock(c.Now), Sinks: []run.Sink{sink}}
	switch c.Mode {
	case ModeRetryFailed:
		opt.Mode = run.ModeRetryFailed
	case ModePlan:
		opt.Mode = run.ModePlan
	case ModeFromStep:
		st, err := c.From.stage()
		if err != nil {
			return opt, err
		}
		opt.Mode, opt.From = run.ModeFromStep, st
	}
	if c.Until != "" {
		st, err := c.Until.stage()
		if err != nil {
			return opt, err
		}
		opt.Until = st
	}
	return opt, nil
}

// clock is a run clock reading now.
type clock func() time.Time

func (c clock) Now() time.Time { return c() }
