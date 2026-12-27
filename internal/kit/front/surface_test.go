package front

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// unitPkg is the build unit the test's classes are declared under.
const unitPkg = "lang/program"

// TestMethodSetsSurface: the surface lists each class of a written file with its methods (each naming its owner's
// declaration), and a method whose owner no written file declares is no row: its set is open.
func TestMethodSetsSurface(t *testing.T) {
	tests := []struct {
		name     string
		files    []*ctree.File
		byName   bool
		want     map[string][]string // class → its methods, "name owner"
		wantOpen map[string]bool
		none     bool
	}{
		{name: "no class: no surface", files: []*ctree.File{{Path: "m.py"}}, none: true},
		{
			name: "own and inherited methods",
			files: []*ctree.File{{Path: "m.py", Types: []*ctree.Type{
				{Name: "m.A", MethodSet: []ctree.MethodRef{{Name: "a", Owner: "m.A"}}},
				{Name: "m.B", MethodSet: []ctree.MethodRef{{Name: "b", Owner: "m.B"}, {Name: "a", Owner: "m.A"}}, MethodSetOpen: true},
			}}},
			byName:   true,
			want:     map[string][]string{"m.A": {"a m.A"}, "m.B": {"b m.B", "a m.A"}},
			wantOpen: map[string]bool{"m.A": false, "m.B": true},
		},
		{
			name: "an owner no written file declares",
			files: []*ctree.File{{Path: "n.py", Types: []*ctree.Type{
				{Name: "n.C", MethodSet: []ctree.MethodRef{{Name: "c", Owner: "n.C"}, {Name: "a", Owner: "m.A"}}},
			}}},
			want:     map[string][]string{"n.C": {"c n.C"}},
			wantOpen: map[string]bool{"n.C": true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ms := &methodSets{pkg: unitPkg, byName: tt.byName, declared: map[string]bool{}}
			for _, f := range tt.files {
				ms.add(f)
			}
			s := ms.surface()
			if tt.none {
				require.Nil(t, s)
				return
			}
			require.NotNil(t, s)
			require.Equal(t, tt.byName, s.ByName == 1)
			str := func(x model.StrIx) string { return s.Strings.At(x) }
			got, open := map[string][]string{}, map[string]bool{}
			for r, sy := range s.Named.Sym {
				cls := str(s.Syms.Name[sy])
				require.Equal(t, unitPkg, str(s.Syms.Pkg[sy]))
				require.Equal(t, model.StableKey{Package: unitPkg, Name: cls}.Hash(), s.Named.Key[r])
				require.NotZero(t, s.Named.Flags[r]&model.SurfaceClass)
				open[cls] = s.Named.Flags[r]&model.SurfaceOpenMethods != 0
				sp := s.Named.Value[r]
				var ms []string
				for j := sp.Off; j < sp.Off+sp.N; j++ {
					d := s.Methods.Decl[j]
					require.Equal(t, str(s.Methods.Name[j]), str(s.Syms.Name[d]))
					ms = append(ms, str(s.Methods.Name[j])+" "+str(s.Syms.Recv[d]))
				}
				got[cls] = ms
			}
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.wantOpen, open)
		})
	}
}
