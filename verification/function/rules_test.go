package function

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
)

// TestJudge: what the answer of the graph makes of each rule, without a run: Safe only where the graph has every way and that holds on
// each. What it has against it is Not finished, with the way, until a run says whether control can take it; where all that it lacks is what
// the code does not say, it is Broken if that is so. What the word says nothing of is not checked, with what was probably meant, and so is
// what no model follows, with its argument.
func TestJudge(t *testing.T) {
	of := bindings.Identity{Type: "t", ID: "i", Name: "n", Place: "p", Key: "k", In: "in"}
	then := func(name, claim string, more ...string) bindings.Rule {
		r := bindings.Rule{Name: name, Word: name, On: "Op", Field: "then", Type: "Verdict", Arguments: map[string]any{"claim": claim}}
		for _, m := range more {
			r.Arguments[m] = []any{"x"}
		}
		return r
	}
	const notFollowed = "is not followed yet by the model of the code: name the operation by callee, match, effect, op"
	const gap = `"gaps": [{"kind": "OpenDispatch", "reason": "OpenDispatch", "place": "a:3", "read": "one"}, {"kind": "OpenDispatch", "reason": "OpenDispatch", "place": "a:4", "read": "one"}]`
	for name, c := range map[string]struct {
		rule         bindings.Rule
		answer, want string
	}{
		"on every way":          {then("must", "EveryPath"), `{"result": "Holds", "assumed": [{"kind": "Start", "place": "a:1", "callee": ["open"]}]}`, "Safe " + byGraph},
		"on no way":             {then("never", "SomePath"), `{"result": "Refuted"}`, "Safe " + byGraph},
		"a way leaves":          {then("must", "EveryPath"), `{"result": "Refuted", "witness": ["a:1", "a:2"]}`, "Not finished a way leaves the function without one of those named, as the graph has it; " + notTaken + " (a:1 a:2)"},
		"a way leads there":     {then("never", "SomePath"), `{"result": "Holds", "witness": ["a:2"]}`, "Not finished a way leads to one of those named, as the graph has it; " + notTaken + " (a:2)"},
		"not known":             {then("must", "EveryPath"), `{"result": "Unresolved", ` + gap + `}`, "Broken if OpenDispatch (one) (a:3 a:4)"},
		"taken to come back":    {then("must", "EveryPath", "assume"), `{"result": "Holds", "assumed": [{"kind": "OutsideReturns", "place": "a:2", "callee": ["f"]}]}`, "Not finished the graph says neither that it holds nor why it does not know"},
		"assume beside before":  {then("never", "SomePath", "assume", "before"), `{"result": "Refuted"}`, "not checked with assume beside before a call that is taken to return may hide a way: ask it without assume"},
		"a field":               {then("must", "EveryPath", "op", "field"), `{"result": "Holds"}`, "not checked its argument field " + notFollowed},
		"a lock by its field":   {bindings.Rule{Name: "never", Word: "never", On: "Op", Field: "then", Type: "Verdict", Arguments: map[string]any{"claim": "SomePath", "effect": []any{"LockAcquire"}, "same": "Lock"}}, `{"result": "Unresolved"}`, "not checked its argument same: Lock " + notFollowed},
		"a field of before":     {bindings.Rule{Name: "never", Word: "never", On: "Op", Field: "then", Type: "Verdict", Arguments: map[string]any{"claim": "SomePath", "callee": []any{"x"}, "before": map[string]any{"field": []any{"y"}}}}, `{"result": "Unresolved"}`, "not checked its argument before.field " + notFollowed},
		"one way is no rule":    {then("must", "SomePath"), `{"result": "Holds"}`, "not checked that one way comes there says nothing of the others; probably meant is must with claim: EveryPath"},
		"not every way is none": {then("never", "EveryPath"), `{"result": "Refuted"}`, "not checked it would hold where some ways come there and others do not; probably meant is never with claim: SomePath"},
		"another field":         {bindings.Rule{Name: "must", Word: "must", Field: "reachable"}, `{"result": "Holds"}`, "not checked the word must says nothing of reachable yet; it can stand at then"},
	} {
		text := `{"data": {"ops": {"total": 1, "rows": [{"t": "Op", "i": "7", "p": "a:1", "in": {"t": "Function", "n": "f"}, "rule0": "Op", "` + c.rule.Name + `": ` + c.answer + `}]}}}`
		if !json.Valid([]byte(text)) {
			t.Fatal(text)
		}
		ask := func(context.Context, string, string, []byte) ([]byte, error) { return []byte(text), nil }
		_, _, asked, err := bindings.RowsOf(t.Context(), ask, "{}", "document", of, bindings.Rules{Of: []bindings.Rule{c.rule}, Mark: "rule", Result: "result", Witness: "witness", Gaps: "gaps", Assumed: "assumed"})
		if err != nil || len(asked) != 1 {
			t.Fatalf("%s: %d rows, %v", name, len(asked), err)
		}
		is := Judge(c.rule, asked[0])
		got := []string{string(is.Status), is.Reason}
		if is.NotChecked != "" {
			got = []string{"not checked", is.NotChecked}
		}
		// A Safe that needs no values leaves out the same failures as one of the solver, and has to say so.
		if says := slices.ContainsFunc(is.RestsOn, func(a verification.Assumption) bool { return a.Text == bindings.OnlyRaised }); says != (is.Status == verification.Safe) {
			t.Errorf("%s: %s says what failures it leaves out: %t", name, is.Status, says)
		}
		missing := is.Missing
		for _, way := range is.If { // what has to be so for it to fail
			missing = append(missing, way.All...)
		}
		for _, m := range missing {
			got = append(got, m.What)
			if len(m.Places) > 0 {
				got = append(got, "("+strings.Join(m.Places, " ")+")")
			}
		}
		if text := strings.Join(strings.Fields(strings.Join(got, " ")), " "); text != c.want || is.Function != "f" || is.Row.Place != "a:1" {
			t.Errorf("%s: %q, want %q", name, text, c.want)
		}
	}
}
