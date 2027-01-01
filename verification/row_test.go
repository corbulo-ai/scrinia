package verification

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func file(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

const wholeRow = `{"number": "1.3", "statement": "No division by zero.", "lists": ["places"], "place": "place", "functions": ["owner"],
	"needs": [{"name": "the numbers divided", "field": "operands", "is": "empty", "lists": ["places"]}],
	"conditions": [{"text": "the operands are numbers", "field": "open", "is": "given"}],
	"excluded": [{"reason": "never overflows", "field": "overflow", "in": ["Unbounded"]}]}`

func TestLoadRows(t *testing.T) {
	rows, err := loadRows(fstest.MapFS{
		"1.10.json": file(`{"number": "1.10", "statement": "Later.", "lists": ["places"], "place": "place"}`), "1.10.graphql": file("D"),
		"1.3.json": file(wholeRow), "1.3.graphql": file("{ places: ops { total } }"),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []*Row{
		{Number: "1.3", Statement: "No division by zero.", Lists: []string{"places"}, Ways: Ways{Place: "place", Functions: []string{"owner"}}, Document: "{ places: ops { total } }",
			Needs:      []Need{{Name: "the numbers divided", Fact: Fact{Field: "operands", Is: IsEmpty, Lists: []string{"places"}}}},
			Conditions: []Condition{{Text: "the operands are numbers", Fact: Fact{Field: "open", Is: IsGiven}}},
			Excluded:   []Exclusion{{Reason: "never overflows", Fact: Fact{Field: "overflow"}, In: []any{"Unbounded"}}}},
		{Number: "1.10", Statement: "Later.", Lists: []string{"places"}, Ways: Ways{Place: "place"}, Document: "D"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("got %+v, want %+v", rows, want)
	}
}

func TestLoadRows_refuses(t *testing.T) {
	const doc = "{ places: ops { total } }"
	row := func(members string) fstest.MapFS {
		return fstest.MapFS{"1.3.graphql": file(doc),
			"1.3.json": file(`{"number": "1.3", "statement": "S.", "lists": ["places"], "place": "place", "functions": ["owner"]` + members + `}`)}
	}
	for _, tc := range []struct {
		name  string
		files fstest.MapFS
		want  string
	}{
		{"no rows", fstest.MapFS{}, "no rows"},
		{"a document of no row", fstest.MapFS{"1.3.graphql": file(doc)}, "1.3.json"},
		{"a file that is neither", fstest.MapFS{"notes.txt": file("x")}, "notes.txt"},
		{"a number that is not its file's", fstest.MapFS{"1.4.json": file(`{"number": "1.3", "statement": "S."}`)}, "1.3"},
		{"a number of another form", fstest.MapFS{"a.json": file(`{"number": "a", "statement": "S."}`)}, "number"},
		{"a member nobody reads", row(`, "engine": "z3"`), "engine"},
		{"text after the row", fstest.MapFS{"1.3.json": file(`{"number": "1.3", "statement": "S."} {}`)}, "after"},
		{"no document", fstest.MapFS{"1.3.json": file(`{"number": "1.3", "statement": "S.", "lists": ["places"], "place": "place"}`)}, "document"},
		{"two lists", fstest.MapFS{"1.3.graphql": file(doc), "1.3.json": file(`{"number": "1.3", "statement": "S.", "place": "place", "lists": ["a", "b"]}`)}, "one list"},
		{"no statement", fstest.MapFS{"1.3.json": file(`{"number": "1.3"}`)}, "statement"},
		{"a document, and no field of the place", fstest.MapFS{"1.3.graphql": file(doc), "1.3.json": file(`{"number": "1.3", "statement": "S.", "lists": ["places"], "functions": ["owner"]}`)}, "place"},
		{"a merged list the row has not", row(`, "identity": ["owner.name"], "merged": ["other"]`), "other"},
		{"merged rows that share no identity", row(`, "merged": ["places"]`), "identity"},
		{"a function itself that names others", row(`, "isFunction": true`), "isFunction"},
		{"a function way without a name", fstest.MapFS{"1.3.graphql": file(doc), "1.3.json": file(`{"number": "1.3", "statement": "S.", "lists": ["places"], "place": "place", "functions": [""]}`)}, "functions"},
		{"an identity without a name", row(`, "identity": [""]`), "identity"},
		{"a need without a name", row(`, "needs": [{"field": "open", "is": "null"}]`), "need"},
		{"two needs of one name", row(`, "needs": [{"name": "n", "field": "open", "is": "null"}, {"name": "n", "field": "type", "is": "null"}]`), "twice"},
		{"a need without a field", row(`, "needs": [{"name": "n", "is": "null"}]`), "field"},
		{"a need of an unknown test", row(`, "needs": [{"name": "n", "field": "open", "is": "zero"}]`), "zero"},
		{"a document without lists", fstest.MapFS{"1.3.graphql": file(doc), "1.3.json": file(`{"number": "1.3", "statement": "S.", "place": "place"}`)}, "one list"},
		{"a need of a list the row has not", row(`, "needs": [{"name": "n", "field": "open", "is": "null", "lists": ["other"]}]`), "other"},
		{"an exclusion of a list the row has not", row(`, "excluded": [{"reason": "r", "field": "a", "in": ["x"], "lists": ["other"]}]`), "other"},
		{"a need of no field that names one", row(`, "needs": [{"name": "n", "field": "open", "is": "unpublished"}]`), "unpublished"},
		{"a condition without a text", row(`, "conditions": [{"field": "open", "is": "given"}]`), "condition"},
		{"an exclusion of an unknown test", row(`, "excluded": [{"reason": "r", "field": "a", "is": "zero"}]`), "zero"},
		{"an exclusion by a fact and by values", row(`, "excluded": [{"reason": "r", "field": "a", "is": "null", "in": ["x"]}]`), "excluded"},
		{"an exclusion by values of no field", row(`, "excluded": [{"reason": "r", "in": ["x"]}]`), "excluded"},
		{"an exclusion by a fact of no field", row(`, "excluded": [{"reason": "r", "is": "null"}]`), "excluded"},
		{"an exclusion by a fact the graph has not", row(`, "excluded": [{"reason": "r", "is": "unpublished"}]`), "publish"},
		{"an exclusion by a fact, of a list the row has not", row(`, "excluded": [{"reason": "r", "field": "a", "is": "null", "lists": ["other"]}]`), "other"},
		{"an exclusion by values it has and has not", row(`, "excluded": [{"reason": "r", "field": "a", "in": ["x"], "notIn": ["y"]}]`), "excluded"},
		{"an exclusion by none of no values", row(`, "excluded": [{"reason": "r", "field": "a", "notIn": []}]`), "excluded"},
		{"an exclusion by a value that is no single one", row(`, "excluded": [{"reason": "r", "field": "a", "in": [["x"]]}]`), "text"},
		{"an exclusion without a reason", row(`, "excluded": [{"field": "a", "in": ["x"]}]`), "reason"},
		{"an exclusion of no value", row(`, "excluded": [{"reason": "r", "field": "a"}]`), "excluded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := loadRows(tc.files); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got error %v, want one naming %q", err, tc.want)
			}
		})
	}
}
