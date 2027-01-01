package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/component"
)

// locksRead is what prove reads of the graph for the row of the order of the locks, of a program in the language its files are in.
func locksRead(t *testing.T, language string, files map[string]string) (row *verification.RowMap, order *component.Order) {
	t.Helper()
	h := hold(t, language, files)
	of := func(string) (verification.Ask, error) {
		sess, err := gql.OpenSession("")
		return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
			out, err := gql.Run(ctx, gql.Config{Reader: h.Reader, Session: sess,
				Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
			return []byte(out), err
		}, err
	}
	row, err := verification.ReadRow(t.Context(), widthOf(t, cap(machines)), "5.4", of)
	ok(t, err)
	order, err = component.Read(t.Context(), widthOf(t, cap(machines)), func() (component.Ask, error) {
		ask, err := of("")
		return component.Ask(ask), err
	})
	ok(t, err)
	return row, order
}

// statesOfPrograms are the most states of a case that TLC looks at in these tests. Each result is the same from 500 on, and with
// 100,000; with 300 the locks of gate.go are no longer Safe. More only takes longer, where a circle is too large in any case.
const statesOfPrograms = 600

// together answers many questions by few machines: the cases of all of them, each different one once, are those of a few.
type together struct {
	mu        sync.Mutex
	questions []*component.Question
	place     map[string]int // in questions, by what TLC is given of it
	answers   []*component.Answers
}

// sameTo is what a question is to TLC: all but the names of the functions and the places in the code.
func sameTo(q *component.Question) (string, error) {
	bare := component.Question{Cases: q.Cases}
	for _, f := range q.Functions {
		steps := slices.Clone(f.Steps)
		for i := range steps {
			steps[i].Place = ""
		}
		bare.Functions = append(bare.Functions, component.Procedure{Steps: steps})
	}
	out, err := json.Marshal(bare)
	return string(out), err
}

// Ask notes the question, and gives its answer once there is one.
func (g *together) Ask(_ context.Context, q *component.Question) (*component.Answers, error) {
	key, err := sameTo(q)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	i, known := g.place[key]
	if !known {
		if g.answers != nil {
			return nil, errors.New("a question that was not asked before")
		}
		i = len(g.questions)
		g.place[key], g.questions = i, append(g.questions, q)
	}
	if g.answers == nil {
		return &component.Answers{Cases: make([]component.Answer, len(q.Cases))}, nil
	}
	return g.answers[i], nil
}

// joined is one question with the cases of all these. The functions of each come after those of the one before.
func joined(of []*component.Question) *component.Question {
	all := &component.Question{}
	for _, q := range of {
		before := len(all.Functions)
		after := func(functions []int) []int {
			out := make([]int, len(functions))
			for i, f := range functions {
				out[i] = before + f
			}
			return out
		}
		for _, f := range q.Functions {
			f.Steps = slices.Clone(f.Steps)
			for i := range f.Steps {
				f.Steps[i].Runs = slices.Clone(f.Steps[i].Runs)
				for r := range f.Steps[i].Runs {
					if to := &f.Steps[i].Runs[r].Function; *to >= 0 {
						*to += before
					}
				}
			}
			all.Functions = append(all.Functions, f)
		}
		for _, c := range q.Cases {
			c.Begins, c.Repeats = after(c.Begins), after(c.Repeats)
			all.Cases = append(all.Cases, c)
		}
	}
	return all
}

// split gives the answers of joined back to each of its questions.
func split(of []*component.Question, all *component.Answers) []*component.Answers {
	var out []*component.Answers
	before, cases := 0, all.Cases
	for _, q := range of {
		a := &component.Answers{Cases: cases[:len(q.Cases)]}
		cases = cases[len(q.Cases):]
		for _, c := range a.Cases {
			for _, circle := range c.Circles {
				for i := range circle.Moves {
					circle.Moves[i].At.Function -= before
				}
				for i := range circle.Waits {
					circle.Waits[i].At.Function -= before
				}
				for i := range circle.Held {
					circle.Held[i].At.Function -= before
				}
			}
		}
		out, before = append(out, a), before+len(q.Functions)
	}
	return out
}

// TestLocks: each lock of the programs of the order of locks (TestVerification_theOrderOfLocks) is Safe, Broken or a Gap, as
// its line says before " LOCK ": Safe, too, where TLC finds that a lock around the two keeps the circle from closing (gate.go).
func TestLocks(t *testing.T) {
	e := lockEngine(t)
	t.Parallel()
	type program struct {
		files map[string]string
		row   *verification.RowMap
		order *component.Order
	}
	paths := heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/component"), "*.txtar")
	programs := make([]program, len(paths))
	g := &together{place: map[string]int{}}
	prove := func(t *testing.T, p program) *verification.Proof {
		t.Helper()
		prover := locksProver(g)
		prover.States = statesOfPrograms
		proof, err := prover.Prove(t.Context(), widthOf(t, 1), p.row, p.order)
		ok(t, err)
		return proof
	}
	t.Run("read", func(t *testing.T) {
		for i, path := range paths {
			t.Run(heldfixture.Name(path), func(t *testing.T) {
				t.Parallel()
				p := program{files: heldfixture.Read(t, path).Files}
				p.row, p.order = locksRead(t, heldfixture.Name(path), p.files)
				prove(t, p)
				programs[i] = p
			})
		}
	})
	if t.Failed() {
		return
	}
	bySize := slices.SortedFunc(maps.Keys(g.place), func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	g.answers = make([]*component.Answers, len(g.questions))
	t.Run("ask", func(t *testing.T) {
		for m := range asks {
			t.Run(strconv.Itoa(m), func(t *testing.T) {
				t.Parallel()
				var of []*component.Question
				for i := m; i < len(bySize); i += asks {
					of = append(of, g.questions[g.place[bySize[i]]])
				}
				answers, err := ask(t, e, joined(of))
				ok(t, err)
				for i, a := range split(of, answers) {
					g.answers[g.place[bySize[m+i*asks]]] = a
				}
			})
		}
	})
	if t.Failed() {
		return
	}
	for i, p := range programs {
		t.Run(heldfixture.Name(paths[i]), func(t *testing.T) { statedOf(t, p.files, prove(t, p)) })
	}
}

// asks are the machines that answer the questions of all programs, half of those there is room for: the other tests run beside.
var asks = max(1, cap(machines)/2)

// statedOf compares each lock of the proof with the word on its line.
func statedOf(t *testing.T, files map[string]string, p *verification.Proof) {
	t.Helper()
	var want, got []string
	for file, text := range files {
		for i, line := range strings.Split(text, "\n") {
			before, _, marked := strings.Cut(line, " LOCK ")
			if !marked {
				continue
			}
			said := false
			for _, is := range []verification.Status{verification.Safe, verification.Broken, verification.Gap} {
				if slices.Contains(strings.Fields(before), string(is)) {
					want, said = append(want, fmt.Sprintf("%s:%d %s", file, i+1, is)), true
				}
			}
			if !said {
				t.Errorf("%s:%d does not say what the lock is", file, i+1)
			}
		}
	}
	for _, at := range p.Places {
		got = append(got, at.Place+" "+string(at.Status))
	}
	slices.Sort(got)
	slices.Sort(want)
	if got = slices.Compact(got); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s\nof\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), p.Text())
	}
}

