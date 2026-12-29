package verification

import (
	"reflect"
	"strings"
	"testing"
)

// proving is the map of a row with two places on one line, a third, and one that is not to be verified.
func proving() *RowMap {
	at := func(place, list string, status Status) Place {
		return Place{Place: place, Functions: []string{"f"}, Lists: []string{list}, Verdict: Verdict{Status: status}}
	}
	return &RowMap{Number: "7", Statement: "S.", Counts: Counts{ToVerify: 3},
		Lists:  []List{{Name: "all", Total: 3, Complete: true}, {Name: "some", Total: 1, Gaps: []any{map[string]any{"kind": "Parse", "reason": nil}}}},
		Places: []Place{at("f:1", "all", ToVerify), at("f:2", "all", Gap), at("f:1", "all", ToVerify), at("f:3", "some", ToVerify)},
		ids:    [][]string{{"a"}, {"b"}, {"c"}, {"d"}}}
}

func TestProof(t *testing.T) {
	m := proving()
	var ids []string
	for _, p := range m.ToVerify() {
		ids = append(ids, p.IDs...)
	}
	if !reflect.DeepEqual(ids, []string{"a", "c", "d"}) {
		t.Fatalf("to verify are %v", ids)
	}
	safe, never := Result{Status: Safe}, Result{Status: Safe, Reason: "nothing comes to it"}
	call, callers := Missing{Kind: LacksCall, What: "a call"}, Missing{Kind: LacksCallers, What: "callers"}
	p, err := m.Proof([]Proved{{Place: "f:1", Result: Result{Status: Gap, Missing: []Missing{call, callers, call}, WithSure: Safe}},
		{Place: "f:1", Result: Result{Status: Gap, Missing: []Missing{callers}}}, {Place: "f:3", Result: never}})
	if err != nil {
		t.Fatal(err)
	}
	want := Results{Places: 3, Safe: 1, SafeBecause: []Count{{"nothing comes to it", 1}}, Gap: 2,
		Lacks: []Lacks{{LacksCallers, 2, 1}, {LacksCall, 1, 0}}, WithSure: []Count{{"Safe", 1}}}
	if !reflect.DeepEqual(p.Counts, want) {
		t.Errorf("counted %+v, want %+v", p.Counts, want)
	}
	if on := p.Places[2].RestsOn; len(on) != 1 || !strings.Contains(on[0].Text, "some") || !strings.Contains(on[0].Text, "Parse (1)") {
		t.Errorf("a safe place of a list that is not complete rests on %+v", on)
	}
	p, err = m.Proof([]Proved{{Place: "f:1", Result: safe}, {Place: "f:1", Result: safe}, {Place: "f:3", Result: Result{Status: Broken}}})
	if err != nil || p.Counts.Safe != 2 || p.Counts.Broken != 1 || p.Places[0].RestsOn != nil {
		t.Errorf("got %+v, %v", p, err)
	}
	for name, places := range map[string][]Proved{
		"one is lost":        {{Place: "f:1", Result: safe}, {Place: "f:1", Result: safe}},
		"one is another":     {{Place: "f:1", Result: safe}, {Place: "f:3", Result: safe}, {Place: "f:1", Result: safe}},
		"one has no result":  {{Place: "f:1", Result: safe}, {Place: "f:1"}, {Place: "f:3", Result: safe}},
		"one is one to do":   {{Place: "f:1", Result: safe}, {Place: "f:1", Result: Result{Status: ToVerify}}, {Place: "f:3", Result: safe}},
		"there is one extra": {{Place: "f:1", Result: safe}, {Place: "f:1", Result: safe}, {Place: "f:3", Result: safe}, {Place: "f:3", Result: safe}},
	} {
		if _, err := m.Proof(places); err == nil {
			t.Errorf("%s, and that is no error", name)
		}
	}
	m.Counts.ToVerify = 4
	if _, err := m.Proof([]Proved{{Place: "f:1", Result: safe}, {Place: "f:1", Result: safe}, {Place: "f:3", Result: safe}}); err == nil {
		t.Error("the map counts another place, and that is no error")
	}
}

