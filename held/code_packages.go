package held

import (
	"io/fs"

	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// CodeSources are the packages of the code the held graph runs, by path, this package's own included (memgraph's
// codePackages): what a version of code that reads through it lists of it (detect.codePackages; conformance
// TestCodePackagesCoverTheImports holds it to the imports).
func CodeSources() map[string]fs.FS {
	out := map[string]fs.FS{"held": ownSource}
	for _, p := range memgraph.CodePackages() {
		out[p.Path] = p.Source
	}
	return out
}
