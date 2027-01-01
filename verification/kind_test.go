package verification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

const twoSentences = "A thing is given back, once.\nA thing is givenaway never.\n"

// oneKind is the files of the kind k with the given members beside those that every kind has.
func oneKind(members string) fstest.MapFS {
	return fstest.MapFS{
		"groups.json": {Data: []byte(`[{"name": "G", "kinds": ["k"]}]`)},
		"code.json": {Data: []byte(`{"leftOut": [{"reason": "tests", "classes": ["Test", "Generated"]}, {"reason": "libraries", "classes": ["Vendored"]}],
			"apart": ["Vendored", "Config"]}`)},
		"sentences.txt": {Data: []byte(twoSentences)},
		"k.graphql":     {Data: []byte("D")},
		"k.json":        {Data: []byte(`{"title": "T", "asked": ["A thing is given"], "search": ["Look for it."], "effects": ["E"], ` + members + `}`)},
	}
}

func oneFile(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

const opened = `"lists": ["opened"], "named": "name", "place": "place", "functions": ["owner"]`

// Every sentence is asked: of the candidates of a kind, or of the whole program.
func TestKinds_areWhole(t *testing.T) {
	kinds, err := kindsIn(kindFiles)
	if err != nil {
		t.Fatal(err)
	}
	asked := map[string]bool{}
	for _, g := range kinds.groups {
		for _, k := range g.kinds {
			for _, s := range k.Sentences {
				asked[s] = true
			}
		}
	}
	for _, s := range kinds.searched {
		if asked[s.Asked] {
			t.Errorf("a kind asks it, and it stands among what has none: %s", s.Asked)
		}
		asked[s.Asked] = true
	}
	text, err := kindFiles.ReadFile("kinds/sentences.txt")
	if err != nil {
		t.Fatal(err)
	}
	for s := range strings.Lines(string(text)) {
		if s = strings.TrimSpace(s); !asked[s] {
			t.Errorf("nothing asks it: %s", s)
		}
	}
}

func TestLoadKinds(t *testing.T) {
	kinds, err := loadKinds(oneKind(opened))
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds.groups[0].kinds[0].Sentences; !slices.Equal(got, []string{"A thing is given back, once."}) {
		t.Errorf("it asks %q", got)
	}
	for _, tc := range []struct {
		want   string
		change func(fs fstest.MapFS)
	}{
		{"0 sentences begin", func(fs fstest.MapFS) { fs["sentences.txt"].Data = []byte("Other.") }},
		{"2 sentences begin", func(fs fstest.MapFS) { fs["sentences.txt"].Data = []byte(twoSentences + "A thing is given.") }},
		{"no group has the kind", func(fs fstest.MapFS) { fs["groups.json"].Data = []byte(`[]`) }},
		{"has no file or stands twice", func(fs fstest.MapFS) { fs["groups.json"].Data = []byte(`[{"name": "G", "kinds": ["k", "k"]}]`) }},
		{"no part of a kind", func(fs fstest.MapFS) { fs["k.txt"] = &fstest.MapFile{} }},
		{"says what to look for", func(fs fstest.MapFS) {
			fs["searched.json"] = &fstest.MapFile{Data: []byte(`[{"asked": "A thing is given"}]`)}
		}},
		{"0 sentences begin", func(fs fstest.MapFS) {
			fs["searched.json"] = &fstest.MapFile{Data: []byte(`[{"asked": "Other", "search": "Look."}]`)}
		}},
		{"what code is not the application's own", func(fs fstest.MapFS) { delete(fs, "code.json") }},
		{"has no other.json", func(fs fstest.MapFS) { fs["other.graphql"] = &fstest.MapFile{} }},
		{"has a document where it has lists", func(fs fstest.MapFS) { delete(fs, "k.graphql") }},
	} {
		files := oneKind(opened)
		tc.change(files)
		if _, err := loadKinds(files); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("got error %v, want %q", err, tc.want)
		}
	}
	for members, want := range map[string]string{
		opened + `, "search": []`:                                                        "what to look for",
		opened + `, "unread": 1`:                                                         "unread",
		`"lists": ["opened"], "place": "place"`:                                          "the name of a candidate",
		opened + `, "identity": ["id"]`:                                                  "no other identity",
		opened + `, "byList": {"other": {"named": "id"}}`:                                "no list of the kind",
		opened + `, "byList": {"opened": {}}`:                                            "no way of its own",
		opened + `, "behind": [{"field": "a", "is": "null"}]`:                            "it has a text",
		opened + `, "behind": [{"text": "t"}]`:                                           "rests on a fact",
		opened + `, "unknown": [{"text": "t"}]`:                                          "a fact the graph has a field for",
		opened + `, "excluded": [{"field": "a", "is": "null"}]`:                          "it has a reason",
		`"lists": ["opened", "opened"], "named": "a"`:                                    "stands twice",
		opened + `, "rest": true`:                                                        "what is left of the code are functions",
		opened + `, "order": {"text": "t", "by": [{"count": "c", "number": "n"}]}`:       "or a number",
		opened + `, "isFunction": true`:                                                  "is a function itself",
		opened + `, "behind": [{"text": "t", "field": "a", "is": "null", "place": "b"}]`: "the name of a candidate",
		opened + `, "counts": {"c": {"members": {"opened": "a"}}}, "behind": [{"text": "t", "count": "c", "distinct": ["b"]}]`: "never fewer than none",
		opened + `, "counts": {"c": {"members": {"opened": "a"}}}, "behind": [{"text": "t", "count": "c", "fewer": 1}]`:        "two are one",
		opened + `, "behind": [{"text": "t", "count": "c", "field": "b", "is": "null"}]`:                                       "a fact, or a count",
		opened + `, "behind": [{"text": "t", "count": "c", "distinct": ["b"], "fewer": 1}]`:                                    "has no count",
		opened + `, "counts": {"c": {}}`:                                                                     "which members",
		opened + `, "counts": {"c": {"members": {"other": "a"}}}`:                                            "no list",
		opened + `, "order": {"text": "t", "by": [{"count": "c", "distinct": ["b"]}]}`:                       "the order has",
		opened + `, "order": {"text": "t"}`:                                                                  "says by what",
		opened + `, "behind": [{"text": "t", "field": "b", "is": "null", "fewer": 1}]`:                       "and not what",
		opened + `, "behind": [{"text": "t", "throughout": true, "field": "a", "is": "null", "named": "b"}]`: "ways of its own",
	} {
		if _, err := loadKinds(oneKind(members)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got error %v, want %q", members, err, want)
		}
	}
}

