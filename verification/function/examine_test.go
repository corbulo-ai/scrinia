package function

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// told is an engine that answers as it is told to.
type told func(Question) (Answer, error)

func (t told) Ask(_ context.Context, q Question) (Answer, error) { return t(q) }

// byParameter is a function that divides by its parameter n, the value 0, where the way to it is as given.
func byParameter(ways ...Way) (*Function, Failure) {
	number := Domain{Kind: Whole, Signed: true}
	f := &Function{Name: "divided", Complete: true,
		Values: []Value{
			{Of: number, Does: Parameter, Name: "n", Places: []string{"f:1"}},
			{Of: number, Does: Constant, Constant: "0"},
			{Of: truth, Does: Eq, Args: []int{0, 1}},
		},
		Blocks: []Block{{Place: "f:1"}, {Place: "f:3", In: ways}}}
	return f, Failure{Place: "f:4", Block: 1, If: 2, Numbers: []int{0}}
}

func straight() Way { return Way{From: 0, When: Always} }

func zeroed(q Question) (Answer, error) {
	return Answer{Verdict: Possible, Values: map[int]string{0: "0"}, Ways: map[int]int{}}, nil
}

func TestExamine(t *testing.T) {
	inputOnly := func(q Question) (Answer, error) {
		if !q.Always {
			return zeroed(q)
		}
		if q.Given[0] == "0" {
			return Answer{Verdict: Impossible}, nil
		}
		return Answer{Verdict: Possible}, nil
	}
	always := func(q Question) (Answer, error) {
		if q.Always {
			return Answer{Verdict: Impossible}, nil
		}
		return zeroed(q)
	}
	notAlways := func(q Question) (Answer, error) {
		if q.Always {
			return Answer{Verdict: Possible}, nil
		}
		return zeroed(q)
	}
	for name, c := range map[string]struct {
		way    Way
		engine told
		want   verification.Status
		lacks  []string
	}{
		"it fails with a parameter": {straight(), inputOnly, verification.Gap,
			[]string{"what the callers pass: no test on the way keeps this value out"}},
		"it fails whatever the parameter is": {straight(), always, verification.Broken, nil},
		"it is reached by a failure alone": {Way{From: 0, When: Always, MayRaise: true}, notAlways, verification.Gap,
			[]string{"what the callers pass: no test on the way keeps this value out", "whether something fails in this block"}},
		"the engine's own values do not make it fail always": {straight(), notAlways, verification.Gap,
			[]string{"what it fails with: the engine's answer does not tell all of it"}},
		"nobody knows what leads to it": {Way{From: Nowhere, When: Always}, notAlways, verification.Gap,
			[]string{"what the callers pass: no test on the way keeps this value out", "what leads to this block"}},
		"the engine has no time for the first question": {straight(), func(Question) (Answer, error) {
			return Answer{Verdict: Undecided, Why: "no time"}, nil
		}, verification.Gap, []string{"no time"}},
		"the engine has no time for the second question": {straight(), func(q Question) (Answer, error) {
			if q.Always {
				return Answer{Verdict: Undecided, Why: "no time"}, nil
			}
			return zeroed(q)
		}, verification.Gap, []string{"what it fails with: no time"}},
		"it cannot fail": {straight(), func(q Question) (Answer, error) {
			if q.Place.If == 2 {
				return Answer{Verdict: Impossible}, nil
			}
			return Answer{Verdict: Possible}, nil
		}, verification.Safe, nil},
	} {
		f, p := byParameter(c.way)
		found, err := Examine(t.Context(), c.engine, f, p)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		r := verification.Decide(verification.Verdict{Status: verification.ToVerify}, found)
		var lacks []string
		for _, m := range r.Missing {
			lacks = append(lacks, m.What)
		}
		if r.Status != c.want || !slices.Equal(lacks, c.lacks) {
			t.Errorf("%s: %s for want of %q, want %s for want of %q", name, r.Status, lacks, c.want, c.lacks)
		}
	}
}

// What the engine cannot be asked, and what it answers against itself, is no result.
func TestExamine_noResult(t *testing.T) {
	f, p := byParameter(straight())
	down := errors.New("the engine is down")
	if _, err := Examine(t.Context(), told(func(Question) (Answer, error) { return Answer{}, down }), f, p); !errors.Is(err, down) {
		t.Errorf("the engine's error is lost: %v", err)
	}
	contradicts := told(func(q Question) (Answer, error) {
		if q.Always || len(q.Given) > 0 {
			return Answer{Verdict: Impossible}, nil
		}
		return zeroed(q)
	})
	contradicts0 := told(func(q Question) (Answer, error) {
		if q.Always && len(q.Given) == 0 {
			return Answer{Verdict: Possible}, nil
		}
		return contradicts(q)
	})
	if found, err := Examine(t.Context(), contradicts0, f, p); err == nil {
		t.Errorf("the values of the answer contradict each other, and it is %+v", found)
	}
	if _, err := Examine(t.Context(), told(func(Question) (Answer, error) { return Answer{}, nil }), f, p); err == nil {
		t.Error("an answer without a verdict is a result")
	}
}

