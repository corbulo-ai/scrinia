package gql_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

type calleeRow struct {
	ID       string          `json:"id"`
	Place    string          `json:"place"`
	Op       string          `json:"op"`
	Complete bool            `json:"calleeComplete"`
	Callee   []calleeOfARow  `json:"callee"`
	Gaps     []gqlCalleeGaps `json:"calleeGaps"`
}

type calleeOfARow struct {
	Name  string  `json:"name"`
	Place *string `json:"place"`
	Key   *string `json:"stableKey"`
	Class *string `json:"fileClass"`
}

type gqlCalleeGaps struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Read   string `json:"read"`
}

func calleeRows(ctx context.Context, t *testing.T, rd query.Reader, s *gql.Session, args string) map[string]calleeRow {
	t.Helper()
	var v struct {
		Ops struct {
			Total int         `json:"total"`
			Rows  []calleeRow `json:"rows"`
		} `json:"ops"`
	}
	askGQL(ctx, t, rd, s, `{ ops(`+args+`) { total rows(first: 1000000) { id place op calleeComplete callee { name place stableKey fileClass } calleeGaps { kind reason read } } } }`, &v)
	require.Len(t, v.Ops.Rows, v.Ops.Total)
	out := map[string]calleeRow{}
	for _, r := range v.Ops.Rows {
		out[r.ID] = r
	}
	return out
}

// calleesTogether: what an operation can run, or is made of, is the same whether it is asked with every other operation
// or only with those of its kind, where no call stands beside the operation that makes what it calls.
func calleesTogether(ctx context.Context, t *testing.T, rd query.Reader) map[string]calleeRow {
	t.Helper()
	const all = `tests: true`
	together := calleeRows(ctx, t, rd, newSession(t), all)
	kinds := map[string]bool{}
	for _, r := range together {
		if len(r.Callee) > 0 || !r.Complete {
			kinds[r.Op] = true
		}
	}
	for kind := range kinds {
		for id, alone := range calleeRows(ctx, t, rd, newSession(t), all+`, op: [`+kind+`]`) {
			require.Equal(t, alone, together[id], "%s at %s, asked with its kind alone and with every operation", kind, alone.Place)
		}
	}
	return together
}

// TestGQL_CalleeBesideItsMaker: a call of a function value has the function, with its place and key, also where the
// operation that makes the value is asked in the same list, and so has that operation. Both had the name alone there,
// and the call said that it was complete: which end of the edge between the two is the call was read off which was asked.
// A call that runs one function then had, too, what any other call of that function may run (only and pick).
//
// Where a call makes the value (adder(3)(4)) both ends of what is followed are calls, and each has its own function. What
// no value of the graph makes, an object that can be called and a function with a part of its arguments, is open.
func TestGQL_CalleeBesideItsMaker(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		files map[string]string
		want  []string // place and kind of an operation, and where the function stands that it runs or is made of
	}{
		{name: "go", files: map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package main

func shares(n int) int {
	by := n
	run := func(d int) int {
		return d / by
	}
	by = 7
	defer func() { by = 0 }()
	return run(3) / by
}

func adder(n int) func(int) int {
	return func(m int) int { return n + m }
}

func main() {
	shares(2)
	adder(1)(
		2)
	either(3)
}

func first() func() int {
	return func() int { return 1 }
}

func second() func() int {
	return func() int { return 2 }
}

func either(n int) int {
	pick := first()
	if n > 1 {
		pick = second()
	}
	only := second()
	return pick() +
		only()
}
`}, want: []string{
			"m.go:5 Closure m.go:5", "m.go:10 Call m.go:5", // run
			"m.go:9 Call m.go:9", "m.go:9 Closure m.go:9", // the deferred one
			"m.go:14 Closure m.go:14", "m.go:19 Call m.go:13", "m.go:19 Call m.go:14", // adder(1)(2)
			"m.go:18 Call m.go:3", "m.go:21 Call m.go:32", // main
			"m.go:25 Closure m.go:25", "m.go:29 Closure m.go:29", "m.go:33 Call m.go:24", "m.go:35 Call m.go:28", "m.go:37 Call m.go:28", // either
			"m.go:38 Call m.go:25 m.go:29", "m.go:39 Call m.go:29",
		}},
		{name: "python", files: map[string]string{"main.py": `import functools


def adder(n):
    def add(m):
        return n + m
    return add


def scale(n, m):
    return n * m


class Box:
    def __init__(self, n):
        self.n = n

    def __call__(self, m):
        return self.n + m


def main():
    add = adder(1)
    print(add(2))
    print(adder(3)(4))
    double = functools.partial(scale, 2)
    print(double(5))
    box = Box(6)
    print(box(7))
    print(Box(8)(9))


main()
`}, want: []string{
			"main.py:5 Closure main.py:5", "main.py:23 Call main.py:4", "main.py:24 Call main.py:5",
			"main.py:25 Call main.py:4", "main.py:25 Call main.py:5",
			"main.py:26 FuncRef main.py:10", "main.py:27 Call open", // functools.partial
			"main.py:28 Call main.py:15", "main.py:29 Call open", "main.py:30 Call main.py:15", "main.py:30 Call open", // Box
			"main.py:14 Call main.py:14", "main.py:14 Closure main.py:14", "main.py:15 FuncRef main.py:15", "main.py:18 FuncRef main.py:18",
			"main.py:33 Call main.py:22",
		}},
		{name: "typescript", files: map[string]string{"package.json": `{"name": "app", "private": true}`, "main.ts": `function adder(n: number): (m: number) => number {
  return (m) => n + m;
}

function scale(n: number, m: number): number {
  return n * m;
}

const add = adder(1);
console.log(add(2));
console.log(adder(3)(4));
const double = scale.bind(null, 2);
console.log(double(5));
`}, want: []string{
			"main.ts:2 Closure main.ts:2", "main.ts:9 Call main.ts:1", "main.ts:10 Call main.ts:2",
			"main.ts:11 Call main.ts:1", "main.ts:11 Call main.ts:2",
			"main.ts:12 FuncRef main.ts:5", "main.ts:12 Call open", "main.ts:13 Call open", // bind, and the call of what it gives
			"main.ts:10 Call open", "main.ts:11 Call open", "main.ts:13 Call open", // console.log
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := heldfixture.Hold(t, c.files)
			require.Empty(t, h.Failed)
			var got []string
			for _, r := range calleesTogether(ctx, t, h.Reader) {
				line := r.Place + " " + r.Op
				if !r.Complete {
					got = append(got, line+" open")
					continue
				}
				slices.SortFunc(r.Callee, func(x, y calleeOfARow) int { return strings.Compare(x.Name, y.Name) })
				for _, f := range r.Callee {
					if f.Place != nil {
						require.NotNil(t, f.Key)
						line += " " + *f.Place
					} else if !strings.HasPrefix(f.Name, "py:") { // of a library
						line += " only the name " + f.Name
					} else {
						line = ""
					}
				}
				if len(r.Callee) > 0 && line != "" {
					got = append(got, line)
				}
			}
			require.ElementsMatch(t, c.want, got)
		})
	}
}
