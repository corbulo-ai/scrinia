package component

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// theComponent is the one component of the locks of the graph.
func theComponent(t *testing.T, g *graph) *Component {
	t.Helper()
	o := readOrder(t, g)
	if len(o.Components) != 1 {
		t.Fatalf("got %d components, want one", len(o.Components))
	}
	return o.Components[0]
}

// drawn are the functions of the component and what they do, each step by its number and those that follow, ! before those that do
// only by a failure. A call on an object that has no name computes that name anew.
func drawn(c *Component) string {
	var b strings.Builder
	names := func(of []int) string {
		var out []string
		for _, f := range of {
			out = append(out, c.Functions[f].Function)
		}
		return strings.Join(out, " ")
	}
	fmt.Fprintf(&b, "entered %s; starters %s; around %v\n", names(c.Entered), names(c.Starters), c.Around)
	for _, f := range c.Functions {
		fmt.Fprintf(&b, "%s:", f.Function)
		for i, s := range f.Steps {
			if i > 0 {
				b.WriteString(";")
			}
			fmt.Fprintf(&b, " %d %s", i, s.Do)
			switch s.Do {
			case Take, Give:
				fmt.Fprintf(&b, " %d", s.Lock)
				if s.Do == Give && !s.Sure {
					b.WriteString("?")
				}
			case Call, Start:
				for _, r := range s.Runs {
					if r.Function < 0 {
						b.WriteString(" other")
					} else {
						b.WriteString(" " + c.Functions[r.Function].Function)
					}
				}
			}
			for _, n := range s.To {
				fmt.Fprintf(&b, " >%d", n)
			}
			for _, n := range s.Fails {
				fmt.Fprintf(&b, " !%d", n)
			}
			for _, n := range s.Else {
				fmt.Fprintf(&b, " else%d", n)
			}
			for _, n := range s.Raise {
				fmt.Fprintf(&b, " raise%d", n)
			}
			if s.Raises {
				b.WriteString(" raises")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func draws(t *testing.T, g *graph, want string) {
	t.Helper()
	if got := drawn(theComponent(t, g)); got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func next(from, to string) edge {
	return edge{From: named{from}, To: &named{to}, Kind: "CNext", Exact: true}
}

// thereAndBack are two functions that take L and M in both orders.
func thereAndBack() []function {
	return []function{
		straight("there", locking("1", "L"), locking("2", "M"), unlocking("3", "M"), unlocking("4", "L")),
		straight("back", locking("5", "M"), locking("6", "L"), unlocking("7", "L"), unlocking("8", "M")),
	}
}

const drawnBoth = "back: 0 pass >1; 1 take 2 >2; 2 take 1 >3; 3 give 1 >4; 4 give 2 >5; 5 end\n" +
	"there: 0 pass >1; 1 take 1 >2; 2 take 2 >3; 3 give 2 >4; 4 give 1 >5; 5 end\n"

func TestTable_holdsOnlyWhatACircleIsMadeOf(t *testing.T) {
	// read takes one lock and gives it back: it is in no circle.
	g := graphOf([]syncObject{lockOf("L", "there", "back", "read"), lockOf("M", "there", "back")},
		append(thereAndBack(), straight("read", locking("9", "L"), unlocking("10", "L")), straight("main", calls("11", "there"), calls("12", "back"), calls("13", "read")))...)
	draws(t, g, "entered back there; starters ; around []\n"+drawnBoth)
}

func TestTable_goesUpToALockThatEveryCallerHolds(t *testing.T) {
	above := func(name, by, to string) function {
		return straight(name, locking(by+"1", "O"), calls(by+"2", to), unlocking(by+"3", "O"))
	}
	locks := []syncObject{lockOf("L", "there", "back"), lockOf("M", "there", "back"), lockOf("O", "f", "g")}
	g := graphOf(locks, append(thereAndBack(), above("f", "f", "there"), above("g", "g", "back"))...)
	draws(t, g, "entered f g; starters ; around [2]\n"+
		"back: 0 pass >1; 1 take 2 >2; 2 take 1 >3; 3 give 1 >4; 4 give 2 >5; 5 end\n"+
		"f: 0 pass >1; 1 take 3 >2; 2 compute >3; 3 call there >4 raise5; 4 give 3 >6; 5 end raises; 6 end\n"+
		"g: 0 pass >1; 1 take 3 >2; 2 compute >3; 3 call back >4 raise5; 4 give 3 >6; 5 end raises; 6 end\n"+
		"there: 0 pass >1; 1 take 1 >2; 2 take 2 >3; 3 give 2 >4; 4 give 1 >5; 5 end\n")
	// One call without the lock, or a caller that nobody knows, and it keeps nothing from closing.
	free := graphOf(locks, append(thereAndBack(), above("f", "f", "there"), above("g", "g", "back"), straight("h", calls("9", "there"), calls("10", "back")))...)
	draws(t, free, "entered back there; starters ; around []\n"+drawnBoth)
	g.unseen["there"], g.unseen["back"] = true, true
	draws(t, g, "entered back there; starters ; around []\n"+drawnBoth)
}

func TestTable_whoStarts(t *testing.T) {
	locks := []syncObject{lockOf("L", "there", "back"), lockOf("M", "there", "back")}
	run := straight("run", inMode(calls("9", "there"), modeSpawn), calls("10", "back"))
	draws(t, graphOf(locks, append(thereAndBack(), run)...), "entered back there; starters run; around []\n"+
		"back: 0 pass >1; 1 take 2 >2; 2 take 1 >3; 3 give 1 >4; 4 give 2 >5; 5 end\n"+
		"run: 0 compute >1; 1 start there >2; 2 compute >3; 3 call back >4 raise5; 4 end; 5 end raises\n"+
		"there: 0 pass >1; 1 take 1 >2; 2 take 2 >3; 3 give 2 >4; 4 give 1 >5; 5 end\n")
	// A thread is made with what it runs, and then started.
	made, started := calls("9"), calls("10")
	later := "Later"
	made.Callee, made.Callbacks = []callee{{Name: "library"}}, []handed{{When: &later, Function: thereAndBackCallee("there")}}
	made.Operands, started.Operands = []operand{{Slot: 1, Op: named{"thread"}}}, []operand{{Slot: 1, Op: named{"thread"}}}
	started.Callee, started.Events = []callee{{Name: "library"}}, []event{{Kind: spawns}}
	g := graphOf(locks, append(thereAndBack(), straight("run", made, started, calls("11", "back")))...)
	for i := range g.functions["run"][0].Flow.Blocks.Rows[0].Ops {
		if o := &g.functions["run"][0].Flow.Blocks.Rows[0].Ops[i]; o.ID == "thread" {
			identity := "thread"
			o.Op, o.ValueIdentity = "Use", &identity
		}
	}
	g.callers["there"] = append(g.callers["there"], callSite{ID: "9", Owner: owner{Name: "run"}})
	c := theComponent(t, g)
	if got := drawn(c); !strings.Contains(got, "start there") || !strings.HasPrefix(got, "entered back there; starters run;") {
		t.Errorf("got\n%s", got)
	}
}

func thereAndBackCallee(name string) callee {
	place := "a:" + name
	return callee{Name: name, Place: &place}
}

func TestTable_ofAHandler(t *testing.T) {
	g := graphOf([]syncObject{lockOf("L", "there", "back"), lockOf("M", "there", "back")}, thereAndBack()...)
	g.handler = map[string]bool{"back": true}
	c := theComponent(t, g)
	if got := drawn(c); !strings.HasSuffix(got, "back: 0 start back >1; 1 start back >2; 2 end\n") {
		t.Errorf("got\n%s", got)
	}
	if !slices.Equal(c.Starters, []int{2}) || !slices.Contains(c.Reached, 2) {
		t.Errorf("got the starters %v, reached %v", c.Starters, c.Reached)
	}
}

func TestTable_ofDeferredCalls(t *testing.T) {
	// The second lock is taken under a test, and given back by a deferred call only where it was.
	order := 0
	f := flowing("f", []call{locking("1", "L"), inMode(unlocking("2", "L"), modeDefer), locking("3", "L")},
		map[string][]string{"0": nil, "1": {"1", "2"}, "2": {"3"}},
		next("0", "1"), next("0", "2"), next("1", "2"), next("2", exitBlock),
		edge{From: named{"2"}, Kind: runsCleanup, Order: &order, Call: &named{"2"}})
	draws(t, graphOf([]syncObject{lockOf("L", "f")}, f), "entered f; starters ; around []\n"+
		"f: 0 pass >1 >2; 1 take 1 >3; 2 take 1 >4; 3 end; 4 take 1 >5; 5 give 1 >3\n")
}

func TestTable_ofATry(t *testing.T) {
	try := does("1", lockTry, "L")
	yes := func(from, to, kind string) edge {
		e := next(from, to)
		k := "Truth"
		e.Kind, e.Condition = kind, &condition{Kind: &k, Operands: []named{{"1"}}}
		return e
	}
	f := flowing("f", []call{try, locking("2", "M"), unlocking("3", "L"), locking("4", "M")}, map[string][]string{"0": {"1"}, "1": {"2", "3"}, "2": {"4"}},
		yes("0", "1", onTrue), yes("0", "2", onFalse), next("1", exitBlock), next("2", exitBlock))
	g := graphOf([]syncObject{lockOf("L", "f", "back"), lockOf("M", "f", "back")}, f, thereAndBack()[1])
	got := drawn(theComponentOf(t, g, "M"))
	// Each outcome has its own way.
	if want := "f: 0 pass >1; 1 take 1 >2 else3; 2 take 2 >4; 3 take 2 >5; 4 give 1 >5; 5 end\n"; !strings.Contains(got, want) {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

// theComponentOf is the component of the lock.
func theComponentOf(t *testing.T, g *graph, lock string) *Component {
	t.Helper()
	o := readOrder(t, g)
	for _, c := range o.Components {
		if slices.ContainsFunc(c.Locks, func(l int) bool { return o.Locks[l].Objects[0].Name == lock }) {
			return c
		}
	}
	t.Fatalf("no circle goes through %s: %s", lock, says(o))
	return nil
}

func TestTable_ofAFailure(t *testing.T) {
	// The call fails and what the block does next is not done; the lock stays taken.
	may := edge{From: named{"0"}, Kind: mayRaise}
	f := flowing("f", []call{locking("1", "L"), calls("2", "back"), unlocking("3", "L")}, map[string][]string{"0": {"1", "2", "3"}}, next("0", exitBlock), may)
	g := graphOf([]syncObject{lockOf("L", "f", "back"), lockOf("M", "back")}, f, thereAndBack()[1])
	got := drawn(theComponentOf(t, g, "L"))
	if want := "f: 0 pass >1 !2; 1 take 1 >3; 2 end raises; 3 compute >4; 4 call back >5 raise2; 5 give 1 >6 !2; 6 end\n"; !strings.Contains(got, want) {
		t.Errorf("got\n%swant\n%s", got, want)
	}
}

func TestQuestion_countsActors(t *testing.T) {
	ring := func(locks int) *graph {
		var objects []syncObject
		var fs []function
		name := func(i int) string { return string(rune('L' + i%locks)) }
		for i := range locks {
			f := fmt.Sprintf("f%d", i)
			objects = append(objects, lockOf(name(i), f, fmt.Sprintf("f%d", (i+locks-1)%locks)))
			id := func(n int) string { return fmt.Sprintf("%d.%d", i, n) }
			fs = append(fs, straight(f, locking(id(1), name(i)), locking(id(2), name(i+1)), unlocking(id(3), name(i+1)), unlocking(id(4), name(i))))
		}
		return graphOf(objects, fs...)
	}
	for _, locks := range []int{2, 3, 4} {
		q := theComponent(t, ring(locks)).Question(7)
		// Three premises, and whether the holder may take a lock again.
		if len(q.Cases) != 6 {
			t.Fatalf("got %d cases", len(q.Cases))
		}
		for _, c := range q.Cases {
			if c.Actors != locks || c.Objects != locks || len(c.Locks) != locks || c.States != 7 {
				t.Errorf("of %d locks: got %+v", locks, c)
			}
		}
		if err := q.Check(); err != nil {
			t.Error(err)
		}
	}
}

func TestOwners_nameALockOnlyWhereNoOtherObjectHasIt(t *testing.T) {
	of := func(lock int, names ...Name) []Step {
		var out []Step
		for _, n := range names {
			out = append(out, Step{Do: Take, Lock: lock, Of: n})
		}
		return out
	}
	c := &Component{Functions: []Procedure{{Steps: slices.Concat(
		of(1, Name{"self", "&mu"}, Name{"value", "to", "&mu"}), // a part, of any object
		of(2, Name{"self", "mu"}),                              // behind a pointer: another object may have the same
		of(3, Name{"self", "&left"}, Name{"self", "&right"}),   // one object has two of it
		of(4, Name{"self", "&mu"}, Name{"value"}),              // and here one is named by itself
		of(5, Name{"&mu"}),                                     // a part of which no object is named: nothing else to name it by
	)}}}
	c.owners()
	var got []string
	for _, s := range c.Functions[0].Steps {
		got = append(got, strings.Join(s.Of, "."))
	}
	if want := []string{"self", "value.to", "self.mu", "self.&left", "self.&right", "self.&mu", "value", "&mu"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
