package verification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// service answers operations from memory, as a GraphQL service with pages of size rows would.
type service struct {
	size    int
	lists   map[string][]string // by operation: its rows, as JSON
	totals  map[string]int      // by operation: a total that is not the number of its rows
	answers map[string]string   // by operation: the whole answer
	started *atomic.Int32       // the operations asked
	before  func(ctx context.Context, operation string) error
}

func (s service) asker(string) (Ask, error) { return s.ask, nil }

func (s service) ask(ctx context.Context, _, operation string, variables []byte) ([]byte, error) {
	if s.started != nil {
		s.started.Add(1)
	}
	if s.before != nil {
		if err := s.before(ctx, operation); err != nil {
			return nil, err
		}
	}
	if a, ok := s.answers[operation]; ok {
		return []byte(a), nil
	}
	rows, ok := s.lists[operation]
	if !ok {
		return nil, fmt.Errorf("no operation %s", operation)
	}
	total, ok := s.totals[operation]
	if !ok {
		total = len(rows)
	}
	var given struct{ After string }
	if err := json.Unmarshal(variables, &given); err != nil {
		return nil, err
	}
	after, err := strconv.Atoi(given.After)
	if err != nil {
		return nil, err
	}
	rows = rows[min(after, len(rows)):min(after+s.size, len(rows))]
	return fmt.Appendf(nil, `{"data": {"ops": {"total": %d, "complete": false, "gaps": [{"kind": "Parse"}], "rows": [%s]}}}`,
		total, strings.Join(rows, ",")), nil
}

func op(id int, owner, overflow string) string {
	return fmt.Sprintf(`{"id": "%d", "place": "a:%d", "size": %s, "owner": %s}`, id, id, overflow, owner)
}

func ofLanguage(function, language string) string {
	return strings.Replace(function, `"language": "L"`, `"language": "`+language+`"`, 1)
}

// mapRow is a row with one of each: a need, a condition and an exclusion.
func mapRow() *Row {
	return &Row{Number: "9.1", Statement: "S.", Ways: Ways{Place: "place", Functions: []string{"owner"}}, Lists: []string{"added"}, Document: "D",
		Needs:      []Need{{Name: "the language", Fact: Fact{Field: "owner.language", Is: IsNull}}},
		Conditions: []Condition{{Text: "the size holds", Fact: Fact{Field: "size", Is: IsNull}}},
		Excluded:   []Exclusion{{Reason: "never", Fact: Fact{Field: "owner.language"}, In: []any{"M"}}},
	}
}

func mapService() service {
	return service{size: 2, answers: map[string]string{}, lists: map[string][]string{
		"added": {op(1, live, "1"), op(2, dead, "1"), op(3, ofLanguage(live, "M"), "1"), op(4, strings.Replace(live, `"L"`, "null", 1), "1"),
			op(5, undecided, "null"), op(6, testCode, "1"), op(7, live, "null")}}}
}

func limits(t *testing.T, width int) *capacity.Limits {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	if err != nil {
		t.Fatal(err)
	}
	return lim
}

func TestMap(t *testing.T) {
	got, err := readRowMap(context.Background(), limits(t, 1), mapRow(), mapService().asker)
	if err != nil {
		t.Fatal(err)
	}
	wantCounts := Counts{Places: 7, ToVerify: 3, Gaps: []Count{{"the language", 1}},
		NoImpact: []Count{{TestOrGenerated, 1}, {NotReached, 1}, {OnlyTests, 0}}, Excluded: []Count{{"never", 1}}}
	if !reflect.DeepEqual(got.Counts, wantCounts) {
		t.Errorf("counts\n got %+v\nwant %+v", got.Counts, wantCounts)
	}
	if want := []List{{Name: "added", Total: 7, Gaps: []any{map[string]any{"kind": "Parse"}}}}; !reflect.DeepEqual(got.Lists, want) {
		t.Errorf("got the lists %+v, want %+v", got.Lists, want)
	}
	if want := (Place{Place: "a:5", Functions: []string{"f"}, Lists: []string{"added"},
		Verdict: Verdict{Status: ToVerify, RestsOn: []string{"the size holds"}, ReachNotKnown: true}}); !reflect.DeepEqual(got.Places[4], want) {
		t.Errorf("got the place %+v, want %+v", got.Places[4], want)
	}
}

