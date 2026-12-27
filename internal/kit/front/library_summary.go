package front

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/lower"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The library summary pass of a language on the kit: the unit records the library callables its
// repository code names (LibraryRead.Demand), and each is summarised from the code the language reads of it
// (LibrarySummaries) by the neutral op summariser.

// CallableCode lowers library callable f of package pkg, with the closures its body makes, for the op summariser:
// a language reading a library callable's code (LibrarySummaries) lowers it as the kit lowers a declared callable —
// the same ops, the closures numbered under f as a declared callable's are — and stores nothing. rows is the
// language's construct table.
func CallableCode(id model.LanguageID, pkg string, rows []translate.Row, f *ctree.Func) (*model.Body, map[lang.SummaryClosure]*model.Body, error) {
	byNo := make(map[uint16]translate.Row, len(rows))
	for _, r := range rows {
		byNo[r.No] = r
	}
	env := lower.Env{Lang: id, Pkg: pkg, Rows: byNo}
	top := KeyText(f)
	var made []*ctree.Func
	var number func(g *ctree.Func) error
	number = func(g *ctree.Func) error {
		var err error
		ctree.Walk(g.Body, func(e *ctree.Expr) bool {
			if err != nil || e.Kind != ctree.ExprClosure {
				return err == nil
			}
			c := e.Func
			if c == nil || c.Kind != model.CallableClosure || c.Body == nil {
				err = fmt.Errorf("%s: a closure at %d without its callable", top, e.Site.Start)
				return false
			}
			c.Parent, c.Ord = top, uint32(len(made))
			made = append(made, c)
			err = number(c)
			return false
		})
		return err
	}
	if err := number(f); err != nil {
		return nil, nil, err
	}
	body, _, err := lower.Body(env, f, f.Site.Start)
	if err != nil {
		return nil, nil, err
	}
	closures := map[lang.SummaryClosure]*model.Body{}
	for _, c := range made {
		cb, _, err := lower.Body(env, c, c.Site.Start)
		if err != nil {
			return nil, nil, err
		}
		closures[lang.SummaryClosure{Pkg: pkg, Recv: top, Ord: c.Ord}] = cb
	}
	return body, closures, nil
}

// secDemand is a resolve unit output's demand record: the library callables its repository code names.
const secDemand = secCounts + 1

// demandRecord is the stored form of the demand list.
type demandRecord struct {
	Ecosystem, Module, Version, Hash []model.StrIx
	Pkg, Config, Recv, Name          []model.StrIx
	Strings                          model.Strings
}

// addDemand writes the unit's demand record: demand sorted and distinct.
func addDemand(b *store.Builder, demand []lang.LibraryCallable) error {
	if len(demand) == 0 {
		return nil
	}
	list := sortedDemand(demand)
	r := &demandRecord{}
	in := model.NewInterner(&r.Strings)
	for _, c := range list {
		r.Ecosystem, r.Module = append(r.Ecosystem, in.Intern(c.Library.Ecosystem)), append(r.Module, in.Intern(c.Library.Module))
		r.Version, r.Hash = append(r.Version, in.Intern(c.Library.Version)), append(r.Hash, in.Intern(c.Library.Hash))
		r.Pkg, r.Config = append(r.Pkg, in.Intern(c.Pkg)), append(r.Config, in.Intern(c.Config))
		r.Recv, r.Name = append(r.Recv, in.Intern(c.Recv)), append(r.Name, in.Intern(c.Name))
	}
	return b.Add(secDemand, 0, 0, r)
}

// sortedDemand is demand sorted by library, package, configuration, receiver and name, each callable once.
func sortedDemand(demand []lang.LibraryCallable) []lang.LibraryCallable {
	seen := map[lang.LibraryCallable]bool{}
	var out []lang.LibraryCallable
	for _, c := range demand {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	text := func(c lang.LibraryCallable) [7]string {
		return [7]string{c.Library.Ecosystem, c.Library.Module, c.Library.Version, c.Pkg, c.Config, c.Recv, c.Name}
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := text(out[i]), text(out[j])
		for k := range x {
			if x[k] != y[k] {
				return x[k] < y[k]
			}
		}
		return out[i].Library.Hash < out[j].Library.Hash
	})
	return out
}

// summarySteps are the steps of a language that reads library callables' code: steps with the library summary pass
// (lang.LibrarySummarizer).
type summarySteps struct {
	*librarySteps
	mu   sync.Mutex
	code LibraryCode
	sum  *lang.OpSummarizer
	on   *contextSource
}