// twice are two pairs of locks, each taken in both orders by functions that nothing says run at the same time.
const twice = `package main

import "sync"

type pair struct{ a, b sync.Mutex }

type other struct{ c, d sync.Mutex }

func main() {
	var p pair
	var o other
	p.there()
	p.back()
	o.there()
	o.back()
}

func (p *pair) there() {
	p.a.Lock()
	p.b.Lock()
	p.b.Unlock()
	p.a.Unlock()
}

func (p *pair) back() {
	p.b.Lock()
	p.a.Lock()
	p.a.Unlock()
	p.b.Unlock()
}

func (o *other) there() {
	o.c.Lock()
	o.d.Lock()
	o.d.Unlock()
	o.c.Unlock()
}

func (o *other) back() {
	o.d.Lock()
	o.c.Lock()
	o.c.Unlock()
	o.d.Unlock()
}
`

// answering is an engine that answers a question so.
type answering func(ctx context.Context, q *component.Question) (*component.Answers, error)

func (a answering) Ask(ctx context.Context, q *component.Question) (*component.Answers, error) {
	return a(ctx, q)
}

// The proof is the same at any width, the engine is asked of each circle once, and as many at once as the width allows.
func TestProveLocks_atAnyWidth(t *testing.T) {
	row, order := locksOf(t, twice)
	if len(order.Components) != 2 {
		t.Fatalf("got %d circles", len(order.Components))
	}
	var first *verification.Proof
	for _, width := range []int{1, 2} {
		var mu sync.Mutex
		now, most, asked := 0, 0, 0
		met := make(chan struct{})
		engine := answering(func(ctx context.Context, q *component.Question) (*component.Answers, error) {
			mu.Lock()
			asked++
			if now++; now > most {
				most = now
			}
			if now == width {
				select {
				case <-met:
				default:
					close(met)
				}
			}
			mu.Unlock()
			select { // until as many are here as may be
			case <-met:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			mu.Lock()
			now--
			mu.Unlock()
			return &component.Answers{Cases: make([]component.Answer, len(q.Cases))}, nil
		})
		p, err := locksProver(engine).Prove(t.Context(), widthOf(t, width), row, order)
		ok(t, err)
		if first == nil {
			first = p
		}
		if !reflect.DeepEqual(p, first) {
			t.Errorf("at width %d it is\n%s\nand at width 1\n%s", width, p.Text(), first.Text())
		}
		if asked != 2 || most != width || p.Counts.Places != 4 || p.Counts.Safe != 4 {
			t.Errorf("at width %d: %d asked, %d at once,\n%s", width, asked, most, p.Text())
		}
	}
}

func TestProveLocks_stops(t *testing.T) {
	row, order := locksOf(t, twice)
	for _, width := range []int{1, 2} {
		ctx, cancel := context.WithCancel(t.Context())
		engine := answering(func(ctx context.Context, _ *component.Question) (*component.Answers, error) {
			cancel()
			<-ctx.Done()
			return nil, ctx.Err()
		})
		if p, err := locksProver(engine).Prove(ctx, widthOf(t, width), row, order); p != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled at width %d: got %v, %v", width, p, err)
		}
		engine = func(context.Context, *component.Question) (*component.Answers, error) { panic("the engine") }
		if p, err := locksProver(engine).Prove(t.Context(), widthOf(t, width), row, order); p != nil || err == nil || !strings.Contains(err.Error(), "panic: the engine") {
			t.Errorf("a panic at width %d: got %v, %v", width, p, err)
		}
		engine = func(context.Context, *component.Question) (*component.Answers, error) {
			return nil, errors.New("no program")
		}
		if p, err := locksProver(engine).Prove(t.Context(), widthOf(t, width), row, order); p != nil || err == nil || !strings.Contains(err.Error(), "pair.a") && !strings.Contains(err.Error(), "other.c") {
			t.Errorf("an error at width %d does not name the locks: got %v, %v", width, p, err)
		}
	}
}

