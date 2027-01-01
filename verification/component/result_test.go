package component

import (
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/verification"
)

// crossed are two locks, A and B, taken in both orders: f takes A and then B, g takes B and then A.
func crossed(reads bool) (*Order, *asked) {
	step := func(do Do, lock, to int, place string) Step {
		s := Step{Do: do, Lock: lock, Of: Name{self}, Place: place, Sure: do == Give, Read: reads && do == Take}
		if s.Do = do; do == End {
			return Step{Do: End}
		}
		s.To = []int{to}
		return s
	}
	takes := func(name string, first, second int) Procedure {
		return Procedure{Function: name, Steps: []Step{step(Take, first, 1, name+":1"), step(Take, second, 2, name+":2"),
			step(Give, second, 3, name+":3"), step(Give, first, 4, name+":4"), step(End, 0, 0, "")}}
	}
	lock := func(name string, next int) *Lock {
		return &Lock{Objects: []Object{{ID: name, Name: name, Place: strings.ToLower(name) + ":1"}}, AllWrites: true, AllTaken: true, Next: []Pair{{Lock: next}}}
	}
	c := &Component{Locks: []int{0, 1}, Functions: []Procedure{takes("f", 1, 2), takes("g", 2, 1)}, Entered: []int{0, 1}, Reached: []int{0, 1},
		Reads: reads, Longest: 2}
	o := &Order{Locks: []*Lock{lock("A", 1), lock("B", 0)}, Components: []*Component{c}}
	return o, &asked{of: c, question: c.Question(100)}
}

// waiting is the circle of f and g, each with its first lock.
func waiting() Answer {
	return Answer{Circles: []Circle{{Locks: []int{1, 2},
		Moves: []Move{{Actor: 1, At: Position{0, 0}, Depth: 1}, {Actor: 2, At: Position{1, 0}, Depth: 1}},
		Waits: []Wait{{Actor: 1, At: Position{0, 1}, Depth: 1, For: []int{2}}, {Actor: 2, At: Position{1, 1}, Depth: 1, For: []int{1}}},
		Held:  []Held{{Actor: 1, Lock: 1, At: Position{0, 0}}, {Actor: 2, Lock: 2, At: Position{1, 0}}}}}}
}

// with answers each case as told.
func (a *asked) with(answer func(p premise, f form) Answer) *asked {
	a.answers = &Answers{}
	for _, c := range a.question.Cases {
		a.answers.Cases = append(a.answers.Cases, answer(c.premise(), form{c.Again, c.Yields}))
	}
	return a
}

func (o *Order) decided(of *asked) verification.Result {
	return verification.Decide(verification.Verdict{Status: verification.ToVerify, RestsOn: []string{"a condition of the map"}}, o.found(0, []string{"a condition of the map"}, of))
}

func lacking(r verification.Result) string {
	out := []string{string(r.Status)}
	for _, m := range r.Missing {
		out = append(out, m.What+" ("+strings.Join(m.Places, " ")+")")
	}
	return strings.Join(out, "\n")
}

func none(premise, form) Answer { return Answer{} }

