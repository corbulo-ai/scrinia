package run

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRestrict_keepsTheDependencyClosure(t *testing.T) {
	s := Step{Units: []Spec{
		{ID: UnitID{Name: "a"}},
		{ID: UnitID{Name: "b"}, Deps: []int{0}},
		{ID: UnitID{Name: "c"}},
		{ID: UnitID{Name: "d"}, Deps: []int{1, 2}},
		{ID: UnitID{Name: "e"}, Deps: []int{3}},
	}}
	r := Restrict(s, []int{3})
	var names []string
	for _, u := range r.Units {
		names = append(names, u.ID.Name)
	}
	require.Equal(t, []string{"a", "b", "c", "d"}, names)
	require.Equal(t, []int{0}, r.Units[1].Deps)
	require.Equal(t, []int{1, 2}, r.Units[3].Deps)
	require.True(t, r.Units[3].Rerun)
	require.False(t, r.Units[0].Rerun)
}
