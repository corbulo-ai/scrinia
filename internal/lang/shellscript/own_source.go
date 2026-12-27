package shellscript

import "embed"

// ownSource is this package's own Go: the input of its code version (codeversion.Of), never another package's.
//
//go:embed *.go
var ownSource embed.FS
