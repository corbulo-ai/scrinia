package verification

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// ruleRow is a row with one of everything the rule reads.
func ruleRow() *Row {
	return &Row{Number: "9.1", Statement: "S.", Ways: Ways{Place: "place", Functions: []string{"owner"}},
		Needs: []Need{
			{Name: "the operands", Fact: Fact{Field: "operands", Is: IsEmpty}},
			{Name: "the widths", Fact: Fact{Field: "operands.op.width", Is: IsNull, Lists: []string{"converted"}}},
		},
		Conditions: []Condition{{Text: "the operands are numbers", Fact: Fact{Field: "open", Is: IsGiven}}},
		Excluded:   []Exclusion{{Reason: "numbers here never overflow", Fact: Fact{Field: "overflow", Lists: []string{"added"}}, In: []any{"Never"}}},
	}
}

// facts decodes one place as an answer gives it: base with the members of change in place of its own.
func facts(t *testing.T, change string) map[string]any {
	t.Helper()
	const base = `{"id": "1", "place": "a:1", "mayPanic": ["DivideByZero"], "effect": [], "writes": [], "open": null,
		"operands": [{"op": {"width": "32"}}], "overflow": "Wraps",
		"owner": {"name": "f", "fileClass": "Source", "reached": true, "testOnly": false}}`
	out := map[string]any{}
	for _, text := range []string{base, change} {
		if err := json.Unmarshal([]byte(text), &out); err != nil { // members given twice take the later value
			t.Fatalf("%s: %v", text, err)
		}
	}
	return out
}

func owner(fileClass, reached, testOnly string) string {
	return `{"owner": {"name": "f", "fileClass": ` + fileClass + `, "reached": ` + reached + `, "testOnly": ` + testOnly + `}}`
}

func TestVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, list, change string
		want               Verdict
	}{
		{"nothing against it", "divided", `{}`, Verdict{Status: ToVerify}},
		{"test code", "divided", owner(`"Test"`, "true", "true"), Verdict{Status: NoImpact, Reason: TestOrGenerated}},
		{"generated code", "divided", owner(`"Generated"`, "true", "false"), Verdict{Status: NoImpact, Reason: TestOrGenerated}},
		{"test code goes before not reached", "divided", owner(`"Test"`, "false", "false"), Verdict{Status: NoImpact, Reason: TestOrGenerated}},
		{"a library's copy is judged as source", "divided", owner(`"Vendored"`, "true", "false"), Verdict{Status: ToVerify}},
		{"not reached", "divided", owner(`"Source"`, "false", "false"), Verdict{Status: NoImpact, Reason: NotReached}},
		{"only tests reach it", "divided", owner(`"Source"`, "true", "true"), Verdict{Status: NoImpact, Reason: OnlyTests}},
		{"who reaches it is not known", "divided", owner(`"Source"`, "null", "null"), Verdict{Status: ToVerify, ReachNotKnown: true}},
		{"the class of its file is not known", "divided", owner("null", "true", "false"), Verdict{Status: ToVerify}},
		{"the class of its file is not known, and nothing reaches it", "divided", owner("null", "false", "false"), Verdict{Status: NoImpact, Reason: NotReached}},
		{"a need is missing", "divided", `{"operands": []}`, Verdict{Status: Gap, Missing: []string{"the operands"}}},
		{"a need is null", "divided", `{"operands": null}`, Verdict{Status: Gap, Missing: []string{"the operands"}}},
		{"two needs are missing", "converted", `{"operands": []}`, Verdict{Status: Gap, Missing: []string{"the operands", "the widths"}}},
		{"a need of another list", "divided", `{"operands": [{"op": {"width": null}}]}`, Verdict{Status: ToVerify}},
		{"a need one of several values misses", "converted", `{"operands": [{"op": {"width": "8"}}, {"op": {"width": null}}]}`, Verdict{Status: Gap, Missing: []string{"the widths"}}},
		{"a gap keeps no reach", "divided", `{"operands": [], "owner": {"name": "f", "fileClass": "Source", "reached": null, "testOnly": null}}`, Verdict{Status: Gap, Missing: []string{"the operands"}}},
		{"no impact goes before a gap", "divided", `{"operands": [], "owner": {"name": "f", "fileClass": "Source", "reached": false, "testOnly": false}}`, Verdict{Status: NoImpact, Reason: NotReached}},
		{"it rests on a condition", "divided", `{"open": "MissingType"}`, Verdict{Status: ToVerify, RestsOn: []string{"the operands are numbers"}}},
		{"a gap rests on nothing", "divided", `{"open": "MissingType", "operands": []}`, Verdict{Status: Gap, Missing: []string{"the operands"}}},
		{"no place of the row", "added", `{"overflow": "Never"}`, Verdict{Status: Excluded, Reason: "numbers here never overflow"}},
		{"no place of the row, in a list that does not say so", "divided", `{"overflow": "Never"}`, Verdict{Status: ToVerify}},
		{"what decides whether it is a place is not known", "added", `{"overflow": null}`, Verdict{Status: ToVerify}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := ruleRow()
			r, err := row.read(tc.list, facts(t, tc.change))
			if err != nil {
				t.Fatal(err)
			}
			if got := row.verdict(r); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// What leaves a place out may be a fact of it, told the same way as a need's.
func TestVerdict_excludedByAFact(t *testing.T) {
	const some, open = `{"writers": {"total": 1, "complete": true, "rows": [{"id": "2"}]}, "doc": "Says what.", "readOnly": true}`,
		`{"writers": {"total": 0, "complete": true, "rows": []}, "doc": null, "readOnly": false}`
	const unknown = `{"writers": {"total": 0, "complete": true, "rows": []}, "doc": null, "readOnly": null}`
	for _, tc := range []struct {
		name  string
		fact  Fact
		place string
		want  bool
	}{
		{"nothing writes it", Fact{Field: "writers.rows", Is: IsEmpty}, open, true},
		{"something writes it", Fact{Field: "writers.rows", Is: IsEmpty}, some, false},
		{"it has no documentation", Fact{Field: "doc", Is: IsNull}, open, true},
		{"it has documentation", Fact{Field: "doc", Is: IsNull}, some, false},
		{"it has documentation, which leaves it out", Fact{Field: "doc", Is: IsGiven}, some, true},
		{"it is read only", Fact{Field: "readOnly", Is: IsTrue}, some, true},
		{"it is not read only", Fact{Field: "readOnly", Is: IsTrue}, open, false},
		{"whether it is read only is not known", Fact{Field: "readOnly", Is: IsTrue}, unknown, false},
		{"it can be written", Fact{Field: "readOnly", Is: IsFalse}, open, true},
		{"whether it can be written is not known", Fact{Field: "readOnly", Is: IsFalse}, unknown, false},
		{"no field of the graph says it, so it holds everywhere", Fact{Is: IsUnpublished}, open, true},
		{"the fact is asked of another list", Fact{Field: "doc", Is: IsNull, Lists: []string{"added"}}, open, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &Row{Number: "9.2", Statement: "S.", Ways: Ways{Place: "place"}, Excluded: []Exclusion{{Reason: "left out", Fact: tc.fact}}}
			r, err := row.read("fields", facts(t, tc.place))
			if err != nil {
				t.Fatal(err)
			}
			want := Verdict{Status: ToVerify}
			if tc.want {
				want = Verdict{Status: Excluded, Reason: "left out"}
			}
			if got := row.verdict(r); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
	row := &Row{Excluded: []Exclusion{{Reason: "left out", Fact: Fact{Field: "doc", Is: IsNull}}}}
	if _, err := row.read("fields", facts(t, `{}`)); err == nil || !strings.Contains(err.Error(), "doc") {
		t.Errorf("a fact the document does not ask leaves a place out: got error %v", err)
	}
}

// Values leave a place out where one of its own is among them, or where none is.
func TestVerdict_excludedByValues(t *testing.T) {
	const place = `{"doc": null, "readOnly": true, "lines": 0, "types": ["A", "B"], "operands": []}`
	in, notIn := func(field string, vs ...any) Exclusion { return Exclusion{Fact: Fact{Field: field}, In: vs} },
		func(field string, vs ...any) Exclusion { return Exclusion{Fact: Fact{Field: field}, NotIn: vs} }
	for _, tc := range []struct {
		name string
		by   Exclusion
		want bool
	}{
		{"null", in("doc", nil), true},
		{"not null", in("readOnly", nil), false},
		{"true", in("readOnly", true), true},
		{"not false", in("readOnly", false), false},
		{"a number", in("lines", 0.0, 1.0), true},
		{"another number", in("lines", 1.0), false},
		{"a number is no text", in("lines", "0"), false},
		{"one of several values", in("types", "B"), true},
		{"none of several values", in("types", "C"), false},
		{"no value is no null", in("operands", nil), false},
		{"a value it must have", notIn("types", "B", "C"), false},
		{"it has none of those it must have", notIn("types", "C"), true},
		{"it has no value at all", notIn("operands", "C"), true},
		{"null is none of them", notIn("doc", "C"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := tc.by.holds("fields", facts(t, place)); err != nil || got != tc.want {
				t.Errorf("got %v, %v, want %v", got, err, tc.want)
			}
		})
	}
	if _, err := in("owner", "f").holds("fields", facts(t, place)); err == nil || !strings.Contains(err.Error(), "single") {
		t.Errorf("a function is taken for a value: got error %v", err)
	}
}

// A fact the document does not ask is an error of the row, never a status: null and "not asked" are two things.
func TestRead_refusesWhatIsNotAsked(t *testing.T) {
	for _, tc := range []struct{ drop, change, want string }{
		{"operands", `{}`, "operands"},
		{"open", `{}`, "open"},
		{"owner", `{}`, "owner"},
		{"", `{"owner": {"name": "f", "fileClass": "Source", "testOnly": false, "reached": "yes"}}`, "reached"},
		{"", `{"owner": {"name": "f", "fileClass": "Source", "reached": true}}`, "testOnly"},
	} {
		f := facts(t, tc.change)
		delete(f, tc.drop)
		if tc.want == "testOnly" {
			f["owner"] = map[string]any{"fileClass": "Source", "reached": true}
		}
		if _, err := ruleRow().read("divided", f); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("without %q, with %s: got error %v, want one naming %s", tc.drop, tc.change, err, tc.want)
		}
	}
}

// Where the places are functions, a place is its own function.
func TestVerdict_ofAFunction(t *testing.T) {
	row := &Row{Number: "9.2", Statement: "S.", Ways: Ways{Place: "place", IsFunction: true}}
	r, err := row.read("functions", map[string]any{"place": "a:1", "fileClass": "Source", "reached": false, "testOnly": false})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := row.verdict(r), (Verdict{Status: NoImpact, Reason: NotReached}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
