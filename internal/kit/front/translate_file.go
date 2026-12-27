package front

import (
	"fmt"
	"strconv"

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
)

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
	return ft, nil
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