// LibraryDemand is every library callable the run's repository unit names (lang.LibrarySummarizer), sorted and
// distinct: the demand record of its resolve output.
func (s *summarySteps) LibraryDemand(resolved []run.Result) ([]lang.LibraryCallable, error) {
	var out []lang.LibraryCallable
	for _, r := range resolved {
		if r.State == run.StateFailed || r.Output == nil {
			continue // a unit that failed names nothing the run knows of; its failure is recorded with it
		}
		b, err := store.Parse(r.Output)
		if err != nil {
			return nil, fmt.Errorf("library demand: %w", err)
		}
		k, ok := b.First(secDemand)
		if !ok {
			continue
		}
		var d demandRecord
		if err := b.View(k, secDemand, &d); err != nil {
			return nil, fmt.Errorf("library demand: %w", err)
		}
		n := len(d.Name)
		for _, col := range [][]model.StrIx{d.Ecosystem, d.Module, d.Version, d.Hash, d.Pkg, d.Config, d.Recv} {
			if len(col) != n {
				return nil, fmt.Errorf("library demand: %w: demand columns differ", store.ErrCorrupt)
			}
		}
		at := d.Strings.At
		for i := 0; i < n; i++ {
			out = append(out, lang.LibraryCallable{Library: lang.Library{Ecosystem: at(d.Ecosystem[i]), Module: at(d.Module[i]),
				Version: at(d.Version[i]), Hash: at(d.Hash[i])}, Pkg: at(d.Pkg[i]), Config: at(d.Config[i]), Recv: at(d.Recv[i]), Name: at(d.Name[i])})
		}
	}
	return sortedDemand(out), nil
}

// contextSource is the summariser's source of code: the language's, read under the context of the summary being
// asked.
type contextSource struct {
	code LibraryCode
	ctx  context.Context
}

func (c *contextSource) SummaryCode(callee lang.CalleeName) (*lang.SummaryCode, model.Reason, error) {
	return c.code.Source(c.ctx).SummaryCode(callee)
}

func (c *contextSource) Version(pkg string) string { return c.code.Source(c.ctx).Version(pkg) }

// Summarize is callable c's summary (lang.LibrarySummarizer): its code as the language reads it, through the
// neutral op summariser. A callable whose code cannot be read is open with the language's reason, never guessed.
func (s *summarySteps) Summarize(ctx context.Context, c lang.LibraryCallable, rules lang.LibraryRules) (*lang.LibrarySummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.code == nil {
		lh, ok := s.l.h.(LibrarySummaries)
		if !ok || s.src == nil {
			return nil, fmt.Errorf("library summary of %s: the resolve step was not planned", c.Name)
		}
		code, err := lh.LibraryCode(s.libraryRun(s.src, s.summaryEmit), s.emitted)
		if err != nil {
			return nil, fmt.Errorf("library summary of %s: %w", c.Name, err)
		}
		s.code = code
		s.on = &contextSource{code: code}
		s.sum = lang.NewOpSummarizer(s.on, rules)
	}
	s.on.ctx = ctx
	code, reason, err := s.on.SummaryCode(c.Identity())
	if err != nil {
		return nil, fmt.Errorf("library summary of %s %s: %w", c.Pkg, c.Name, err)
	}
	if reason != model.ReasonInvalid {
		return &lang.LibrarySummary{Callable: c, Open: []lang.SummaryOpen{{Reason: reason}}}, nil
	}
	return s.sum.Summarize(c, code)
}

// summaryEmit emits library files for the summary pass with the language's own compiler.
func (s *summarySteps) summaryEmit(ctx context.Context, files []LibraryFile) (_ []Output, err error) {
	comp, ok := s.l.h.(Compiler)
	if !ok {
		return nil, fmt.Errorf("%s: library code is read by a language that compiles its files itself", s.l.h.Name())
	}
	le := &libraryEmitter{s: s.steps, src: s.src, comp: comp}
	defer func() { err = errors.Join(err, le.close()) }()
	return le.emit(ctx, files)
}

// BodiesWalked is how many callable bodies the run's summaries read (lang.BodiesWalked).
func (s *summarySteps) BodiesWalked() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sum == nil {
		return 0
	}
	return s.sum.Reads()
}

// SummariesDone releases what the run's summaries shared (lang.LibrarySummarizer).
func (s *summarySteps) SummariesDone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code != nil {
		s.code.Done()
	}
	s.code, s.sum, s.on, s.emitted = nil, nil, nil, nil
}
