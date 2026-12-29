package gql_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

type definedOp struct {
	Op    string `json:"op"`
	Place string `json:"place"`
}

type joinRow struct {
	ID        string      `json:"id"`
	Local     *string     `json:"local"`
	Block     string      `json:"block"`
	Recovered bool        `json:"recovered"`
	Inputs    []joinInput `json:"inputs"`
}

type joinInput struct {
	From string     `json:"from"`
	Op   *definedOp `json:"op"`
	Join *joinRow   `json:"join"`
}

func inputsText(in []joinInput, within string) string {
	var out []string
	for _, x := range in {
		switch {
		case x.Op != nil:
			out = append(out, x.Op.Op+"@"+x.Op.Place[strings.LastIndexByte(x.Op.Place, ':')+1:])
		case x.Join != nil && x.Join.ID == within:
			out = append(out, "itself")
		case x.Join != nil:
			out = append(out, "("+inputsText(x.Join.Inputs, x.Join.ID)+")")
		default:
			out = append(out, "nothing")
		}
	}
	slices.Sort(out)
	return strings.Join(out, " | ")
}

const joinFields = `id local block recovered inputs { from op { op place } join { id local block recovered inputs { from op { op place } join { id } } } }`

type definedRow struct {
	Place       string  `json:"place"`
	Local       *string `json:"local"`
	Definitions []struct {
		Reason string     `json:"reason"`
		Op     *definedOp `json:"op"`
		Join   *joinRow   `json:"join"`
	} `json:"definitions"`
	Inputs []joinInput `json:"inputs"`
}

// definedOf are what the reads of locals of the program are given, by the line and the local, and the program's joins.
func definedOf(t *testing.T, rd query.Reader) (reads map[string]string, blocks map[string]string, merges []string) {
	t.Helper()
	var a struct {
		Uses   gqlRows[definedRow] `json:"uses"`
		Merges gqlRows[definedRow] `json:"merges"`
		Others gqlRows[definedRow] `json:"others"`
		Fns    gqlRows[struct {
			Name string `json:"name"`
			Flow *struct {
				Blocks gqlRows[struct {
					ID    string    `json:"id"`
					Joins []joinRow `json:"joins"`
				}] `json:"blocks"`
			} `json:"flow"`
		}] `json:"functions"`
	}
	askGQL(context.Background(), t, rd, newSession(t), `{
		uses: ops(op: [Use]) { rows(first: 200) { place local inputs { from } definitions { reason op { op place } join { `+joinFields+` } } } }
		merges: ops(op: [Merge]) { rows(first: 200) { place inputs { from op { op place } join { id } } } }
		others: ops(op: [Define, Call, Literal]) { rows(first: 200) { place definitions { reason } inputs { from } } }
		functions(named: "*") { rows(first: 50) { name flow { blocks { rows(first: 100) { id joins { `+joinFields+` } } } } } } }`, &a)
	reads, blocks = map[string]string{}, map[string]string{}
	for _, u := range a.Uses.Rows {
		require.Nil(t, u.Inputs)
		require.NotNil(t, u.Definitions, "a read whose definitions are not known: %s", u.Place)
		var ds []string
		for _, d := range u.Definitions {
			s := d.Reason + " "
			if d.Op != nil {
				s += inputsText([]joinInput{{Op: d.Op}}, "")
			} else {
				require.Equal(t, *u.Local, *d.Join.Local)
				s += "(" + inputsText(d.Join.Inputs, d.Join.ID) + ")"
			}
			ds = append(ds, s)
		}
		reads[u.Place[strings.LastIndexByte(u.Place, ':')+1:]+" "+*u.Local] = strings.Join(ds, ", ")
	}
	for _, m := range a.Merges.Rows {
		merges = append(merges, inputsText(m.Inputs, ""))
	}
	require.NotEmpty(t, a.Others.Rows)
	for _, o := range a.Others.Rows {
		require.Nil(t, o.Definitions)
		require.Nil(t, o.Inputs)
	}
	for _, f := range a.Fns.Rows {
		if f.Flow == nil {
			continue
		}
		for _, b := range f.Flow.Blocks.Rows {
			for _, j := range b.Joins {
				require.Equal(t, b.ID, j.Block)
				name := f.Name[strings.LastIndexByte(f.Name, '.')+1:]
				text := inputsText(j.Inputs, j.ID)
				if j.Recovered {
					text = "after a failure: " + text
				}
				blocks[name+" "+*j.Local] = text
			}
		}
	}
	return reads, blocks, merges
}