// fn is a function of the application, in the file with the language.
func fn(name, place, more string) string {
	of := map[string]any{"name": name, "place": place, "language": "L", "fileClass": "Source", "reached": true, "testOnly": false}
	maps.Copy(of, fromJSON(more))
	text, _ := json.Marshal(of)
	return string(text)
}

func fromJSON(text string) map[string]any {
	out := map[string]any{}
	_ = json.Unmarshal([]byte("{"+text+"}"), &out)
	return out
}

func thing(name, place, more string) string {
	return fmt.Sprintf(`{"name": %q, "place": %q %s}`, name, place, more)
}

// twoKinds are the kinds a and b, whose lists are named as they are.
func twoKinds(t *testing.T, a, b string) *kindSet {
	t.Helper()
	files := oneKind(a)
	files["other.graphql"] = &fstest.MapFile{Data: []byte("D")}
	files["other.json"] = &fstest.MapFile{Data: []byte(`{"title": "U", "asked": ["A thing is given"], "search": ["Look for that."], ` + b + `}`)}
	files["groups.json"].Data = []byte(`[{"name": "G", "kinds": ["k"]}, {"name": "H", "kinds": ["other"]}]`)
	kinds, err := loadKinds(files)
	if err != nil {
		t.Fatal(err)
	}
	return kinds
}

// kindService answers for the files a.x and b.x of the application, l.x of a library and t.x of its tests. The graph looks
// for E in the language L alone.
func kindService(lists map[string][]string) service {
	lists["files"] = []string{`{"path": "src/a.x", "class": "Source", "language": "L"}`, `{"path": "src/b.x", "class": "Source", "language": "M"}`,
		`{"path": "@lib/l.x", "class": "Vendored", "language": "L"}`, `{"path": "src/t.x", "class": "Test", "language": "L"}`}
	return service{size: 2, lists: lists, answers: map[string]string{"looked": `{"data": {"overview": {
		"languages": [{"key": "N", "count": 1}, {"key": "L", "count": 7}, {"key": "M", "count": 3}],
		"effectCoverage": [{"language": "L", "recorded": true, "effects": ["E"], "eventsRecorded": true, "events": []},
			{"language": "M", "recorded": true, "effects": ["F"], "eventsRecorded": true, "events": []},
			{"language": "N", "recorded": false, "effects": [], "eventsRecorded": false, "events": []}]}}}`}}
}

func readOne(t *testing.T, members string, s service) *KindRead {
	t.Helper()
	kinds, err := loadKinds(oneKind(members))
	if err != nil {
		t.Fatal(err)
	}
	m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	return m.Groups[0].Kinds[0]
}

// lines are the candidates in short: name, place, the other places, why behind, what is not known, whether reached.
func lines(k *KindRead) []string {
	var out []string
	for _, c := range k.Candidates {
		line := strings.Join(slices.DeleteFunc(append([]string{c.Name, c.Place, strings.Join(c.At, ","), c.Behind, string(c.Reached)}, c.Unknown...),
			func(s string) bool { return s == "" }), " | ")
		for _, f := range c.Functions {
			line += " <" + f.Name + ">"
		}
		out = append(out, line)
	}
	return out
}