// What only decides the way to a place is counted apart: what fails there is known without it.
func TestProof_onTheWay(t *testing.T) {
	call, callers := Missing{Kind: LacksCall, What: "a call"}, Missing{Kind: LacksCallers, What: "callers"}
	way, wayCall := Missing{Kind: LacksWay, What: "a way", OnWay: true}, Missing{Kind: LacksCall, What: "a test", OnWay: true}
	gap := func(place string, missing ...Missing) Proved {
		return Proved{Place: place, Result: Result{Status: Gap, Missing: missing}}
	}
	p, err := proving().Proof([]Proved{gap("f:1", callers, way, wayCall, way), gap("f:1", call, callers, way), gap("f:3", way)})
	if err != nil {
		t.Fatal(err)
	}
	want := Results{Places: 3, Gap: 3, Lacks: []Lacks{{LacksCallers, 2, 1}, {LacksCall, 1, 0}},
		OnWay: []Count{{string(LacksCall), 1}, {string(LacksWay), 3}}, OnWayAlone: 1}
	if !reflect.DeepEqual(p.Counts, want) {
		t.Errorf("counted %+v, want %+v", p.Counts, want)
	}
	for _, line := range []string{
		"\n    lacks what the callers pass: 2, nothing else: 1\n    lacks the result of a call: 1, nothing else: 0\n",
		"\n    beside these, the way there lacks the result of a call: 1\n    beside these, the way there lacks how control comes there: 3\n    only the way there lacks something: 1\n",
		"\n    lacks callers\n    the way there lacks a way\n",
	} {
		if text := p.Text(); !strings.Contains(text, line) {
			t.Errorf("%q is not in\n%s", line, text)
		}
	}
}

func TestProof_text(t *testing.T) {
	m := proving()
	p, err := m.Proof([]Proved{
		{Place: "f:1", Functions: []string{"f", "g"}, Result: Result{Status: Broken, Way: []string{"f:0", "f:1"}, Bits: []int{4}, Input: []Value{{Name: "n", Is: "0", Places: []string{"f:0"}}}}},
		{Place: "f:1", Functions: []string{"f"}, Result: Result{Status: Gap, WithSure: Safe, Missing: []Missing{{Kind: LacksCall, What: "a call", With: &Value{Name: "k", Is: "1"}, Places: []string{"f:0"}}}}},
		{Place: "f:3", Functions: []string{"h"}, Result: Result{Status: Safe, Reason: "nothing comes to it", RestsOn: []Assumption{{Text: "nothing else changes n", Places: []string{"f:1", "f:2"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `7  S.
  Places to verify: 3
  Safe: 1
    because nothing comes to it: 1
  Broken: 1
  Gap: 1
    lacks the result of a call: 1, nothing else: 1
    would be Safe if it were published which assignment gives a variable its value: 1
  List all: 3 rows, complete
  List some: 1 rows, not complete: Parse (1)
f:1  Broken  f, g, on a platform of [4] bits
    with n = 0 (f:0)
    way: f:0 f:1
f:1  Gap  f, else Safe
    lacks a call, k = 1 (f:0)
f:3  Safe  h: nothing comes to it
    rests on: nothing else changes n (f:1 f:2)
    rests on: the graph's list some lacks nothing that matters here: it is not complete: Parse (1)
`
	if got := p.Text(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	none, err := (&RowMap{Number: "7", Statement: "S.", Lists: []List{{Name: "all", Complete: true}}}).Proof(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := none.Text(), "7  S.\n  Places to verify: 0\n  List all: 0 rows, complete\n"; got != want {
		t.Errorf("without a place: got\n%s\nwant\n%s", got, want)
	}
}

// What callers say of a place is counted and told.
func TestProof_callers(t *testing.T) {
	p, err := proving().Proof([]Proved{
		{Place: "f:1", Functions: []string{"f"}, Work: Work{Calls: 3, TestCalls: 2, Together: 2}, Result: Result{Status: Broken, Way: []string{"f:0", "f:1"}, Through: []Step{{Function: "g", Place: "f:0"}, {Function: "f", Place: "f:1"}}}},
		{Place: "f:1", Functions: []string{"f"}, Work: Work{Calls: 1, TestCalls: 1}, Result: Result{Status: Gap, WithNoOutsideCaller: Safe, Missing: []Missing{{Kind: LacksCallers, What: "callers"}}}},
		{Place: "f:3", Functions: []string{"h"}, Result: Result{Status: Safe, NoCaller: true}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"\n  Safe: 1\n    resting on nobody calling a function that leads there: 1\n",
		"\n    would be Safe if no code outside the repository calls it: 1\n  Calls from tests, which are no callers here: 3\n",
		"\nf:1  Gap  f, with no caller outside the repository Safe\n",
		"\n    way: f:0 f:1\n    through g at f:0\n    through f at f:1\n",
	} {
		if text := p.Text(); !strings.Contains(text, line) {
			t.Errorf("%q is not in\n%s", line, text)
		}
	}
}
