package function

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// jump is a way between two blocks: "" is a way that is always taken where control is at the end of the block.
type jump struct{ from, to, kind string }

// flowing is the answer to the document for a function that has the operations of each block, block "0" being the entry.
func flowing(t *testing.T, ops map[string][]map[string]any, jumps ...jump) map[string]any {
	t.Helper()
	var blocks, edges []any
	for _, id := range []string{"0", "1", "2", "3", "4"} {
		if of, ok := ops[id]; ok {
			blocks = append(blocks, map[string]any{"id": id, "ops": of})
		}
	}
	for _, j := range jumps {
		e := map[string]any{"from": map[string]any{"id": j.from}, "to": map[string]any{"id": j.to}, "resumes": nil, "kind": "CNext", "exact": true, "condition": nil}
		if j.kind != "" {
			e["kind"], e["exact"] = j.kind, j.kind != "MayRaise"
		}
		edges = append(edges, e)
	}
	return map[string]any{"name": "f", "language": "L", "flow": map[string]any{"complete": true, "gaps": []any{}, "entry": map[string]any{"id": "0"},
		"blocks": map[string]any{"total": len(blocks), "complete": true, "rows": blocks},
		"edges":  map[string]any{"total": len(edges), "complete": true, "rows": edges}}}
}

// op is an operation of the answer with the members given: its number is its identity unless one is given.
func op(number, kind string, members map[string]any, operands ...string) map[string]any {
	out := map[string]any{"id": "v:" + number, "place": "a.x:" + number, "op": kind, "sub": nil, "literal": nil, "local": nil, "type": "Int", "width": "32",
		"valueIdentity": "f#value" + number, "mayPanic": []any{}, "access": nil, "field": nil}
	var uses []any
	for i, x := range operands {
		if x != "" {
			uses = append(uses, map[string]any{"slot": i, "op": map[string]any{"id": "v:" + x}})
		}
	}
	out["operands"] = uses
	for k, v := range members {
		out[k] = v
	}
	return out
}

func answering(t *testing.T, data any) Ask {
	t.Helper()
	text, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		t.Fatal(err)
	}
	return func(context.Context, string, string, []byte) ([]byte, error) { return text, nil }
}

func oneFunction(f map[string]any) map[string]any {
	return map[string]any{"at": map[string]any{"total": 1, "complete": true, "rows": []any{map[string]any{"id": "v:0", "owner": f}}}}
}

func assigned(number, value string) map[string]any {
	return op(number, "Assign", map[string]any{"local": "n"}, "", value)
}

func used(number, identity string) map[string]any {
	return op(number, "Use", map[string]any{"local": "n", "valueIdentity": "f#value" + identity})
}

func divided(number, by string) map[string]any {
	return op(number, "Operator", map[string]any{"sub": "Quo", "mayPanic": []any{"DivideByZero"}}, by, by)
}

func literal(number string) map[string]any {
	return op(number, "Literal", map[string]any{"literal": number})
}

// The ways between the blocks decide what is known of a value: 99 is the identity of a value that several operations give.
func TestModel_theWaysToARead(t *testing.T) {
	two := []map[string]any{literal("2"), assigned("3", "2")}
	last := func(identity string) []map[string]any {
		return []map[string]any{used("8", identity), divided("9", "8")}
	}
	for name, c := range map[string]struct {
		ops   map[string][]map[string]any
		jumps []jump
		does  Operation
		cause Cause
		gap   string
	}{
		"one assignment before": {ops: map[string][]map[string]any{"0": two, "1": last("2")}, jumps: []jump{{"0", "1", ""}}, does: Constant},
		"assigned on one of two ways": {ops: map[string][]map[string]any{"0": {}, "1": two, "2": last("99")},
			jumps: []jump{{"0", "1", "CTrue"}, {"0", "2", "CFalse"}, {"1", "2", ""}}, does: Meet},
		"assigned later in the loop": {ops: map[string][]map[string]any{"0": two, "1": last("99"), "2": {literal("4"), assigned("5", "4")}},
			jumps: []jump{{"0", "1", ""}, {"1", "2", ""}, {"2", "1", "CTrue"}}, does: Unknown, cause: ByLoop},
		"the one assignment is later in the loop": {ops: map[string][]map[string]any{"0": {}, "1": last("5"), "2": {op("5", "Call", nil), assigned("6", "5")}},
			jumps: []jump{{"0", "1", ""}, {"1", "2", ""}, {"2", "1", ""}}, does: Unknown, cause: NoValue},
		"a failure leaves the block that assigns": {ops: map[string][]map[string]any{"0": two, "1": {literal("4"), assigned("5", "4")}, "2": last("99")},
			jumps: []jump{{"0", "1", ""}, {"1", "2", "MayRaise"}}, does: Unknown, cause: ByRaise},
		"a failure before the one assignment": {ops: map[string][]map[string]any{"0": {op("2", "Call", nil), assigned("3", "2")}, "1": last("2")},
			jumps: []jump{{"0", "1", "MayRaise"}}, does: Unknown, cause: NoValue},
		"nothing leads to the block": {ops: map[string][]map[string]any{"0": two, "1": last("99")}, does: Unknown, cause: FromNowhere},
		"nothing leads to the loop": {ops: map[string][]map[string]any{"0": two, "1": last("99"), "2": {}},
			jumps: []jump{{"1", "2", ""}, {"2", "1", ""}}, does: Unknown, cause: FromNowhere},
		"a loop with two ways in": {ops: map[string][]map[string]any{"0": two, "1": {}, "2": {}, "3": last("2")},
			jumps: []jump{{"0", "1", "CTrue"}, {"0", "2", "CFalse"}, {"1", "2", ""}, {"2", "1", "CTrue"}, {"2", "3", "CFalse"}}, does: Constant,
			gap: "a loop is entered at more than one block"},
		"a way to a block that is not listed": {ops: map[string][]map[string]any{"0": two, "1": last("2")}, jumps: []jump{{"0", "1", ""}, {"0", "7", ""}},
			does: Constant, gap: "a way leads from or to a block that is not listed"},
	} {
		t.Run(name, func(t *testing.T) {
			f, err := modelOf(t, answering(t, oneFunction(flowing(t, c.ops, c.jumps...))))
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Places) != 1 || f.Values[f.Places[0].If].Does != Eq {
				t.Fatalf("the places are %+v of %+v", f.Places, f.Values)
			}
			if by := f.Values[f.Values[f.Places[0].If].Args[0]]; by.Does != c.does || by.Cause != c.cause {
				t.Errorf("it divides by %+v", by)
			}
			if f.Complete != (c.gap == "") || (c.gap != "" && f.Gaps[0].Reason != c.gap) {
				t.Errorf("complete is %t, the gaps are %+v", f.Complete, f.Gaps)
			}
		})
	}
}