func wantLines(t *testing.T, k *KindRead, want ...string) {
	t.Helper()
	if got := lines(k); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Each function is shown at the first candidate it belongs to in the order of the map, and is named with that place at
// every other: none is lost. A kind read alone has the same candidates and says nothing of where a function is shown.
func TestReadKinds_aFunctionIsShownOnce(t *testing.T) {
	kinds := twoKinds(t, opened, `"lists": ["closed"], "named": "name", "place": "place", "functions": ["owner"]`)
	f, g, h := fn("f", "src/a.x:1", ""), fn("g", "src/a.x:20", ""), fn("h", "src/b.x:1", "")
	s := kindService(map[string][]string{
		"opened": {thing("y", "src/a.x:9", `, "owner": `+g), thing("x", "src/a.x:2", `, "owner": `+f), thing("x", "src/a.x:2", `, "owner": `+g)},
		"closed": {thing("z", "src/b.x:3", `, "owner": `+f), thing("w", "src/b.x:4", `, "owner": `+h)},
	})
	m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range m.Groups {
		for _, c := range g.Kinds[0].Candidates {
			for _, f := range c.Functions {
				got = append(got, c.Name+" "+f.Name+" "+f.ShownAt)
			}
		}
	}
	if want := []string{"x f ", "x g ", "y g k src/a.x:2", "z f k src/a.x:2", "w h "}; !slices.Equal(got, want) {
		t.Errorf("the functions are shown as %q, want %q", got, want)
	}
	for i, name := range []string{"k", "other"} {
		alone, err := readKind(t.Context(), limits(t, 1), Reading{}, kinds, name, "", s.asker)
		if err != nil {
			t.Fatal(err)
		}
		whole := m.Groups[i].Kinds[0]
		wantLines(t, alone.Groups[0].Kinds[0], lines(whole)...)
		for _, c := range alone.Groups[0].Kinds[0].Candidates {
			for _, f := range c.Functions {
				if f.ShownAt != "" {
					t.Errorf("%s alone says that %s is shown at %s", name, f.Name, f.ShownAt)
				}
			}
		}
		if text := alone.Text(); !strings.Contains(text, "the whole map says at which candidate each function is shown") {
			t.Errorf("%s alone does not say where to look for that:\n%s", name, text)
		}
	}
}

// Code of tests and of libraries is no candidate, and how much is left out is said. What nothing reaches stays, marked.
func TestReadKinds_whatIsLeftOut(t *testing.T) {
	k := readOne(t, opened, kindService(map[string][]string{"opened": {
		thing("tested", "src/t.x:1", `, "owner": `+fn("t", "src/t.x:1", `"fileClass": "Test"`)),
		thing("generated", "src/a.x:1", `, "owner": `+fn("t", "src/a.x:1", `"fileClass": "Generated"`)),
		thing("dead", "src/a.x:2", `, "owner": `+fn("f", "src/a.x:2", `"reached": false`)),
		thing("undecided", "src/a.x:3", `, "owner": `+fn("g", "src/a.x:3", `"reached": null, "testOnly": null`)),
		thing("both", "src/a.x:4", `, "owner": `+fn("t", "src/t.x:1", `"fileClass": "Test"`)),
		thing("both", "src/a.x:4", `, "owner": `+fn("h", "src/a.x:4", "")),
		thing("unowned", "src/a.x:5", `, "owner": null`),
	}}))
	wantLines(t, k, "dead | src/a.x:2 | no <f>", "undecided | src/a.x:3 | not known <g>", "both | src/a.x:4 | yes <h>", "unowned | src/a.x:5")
	if want := []Count{{Name: "tests", Count: 2}}; !reflect.DeepEqual(k.LeftOut, want) {
		t.Errorf("left out %v, want %v", k.LeftOut, want)
	}
	k = readOne(t, opened+`, "file": "place"`, kindService(map[string][]string{"opened": {
		thing("tested", "src/t.x:1", `, "owner": null`), thing("vendored", "@lib/l.x:1", `, "owner": null`), thing("own", "src/b.x:1", `, "owner": `+fn("f", "src/a.x:2", "")),
	}}))
	wantLines(t, k, "own | src/b.x:1 | yes <f>")
	if want := []Count{{Name: "tests", Count: 1}, {Name: "libraries", Count: 1}}; !reflect.DeepEqual(k.LeftOut, want) {
		t.Errorf("left out %v, want %v", k.LeftOut, want)
	}
}

// The silence of the graph is never told as "none": the map says in which languages the graph does not look, in which it
// found nothing, and what to look for.
func TestReadKinds_nothingFound(t *testing.T) {
	kinds := twoKinds(t, opened, `"lists": ["closed"], "named": "name", "place": "place", "functions": ["owner"]`)
	s := kindService(map[string][]string{"opened": nil, "closed": {thing("x", "src/a.x:1", `, "owner": `+fn("f", "src/a.x:1", ""))}})
	m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	looks, other := m.Groups[0].Kinds[0], m.Groups[1].Kinds[0]
	if want := []NotLooked{{"M", []string{"E"}}, {"N", []string{"E"}}}; !reflect.DeepEqual(looks.NotLookedFor, want) || !slices.Equal(looks.NotFound, []string{"L"}) {
		t.Errorf("not looked for in %v, not found in %v", looks.NotLookedFor, looks.NotFound)
	}
	if len(other.NotLookedFor) != 0 || !slices.Equal(other.NotFound, []string{"M", "N"}) {
		t.Errorf("the other kind: not looked for in %v, not found in %v", other.NotLookedFor, other.NotFound)
	}
	text := m.Text()
	for _, want := range []string{"Candidates: not found by the graph; search here.", "candidates may be missing", "Look for it.", "Look for that.",
		"A thing is given back, once.", // first by language, that with the most functions before the others, and so in each kind before its candidates
		`
What the map does not have, by language. Search for it there:
  L, 7 functions
    the graph finds nothing of: k
  M, 3 functions
    the graph does not look for all of: k
    the graph finds nothing of: other
  N, 1 functions
    the graph does not look for all of: k
    the graph finds nothing of: other

G, k: T
  L: not found by the graph; search here.
  M: the graph does not look for this (E). Search here.
  N: the graph does not look for this (E). Search here.
  Asked of each:
`, "\nH, other: U\n  M: not found by the graph; search here.\n  N: not found by the graph; search here.\n  Asked of each:\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the map does not say %q:\n%s", want, text)
		}
	}
	js, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(js), "null") || !strings.Contains(string(js), `"candidates":[],`) || !strings.Contains(string(js), `"notLookedFor":[],`) {
		t.Errorf("an empty list is not written as one: %s", js)
	}
	s = kindService(map[string][]string{"opened": {thing("x", "src/a.m:1", `, "owner": `+fn("f", "src/a.m:1", `"language": "M"`))}, "closed": nil})
	if m, err = readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker); err != nil {
		t.Fatal(err)
	}
	if want := "\n  M: the graph does not look for all of this (not for E). Search here too.\n"; !strings.Contains(m.Text(), want) {
		t.Errorf("a language with a candidate and with something not looked for: no %q in\n%s", want, m.Text())
	}
}

// A kind of one language says nothing about the others: they cannot have it.
func TestReadKinds_languagesAKindIsNotAbout(t *testing.T) {
	k := readOne(t, opened+`, "languages": ["L"]`, kindService(map[string][]string{"opened": nil}))
	if len(k.NotLookedFor) != 0 || !slices.Equal(k.NotFound, []string{"L"}) {
		t.Errorf("not looked for in %v, not found in %v, want L alone in the second", k.NotLookedFor, k.NotFound)
	}
}

// What is an effect and an event of the same name is said once where the graph does not look for it.
func TestReadKinds_notLookedForIsSaidOnce(t *testing.T) {
	k := readOne(t, opened+`, "events": ["E", "D"]`, kindService(map[string][]string{"opened": nil}))
	if want := []NotLooked{{"L", []string{"D", "E"}}, {"M", []string{"D", "E"}}, {"N", []string{"D", "E"}}}; !reflect.DeepEqual(k.NotLookedFor, want) {
		t.Errorf("not looked for %v, want %v", k.NotLookedFor, want)
	}
}

// Candidates that are written in no language, as a table of a schema, are not told as missing in one.
func TestReadKinds_candidatesOfNoLanguage(t *testing.T) {
	for _, file := range []string{"", `, "file": "place"`} { // the second has the language of its file, which has no functions
		s := kindService(map[string][]string{"opened": {thing("x", "src/steps.q:1", "")}})
		s.lists["files"] = append(s.lists["files"], `{"path": "src/steps.q", "class": "Source", "language": "Q"}`)
		if k := readOne(t, `"lists": ["opened"], "named": "name", "place": "place"`+file, s); len(k.Candidates) != 1 || len(k.NotFound) != 0 {
			t.Errorf("%s: got %d candidates, not found in %v", file, len(k.Candidates), k.NotFound)
		}
	}
}

// What the graph is asked nothing about is searched in every language, and is said once for all of them.
func TestReadKinds_whatNothingIsAskedAbout(t *testing.T) {
	files := oneKind(opened)
	files["other.json"] = &fstest.MapFile{Data: []byte(`{"title": "U", "asked": ["A thing is given"], "search": ["Look for that."]}`)}
	files["groups.json"].Data = []byte(`[{"name": "G", "kinds": ["k"]}, {"name": "H", "kinds": ["other"]}]`)
	kinds, err := loadKinds(files)
	if err != nil {
		t.Fatal(err)
	}
	m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, kindService(map[string][]string{"opened": nil}).asker)
	if err != nil {
		t.Fatal(err)
	}
	if text := m.Text(); !strings.Contains(text, "\n  In every language: other\n") || strings.Contains(text, "nothing of: k, other") || strings.Contains(text, "H, other: U\n  L:") {
		t.Errorf("the kind without a question is not said once:\n%s", text)
	}
}

