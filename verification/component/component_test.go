package component

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// graph answers the document from memory.
type graph struct {
	locks     []syncObject
	functions map[string][]function
	callers   map[string][]callSite
	unseen    map[string]bool // the functions whose callers are not all known
	handler   map[string]bool // those of which several run at once
	fields    []declared
	page      int
	before    func(ctx context.Context, operation string) error
	answer    func(operation string) string // instead of the graph's, where it is not ""
	mu        sync.Mutex
	asked     map[string]int
}

func (g *graph) asker() (Ask, error) { return g.ask, nil }

func whole[T any](rows []T) list[T] { return list[T]{Total: len(rows), Complete: true, Rows: rows} }

func (g *graph) ask(ctx context.Context, _, operation string, variables []byte) ([]byte, error) {
	g.mu.Lock()
	if g.asked == nil {
		g.asked = map[string]int{}
	}
	g.asked[operation]++
	g.mu.Unlock()
	if g.before != nil {
		if err := g.before(ctx, operation); err != nil {
			return nil, err
		}
	}
	if g.answer != nil {
		if a := g.answer(operation); a != "" {
			return []byte(a), nil
		}
	}
	var given struct{ After, Name string }
	if err := json.Unmarshal(variables, &given); err != nil {
		return nil, err
	}
	var data any
	switch operation {
	case "locks":
		after := 0
		if _, err := fmt.Sscan(given.After, &after); err != nil {
			return nil, err
		}
		page := g.page
		if page == 0 {
			page = len(g.locks)
		}
		data = map[string]any{"syncObjects": list[syncObject]{Total: len(g.locks), Rows: g.locks[after:min(after+page, len(g.locks))]}}
	case "flows", "calls":
		var out []function
		for _, f := range g.functions[given.Name] {
			if operation == "calls" {
				f.Flow = nil
			}
			out = append(out, f)
		}
		data = found(out)
	case "callers":
		var out []callersOf
		reached, several := true, g.handler[given.Name]
		for _, f := range g.functions[given.Name] {
			l := whole(g.callers[given.Name])
			l.Complete = !g.unseen[given.Name]
			c := callersOf{Name: given.Name, Place: f.Place, Reached: &reached, Callers: l}
			if several {
				c.Entries = whole([]entry{{Concurrent: &several, Exact: true}})
			}
			out = append(out, c)
		}
		data = found(out)
	case "writers":
		data = map[string]any{"fields": whole(g.fields)}
	case "truths":
		data = map[string]any{"conditions": whole([]tested{})}
	default:
		return nil, errors.New("no operation " + operation)
	}
	return json.Marshal(map[string]any{"data": data})
}

func found[F any](all []F) map[string]any {
	one := map[string]any{"function": nil, "candidates": all}
	if len(all) == 1 {
		one = map[string]any{"function": all[0], "candidates": []F{}}
	}
	return map[string]any{"function": one}
}

func limits(t *testing.T, width int) *capacity.Limits {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	if err != nil {
		t.Fatal(err)
	}
	return lim
}