// modelOf is the one function of the answer, in a language whose whole numbers wrap.
func modelOf(t *testing.T, ask Ask) (*Function, error) {
	t.Helper()
	counts := "Wraps"
	fs, err := Languages{{Language: "L", WholeNumbers: &counts}}.At(t.Context(), ask, "a.x:1", []string{"DivideByZero"})
	if err != nil {
		return nil, err
	}
	if len(fs) != 1 {
		t.Fatalf("%d functions, not one", len(fs))
	}
	return fs[0], nil
}

// What the graph's answer lacks is said.
func TestModel_theAnswerIsNotWhole(t *testing.T) {
	gap := map[string]any{"kind": "Body", "reason": "NotBuilt", "place": "a.x:1", "at": nil, "read": "a.x"}
	for name, c := range map[string]struct {
		member string
		value  any
		gaps   []Gap
	}{
		"whole":            {member: "complete", value: true},
		"more blocks":      {member: "blocks.total", value: 7, gaps: []Gap{{Reason: "the graph's list of its blocks or ways is not whole"}}},
		"more ways":        {member: "edges.total", value: 7, gaps: []Gap{{Reason: "the graph's list of its blocks or ways is not whole"}}},
		"a gap":            {member: "gaps", value: []any{gap}, gaps: []Gap{{Reason: "Body NotBuilt", Place: "a.x:1", Read: "a.x"}}},
		"no entry":         {member: "entry", value: nil, gaps: []Gap{{Reason: "the graph does not say where it begins"}}},
		"not all is known": {member: "complete", value: false},
	} {
		t.Run(name, func(t *testing.T) {
			f := flowing(t, map[string][]map[string]any{"0": {literal("2"), divided("9", "2")}})
			flow, _ := f["flow"].(map[string]any)
			if list, member, ok := strings.Cut(c.member, "."); ok {
				of, _ := flow[list].(map[string]any)
				of[member] = c.value
			} else {
				flow[c.member] = c.value
			}
			got, err := modelOf(t, answering(t, oneFunction(f)))
			if err != nil {
				t.Fatal(err)
			}
			if got.Complete != (name == "whole") || !slices.Equal(got.Gaps, c.gaps) {
				t.Errorf("complete is %t, the gaps are %+v", got.Complete, got.Gaps)
			}
		})
	}
}

// An answer that is none is an error.
func TestAt_noAnswer(t *testing.T) {
	whole := func() map[string]any {
		return flowing(t, map[string][]map[string]any{"0": {literal("2"), divided("9", "2")}})
	}
	more, many := whole(), oneFunction(whole())
	more["other"] = 1
	many["at"] = map[string]any{"total": 2, "complete": true, "rows": []any{map[string]any{"id": "v:0", "owner": whole()}}}
	says := func(text string, err error) Ask {
		return func(context.Context, string, string, []byte) ([]byte, error) { return []byte(text), err }
	}
	for want, ask := range map[string]Ask{
		`unknown field "other"`: answering(t, oneFunction(more)),
		"1 operations of 2":     answering(t, many),
		"too slow":              says(`{"data": {"at": null}, "errors": [{"message": "too slow"}]}`, nil),
		"no graph":              says("", errors.New("no graph")),
		"no data":               says(`{"data": null}`, nil),
	} {
		if _, err := modelOf(t, ask); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %v, not %s", err, want)
		}
	}
}
