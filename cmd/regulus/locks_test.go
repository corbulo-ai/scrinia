package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/verification/component"
	"github.com/corbulo-ai/scrinia/verification/tlc"
)

// lockEngine is TLC where the environment names the two programs.
func lockEngine(t *testing.T) tlc.Engine {
	t.Helper()
	e := tlc.Engine{Machine: os.Getenv("CORBULO_TLC_JAVA"), Jar: os.Getenv("CORBULO_TLC_JAR"), Dir: t.TempDir(), Time: 2 * time.Minute, Memory: machineMemory}
	if e.Machine == "" || e.Jar == "" {
		t.Skip("CORBULO_TLC_JAVA and CORBULO_TLC_JAR name no program of Java and no file of TLC")
	}
	return e
}

// machineMemory is what one machine of these tests may take.
const machineMemory = 1 << 30

// machines has room for as many machines as run at once: the tests run side by side, and each machine is a process that takes
// machineMemory and one processor. Together they take no more than 8 GiB, for the tests of other packages run beside these, and no more processors than this process has.
var machines = make(chan struct{}, min((8<<30)/machineMemory, runtime.GOMAXPROCS(0)))

// machine waits for the room of one until the test ends.
func machine(t *testing.T) (leave func()) {
	t.Helper()
	select {
	case machines <- struct{}{}:
		return func() { <-machines }
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
		return nil
	}
}

// ask puts the question to a machine of its own.
func ask(t *testing.T, e tlc.Engine, q *component.Question) (*component.Answers, error) {
	t.Helper()
	defer machine(t)()
	return e.Ask(t.Context(), q)
}

var mu = component.Name{"self"}

func take(lock, then int) component.Step {
	return component.Step{Do: component.Take, Lock: lock, Of: mu, To: []int{then}}
}

func read(lock, then int) component.Step {
	s := take(lock, then)
	s.Read = true
	return s
}

func give(lock, then int) component.Step {
	return component.Step{Do: component.Give, Lock: lock, Of: mu, Sure: true, To: []int{then}}
}

func call(function, then int) component.Step {
	return component.Step{Do: component.Call, Runs: []component.Run{{Function: function, Of: component.Name{"self"}}}, To: []int{then}, Raise: []int{then}}
}

func start(function, then int) component.Step {
	s := call(function, then)
	s.Do, s.Raise = component.Start, nil
	return s
}

var end = component.Step{Do: component.End}

func of(steps ...component.Step) component.Procedure {
	return component.Procedure{Function: "f", Steps: steps}
}

// caseOf is a case with the functions that begin. It asks for a circle through any of the locks 1 and 2.
func caseOf(known bool, begins ...int) component.Case {
	return component.Case{Known: known, Begins: begins, Actors: 2, Objects: 2, States: 100000, Locks: []int{1, 2}}
}

// outcome is what an answer says of whether there is a circle.
type outcome string

const (
	circle    outcome = "circle"
	noCircle  outcome = "noCircle"
	undecided outcome = "undecided"
)

func outcomeOf(a component.Answer) outcome {
	switch {
	case len(a.Circles) > 0:
		return circle
	case a.Cut != "":
		return undecided
	}
	return noCircle
}

// answersTo is what one machine answers to several questions, to each as if it were alone.
func answersTo(t *testing.T, questions ...*component.Question) []*component.Answers {
	t.Helper()
	answers, err := ask(t, lockEngine(t), joined(questions))
	if err != nil {
		t.Fatal(err)
	}
	return split(questions, answers)
}

// withMore are the question, and the same with an actor and an object more.
func withMore(q *component.Question) []*component.Question {
	more := &component.Question{Functions: q.Functions, Cases: slices.Clone(q.Cases)}
	for i := range more.Cases {
		more.Cases[i].Actors++
		more.Cases[i].Objects++
	}
	return []*component.Question{q, more}
}

// outcomes asks the question, and once more with an actor and an object more, which must change nothing.
func outcomes(t *testing.T, q *component.Question) []outcome {
	t.Helper()
	return outcomesOf(t, answersTo(t, withMore(q)...))
}