// The rows of a kind that come behind do so under their text, and those with ways of their own are what was called, with
// its callers as places and without the functions of the kind.
func TestReadKinds_behind(t *testing.T) {
	k := readOne(t, opened+`, "behind": [{"text": "inside a library", "field": "library", "is": "given", "named": "called"}, {"text": "small", "field": "size", "in": [1]}],
		"unknown": [{"text": "its size", "field": "size", "is": "null"}]`, kindService(map[string][]string{"opened": {
		thing("small", "src/a.x:1", `, "size": 1, "library": null, "called": null, "owner": `+fn("f", "src/a.x:1", "")),
		thing("x", "src/a.x:2", `, "size": null, "library": "it does", "called": "l.do", "owner": `+fn("f", "src/a.x:1", "")),
		thing("y", "src/a.x:30", `, "size": null, "library": null, "called": null, "owner": `+fn("f", "src/a.x:1", "")),
		thing("z", "src/a.x:4", `, "size": 2, "library": null, "called": null, "owner": `+fn("f", "src/a.x:1", "")),
	}}))
	wantLines(t, k, "z | src/a.x:4 | yes <f>", "y | src/a.x:30 | yes | its size <f>", "l.do | inside a library", "small | src/a.x:1 | small | yes <f>")
}

// A reason may count: the writers of x are one that fills a new object, and one that changes it; z has the first alone, and
// what nobody writes is not known to be made and left alone where the graph does not say who writes it.
func TestReadKinds_behindWhatCounts(t *testing.T) {
	const members = opened + `, "counts": {"changes": {"members": {"opened": "writers.rows"}, "but": [{"field": "new", "is": "true"},
		{"field": "at", "is": "null", "with": {"field": "op", "in": ["Write"]}}, {"field": "by", "notAs": "of.by"}]}, "writes": {"members": {"opened": "writers.rows"}}},
		"behind": [{"text": "never changed", "count": "changes", "distinct": ["place"], "fewer": 1},
		{"text": "changed at one place", "count": "writes", "distinct": ["place", "of.name"], "fewer": 3}]`
	writer := func(place, more string) string {
		return `{"place": "` + place + `", "new": false, "at": "it", "op": "Write", "by": "f"` + more + `}`
	}
	made := `{"place": "p", "new": true, "at": "it", "op": "Write", "by": "f"}`
	writes := func(ws ...string) string {
		return fmt.Sprintf(`, "by": "f", "owner": null, "writers": {"total": %d, "complete": true, "rows": [%s]}`, len(ws), strings.Join(ws, ","))
	}
	null := `{"place": "p", "new": false, "at": null, "op": "Write", "by": "f"}`
	call := `{"place": "p", "new": false, "at": null, "op": "Call", "by": "f"}`
	k := readOne(t, members, kindService(map[string][]string{"opened": {
		thing("x", "src/a.x:1", writes(made, writer("p", ""), writer("q", ""), writer("r", ""))),
		thing("one", "src/a.x:2", writes(made, writer("p", ""), writer("p", ""))),
		thing("z", "src/a.x:3", writes(made)),
		thing("noStorage", "src/a.x:4", writes(null)),
		thing("called", "src/a.x:5", writes(call, writer("q", ""), writer("r", ""))),
		thing("others", "src/a.x:6", writes(strings.Replace(writer("p", ""), `"by": "f"`, `"by": "g"`, 1))),
		thing("notKnown", "src/a.x:7", `, "by": "f", "owner": null, "writers": null`),
	}}))
	wantLines(t, k, "x | src/a.x:1", "called | src/a.x:5", "notKnown | src/a.x:7", "z | src/a.x:3 | never changed", "noStorage | src/a.x:4 | never changed",
		"others | src/a.x:6 | never changed", "one | src/a.x:2 | changed at one place")
	text := (&KindMap{Groups: []*GroupOfKinds{{Name: "G", Kinds: []*KindRead{k}}}}).Text()
	for _, want := range []string{`Behind these, never changed: 3. To list them: map k "never changed"`, `Behind these, changed at one place: 1.`} {
		if !strings.Contains(text, want) || strings.Contains(text, "noStorage") {
			t.Errorf("the text does not say %q alone of what is behind:\n%s", want, text)
		}
	}
}

// A count may ask for a fact of the row beside it.
func TestReadKinds_behindWithAFactBeside(t *testing.T) {
	const members = opened + `, "counts": {"writes": {"members": {"opened": "writers"}}}, "behind": [{"text": "given once", "count": "writes", "distinct": ["place"],
		"fewer": 2, "with": {"field": "writers.literal", "is": "empty"}}]`
	k := readOne(t, members, kindService(map[string][]string{"opened": {
		thing("read", "src/a.x:1", `, "owner": null, "writers": [{"place": "p", "literal": null}]`),
		thing("closed", "src/a.x:2", `, "owner": null, "writers": [{"place": "p", "literal": "true"}]`),
		thing("twice", "src/a.x:3", `, "owner": null, "writers": [{"place": "p", "literal": null}, {"place": "q", "literal": null}]`),
	}}))
	wantLines(t, k, "closed | src/a.x:2", "twice | src/a.x:3", "read | src/a.x:1 | given once")
}

// The candidates with the most of what the kind counts come first, over all rows of one; those with as many by place.
func TestReadKinds_order(t *testing.T) {
	const members = opened + `, "counts": {"changes": {"members": {"opened": "writers"}, "but": [{"field": "new", "is": "true"}]}},
		"order": {"text": "first those that most change", "by": [{"count": "changes", "distinct": ["by"]}]}`
	row := func(name string, line int, by ...string) string {
		var writers []string
		for _, f := range by {
			writers = append(writers, fmt.Sprintf(`{"by": %q, "new": %t}`, f, f == "maker"))
		}
		return thing(name, fmt.Sprintf("src/a.x:%d", line), `, "owner": null, "writers": [`+strings.Join(writers, ",")+`]`)
	}
	k := readOne(t, members, kindService(map[string][]string{"opened": {
		row("made", 1, "maker"), row("one", 10, "f", "f", "maker"), row("two", 4, "f", "g"), row("same", 2, "f"),
		row("three", 9, "f", "g"), row("three", 9, "g", "h"),
	}}))
	wantLines(t, k, "three | src/a.x:9", "two | src/a.x:4", "same | src/a.x:2", "one | src/a.x:10", "made | src/a.x:1")
	text := (&KindMap{Groups: []*GroupOfKinds{{Name: "G", Kinds: []*KindRead{k}}}}).Text()
	if want := "  Candidates, first those that most change:\n    three"; !strings.Contains(text, want) {
		t.Errorf("the text does not say its order, %q:\n%s", want, text)
	}
}