func readOrder(t *testing.T, g *graph) *Order {
	t.Helper()
	o, err := Read(t.Context(), limits(t, 1), g.asker)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// lockOf is a variable that holds a lock, taken or given back in the functions named.
func lockOf(name string, takers ...string) syncObject {
	var rows []ownedPlace
	for _, f := range takers {
		rows = append(rows, ownedPlace{Owner: owner{Name: f}})
	}
	return syncObject{ID: name, Name: name, Kind: "PackageVariable", Taken: whole(rows), GivenBack: whole([]ownedPlace{})}
}

func calls(id string, names ...string) call {
	c := call{ID: id, Place: "a:" + id, CalleeComplete: true, Callee: []callee{}}
	for _, n := range names {
		place := "a:" + n
		c.Callee = append(c.Callee, callee{Name: n, Place: &place})
	}
	return c
}

// does is a lock's call of the event, on a variable.
func does(id, kind, lock string) call {
	c := calls(id)
	c.Callee = []callee{{Name: "library"}}
	c.Events = []event{{Kind: kind, Exact: true, Object: &named{ID: lock}}}
	c.Operands = []operand{{Slot: 3, Op: named{ID: "at " + id}}}
	return c
}

func locking(id, lock string) call   { return does(id, lockAcquire, lock) }
func unlocking(id, lock string) call { return does(id, lockRelease, lock) }

func inMode(c call, mode string) call {
	c.Mode = &mode
	return c
}

// straight is a function that makes the calls one after the other.
func straight(name string, cs ...call) function {
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	return flowing(name, cs, map[string][]string{"0": ids}, edge{From: named{"0"}, To: &named{exitBlock}, Kind: "CReturn", Exact: true})
}

func flowing(name string, cs []call, blocks map[string][]string, edges ...edge) function {
	place := "a:" + name
	f := function{Name: name, Place: &place, Ops: whole(cs), Flow: &flow{Complete: true, Entry: &named{"0"}, Edges: whole(edges)}}
	byID := map[string]call{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	var bs []block
	for _, id := range []string{"0", "1", "2", "3"} {
		b := block{ID: id}
		for _, op := range blocks[id] {
			for _, on := range byID[op].Operands {
				b.Ops = append(b.Ops, operation{ID: on.Op.ID, Op: addressOf})
			}
			b.Ops = append(b.Ops, operation{ID: op, Op: "Call"})
		}
		if _, ok := blocks[id]; ok {
			bs = append(bs, b)
		}
	}
	f.Flow.Blocks = whole(bs)
	return f
}

func graphOf(locks []syncObject, fs ...function) *graph {
	g := &graph{locks: locks, functions: map[string][]function{}, callers: map[string][]callSite{}, unseen: map[string]bool{}}
	for _, f := range fs {
		g.functions[f.Name] = append(g.functions[f.Name], f)
		for _, c := range f.Ops.Rows {
			for _, to := range c.Callee {
				g.callers[to.Name] = append(g.callers[to.Name], callSite{ID: c.ID, Owner: owner{Name: f.Name}})
			}
		}
	}
	return g
}

// says is the standing of each lock, with the unknown calls under it.
func says(o *Order) string {
	var out []string
	for i, l := range o.Locks {
		s, by := o.Of(i)
		line := fmt.Sprintf("%s %s", l.Objects[0].Name, s)
		for _, b := range by {
			line += " " + o.Locks[b].Objects[0].Name
		}
		for _, u := range l.Unknown {
			line += " [" + u.Place + "]"
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func check(t *testing.T, g *graph, want ...string) *Order {
	t.Helper()
	o := readOrder(t, g)
	if got := says(o); got != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
	return o
}

func TestOrder_ofLocksTakenThroughCalls(t *testing.T) {
	o := check(t, graphOf([]syncObject{lockOf("L", "f"), lockOf("M", "h")},
		straight("f", locking("1", "L"), calls("2", "g"), unlocking("3", "L")),
		straight("g", calls("4", "h")),
		straight("h", locking("5", "M"), unlocking("6", "M")),
	), "L InOrder", "M InOrder")
	if n := o.Locks[0].Next; len(n) != 1 || n[0].Lock != 1 || n[0].Taken.Place != "a:5" ||
		!slices.Equal(n[0].Way.Hops(), []Hop{{Place: "a:2", Function: "g"}, {Place: "a:4", Function: "h"}}) {
		t.Errorf("got %+v, %v", n, n[0].Way.Hops())
	}
}

func TestOrder_ofALockGivenBackBeforeTheCall(t *testing.T) {
	check(t, graphOf([]syncObject{lockOf("L", "f", "g"), lockOf("M", "g")},
		straight("f", locking("1", "L"), unlocking("2", "L"), calls("3", "g")),
		straight("g", locking("4", "M"), locking("5", "L"), unlocking("6", "L"), unlocking("7", "M")),
	), "L InOrder", "M InOrder")
}

func TestOrder_ofALockTheCalleeGivesBack(t *testing.T) {
	// drop gives back what its caller holds before it takes the other lock.
	locks := []syncObject{lockOf("L", "f", "drop", "g"), lockOf("M", "drop", "g")}
	g := func(drop function) *graph {
		return graphOf(locks, straight("f", locking("1", "L"), calls("2", "drop")), drop,
			straight("g", locking("5", "M"), locking("6", "L"), unlocking("7", "L"), unlocking("8", "M")))
	}
	check(t, g(straight("drop", unlocking("3", "L"), locking("4", "M"), unlocking("9", "M"))), "L InOrder", "M InOrder")
	check(t, g(straight("drop", locking("4", "M"), unlocking("3", "L"), unlocking("9", "M"))), "L InCircle L M", "M InCircle L M")
}

func TestOrder_ofALockThatStaysTaken(t *testing.T) {
	jump := func(from, to string) edge { return edge{From: named{from}, To: &named{to}, Kind: "CNext", Exact: true} }
	// On one of two ways the lock is not given back.
	some := flowing("some", []call{locking("1", "L"), unlocking("2", "L")}, map[string][]string{"0": {"1"}, "1": {"2"}, "2": nil},
		jump("0", "1"), jump("0", "2"), jump("1", exitBlock), jump("2", exitBlock))
	other := calls("4")
	other.CalleeComplete = false
	g := graphOf([]syncObject{lockOf("L", "some")}, some, straight("f", calls("3", "some"), other))
	check(t, g, "L Open L [a:4]")
	g.unseen["some"] = true
	check(t, g, "L Open L [a:4] [a:some]")
}

func TestOrder_ofWhatIsNotKnown(t *testing.T) {
	outside := calls("2")
	outside.Callee, outside.Library = []callee{{Name: "far"}}, &library{Gaps: []string{"OutsideCode"}}
	broken := straight("f", locking("1", "L"), unlocking("3", "L"))
	broken.Flow.Complete = false
	unplaced := straight("f", locking("1", "L"), unlocking("3", "L"))
	unplaced.Ops.Rows = append(unplaced.Ops.Rows, calls("2", "g"))
	unplaced.Ops.Total++
	without := straight("f", locking("1", "L"), unlocking("3", "L"))
	without.Flow = nil
	for name, f := range map[string]function{
		"[a:2]": straight("f", locking("1", "L"), outside, unlocking("3", "L")),
		// The graph has no function g.
		"[a:2] ": straight("f", locking("1", "L"), calls("2", "g"), unlocking("3", "L")),
		"[a:f]":  broken, "[a:f] ": unplaced, "[a:f]  ": without,
	} {
		check(t, graphOf([]syncObject{lockOf("L", "f")}, f), "L Open L "+strings.TrimSpace(name))
	}
	// Beside the lock, and after it: neither runs under it.
	spawned := inMode(calls("4", "g"), modeSpawn)
	check(t, graphOf([]syncObject{lockOf("L", "f")}, straight("f", locking("1", "L"), spawned, unlocking("3", "L"), outside)), "L InOrder")
}

func TestOrder_ofEveryFormOfAFunction(t *testing.T) {
	// A build has one of the two forms of g.
	g := graphOf([]syncObject{lockOf("L", "f"), lockOf("M", "g")},
		straight("f", locking("1", "L"), calls("2", "g"), unlocking("3", "L")),
		straight("g"), straight("g", locking("4", "M"), locking("5", "L")))
	second := "b:g"
	g.functions["g"][1].Place = &second
	g.functions["f"][0].Ops.Rows[1].Callee[0].Place = nil
	g.functions["f"][0].Ops.Rows[1].Callee[0].Place = &[]string{"c:g"}[0]
	check(t, g, "L InCircle L M", "M InCircle L M")
}

func TestOrder_ofDeferredCallsInALoop(t *testing.T) {
	jump := func(from, to string) edge { return edge{From: named{from}, To: &named{to}, Kind: "CNext", Exact: true} }
	order := 0
	f := flowing("f", []call{locking("1", "L"), inMode(unlocking("2", "L"), modeDefer)}, map[string][]string{"0": nil, "1": {"1", "2"}, "2": nil},
		jump("0", "1"), jump("1", "0"), jump("0", "2"), jump("2", exitBlock),
		edge{From: named{"2"}, Kind: runsCleanup, Order: &order, Call: &named{"2"}})
	o := check(t, graphOf([]syncObject{lockOf("L", "f")}, f), "L InCircle L")
	if !o.Locks[0].Next[0].Same {
		t.Error("the lock taken again is the one that is held")
	}
}

func TestOrder_ofALockAcquisitionThatMayBeOfTwo(t *testing.T) {
	both := locking("1", "L")
	both.Events = append(both.Events, event{Kind: lockAcquire, Object: &named{ID: "M"}})
	o := check(t, graphOf([]syncObject{lockOf("L", "f"), lockOf("M", "f"), lockOf("N")}, straight("f", both, unlocking("2", "L"))), "L InOrder", "N InOrder")
	if len(o.Locks[0].Objects) != 2 {
		t.Errorf("got %+v, want one lock of two objects", o.Locks[0])
	}
}

func TestOrder_ofAnAcquisitionThatMayBeOfALockTheGraphDoesNotName(t *testing.T) {
	with := func(kind string) function {
		either := locking("2", "M")
		either.Events = append(either.Events, event{Kind: kind})
		return straight("f", locking("1", "L"), either, unlocking("3", "M"), unlocking("4", "L"))
	}
	locks := []syncObject{lockOf("L", "f"), lockOf("M", "f")}
	check(t, graphOf(locks, with(lockAcquire)), "L Open L [a:2]", "M InOrder")
	check(t, graphOf(locks, with(lockTry)), "L InOrder", "M InOrder")
}

func TestOrder_ofAnAcquisitionThatMayWaitOrTry(t *testing.T) {
	either := locking("2", "M")
	either.Events = append(either.Events, event{Kind: readTry, Object: &named{ID: "M"}})
	o := readOrder(t, graphOf([]syncObject{lockOf("L", "f"), lockOf("M", "f")}, straight("f", locking("1", "L"), either, unlocking("3", "M"), unlocking("4", "L"))))
	if n := o.Locks[0].Next; len(n) != 1 || n[0].Taken.Tries || n[0].Taken.Read {
		t.Errorf("got %+v, want one lock taken after, that may wait and may not be shared", n)
	}
}

func TestOrder_ofFunctionsThatCallEachOther(t *testing.T) {
	// even and odd call each other; one takes the lock and the other gives it back.
	check(t, graphOf([]syncObject{lockOf("L", "even", "odd"), lockOf("M", "f")},
		straight("even", locking("1", "L"), calls("2", "odd")), straight("odd", unlocking("3", "L"), calls("4", "even")),
		straight("f", locking("5", "M"), calls("6", "even"), unlocking("7", "M"))), "L InOrder", "M InOrder")
}

func TestStanding(t *testing.T) {
	next := func(locks ...int) []Pair {
		var out []Pair
		for _, l := range locks {
			out = append(out, Pair{Lock: l})
		}
		return out
	}
	o := &Order{Locks: []*Lock{{Next: next(1)}, {Next: next(2)}, {Next: next(1, 3)}, {Unknown: []Unknown{{}}}, {Next: next(4)}, {}}}
	for lock, want := range []struct {
		standing Standing
		by       []int
	}{{Open, []int{3}}, {InCircle, []int{1, 2}}, {InCircle, []int{1, 2}}, {Open, []int{3}}, {InCircle, []int{4}}, {InOrder, nil}} {
		if s, by := o.Of(lock); s != want.standing || !slices.Equal(by, want.by) {
			t.Errorf("lock %d: got %s %v, want %s %v", lock, s, by, want.standing, want.by)
		}
	}
}

func TestInstances(t *testing.T) {
	for _, c := range []struct{ instance, receiver, want string }{
		{one, "value 1", one}, {self + ">mu", self, self + ">mu"}, {self + ">mu", self + ">a", self + ">a>mu"},
		{self + ">next>mu", self + ">next", unclear}, {"value 1>mu", self, unclear}, {self + ">mu", unclear, unclear},
	} {
		if got := onReceiver(c.instance, c.receiver); got != c.want {
			t.Errorf("%s on %s: got %s, want %s", c.instance, c.receiver, got, c.want)
		}
	}
	if sameInstance(unclear, unclear) {
		t.Error("two instances without a name are not known to be the same")
	}
}

func TestDeclarationKeepsItsValue(t *testing.T) {
	writes := func(op, kind, root string, own bool) writer {
		return writer{Op: op, Owner: writerOwner{Kind: kind}, Access: &writerAccess{Path: "mu", Root: writerRoot{Op: root, OwnInstance: &own}}}
	}
	behind := func(w writer) writer {
		w.Access.Path = "to.mu"
		return w
	}
	for _, c := range []struct {
		by    writer
		keeps bool
	}{
		{writes("FieldWrite", "Constructor", "Use", true), true},
		{writes("FieldWrite", "Constructor", "Use", false), false},
		{writes("FieldWrite", "Method", "Use", true), false},
		{writes("FieldWrite", "Function", "ConstructObject", false), true},
		{behind(writes("FieldWrite", "Constructor", "Use", true)), false},
		{behind(writes("FieldWrite", "Function", "ConstructObject", false)), false},
		{writer{Op: "FieldWrite"}, false},
		{writes("GlobalWrite", "PackageInit", "", false), true},
		{writes("GlobalWrite", "Function", "", false), false},
		{writer{Op: "Call"}, false},
		{writer{Op: "Call", Events: []event{{Kind: lockRelease}}}, true},
	} {
		if d := (&declared{Writers: whole([]writer{c.by})}); d.settled().keeps != c.keeps {
			t.Errorf("written by %+v: got %+v", c.by, d.settled())
		}
	}
	if d := (&declared{Writers: list[writer]{Total: 1}}); d.settled().keeps {
		t.Error("a writer that the answer left out may give it another value")
	}
	made := declared{Writers: whole([]writer{writes("FieldWrite", "Function", "ConstructObject", false)})}
	if d := made.settled(); len(d.writes)+len(d.in) > 0 {
		t.Errorf("a part of making the object: got %+v, want nothing it rests on", d)
	}
	set := writes("FieldWrite", "Constructor", "Use", true)
	set.Place, set.Owner.Name = "a:1", "make"
	if d := (&declared{Writers: whole([]writer{set})}).settled(); len(d.writes) != 1 || d.writes[0].Place != "a:1" || !slices.Equal(d.in, []string{"make"}) {
		t.Errorf("written by the constructor: got %+v, want the place and the constructor", d)
	}
	never := true
	if d := (&declared{ReadOnly: &never}); !reflect.DeepEqual(d.settled(), settled{keeps: true, known: true}) {
		t.Errorf("one that cannot be written after its start: got %+v", d.settled())
	}
}

func TestSettling_aFunctionThatWritesItAndTakesALockThroughIt(t *testing.T) {
	s, d := newSettling(), declaration{name: "mu"}
	if !s.is(d, "f") || len(s.asked) != 1 {
		t.Fatal("it keeps its value until the graph is asked")
	}
	s.of[d] = settled{keeps: true, in: []string{"make", "renew"}}
	if !s.is(d, "f") || s.changed {
		t.Error("another function writes it")
	}
	if s.is(d, "renew") || !s.changed {
		t.Error("the function writes it, and the names given before may be wrong")
	}
	if s.changed = false; s.is(d, "f") || s.changed {
		t.Error("it keeps its value for no function then")
	}
}

// TestEarlyWrites_areOfTheSchema holds that each fact in the file is one the graph can give.
func TestEarlyWrites_areOfTheSchema(t *testing.T) {
	schema, err := os.ReadFile("../../gql/schema.graphql")
	if err != nil {
		t.Fatal(err)
	}
	values := func(enum string) []string {
		_, rest, found := strings.Cut(string(schema), "\nenum "+enum+" {\n")
		body, _, ended := strings.Cut(rest, "\n}")
		if !found || !ended {
			t.Fatalf("the schema has no enum %s", enum)
		}
		return strings.Fields(body)
	}
	ops, kinds := values("OpKind"), values("FunctionKind")
	for _, e := range earlyWrites {
		if !slices.Contains(ops, e.Write) || e.Root != "" && !slices.Contains(ops, e.Root) || e.Owner != "" && !slices.Contains(kinds, e.Owner) {
			t.Errorf("%+v says a word that is not of the schema", e)
		}
	}
	for _, wrong := range []string{`[{"write": "W", "because": "b"}]`, `[{"write": "W", "root": "R"}]`, `[{"root": "R", "because": "b"}]`,
		`[{"write": "W", "root": "R", "because": "b", "by": "c"}]`, `{}`} {
		if _, err := readEarly([]byte(wrong)); err == nil {
			t.Errorf("%s: no error", wrong)
		}
	}
}

// many is an application of many functions, each with a lock of its own that is taken under the one before.
func many() *graph {
	const n = 40
	var locks []syncObject
	var fs []function
	for i := range n {
		name, lock := fmt.Sprintf("f%02d", i), fmt.Sprintf("L%02d", i)
		locks = append(locks, lockOf(lock, name))
		fs = append(fs, straight(name, locking(name+"1", lock), calls(name+"2", fmt.Sprintf("f%02d", i+1)), unlocking(name+"3", lock)))
	}
	return graphOf(locks, append(fs, straight(fmt.Sprintf("f%02d", n)))...)
}

func TestRead_isTheSameAtAnyWidth(t *testing.T) {
	first := readOrder(t, many())
	if len(first.Locks[0].Next) != 39 {
		t.Fatalf("got %d locks after the first, want 39", len(first.Locks[0].Next))
	}
	for _, width := range []int{2, 7} {
		g := many()
		g.page = 9
		o, err := Read(t.Context(), limits(t, width), g.asker)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(o, first) {
			t.Errorf("the order at width %d is not the one at width 1", width)
		}
	}
}

func TestRead_asksForAFunctionOnce(t *testing.T) {
	g := many()
	readOrder(t, g)
	if g.asked["flows"]+g.asked["calls"] != 41 {
		t.Errorf("got %v, want each of the 41 functions asked for once", g.asked)
	}
	// A lock that stays taken all the way up: the callers of each function are asked for once as well.
	g = graphOf([]syncObject{lockOf("L", "a")}, straight("a", locking("1", "L")), straight("b", calls("2", "a")), straight("c", calls("3", "b")), straight("d", calls("4", "c")))
	readOrder(t, g)
	if g.asked["flows"] != 4 || g.asked["callers"] != 4 {
		t.Errorf("got %v, want 4 functions and the callers of 4", g.asked)
	}
}

func TestRead_stopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g := many()
	g.before = func(ctx context.Context, operation string) error {
		if operation != "flows" {
			return nil
		}
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	if _, err := Read(ctx, limits(t, 3), g.asker); !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want the cancellation", err)
	}
}

func TestRead_aPanicIsItsError(t *testing.T) {
	g := many()
	g.before = func(_ context.Context, operation string) error {
		if operation == "calls" || operation == "flows" {
			panic("broken")
		}
		return nil
	}
	_, err := Read(t.Context(), limits(t, 3), g.asker)
	if p := (*capacity.PanicError)(nil); !errors.As(err, &p) {
		t.Errorf("got error %v, want the panic", err)
	}
}

func TestRead_refusesAnAnswerThatIsNotWhole(t *testing.T) {
	for answer, want := range map[string]string{
		`{"data": {"syncObjects": null}, "errors": [{"message": "too much"}]}`: "too much",
		`{"data": null}`: "no data",
		`{"data": {"syncObjects": {"total": 2, "complete": true, "rows": []}}}`:                   "0 of 2",
		`{"data": {"syncObjects": {"total": 0, "complete": true, "rows": [], "more": 1}}}`:        "unknown field",
		`{"data": {"syncObjects": {"total": 1, "rows": [{"name": "L", "taken": {"total": 1}}]}}}`: "0 of the 1 places",
		`no`: "invalid character",
	} {
		g := &graph{answer: func(string) string { return answer }}
		if _, err := Read(t.Context(), limits(t, 1), g.asker); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got error %v, want one with %q", answer, err, want)
		}
	}
}
