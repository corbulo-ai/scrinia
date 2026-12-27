package golang

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A unit's package identity is its import path unless another directory declares the same path; then it holds the
// directory, and every unit that can load the package (directly or through an import's export data) names it by
// that identity.
func TestPlanPackageIDs(t *testing.T) {
	t.Parallel()
	type u struct {
		path, dir string
		variant   variant
		deps      []int
	}
	tests := []struct {
		name      string
		units     []u
		wantID    []string
		wantNamed []map[string]string
		wantClash [][]string
	}{
		{
			name: "one directory per path: every identity is the import path and no unit carries a table",
			units: []u{{path: "m/a", dir: "a"}, {path: "m/a", dir: "a", variant: variantInTest},
				{path: "m/a_test", dir: "a", variant: variantXTest, deps: []int{1}}, {path: "m/b", dir: "b", deps: []int{0}}},
			wantID:    []string{"m/a", "m/a", "m/a_test", "m/b"},
			wantNamed: []map[string]string{nil, nil, nil, nil},
			wantClash: [][]string{nil, nil, nil, nil},
		},
		{
			name: "two directories declare m; an importer and its importer name the one they load",
			units: []u{{path: "m", dir: "a"}, {path: "m", dir: "b"}, {path: "m/x", dir: "a/x", deps: []int{0}},
				{path: "m/x", dir: "b/x", deps: []int{1}}, {path: "top", dir: "top", deps: []int{2}}},
			wantID: []string{"m\x00a", "m\x00b", "m/x\x00a/x", "m/x\x00b/x", "top"},
			wantNamed: []map[string]string{{}, {}, {"m": "m\x00a"}, {"m": "m\x00b"},
				{"m": "m\x00a", "m/x": "m/x\x00a/x"}},
			wantClash: [][]string{{}, {}, {}, {}, {}},
		},
		{
			name: "a unit's own import names a shared package before what an imported unit loaded; the clash is listed",
			units: []u{{path: "m", dir: "a"}, {path: "m", dir: "b"}, {path: "via", dir: "via", deps: []int{1}},
				{path: "top", dir: "top", deps: []int{0, 2}}},
			wantID:    []string{"m\x00a", "m\x00b", "via", "top"},
			wantNamed: []map[string]string{{}, {}, {"m": "m\x00b"}, {"m": "m\x00a"}},
			wantClash: [][]string{{}, {}, {}, {"m"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := &plan{}
			for _, x := range tt.units {
				v := x.variant
				if v == 0 {
					v = variantProd
				}
				p.units = append(p.units, &unit{importPath: x.path, dir: x.dir, variant: v, deps: x.deps})
			}
			p.packageIDs()
			for i, un := range p.units {
				require.Equal(t, tt.wantID[i], un.pkgID, "unit %d", i)
				require.Equal(t, tt.wantNamed[i], un.pkgIDs, "unit %d", i)
				require.Equal(t, tt.wantClash[i], un.pkgClash, "unit %d", i)
				require.Equal(t, un.pkgID, un.identity()[0])
				require.Equal(t, un.pkgID, un.packageID(un.importPath))
				require.Equal(t, "fmt", un.packageID("fmt"), "a package outside the checkout is its import path")
			}
		})
	}
}