// Where a reason holds only throughout, one row that is not so keeps the candidate in front; and what only tests reach is
// behind though its file is no test.
func TestReadKinds_behindThroughout(t *testing.T) {
	tests := `, "owner": ` + fn("f", "src/a.x:1", `"testOnly": true`)
	owner := `, "owner": ` + fn("g", "src/a.x:9", "")
	k := readOne(t, opened+`, "behind": [{"text": "only filled", "throughout": true, "field": "op", "in": ["fill"]}, {"text": "only read", "field": "op", "in": ["read"]}]`,
		kindService(map[string][]string{"opened": {
			thing("both", "src/a.x:1", `, "op": "fill"`+owner), thing("both", "src/a.x:1", `, "op": "read"`+owner),
			thing("fills", "src/a.x:2", `, "op": "fill"`+owner), thing("fills", "src/a.x:2", `, "op": "fill"`+owner),
			thing("reads", "src/a.x:3", `, "op": "read"`+owner), thing("tried", "src/a.x:4", `, "op": "other"`+tests),
			thing("used", "src/a.x:5", `, "op": "other"`+tests), thing("used", "src/a.x:5", `, "op": "other"`+owner)}}))
	wantLines(t, k, "both | src/a.x:1 | yes <g>", "used | src/a.x:5 | yes <f> <g>", "fills | src/a.x:2 | only filled | yes <g>",
		"reads | src/a.x:3 | only read | yes <g>", "tried | src/a.x:4 | only tests reach it | only by tests <f>")
}

// What is behind is listed for its reason; and what is not known of most candidates is said once.
func TestReadKind_whatIsBehind(t *testing.T) {
	kinds, err := loadKinds(oneKind(opened + `, "behind": [{"text": "small", "field": "size", "in": [1]}], "unknown": [{"text": "its size", "field": "size", "is": "null"},
		{"text": "its end", "field": "end", "is": "null"}]`))
	if err != nil {
		t.Fatal(err)
	}
	s := kindService(map[string][]string{"opened": {
		thing("a", "src/a.x:1", `, "size": null, "end": 1, "owner": null`), thing("b", "src/a.x:2", `, "size": null, "end": null, "owner": null`),
		thing("c", "src/a.x:3", `, "size": 2, "end": 1, "owner": null`), thing("d", "src/a.x:4", `, "size": 1, "end": 1, "owner": null`)}})
	read := func(of string) *KindMap {
		m, err := readKind(t.Context(), limits(t, 1), Reading{}, kinds, "k", of, s.asker)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	text := read("").Text()
	if strings.Count(text, "its size") != 1 || !strings.Contains(text, "Not known of most: its size.") || !strings.Contains(text, "b  src/a.x:2\n      not known: its end") {
		t.Errorf("the text does not say once what is not known of most:\n%s", text)
	}
	small := read("small")
	wantLines(t, small.Groups[0].Kinds[0], "d | src/a.x:4 | small")
	if text := small.Text(); !strings.Contains(text, "d  src/a.x:4\n      behind the others: small") {
		t.Errorf("what is behind is not listed:\n%s", text)
	}
}

// One candidate is looked for in the folder that has all its places, and in the whole application where it is not there.
func TestReadKind_looksWhereTheCandidateIs(t *testing.T) {
	kinds, err := loadKinds(oneKind(opened))
	if err != nil {
		t.Fatal(err)
	}
	kinds.groups[0].kinds[0].Document += " candidate: " // it finds one by its place
	for _, tc := range []struct {
		of, place string // where the graph says it is
		want      []string
	}{
		{"x", "src/deep/c.x:7", []string{"src/", "src/deep/"}},
		{"x", "@lib/l.x:7", []string{"src/", "src/"}},
		{"src/deep/c.x:3", "src/deep/c.x:7", []string{"src/deep/c.x", "src/deep/"}},
		{"src/deep/c.x:3", "src/a.x:7", []string{"src/deep/c.x", "src/"}},
	} {
		s := kindService(map[string][]string{"opened": {thing("x", "src/deep/c.x:3", `, "owner": null`)}})
		s.lists["files"] = append(s.lists["files"], `{"path": "src/deep/c.x", "class": "Source", "language": "L"}`)
		s.answers["handed"] = `{"data": {"beside": {"total": 1, "rows": [{"place": "` + tc.place + `"}]}}}`
		var in []string
		asker := func(name string) (Ask, error) {
			ask, err := s.asker(name)
			return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
				var given given
				if err := json.Unmarshal(variables, &given); err != nil {
					return nil, err
				}
				if operation == "opened" || operation == handedOver {
					in = append(in, given.In)
				}
				return ask(ctx, document, operation, variables)
			}, err
		}
		if _, err := readKind(t.Context(), limits(t, 1), Reading{}, kinds, "k", tc.of, asker); err != nil {
			t.Fatal(err)
		}
		if want := append(tc.want, "src/deep/c.x"); !slices.Equal(in, want) {
			t.Errorf("%s with a place in %s is asked in %q, want %q", tc.of, tc.place, in, want)
		}
	}
}

// Rows of one name and place are one candidate, whichever list holds them and whether or not it knows the type. What is
// met only where it is used is one in a file.
func TestReadKinds_oneCandidate(t *testing.T) {
	k := readOne(t, `"lists": ["opened", "members"], "named": "name", "place": "place", "functions": ["owner"],
		"byList": {"members": {"each": "uses", "named": "to.name", "place": "to.place", "placeElse": "at", "functions": ["of.owner"]}},
		"excluded": [{"reason": "not used", "field": "of.kept", "is": "false", "lists": ["members"]}]`, kindService(map[string][]string{
		"opened": {thing("T.count", "src/a.x:3", `, "owner": `+fn("f", "src/a.x:10", ""))},
		"members": {
			`{"place": "src/a.x:21", "kept": true, "owner": ` + fn("g", "src/a.x:20", "") + `, "uses": [{"at": "src/a.x:21", "to": {"name": "count", "place": "src/a.x:3"}},
				{"at": "src/b.x:7", "to": {"name": "state", "place": null}}, {"at": "src/b.x:9", "to": {"name": "state", "place": null}}, {"at": "src/a.x:22", "to": {"name": "state", "place": null}}]}`,
			`{"place": "src/a.x:31", "kept": false, "owner": null, "uses": [{"at": "src/a.x:31", "to": {"name": "never", "place": null}}]}`,
		},
	}))
	wantLines(t, k, "T.count | src/a.x:3 | src/a.x:21 | yes <f> <g>", "state | src/a.x:22 | src/a.x:21 | yes <g>", "state | src/b.x:7 | src/a.x:21,src/b.x:9 | yes <g>")
}

