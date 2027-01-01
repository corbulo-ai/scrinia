package front

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// materialise writes the unit's files under a fresh directory for the compiler, which reads files by path.
func (s *steps) materialise(src lang.Source) (string, error) {
	dir, err := os.MkdirTemp("", "scrinia-kit-")
	if err != nil {
		return "", err
	}
	for _, f := range s.files {
		b, err := src.Read(f.Path)
		if err != nil {
			return dir, &run.ToolError{Err: err}
		}
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return dir, err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return dir, err
		}
	}
	return dir, nil
}

// compiler is the unit's compiler: the one its build configuration makes (Configured), else the language itself.
func (s *steps) compiler() (Compiler, error) {
	switch c := s.l.h.(type) {
	case Configured:
		comp, err := c.Build(s.files, s.config)
		if err != nil {
			return nil, run.Fail(run.ClassDeterministic, model.ReasonConfiguration, "build configuration: %v", err)
		}
		return comp, nil
	case Compiler:
		return c, nil
	}
	return nil, fmt.Errorf("%s compiles its files neither itself nor through a build configuration", s.l.h.Name())
}

// emitted is one compiled file's output and, for a language read file by file (rd), what adds its decoded form to
// the unit.
type emitted struct {
	out     Output
	add     func()
	waits   bool  // its output is kept in bytes until its adding, which decodes it
	charged int64 // what the unit was charged for it until its adding (capacity.Window.Enter)
}

