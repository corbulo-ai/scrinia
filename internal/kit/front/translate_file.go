package front

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

const (
	// secNames is a callableNames: a file's callables with a body, in its decl sub-unit's output. The unit's parts
	// copy only the file and body sections (lang.UnitParts), so it is read by the unit alone, on a reuse.
	secNames = store.SecLanguage + 1
	// secFileCounts is a fileCounts: the translation counters of a file's bodies, in its bodies sub-unit's output.
	secFileCounts = store.SecLanguage + 2
	// secFailedBodies is a failedBodies: the file's callables whose translation failed, in its bodies sub-unit's
	// output (none failed: no section).
	secFailedBodies = store.SecLanguage + 3
)

// failedBodies are a file's callables whose translation failed: each one's Callables row, its name in the unit, why,
// and the stack of a panic ("" for none).
type failedBodies struct {
	Row     []uint32
	Name    []model.StrIx
	Message []model.StrIx
	Stack   []model.StrIx
	Strings model.Strings
}

func (f *failedBodies) add(in *model.Interner, tk *task) {
	stack := ""
	var pe *capacity.PanicError
	if errors.As(tk.failed, &pe) {
		stack = string(pe.Stack)
	}
	f.Row, f.Name = append(f.Row, tk.row), append(f.Name, in.Intern(tk.name))
	f.Message, f.Stack = append(f.Message, in.Intern(tk.failed.Error())), append(f.Stack, in.Intern(stack))
}

// callableNames are a file's callables with a body: each one's Callables row, name in the unit and line, which the
// unit's publication record holds (lang.UnitFile Names, LineOf).
type callableNames struct {
	Row     []uint32
	Line    []uint32
	Name    []model.StrIx
	Strings model.Strings
}

// fileCounts are a file's translation counters (lang.Counters): N its Ops, Bodies, MaxOps and Truncated; each
// counted key with the map it counts in (Map: fileCountMaps) and its count.
type fileCounts struct {
	N       []int64
	Map     []uint32
	Key     []model.StrIx
	Count   []int64
	Strings model.Strings
}

// fileCountMaps name lang.Counters' maps in fileCounts.Map.
const (
	countByBasis uint32 = iota
	countCalls
	countOpaque
	countNotModeled
	countRows
)

// fileTranslation is a file's translate sub-units as settled: its declarations, its bodies when it has callables
// with a body, and those callables' names.
type fileTranslation struct {
	decl, bodies run.Result
	hasBodies    bool
	names        callableNames
	failed       []run.Result // the callables whose translation failed, each its own failed sub-unit
}

// translatedFile is what the unit takes of a translated file, beside its sub-units: its counters and its classes.
type translatedFile struct {
	file    *lang.UnitFile
	total   lang.Counters
	classes methodSets // empty for a language that states none, and for a file whose declarations failed
}

// translateFiles translates every file of the unit from its tree (trees: by the file's place in s.files, nil for a file
// that has none; each is let go once its file is written), and adds what the unit takes of each in path order: to total, and
// to sets where the language has them. The files are translated side by side at the run's width: a file's translation reads
// its own tree, what trees share is only read, and it holds its fragment and bodies, which are smaller than the tree the unit
// is charged for already, so each costs nothing more.
func (s *steps) translateFiles(ctx context.Context, ru run.Unit, src lang.Source, trees []*ctree.File, failed map[string]error,
	sets *methodSets, total *lang.Counters) ([]*lang.UnitFile, error) {
	units := make([]capacity.Unit, len(s.files))
	for i, f := range s.files {
		units[i].Name = f.Path
	}
	files := make([]*lang.UnitFile, 0, len(s.files))
	err := capacity.Ordered(ctx, s.lim, capacity.ResolveMemory, s.l.h.Name()+" translate", units, nil,
		func(ctx context.Context, i int) (*translatedFile, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			tree := trees[i]
			trees[i] = nil
			return s.translated(ru, src, i, tree, failed[s.files[i].Path])
		},
		func(_ int, t *translatedFile) error {
			files = append(files, t.file)
			total.Add(&t.total)
			if sets != nil {
				sets.join(&t.classes)
			}
			return nil
		})
	return files, err
}

