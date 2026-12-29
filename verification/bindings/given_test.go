package bindings

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// opText is an operation of the function f0, with the members that are its own.
func opText(id, op, more string) string {
	return fmt.Sprintf(`{"id": "f0 %s", "op": %q, "place": "a.x:3", "type": "Int", "width": "W64", "effect": [], "mayPanic": []%s}`, id, op, more)
}

// dividing is the division of 100 by the operation of that name, with the 100.
func dividing(by string) string {
	return opText("100", "Literal", `, "literal": "100"`) + "," + opText("by", "Operator", fmt.Sprintf(`, "sub": "Quo", "mayPanic": ["DivideByZero"],
		"operands": [{"slot": 0, "role": "RoleFlow", "op": {"id": "f0 100"}}, {"slot": 1, "role": "RoleFlow", "op": {"id": "f0 %s"}}]`, by))
}

var param = opText("n", "Param", `, "local": "n", "parameter": {"position": 0, "name": "n"}`)

// textOf is the model of f0 with that flow, in a language in which a function without a result gives nothing.
func textOf(t *testing.T, returned, blocks, ways string) string {
	t.Helper()
	var runs []string
	for _, id := range []string{"n", "2", "4", "read", "100", "by"} {
		if strings.Contains(blocks, fmt.Sprintf(`{"id": "f0 %s", "op"`, id)) {
			runs = append(runs, fmt.Sprintf(`{"id": "f0 %s", "calleeComplete": true}`, id))
		}
	}
	g := graph{change: func(operation, _, answer string) string {
		switch operation {
		case "facts":
			return strings.Replace(answer, `"failure": "Raised"`, `"failure": "Raised", "wholeNumbers": "Wraps", "withoutResult": "GivesNothing"`, 1)
		case "code":
			head, _, _ := strings.Cut(answer, `"returned"`)
			return fmt.Sprintf(`%s"returned": %s, "ops": %s, "flow": {"complete": true, "entry": {"id": "0"}, "blocks": %s, "edges": %s}}]}}`, head, returned, rows(runs...), blocks, ways)
		}
		return answer
	}}
	m, err := g.models(t.Context(), t, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Models) != 1 {
		t.Fatalf("%d models, failed: %v", len(m.Models), m.Failed)
	}
	return m.Models[0].Text()
}

