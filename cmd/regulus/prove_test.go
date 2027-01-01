package main

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

const dividing = `package main

import "os"

func main() {
	n := len(os.Args)
	println(two(n, n, os.Getpid()), never(n), always(n), called(n, os.Getpid))
}

func two(x, a, b int) int {
	if a != 0 {
		return x/a + x/b
	}
	return 0
}

func never(x int) int {
	if x > 3 && x < 2 {
		return 1 / x
	}
	return 0
}

func always(x int) int {
	n := 0
	return x / n
}

func called(x int, f func() int) int {
	return x / f()
}

func unreached(x int) int {
	n := 0
	return x / n
}
`

// A row's places come out of the graph and Z3 each with its result, the two of one line apart, and the same at any width.
func TestProve(t *testing.T) {
	e := engine(t)
	pin := pinnedOf(t, dividing)
	var first *verification.Proof
	for _, width := range []int{1, 4} {
		lim, err := capacity.Effective(1<<30, width)
		ok(t, err)
		of := asker(proveCommand, pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow)
		m, err := verification.ReadRow(t.Context(), lim, "1.3", of)
		ok(t, err)
		slow := &slowest{now: fixedNow}
		p, err := function.Prover{Asker: of, Engine: e, Cost: 1, Watch: slow.watch}.Prove(t.Context(), lim, m)
		ok(t, err)
		if first == nil {
			first = p
		}
		if !reflect.DeepEqual(p, first) {
			t.Errorf("at width %d it is\n%s\nand at width 1\n%s", width, p.Text(), first.Text())
		}
		if slow.all == 0 || slow.most == 0 {
			t.Errorf("the questions are not counted: %+v", slow.all)
		}
	}
	var got []string
	for _, p := range first.Places {
		got = append(got, p.Place+" "+string(p.Status))
	}
	slices.Sort(got)
	want := []string{"f.go:12 Gap", "f.go:12 Safe", "f.go:19 Safe", "f.go:26 Broken", "f.go:30 Gap"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s", first.Text())
	}
}

// Two parameters that the one call there is gives the same value are one value: testing one of them tests the other.
func TestProve_oneValueForTwo(t *testing.T) {
	const program = `package main

import "os"

func main() {
	n := len(os.Args)
	println(two(n, n, n))
}

func two(x, a, b int) int {
	if a != 0 {
		return x / b
	}
	return 0
}
`
	p := proofOf(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "f.go": program})
	if len(p.Places) != 1 || p.Places[0].Place != "f.go:12" || p.Places[0].Status != verification.Safe {
		t.Errorf("got\n%s", p.Text())
	}
}

// A repository that divides nowhere has a proof without a place.
func TestProve_noPlace(t *testing.T) {
	pin := pinned(t)
	lim, err := capacity.Effective(1<<30, 1)
	ok(t, err)
	of := asker(proveCommand, pin, readcmd.NewRoom(pin.ClaimLeft), fixedNow)
	m, err := verification.ReadRow(t.Context(), lim, "1.3", of)
	ok(t, err)
	p, err := function.Prover{Asker: of}.Prove(t.Context(), lim, m)
	ok(t, err)
	if !strings.Contains(p.Text(), "Places to verify: 0\n") {
		t.Errorf("got\n%s", p.Text())
	}
}