func TestResult_ofACircle(t *testing.T) {
	from := func(least premise, when func(form) bool) func(premise, form) Answer {
		return func(p premise, f form) Answer {
			if p >= least && when(f) {
				return waiting()
			}
			return Answer{}
		}
	}
	always := func(form) bool { return true }
	for name, c := range map[string]struct {
		reads  bool
		answer func(premise, form) Answer
		want   string
	}{
		"what the graph says runs": {false, from(stated, always), "Broken"},
		"nothing says that the two run at the same time": {false, from(together, always),
			"Gap\nBroken if f and g, or others that take these locks in the same way, run at the same time on one object (f:2 g:2)"},
		"nor that the objects are the same": {false, from(anything, always),
			"Gap\nBroken on the way shown only if f and g, or others that take these locks in the same way, run at the same time on one object (f:2 g:2)\nBroken on the way shown only if the B taken at f:2 is the same object as the B held since g:1, and the A taken at g:2 is the same object as the A held since f:1 (f:1 f:2 g:1 g:2)"},
		"only if the holder may not take it again": {false, from(stated, func(f form) bool { return !f.again }),
			"Gap\nBroken if the holder of a lock (A, B) may not take it again; Safe if it may (f:1 f:2 g:1 g:2)"},
		"only if a reader waits behind a writer that waits": {true, from(stated, func(f form) bool { return f.yields }),
			"Gap\nBroken if a second read lock (A, B) waits behind a writer that waits; Safe if it does not (f:2 g:2)"},
		"only if both": {true, from(stated, func(f form) bool { return f.yields && !f.again }),
			"Gap\nBroken on the way shown only if the holder of a lock (A, B) may not take it again; Safe if it may (f:1 f:2 g:1 g:2)\n" +
				"Broken on the way shown only if a second read lock (A, B) waits behind a writer that waits; Safe if it does not (f:2 g:2)"},
		"unless both": {true, from(stated, func(f form) bool { return !f.yields || !f.again }),
			"Gap\nBroken on the way shown only if the holder of a lock (A, B) may not take it again (f:1 f:2 g:1 g:2)\n" +
				"Broken on the way shown only if a second read lock (A, B) does not wait behind a writer that waits (f:2 g:2)\n" +
				"Broken if the holder of a lock (A, B) may not take it again; Safe if it may (f:1 f:2 g:1 g:2)\n" +
				"Broken if a second read lock (A, B) does not wait behind a writer that waits; Safe if it does (f:2 g:2)"},
		"not all was looked at": {false, func(premise, form) Answer { return Answer{Cut: "no answer in 1s"} },
			"Gap\nTLC did not look at everything (no answer in 1s): 2 functions, 10 steps, with the locks A, B ()"},
	} {
		o, a := crossed(c.reads)
		if got := lacking(o.decided(a.with(c.answer))); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

func TestResult_theWayToACircle(t *testing.T) {
	o, a := crossed(false)
	r := o.decided(a.with(func(premise, form) Answer { return waiting() }))
	want := []verification.Step{{Function: "f", Place: "f:1", Actor: 1, Does: "takes A"}, {Function: "f", Place: "f:2", Actor: 1, Does: "waits for B"},
		{Function: "g", Place: "g:1", Actor: 2, Does: "takes B"}, {Function: "g", Place: "g:2", Actor: 2, Does: "waits for A"}}
	if r.Status != verification.Broken || !slices.Equal(r.Through, want) {
		t.Errorf("got %+v", r)
	}
}

// A way that may not be taken, a lock on it that has no name, a call of unknown code and a function of which it is not known how
// control goes through it: none of them is Safe, and the first two are not Broken.
func TestResult_whatIsNotKnownIsNeverSafe(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Order, *asked)
		answer func(premise, form) Answer
		want   string
	}{
		"a way": {func(_ *Order, a *asked) {
			steps := &a.question.Functions[0].Steps
			(*steps)[0].Do, *steps = Take, append(*steps, Step{Do: Pass, Place: "f:0", To: []int{4}})
			(*steps)[0].To = []int{1, 5}
		}, func(premise, form) Answer { return waiting() }, "Gap\nBroken if the code goes the way shown at each of these places, where a test, a loop or the function that is called may decide otherwise (f:2)"},
		"a lock that has no name": {func(_ *Order, a *asked) {
			steps := a.question.Functions[0].Steps
			steps[0].Hidden = true
		}, func(premise, form) Answer { return waiting() }, "Gap\nBroken if what runs at these places takes no lock that keeps the others away (f:1)"},
		"a call under the lock": {func(o *Order, _ *asked) {
			o.Locks[0].Unknown = []Unknown{{Place: "f:9", Reason: "it is not known", Held: Acquisition{Function: "f", Place: "f:1"}}}
		}, none, "Gap\nBroken if what runs here while A is held takes it again, or a lock under which it is taken: it is not known (f:9)"},
		"calls behind a call under the lock": {func(o *Order, _ *asked) {
			to := func(place string, way *Way) Unknown {
				return Unknown{Place: place, Reason: "it is not known", Held: Acquisition{Function: "f", Place: "f:1"}, Way: way}
			}
			h := &Way{Hop: Hop{Place: "f:5", Function: "h"}}
			o.Locks[0].Unknown = []Unknown{to("f:9", nil), to("h:1", h), to("k:1", &Way{Hop: Hop{Place: "h:2", Function: "k"}, To: h}), to("k:1", h)}
		}, none, "Gap\nBroken if what runs here while A is held takes it again, or a lock under which it is taken: it is not known (f:9)\n" +
			"Broken if what runs here while A is held takes it again, or a lock under which it is taken: " +
			"it leads to 2 places where that is not known, the nearest in h at h:1: it is not known (f:5)"},
		"a call under the lock taken next": {func(o *Order, _ *asked) {
			o.Locks[1].Unknown = []Unknown{{Place: "g:9", Reason: "it is not known"}}
		}, none, "Gap\nBroken if what runs while one of the locks B is held, each taken while A is, takes A again, or a lock under which it is taken; the calls are given with these locks (b:1)"},
		"a function": {func(_ *Order, a *asked) {
			a.of.Unknown = []Unknown{{Place: "f:0", Reason: "how control goes through the function is not known"}}
		}, none, "Gap\nBroken if this function takes the locks A, B in a circle: how control goes through the function is not known (f:0)"},
		"two calls of one function": {func(_ *Order, a *asked) {
			steps := &a.question.Functions[0].Steps
			first, second, other := (*steps)[0], (*steps)[1], (*steps)[0]
			(*steps)[0] = Step{Do: Pass, Place: "f:0", To: []int{5, 6}}
			second.Place, second.To, other.Place, other.To = "f:6", []int{7}, "f:7", []int{2}
			*steps = append(*steps, first, second, other)
		}, func(p premise, _ form) Answer {
			if p == stated {
				return Answer{}
			}
			w := waiting()
			w.Circles[0].Moves = []Move{{Actor: 1, At: Position{0, 0}, Depth: 1}, {Actor: 1, At: Position{0, 5}, Depth: 1},
				{Actor: 2, At: Position{0, 0}, Depth: 1}, {Actor: 2, At: Position{0, 6}, Depth: 1}}
			w.Circles[0].Held[0].At, w.Circles[0].Held[1].At, w.Circles[0].Waits[1].At = Position{0, 5}, Position{0, 6}, Position{0, 7}
			return w
		}, "Gap\nBroken on the way shown only if 2 calls of f, or others that take these locks in the same way, run at the same time on one object (f:2 f:7)\n" +
			"Broken on the way shown only if the code goes the way shown at each of these places, where a test, a loop or the function that is called may decide otherwise (f:1 f:2 f:6 f:7)"},
		"nobody who begins": {func(_ *Order, a *asked) { a.question.Cases = nil }, none, "Gap\nwho begins the functions that take A ()"},
	} {
		o, a := crossed(false)
		c.change(o, a)
		if got := lacking(o.decided(a.with(c.answer))); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
	o, a := crossed(false)
	if got, want := lacking(o.decided(a)), "Gap\ntoo large to be looked at whole: 2 functions, 10 steps, with the locks A, B ()"; got != want {
		t.Errorf("not asked: got\n%s\nwant\n%s", got, want)
	}
}

// Safe says what it rests on: for how many it was looked at, or that no circle was there to look at, and in both that nothing
// but locks was.
func TestResult_safe(t *testing.T) {
	o, a := crossed(false)
	r := o.decided(a.with(none))
	texts := func(r verification.Result) (out []string) {
		for _, x := range r.RestsOn {
			out = append(out, x.Text)
		}
		return out
	}
	want := []string{"a condition of the map", "it was looked at with 2 that run at the same time and 2 objects, and not with more", onlyLocks}
	if r.Status != verification.Safe || !slices.Equal(texts(r), want) {
		t.Errorf("got %+v", r)
	}
	o.Locks[1].Next, o.Locks[1].AllTaken, o.Locks[0].AllWrites = nil, false, false
	o.Locks[1].Early = []Write{{Place: "n:1", Because: "it is new"}}
	r = o.decided(nil)
	want = []string{"a condition of the map", onlyLocks, "only the code that the graph knows gives the fields that lead to A a value", "B is taken only where the graph knows",
		"what leads to B is written here before others can read it: it is new"}
	if r.Status != verification.Safe || r.Reason == "" || !slices.Equal(texts(r), want) {
		t.Errorf("in order: got %+v", r)
	}
}
