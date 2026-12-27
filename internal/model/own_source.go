package model

import (
	"embed"
	"io/fs"
)

// ownSource is this package's own Go: the input of its code version (codeversion.Of), never another package's.
//
//go:embed *.go
var ownSource embed.FS

// Source is the model's own Go: what a record whose keys the model's helpers write is named by (store's modelCode).
func Source() fs.FS { return ownSource }
