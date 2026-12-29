package bindings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification/model"
)

var identity = Identity{Type: "t", ID: "i", Name: "n", Place: "p", Key: "k", In: "in"}

// graph answers for functions f0, f1, …, each of which divides 100 by its parameter and has one caller, main.
type graph struct {
	before func(operation, name string) error
	change func(operation, name, answer string) string
}

func rows(of ...string) string {
	return fmt.Sprintf(`{"total": %d, "complete": true, "rows": [%s]}`, len(of), strings.Join(of, ","))
}

func (g graph) ask(ctx context.Context, _, operation string, variables []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var of struct{ Name string }
	if err := json.Unmarshal(variables, &of); err != nil {
		return nil, err
	}
	if g.before != nil {
		if err := g.before(operation, of.Name); err != nil {
			return nil, err
		}
	}
	named := fmt.Sprintf(`"name": %q, "place": "a.x:1", "stableKey": "key of %[1]s"`, of.Name)
	op := func(id, kind, more string) string {
		return fmt.Sprintf(`{"id": "%s %s", "place": "a.x:2", "op": %q, "type": "Int", "width": "W64", "effect": [], "mayPanic": []%s}`, of.Name, id, kind, more)
	}
	out := ""
	switch operation {
	case "facts":
		out = `{"overview": {"languageProfile": [{"language": "X", "failure": "Raised"}]}}`
	case "code":
		ops := []string{op("n", "Param", `, "local": "n", "parameter": {"position": 0, "name": "n"}`), op("100", "Literal", `, "literal": "100"`),
			op("by", "Operator", fmt.Sprintf(`, "sub": "Quo", "mayPanic": ["DivideByZero"], "operands": [{"slot": 0, "role": "RoleFlow", "op": {"id": "%s 100"}}, {"slot": 1, "role": "RoleFlow", "op": {"id": "%[1]s n"}}]`, of.Name))}
		var runs []string
		for _, id := range []string{"n", "100", "by"} {
			runs = append(runs, fmt.Sprintf(`{"id": "%s %s", "calleeComplete": true}`, of.Name, id))
		}
		out = fmt.Sprintf(`{"functions": %s}`, rows(fmt.Sprintf(`{%s, "language": "X", "fileClass": "Source", "reached": true, "testOnly": false, "entries": %s, "returned": %s, "ops": %s,
			"flow": {"complete": true, "entry": {"id": "b"}, "blocks": %s, "edges": %s}}`, named, rows(), rows(), rows(runs...),
			rows(fmt.Sprintf(`{"id": "b", "ops": [%s]}`, strings.Join(ops, ","))), rows(`{"from": {"id": "b"}, "kind": "CReturn", "exact": true}`))))
	default:
		out = fmt.Sprintf(`{"functions": %s, "conditions": %s}`, rows(fmt.Sprintf(`{%s, "callers": %s, "transitiveCallers": %[2]s, "exits": {"total": 0}, "ops": %[2]s}`, named, rows())), rows())
	}
	if g.change != nil {
		out = g.change(operation, of.Name, out)
	}
	return []byte(`{"data": ` + out + `}`), nil
}

func (g graph) models(ctx context.Context, t *testing.T, n, width int) (*Made, error) {
	t.Helper()
	lim, err := capacity.Effective(int64(width)<<30, width)
	if err != nil {
		t.Fatal(err)
	}
	code, err := ReadCode(context.WithoutCancel(ctx), g.ask, 1)
	if err != nil {
		t.Fatal(err)
	}
	var of []Row
	for i := range n {
		of = append(of, Row{Query: "all", Object: map[string]any{"t": "Function", "n": fmt.Sprintf("f%d", i), "p": "a.x:1", "k": fmt.Sprintf("key of f%d", i)}})
	}
	return code.Models(ctx, lim, of, identity, false, func() (Ask, error) { return g.ask, nil }, func(string) func(int) { return func(int) {} })
}

// TestModels_width: the models are the same however many are made at once, in the order of their rows, also where the first
// is the last to be answered.
func TestModels_width(t *testing.T) {
	t.Parallel()
	var want string
	for _, width := range []int{1, 8} {
		last := make(chan struct{})
		g := graph{before: func(operation, name string) error {
			switch {
			case width == 1 || operation != "code":
			case name == "f29":
				close(last)
			case name == "f0":
				<-last
			}
			return nil
		}}
		m, err := g.models(t.Context(), t, 30, width)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Models) != 30 || len(m.Failed) != 0 {
			t.Fatalf("%d models, failed: %v", len(m.Models), m.Failed)
		}
		for i, is := range m.Models {
			if name := fmt.Sprintf("f%d", i); is.From[0].Row[0].Name != name {
				t.Errorf("model %d is of %s, want %s", i, is.From[0].Row[0].Name, name)
			}
		}
		text, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" {
			want = string(text)
		} else if want != string(text) {
			t.Errorf("%d at once are other models than one after another", width)
		}
	}
}

