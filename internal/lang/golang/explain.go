package golang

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

// explainTarget is one -explain request and what translating it captured.
type explainTarget struct {
	file, function string
	mu             sync.Mutex
	decls          *model.FileFragment
	unit           *model.UnitFragment
	bodies         []lang.NamedBody
	headers        map[string]string // header line per top-level callable
}

// Focus restricts the resolve step to the units owning target's file and their dependencies (P8).
func (s *steps) Focus(st run.Step, target string) (run.Step, bool, error) {
	p := s.plan
	if p == nil {
		return st, false, fmt.Errorf("focus before the resolve plan")
	}
	file, function, _ := strings.Cut(target, ":")
	var roots []int
	for i, u := range p.units {
		for _, f := range u.owned {
			if p.files[f].Path == file {
				roots = append(roots, i)
			}
		}
	}
	if len(roots) == 0 {
		return st, false, nil
	}
	p.explain = &explainTarget{file: file, function: function, headers: map[string]string{}}
	return run.Restrict(st, roots), true, nil
}

// capture keeps the explained file's declarations and bodies from a settled sub-unit's output (views of it);
// names gives each body's callable name by its row, headers the header line of top-level callables.
func (e *explainTarget) capture(out []byte, names, headers map[uint32]string) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, en := range b.Entries() {
		switch en.Kind {
		case store.SecFile:
			var f model.FileFragment
			if err := b.View(i, store.SecFile, &f); err != nil {
				return err
			}
			e.decls = &f
		case store.SecBody:
			var body model.Body
			if err := b.View(i, store.SecBody, &body); err != nil {
				return err
			}
			name := names[en.Key]
			e.bodies = append(e.bodies, lang.NamedBody{Name: name, Body: &body, Row: en.Key})
			if h, ok := headers[en.Key]; ok {
				e.headers[name] = h
			}
		}
	}
	return nil
}

// captureUnit keeps the explained file's unit fragment.
func (e *explainTarget) captureUnit(out []byte) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	i, ok := b.First(store.SecUnit)
	if !ok {
		return fmt.Errorf("%w: a unit output without its fragment", store.ErrCorrupt)
	}
	var u model.UnitFragment
	if err := b.View(i, store.SecUnit, &u); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.unit = &u
	return nil
}

// Explain writes the explained function and its closures, or the file's declarations and its unit's
// initialisation order when no function was named.
func (s *steps) Explain(w io.Writer, annotate func(w io.Writer, group []lang.ExplainBody, i int) error) error {
	e := s.plan.explain
	if e == nil {
		return fmt.Errorf("%w: nothing was focused", lang.ErrExplainTarget)
	}
	if e.function == "" {
		if e.decls == nil {
			return fmt.Errorf("%w: %s was not translated", lang.ErrExplainTarget, e.file)
		}
		if err := translate.PrintFile(w, e.decls); err != nil {
			return err
		}
		if e.unit != nil {
			if _, err := fmt.Fprintln(w, "-- unit --"); err != nil {
				return err
			}
			return translate.PrintUnit(w, e.unit)
		}
		return nil
	}
	var names []string
	var group []lang.NamedBody
	for _, nb := range e.bodies {
		names = append(names, nb.Name)
		if nb.Name == e.function || strings.HasPrefix(nb.Name, e.function+".func") {
			group = append(group, nb)
		}
	}
	found := len(group) > 0
	eg := make([]lang.ExplainBody, len(group))
	for i, nb := range group {
		eg[i] = lang.ExplainBody{Name: nb.Name, Body: nb.Body}
		if e.decls != nil && int(nb.Row) < len(e.decls.Callables.Decl) {
			d := e.decls.Callables.Decl[nb.Row]
			if model.CallableKind(e.decls.Decls.Sub[d]) == model.CallableClosure {
				eg[i].Ord = e.decls.Decls.Ord[d]
			}
			eg[i].Lines, eg[i].Nesting = model.CallableLines(e.decls, int(nb.Row)), e.decls.Callables.Nesting[nb.Row]
		}
	}
	for i, nb := range group {
		h, ok := e.headers[nb.Name]
		if !ok {
			h = "closure " + nb.Name
		}
		if _, err := fmt.Fprintln(w, h); err != nil {
			return err
		}
		if err := translate.PrintBody(w, nb.Body); err != nil {
			return err
		}
		if err := annotate(w, eg, i); err != nil {
			return err
		}
	}
	if !found {
		sort.Strings(names)
		return fmt.Errorf("%w: %s has no callable %s; its callables: %s", lang.ErrExplainTarget, e.file, e.function,
			strings.Join(names, ", "))
	}
	return nil
}