// The comparisons of one field are one place, which is what they say together; one of a field the graph does not know is
// a place of its own.
func TestMap_mergedRows(t *testing.T) {
	compare := func(id, field, literal string) string {
		return `{"id": "` + id + `", "place": "a:` + id + `", "literal": ` + literal + `, "field": ` + field + `}`
	}
	const state, name, notKnown = `{"name": "state", "place": "s:1"}`, `{"name": "name", "place": "s:1"}`, `{"name": "state", "place": null}`
	s := service{size: 2, lists: map[string][]string{
		"literal": {compare("1", state, `"0"`), compare("2", state, "null"), compare("3", state, `"1"`), compare("4", name, "null"), compare("5", notKnown, `"0"`), compare("6", notKnown, `"0"`), compare("7", "null", `"0"`)},
	}}
	row := &Row{Number: "9.7", Statement: "S.", Lists: []string{"literal"}, Merged: []string{"literal"}, Ways: Ways{Identity: []string{"field.name", "field.place"}, Place: "field.place", PlaceElse: "place"},
		Document: "D", Needs: []Need{{Name: "which field it is", Fact: Fact{Field: "field.place", Is: IsNull}}},
		Excluded: []Exclusion{{Reason: "no stated value", Fact: Fact{Field: "literal", Is: IsNull}}}}
	got, err := readRowMap(context.Background(), limits(t, 1), row, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	unknownField := Verdict{Status: Gap, Missing: []string{"which field it is"}}
	want := []Place{
		{Place: "s:1", Lists: []string{"literal"}, Verdict: Verdict{Status: ToVerify}},
		{Place: "s:1", Lists: []string{"literal"}, Verdict: Verdict{Status: Excluded, Reason: "no stated value"}},
		{Place: "a:5", Lists: []string{"literal"}, Verdict: unknownField},
		{Place: "a:6", Lists: []string{"literal"}, Verdict: unknownField},
		{Place: "a:7", Lists: []string{"literal"}, Verdict: unknownField},
	}
	if !reflect.DeepEqual(got.Places, want) {
		t.Errorf("got the places\n%+v\nwant\n%+v", got.Places, want)
	}
	if got.Merged != 2 || !reflect.DeepEqual(got.ids[0], []string{"1", "2", "3"}) {
		t.Errorf("got %d merged and the rows %v of the first, want 2 and all three", got.Merged, got.ids[0])
	}
	row.Merged = nil
	if _, err := readRowMap(context.Background(), limits(t, 1), row, s.asker); err == nil || !strings.Contains(err.Error(), "two rows of the list literal") {
		t.Errorf("rows of a list the row does not merge: got error %v", err)
	}
}

// A place of several rows rests on what any of them rests on, in whatever order they come.
func TestMap_mergedRowsRestOnWhatAnyRestsOn(t *testing.T) {
	row := &Row{Number: "9.9", Statement: "S.", Lists: []string{"failing"}, Merged: []string{"failing"}, Ways: Ways{Identity: []string{"field"}, Place: "field"},
		Document: "D", Conditions: []Condition{{Text: "the size holds", Fact: Fact{Field: "size", Is: IsNull}}, {Text: "only what is seen here", Fact: Fact{Is: IsUnpublished}}}}
	known, unknown := `{"id": "1", "field": "a:1", "size": "1"}`, `{"id": "2", "field": "a:1", "size": null}`
	for _, tc := range []struct{ list, rests []string }{
		{[]string{known, unknown}, []string{"the size holds", "only what is seen here"}},
		{[]string{unknown, known}, []string{"the size holds", "only what is seen here"}},
		{[]string{known}, []string{"only what is seen here"}},
	} {
		s := service{size: 2, lists: map[string][]string{"failing": tc.list}}
		got, err := readRowMap(context.Background(), limits(t, 1), row, s.asker)
		if err != nil {
			t.Fatal(err)
		}
		if want := []Place{{Place: "a:1", Lists: []string{"failing"}, Verdict: Verdict{Status: ToVerify, RestsOn: tc.rests}}}; !reflect.DeepEqual(got.Places, want) {
			t.Errorf("of the rows %v: got %+v, want %+v", tc.list, got.Places, want)
		}
	}
}

// Comparisons of one field stand in several functions: what decides is all of them together, in any order.
func TestMap_mergedRowsOfSeveralFunctions(t *testing.T) {
	named := func(function, name string) string {
		return strings.Replace(function, `"name": "f"`, `"name": "`+name+`"`, 1)
	}
	compare := func(id int, field, owner string) string {
		return fmt.Sprintf(`{"id": "%d", "place": "a:%d", "field": "%s", "owner": %s}`, id, id, field, owner)
	}
	rows := []string{
		compare(1, "everywhere", named(testCode, "test")), compare(2, "everywhere", named(live, "live")), compare(3, "everywhere", named(dead, "dead")), compare(4, "everywhere", named(live, "live")),
		compare(5, "tests", named(testCode, "test")), compare(6, "tests", named(forTests, "helper")),
		compare(7, "undecided", named(dead, "dead")), compare(8, "undecided", ofLanguage(named(undecided, "open"), "M")),
		compare(9, "dead", named(dead, "dead")), compare(10, "dead", named(dead, "other")),
	}
	want := map[string]Place{
		"everywhere": {Functions: []string{"dead", "live", "test"}, Verdict: Verdict{Status: ToVerify}},
		"tests":      {Functions: []string{"helper", "test"}, Verdict: Verdict{Status: NoImpact, Reason: TestOrGenerated}},
		"undecided":  {Functions: []string{"dead", "open"}, Verdict: Verdict{Status: ToVerify, ReachNotKnown: true}},
		"dead":       {Functions: []string{"dead", "other"}, Verdict: Verdict{Status: NoImpact, Reason: NotReached}},
	}
	row := &Row{Number: "9.8", Statement: "S.", Lists: []string{"compared"}, Merged: []string{"compared"}, Ways: Ways{Identity: []string{"field"}, Place: "field", Functions: []string{"owner"}},
		Document: "D"}
	backwards := slices.Clone(rows)
	slices.Reverse(backwards)
	for name, list := range map[string][]string{"in order": rows, "backwards": backwards} {
		s := service{size: 3, lists: map[string][]string{"compared": list}}
		m, err := readRowMap(context.Background(), limits(t, 1), row, s.asker)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(m.Places) != len(want) {
			t.Errorf("%s: got %d places, want %d", name, len(m.Places), len(want))
		}
		for _, p := range m.Places {
			slices.Sort(p.Functions)
			if w := want[p.Place]; !reflect.DeepEqual(p.Functions, w.Functions) || !reflect.DeepEqual(p.Verdict, w.Verdict) {
				t.Errorf("%s: %s: got %v %+v, want %v %+v", name, p.Place, p.Functions, p.Verdict, w.Functions, w.Verdict)
			}
		}
	}
}

// A list whose rows are not what the graph counts is an error, never a map of the rows that came.
func TestMap_refusesNumbersThatDoNotAddUp(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(s *service)
	}{
		{"fewer rows than the total", "counts 9 rows and gives 7", func(s *service) { s.totals = map[string]int{"added": 9} }},
		{"more rows than the total", "counts 3 rows and gives 4", func(s *service) { s.totals = map[string]int{"added": 3} }},
		{"one place twice in a list", "two rows of the list added", func(s *service) { s.lists["added"][4] = op(1, live, "1") }},
		{"a field answered with an error", "too large", func(s *service) {
			s.answers["added"] = `{"data": {"ops": null}, "errors": [{"message": "too large"}]}`
		}},
		{"no list", "no list", func(s *service) { s.answers["added"] = `{"data": {"ops": 4}}` }},
		{"two lists of one operation", "2 fields", func(s *service) { s.answers["added"] = `{"data": {"a": {}, "b": {}}}` }},
		{"complete not asked", "complete", func(s *service) { s.answers["added"] = `{"data": {"ops": {"total": 0, "gaps": [], "rows": []}}}` }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mapService()
			tc.change(&s)
			_, err := readRowMap(context.Background(), limits(t, 1), mapRow(), s.asker)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "row 9.1") {
				t.Errorf("got error %v, want one of row 9.1 naming %q", err, tc.want)
			}
		})
	}
}

