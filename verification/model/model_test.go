package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// chain is a model of two functions: the first calls the second with a value and an object, the second counts in a field of
// the object, gives a number or fails, and the first divides by the number.
func chain() *Model {
	whole := Domain{Kind: Whole, Bits: []int{64}, Signed: true}
	op := func(id string) Subject { return Subject{Type: "Op", ID: id, Place: "main:" + id} }
	return &Model{
		From:  []From{{Query: "query", Generation: 1, Row: []Subject{op("9")}}},
		State: []State{{Of: Subject{Type: "Field", Name: "box.count"}, Is: whole, Others: None}},
		Open:  []Open{{Form: AValue, About: []Subject{op("1")}, Why: "a value from outside"}},
		Procedures: []*Procedure{
			{
				Of: Subject{Type: "Function", Name: "outer"}, Callers: None, Begins: []Begin{{Of: Subject{Type: "Entry"}, Open: None}},
				Values: []Value{
					{Of: op("1"), Does: Unknown, Is: whole, Open: 0},
					{Of: op("2"), Does: OfStep, Is: whole, By: &Position{0, 0, 0}, Open: None},
					{Of: op("3"), Does: OfStep, Is: Domain{Kind: Other}, By: &Position{0, 0, 0}, Open: None},
					{Does: Constant, Is: whole, Constant: "0", Open: None},
					{Of: op("9"), Does: Eq, Is: Domain{Kind: Truth}, Args: []int{1, 3}, Open: None},
				},
				Blocks: []Block{{
					Steps: []Step{
						{Of: op("2"), Does: Enter, On: None, Object: None, Value: None, Open: None,
							Runs: []Run{{Procedure: 1, Passes: []int{None, 0}, Gives: []int{1}, Raises: 2, Open: None, Fails: None}}},
						{Of: op("9"), Does: Read, On: None, Object: None, Value: 1, Open: None},
					},
					Ways: []Way{
						{To: None, Kind: Raise, When: None, At: 0, Sure: true, Gives: []int{2}},
						{To: None, Kind: Leave, When: None, At: None, Sure: true},
					},
				}},
			},
			{
				Of: Subject{Type: "Function", Name: "inner"}, Callers: None, Takes: []int{0, 1},
				Values: []Value{
					{Does: Parameter, Is: Domain{Kind: Other}, Open: None},
					{Does: Parameter, Is: whole, Open: None},
				},
				Blocks: []Block{{
					Steps: []Step{{Of: op("5"), Does: Write, On: 0, Object: 0, Value: 1, Open: None}},
					Ways: []Way{
						{To: None, Kind: Leave, When: None, At: None, Gives: []int{1}},
						{To: None, Kind: Raise, When: None, At: None, Gives: []int{1}},
					},
				}},
			},
		},
		Checks: []Check{{Form: CheckNever, At: []Position{{0, 0, 1}}, If: 4, On: None, Source: Vocabulary}},
	}
}

// TestModel_ofAChain: a model holds what is passed, what comes back, what is written and what fails across a call, and a
// reader of its text has all of it.
func TestModel_ofAChain(t *testing.T) {
	m := chain()
	if err := m.Sound(); err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var back *Model
	if err := json.Unmarshal(text, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m, back) {
		t.Errorf("read again it is another:\n%s", text)
	}
}