// Each may lead to an object: the rules are said once, from the candidate, for lists that have it at different places.
func TestReadKinds_theCandidateIsAnObjectOfTheRow(t *testing.T) {
	const members = `"lists": ["opened", "tests"], "named": "name", "place": "place", "placeElse": "of.place", "functions": ["of.owner"],
		"byList": {"opened": {"each": "to"}, "tests": {"each": "tests.to"}},
		"counts": {"changes": {"members": {"opened": "writers", "tests": "writers"}}},
		"behind": [{"text": "not known which", "field": "place", "is": "null"}, {"text": "never changed", "count": "changes", "distinct": ["by"], "fewer": 1}],
		"excluded": [{"reason": "no text", "field": "of.of.literal", "is": "null", "lists": ["tests"]}],
		"unknown": [{"text": "what it is", "field": "place", "is": "null"}, {"text": "all that writes it", "field": "complete", "is": "false"}]`
	f := fn("f", "src/a.x:10", "")
	to := func(name, place, by string) string {
		return fmt.Sprintf(`{"name": %q, "place": %q, "complete": false, "writers": [%s]}`, name, place, by)
	}
	s := kindService(map[string][]string{
		"opened": {
			`{"place": "src/a.x:11", "owner": ` + f + `, "to": ` + to("state", "src/a.x:1", `{"by": "g"}`) + `}`,
			`{"place": "src/a.x:12", "owner": ` + f + `, "to": null}`,
		},
		"tests": {
			`{"place": "src/a.x:13", "literal": "on", "tests": [{"place": "src/a.x:13", "owner": ` + f + `, "to": ` + to("state", "src/a.x:1", ``) + `},
				{"place": "src/a.x:14", "owner": ` + f + `, "to": ` + to("kind", "src/a.x:2", ``) + `}]}`,
			`{"place": "src/a.x:15", "literal": null, "tests": [{"place": "src/a.x:15", "owner": ` + f + `, "to": ` + to("other", "src/a.x:3", ``) + `}]}`,
		},
	})
	k := readOne(t, members, s)
	wantLines(t, k, "state | src/a.x:1 | src/a.x:11,src/a.x:13 | yes | all that writes it <f>",
		"f | src/a.x:12 | not known which | yes | what it is <f>", "kind | src/a.x:2 | src/a.x:14 | never changed | yes | all that writes it <f>")

	// An object that the graph refused is a candidate too, and that it did is no reason to come behind.
	s.answers["opened"] = `{"data": {"ops": {"total": 1, "complete": true, "gaps": [], "rows": [{"place": "src/a.x:12", "owner": ` + f + `, "to": null}]}},
		"errors": [{"message": "it is not held", "path": ["ops", "rows", 0, "to"]}]}`
	s.answers["tests"] = `{"data": {"ops": {"total": 0, "complete": true, "gaps": [], "rows": []}}}`
	wantLines(t, readOne(t, members, s), "f | src/a.x:12 | yes | the graph did not answer to: it is not held <f>")
}

func TestReadKinds_orderOfTwoCounts(t *testing.T) {
	const members = opened + `, "counts": {"own": {"members": {"opened": "events"}}, "changes": {"members": {"opened": "writers"}}},
		"order": {"text": "first the own", "by": [{"count": "own", "distinct": ["by"]}, {"count": "changes", "distinct": ["by"]}]}`
	row := func(name string, line int, events, writers string) string {
		return thing(name, fmt.Sprintf("src/a.x:%d", line), `, "owner": null, "events": [`+events+`], "writers": [`+writers+`]`)
	}
	const f, g = `{"by": "f"}`, `{"by": "g"}`
	k := readOne(t, members, kindService(map[string][]string{"opened": {
		row("one", 1, "", f), row("two", 2, "", f+","+g), row("own", 3, f, f),
	}}))
	wantLines(t, k, "own | src/a.x:3", "two | src/a.x:2", "one | src/a.x:1")
}

// A thing that the steps of a schema make is where the first of them stands in the application's own code, though only tests
// use it.
func TestReadKinds_stepsOfASchema(t *testing.T) {
	s := kindService(map[string][]string{"tables": {
		`{"name": "jobs", "steps": ["Create src/a.x:3", "Add src/b.x:4"], "owner": ` + fn("g", "src/t.x:1", `"fileClass": "Test"`) + `}`,
		`{"name": "seen", "steps": ["Create src/t.x:3", "Add src/b.x:9"], "owner": null}`,
		`{"name": "tried", "steps": ["Create src/t.x:5"], "owner": null}`,
		`{"name": "unmade", "steps": [], "owner": ` + fn("f", "src/a.x:1", "") + `}`,
		`{"name": "blank", "steps": ["src new/a.x:3", "Add src new/a.x:4"], "owner": null}`,
	}})
	s.lists["files"] = append(s.lists["files"], `{"path": "src new/a.x", "class": "Source", "language": "L"}`)
	k := readOne(t, `"lists": ["tables"], "named": "name", "placeElse": "steps", "functions": ["owner"]`, s)
	wantLines(t, k, "unmade | yes <f>", "blank | src new/a.x:3", "jobs | src/a.x:3", "seen | src/b.x:9")
	if want := []Count{{Name: "tests", Count: 1}}; !reflect.DeepEqual(k.LeftOut, want) {
		t.Errorf("left out %v, want %v", k.LeftOut, want)
	}
}

// What the graph refuses to answer never keeps a candidate out and never stops the map: it is unknown, in the words of
// the kind where it has any for it.
func TestReadKinds_whatTheGraphRefuses(t *testing.T) {
	refuse := func(row string, paths ...string) service {
		s := kindService(map[string][]string{})
		var errs []string
		for _, p := range paths {
			errs = append(errs, `{"message": "its writers are not held", "path": ["ops", "rows", 0, `+p+`]}`)
		}
		s.answers["opened"] = `{"data": {"ops": {"total": 1, "complete": true, "gaps": [], "rows": [` + row + `]}}, "errors": [` + strings.Join(errs, ",") + `]}`
		return s
	}
	const members = opened + `, "excluded": [{"reason": "r", "field": "to.kind", "is": "null"}], "unknown": [{"text": "what it is", "field": "to.name", "is": "null"}]`
	owner := fn("f", "src/a.x:1", "")
	k := readOne(t, members, refuse(thing("x", "src/a.x:1", `, "to": {"name": "n", "kind": null}, "owner": `+owner), `"to", "kind"`))
	wantLines(t, k, "x | src/a.x:1 | yes | the graph did not answer to.kind: its writers are not held <f>")
	k = readOne(t, members, refuse(thing("x", "src/a.x:1", `, "to": {"name": null, "kind": null}, "owner": `+owner), `"to", "kind"`))
	wantLines(t, k, "x | src/a.x:1 | yes | what it is <f>")
	k = readOne(t, members, refuse(thing("x", "src/a.x:1", `, "to": {"name": "n", "kind": "K"}, "owner": null`), `"owner"`))
	wantLines(t, k, "x | src/a.x:1 | the graph did not answer owner: its writers are not held")

	k = readOne(t, `"lists": ["opened"], "each": "uses.rows", "named": "name", "place": "place", "functions": ["of.owner"]`,
		refuse(thing("x", "src/a.x:1", `, "uses": null, "owner": `+owner), `"uses"`))
	if len(k.Candidates) != 0 || k.Lists[0].Complete || len(k.Lists[0].Gaps) != 1 {
		t.Errorf("a row whose members are refused: candidates %v, complete %t, gaps %v", lines(k), k.Lists[0].Complete, k.Lists[0].Gaps)
	}
}

