package translate

import (
	"embed"
	"io/fs"
)

// ownSource is this package's own Go: the input of its code version (codeversion.Of), never another package's.
//
//go:embed *.go
var ownSource embed.FS

// CodeSource is this package's own Go (a helper the languages call): a stage whose work runs this package lists it in its code version
// (codeversion.OfPackages).
func CodeSource() fs.FS { return ownSource }