// What prove needs is refused where it is missing, before a generation is read; there is no default for it.
func TestProve_refuses(t *testing.T) {
	program, err := os.Executable()
	ok(t, err)
	given := []string{"-store", "/s", "-project", "p", "-repository", "r"}
	engine := []string{"-z3", program, "-z3-time", "1s", "-z3-memory", "1048576"}
	for name, c := range map[string]struct {
		args    []string
		command string
		refused bool
	}{
		"all is given":         {engine, "prove 1.3", false},
		"another command":      {nil, "map", false},
		"no engine":            {nil, "prove 1.3", true},
		"no time":              {[]string{"-z3", program, "-z3-memory", "1048576"}, "prove 1.3", true},
		"no memory":            {[]string{"-z3", program, "-z3-time", "1s"}, "prove 1.3", true},
		"no absolute path":     {append([]string{"-z3", "z3"}, engine[2:]...), "prove 1.3", true},
		"no such program":      {append([]string{"-z3", program + ".none"}, engine[2:]...), "prove 1.3", true},
		"no row":               {engine, "prove", true},
		"a row it does not do": {engine, "prove 1.1", true},
		"an engine for a map":  {engine, "map", true},
		"a kind of the map":    {append([]string{"-place-time", "1s"}, engine...), "prove op", false},
		"no time for a place":  {engine, "prove op", true},
		"a rule":               {append([]string{"-place-time", "1s"}, engine...), "prove rule 135", false},
		"all rules":            {append([]string{"-place-time", "1s"}, engine...), "prove rules", false},
		"no engine for a rule": {nil, "prove rule 135", true},
		"no such rule":         {append([]string{"-place-time", "1s"}, engine...), "prove rule 100000", true},
		"no number of a rule":  {append([]string{"-place-time", "1s"}, engine...), "prove rule", true},
		"two rules":            {append([]string{"-place-time", "1s"}, engine...), "prove rule 135 136", true},
		"a place of a row":     {append([]string{"-place-time", "1s"}, engine...), "prove 1.3", true},
	} {
		_, command, err := parseOptions(append(append(append([]string{}, given...), c.args...), strings.Fields(c.command)...))
		if (err != nil) != c.refused || (err == nil && command != c.command) {
			t.Errorf("%s: %q, %v", name, command, err)
		}
	}
}

// As many places are worked on at once as have the memory of a question in what is left of the claim.
func TestEngineRoom(t *testing.T) {
	lim, err := capacity.Effective(1<<30, 4)
	ok(t, err)
	for _, c := range []struct{ left, memory, width, engines int64 }{
		{1 << 30, 1 << 20, 4, 4 << 20}, {5 << 20, 2 << 20, 2, 4 << 20}, {2 << 20, 2 << 20, 1, 2 << 20}} {
		of, engines, err := engineRoom(lim, c.left, c.memory)
		ok(t, err)
		if w := of.Value(capacity.UnitWidth); w != c.width || engines != c.engines {
			t.Errorf("%d bytes left, %d a question: %d at once with %d bytes, want %d with %d", c.left, c.memory, w, engines, c.width, c.engines)
		}
	}
	if _, _, err := engineRoom(lim, 1<<20, 2<<20); err == nil {
		t.Error("one question has no room, and that is no error")
	}
}

func TestEngineShare(t *testing.T) {
	for _, c := range []struct{ room, width, most, want int64 }{
		{1 << 30, 4, 1 << 30, 128 << 20},    // what there is for each
		{1 << 30, 64, 1 << 30, engineLeast}, // fewer at once, for each needs that
		{1 << 40, 4, 1 << 30, 1 << 30},      // no more than the caller allows
	} {
		if is := engineShare(c.room, c.width, c.most); is != c.want {
			t.Errorf("of %d bytes for %d at once the engine may take %d, want %d", c.room, c.width, is, c.want)
		}
	}
}

// heldBack is an engine that answers of the first place it is asked about only when another place has its result.
type heldBack struct {
	of      function.Engine
	first   chan string
	another chan struct{}
}

func (h heldBack) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	at := <-h.first
	if at == "" {
		at = q.Place.Place
	}
	h.first <- at
	if at == q.Place.Place {
		select {
		case <-h.another:
		case <-ctx.Done():
			return function.Answer{}, ctx.Err()
		}
	}
	return h.of.Ask(ctx, q)
}

// noRoom is an engine whose memory is not enough.
type noRoom struct{}

func (noRoom) Ask(context.Context, function.Question) (function.Answer, error) {
	return function.Answer{Verdict: function.Undecided, Room: true}, nil
}

