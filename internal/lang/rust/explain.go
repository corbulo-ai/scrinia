package rust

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
	groups         map[string][]lang.NamedBody // the file's bodies by group: the top callable's name, then its closures
}

// Focus restricts the resolve step to the unit owning the file (and the units it follows).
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
	u, owned := p.owner[f]
	if !owned {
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

// captureGroup keeps one settled body group of the explained file (a view of its output): the bodies of task top
// and of the closures in it, by their rows, under top's name.
func (e *explainTarget) captureGroup(out []byte, tasks []bodyTask, top int) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	if e.groups == nil {
		e.groups = map[string][]lang.NamedBody{}
	}
	var group []lang.NamedBody
	for k, tk := range tasks {
		if groupOf(tasks, k) != top {
			continue
		}
		i, ok := b.Find(store.SecBody, 0, tk.row)
		if !ok {
			return fmt.Errorf("%w: no body of %s", store.ErrCorrupt, tk.name)
		}
		var body model.Body
		if err := b.View(i, store.SecBody, &body); err != nil {
			return err
		}
		group = append(group, lang.NamedBody{Name: tk.name, Body: &body, Row: tk.row})
	}
	sort.Slice(group, func(i, j int) bool { return group[i].Row < group[j].Row })
	e.groups[tasks[top].name] = group
	return nil
}

// Explain writes the focused file's declarations, or the group of the callable named (the callable, then the
// closures it holds), each body with the annotations of derivation.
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
		group, ok := e.groups[e.function]
		if !ok {
			names := make([]string, 0, len(e.groups))
			for n := range e.groups {
				names = append(names, n)
			}
			sort.Strings(names)
			return fmt.Errorf("%w: %s has no callable %s; its callables: %s", lang.ErrExplainTarget, e.file, e.function,
				strings.Join(names, ", "))
		}
		eg := explainBodies(e.decls, group)
		for i, nb := range group {
			if _, err := fmt.Fprintf(w, "callable %s  file %s  row %d\n", nb.Name, e.file, nb.Row); err != nil {
				return err
			}
			if err := translate.PrintBody(w, nb.Body); err != nil {
				return err
			}
			if err := annotate(w, eg, i); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := fmt.Fprintf(w, "file %s\n", e.file); err != nil {
		return err
	}
	return translate.PrintFile(w, e.decls)
}

// explainBodies is a group as derive reads it: each closure's ordinal in its group, every body's lines and nesting.
func explainBodies(f *model.FileFragment, group []lang.NamedBody) []lang.ExplainBody {
	out := make([]lang.ExplainBody, len(group))
	for i, nb := range group {
		d := f.Callables.Decl[nb.Row]
		out[i] = lang.ExplainBody{Name: nb.Name, Body: nb.Body, Lines: model.CallableLines(f, int(nb.Row)),
			Nesting: f.Callables.Nesting[nb.Row]}
		if model.CallableKind(f.Decls.Sub[d]) == model.CallableClosure {
			out[i].Ord = f.Decls.Ord[d]
		}
	}
	return out
}
