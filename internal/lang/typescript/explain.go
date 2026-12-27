package typescript

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// explainTarget is one -explain request and what translating its file captured.
type explainTarget struct {
	file, function string
	mu             sync.Mutex
	decls          *model.FileFragment
	deps           []string // the file's dependencies with their outcomes, as the owner resolved them
	bodies         []lang.NamedBody
}

// Focus restricts the resolve step to the unit publishing target's file and its dependencies.
func (s *steps) Focus(st run.Step, target string) (run.Step, bool, error) {
	p := s.plan
	if p == nil {
		return st, false, fmt.Errorf("focus before the resolve plan")
	}
	file, function, _ := strings.Cut(target, ":")
	f, ok := p.byPath[file]
	if !ok {
		return st, false, nil
	}
	ci, owned := p.owner[f]
	if !owned {
		return st, false, nil
	}
	p.explain = &explainTarget{file: file, function: function}
	return run.Restrict(st, []int{p.unitOf[[2]int{ci, f}]}), true, nil
}

// capture keeps the explained file's fragment (a view of the settled sub-unit's output) and its dependencies.
func (e *explainTarget) capture(out []byte, deps []string) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	i, ok := b.First(store.SecFile)
	if !ok {
		return fmt.Errorf("%w: a file fragment output without its section", store.ErrCorrupt)
	}
	var f model.FileFragment
	if err := b.View(i, store.SecFile, &f); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.decls, e.deps = &f, deps
	return nil
}

// captureBodies keeps the bodies of a settled body sub-unit of the explained file (views of its output), named by
// their rows of the file's Callables table.
func (e *explainTarget) captureBodies(out []byte, names map[uint32]string) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, en := range b.Entries() {
		if en.Kind != store.SecBody {
			continue
		}
		var body model.Body
		if err := b.View(i, store.SecBody, &body); err != nil {
			return err
		}
		e.bodies = append(e.bodies, lang.NamedBody{Name: names[en.Key], Body: &body, Row: en.Key})
	}
	return nil
}

// Explain writes the explained function and every closure its declaration's parent chain leads to (its function
// group as derive groups it), each with what annotate derives; without a function, the file's declarations and
// dependencies.
func (s *steps) Explain(w io.Writer, annotate func(w io.Writer, group []lang.ExplainBody, i int) error) error {
	p := s.plan
	if p == nil || p.explain == nil {
		return fmt.Errorf("%w: nothing was focused", lang.ErrExplainTarget)
	}
	e := p.explain
	if e.decls == nil {
		return fmt.Errorf("%w: %s was not translated", lang.ErrExplainTarget, e.file)
	}
	if e.function == "" {
		if _, err := fmt.Fprintf(w, "file %s\n", e.file); err != nil {
			return err
		}
		if err := translate.PrintFile(w, e.decls); err != nil {
			return err
		}
		for _, d := range e.deps {
			if _, err := fmt.Fprintln(w, d); err != nil {
				return err
			}
		}
		return nil
	}
	group, names := e.group()
	if len(group) == 0 {
		sort.Strings(names)
		return fmt.Errorf("%w: %s has no callable %s; its callables: %s", lang.ErrExplainTarget, e.file, e.function,
			strings.Join(names, ", "))
	}
	for i, nb := range group {
		if _, err := fmt.Fprintf(w, "callable %s  file %s  row %d\n", nb.Name, e.file, nb.Row); err != nil {
			return err
		}
		if err := translate.PrintBody(w, nb.Body); err != nil {
			return err
		}
		if err := annotate(w, explainBodies(e.decls, group), i); err != nil {
			return err
		}
	}
	return nil
}

// group is the explained function's group: the callable named, then every callable whose declaration's parent
// chain of callables reaches it, in row order; and every body's name.
func (e *explainTarget) group() (group []lang.NamedBody, names []string) {
	f := e.decls
	root := model.NoDecl
	for _, nb := range e.bodies {
		names = append(names, nb.Name)
		if nb.Name == e.function && int(nb.Row) < len(f.Callables.Decl) {
			root = f.Callables.Decl[nb.Row]
		}
	}
	if root == model.NoDecl {
		return nil, names
	}
	for _, nb := range e.bodies {
		if int(nb.Row) >= len(f.Callables.Decl) {
			continue
		}
		for d := f.Callables.Decl[nb.Row]; d != model.NoDecl && int(d) < len(f.Decls.Kind) && f.Decls.Kind[d] == model.DeclCallable; d = f.Decls.Parent[d] {
			if d == root {
				group = append(group, nb)
				break
			}
		}
	}
	sort.Slice(group, func(i, j int) bool { return group[i].Row < group[j].Row })
	return group, names
}

// explainBodies is a group as derive reads it: each closure's ordinal in its group and every body's lines.
func explainBodies(f *model.FileFragment, group []lang.NamedBody) []lang.ExplainBody {
	out := make([]lang.ExplainBody, len(group))
	for i, nb := range group {
		out[i] = lang.ExplainBody{Name: nb.Name, Body: nb.Body, Lines: model.CallableLines(f, int(nb.Row))}
		if d := f.Callables.Decl[nb.Row]; model.CallableKind(f.Decls.Sub[d]) == model.CallableClosure {
			out[i].Ord = f.Decls.Ord[d]
		}
	}
	return out
}

// explainDeps prints a file's dependencies with their outcomes under configuration ci.
func (p *plan) explainDeps(ci, f int) []string {
	var out []string
	for k, fc := range p.headers[f].Facts {
		out = append(out, fmt.Sprintf("dependency %d %s %q: %s", fc.Line, formNames[fc.Form], fc.Spec, outcomeText(p.res[ci][f][k])))
	}
	return out
}