// TestGQL_Definitions: Op.definitions, Op.inputs and Block.joins give the stored definitions of a local and its joins, read from the
// source of the two programs.
func TestGQL_Definitions(t *testing.T) {
	t.Parallel()
	require.ElementsMatch(t, valueNames(model.DefUseReasonValues()), schemaEnum(t, "DefinitionReason"))
	reads, blocks, merges := definedOf(t, languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "a.go": `package m

func one(a int, up bool) int {
	n := a
	if up {
		n := 7
		print(n)
	}
	return n
}

func either(a int, up bool) int {
	n := a
	if up {
		n = 7
	}
	return n
}

func rounds(a int) int {
	n := 0
	for n < a {
		n = n + 1
	}
	return n
}

func shared(a int) int {
	n := a
	set := func() { n = 0 }
	set()
	return n
}

func both(a, b bool) bool {
	return a && b
}
`}))
	require.Equal(t, "Exact Use@4", reads["9 n"], "the n of the branch is another variable")
	require.Equal(t, "Exact Literal@6", reads["7 n"])
	require.Equal(t, "Exact (Literal@15 | Use@13)", reads["17 n"])
	require.Equal(t, "Exact (Literal@21 | Operator@23)", reads["22 n"])
	require.Equal(t, "Exact (Literal@21 | Operator@23)", reads["25 n"])
	require.Equal(t, "Exact Param@20", reads["22 a"])
	require.Equal(t, "ClosureMayWrite Use@29", reads["32 n"])
	require.Equal(t, "Literal@15 | Use@13", blocks["either n"])
	require.Equal(t, "Literal@21 | Operator@23", blocks["rounds n"])
	require.NotContains(t, blocks, "one n")
	require.Equal(t, []string{"Use@36 | Use@36"}, merges)

	reads, blocks, _ = definedOf(t, languageReader(t, "python", map[string]string{"a.py": `def late(up):
    if up:
        n = 1
    return n


def never():
    print(m)
    m = 1


def after():
    k = 1
    return k
    print(k)


def caught(f):
    n = 0
    try:
        n = 1
        f()
        n = 2
    except ValueError:
        return n
    return n
`}))
	require.Equal(t, "Exact (Literal@3 | nothing)", reads["4 n"])
	require.Equal(t, "", reads["8 m"], "it is given a value only after this")
	require.Equal(t, "", reads["15 k"], "control never comes here")
	require.Equal(t, fmt.Sprintf("Exact (%s)", strings.TrimPrefix(blocks["caught n"], "after a failure: ")), reads["25 n"])
	require.Contains(t, blocks["caught n"], "after a failure: ")
}

// TestGQL_BlockReturned: Block.returned gives the values that a return gives, one for each result in their order, wherever they were
// computed; nothing for a return without a value, and null for a block that control leaves in another way.
func TestGQL_BlockReturned(t *testing.T) {
	t.Parallel()
	rd := &definitionReads{Reader: languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "a.go": `package m

func parted(a int, up bool) (bool, int, int, int) {
	return up &&
			a > 0,
		a + 1,
		a, 7
}

func twice(a int) (int, int) {
	return a, a
}

func given() (int, error) {
	return other()
}

func other() (int, error) {
	return 1, nil
}

func late() (n int) {
	defer func() { n = 0 }()
	return 1
}

func none(a int) {
	if a > 0 {
		return
	}
	panic(a)
}
`})}
	var a struct {
		Fns gqlRows[struct {
			Name string `json:"name"`
			Flow *struct {
				Blocks gqlRows[struct {
					Exit     *string `json:"exit"`
					Returned []struct {
						definedOp
						ID string `json:"id"`
					} `json:"returned"`
				}] `json:"blocks"`
			} `json:"flow"`
		}] `json:"functions"`
	}
	askGQL(context.Background(), t, rd, newSession(t), `{ functions(named: "*") { rows(first: 50) { name flow { blocks { rows(first: 100) { exit returned { id op place } } } } } } }`, &a)
	got := map[string][]string{}
	for _, f := range a.Fns.Rows {
		for _, b := range f.Flow.Blocks.Rows {
			if b.Exit == nil || *b.Exit != "Return" {
				require.Nil(t, b.Returned)
				continue
			}
			require.NotNil(t, b.Returned)
			var is []string
			for _, o := range b.Returned {
				require.NotEmpty(t, o.ID)
				is = append(is, inputsText([]joinInput{{Op: &o.definedOp}}, ""))
			}
			name := f.Name[strings.LastIndexByte(f.Name, '.')+1:]
			got[name] = append(got[name], strings.Join(is, ", "))
		}
	}
	require.Equal(t, []string{"Merge@4, Operator@6, Use@7, Literal@7"}, got["parted"])
	require.Equal(t, []string{"Use@11, Use@11"}, got["twice"])
	require.Equal(t, []string{"Extract@15, Extract@15"}, got["given"])
	require.Equal(t, []string{"Literal@19, Literal@19"}, got["other"])
	require.Equal(t, []string{"Use@24", "Use@25"}, got["late"], "the named result as the deferred call leaves it, and the one after a failure")
	require.Equal(t, []string{""}, got["none"])
	require.Len(t, got, 7, "%v", got)
	require.LessOrEqual(t, rd.returned, len(a.Fns.Rows), "the blocks of a function are asked together")
}

// TestGQL_Definitions_together: the definitions of a page of reads, and the inputs of their joins, are read with one question each,
// however many there are.
func TestGQL_Definitions_together(t *testing.T) {
	t.Parallel()
	asked := func(n int) int {
		src := "package m\n"
		for i := range n {
			src += fmt.Sprintf("\nfunc f%d(a int, up bool) int {\n\tn := a\n\tif up {\n\t\tn = 7\n\t}\n\treturn n\n}\n", i)
		}
		rd := &definitionReads{Reader: languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "a.go": src})}
		var a struct {
			Ops gqlRows[definedRow] `json:"ops"`
		}
		askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Use]) { rows(first: 1000) { place definitions { join { inputs { op { place } } } } } } }`, &a)
		require.Len(t, a.Ops.Rows, 3*n)
		return rd.n
	}
	require.Equal(t, 2, asked(2))
	require.Equal(t, 2, asked(20))
}

type definitionReads struct {
	query.Reader
	n, returned int
}

func (r *definitionReads) Returned(ctx context.Context, blocks []string) (map[string][]query.Definition, error) {
	r.returned++
	return r.Reader.Returned(ctx, blocks)
}

func (r *definitionReads) Definitions(ctx context.Context, handles []string) (map[string][]query.Definition, error) {
	r.n++
	return r.Reader.Definitions(ctx, handles)
}
