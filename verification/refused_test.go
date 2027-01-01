package verification

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// refusedRow is a row that reads a member of each kind there is.
func refusedRow() *Row {
	return &Row{Number: "9.1", Statement: "S.", Document: "D", Lists: []string{"tests"},
		Ways:       Ways{Place: "place", Line: "line", Identity: []string{"name", "id"}, Functions: []string{"owner", "readers.rows.owner"}},
		Excluded:   []Exclusion{{Reason: "no field", Fact: Fact{Field: "field", Is: IsNull}}, {Reason: "of text", Fact: Fact{Field: "type"}, In: []any{"String"}}},
		Needs:      []Need{{Name: "a write", Fact: Fact{Field: "writers.rows.id", Is: IsEmpty}}},
		Conditions: []Condition{{Text: "all writes are known", Fact: Fact{Field: "open", Is: IsGiven}}},
	}
}

const refusal = "its writers are not held"

// refusing is a service whose list "tests" is one row, that of refusedRow with the members of change in place of its
// own; each of paths, ways from the answer's data, is answered null with an error beside it.
func refusing(t *testing.T, change, code string, paths ...string) service {
	t.Helper()
	row := object(t, `{"id": "1", "place": "a:7", "line": 9, "name": "n", "language": "L", "field": "f", "type": "Int", "open": null,
		"owner": `+live+`, "readers": {"total": 1, "complete": true, "gaps": [], "rows": [{"owner": `+live+`}]},
		"writers": {"total": 1, "complete": true, "gaps": [], "rows": [{"id": "2"}]},
		"unread": 1}`)
	for name, v := range object(t, change) {
		row[name] = v
	}
	s := service{answers: map[string]string{}}
	for operation, data := range map[string]map[string]any{
		"tests": {"ops": map[string]any{"total": 1.0, "complete": true, "gaps": []any{}, "rows": []any{row}}},
	} {
		var errs []map[string]any
		for _, way := range paths {
			var path []any
			if err := json.Unmarshal([]byte(way), &path); err != nil {
				t.Fatalf("%s: %v", way, err)
			}
			root, _ := path[0].(string)
			if _, has := data[root]; !has {
				continue
			}
			switch of := at(data, path[:len(path)-1]).(type) {
			case map[string]any:
				of[path[len(path)-1].(string)] = nil
			case []any:
				of[int(path[len(path)-1].(float64))] = nil
			}
			e := map[string]any{"message": refusal, "path": path}
			if code != "" {
				e["extensions"] = map[string]any{"code": code}
			}
			errs = append(errs, e)
		}
		text, err := json.Marshal(map[string]any{"data": data, "errors": errs})
		if err != nil {
			t.Fatal(err)
		}
		s.answers[operation] = string(text)
	}
	return s
}

func readRefusing(t *testing.T, row *Row, s service) (*RowMap, error) {
	t.Helper()
	return readRowMap(context.Background(), limits(t, 1), row, s.asker)
}

// Whatever reads a refused fact fails the map, with what the graph said and of which place: a refusal is no null.
func TestMap_aRefusedFactThatIsReadFails(t *testing.T) {
	for _, tc := range []struct {
		reader, path string
		change       func(r *Row)
	}{
		{"place", `["ops", "rows", 0, "place"]`, nil},
		{"the other place", `["ops", "rows", 0, "unread"]`, func(r *Row) { r.Place, r.PlaceElse = "open", "unread" }},
		{"line", `["ops", "rows", 0, "line"]`, nil},
		{"identity", `["ops", "rows", 0, "name"]`, nil},
		{"identity of a merged list", `["ops", "rows", 0, "name"]`, func(r *Row) { r.Merged = r.Lists }},
		{"identity by the id", `["ops", "rows", 0, "id"]`, func(r *Row) { r.Identity = nil }},
		{"function", `["ops", "rows", 0, "owner"]`, nil},
		{"function through a list", `["ops", "rows", 0, "readers", "rows", 0, "owner"]`, nil},
		{"list of functions", `["ops", "rows", 0, "readers"]`, nil},
		{"what a function says of its reach", `["ops", "rows", 0, "owner", "reached"]`, nil},
		{"a function's name", `["ops", "rows", 0, "owner", "name"]`, nil},
		{"need", `["ops", "rows", 0, "writers"]`, nil},
		{"condition", `["ops", "rows", 0, "open"]`, nil},
		{"exclusion by a fact", `["ops", "rows", 0, "field"]`, nil},
		{"exclusion by a value", `["ops", "rows", 0, "type"]`, nil},
	} {
		t.Run(tc.reader, func(t *testing.T) {
			row := refusedRow()
			if tc.change != nil {
				tc.change(row)
			}
			whole := refusing(t, `{}`, "")
			if _, err := readRefusing(t, row, whole); err != nil {
				t.Fatalf("with nothing refused: %v", err)
			}
			s := refusing(t, `{}`, "", tc.path)
			_, err := readRefusing(t, row, s)
			where := "a:9"
			if strings.HasSuffix(tc.reader, "place") {
				where = "row 0 of a page of" // it has no place, or that is refused
			}
			if tc.reader == "line" {
				where = "a:7" // what its place says of it alone
			}
			if err == nil || !strings.Contains(err.Error(), refusal) || !strings.Contains(err.Error(), where) {
				t.Errorf("got the error %v, want one with %q and %q", err, refusal, where)
			}
		})
	}
}