// A circle of more steps than states may be looked at is not asked of the engine.
func TestProveLocks_tooLarge(t *testing.T) {
	row, order := locksOf(t, twice)
	prover := locksProver(answering(func(context.Context, *component.Question) (*component.Answers, error) {
		return nil, errors.New("it is asked")
	}))
	prover.States = 1
	p, err := prover.Prove(t.Context(), widthOf(t, 1), row, order)
	ok(t, err)
	if want := (verification.Lacks{Kind: verification.LacksWhole, Count: 4, Alone: 4}); p.Counts.Gap != 4 || len(p.Counts.Lacks) != 1 || p.Counts.Lacks[0] != want {
		t.Errorf("got\n%s", p.Text())
	}
}

func locksProver(e component.Engine) component.Prover {
	return component.Prover{Engine: e, Cost: 1, States: 1000, Watch: func(string) func(int, int, int) { return func(int, int, int) {} }}
}

func widthOf(t *testing.T, width int) *capacity.Limits {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	ok(t, err)
	return lim
}

// locksOf is what prove reads of the graph for the row of the order of the locks, of a program of one file.
func locksOf(t *testing.T, src string) (*verification.RowMap, *component.Order) {
	t.Helper()
	pin := pinnedOf(t, src)
	of := asker(proveCommand, pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow)
	row, err := verification.ReadRow(t.Context(), widthOf(t, 2), "5.4", of)
	ok(t, err)
	order, err := component.Read(t.Context(), widthOf(t, 2), func() (component.Ask, error) {
		ask, err := of("")
		return component.Ask(ask), err
	})
	ok(t, err)
	return row, order
}

// The settings of the engine go with the rows that it is asked of, all of them, and with no other.
func TestProveLocks_settings(t *testing.T) {
	java, jar := filepath.Join(t.TempDir(), "java"), filepath.Join(t.TempDir(), "tla2tools.jar")
	ok(t, os.WriteFile(java, []byte("#!/bin/sh\n"), 0o755))
	ok(t, os.WriteFile(jar, nil, 0o644))
	all := circles{java: java, jar: jar, time: time.Second, memory: 1, states: 1}
	but := func(change func(*circles)) circles {
		c := all
		change(&c)
		return c
	}
	for name, c := range map[string]struct {
		command string
		of      circles
		says    string // "": it is taken
	}{
		"all":            {"prove 5.4", all, ""},
		"none":           {"prove 5.4", circles{}, "needs -tlc-java and -tlc-jar"},
		"no java":        {"prove 5.4", but(func(c *circles) { c.java = "" }), "needs -tlc-java and -tlc-jar"},
		"no jar":         {"prove 5.4", but(func(c *circles) { c.jar = "" }), "needs -tlc-java and -tlc-jar"},
		"no time":        {"prove 5.4", but(func(c *circles) { c.time = 0 }), "needs -tlc-time"},
		"no memory":      {"prove 5.4", but(func(c *circles) { c.memory = 0 }), "needs -tlc-time"},
		"no states":      {"prove 5.4", but(func(c *circles) { c.states = 0 }), "needs -tlc-time"},
		"java not there": {"prove 5.4", but(func(c *circles) { c.java += "x" }), "-tlc-java"},
		"jar not there":  {"prove 5.4", but(func(c *circles) { c.jar += "x" }), "-tlc-jar"},
		"another row":    {"prove 1.3", all, "go with prove and a row about locks"},
		"no prove":       {"map", all, "go with prove and a row about locks"},
		"none for these": {"prove 1.3", circles{}, ""},
	} {
		err := c.of.check(c.command)
		if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: got %v, want %q", name, err, c.says)
		}
	}
	if err := (z3{path: java, time: time.Second, memory: 1}).check("prove 5.4"); err == nil {
		t.Error("the settings of Z3 are taken with a row about locks")
	}
}
