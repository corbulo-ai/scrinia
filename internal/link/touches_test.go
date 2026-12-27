package link

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// A link unit's lookup in a package outside its touches is a TouchError naming the package, a library's too (whether
// a path has repository units is known only for the touched paths); a lookup inside them is not.
func TestLookupOutsideTouches(t *testing.T) {
	t.Parallel()
	r := &store.RepoRecord{}
	in := model.NewInterner(&r.Strings)
	for _, p := range []string{"example/a", "example/b"} {
		u := &r.Units
		u.Path, u.Config, u.Variant = append(u.Path, in.Intern(p)), append(u.Config, in.Intern("c")), append(u.Variant, in.Intern("v"))
		u.Dir, u.Kind = append(u.Dir, in.Intern(p)), append(u.Kind, model.LinkUnitRepo)
	}
	lk := newLookup(r)
	lk.touches = map[string]bool{"example/a": true, "fmt": true}
	lk.resolve(nil, sym{kind: model.SymFunction, pkg: "example/a", name: "f"})
	lk.resolve(nil, sym{kind: model.SymFunction, pkg: "fmt", name: "Println"})
	require.NoError(t, lk.touchErr("u"))
	lk.typ("example/b", "T")
	lk.resolve(nil, sym{kind: model.SymFunction, pkg: "os", name: "Exit"})
	err := lk.touchErr("u")
	var te *TouchError
	require.True(t, errors.As(err, &te), "%v", err)
	require.Equal(t, []string{"example/b", "os"}, te.Paths)
}