// What nothing reads changes nothing of the map and is counted. The first exclusion that holds decides: what the row's
// other exclusions, needs and conditions would read of that place is not read.
func TestMap_aRefusedFactThatIsNotRead(t *testing.T) {
	const unread, writers, kind, open = `["ops", "rows", 0, "unread"]`, `["ops", "rows", 0, "writers"]`, `["ops", "rows", 0, "type"]`, `["ops", "rows", 0, "open"]`
	for _, tc := range []struct {
		name, change string
		paths        []string
		want         Verdict
		first        string
	}{
		{"no rule reads it", `{}`, []string{unread}, Verdict{Status: ToVerify}, "unread"},
		{"the first exclusion holds", `{"field": null}`, []string{writers, kind, open}, Verdict{Status: Excluded, Reason: "no field"}, "writers"},
		{"a later exclusion holds", `{"type": "String"}`, []string{writers, open}, Verdict{Status: Excluded, Reason: "of text"}, "writers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			whole, err := readRefusing(t, refusedRow(), refusing(t, tc.change, ""))
			if err != nil {
				t.Fatal(err)
			}
			got, err := readRefusing(t, refusedRow(), refusing(t, tc.change, "", tc.paths...))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Places[0].Verdict, tc.want) {
				t.Errorf("got %+v, want %+v", got.Places[0].Verdict, tc.want)
			}
			if want := (Refusals{Count: len(tc.paths), Example: "the graph did not answer " + tc.first + " of a:9: " + refusal}); got.Refused != want {
				t.Errorf("got %+v, want %+v", got.Refused, want)
			}
			if got.Refused = whole.Refused; whole.Refused != (Refusals{}) || !reflect.DeepEqual(got.Counts, whole.Counts) || !reflect.DeepEqual(got.Places, whole.Places) {
				t.Errorf("the map is\n%+v\nand with nothing refused\n%+v", got, whole)
			}
		})
	}
}

// What is asked of a function of which the graph holds the name alone is no loss where nothing reads it, and is not counted; whatever reads it has
// no answer, as of any other refused fact.
func TestMap_aFunctionHeldByItsNameAlone(t *testing.T) {
	const unread, open = `["ops", "rows", 0, "unread"]`, `["ops", "rows", 0, "open"]`
	s := refusing(t, `{}`, "", unread)
	one := refusing(t, `{"other": 1}`, "", unread, `["ops", "rows", 0, "other"]`)
	one.answers["tests"] = strings.Replace(one.answers["tests"], `"message"`, `"extensions":{"code":"`+nameOnly+`"},"message"`, 1)
	for name, c := range map[string]struct {
		s     service
		count int
	}{"one of each sort": {one, 1}, "a refusal alone": {s, 1}, "a name alone": {refusing(t, `{}`, nameOnly, unread), 0}} {
		got, err := readRefusing(t, refusedRow(), c.s)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Refused.Count != c.count || c.count == 0 && got.Refused.Example != "" {
			t.Errorf("%s: got %+v, want %d", name, got.Refused, c.count)
		}
	}
	if _, err := readRefusing(t, refusedRow(), refusing(t, `{}`, nameOnly, open)); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Errorf("one that a condition reads: got the error %v, want one with %q", err, refusal)
	}
}

// Every other error fails the map, whether or not something would read what it nulled.
func TestMap_anErrorThatIsNoRefusalOfAMember(t *testing.T) {
	const unread = `["ops", "rows", 0, "unread"]`
	for _, tc := range []struct{ name, code, path string }{
		{"stopped at the time bound", "stopped", unread},
		{"a broken stored fact", "defect", unread},
		{"a page that ended", "page_ended", unread},
		{"a code not known here", "other", unread},
		{"the list", "", `["ops"]`},
		{"its total", "", `["ops", "total"]`},
		{"whether it is complete", "", `["ops", "complete"]`},
		{"its gaps", "", `["ops", "gaps"]`},
		{"its rows", "", `["ops", "rows"]`},
		{"a row", "", `["ops", "rows", 0]`},
		{"the total of a list of the row", "", `["ops", "rows", 0, "writers", "total"]`},
		{"whether a list of the row is complete", "", `["ops", "rows", 0, "writers", "complete"]`},
		{"the gaps of a list of the row", "", `["ops", "rows", 0, "writers", "gaps"]`},
		{"the rows of a list of the row", "", `["ops", "rows", 0, "writers", "rows"]`},
		{"a member of a list", "", `["ops", "rows", 0, "readers", "rows", 0]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// the first exclusion holds, so nothing reads the writers
			if _, err := readRefusing(t, refusedRow(), refusing(t, `{"field": null}`, tc.code, tc.path)); err == nil || !strings.Contains(err.Error(), refusal) {
				t.Errorf("got the error %v, want one with %q", err, refusal)
			}
		})
	}
	for _, path := range []string{`null`, `[]`, `["ops", "rows", 4, "unread"]`, `["ops", "rows", 0, "absent"]`, `["ops", "rows", 0, "name"]`} {
		t.Run("a path to nothing that is null: "+path, func(t *testing.T) {
			s := refusing(t, `{}`, "")
			s.answers["tests"] = strings.Replace(s.answers["tests"], `"errors":null`, fmt.Sprintf(`"errors":[{"message":%q,"path":%s}]`, refusal, path), 1)
			if _, err := readRefusing(t, refusedRow(), s); err == nil || !strings.Contains(err.Error(), refusal) {
				t.Errorf("got the error %v, want one with %q", err, refusal)
			}
		})
	}
}
