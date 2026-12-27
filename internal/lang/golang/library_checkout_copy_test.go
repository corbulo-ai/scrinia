package golang

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// A repository can hold a copy of a library it also requires (a test fixture of the library's source, with the
// library's own go.mod): no go.mod replace or go.work wires the copy, so the go command builds the requirement from
// the required version, never from the copy. Read from the sources: the held v1.0.0's F returns a string, the copy's
// returns an int, so m.go type-checks only against the held library. A checkout module the importer does not require
// is still the checkout copy, by convention. Two copies and a requirement: the requirement still chooses the held version.
func TestRequiredLibraryIsNotTheCheckoutsCopy(t *testing.T) {
	for _, tc := range []struct {
		name, require string
		basis         string
		copies        int
		errs          bool
	}{
		{name: "required and held", require: "require example.com/lib v1.0.0\n", copies: 1, basis: "Resolved"},
		{name: "required, two copies", require: "require example.com/lib v1.0.0\n", copies: 2, basis: "Resolved"},
		{name: "not required", require: "", copies: 1, basis: "Convention", errs: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"go.mod": "module example.com/m\n\ngo 1.25\n\n" + tc.require,
				"m.go":   "package m\n\nimport \"example.com/lib\"\n\nfunc Use() string { return lib.F() }\n",
			}
			for i := range tc.copies {
				for name, body := range libAt("example.com/lib", "int") {
					files[fmt.Sprintf("fixture%d/libs/example.com/lib/%s", i, name)] = body
				}
			}
			holdFixture(files, "example.com/lib", "v1.0.0", libAt("example.com/lib", "string"))
			tr := translateAll(t, files)
			m := recordOf(t, tr, "example.com/m")
			var im *importRecord
			for i := range m.Imports {
				if m.Imports[i].Path == "example.com/lib" {
					im = &m.Imports[i]
				}
			}
			require.NotNil(t, im)
			require.Equal(t, tc.basis, im.Basis, "%+v", *im)
			if tc.errs {
				require.NotEmpty(t, m.Errors)
			} else {
				require.Empty(t, m.Errors, "m type-checks against the held library's F")
			}
		})
	}
}
