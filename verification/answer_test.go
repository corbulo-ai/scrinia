package verification

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// object decodes one row of an answer.
func object(t *testing.T, text string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return out
}

// Functions as answers give them.
const (
	live      = `{"name": "f", "language": "L", "fileClass": "Source", "reached": true, "testOnly": false}`
	dead      = `{"name": "f", "language": "L", "fileClass": "Source", "reached": false, "testOnly": false}`
	undecided = `{"name": "f", "language": "L", "fileClass": "Source", "reached": null, "testOnly": null}`
	testCode  = `{"name": "f", "language": "L", "fileClass": "Test", "reached": true, "testOnly": true}`
	forTests  = `{"name": "f", "language": "L", "fileClass": "Source", "reached": true, "testOnly": true}`
	generated = `{"name": "f", "language": "L", "fileClass": "Generated", "reached": true, "testOnly": false}`
)

// ops is a list of operations in the functions of, as Field.writers and SyncObject.events give one.
func ops(complete string, of ...string) string {
	rows := make([]string, len(of))
	for i, f := range of {
		rows[i] = `{"owner": ` + f + `}`
	}
	return `{"total": ` + strconv.Itoa(len(of)) + `, "complete": ` + complete + `, "rows": [` + strings.Join(rows, ", ") + `]}`
}