// Of a flow that is not whole nothing is asked: it is never Safe.
func TestExamine_aFlowThatIsNotWhole(t *testing.T) {
	f, p := byParameter(straight())
	f.Complete, f.Gaps = false, []Gap{{Reason: "a block is missing", Place: "f:2"}}
	found, err := Examine(t.Context(), told(func(q Question) (Answer, error) {
		return Answer{}, errors.New("it is asked")
	}), f, p)
	want := []verification.Missing{{Kind: verification.LacksFlow, What: "a flow of the function that is whole"},
		{Kind: verification.LacksFlow, What: "a block is missing", Places: []string{"f:2"}}}
	if err != nil || len(found) != 1 || !reflect.DeepEqual(found[0].Lacks, want) {
		t.Errorf("got %+v, %v, want %+v missing", found, err, want)
	}
}

// A division that control came past did not fail. Of a value of any kind that is known only where the place divides it too.
func TestQuestion_Passed(t *testing.T) {
	kinds := []Kind{Whole, Whole, Other, Other, Number}
	f := &Function{Blocks: []Block{{}, {}}}
	for _, kind := range kinds {
		f.Values = append(f.Values, Value{Of: Domain{Kind: kind}})
	}
	fails := func(id string, block, truth int, numbers ...int) Failure {
		return Failure{ID: id, Block: block, If: truth, Numbers: numbers}
	}
	text := fails("text", 0, 15, 0, 1)
	text.ByNoNumber = true
	f.Places = []Failure{fails("whole", 0, 10, 0, 1), fails("any", 0, 11, 0, 2), fails("two", 0, 12, 3, 2), fails("fraction", 0, 13, 4, 1),
		fails("unknown", 0, 14), text, fails("first", 1, 16, 0, 1), fails("last", 1, 17, 0, 1)}
	for name, c := range map[string]struct {
		place Failure
		block int
		want  []int
	}{
		"by a whole number":              {fails("last", 1, 17, 0, 1), 0, []int{10}},
		"by the same value of any kind":  {fails("last", 1, 17, 0, 2), 0, []int{10, 11}},
		"and of the same":                {fails("last", 1, 17, 3, 2), 0, []int{10, 11, 12}},
		"of a fraction, of the same":     {fails("last", 1, 17, 4, 1), 0, []int{10, 13}},
		"before the place in its block":  {f.Places[7], 1, []int{16}},
		"the place itself and after it":  {f.Places[6], 1, nil},
		"the place is not listed in its": {fails("other", 1, 17, 0, 1), 1, nil},
	} {
		if got := (Question{Of: f, Place: c.place}).Passed(c.block); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestFewest(t *testing.T) {
	asked := 0
	enough := func(of ...int) func([]int) (bool, error) {
		return func(given []int) (bool, error) {
			asked++
			return !slices.ContainsFunc(of, func(v int) bool { return !slices.Contains(given, v) }), nil
		}
	}
	var all []int
	for v := range 64 {
		all = append(all, v)
	}
	for _, of := range [][]int{nil, {0}, {63}, {2, 7, 40}} {
		got, err := fewest(nil, all, enough(of...))
		if err != nil || !slices.Equal(got, of) {
			t.Errorf("got %v, %v, want %v", got, err, of)
		}
	}
	if asked > len(all) {
		t.Errorf("%d questions for four lists of %d values that few of matter", asked, len(all))
	}
}

// What a failure needs is the same whether the engine says what its answer rests on or not, and takes few questions where
// it does: here the parameter, and one of two unknown values, of which the first is left out for the other.
func TestExamine_reasons(t *testing.T) {
	f, p := byParameter(straight())
	const more = 20
	for range more {
		f.Values = append(f.Values, Value{Does: Unknown, Of: truth, Cause: Untold})
	}
	last := len(f.Values) - 1
	reasons := [][]int{{0, last - 1}, {0, last}}
	asked := map[bool]int{}
	var needs [][]verification.Missing
	for _, says := range []bool{false, true} {
		e := told(func(q Question) (Answer, error) {
			asked[says]++
			if !q.Always {
				a := Answer{Verdict: Possible, Values: map[int]string{0: "0"}}
				for v := last - more + 1; v <= last; v++ {
					a.Values[v] = "true"
				}
				return a, nil
			}
			for _, of := range reasons {
				if !slices.ContainsFunc(of, func(v int) bool { return q.Given[v] == "" }) {
					if says {
						return Answer{Verdict: Impossible, RestsOn: of}, nil
					}
					return Answer{Verdict: Impossible}, nil
				}
			}
			return Answer{Verdict: Possible}, nil
		})
		f.Values[last].Places, f.Values[last-1].Places = []string{"f:9"}, []string{"f:8"}
		found, err := Examine(t.Context(), e, f, p)
		if err != nil || len(found) != 1 {
			t.Fatalf("got %+v, %v", found, err)
		}
		needs = append(needs, found[0].Needs)
	}
	if n := needs[0]; len(n) != len(reasons[0]) || !slices.Equal(n[0].Places, []string{"f:1"}) || !slices.Equal(n[1].Places, []string{"f:9"}) {
		t.Errorf("it needs %+v", n)
	}
	if !reflect.DeepEqual(needs[0], needs[1]) {
		t.Errorf("with the engine's reasons it needs %+v, without them %+v", needs[1], needs[0])
	}
	if most := 7; asked[true] > most || asked[false] <= more {
		t.Errorf("%d questions with the reasons and %d without", asked[true], asked[false])
	}
}

// All values of the answer together may be more than the engine can hold at once: those that are kept are asked then.
func TestExamine_keptAlone(t *testing.T) {
	f, p := byParameter(straight())
	f.Values = append(f.Values, Value{Does: Unknown, Of: truth})
	e := told(func(q Question) (Answer, error) {
		switch {
		case q.Always && q.Given[0] == "0", !q.Always && len(q.Given) > 1:
			return Answer{Verdict: Impossible}, nil
		case q.Always:
			return Answer{Verdict: Possible}, nil
		}
		return Answer{Verdict: Possible, Values: map[int]string{0: "0", 3: "true"}}, nil
	})
	found, err := Examine(t.Context(), e, f, p)
	if err != nil || len(found) != 1 || len(found[0].Needs) != 1 || !found[0].Asks {
		t.Errorf("got %+v, %v", found, err)
	}
}

// What the question adds to say that something is taken not to be so is no value of the model: an answer that names one is examined as far as
// it is of the model.
func TestExamine_whatIsTakenNotToBeSo(t *testing.T) {
	f, p := byParameter(straight())
	f.Values = append(f.Values, Value{Does: Unknown, Of: truth, ID: "u", Places: []string{"f:9"}})
	own, added := len(f.Values), false
	e := told(func(q Question) (Answer, error) {
		if q.Always {
			return Answer{Verdict: Impossible}, nil
		}
		a := Answer{Verdict: Possible, Values: map[int]string{0: "0"}}
		for v := own; v < len(q.Of.Values); v++ {
			a.Values[v] = "true"
		}
		added = added || len(a.Values) > 1
		return a, nil
	})
	x := examiner{engine: e, Question: Question{Of: f, Place: p}, shut: &shut{}, without: []verification.Taken{{Of: "u", Why: f.Values[own-1].why(), Is: "false"}}}
	found, err := x.examine(t.Context())
	if err != nil || len(found) != 1 {
		t.Fatalf("got %+v, %v", found, err)
	}
	if !added {
		t.Error("the question adds no value for what is taken not to be so")
	}
}

// Only a condition that the run left out is beside what is checked: a value that nobody looked at because no check asks what it holds is
// not one, so a way that needs it is not said to be one control can take.
func TestMissing_beside(t *testing.T) {
	of := model.Subject{}
	left := open(of, model.NotNeeded)
	left.Why = whichWay
	other := open(of, model.NotNeeded)
	other.Why = "who else changes it: that was not looked at, for no check asks what it holds"
	f := &Function{Values: []Value{{Does: Unknown, Of: truth, Open: left}, {Does: Unknown, Of: truth, Open: other}}}
	if is := f.missing(0, "true"); !is.Beside {
		t.Errorf("the condition that was left out: %+v", is)
	}
	if is := f.missing(1, "true"); is.Beside {
		t.Errorf("a value nobody asked about: %+v", is)
	}
}

// TestFunction_manyWays: each value is looked at once. Where the ways part and meet again each of them brings the value before, or what is
// made of it, so with n of these it is come to by 2^n ways: a test that went them all would not end.
func TestFunction_manyWays(t *testing.T) {
	for name, does := range map[string]Operation{"numbers": Meet, "places": Add} {
		f := &Function{Values: []Value{{Does: Unknown, Of: Domain{Kind: Other}, Places: []string{"f:1"}}}}
		for range 64 {
			last := len(f.Values) - 1
			f.Values = append(f.Values, Value{Does: does, Of: Domain{Kind: Other}, Args: []int{last, last}})
		}
		out := map[int]bool{}
		f.numbers(len(f.Values)-1, map[int]bool{}, out)
		if does == Meet && !reflect.DeepEqual(out, map[int]bool{0: true}) {
			t.Errorf("%s: it is of the values %v, want the first alone", name, out)
		}
		if places := f.placesOf(len(f.Values) - 1); !slices.Equal(places, []string{"f:1"}) {
			t.Errorf("%s: %q", name, places)
		}
	}
}
