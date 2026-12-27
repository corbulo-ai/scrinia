// Package npm reads what the npm registry's clients write beside a project (npm, Yarn, pnpm, Bun): their lockfiles, the
// version a lockfile installs a package at for one importer, and the JSON their files are in. It belongs to no language:
// every language whose projects install packages with one of these clients builds on it.
package npm

import (
	"embed"
	"io/fs"
)

// ownSource is this package's own Go: the input of its code version (codeversion.Of), never another package's.
//
//go:embed *.go
var ownSource embed.FS

// CodeSource is this package's own Go: a stage whose work runs this package lists it in its code version
// (codeversion.OfPackages).
func CodeSource() fs.FS { return ownSource }
