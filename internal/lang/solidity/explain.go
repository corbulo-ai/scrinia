package solidity

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// explainTarget is the -explain target and its captured translation.
type explainTarget struct {
	file, function string
	decls          *model.FileFragment
	bodies         map[string]*model.Body // the file's bodies by callable name
	rows           map[string]uint32      // their Callables rows
}

// Focus restricts the resolve step to the unit holding the file (and the units it follows).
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
	u, ok := p.unitOf[f]
	if !ok {
		return st, false, nil
	}
	p.explain = &explainTarget{file: file, function: function}
	return run.Restrict(st, []int{u}), true, nil
}

// capture keeps the explained file's fragment.
func (e *explainTarget) capture(out []byte) error {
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
	e.decls = &f
	return nil
}

// captureBodies keeps the explained file's bodies (a body sub-unit's output) by their callables' names.
func (e *explainTarget) captureBodies(out []byte, tasks []bodyTask) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	e.bodies, e.rows = map[string]*model.Body{}, map[string]uint32{}
	for _, tk := range tasks {
		i, ok := b.Find(store.SecBody, 0, tk.row)
		if !ok {
			return fmt.Errorf("%w: no body of %s", store.ErrCorrupt, tk.name)
		}
		var body model.Body
		if err := b.View(i, store.SecBody, &body); err != nil {
			return err
		}
		e.bodies[tk.name], e.rows[tk.name] = &body, tk.row
	}
	return nil
}

// Explain writes the focused file's declarations, or the body of the callable named (Contract.name, a free
// function's name, Contract.<init>, init:<path>) with the annotations of derivation.
func (s *steps) Explain(w io.Writer, annotate func(w io.Writer, group []lang.ExplainBody, i int) error) error {
	p := s.plan
	if p == nil || p.explain == nil {
		return fmt.Errorf("%w: nothing was focused", lang.ErrExplainTarget)
	}
	e := p.explain
	if e.decls == nil {
		return fmt.Errorf("%w: %s was not translated", lang.ErrExplainTarget, e.file)
	}
	if e.function != "" {
		b, ok := e.bodies[e.function]
		if !ok {
			names := make([]string, 0, len(e.bodies))
			for n := range e.bodies {
				names = append(names, n)
			}
			sort.Strings(names)
			return fmt.Errorf("%w: %s has no callable %s; its callables: %s", lang.ErrExplainTarget, e.file, e.function,
				strings.Join(names, ", "))
		}
		row := e.rows[e.function]
		if _, err := fmt.Fprintf(w, "callable %s  file %s  row %d\n", e.function, e.file, row); err != nil {
			return err
		}
		if err := translate.PrintBody(w, b); err != nil {
			return err
		}
		return annotate(w, []lang.ExplainBody{{Name: e.function, Body: b, Nesting: e.decls.Callables.Nesting[row]}}, 0)
	}
	if _, err := fmt.Fprintf(w, "file %s\n", e.file); err != nil {
		return err
	}
	return translate.PrintFile(w, e.decls)
}