// TestModels_left: a block that nothing leaves ends there only where the graph says so; else what follows it is not known, and
// the check says that.
func TestModels_left(t *testing.T) {
	t.Parallel()
	for exit, want := range map[string]struct {
		ends model.EndKind
		open int
	}{"NoReturn": {model.EndWait, 0}, "": {model.EndUnknown, 1}} {
		g := graph{change: func(operation, _, answer string) string {
			if operation != "code" {
				return answer
			}
			answer = strings.Replace(answer, rows(`{"from": {"id": "b"}, "kind": "CReturn", "exact": true}`), rows(), 1)
			return strings.Replace(answer, `{"id": "b", "ops"`, fmt.Sprintf(`{"id": "b", "exit": %q, "ops"`, exit), 1)
		}}
		m, err := g.models(t.Context(), t, 1, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Models) != 1 {
			t.Fatalf("%q: %d models, failed: %v", exit, len(m.Models), m.Failed)
		}
		if is := m.Models[0]; is.Procedures[0].Blocks[0].Ends != want.ends || len(is.Checks) != 1 || len(is.Checks[0].Open) != want.open {
			t.Errorf("%q: %q, checks %+v", exit, is.Procedures[0].Blocks[0].Ends, is.Checks)
		}
	}
}

// TestModels_fails: what goes wrong with one row is said of that row, and the others have their models.
func TestModels_fails(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		graph graph
		why   string
	}{
		"the graph does not answer": {graph{before: func(operation, name string) error {
			if operation == "code" && name == "f1" {
				return errors.New("no answer")
			}
			return nil
		}}, "no answer"},
		"a list is not whole": {graph{change: func(operation, name, answer string) string {
			if operation == "code" && name == "f1" {
				return strings.Replace(answer, `"blocks": {"total": 1`, `"blocks": {"total": 2`, 1)
			}
			return answer
		}}, "a list has 2 rows, and the answer holds 1 of them"},
		"a word that the table does not have": {graph{change: func(_, name, answer string) string {
			if name == "f1" {
				return strings.Replace(answer, "DivideByZero", "Unheard", 1)
			}
			return answer
		}}, "the table has no line for it"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, err := c.graph.models(t.Context(), t, 3, 2)
			if err != nil {
				t.Fatal(err)
			}
			if len(m.Models) != 2 || len(m.Failed) != 1 || m.Failed[0].Row.Name != "f1" || !strings.Contains(m.Failed[0].Why, c.why) {
				t.Errorf("%d models, failed: %v", len(m.Models), m.Failed)
			}
		})
	}
}

// TestModels_ends: a run that is called off, or breaks, is an error and no answer.
func TestModels_ends(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	g := graph{before: func(operation, name string) error {
		if operation == "code" && name == "f5" {
			stop()
		}
		return nil
	}}
	if m, err := g.models(ctx, t, 30, 4); !errors.Is(err, context.Canceled) || m != nil {
		t.Errorf("called off: %v, %v", m, err)
	}
	g.before = func(operation, name string) error {
		if operation == "code" && name == "f5" {
			panic("broken")
		}
		return nil
	}
	if m, err := g.models(t.Context(), t, 30, 4); err == nil || !strings.Contains(err.Error(), "broken") || m != nil {
		t.Errorf("a panic: %v, %v", m, err)
	}
}

// TestRowsOf: the rows of an answer are the outermost objects in it, and a list that is not whole is said of.
func TestCountRows(t *testing.T) {
	says := func(text string) Ask {
		return func(context.Context, string, string, []byte) ([]byte, error) { return []byte(text), nil }
	}
	rows, more, err := CountRows(t.Context(), says(`{"data": {
		"a": {"total": 3, "complete": true, "rows": [{"of": {"total": 9, "rows": [{}]}}, {}]},
		"b": {"groups": {"total": 1, "complete": false, "rows": [{}]}},
		"c": {"total": 0, "complete": true, "rows": []}}}`), "{}")
	if want := []string{"a: the document asks 2 rows of 3", "groups: the graph knows that the list may lack some"}; err != nil || rows != 3 || !slices.Equal(more, want) {
		t.Errorf("%d rows, %q, %v", rows, more, err)
	}
	if _, _, err := CountRows(t.Context(), says(`{"data": {"a": null}, "errors": [{"message": "no such name"}]}`), "{}"); err == nil || !strings.Contains(err.Error(), "no such name") {
		t.Errorf("what the graph did not answer: %v", err)
	}
}

func TestRowsOf(t *testing.T) {
	t.Parallel()
	ask := func(context.Context, string, string, []byte) ([]byte, error) {
		return []byte(`{"data": {
			"asked": {"total": 2, "complete": true, "rows": [{"t": "Function", "n": "f", "own": {"t": "Op", "i": "inside"}}]},
			"open": {"total": 1, "complete": false, "rows": [{"list": {"rows": [{"t": "Op", "i": "1"}]}}]}}}`), nil
	}
	got, without, _, err := RowsOf(t.Context(), ask, "{}", "mine", identity, Rules{})
	if err != nil {
		t.Fatal(err)
	}
	var is, why []string
	for _, r := range got {
		is = append(is, fmt.Sprint(r.Query, " ", r.Object["t"], " ", r.Object["n"], r.Object["i"]))
	}
	for _, w := range without {
		why = append(why, w.Row.Name+": "+w.Why)
	}
	if want := "mine Function f<nil>, mine Op <nil>1"; strings.Join(is, ", ") != want {
		t.Errorf("rows %v, want %s", is, want)
	}
	if want := "asked: the document asks 1 rows of 2; open: the graph knows that the list may lack some; list: the document does not ask how many rows there are, so there may be more"; strings.Join(why, "; ") != want {
		t.Errorf("lacks %v, want %s", why, want)
	}
}