// TestModel_Sound: what points at nothing, or crosses a call without its other half, is said.
func TestModel_Sound(t *testing.T) {
	for name, one := range map[string]struct {
		change func(m *Model)
		says   string
	}{
		"a result nobody gives":     {func(m *Model) { m.Procedures[1].Blocks[0].Ways[0].Gives = nil }, "asks 1 results of one that gives 0"},
		"too little is passed":      {func(m *Model) { m.Procedures[0].Blocks[0].Steps[0].Runs[0].Passes = []int{0} }, "passes 1 values to one that takes 2"},
		"a failure without a way":   {func(m *Model) { w := &m.Procedures[0].Blocks[0].Ways; *w = (*w)[1:] }, "no way for the failure"},
		"a failure of another step": {func(m *Model) { m.Procedures[0].Blocks[0].Ways[0].At = 1 }, "no way for the failure"},
		"an actor ends in silence": {func(m *Model) {
			m.Procedures[1].Blocks[0].Ways = append(m.Procedures[1].Blocks[0].Ways, Way{To: None, Kind: Quit, When: None, At: None})
		}, "no way for that"},
		"control goes nowhere":        {func(m *Model) { w := &m.Procedures[0].Blocks[0].Ways; *w = (*w)[:1] }, "nothing says that it ends there"},
		"a call left out in silence":  {func(m *Model) { m.Procedures[0].Blocks[0].Steps[0].Runs[0].Procedure = None }, "nothing says why"},
		"a call that runs nothing":    {func(m *Model) { m.Procedures[0].Blocks[0].Steps[0].Runs = nil }, "nothing says what runs"},
		"a value left out in silence": {func(m *Model) { m.Procedures[0].Values[0].Open = None }, "nothing says why"},
		"a value of no step":          {func(m *Model) { m.Procedures[0].Values[1].By = nil }, "given by no step"},
		"a state that is not there":   {func(m *Model) { m.State = nil }, "a state that is not there"},
		"a block that is not there":   {func(m *Model) { m.Procedures[0].Blocks[0].Ways[1].To = 7 }, "a block that is not there"},
		"what is taken is computed":   {func(m *Model) { m.Procedures[1].Values[1].Does = Constant }, "is no parameter"},
		"a check that says nothing":   {func(m *Model) { m.Checks[0].If = None }, "does not say what is not to hold"},
		"a check that stands nowhere": {func(m *Model) { m.Checks[0].At[0].Step = 9 }, "a step that is not there"},
		"open, and nobody knows what": {func(m *Model) { m.Open[0].About = nil }, "does not say what is open"},
	} {
		t.Run(name, func(t *testing.T) {
			m := chain()
			one.change(m)
			if err := m.Sound(); err == nil || !strings.Contains(err.Error(), one.says) {
				t.Errorf("%v, want %q", err, one.says)
			}
		})
	}
}

// TestSound_aStartedActor: what leaves a started actor without coming back does not come back to the place that started it, so
// no way leads on from there, and the model says that it is not known what it does to the others. A call needs the way.
func TestSound_aStartedActor(t *testing.T) {
	for name, c := range map[string]struct {
		does  Action
		fails int
		want  string
	}{
		"started":            {Start, 0, ""},
		"started in silence": {Start, None, "nothing says what that does to the others"},
		"called":             {Enter, 0, "no way for the failure"},
	} {
		t.Run(name, func(t *testing.T) {
			m := chain()
			b := &m.Procedures[0].Blocks[0]
			b.Ways = b.Ways[1:]
			b.Steps[0].Does, b.Steps[0].Runs[0].Fails = c.does, c.fails
			err := m.Sound()
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("want %q, got %v", c.want, err)
			}
		})
	}
}

func TestDomain_Holds(t *testing.T) {
	for _, one := range []struct {
		of   Domain
		s    string
		want bool
	}{
		{Domain{Kind: Whole}, "123456789012345678901234567890", true},
		{Domain{Kind: Whole, Bits: []int{8}, Signed: true}, "127", true},
		{Domain{Kind: Whole, Bits: []int{8}, Signed: true}, "128", false},
		{Domain{Kind: Whole, Bits: []int{8}, Signed: true}, "-128", true},
		{Domain{Kind: Whole, Bits: []int{8}}, "255", true},
		{Domain{Kind: Whole, Bits: []int{8}}, "-1", false},
		{Domain{Kind: Whole, Bits: []int{32, 64}}, "4294967296", false},
		{Domain{Kind: Whole}, "1.5", false},
	} {
		if got := one.of.Holds(one.s); got != one.want {
			t.Errorf("%v holds %s: %v", one.of, one.s, got)
		}
	}
}