func TestReadKind_handsOverOneCandidate(t *testing.T) {
	kinds, err := loadKinds(oneKind(opened + `, "behind": [{"text": "inside a library", "field": "library", "is": "given", "named": "library"}]`))
	if err != nil {
		t.Fatal(err)
	}
	owner := `, "library": null, "owner": ` + fn("f", "src/a.x:1", "")
	s := kindService(map[string][]string{"opened": {thing("T.x", "src/a.x:3", owner), thing("U.x", "src/b.x:3", owner),
		thing("c", "src/a.x:8", `, "library": "l.do", "owner": null`)}})
	list := func(total int, rows string) string {
		return fmt.Sprintf(`{"data": {"candidate": {"total": %d, "rows": [%s]}, "beside": {"total": 1, "rows": [{"place": "src/a.x:9"}]}}}`, total, rows)
	}
	s.answers["handed"] = list(3, `{"name": "T.x", "place": "src/a.x:3"}, {"name": "T.y", "place": "src/a.x:3"}, {"name": "T.x", "place": "src/a.x:4"}`)
	read := func(of string) (*KindRead, error) {
		m, err := readKind(t.Context(), limits(t, 1), Reading{}, kinds, "k", of, s.asker)
		if err != nil {
			return nil, err
		}
		return m.Groups[0].Kinds[0], nil
	}
	for _, of := range []string{"T.x", "src/a.x:3"} {
		k, err := read(of)
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(k.Candidates[0].Handed)
		if err != nil {
			t.Fatal(err)
		}
		if want := `{"beside":{"rows":[{"place":"src/a.x:9"}],"total":1},"candidate":{"rows":[{"name":"T.x","place":"src/a.x:3"}],"total":1}}`; len(k.Candidates) != 1 || string(got) != want {
			t.Errorf("%s: %d candidates, handed over\n%s\nwant\n%s", of, len(k.Candidates), got, want)
		}
	}
	if k, err := read("l.do"); err != nil || k.Candidates[0].Handed != nil {
		t.Errorf("the library's own: %v, error %v; want no details", k, err)
	}
	if _, err := read("nothing"); err == nil || !strings.Contains(err.Error(), "no candidate with the name or the place") {
		t.Errorf("got error %v for a candidate that is not there", err)
	}
	s.answers["handed"] = list(1, "")
	if _, err := read("T.x"); err == nil || !strings.Contains(err.Error(), "handed") {
		t.Errorf("got error %v for an answer that holds fewer rows than there are", err)
	}
	if _, err := readKind(t.Context(), limits(t, 1), Reading{}, kinds, "none", "", s.asker); err == nil || !strings.Contains(err.Error(), `no kind "none"; there are k`) {
		t.Errorf("got error %v for a kind that is not there", err)
	}
}

func TestFolderOf(t *testing.T) {
	file := func(class string) map[string]any { return map[string]any{"path": "p", "class": class, "language": "L"} }
	code := codeClasses{Apart: []string{"Vendored", "Config"}}
	for want, files := range map[string]filesOf{
		"src/":   {"src/a/x": file("Source"), "src/b/y": file("Test"), "@lib/z": file("Vendored"), "w": file("Config")},
		"src/a/": {"src/a/x": file("Source"), "src/a/b/y": file("Source")},
		".":      {"src/a/x": file("Source"), "y": file("Source")},
	} {
		if got, err := code.folderOf(files); err != nil || got != want {
			t.Errorf("got the folder %q, error %v, want %q", got, err, want)
		}
	}
	if got, err := code.folderOf(filesOf{}); err != nil || got != "." {
		t.Errorf("got the folder %q of no file, error %v", got, err)
	}
}

func manyKinds(t *testing.T) (*kindSet, service) {
	kinds := twoKinds(t, `"lists": ["opened", "used"], "named": "name", "place": "place", "functions": ["owner"]`,
		`"lists": ["closed"], "named": "name", "place": "place", "functions": ["owner"]`)
	rows := func(names ...string) (out []string) {
		for i, name := range names {
			out = append(out, thing(name, fmt.Sprintf("src/a.x:%d", i+1), `, "owner": `+fn(name, "src/a.x:1", "")))
		}
		return out
	}
	return kinds, kindService(map[string][]string{"opened": rows("a", "b", "c"), "used": rows("a", "d", "c"), "closed": rows("e", "b", "a")})
}

func TestReadKinds_isTheSameAtAnyWidth(t *testing.T) {
	kinds, s := manyKinds(t)
	one, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	many, err := readKinds(t.Context(), limits(t, 4), Reading{}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(one, many) {
		t.Errorf("the map at width 4 is\n%s\nand at width 1\n%s", many.Text(), one.Text())
	}
}

func TestReadKinds_stopsWhenCancelled(t *testing.T) {
	for width, most := range map[int]int32{1: 3, 2: 4} { // the two pages of files, and the lists begun when it was cancelled
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		kinds, s := manyKinds(t)
		s.started = &atomic.Int32{}
		s.before = func(ctx context.Context, operation string) error {
			if operation == "files" {
				return nil
			}
			cancel()
			<-ctx.Done()
			return ctx.Err()
		}
		if _, err := readKinds(ctx, limits(t, width), Reading{}, kinds, s.asker); !errors.Is(err, context.Canceled) {
			t.Errorf("width %d: got error %v, want the cancellation", width, err)
		}
		if asked := s.started.Load(); asked < 3 || asked > most {
			t.Errorf("width %d: %d operations were asked, want 3 to %d", width, asked, most)
		}
	}
}

// What a candidate gets from its file is named "file": a document that asks a field of that name, or a file that is no
// single value, is an error.
func TestReadKinds_theFileOfACandidate(t *testing.T) {
	kinds, err := loadKinds(oneKind(opened + `, "file": "at"`))
	if err != nil {
		t.Fatal(err)
	}
	for row, want := range map[string]string{
		thing("x", "src/a.x:1", `, "at": "src/a.x:1", "file": "mine", "owner": `+fn("f", "src/a.x:1", "")): "the document asks a field file",
		thing("x", "src/a.x:1", `, "at": ["src/a.x:1", "src/b.x:1"], "owner": `+fn("f", "src/a.x:1", "")):  "the file of a place: at has 2 values",
	} {
		s := kindService(map[string][]string{"opened": {row}})
		if _, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got error %v, want %q", row, err, want)
		}
	}
}

