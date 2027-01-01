package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/verification/component"
)

// The module looks at fewer states than there are. Each case here has a circle, or noCircle, that is told wrongly where one of the
// reasons that it gives for that does not hold.

func onto(s component.Step, name ...string) component.Step {
	s.Of = name
	return s
}

func goes(then ...int) component.Step { return component.Step{Do: component.Pass, To: then} }

func computes(name string, then int) component.Step {
	return component.Step{Do: component.Compute, Name: name, To: []int{then}}
}

func wants(t *testing.T, q *component.Question, want ...outcome) {
	t.Helper()
	if got := outcomes(t, q); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// wantsEach is wants of several questions, each a test of its own, which one machine answers.
func wantsEach(t *testing.T, questions map[string]*component.Question, want ...outcome) {
	t.Helper()
	names := slices.Sorted(maps.Keys(questions))
	var all []*component.Question
	for _, name := range names {
		all = append(all, withMore(questions[name])...)
	}
	answers := answersTo(t, all...)
	for i, name := range names {
		t.Run(name, func(t *testing.T) {
			if got := outcomesOf(t, answers[2*i:2*i+2]); !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

func TestSmaller_anActorThatOnlyMovesByItselfStopsNobody(t *testing.T) {
	t.Parallel()
	lockEngine(t) // without it the whole test is skipped, and not only its parts
	// The first starts the two that come to the circle, and then never takes a lock again.
	with := func(then ...component.Step) *component.Question {
		first := []component.Step{start(0, 1), start(1, 2)}
		c := caseOf(true, 2)
		c.Actors = 3
		return &component.Question{Functions: []component.Procedure{theOrders[0], theOrders[1], of(append(first, then...)...)}, Cases: []component.Case{c}}
	}
	questions := map[string]*component.Question{}
	for name, then := range map[string][]component.Step{
		"goes round":              {goes(2)},
		"goes round in two steps": {goes(3), goes(2)},
		"goes round by computing": {computes("x", 3), goes(2)},
	} {
		questions[name] = with(then...)
	}
	throughACall := with(call(3, 3), goes(2))
	throughACall.Functions = append(throughACall.Functions, of(goes(1), end))
	questions["goes round through a call"] = throughACall
	forEver := with(call(3, 3), end)
	forEver.Functions = append(forEver.Functions, of(call(3, 1), end))
	questions["calls itself for ever"] = forEver
	// It holds the third lock of an object before it starts them, and what it gives back is of one that may be another.
	orNot := with()
	orNot.Functions[2] = of(onto(take(3, 1), "x"), start(0, 2), start(1, 3), onto(give(3, 4), "y"), end)
	questions["may give back what it holds or not"] = orNot
	wantsEach(t, questions, circle)
}

func TestSmaller_aLockGivenBackFirstLosesNoCircle(t *testing.T) {
	t.Parallel()
	// The reader waits behind the writer only as long as another reader holds the lock: it is itself that one, or the third.
	q := &component.Question{Functions: []component.Procedure{
		of(read(1, 1), read(1, 2), give(1, 3), give(1, 4), end), // 0: takes it twice to read
		of(read(1, 1), give(1, 2), end),                         // 1: once
		of(take(1, 1), give(1, 2), end),                         // 2: to write
	}}
	for _, begins := range [][]int{{0, 1, 2}, {1, 2}} {
		c := caseOf(false, begins...)
		c.Yields, c.Actors, c.Locks = true, 3, []int{1}
		q.Cases = append(q.Cases, c)
	}
	wants(t, q, circle, noCircle)
}

func TestSmaller_whatIsForgottenIsNotTakenForAnother(t *testing.T) {
	t.Parallel()
	q := &component.Question{Functions: []component.Procedure{
		// 0: holds the lock of x, which nothing names any more, and takes that of y, a new object.
		of(onto(take(1, 1), "x"), onto(take(1, 2), "y"), component.Step{Do: component.Give, To: []int{3}}, end),
		// 1: names x again when control comes round: it is the same one.
		of(onto(take(1, 3), "x"), goes(0), goes(1), goes(2, 4), end),
		// 2: x is named only where the call failed.
		of(onto(take(1, 1), "x"), component.Step{Do: component.Call, Runs: []component.Run{{Function: 3, Of: mu}}, To: []int{3}, Raise: []int{2}}, onto(take(1, 3), "x"), end),
		of(goes(1, 2), end, component.Step{Do: component.End, Raises: true}), // 3
		// 4: only the caller names x while the callee takes the lock of another.
		of(computes("x", 1), component.Step{Do: component.Call, Runs: []component.Run{{Function: 5, Of: component.Name{"x"}}}, To: []int{2}, Raise: []int{2}}, onto(take(1, 3), "x"), end),
		of(onto(take(1, 1), "y"), end), // 5
	}}
	q.Cases = []component.Case{caseOf(true, 0), caseOf(true, 1), caseOf(true, 2), caseOf(true, 4)}
	for i := range q.Cases { // a name taken for another each time control comes round has no end
		q.Cases[i].States = 500
	}
	wants(t, q, noCircle, circle, circle, noCircle)
}

func TestSmaller_anActorKeepsWhatItHolds(t *testing.T) {
	t.Parallel()
	// Two are started that come with the first lock or the second to a take of the first or of the second. Who holds which decides
	// whether there is a circle. Where each holds what it takes there is noCircle, and that is the shorter way.
	c := caseOf(true, 0)
	c.Again, c.Actors = true, 3
	wants(t, &component.Question{Functions: []component.Procedure{
		of(start(1, 1), start(1, 2), end),
		of(goes(1, 3, 4, 6),
			call(2, 2), goes(7),
			call(3, 7),
			call(3, 5), goes(8),
			call(2, 8),
			take(2, 9), take(1, 9), end),
		of(take(1, 1), end),
		of(take(2, 1), end),
	}, Cases: []component.Case{c}}, circle)
}

func TestSmaller_twoOfOneFunction(t *testing.T) {
	t.Parallel()
	// Both are at the same step and hold a lock taken by one step: only what y is tells them apart.
	c := caseOf(false, 0)
	c.Again, c.Locks = true, []int{1}
	wants(t, &component.Question{Functions: []component.Procedure{
		of(onto(take(1, 1), "x"), onto(take(1, 2), "y"), onto(give(1, 3), "y"), onto(give(1, 4), "x"), end),
	}, Cases: []component.Case{c}}, circle)
}

func TestSmaller_aLockNamedByItsObject(t *testing.T) {
	t.Parallel()
	lockEngine(t) // without it the whole test is skipped, and not only its parts
	// 0 and 1 take the locks 1 and 2, parts of one object, in both orders. By the part or by the object, the answer is one.
	by := func(part ...string) []component.Procedure {
		to, own := append([]string{"self", "to"}, part...), append([]string{"self"}, part...)
		return []component.Procedure{
			of(onto(take(1, 1), own...), onto(take(2, 2), own...), onto(give(2, 3), own...), onto(give(1, 4), own...), end),
			of(onto(take(2, 1), own...), onto(take(1, 2), own...), onto(give(1, 3), own...), onto(give(2, 4), own...), end),
			of(onto(take(1, 1), to...), onto(take(1, 2), own...), onto(give(1, 3), own...), onto(give(1, 4), to...), end), // the object, and the one its field leads to
		}
	}
	questions := map[string]*component.Question{}
	for _, part := range [][]string{nil, {"&mu"}} {
		again := caseOf(false, 2)
		again.Again, again.Locks = true, []int{1}
		questions[strings.Join(part, "")] = &component.Question{Functions: by(part...), Cases: []component.Case{caseOf(false, 0, 1), caseOf(false, 0), again}}
	}
	wantsEach(t, questions, circle, noCircle, circle)
}
