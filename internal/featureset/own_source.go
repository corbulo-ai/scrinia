package featureset

import "embed"

// ownSource is this package's own Go: the input of its code version (codeversion.Of), never another package's.
//
//go:embed *.go
var ownSource embed.FS

// CodeSource is this package's own Go, for the code version of the stages that run it.
func CodeSource() embed.FS { return ownSource }