func TestReadKinds_aPanicIsAnError(t *testing.T) {
	kinds, s := manyKinds(t)
	s.before = func(_ context.Context, operation string) error {
		if operation == "used" {
			panic("broken")
		}
		return nil
	}
	_, err := readKinds(t.Context(), limits(t, 2), Reading{}, kinds, s.asker)
	var p *capacity.PanicError
	if !errors.As(err, &p) {
		t.Errorf("got error %v, want the panic", err)
	}
}

// What is left of the code is asked of the functions that no kind shows; the others are in the map once and are counted. What
// a number of the graph is largest of comes first, over all rows; one it does not know the number of comes last.
func TestReadKinds_theRestOfTheCode(t *testing.T) {
	kinds := twoKinds(t, opened, `"rest": true, "isFunction": true, "lists": ["functions"], "named": "name", "place": "place",
		"order": {"text": "first the largest", "by": [{"number": "size"}]}`)
	s := kindService(map[string][]string{
		"opened": {thing("x", "src/a.x:2", `, "owner": `+fn("shown", "src/a.x:1", ""))},
		"functions": {fn("shown", "src/a.x:1", `"size": 9`), fn("small", "src/a.x:20", `"size": 2`), fn("unknown", "src/a.x:30", `"size": null`),
			fn("large", "src/b.x:1", `"size": 7`)},
	})
	m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, s.asker)
	if err != nil {
		t.Fatal(err)
	}
	rest := m.Groups[1].Kinds[0]
	wantLines(t, rest, "shown | src/a.x:1 | yes <shown>", "large | src/b.x:1 | yes <large>", "small | src/a.x:20 | yes <small>", "unknown | src/a.x:30 | yes <unknown>")
	text := m.Text()
	if strings.Contains(text, "    shown  src/a.x:1\n") || !strings.Contains(text, "The same is asked of the 1 functions that are shown at a candidate above.") {
		t.Errorf("the text shows a function twice, or does not count it:\n%s", text)
	}
	alone, err := readKind(t.Context(), limits(t, 1), Reading{}, kinds, "other", "", s.asker)
	if err != nil {
		t.Fatal(err)
	}
	if text := alone.Text(); !strings.Contains(text, "    shown  src/a.x:1\n") {
		t.Errorf("read alone it does not list what it cannot know to be shown elsewhere:\n%s", text)
	}
}

// Of a kind that is about languages the application has none of, one line is said; what has no kind stands at the end.
func TestKindMap_textOfWhatIsNotThere(t *testing.T) {
	for languages, want := range map[string]bool{`"O", "L"`: false, `"O", "P"`: true} {
		files := oneKind(opened + `, "languages": [` + languages + `]`)
		files["searched.json"] = &fstest.MapFile{Data: []byte(`[{"asked": "A thing is givenaway", "search": "Look everywhere."}]`)}
		kinds, err := loadKinds(files)
		if err != nil {
			t.Fatal(err)
		}
		m, err := readKinds(t.Context(), limits(t, 1), Reading{}, kinds, kindService(map[string][]string{"opened": nil}).asker)
		if err != nil {
			t.Fatal(err)
		}
		text := m.Text()
		if got := strings.Contains(text, "G, k: T\n  No code in O or P here.\n"); got != want || strings.Contains(text, "Look for it.") == want {
			t.Errorf("about %s: one line %t, want %t:\n%s", languages, got, want, text)
		}
		if !strings.HasSuffix(text, "  A thing is givenaway never.\n    Look everywhere.\n") {
			t.Errorf("what has no kind is not at the end:\n%s", text)
		}
	}
}

// What has no place of its own stands at the first of its uses that is no test's, and what is called after its functions
// is called after the first of them that is none, and stands there.
func TestReadKinds_whatHasNoPlace(t *testing.T) {
	k := readOne(t, `"lists": ["opened"], "named": "name", "placeElse": "uses.place"`, kindService(map[string][]string{"opened": {
		`{"name": "x", "uses": [{"place": "src/t.x:1"}, {"place": "src/b.x:9"}, {"place": "src/a.x:20"}, {"place": "src/a.x:3"}]}`,
		`{"name": "y", "uses": [{"place": "src/t.x:1"}]}`,
	}}))
	wantLines(t, k, "x | src/a.x:3")
	if want := []Count{{Name: "tests", Count: 1}}; !reflect.DeepEqual(k.LeftOut, want) {
		t.Errorf("left out %v, want %v", k.LeftOut, want)
	}
	k = readOne(t, `"lists": ["opened"], "named": "of.name", "placeElse": "of.place", "functions": ["of"]`, kindService(map[string][]string{"opened": {
		`{"of": [` + fn("test", "src/t.x:1", `"fileClass": "Test"`) + `, ` + fn("g", "src/b.x:4", "") + `, ` + fn("f", "src/a.x:2", "") + `]}`,
	}}))
	wantLines(t, k, "g | src/b.x:4 | yes <g> <f>")
}

// A list says each reason of its gaps once, with their number and files: one of a large program may have them by ten
// thousands.
func TestGapsByReason(t *testing.T) {
	gap := func(kind, reason, place string) any {
		return map[string]any{"kind": kind, "reason": reason, "place": place}
	}
	got, err := gapsByReason([]any{gap("open", "Other", "src/b.x:1"), gap("open", "Target", "src/b.x:2"), gap("open", "Target", "src/a.x:9"),
		gap("open", "Target", "src/b.x:7"), map[string]any{"kind": "open", "reason": "Other", "place": nil}})
	if err != nil {
		t.Fatal(err)
	}
	want := []any{GapsOf{"open", "Target", 3, []string{"src/a.x", "src/b.x"}}, GapsOf{"open", "Other", 2, []string{"src/b.x"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