// TestModels_read: what is known of a value that is read is what the graph says gave it. In each case the function gives n
// the value 2 or 4 somewhere, and divides 100 by it.
func TestModels_read(t *testing.T) {
	t.Parallel()
	const none = `{"from": "%s"}`
	two, four := opText("2", "Literal", `, "literal": "2"`), opText("4", "Literal", `, "literal": "4"`)
	reads := func(definitions string) string {
		return opText("read", "Use", `, "local": "n", "definitions": `+definitions) + "," + dividing("read")
	}
	exact := func(by string) string { return `[{"reason": "Exact", ` + by + `}]` }
	const isTwo, isJoin = `"op": {"id": "f0 2"}`, `"join": {"id": "j"}`
	block := func(id, ops string, inputs ...string) string {
		joins := "[]"
		if len(inputs) > 0 {
			joins = fmt.Sprintf(`[{"id": "j", "local": "n", "recovered": %t, "inputs": [%s]}]`, strings.HasPrefix(id, "failed"), strings.Join(inputs, ","))
		}
		return fmt.Sprintf(`{"id": %q, "joins": %s, "ops": [%s]}`, id, joins, ops)
	}
	from := func(id, by string) string { return fmt.Sprintf(`{"from": %q, "op": {"id": "f0 %s"}}`, id, by) }
	way := func(from, to, kind string) string {
		return fmt.Sprintf(`{"from": {"id": %q}, "to": {"id": %q}, "kind": %q, "exact": %t}`, from, to, kind, kind != "MayRaise")
	}
	for name, c := range map[string]struct {
		blocks, ways []string
		by, says     string
	}{
		"one assignment before": {[]string{block("0", param+","+two), block("1", reads(exact(isTwo)))}, []string{way("0", "1", "CNext")}, "here with (2 = 0)", ""},
		"assigned on one of two ways": {[]string{block("0", param), block("1", two), block("2", reads(exact(isJoin)), from("1", "2"), fmt.Sprintf(none, "0"))},
			[]string{way("0", "1", "CTrue"), way("0", "2", "CFalse"), way("1", "2", "CNext")}, "here with ((? | 2) = 0)", noneGave},
		"assigned later in the loop": {[]string{block("0", param+","+two), block("1", reads(exact(isJoin)), from("0", "2"), from("2", "4")), block("2", four)},
			[]string{way("0", "1", "CNext"), way("1", "2", "CNext"), way("2", "1", "CTrue")}, "here with ((2 | 4) = 0)", ""},
		"the one assignment is later in the loop": {[]string{block("0", param), block("1", reads(exact(isJoin)), fmt.Sprintf(none, "0"), from("2", "4")), block("2", four)},
			[]string{way("0", "1", "CNext"), way("1", "2", "CNext"), way("2", "1", "CNext")}, "here with ((? | 4) = 0)", noneGave},
		"a failure leaves the block that assigns": {[]string{block("0", param+","+two), block("1", four), block("failed", reads(exact(isJoin)), from("0", "2"), from("1", "4"))},
			[]string{way("0", "1", "CNext"), way("1", "failed", "MayRaise")}, "here with (Choice(?, 4, 2) = 0)", "the last value that n was given before the failure"},
		"a failure before the one assignment": {[]string{block("0", param+","+two), block("failed", reads(exact(isJoin)), fmt.Sprintf(none, "0"))},
			[]string{way("0", "failed", "MayRaise")}, "here with (? = 0)", noneGave},
		"nothing leads to the block": {[]string{block("0", param+","+two), block("1", reads("[]"))}, nil, "no run comes here", neverGiven},
		"nothing leads to the loop": {[]string{block("0", param+","+two), block("1", reads("[]")), block("2", "")}, []string{way("1", "2", "CNext"), way("2", "1", "CNext")},
			"no run comes here", neverGiven},
		"a loop with two ways in": {[]string{block("0", param+","+two), block("1", ""), block("2", ""), block("3", reads(exact(isTwo)))},
			[]string{way("0", "1", "CTrue"), way("0", "2", "CFalse"), way("1", "2", "CNext"), way("2", "1", "CTrue"), way("2", "3", "CFalse")}, "here with (2 = 0)", ""},
		"a way to a block that is not listed": {[]string{block("0", param+","+two), block("1", reads(exact(isTwo)))}, []string{way("0", "1", "CNext"), way("0", "7", "CNext")},
			"here with (2 = 0)", "some steps are not known here"},
		"the graph does not say": {[]string{block("0", param+","+two+","+reads("null"))}, nil, "here with (? = 0)", notTold},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := regexp.MustCompile(`\?[0-9]+`).ReplaceAllString(textOf(t, rows(), rows(c.blocks...), rows(c.ways...)), "?")
			if !strings.Contains(text, c.by) || !strings.Contains(text, c.says) {
				t.Errorf("not %q and %q:\n%s", c.by, c.says, text)
			}
		})
	}
}

// TestModels_returned: a return gives nothing only where the graph says that it gives no value, and names none that is given
// somewhere without saying where.
func TestModels_returned(t *testing.T) {
	t.Parallel()
	const first, second = `{"id": "f0 n"}`, `{"id": "f0 100"}`
	for name, c := range map[string]struct{ block, function, gives string }{
		"two values":                         {"[" + second + "," + first + "]", rows(first, second), "leave with 100, n\n"},
		"two, the same":                      {"[" + first + "," + first + "]", rows(first), "leave with n, n\n"},
		"none":                               {"[]", rows(), "leave\n"},
		"none, and the function returns one": {"[]", rows(first), "leave with ?"},
		"not known":                          {"null", rows(), "leave with ?"},
		"not known, and the function returns one":   {"null", rows(first), "leave with ?"},
		"one that is no operation of this function": {`[{"id": "other"}]`, rows(), "leave with ?"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := textOf(t, c.function, rows(fmt.Sprintf(`{"id": "0", "returned": %s, "ops": [%s, %s]}`, c.block, param, dividing("n"))),
				rows(`{"from": {"id": "0"}, "kind": "CReturn", "exact": true}`))
			if !strings.Contains(text, c.gives) {
				t.Errorf("not %q:\n%s", c.gives, text)
			}
		})
	}
}

// TestModels_operand: a check is not of the operand before the one that it is about, where the graph's answer has no operation for that.
func TestModels_operand(t *testing.T) {
	t.Parallel()
	text := textOf(t, rows(), rows(fmt.Sprintf(`{"id": "0", "ops": [%s, %s]}`, param, dividing("elsewhere"))), rows())
	if !strings.Contains(text, "which value it fails for") || strings.Contains(text, "(100 = 0)") {
		t.Error(text)
	}
}
