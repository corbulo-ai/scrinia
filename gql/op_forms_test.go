package gql_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestGQL_OpForms: Op.typeForm, Op.iterSource and Op.spread give what the index holds of an operation, read from the source of
// the programs. A dynamic array of Solidity has one form in memory, where its length is fixed, and in storage, where it is not. Of a
// call that TypeScript spreads its arguments tell it, so spread says nothing of it.
func TestGQL_OpForms(t *testing.T) {
	t.Parallel()
	forms := slices.DeleteFunc(valueNames(model.TypeKindValues()), func(k string) bool { return k == model.TypeBasic.String() }) // type names that one
	require.ElementsMatch(t, forms, schemaEnum(t, "TypeForm"))
	require.ElementsMatch(t, valueNames(model.IterSourceValues()), schemaEnum(t, "IterSource"))
	for language, of := range map[string]struct {
		files map[string]string
		want  map[string]string // by the operation and its place, what the three say
	}{
		"go": {files: map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "a.go": `package m

func all(s []int, m map[string]int, c chan int, a [3]int, n int, t string, more ...int) []int {
	for range s {
	}
	for range m {
	}
	for range c {
	}
	for range a {
	}
	for range n {
	}
	for range t {
	}
	s = append(s, 1)
	s = append(s, more...)
	all(s, m, c, a, n, t, more...)
	return s
}
`}, want: map[string]string{
			"Param a.go:3 s": "Slice - -", "Param a.go:3 m": "Map - -", "Param a.go:3 c": "Chan - -", "Param a.go:3 a": "Array - -", "Param a.go:3 n": "- - -", "Param a.go:3 t": "- - -",
			"IterNext a.go:4": "- Slice -", "IterNext a.go:6": "- Map -", "IterNext a.go:8": "- Channel -", "IterNext a.go:10": "- Array -", "IterNext a.go:12": "- Integer -", "IterNext a.go:14": "- String -",
			"Append a.go:16": "Slice - false", "Append a.go:17": "Slice - true", "Call a.go:18": "Slice - true",
		}},
		"rust": {files: map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/lib.rs": `pub fn all(n: usize) {
    for _ in 0..n {}
    for _ in 2..n {}
    for _ in 0..=n {}
}
`}, want: map[string]string{"IterNext src/lib.rs:2": "- Integer -", "IterNext src/lib.rs:3": "- IntegerRange -", "IterNext src/lib.rs:4": "- IntegerRange -"}},
		"solidity": {files: map[string]string{"foundry.toml": "[profile.default]\nsrc = \"src\"\n", "src/A.sol": `pragma solidity ^0.8.20;
contract A {
    uint[] kept;
    function all(uint[] memory a) public {
        kept = a;
    }
}
`}, want: map[string]string{"Param src/A.sol:4 a": "Slice - -", "FieldWrite src/A.sol:5": "- - -"}},
		"typescript": {files: map[string]string{"package.json": `{"name": "m"}`, "a.ts": `function take(...of: number[]): void {}
export function all(o: object, s: number[]) {
  for (const k in o) { take(...s); }
}
`}, want: map[string]string{"IterDerived a.ts:3": "- Keys -", "Call a.ts:3": "- - -"}},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			var d struct {
				Ops gqlRows[struct {
					Op, Place                   string
					Local, TypeForm, IterSource *string
					Spread                      *bool
				}] `json:"ops"`
			}
			askGQL(t.Context(), t, languageReader(t, language, of.files), newSession(t), `{ ops { total rows(first: 1000) { op place local typeForm iterSource spread } } }`, &d)
			got := map[string]string{}
			for _, r := range d.Ops.Rows {
				key := r.Op + " " + r.Place
				if r.Op == "Param" && r.Local != nil {
					key += " " + *r.Local
				}
				if _, asked := of.want[key]; !asked {
					continue
				}
				text := func(s *string) string {
					if s == nil {
						return "-"
					}
					return *s
				}
				spread := "-"
				if r.Spread != nil {
					spread = map[bool]string{true: "true", false: "false"}[*r.Spread]
				}
				got[key] = text(r.TypeForm) + " " + text(r.IterSource) + " " + spread
			}
			require.Equal(t, of.want, got)
		})
	}
}