// translated is file i of the unit, translated from its tree; emitErr is its emit failure.
func (s *steps) translated(ru run.Unit, src lang.Source, i int, tree *ctree.File, emitErr error) (*translatedFile, error) {
	f := s.files[i]
	content, err := src.Read(f.Path)
	if err != nil {
		return nil, &run.ToolError{Err: err}
	}
	uf, err := newUnitFile(f, i, content)
	if err != nil {
		return nil, err
	}
	if tree == nil {
		tree = &ctree.File{Path: f.Path}
		if u, ok := s.l.h.(Unread); ok {
			tree.Opaque = []ctree.FileOpaque{u.UnreadFile(f.Path)}
		}
	}
	dw := &declWriter{ru: ru, l: s.l, pkg: s.l.h.Package(), file: f, content: content}
	if tn, ok := s.l.h.(TagNames); ok {
		dw.tags = tn.TagNames()
	}
	out := &translatedFile{file: uf, total: lang.NewCounters(), classes: methodSets{declared: map[string]bool{}}}
	total := &out.total
	for _, o := range tree.Opaque { // the file's not-modelled parts outside every callable
		total.NotModeled[s.l.rows[o.Row].Name]++
		total.Opaque[o.Reason.String()]++
	}
	ft, err := s.translateFile(ru, dw, tree, emitErr, total)
	if err != nil {
		return nil, err
	}
	if ft.decl.State == run.StateFailed {
		// the file fails alone: the unit's record names it (store.FailedRows), so its absence is the
		// generation's and every answer that could hold its facts says so
		total.Calls[lang.TranslateFailures]++
		uf.Failed = append(uf.Failed, ft.decl)
		return out, nil
	}
	uf.Subs = append(uf.Subs, ft.decl)
	out.classes.add(tree)
	for k, row := range ft.names.Row {
		uf.Names[row] = ft.names.Strings.At(ft.names.Name[k])
		uf.LineOf[row] = ft.names.Line[k]
	}
	if !ft.hasBodies {
		return out, nil
	}
	if ft.bodies.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
		uf.Failed = append(uf.Failed, ft.bodies)
		return out, nil
	}
	uf.Subs = append(uf.Subs, ft.bodies)
	// a callable whose translation failed: the unit's record names it, and its absence is its file's
	total.Calls[lang.TranslateFailures] += int64(len(ft.failed))
	uf.Failed = append(uf.Failed, ft.failed...)
	return out, nil
}

// translateFile settles file dw.file's translate sub-units from its checked tree. Both are keyed by what they are made
// of: the language's version (Hooks.Code), the package, the file (path, content, class), the tree's digest
// (ctree.Digest) and the emit failure that stands in for a tree. Nothing else of the unit enters: a file whose tree
// is unchanged is reused whatever else of its unit changed, and the fragment and lowering run only on a miss. What
// the unit reads of the work besides its bytes (each callable's row, name and line; the bodies' counters) is in the
// outputs, so a reused file adds the same to the unit as a translated one. emitErr is the file's emit failure (nil:
// it emitted).
func (s *steps) translateFile(ru run.Unit, dw *declWriter, tree *ctree.File, emitErr error, total *lang.Counters) (fileTranslation, error) {
	var ft fileTranslation
	f := dw.file
	td, err := ctree.Digest(tree)
	if err != nil {
		return ft, fmt.Errorf("%s: the checked tree: %w", f.Path, err)
	}
	v := s.l.Version()
	parts := [][]byte{[]byte("decl"), v[:], []byte(dw.pkg), []byte(f.Path), f.Content[:], []byte(f.Class.String()), td[:]}
	var failure *run.UnitError
	if emitErr != nil {
		failure = emitFailure(f.Path, emitErr)
		parts = append(parts, []byte("emit failed"), []byte(failure.Class.String()), []byte(failure.Reason.String()), []byte(failure.Message))
	}
	dk := run.KeyOf(parts...)
	var tasks []task
	lowered := false // the fragment ran in this unit: tasks hold the file's lowered callables
	ft.decl, err = ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitFile, Name: f.Path}, dk, func() ([]byte, error) {
		switch {
		case failure != nil:
			return nil, failure
		case tree.Err != nil: // the language could not read what the compiler wrote of this file
			return nil, run.Fail(run.ClassDeterministic, model.ReasonInternalFailure, "reading the emitter output: %v", tree.Err)
		}
		b, tk, err := dw.fragmentBlob(tree)
		if err != nil {
			return nil, err
		}
		tasks, lowered = tk, true
		if err := b.Add(secNames, 0, 0, namesOf(tk, dw.content)); err != nil {
			return nil, err
		}
		return b.Bytes()
	})
	if err != nil || ft.decl.State == run.StateFailed {
		return ft, err
	}
	if err := viewOne(ft.decl.Output, secNames, &ft.names); err != nil {
		return ft, fmt.Errorf("%s: its declarations' callables: %w", f.Path, err)
	}
	if ft.hasBodies = len(ft.names.Row) > 0; !ft.hasBodies {
		return ft, nil
	}
	var counted *lang.Counters // the bodies' counters, when they were lowered here
	ft.bodies, err = ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitFunction, Name: f.Path + " bodies"},
		run.KeyOf([]byte("bodies"), dk[:]), func() ([]byte, error) {
			if !lowered { // the declarations were reused and the bodies were not: lower them again
				_, tk, err := dw.fragmentBlob(tree)
				if err != nil {
					return nil, err
				}
				tasks = tk
			}
			c := lang.NewCounters()
			out, err := s.bodies(tasks, &c)
			counted = &c
			return out, err
		})
	if err != nil || ft.bodies.State == run.StateFailed {
		return ft, err
	}
	if counted == nil {
		var fc fileCounts
		if err := viewOne(ft.bodies.Output, secFileCounts, &fc); err != nil {
			return ft, fmt.Errorf("%s: its bodies' counters: %w", f.Path, err)
		}
		c, err := countersOf(&fc)
		if err != nil {
			return ft, fmt.Errorf("%s: its bodies' counters: %w", f.Path, err)
		}
		counted = c
	}
	total.Add(counted)
	ft.failed, err = failBodies(ru, f.Path, dk, ft.bodies.Output)
	return ft, err
}