// outcomesOf are those of the answers to withMore.
func outcomesOf(t *testing.T, both []*component.Answers) []outcome {
	t.Helper()
	var out [2][]outcome
	for i, answers := range both {
		for _, a := range answers.Cases {
			if a.Cut != "" && len(a.Circles) == 0 {
				t.Error("undecided:", a.Cut)
			}
			out[i] = append(out[i], outcomeOf(a))
		}
	}
	if !slices.Equal(out[0], out[1]) {
		t.Errorf("got %v, and with an actor and an object more %v", out[0], out[1])
	}
	return out[0]
}

// theOrders are two functions that take two locks in both orders, and what may be around them.
var theOrders = []component.Procedure{
	of(take(1, 1), take(2, 2), give(2, 3), give(1, 4), end), // 0: there
	of(take(2, 1), take(1, 2), give(1, 3), give(2, 4), end), // 1: back
	of(start(0, 1), call(1, 2), end),                        // 2: there beside back
	of(take(3, 1), call(0, 2), give(3, 3), end),             // 3: there under a third lock
	of(take(3, 1), call(1, 2), give(3, 3), end),             // 4: back under it
	of(call(0, 1), call(1, 2), end),                         // 5: one after the other
}

func TestAsk_twoOrders(t *testing.T) {
	t.Parallel()
	q := &component.Question{Functions: theOrders, Cases: []component.Case{
		caseOf(false, 0, 1), caseOf(true, 0, 1), caseOf(true, 2), caseOf(false, 3, 4), caseOf(true, 5), caseOf(false, 0, 3), caseOf(false, 0),
	}}
	// A known case has only the actors that something starts.
	if got, want := outcomes(t, q), []outcome{circle, noCircle, circle, noCircle, noCircle, noCircle, noCircle}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAsk_theWay(t *testing.T) {
	t.Parallel()
	answers, err := ask(t, lockEngine(t), &component.Question{Functions: theOrders, Cases: []component.Case{caseOf(true, 2)}})
	if err != nil {
		t.Fatal(err)
	}
	at := func(function, step int) component.Position { return component.Position{Function: function, Step: step} }
	if len(answers.Cases[0].Circles) != 1 {
		t.Fatalf("got %+v, want one circle, through both locks", answers.Cases[0])
	}
	a := answers.Cases[0].Circles[0]
	// The first actor takes the second lock in back, the other the first one in there, in whatever order.
	if len(a.Moves) != 4 || a.Moves[0] != (component.Move{Actor: 1, At: at(2, 0), Depth: 1}) {
		t.Errorf("got the moves %+v, want 4 of which the first starts the other actor", a.Moves)
	}
	want := []component.Wait{{Actor: 1, At: at(1, 1), Depth: 2, For: []int{2}}, {Actor: 2, At: at(0, 1), Depth: 1, For: []int{1}}}
	if !reflect.DeepEqual(a.Waits, want) {
		t.Errorf("got the waits %+v, want %+v", a.Waits, want)
	}
	if want := []component.Held{{Actor: 1, Lock: 2, At: at(1, 0)}, {Actor: 2, Lock: 1, At: at(0, 0)}}; !reflect.DeepEqual(a.Held, want) || !slices.Equal(a.Locks, []int{1, 2}) {
		t.Errorf("got the locks %v held %+v, want %+v", a.Locks, a.Held, want)
	}
}

func TestAsk_aSecondTake(t *testing.T) {
	t.Parallel()
	q := &component.Question{Functions: []component.Procedure{
		of(take(1, 1), call(1, 2), give(1, 3), end),                         // 0: takes it in a function called under it
		of(take(1, 1), give(1, 2), end),                                     // 1
		of(read(1, 1), call(3, 2), give(1, 3), end),                         // 2: the same to read
		of(read(1, 1), give(1, 2), end),                                     // 3
		of(start(1, 1), call(2, 2), end),                                    // 4: a writer beside the reader
		of(read(1, 1), call(1, 2), give(1, 3), end),                         // 5: reads, and then writes
		of(take(1, 1), call(1, 2), take(2, 3), give(2, 4), give(1, 5), end), // 6: gives back the second, and still holds the first
		of(take(2, 1), take(1, 2), give(1, 3), give(2, 4), end),             // 7
	}}
	forms := func(known bool, begins ...int) {
		for _, form := range [][2]bool{{false, false}, {false, true}, {true, false}, {true, true}} {
			c := caseOf(known, begins...)
			c.Again, c.Yields = form[0], form[1]
			q.Cases = append(q.Cases, c)
		}
	}
	forms(true, 0)
	forms(true, 4)
	forms(true, 5)
	forms(false, 6, 7)
	want := []outcome{
		circle, circle, noCircle, noCircle, // it fails where the holder may not take it again
		noCircle, circle, noCircle, noCircle, // and a reader where it waits behind the writer
		circle, circle, circle, circle, // nobody writes what he reads
		circle, circle, circle, circle, // the first one is held as long as it was not given back
	}
	if got := outcomes(t, q); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAsk_whatIsNotKnown(t *testing.T) {
	t.Parallel()
	try := take(2, 1)
	try.Tries, try.Else = true, []int{3}
	unsure := component.Step{Do: component.Give, Lock: 1, To: []int{2}}
	parent := component.Step{Do: component.Call, Runs: []component.Run{{Function: 0, Of: component.Name{"self", "parent"}}}, To: []int{2}, Raise: []int{2}}
	value := func(then int) component.Step {
		s := take(1, then)
		s.Of = component.Name{"value"}
		return s
	}
	q := &component.Question{
		Functions: []component.Procedure{
			of(take(1, 1), parent, give(1, 3), end),                                                         // 0: under its own, the lock of the object that a field leads to
			of(take(1, 1), unsure, take(1, 3), end),                                                         // 1: whether it gives it back is not known
			of(try, take(1, 2), give(2, 3), end),                                                            // 2: tries for the second lock
			of(take(1, 1), take(2, 2), give(1, 3), give(2, 4), end),                                         // 3
			of(value(1), component.Step{Do: component.Compute, Name: "value", To: []int{2}}, value(3), end), // 4: two values of one name
			of(value(1), value(2), end),                                                                     // 5: one value
		},
		Cases: []component.Case{caseOf(false, 1), caseOf(true, 1), caseOf(true, 4), caseOf(false, 4), caseOf(true, 5)},
	}
	q.Functions[0].Steps[1].Runs[0].Function = 3
	q.Cases = append(q.Cases, caseOf(false, 0), caseOf(true, 0))
	if got, want := outcomes(t, q), []outcome{circle, noCircle, noCircle, circle, circle, circle, noCircle}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAsk_aBoundLeavesItUndecided(t *testing.T) {
	t.Parallel()
	q := &component.Question{Functions: append(slices.Clone(theOrders), of(call(6, 1), end)), Cases: []component.Case{caseOf(false, 3, 4), caseOf(false, 6), caseOf(true, 2)}}
	q.Cases[0].States = 10
	answers, err := ask(t, lockEngine(t), q)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(answers.Cases[0].Cut, "more states") || !strings.Contains(answers.Cases[1].Cut, "calls itself") || outcomeOf(answers.Cases[2]) != circle {
		t.Errorf("got %+v, want the first two undecided for their bounds and the circle of the third", answers)
	}
	e := lockEngine(t)
	e.Time = time.Millisecond
	answers, err = ask(t, e, q)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range answers.Cases {
		if outcomeOf(a) != undecided || !strings.Contains(a.Cut, "1ms") {
			t.Errorf("got %+v, want no answer in the time", a)
		}
	}
}

func TestAsk_isTheSameTwice(t *testing.T) {
	t.Parallel()
	q := &component.Question{Functions: theOrders, Cases: []component.Case{caseOf(false, 0, 1, 3, 4), caseOf(true, 2)}}
	first, err := ask(t, lockEngine(t), q)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ask(t, lockEngine(t), q)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("got %+v and then %+v", first, second)
	}
}

func TestAsk_leavesNothingAndStopsWhenCancelled(t *testing.T) {
	t.Parallel()
	e := lockEngine(t)
	defer machine(t)()
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	if _, err := e.Ask(ctx, &component.Question{Functions: theOrders, Cases: []component.Case{caseOf(false, 0, 1)}}); !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want the cancellation", err)
	}
	left, err := os.ReadDir(e.Dir)
	if err != nil || len(left) > 0 {
		t.Errorf("got %v, %v left in the directory", left, err)
	}
}

// TestAsk_whatTheWaysRestOn holds of each circle which places decide between ways, one of which it needs.
func TestAsk_whatTheWaysRestOn(t *testing.T) {
	t.Parallel()
	lockEngine(t) // without it the whole test is skipped, and not only its parts
	at := func(s component.Step, place string, then ...int) component.Step {
		s.Place = place
		if len(then) > 0 {
			s.To = then
		}
		return s
	}
	there := of(at(take(1, 1), "there 1"), at(take(2, 2), "there 2"), give(2, 3), give(1, 4), end)
	back := of(at(take(2, 1), "back 2"), at(take(1, 2), "back 1"), give(1, 3), give(2, 4), end)
	run := func(first, second component.Step) component.Procedure { return of(first, second, end) }
	inTest := func(p component.Procedure) component.Procedure { // the same under a test: control may go to its end at once
		steps := []component.Step{{Do: component.Pass, To: []int{1, len(p.Steps)}}}
		for _, s := range p.Steps {
			s.To = slices.Clone(s.To)
			for i := range s.To {
				s.To[i]++
			}
			steps = append(steps, s)
		}
		return of(steps...)
	}
	either := call(0, 1)
	either.Runs = append(either.Runs, component.Run{Function: 1, Of: component.Name{"self"}})
	fails := slices.Clone(back.Steps)
	fails[0].Fails = []int{4}
	loses := of(at(take(1, 1), "there 1"), component.Step{Do: component.Pass, To: []int{2, 3}}, at(give(1, 3), "loses 1"), at(take(2, 4), "there 2"), give(2, 5), give(1, 6), end)
	programs := map[string]struct {
		functions []component.Procedure
		want      []string
	}{
		"on every way":            {[]component.Procedure{there, back, run(start(0, 1), call(1, 2))}, nil},
		"each under a test":       {[]component.Procedure{inTest(there), inTest(back), run(start(0, 1), call(1, 2))}, []string{"back 1", "back 2", "there 1", "there 2"}},
		"only one under a test":   {[]component.Procedure{there, inTest(back), run(start(0, 1), call(1, 2))}, []string{"back 1", "back 2"}},
		"a start under a test":    {[]component.Procedure{there, back, run(at(start(0, 1), "start", 1), at(call(1, 2), "call")), of(component.Step{Do: component.Pass, To: []int{1, 2}}, at(start(0, 2), "start"), at(call(1, 3), "call"), end)}, []string{"start"}},
		"one of two is called":    {[]component.Procedure{there, back, run(at(start(0, 1), "start"), at(either, "either", 2))}, []string{"either"}},
		"something may fail":      {[]component.Procedure{there, of(fails...), run(start(0, 1), call(1, 2))}, nil},
		"given back on one way":   {[]component.Procedure{loses, back, run(start(0, 1), call(1, 2))}, []string{"loses 1"}},
		"started twice in a loop": {[]component.Procedure{inTestOf(there, back), {}, of(at(start(0, 0), "loop", 0, 1), end)}, []string{"back 1", "back 2", "loop", "there 1", "there 2"}},
	}
	names := slices.Sorted(maps.Keys(programs))
	questions := make([]*component.Question, len(names))
	for i, name := range names {
		c := programs[name]
		q := &component.Question{Functions: c.functions}
		if len(q.Functions[1].Steps) == 0 {
			q.Functions[1] = back
		}
		k := caseOf(true, len(c.functions)-1)
		k.Actors = 3
		q.Cases = []component.Case{k}
		questions[i] = q
	}
	all := answersTo(t, questions...)
	for i, name := range names {
		t.Run(name, func(t *testing.T) {
			c, q, answers := programs[name], questions[i], all[i]
			if len(answers.Cases[0].Circles) == 0 {
				t.Errorf("%s: no circle: %+v", name, answers.Cases[0])
				return
			}
			if got := q.Chosen(&q.Cases[0], &answers.Cases[0].Circles[0]); !slices.Equal(got, c.want) {
				t.Errorf("%s: got %q, want %q", name, got, c.want)
			}
		})
	}
}

// inTestOf does one or the other.
func inTestOf(a, b component.Procedure) component.Procedure {
	steps := []component.Step{{Do: component.Pass, To: []int{1, 1 + len(a.Steps)}}}
	for _, p := range []component.Procedure{a, b} {
		by := len(steps)
		for _, s := range p.Steps {
			s.To = slices.Clone(s.To)
			for i := range s.To {
				s.To[i] += by
			}
			steps = append(steps, s)
		}
	}
	return of(steps...)
}