// emit runs the emitter on every compiled file of the unit and returns the outputs in path order, whatever order
// they finished in. The files are independent (one compiler process each), so they run through the capacity
// fan-out at the run's width, each holding the language's estimate of one emit (EmitMemory) of the resolve memory
// budget. A file the compiler rejects is its own output's error: it fails alone. Cancelling ctx ends the emits
// and is emit's error, never a file's.
//
// With a reader (a Streamed language's), a file's output is decoded in the same unit of work, as soon as its
// compiler ends, and its bytes are released there: the output returned has none. The decoded form is added to the
// reader in path order. What the unit's emits hold at once is therefore bounded by the fan-out, not by the number
// of files: each file holds the one estimate the language states (EmitMemory) from the start of its emit until its
// adding, and the files between start and adding are what the resolve memory budget admits
// (capacity.OrderedHeld). A file whose compiler runs long therefore does not stop the others from starting: the
// width stays busy behind it. Only the files within the run's width of the next to add are held decoded; one
// further ahead keeps its output in the bytes it arrived in until its turn, and is decoded at its adding (a
// decoded output waiting its turn held twice to three times its bytes: on nlohmann_json the decoded outputs
// waiting behind a long file doubled the run's heap). A language that states no estimate keeps the run's width of
// files between start and adding (capacity.Ordered).
//
// With a reader and the unit ru (nil: no unit to charge, a test of the emits alone), what the files hold is the
// unit's charge, on its step's ledger (capacity.Window): each file its estimate from its start until its adding,
// less what the reader keeps of it, which is charged from then on (Reader.Held, the declarations no earlier file
// gave). The files between start and adding are then those the unit's budget holds beside what it keeps, not the
// whole budget beside it: a file waits for the files before it to be added while its estimate would take the unit
// past its budget, and one with none before it in flight runs alone in the room left. Once what the reader keeps
// passes the budget, the unit stops at its budget (run.Spec.StopAtBudget), naming the claim that holds it.
func (s *steps) emit(ctx context.Context, ru run.Unit, src lang.Source, rd Reader) (_ []Output, err error) {
	dir, err := s.materialise(src)
	defer func() {
		if dir != "" {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()
	if err != nil {
		return nil, err
	}
	if s.lim == nil {
		return nil, fmt.Errorf("%s: emit before the run's limits are known", s.l.h.Name())
	}
	s.byPath = make(map[string]lang.File, len(s.files)) // read by the emits, which run at once (emitFile)
	for _, f := range s.files {
		s.byPath[f.Path] = f
	}
	if b, ok := s.l.h.(Batched); ok {
		if dep, ok := s.l.h.(Dependent); ok && ru != nil {
			if rd != nil {
				return nil, fmt.Errorf("%s: a dependent language's outputs are kept as emit records, not streamed", s.l.h.Name())
			}
			return s.emitDependent(ctx, ru, dir, b, dep)
		}
		return s.emitBatches(ctx, dir, b, rd)
	}
	comp, err := s.compiler()
	if err != nil {
		return nil, err
	}
	var cost int64
	if m, ok := s.l.h.(EmitMemory); ok {
		cost = m.EmitMemory()
	}
	var units []capacity.Unit
	for _, f := range s.files {
		if s.l.h.Compiled(f.Path) {
			units = append(units, capacity.Unit{Name: f.Path, Cost: cost})
		}
	}
	outs := make([]Output, 0, len(units))
	fan := capacity.Ordered[emitted]
	if cost > 0 {
		fan = capacity.OrderedHeld[emitted]
	}
	var win *capacity.Window
	if rd != nil && ru != nil {
		// the unit's charge holds the files in flight: the compilers running are bounded by the run's width, the
		// files between start and adding by the unit's budget beside what it keeps (the window), never by the width's
		// count, so a long file at the head does not idle the width behind it
		if win, err = capacity.NewWindow(s.lim.Value(capacity.ResolveMemory), s.admitted, ru.Grow, ru.Shrink); err != nil {
			return nil, err
		}
	}
	// near is how far past the next file to add a file may be and still be decoded where it was emitted: the run's
	// width, as many as run at once. A file further ahead waits for its turn in the bytes it arrived in, which are
	// smaller than its decoded form, and is decoded when it is added.
	near := s.lim.Get(capacity.UnitWidth).Value
	var next atomic.Int64 // the next file to add
	decode := func(e *emitted) error {
		return capacity.Recover(func() error {
			e.add = rd.Decode(e.out)
			e.out.Bytes, e.waits = nil, false
			return nil
		})
	}
	err = fan(ctx, s.lim, capacity.ResolveMemory, s.l.h.Name()+" emit", units, nil,
		func(ctx context.Context, i int) (emitted, error) {
			var charged int64
			if win != nil {
				var err error
				if charged, err = win.Enter(ctx, i, cost); err != nil {
					return emitted{}, err
				}
			}
			b, err := s.emitFile(ctx, ru, comp, dir, units[i].Name) // reused from its emit record when it holds one
			if cerr := ctx.Err(); cerr != nil {
				return emitted{}, cerr // cancelled: the compiler was stopped, the file did not fail
			}
			// a file that does not compile fails alone
			e := emitted{out: Output{Path: units[i].Name, Bytes: b, Err: err}, charged: charged}
			if rd != nil && err == nil {
				if int64(i) >= next.Load()+near {
					e.waits = true
					return e, nil
				}
				err := decode(&e)
				return e, err
			}
			return e, nil
		},
		func(i int, e emitted) error {
			if e.waits {
				if err := decode(&e); err != nil {
					return err
				}
			}
			outs = append(outs, e.out)
			// the next file to add moves only once this one is added: moved before, a file a width past this one
			// could be decoded while this one, decoded too, is still being added (width + 1 decoded, not added)
			before := held(rd)
			if e.add != nil {
				if err := capacity.Recover(func() error {
					e.add()
					return nil
				}); err != nil {
					return err
				}
			}
			if win != nil {
				if err := win.Settle(ctx, e.charged, held(rd)-before); err != nil {
					return err
				}
			}
			next.Store(int64(i) + 1)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return outs, nil
}

// held is what reader rd holds (Reader.Held); nothing without one.
func held(rd Reader) int64 {
	if rd == nil {
		return 0
	}
	return rd.Held()
}

// batches splits n files into contiguous batches of near-equal size: as few as hold every file where one batch
// holds at most the most files whose process fits the whole resolve budget (a batch costing more could only run
// alone, OverClaim), and as many as keep the run's width busy where each still holds at least least files (a smaller
// batch spends more on its process's start than on its files). A batch is its files' [start, end) range.
func batches(n, width, least int, fits func(k int) bool) [][2]int {
	if n == 0 {
		return nil
	}
	most := n
	for most > 1 && !fits(most) { // the budget admits fewer: halve, then grow back by single files
		most /= 2
	}
	for most < n && fits(most+1) {
		most++
	}
	k := (n + most - 1) / most
	if busy := max(1, min(width, n/max(least, 1))); busy > k {
		k = busy
	}
	out := make([][2]int, 0, k)
	for i := 0; i < k; i++ {
		out = append(out, [2]int{i * n / k, (i + 1) * n / k})
	}
	return out
}

// batchCost is the memory of a process over n of the program's all compiled files, with others beside them: a compiler
// reads the rest of the program for its declarations as the batch names it, and holds what it read as it holds a
// context file. A process without room for that fails, and is run again in halves that read as much: kafka's 6,385 files
// took 647 s so, and 125 s on half the cores with room. Where the budget is smaller than that, it is the whole budget, or
// what the batch's own files take: the number of batches does not change.
func batchCost(b Batched, n, all, others int, budget int64) int64 {
	return max(b.BatchMemory(n, others), min(b.BatchMemory(n, max(others, all-n)), budget))
}

// emitBatches is emit for a Batched language: the compiled files in batches (batches), each batch one compiler
// process holding its estimate of the resolve memory budget from its start until its files are added, run through
// the capacity fan-out at the run's width. With a reader, a batch's outputs are decoded in its unit of work as
// they arrive and added in path order. A file the compiler rejected fails alone; a process that failed is run again
// over the files it wrote nothing for, in halves, so a file fails with a process's error only when the process ran it
// alone. Cancelling ctx ends the batches and is emit's error.
func (s *steps) emitBatches(ctx context.Context, dir string, b Batched, rd Reader) ([]Output, error) {
	paths := s.compiled()
	return s.emitSome(ctx, dir, b, rd, paths, paths, false)
}

// compiled are the unit's compiled files (Hooks.Compiled), in path order.
func (s *steps) compiled() []string {
	var paths []string
	for _, f := range s.files {
		if s.l.h.Compiled(f.Path) {
			paths = append(paths, f.Path)
		}
	}
	return paths
}

// emitSome is emitBatches over some of the unit's compiled files (some, in path order, of paths: every compiled
// file, where the compiler finds what some name). With asFull, some that fit in one batch of the full emit's plan
// (emitBatches over paths) are one batch, holding that full batch's memory: a compiler reading the whole of a
// program's source path for a few files' declarations holds what it holds for a full batch, and a process sized for
// a few files spends its time collecting (a Java PR head's 9 files ran 20s a process at a 47 MB heap).
func (s *steps) emitSome(ctx context.Context, dir string, b Batched, rd Reader, paths, some []string, asFull bool) ([]Output, error) {
	budget := s.lim.Value(capacity.ResolveMemory)
	width := int(s.lim.Get(capacity.UnitWidth).Value)
	others, err := b.Context(dir, paths)
	if err != nil {
		return nil, fmt.Errorf("%s emit: %w", s.l.h.Name(), err)
	}
	fits := func(k int) bool { return b.BatchMemory(k, others) <= budget }
	plan := batches(len(some), width, b.MinBatch(), fits)
	cost := func(r [2]int) int64 { return batchCost(b, r[1]-r[0], len(paths), others, budget) }
	if asFull {
		most := 0 // the largest batch of the full emit's plan
		for _, r := range batches(len(paths), width, b.MinBatch(), fits) {
			most = max(most, r[1]-r[0])
		}
		if len(some) <= most {
			plan = [][2]int{{0, len(some)}}
			cost = func([2]int) int64 { return batchCost(b, most, len(paths), others, budget) }
		}
	}
	units := make([]capacity.Unit, len(plan))
	for i, r := range plan {
		units[i] = capacity.Unit{Name: fmt.Sprintf("%s..%s", some[r[0]], some[r[1]-1]), Cost: cost(r)}
	}
	outs := make([]Output, 0, len(some))
	err = capacity.OrderedHeld[[]emitted](ctx, s.lim, capacity.ResolveMemory, s.l.h.Name()+" emit", units, nil,
		func(ctx context.Context, i int) ([]emitted, error) {
			files := some[plan[i][0]:plan[i][1]]
			got := make([]emitted, 0, len(files))
			var cbErr error // a defect of the language's batch or reader: the unit fails, not the batch's files
			held := capacity.Held(s.lim, capacity.ResolveMemory, units[i].Cost)
			// run emits part, a run of the batch's files that got no output yet, in one process. A process that fails
			// before writing every file is run again over the rest, halved, so the files it fails on are found: only a
			// file a process fails on alone fails, with that process's error.
			var run func(part []string)
			run = func(part []string) {
				if ctx.Err() != nil || cbErr != nil {
					return
				}
				start := len(got)
				s.processes.Add(1)
				perr := b.EmitBatch(ctx, dir, paths, part, held, func(path string, out []byte, err error) error {
					if n := len(got); n >= len(files) || files[n] != path || n-start >= len(part) {
						cbErr = fmt.Errorf("%s emit: output for %s out of the batch's order", s.l.h.Name(), path)
						return cbErr
					}
					e := emitted{out: Output{Path: path, Bytes: out, Err: err}}
					if rd != nil && err == nil {
						if rerr := capacity.Recover(func() error {
							e.add = rd.Decode(e.out)
							return nil
						}); rerr != nil {
							cbErr = rerr
							return rerr
						}
						e.out.Bytes = nil
					}
					if dec, ok := s.l.h.(Decoder); ok && rd == nil && err == nil {
						if rerr := capacity.Recover(func() error {
							e.out.Decoded, e.out.Bytes = dec.Decode(e.out.Bytes), nil
							return nil
						}); rerr != nil {
							cbErr = rerr
							return rerr
						}
					}
					got = append(got, e)
					return nil
				})
				if ctx.Err() != nil || cbErr != nil || perr == nil {
					return
				}
				rest := part[len(got)-start:]
				switch len(rest) {
				case 0:
				case 1:
					got = append(got, emitted{out: Output{Path: rest[0], Err: perr}})
				default:
					run(rest[:len(rest)/2])
					run(rest[len(rest)/2:])
				}
			}
			run(files)
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr // cancelled: the process was stopped, no file failed
			}
			if cbErr != nil {
				return nil, cbErr
			}
			return got, nil
		},
		func(i int, es []emitted) error {
			for _, e := range es {
				outs = append(outs, e.out)
				if e.add != nil {
					if err := capacity.Recover(func() error {
						e.add()
						return nil
					}); err != nil {
						return err
					}
				}
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return outs, nil
}