// failBodies settles each callable the file's bodies output names as failed (failedBodies) as a failed translate
// sub-unit of its own, named by the file and the callable, so the run's report and the unit's record name it.
func failBodies(ru run.Unit, path string, dk run.Key, bodies []byte) ([]run.Result, error) {
	b, err := store.Parse(bodies)
	if err != nil {
		return nil, fmt.Errorf("%s: its bodies: %w", path, err)
	}
	i, ok := b.First(secFailedBodies)
	if !ok {
		return nil, nil
	}
	var f failedBodies
	if err := b.View(i, secFailedBodies, &f); err != nil {
		return nil, fmt.Errorf("%s: its failed callables: %w", path, err)
	}
	var out []run.Result
	for k, row := range f.Row {
		id := run.UnitID{Step: model.StageTranslate, Kind: run.UnitFunction, Name: path + ":" + f.Strings.At(f.Name[k])}
		res, err := ru.Sub(id, run.KeyOf([]byte("failed body"), dk[:], []byte(strconv.FormatUint(uint64(row), 10))), func() ([]byte, error) {
			ue := run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s", f.Strings.At(f.Message[k]))
			ue.Stack = f.Strings.At(f.Stack[k])
			return nil, ue
		})
		if err != nil {
			return nil, err
		}
		out = append(out, res)
	}
	return out, nil
}

// namesOf are tasks' callables: each one's row, name and line in content.
func namesOf(tasks []task, content []byte) *callableNames {
	n := &callableNames{}
	in := model.NewInterner(&n.Strings)
	for _, tk := range tasks {
		n.Row = append(n.Row, tk.row)
		n.Name = append(n.Name, in.Intern(tk.name))
		n.Line = append(n.Line, lineOf(content, tk.fn.Site.Start))
	}
	return n
}

// viewOne reads the one section of kind k of blob out into v.
func viewOne(out []byte, k store.SectionKind, v any) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	i, ok := b.First(k)
	if !ok {
		return fmt.Errorf("%w: no section %d", store.ErrCorrupt, k)
	}
	return b.View(i, k, v)
}

// countsOfFile is c in its stored form, each map's keys in order.
func countsOfFile(c *lang.Counters) *fileCounts {
	fc := &fileCounts{N: []int64{c.Ops, c.Bodies, c.MaxOps, c.Truncated}}
	in := model.NewInterner(&fc.Strings)
	add := func(m uint32, counts map[string]int64) {
		for _, k := range sortedKeys(counts) {
			fc.Map, fc.Key, fc.Count = append(fc.Map, m), append(fc.Key, in.Intern(k)), append(fc.Count, counts[k])
		}
	}
	add(countByBasis, c.ByBasis)
	add(countCalls, c.Calls)
	add(countOpaque, c.Opaque)
	add(countNotModeled, c.NotModeled)
	rows := map[string]int64{}
	for r, n := range c.Rows {
		rows[strconv.FormatUint(uint64(r), 10)] = n
	}
	add(countRows, rows)
	return fc
}

// countersOf is the counters fc stores.
func countersOf(fc *fileCounts) (*lang.Counters, error) {
	if len(fc.N) != 4 || len(fc.Map) != len(fc.Key) || len(fc.Key) != len(fc.Count) {
		return nil, fmt.Errorf("%w: counter columns differ", store.ErrCorrupt)
	}
	c := lang.NewCounters()
	c.Ops, c.Bodies, c.MaxOps, c.Truncated = fc.N[0], fc.N[1], fc.N[2], fc.N[3]
	for i := range fc.Key {
		if int(fc.Key[i]) >= fc.Strings.Len() {
			return nil, fmt.Errorf("%w: counter key %d", store.ErrCorrupt, fc.Key[i])
		}
		k := fc.Strings.At(fc.Key[i])
		switch fc.Map[i] {
		case countByBasis:
			c.ByBasis[k] += fc.Count[i]
		case countCalls:
			c.Calls[k] += fc.Count[i]
		case countOpaque:
			c.Opaque[k] += fc.Count[i]
		case countNotModeled:
			c.NotModeled[k] += fc.Count[i]
		case countRows:
			r, err := strconv.ParseUint(k, 10, 16)
			if err != nil {
				return nil, fmt.Errorf("%w: construct row %q", store.ErrCorrupt, k)
			}
			c.Rows[uint16(r)] += fc.Count[i]
		default:
			return nil, fmt.Errorf("%w: counter map %d", store.ErrCorrupt, fc.Map[i])
		}
	}
	return &c, nil
}
