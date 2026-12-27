package shellline

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNextExpression(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]struct {
		e            Expression
		some, closed bool
	}{
		"a ${{ env.X }} b ${{ c }}": {Expression{"env.X", 2, 14}, true, true},
		"a ${{ env.X":               {Expression{"env.X", 2, 11}, true, false},
		"a ${X} }}":                 {},
	} {
		e, some, closed := NextExpression(text)
		assert.Equal(t, want.e, e, text)
		assert.Equal(t, [2]bool{want.some, want.closed}, [2]bool{some, closed}, text)
	}
}

func TestNextVariable(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"echo a >> $GITHUB_ENV": "GITHUB_ENV $GITHUB_ENV",
		"a${B}c":                "B ${B}",
		"a$B_1/c":               "B_1 $B_1",
		"${B:-c} $D":            "D $D",
		"$1 $$ $(B) ${{ x }}":   "",
	} {
		name, from, to, some := NextVariable(line)
		got := ""
		if some {
			got = name + " " + line[from:to]
		}
		assert.Equal(t, want, got, line)
	}
}

// TestExpressionNames: the names an expression reads, a ? after one that gives it no text. Those in a text of it, and members of something
// else, are none.
func TestExpressionNames(t *testing.T) {
	t.Parallel()
	for expr, want := range map[string]string{
		"secrets.A":                                  "secrets A",
		"Secrets['A-B']":                             "secrets A-B",
		"secrets.A || github.token":                  "secrets A, github token",
		"secrets.A != ''":                            "secrets A?",
		"'' == secrets.A":                            "secrets A?",
		"!secrets.A":                                 "secrets A?",
		"secrets.A && 'yes' || 'no'":                 "secrets A?",
		"env.B == 'x' && secrets.A || ''":            "env B?, secrets A",
		"toJSON(secrets)":                            "tojson , secrets ",
		"secrets[matrix.name]":                       "secrets , matrix name",
		"steps.a.outputs.b":                          "steps a outputs b",
		"needs.a.result == 'success' && needs.b.c.d": "needs a result?, needs b c d",
		"github.event.secrets.X":                     "github event secrets X",
		"'secrets.A'":                                "",
		"secrets.A 'b":                               "secrets A, open",
	} {
		names, known := ExpressionNames(expr)
		var got []string
		for _, n := range names {
			text := strings.Join(append([]string{n.Context, n.Name}, n.After...), " ")
			if n.Asked {
				text += "?"
			}
			got = append(got, text)
		}
		if !known {
			got = append(got, "open")
		}
		assert.Equal(t, want, strings.Join(got, ", "), expr)
	}
	e, _, closed := NextExpression("${{ '}}' || secrets.A }} b")
	assert.True(t, closed)
	assert.Equal(t, "'}}' || secrets.A", e.Text)
}