// A place that is no operation is in several functions, in one it may not have, or in none.
func TestVerdict_ofPlacesInSeveralFunctions(t *testing.T) {
	field := &Row{Number: "9.3", Statement: "S.", Ways: Ways{Place: "place", Identity: []string{"name", "place"}, Functions: []string{"writers.rows.owner", "readers.rows.owner"}}}
	syncObject := &Row{Number: "9.4", Statement: "S.", Ways: Ways{Place: "place", Functions: []string{"events.rows.owner"}}}
	route := &Row{Number: "9.5", Statement: "S.", Ways: Ways{Place: "place", Identity: []string{"method", "path", "place"}, Functions: []string{"handler", "middleware"}}}
	noFunctions := &Row{Number: "9.6", Statement: "S.", Ways: Ways{Place: "place"}}
	aField := func(writers, readers string) string {
		return `{"name": "T.f", "place": "a:1", "writers": ` + writers + `, "readers": ` + readers + `}`
	}
	aSyncObject := func(events string) string { return `{"id": "o", "place": "a:2", "events": ` + events + `}` }
	aRoute := func(handler, middleware string) string {
		return `{"method": "Get", "path": null, "place": "a:3", "handler": ` + handler + `, "middleware": ` + middleware + `}`
	}
	toVerify, notKnown := Verdict{Status: ToVerify}, Verdict{Status: ToVerify, ReachNotKnown: true}
	without := func(reason string) Verdict { return Verdict{Status: NoImpact, Reason: reason} }
	for _, tc := range []struct {
		name  string
		row   *Row
		place string
		want  Verdict
	}{
		{"every function of a field is unreached", field, aField(ops("true", dead), ops("true", dead, dead)), without(NotReached)},
		{"written in unreached code and read in live code", field, aField(ops("true", dead), ops("true", live)), toVerify},
		{"one reader is not decided", field, aField(ops("true", dead), ops("true", undecided)), notKnown},
		{"one reader is not decided, another is reached", field, aField(ops("true", undecided), ops("true", live)), toVerify},
		{"reasons that differ give the first of the rule", field, aField(ops("true", forTests, dead), ops("true", dead)), without(NotReached)},
		{"generated and unreached code", field, aField(ops("true", dead), ops("true", generated)), without(TestOrGenerated)},
		{"nothing writes or reads it", field, aField(ops("true"), ops("true")), toVerify},
		{"a writer may be missing", field, aField(ops("false", dead), ops("true", dead)), notKnown},
		{"a writer may be missing, a reader is reached", field, aField(ops("false", dead), ops("true", live)), toVerify},
		{"no writer is known, one may be missing", field, aField(ops("false"), ops("true")), notKnown},
		{"only tests act on a sync object", syncObject, aSyncObject(ops("true", forTests, forTests)), without(OnlyTests)},
		{"a sync object of test code and of code for tests", syncObject, aSyncObject(ops("true", forTests, testCode)), without(TestOrGenerated)},
		{"a sync object of tests and of live code", syncObject, aSyncObject(ops("true", testCode, live)), toVerify},
		{"a reached test does not decide who reaches the rest", syncObject, aSyncObject(ops("true", testCode, undecided)), notKnown},
		{"a route of live code", route, aRoute(live, `[]`), toVerify},
		{"the handler of a route is not found", route, aRoute("null", `[]`), notKnown},
		{"a route of test code", route, aRoute(testCode, `[`+testCode+`]`), without(TestOrGenerated)},
		{"a row that names no functions", noFunctions, `{"id": "x", "place": "a:4"}`, toVerify},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newPlaces(tc.row)
			if err := s.add("places", object(t, tc.place)); err != nil {
				t.Fatal(err)
			}
			if got := tc.row.verdict(s.order[0].said); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRead_refusesAFunctionListThatMayHideSome(t *testing.T) {
	row := &Row{Number: "9.4", Statement: "S.", Ways: Ways{Place: "place", Functions: []string{"events.rows.owner"}}}
	for _, tc := range []struct{ name, events, want string }{
		{"fewer rows than the list has", `{"total": 2, "complete": true, "rows": [{"owner": ` + dead + `}]}`, "1 of the 2"},
		{"total not asked", `{"complete": true, "rows": [{"owner": ` + dead + `}]}`, "total"},
		{"complete not asked", `{"total": 1, "rows": [{"owner": ` + dead + `}]}`, "complete"},
		{"no functions there", `{"total": 1, "complete": true, "rows": [{"owner": "f"}]}`, "no function"},
	} {
		if _, err := row.read("places", object(t, `{"id": "o", "place": "a:1", "events": `+tc.events+`}`)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got error %v, want one naming %q", tc.name, err, tc.want)
		}
	}
}

// A need or a condition may ask whether a list is complete.
func TestFact_isFalse(t *testing.T) {
	f := Fact{Field: "writers.complete", Is: IsFalse}
	for complete, want := range map[string]bool{"true": false, "false": true} {
		if got, err := f.holds("places", object(t, `{"writers": {"complete": `+complete+`}}`)); err != nil || got != want {
			t.Errorf("complete %s: got %v, %v, want %v", complete, got, err, want)
		}
	}
}

func TestPlaces(t *testing.T) {
	route := func(method, path string) map[string]any {
		return object(t, `{"id": null, "method": `+method+`, "path": `+path+`, "place": null}`)
	}
	row := &Row{Number: "9.5", Statement: "S.", Ways: Ways{Place: "place", Identity: []string{"method", "path", "place"}}}
	s := newPlaces(row)
	for _, p := range []map[string]any{route(`"Get"`, `"/a"`), route(`"Post"`, `"/a"`), route(`"Get"`, `null`)} {
		if err := s.add("routes", p); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.order) != 3 {
		t.Errorf("got %d places, want 3", len(s.order))
	}
	if err := s.add("routes", route(`"Post"`, `"/a"`)); err == nil || !strings.Contains(err.Error(), "two rows of the list routes") {
		t.Errorf("two rows of one list that are one place: got error %v", err)
	}
	if err := s.add("routes", route(`null`, `null`)); err == nil || !strings.Contains(err.Error(), "identity") {
		t.Errorf("a place without an identity: got error %v", err)
	}
	if err := newPlaces(&Row{}).add("routes", object(t, `{"place": "a:1"}`)); err == nil || !strings.Contains(err.Error(), "id") {
		t.Errorf("a place whose id is not asked: got error %v", err)
	}
}

// A loop has a line and no file, its function a file: together they say where it is.
func TestPlaces_lineOfItsOwn(t *testing.T) {
	row := &Row{Ways: Ways{Place: "owner.place", Line: "header.first"}}
	for _, tc := range []struct{ place, line, want string }{
		{`"a.x:3"`, "7", "a.x:7"},
		{`"lib/c@1:2.x:3"`, "7", "lib/c@1:2.x:7"},
		{`"a.x:3"`, "null", "a.x:3"},
		{"null", "7", ""},
	} {
		got, err := row.placeOf(object(t, `{"owner": {"place": `+tc.place+`}, "header": {"first": `+tc.line+`}}`))
		if err != nil || got != tc.want {
			t.Errorf("line %s of %s: got %q, %v, want %q", tc.line, tc.place, got, err, tc.want)
		}
	}
	if _, err := row.placeOf(object(t, `{"owner": {"place": "a.x:3"}, "header": {"first": "7"}}`)); err == nil || !strings.Contains(err.Error(), "header.first") {
		t.Errorf("a line that is a text: got error %v", err)
	}
}