// TestProveModels_order: a place that takes long holds back none after it, and the results are those of the places in their order. One
// for which the engine's share of the memory is not enough is asked again alone, of the engine that has more, and says so.
func TestProveModels_order(t *testing.T) {
	m, _ := modelsOf(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n",
		"main.go": "package main\n\nfunc a(n int) int { return 1 / n }\nfunc b(n int) int { return 2 / n }\nfunc c(n int) int { return 3 / n }\nfunc d(n int) int { return 4 / n }\n\nfunc main() { print(a(1), b(1), c(1), d(0)) }\n"}, 2, divisions)
	lim, err := capacity.Effective(1<<30, 2)
	ok(t, err)
	bounded, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	results := func(e, large function.Engine, told func(function.CheckedPlace)) []function.CheckedPlace {
		p := function.Prover{Engine: e, Large: large, Cost: 1 << 20, Room: 1 << 19, Alone: func() int64 { return 1 << 28 }, Decided: told,
			Watch: func(string) func(string, int) { return func(string, int) {} }}
		out, _, err := p.Checks(bounded, lim, m.Models, nil)
		ok(t, err)
		return out
	}
	want := results(engine(t), nil, nil)
	h := heldBack{engine(t), make(chan string, 1), make(chan struct{})}
	h.first <- ""
	told := 0
	got := results(h, nil, func(function.CheckedPlace) {
		if told++; told == len(want)-1 { // all others have theirs, though no more than two are worked on at once
			close(h.another)
		}
	})
	if !reflect.DeepEqual(got, want) || told != len(want) || len(want) < 2+1 {
		t.Errorf("%d told, got\n%+v\nwant\n%+v", told, got, want)
	}
	for i, is := range results(noRoom{}, engine(t), nil) {
		if is.Status != want[i].Status || !is.Again || !strings.Contains(is.Text(), "asked again") {
			t.Errorf("%s with more memory: %+v, want %s", is.Place, is, want[i].Status)
		}
	}
}

func TestSlowest(t *testing.T) {
	at := time.Unix(0, 0)
	s := &slowest{now: func() time.Time { at = at.Add(time.Millisecond); return at }}
	if s.String() != "" {
		t.Errorf("without a place it says %q", s)
	}
	one, other := s.watch("f:1"), s.watch("f:2")
	other("f:2", 7)
	one("f:1", 3)
	if want := "event prove asked 10 questions; the most of a place 7, f:2; the slowest line 3 ms, f:1\n"; s.String() != want {
		t.Errorf("got %q, want %q", s, want)
	}
}

func TestSpent(t *testing.T) {
	at := time.Unix(0, 0)
	now := func() time.Time { at = at.Add(time.Millisecond); return at }
	var told strings.Builder
	s := &spent{now: now, tell: func(line string) { told.WriteString(line) }, engine: fixedEngine{}, by: fixedGrower{}}
	first := &slowest{now: now}
	done := s.watch(first.watch)("f:1")
	_, err := s.Ask(t.Context(), function.Question{})
	ok(t, err)
	_, err = s.Grow(t.Context(), nil, nil)
	ok(t, err)
	done("f:1", 1)
	if want := "event prove decided f:1 in 6 ms, 1 questions; so far the engine 1 ms, reading code 1 ms\n"; told.String() != want || first.all != 1 {
		t.Errorf("got %q, want %q", told.String(), want)
	}
}

type fixedEngine struct{}

func (fixedEngine) Ask(context.Context, function.Question) (function.Answer, error) {
	return function.Answer{}, nil
}

type fixedGrower struct{}

func (fixedGrower) Grow(_ context.Context, of *codemodel.Model, _ []string) (*codemodel.Model, error) {
	return of, nil
}

func TestCallersEvent(t *testing.T) {
	if got := callersEvent(&verification.Proof{Places: []verification.Proved{{Place: "f:1"}}}); got != "" {
		t.Errorf("where nobody was asked who calls it says %q", got)
	}
	got := callersEvent(&verification.Proof{Places: []verification.Proved{
		{Place: "f:1", Work: verification.Work{Calls: 3, TestCalls: 1, Together: 2}}, {Place: "f:2", Work: verification.Work{Calls: 2, Together: 5}}}})
	if want := "event prove looked at 5 calls, 1 from tests; the most of a place 3, f:1; the most functions in one model 5, f:2\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
