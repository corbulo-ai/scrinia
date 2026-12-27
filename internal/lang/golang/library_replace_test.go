package golang

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// replaceRepo requires example.com/lib v1.0.0 with the replace lines given, and calls lib.F as a string.
func replaceRepo(replace string) map[string]string {
	return map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire example.com/lib v1.0.0\n\n" + replace + "\n",
		"m.go":   "package m\n\nimport \"example.com/lib\"\n\nfunc Use() string { return lib.F() }\n",
	}
}

// libAt is example.com/lib whose F returns result (its go.mod declaring the module path mod).
func libAt(mod, result string) map[string]string {
	return map[string]string{
		"go.mod": "module " + mod + "\n\ngo 1.21\n",
		"lib.go": "package lib\n\nfunc F() " + result + " { return *new(" + result + ") }\n",
	}
}

// A go.mod replace says which module version's code a requirement builds with (the go command's replace directive):
// the import resolves to that version's source, never to the required one's. Read from the sources: v1.0.0's F
// returns an int, the code that builds (v1.1.0, or the fork example.com/fork v1.0.0) returns a string, so m.go
// type-checks only against the replacement. A version-specific replace applies only at its version: at another the
// requirement's own code builds. A replace naming a directory outside the checkout leaves the import unresolved: the
// code that builds is not in the run, and the held required version is not it.
func TestGoModReplaceSelectsTheReplacementsCode(t *testing.T) {
	for _, tc := range []struct {
		name, replace, root string
		errs                bool // m's type check fails (the required version's F, an int, is the one read)
	}{
		{name: "version", replace: "replace example.com/lib v1.0.0 => example.com/lib v1.1.0", root: "@lib/go/example.com/lib@v1.1.0/"},
		{name: "every version", replace: "replace example.com/lib => example.com/lib v1.1.0", root: "@lib/go/example.com/lib@v1.1.0/"},
		{name: "fork", replace: "replace example.com/lib => example.com/fork v1.0.0", root: "@lib/go/example.com/fork@v1.0.0/"},
		{name: "another version", replace: "replace example.com/lib v0.9.0 => example.com/lib v1.1.0", root: "@lib/go/example.com/lib@v1.0.0/", errs: true},
		{name: "directory outside", replace: "replace example.com/lib => ../lib", errs: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := replaceRepo(tc.replace)
			holdFixture(files, "example.com/lib", "v1.0.0", libAt("example.com/lib", "int"))
			holdFixture(files, "example.com/lib", "v1.1.0", libAt("example.com/lib", "string"))
			holdFixture(files, "example.com/fork", "v1.0.0", libAt("example.com/lib", "string"))
			tr := translateAll(t, files)
			m := recordOf(t, tr, "example.com/m")
			if tc.errs {
				require.NotEmpty(t, m.Errors)
			} else {
				require.Empty(t, m.Errors)
			}
			if tc.root == "" {
				require.Equal(t, []string{"example.com/m"}, unitPaths(tr))
				return
			}
			require.Equal(t, []string{"example.com/lib", "example.com/m"}, unitPaths(tr))
			require.Equal(t, []string{"F"}, topDecls(t, tr, tc.root+"lib.go"))
		})
	}
}
