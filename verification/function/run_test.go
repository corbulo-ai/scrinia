package function

import (
	"context"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// one is a model of a state n that only its procedures change, begun once: it writes 1 to n, does first, and then in a loop
// reads n, divides by it, and does last. The other procedure, if there is one, does other, and writes 0 where it writes.
func one(first, last, other []model.Step) (*model.Model, model.Check) {
	whole := model.Domain{Kind: Whole, Bits: []int{64}, Signed: true}
	op := func(id string) model.Subject { return model.Subject{Type: "Op", ID: id, Place: "main:" + id} }
	const none = model.None
	values := []model.Value{
		{Does: model.Constant, Is: whole, Constant: "1", Open: none},
		{Of: op("read"), Does: model.OfStep, Is: whole, By: &model.Position{Block: 1}, Open: none},
		{Does: model.Constant, Is: whole, Constant: "0", Open: none},
		{Does: model.Eq, Is: truth, Args: []int{1, 2}, Open: none},
	}
	divides := model.Step{Of: op("divide"), Does: model.Use, On: none, Object: none, Value: none, Open: none}
	m := &model.Model{
		State: []model.State{{Of: model.Subject{Type: "Variable", Name: "n"}, Is: whole, One: true, Others: none}},
		Open:  []model.Open{{Form: model.Callees, About: []model.Subject{op("call")}, Reason: model.WhatRuns, Why: "which function the call runs"}},
		Procedures: []*model.Procedure{
			{
				Of: model.Subject{Type: "Function", Name: "main"}, Callers: none, Begins: []model.Begin{{Of: model.Subject{Type: "Entry"}, Open: none}},
				Values: values,
				Blocks: []model.Block{
					{Steps: append([]model.Step{step(model.Write, 0, 0)}, first...), Ways: []model.Way{{To: 1, Kind: model.Next, When: none, At: none, Sure: true}}},
					{Steps: append([]model.Step{step(model.Read, 0, 1), divides}, last...), Ways: []model.Way{{To: 1, Kind: model.Back, When: none, At: none, Sure: true}}},
				},
			},
		},
	}
	if other != nil {
		m.Procedures = append(m.Procedures, &model.Procedure{Of: model.Subject{Type: "Function", Name: "other"}, Callers: none,
			Values: []model.Value{{Does: model.Constant, Is: whole, Constant: "0", Open: none}},
			Blocks: []model.Block{{Steps: other, Ways: []model.Way{{To: none, Kind: model.Leave, When: none, At: none, Sure: true}}}}})
	}
	return m, model.Check{Form: model.CheckNever, At: []model.Position{{Block: 1, Step: 1}}, If: 3, On: none}
}

func step(does model.Action, on, value int, runs ...model.Run) model.Step {
	return model.Step{Of: model.Subject{Type: "Op", ID: "step", Place: "main:step"}, Does: does, On: on, Object: model.None, Value: value, Open: model.None, Runs: runs}
}

// TestRuns_whatAStateHolds: a run takes from a state what was written before only where nothing can have changed it since: no
// round of a loop before, no function that is called or started, and no call that is not followed.
func TestRuns_whatAStateHolds(t *testing.T) {
	writes, writesAny := step(model.Write, 0, 0), step(model.Write, model.None, 0)
	runs := func(does model.Action, procedure, open int, changes ...int) model.Step {
		return step(does, model.None, model.None, model.Run{Procedure: procedure, Raises: model.None, Open: open, Fails: model.None, Changes: changes})
	}
	for name, c := range map[string]struct {
		first, last, other []model.Step
		known              bool
		anybody            bool // may call the other procedure
	}{
		"nothing changes it":                                 {known: true},
		"a function that changes nothing is called":          {first: []model.Step{runs(model.Enter, 1, model.None)}, other: []model.Step{step(model.Use, model.None, model.None)}, known: true},
		"the loop changes it":                                {last: []model.Step{writes}},
		"the loop changes what is not known":                 {last: []model.Step{writesAny}},
		"what the loop calls changes it":                     {last: []model.Step{runs(model.Enter, 1, model.None)}, other: []model.Step{writes}},
		"what the loop calls changes what is not known":      {last: []model.Step{runs(model.Enter, 1, model.None)}, other: []model.Step{writesAny}},
		"what is called before changes what is not known":    {first: []model.Step{runs(model.Enter, 1, model.None)}, other: []model.Step{writesAny}},
		"a call that is not followed changes it":             {first: []model.Step{runs(model.Enter, model.None, 0, 0)}},
		"a call in the loop that is not followed changes it": {last: []model.Step{runs(model.Enter, model.None, 0, 0)}},
		"what was started before changes it":                 {first: []model.Step{runs(model.Start, 1, model.None)}, other: []model.Step{writes}},
		"what was started before changes what is not known":  {first: []model.Step{runs(model.Start, 1, model.None)}, other: []model.Step{writesAny}},
		"what the loop starts later changes it":              {last: []model.Step{runs(model.Start, 1, model.None)}, other: []model.Step{writes}},
		"what anybody may call changes it":                   {other: []model.Step{writes}, anybody: true},
		"what the loop starts, and is not followed, does":    {last: []model.Step{runs(model.Start, model.None, 0, 0)}},
	} {
		m, check := one(c.first, c.last, c.other)
		if c.anybody {
			m.Procedures[1].Callers = 0
		}
		if err := m.Sound(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		r := prepared(m, check, 1<<20)
		of := r.cut(0, atStart)
		by := of.Values[of.Values[of.Place.If].Args[0]]
		if by.Does == Constant != c.known {
			t.Errorf("%s: what is read is %s %q", name, by.Does, by.Constant)
		}
	}
}

// twice is a model of a state n: main writes 1 to it, does before, and calls divides, which reads n, comes past a test of it
// and reads it again to divide by it. The graph has one value for both reads. The other procedure writes n.
func twice(before ...model.Step) (*model.Model, model.Check) {
	const none = model.None
	whole := model.Domain{Kind: Whole, Bits: []int{64}, Signed: true}
	op := func(id string) model.Subject { return model.Subject{Type: "Op", ID: id, Place: "main:" + id} }
	leaves := []model.Way{{To: none, Kind: model.Leave, When: none, At: none, Sure: true}}
	number := func(s string) model.Value {
		return model.Value{Does: model.Constant, Is: whole, Constant: s, Open: none}
	}
	m := &model.Model{
		State: []model.State{{Of: model.Subject{Type: "Variable", Name: "n"}, Is: whole, One: true, Others: none}},
		Open:  []model.Open{{Form: model.Callees, About: []model.Subject{op("call")}, Reason: model.WhatRuns, Why: "which function the call runs"}},
		Procedures: []*model.Procedure{
			{
				Of: model.Subject{Type: "Function", Name: "main"}, Callers: none, Begins: []model.Begin{{Of: model.Subject{Type: "Entry"}, Open: none}},
				Values: []model.Value{number("1")},
				Blocks: []model.Block{{Steps: append(append([]model.Step{}, before...), step(model.Write, 0, 0), step(model.Enter, none, none, model.Run{Procedure: 1, Raises: none, Open: none, Fails: none})), Ways: leaves}},
			},
			{
				Of: model.Subject{Type: "Function", Name: "divides"}, Callers: none,
				Values: []model.Value{
					{Of: op("read"), Does: model.OfStep, Is: whole, By: &model.Position{Procedure: 1}, Open: none}, number("0"),
					{Does: model.Eq, Is: truth, Args: []int{0, 1}, Open: none},
					{Does: model.Gt, Is: truth, Args: []int{0, 1}, Open: none},
				},
				Blocks: []model.Block{
					{Steps: []model.Step{step(model.Read, 0, 0)}, Ways: []model.Way{{To: 1, Kind: model.Next, When: 3, Is: true, At: none, Sure: true}, {To: 2, Kind: model.Next, When: 3, At: none, Sure: true}}},
					{Steps: []model.Step{step(model.Read, 0, 0), step(model.Use, none, none)}, Ways: leaves},
					{Ways: leaves},
				},
			},
		},
	}
	return m, model.Check{Form: model.CheckNever, At: []model.Position{{Procedure: 1, Block: 1, Step: 1}}, If: 2, On: none}
}

// TestRuns_twoReads: two reads are of one value only where nobody else may write the state between them. A run that does not
// know who called its first procedure does not know that: who called it may have started another that writes, or go on itself.
func TestRuns_twoReads(t *testing.T) {
	starts := step(model.Start, model.None, model.None, model.Run{Procedure: 2, Raises: model.None, Open: model.None, Fails: model.None})
	calls := step(model.Enter, model.None, model.None, model.Run{Procedure: model.None, Raises: model.None, Open: 0, Fails: model.None, Changes: []int{0}})
	for name, c := range map[string]struct {
		before []model.Step
		one    bool // with the callers opened
	}{
		"nobody writes it meanwhile":                          {one: true},
		"who called it started another that writes it":        {before: []model.Step{starts}},
		"who called it made a call that may have started one": {before: []model.Step{calls}},
	} {
		m, check := twice(c.before...)
		if len(c.before) > 0 && c.before[0].Does == model.Start {
			m.Procedures = append(m.Procedures, &model.Procedure{Of: model.Subject{Type: "Function", Name: "other"}, Callers: model.None, Values: m.Procedures[0].Values,
				Blocks: []model.Block{{Steps: []model.Step{step(model.Write, 0, 0)}, Ways: m.Procedures[0].Blocks[0].Ways}}})
		}
		if err := m.Sound(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		of := prepared(m, check, 1<<20)
		isOne := func(r *run) bool {
			tested := r.Values[r.Blocks[r.Place.Block].In[0].When].Args[0]
			return tested == r.Values[r.Place.If].Args[0]
		}
		if isOne(of.cut(1, whatever)) {
			t.Errorf("%s: in the function alone both reads are taken for one", name)
		}
		of.leads[1] = true
		if got := isOne(of.cut(0, atStart)); got != c.one {
			t.Errorf("%s: with who calls it, both reads are one: %v", name, got)
		}
	}
}

// TestRuns_whoStartsGoesOn: a function that main calls gives its variable to one that it starts, and then writes it: that may come
// between the two reads there, also in a run that begins with main.
func TestRuns_whoStartsGoesOn(t *testing.T) {
	m, check := twice()
	main, starts := m.Procedures[0], step(model.Start, model.None, model.None, model.Run{Procedure: 1, Raises: model.None, Open: model.None, Fails: model.None})
	home := &model.Procedure{Of: model.Subject{Type: "Function", Name: "home", Key: "home"}, Callers: model.None, Values: main.Values,
		Blocks: []model.Block{{Steps: []model.Step{step(model.Write, 0, 0), starts, step(model.Write, 0, 0)}, Ways: main.Blocks[0].Ways}}}
	main.Blocks = []model.Block{{Steps: []model.Step{step(model.Enter, model.None, model.None, model.Run{Procedure: 2, Raises: model.None, Open: model.None, Fails: model.None})}, Ways: main.Blocks[0].Ways}}
	m.Procedures = append(m.Procedures, home)
	m.State[0].One, m.State[0].Run, m.State[0].Of.Key = false, true, "home"
	if err := m.Sound(); err != nil {
		t.Fatal(err)
	}
	of := prepared(m, check, 1<<20)
	of.leads[1], of.leads[2] = true, true
	r := of.cut(0, atStart)
	if r.Values[r.Blocks[r.Place.Block].In[0].When].Args[0] == r.Values[r.Place.If].Args[0] {
		t.Error("both reads are taken for one, though who started the function writes the variable meanwhile")
	}
}

// TestRuns_twoWaysIntoALoop: a loop that control enters at two of its blocks has no head at which what its rounds change could be
// forgotten. Nothing is said of a run through one.
func TestRuns_twoWaysIntoALoop(t *testing.T) {
	m, check := one(nil, nil, nil)
	p := m.Procedures[0]
	next := func(to int) model.Way {
		return model.Way{To: to, Kind: model.Next, When: model.None, At: model.None, Sure: true}
	}
	p.Blocks[0].Ways = []model.Way{next(1), next(2)}
	p.Blocks[1].Ways = []model.Way{next(2)}
	p.Blocks = append(p.Blocks, model.Block{Steps: []model.Step{step(model.Write, 0, 2)}, Ways: []model.Way{next(1)}})
	if err := m.Sound(); err != nil {
		t.Fatal(err)
	}
	if r := prepared(m, check, 1<<20).cut(0, atStart); r.Complete {
		t.Error("the run is taken for whole")
	}
}

// neverThere is a Grower that is still at it when the time is over.
type neverThere struct{}

func (neverThere) Grow(ctx context.Context, _ *model.Model, _ []string) (*model.Model, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// TestCheck_timeOver: a place whose time is over says so, what was being opened then, and what was known by then to be missing whatever
// else is opened. What could still be opened is not among that.
func TestCheck_timeOver(t *testing.T) {
	const none = model.None
	whole := model.Domain{Kind: Whole, Bits: []int{64}, Signed: true}
	of := func(is string) model.Subject { return model.Subject{Type: "Op", ID: is, Name: is, Place: "main:" + is} }
	m := &model.Model{
		Open: []model.Open{
			{Form: model.Callees, About: []model.Subject{of("call")}, Reason: model.WhatRuns, Why: "which function the call runs"},
			{Form: model.Callees, About: []model.Subject{of("divides")}, Reason: model.NotOpened, Why: "who calls it", More: "who calls 0"},
		},
		Procedures: []*model.Procedure{{
			Of: model.Subject{Type: "Function", Name: "divides"}, Callers: 1, Takes: []int{0},
			Values: []model.Value{
				{Of: of("given"), Does: model.Parameter, Is: whole, Open: none}, {Of: of("called"), Does: model.Unknown, Is: whole, Open: 0},
				{Does: model.Constant, Is: whole, Constant: "0", Open: none},
				{Does: model.Eq, Is: truth, Args: []int{0, 2}, Open: none}, {Does: model.Eq, Is: truth, Args: []int{1, 2}, Open: none},
				{Does: model.Both, Is: truth, Args: []int{3, 4}, Open: none},
			},
			Blocks: []model.Block{{Steps: []model.Step{step(model.Use, none, none)}, Ways: []model.Way{{To: none, Kind: model.Leave, When: none, At: none, Sure: true}}}},
		}},
	}
	check := model.Check{Form: model.CheckNever, At: []model.Position{{}}, If: 5, On: none}
	m.Checks = []model.Check{check}
	if err := m.Sound(); err != nil {
		t.Fatal(err)
	}
	both := told(func(q Question) (Answer, error) { // it fails with both nought, and with one of them alone it is not sure to
		is := map[int]string{}
		for v, of := range q.Of.Values {
			if of.Does == Parameter || of.Does == Unknown {
				is[v] = "0"
			}
		}
		if q.Always && len(q.Given) == len(is) {
			return Answer{Verdict: Impossible}, nil
		}
		return Answer{Verdict: Possible, Values: is}, nil
	})
	synctest.Test(t, func(t *testing.T) {
		got, err := Checking{Engine: both, Room: 1 << 20, Grower: neverThere{}, Time: time.Minute}.Check(t.Context(), m, check)
		if err != nil {
			t.Fatal(err)
		}
		lacks := got.Found[0].Lacks
		if len(got.Found) != 1 || len(lacks) != 2 || lacks[0].Kind != verification.LacksTime || lacks[0].What != "this was still being opened: who calls 0" ||
			lacks[1].What != "which function the call runs" {
			t.Errorf("found: %+v", got.Found)
		}
	})
}

// TestCheck_endedOfNoState: a lock of which it is not known which one it is has no state. That it is given back is asked all the same.
func TestCheck_endedOfNoState(t *testing.T) {
	const none = model.None
	object := model.Domain{Kind: Other}
	take := step(model.Take, none, none)
	take.Object = 0
	m := &model.Model{Procedures: []*model.Procedure{{
		Of: model.Subject{Type: "Function", Name: "takes"}, Callers: none, Takes: []int{0}, Begins: []model.Begin{{Of: model.Subject{Type: "Entry"}, Open: none}},
		Values: []model.Value{{Of: model.Subject{Type: "Op", ID: "lock", Name: "lock"}, Does: model.Parameter, Is: object, Open: none}},
		Blocks: []model.Block{{Steps: []model.Step{take}, Ways: []model.Way{{To: none, Kind: model.Leave, When: none, At: none, Sure: true}}}},
	}}}
	check := model.Check{Form: model.CheckEnded, At: []model.Position{{}}, If: none, On: none}
	m.Checks = []model.Check{check}
	if err := m.Sound(); err != nil {
		t.Fatal(err)
	}
	possible := told(func(Question) (Answer, error) { return Answer{Verdict: Possible}, nil })
	got, err := Checking{Engine: possible, Room: 1 << 20}.Check(t.Context(), m, check)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Found) == 0 || got.Found[0].Never {
		t.Errorf("found: %+v", got.Found)
	}
}

// TestRuns_onlyWhatMatters: of a check that what is begun is ended, a condition goes into the run as it is only where it matters for
// that. Here a file is opened. Then a way is parted by whether the call gave nothing, which is about it. One is parted by a parameter
// that is compared with a constant, and the two ways meet again before anything is done with the file: that is left out, and is one
// value that is not known for both of its ways. One is parted by what a call gives that is handed what the opening call gave (as
// errors.Is is handed its failure), which is about it too. And one is parted by the parameter again, where only one of the ways ends
// the file: that matters, though its value is about nothing.
func TestRuns_onlyWhatMatters(t *testing.T) {
	const none = model.None
	object, whole := model.Domain{Kind: Other}, model.Domain{Kind: Whole, Bits: []int{64}, Signed: true}
	op := func(id string) model.Subject { return model.Subject{Type: "Op", ID: id, Name: id, Place: "f:" + id} }
	opens := model.Step{Of: op("open"), Does: model.Opens, On: none, Object: 0, Value: 0, Open: none}
	ends := model.Step{Of: op("close"), Does: model.End, On: none, Object: 0, Value: none, Open: none}
	tests := model.Step{Of: op("test"), Does: model.Enter, On: none, Object: none, Value: none, Open: none,
		Runs: []model.Run{{Procedure: none, Passes: []int{0}, Raises: none, Open: 0, Fails: none}}}
	way := func(to, when int, is bool) model.Way {
		return model.Way{To: to, Kind: model.Next, When: when, Is: is, At: none, Sure: true}
	}
	leave := []model.Way{{To: none, Kind: model.Leave, When: none, At: none, Sure: true}}
	m := &model.Model{Open: []model.Open{{Form: model.ACall, About: []model.Subject{op("test")}, Reason: model.OtherCode, Why: "what the call does"}}, Procedures: []*model.Procedure{{
		Of: model.Subject{Type: "Function", Name: "f"}, Callers: none, Takes: []int{2}, Begins: []model.Begin{{Of: model.Subject{Type: "Entry"}, Open: none}},
		Values: []model.Value{
			{Of: op("open"), Does: model.OfStep, Is: object, By: &model.Position{}, Open: none},
			{Of: op("isNothing"), Does: model.Eq, Is: truth, Args: []int{0, 5}, Open: none},
			{Of: op("verbose"), Does: model.Parameter, Is: whole, Open: none},
			{Does: model.Constant, Is: whole, Constant: "0", Open: none},
			{Of: op("isVerbose"), Does: model.Ne, Is: truth, Args: []int{2, 3}, Open: none},
			{Does: model.Constant, Is: object, Constant: model.Nothing, Open: none},
			{Of: op("test"), Does: model.OfStep, Is: truth, By: &model.Position{Block: 3}, Open: none},
			{Of: op("isQuiet"), Does: model.Eq, Is: truth, Args: []int{2, 3}, Open: none},
		},
		Blocks: []model.Block{
			{ID: "0", Steps: []model.Step{opens}, Ways: []model.Way{way(1, 1, false), way(6, 1, true)}},
			{ID: "1", Ways: []model.Way{way(2, 4, true), way(3, 4, false)}},
			{ID: "2", Ways: []model.Way{way(3, none, false)}},
			{ID: "3", Steps: []model.Step{tests}, Ways: []model.Way{way(4, 6, true), way(4, 6, false)}},
			{ID: "4", Ways: []model.Way{way(5, 7, true), way(6, 7, false)}},
			{ID: "5", Steps: []model.Step{ends}, Ways: []model.Way{way(6, none, false)}},
			{ID: "6", Ways: leave},
		},
	}}}
	check := model.Check{Form: model.CheckEnded, At: []model.Position{{}}, If: none, On: none}
	m.Checks = []model.Check{check}
	if err := m.Sound(); err != nil {
		t.Fatal(err)
	}
	r := prepared(m, check, 1<<20)
	if about := r.aboutIt(0); !about[0] || !about[1] || !about[6] || about[2] || about[4] || about[7] {
		t.Fatalf("about what is begun: %v, want what the call gives, whether that is nothing and what the call gives that is handed it, and nothing of the parameter", about)
	}
	for b, want := range []bool{true, false, false, false, true, false, false} {
		if got := r.parts(0, b, true); got != want {
			t.Errorf("the ways of block %d part what matters: %v, want %v", b, got, want)
		}
	}
	run := r.cut(0, atStart)
	left, computed := map[int]int{}, map[string]int{}
	for _, b := range run.Blocks {
		for _, in := range b.In {
			if in.When == Always {
				continue
			}
			if v := run.Values[in.When]; v.Open != nil && v.Open.Reason == model.NotNeeded && v.Open.Why == whichWay {
				left[in.When]++
			} else {
				computed[v.Name]++
			}
		}
	}
	if len(left) != 1 || slices.Collect(maps.Values(left))[0] != 2 {
		t.Errorf("left out: %v, want one value for the two ways that the parameter parts before anything is done with the file", left)
	}
	if len(computed) != 3 || computed["test"] != 2 || computed["isQuiet"] != 2 {
		t.Errorf("computed: %v, want the two ways of each of three: whether the call gave nothing, test and isQuiet", computed)
	}
}

// TestTogether_full: where many ways meet, a value is made of each state for each of them. Where the memory of the program is used up
// meanwhile, the run ends there and not behind it.
func TestTogether_full(t *testing.T) {
	const states, ways, most = 2000, 60, 10000
	of := &model.Model{State: make([]model.State, states), Procedures: []*model.Procedure{{}}}
	first := memory{is: map[held2]int{}}
	for s := range states {
		first.is[held2{s, none}] = 0
	}
	in := []arrival{{memory: first}}
	for range ways {
		in = append(in, arrival{memory: memory{lost: map[int]loss{model.None: {why: model.ReadAgain}}}})
	}
	for _, full := range []bool{false, true} {
		r := &running{runs: &runs{of: of, room: 1 << 40, holds: make([]Domain, states)}, run: &run{Function: &Function{}, shut: map[string]bool{}}, held: map[held2]int{}, equal: map[[2]int]int{}}
		r.full = func() bool { return full && len(r.Values) > most }
		f := &frame{running: r, p: of.Procedures[0]}
		f.add(Value{Does: Unknown})
		f.together(f.addBlock(Block{}), in)
		if made := len(r.Values); (made < states*ways) != full || full && made > 2*most || (r.grew != nil) != full {
			t.Errorf("full %v: %d values, ended %v", full, made, r.grew != nil)
		}
	}
}
