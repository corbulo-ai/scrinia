package rust

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// glueUnit is a body translation over crate c whose structs are fields (struct name → its fields' types, by name)
// and whose types named in dropped have a Drop impl.
func glueUnit(fields map[string][]string, dropped ...string) *bx {
	drop := entry{crate: "core", path: "ops::drop::Drop"}
	e := &env{fields: map[string][]fieldSig{}, byTrait: map[string][]*implRec{}, crate: "c"}
	for s, fs := range fields {
		e.fields[s] = []fieldSig{} // a struct with no fields still has its (empty) field list
		for i, f := range fs {
			e.fields[s] = append(e.fields[s], fieldSig{name: fmt.Sprintf("f%d", i), t: glueType(f)})
		}
	}
	for _, s := range dropped {
		k := traitID{drop.crate, drop.path}.key()
		e.byTrait[k] = append(e.byTrait[k], &implRec{pat: glueType(s), owner: s, crate: "c", trait: "Drop", tid: traitID{drop.crate, drop.path}})
	}
	return &bx{typer: &typer{unitID: "c"}, e: e,
		us: &unitShapes{set: &shapeSet{items: map[string]entry{"ops::Drop": drop}}, envs: map[string]*env{}}}
}

func glueType(name string) *rt {
	return &rt{kind: model.TypeNamed, sym: &translate.SymSpec{Kind: model.SymType, Pkg: "c", Name: name}}
}

// The drop glue of a type whose fields share types (a DAG: T0 holds two T1, each holding two T2, …) is read once
// per type, not once per path to it: the types read grow linearly with the DAG's depth, where the per-path unfolding
// grew 2^depth (counted work, never time).
func TestDropGlueGrowsLinearly(t *testing.T) {
	t.Parallel()
	work := func(n int) int {
		fields := map[string][]string{fmt.Sprintf("T%d", n): nil}
		for i := range n {
			next := fmt.Sprintf("T%d", i+1)
			fields[fmt.Sprintf("T%d", i)] = []string{next, next}
		}
		x := glueUnit(fields)
		steps, why := x.dropGlue(glueType("T0"), map[string]bool{})
		require.Empty(t, steps)
		require.Equal(t, model.ReasonInvalid, why, "no type of the DAG needs drops")
		return x.glues
	}
	for _, n := range []int{8, 16} {
		require.LessOrEqual(t, float64(work(2*n)), 2.2*float64(work(n)), "types read at depth %d vs %d", 2*n, n)
	}
}

// A type's glue reached through a cycle is cut short by the guard (its own type, met again, adds nothing); that
// cut answer is never reused where the type's full glue is asked for: every order of asks gives each type the glue
// a fresh translation gives it.
func TestDropGlueCycleCutIsNotReused(t *testing.T) {
	t.Parallel()
	fields := map[string][]string{"A": {"B"}, "B": {"A", "D"}, "D": nil}
	dropped := []string{"A", "D"}
	type answer struct {
		steps []dropStep
		why   model.Reason
	}
	fresh := map[string]answer{}
	for _, s := range []string{"A", "B", "D"} {
		steps, why := glueUnit(fields, dropped...).dropGlue(glueType(s), map[string]bool{})
		fresh[s] = answer{steps, why}
	}
	require.Len(t, fresh["B"].steps, 2, "B drops its A (A's own Drop) and its D")
	require.Len(t, fresh["A"].steps, 2, "A drops itself, then its B's D (B's A is A again: cut)")
	for _, order := range [][]string{{"A", "B", "D"}, {"B", "A", "D"}, {"D", "B", "A"}, {"B", "B", "A", "A"}} {
		x := glueUnit(fields, dropped...)
		for _, s := range order {
			steps, why := x.dropGlue(glueType(s), map[string]bool{})
			require.Equal(t, fresh[s], answer{steps, why}, "%s asked in order %v", s, order)
		}
	}
}
