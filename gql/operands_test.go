package gql_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// operand is what an operation is made of, and those what they are made of.
type operand struct {
	Slot int
	Op   struct {
		Op, Sub, Local string
		Operands       []operand
	}
}

func (o operand) String() string {
	name := o.Op.Op
	if o.Op.Sub != "" {
		name = o.Op.Sub
	}
	if o.Op.Local != "" {
		name = o.Op.Local
	}
	if len(o.Op.Operands) == 0 {
		return name
	}
	return fmt.Sprint(name, o.Op.Operands)
}

// The operands of a page's operations, and theirs, are read level by level: a function with ten times the expressions asks as many
// questions of the graph. Each operation has its own operands, in their order.
func TestOperands_areReadByLevel(t *testing.T) {
	t.Parallel()
	program := func(lines int) map[string]string {
		text := "package m\n\nfunc F(a, b, c int) (n int) {\n"
		for range lines {
			text += "\tn = n + (a-b)*c\n"
		}
		return map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": text + "\treturn n\n}\n"}
	}
	const doc = `{ ops(op: [Operator], in: "m.go") { total rows(first: 1000) { sub operands { slot op { op sub local operands { slot op { op sub local operands { slot op { op sub local } } } } } } } } }`
	asked := func(lines int) int {
		out, queries := answered(t, pinned(t, program(lines)), doc, gql.JSON)
		var is struct {
			Data struct {
				Ops struct {
					Total int
					Rows  []struct {
						Sub      string
						Operands []operand
					}
				}
			}
		}
		require.NoError(t, json.Unmarshal([]byte(out), &is), out)
		require.Equal(t, 3*lines, is.Data.Ops.Total)
		of := map[string]int{}
		for _, r := range is.Data.Ops.Rows {
			require.Len(t, r.Operands, 2, r.Sub)
			require.Less(t, r.Operands[0].Slot, r.Operands[1].Slot)
			if r.Sub != "Add" {
				of[fmt.Sprint(r.Sub, r.Operands)]++
			} else {
				of[fmt.Sprint(r.Sub, " of ", r.Operands[1])]++
			}
		}
		require.Equal(t, map[string]int{"Sub[a b]": lines, "Mul[Sub[a b] c]": lines, "Add of Mul[Sub[a b] c]": lines}, of)
		return queries
	}
	require.Equal(t, asked(2), asked(20))
}

// The operations of a function are narrowed by operator and basic type as those of the program are.
func TestFunctionOps_byOperatorAndType(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

func F(a, b int) bool {
	c := a - b
	return c < a || known(b)
}

func G(a, b int) bool { return a-b < 2 }

func known(n int) bool { return n == 3 }
`})
	for of, want := range map[string]string{
		`operator: ["Sub"]`:             "m.go:4",
		`operator: ["Lt", "Eq"]`:        "m.go:5",
		`op: [Call], basic: ["Bool"]`:   "m.go:5",
		`op: [Call], basic: ["Int"]`:    "",
		`operator: ["Sub"], op: [Call]`: "",
	} {
		out, _ := answered(t, pin, `{ function(name: "F") { function { ops(`+of+`) { complete rows { place } } } } ops(owner: "F", `+of+`) { complete rows { place } } }`, gql.JSON)
		type list struct {
			Complete bool
			Rows     []struct{ Place string }
		}
		var is struct {
			Data struct {
				Function struct{ Function struct{ Ops list } }
				Ops      list
			}
		}
		require.NoError(t, json.Unmarshal([]byte(out), &is), out)
		require.Equal(t, is.Data.Ops, is.Data.Function.Function.Ops, of)
		var places []string
		for _, r := range is.Data.Ops.Rows {
			places = append(places, r.Place)
		}
		if want == "" {
			require.Empty(t, places, of)
			continue
		}
		require.Equal(t, []string{want}, places, of)
	}
}
