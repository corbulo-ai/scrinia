package settingedit

import "embed"

// ownSource is this package's own Go: the input of the code version of whoever runs it (codeversion.Of).
//
//go:embed *.go
var ownSource embed.FS

// CodeSource is ownSource, for a stage that lists this package's code.
func CodeSource() embed.FS { return ownSource }