// The last sum of a row is over what it counted, not over what it read.
func TestBalance(t *testing.T) {
	m := RowMap{Merged: 1, Counts: Counts{Places: 4, ToVerify: 2, Gaps: []Count{{"n", 1}}, Excluded: []Count{{"x", 1}}}}
	if err := m.balance(5); err != nil {
		t.Error(err)
	}
	if err := m.balance(6); err == nil {
		t.Error("a row of the graph that has no place is not reported")
	}
	m.Counts.ToVerify = 1
	if err := m.balance(5); err == nil {
		t.Error("a place that has no status is not reported")
	}
}

func TestMap_stopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := mapService()
	s.started = &atomic.Int32{}
	s.before = func(ctx context.Context, _ string) error {
		if s.started.Load() < 2 {
			return nil // the first page
		}
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	if _, err := readRowMap(ctx, limits(t, 1), mapRow(), s.asker); !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want the cancellation", err)
	}
	if n := s.started.Load(); n != 2 {
		t.Errorf("%d pages were asked, want none after the cancellation", n)
	}
}

func TestMap_aPanicIsAnError(t *testing.T) {
	s := mapService()
	s.before = func(context.Context, string) error { panic("broken") }
	_, err := readRowMap(context.Background(), limits(t, 1), mapRow(), s.asker)
	var p *capacity.PanicError
	if !errors.As(err, &p) {
		t.Errorf("got error %v, want the panic", err)
	}
}

// The gaps of a list are told by kind and reason, those of one together; a large number has its thousands apart.
func TestCompleteness(t *testing.T) {
	gap := func(kind, reason any) any { return map[string]any{"kind": kind, "reason": reason} }
	for want, l := range map[string]List{
		"complete": {Complete: true},
		"not complete: Parse Broken (2), Open (1)": {Gaps: []any{gap("Parse", "Broken"), gap("Parse", "Broken"), map[string]any{"kind": "Open"}}},
		"not complete: a gap of no kind (1)":       {Gaps: []any{gap(nil, nil)}},
		"not complete, no gap given":               {},
	} {
		if got := completeness(l); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	for n, want := range map[int]string{999: "999", 1234: "1,234", 1000000: "1,000,000", 1002003: "1,002,003"} {
		if got := grouped(n); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
