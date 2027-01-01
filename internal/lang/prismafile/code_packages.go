package prismafile

import (
	"embed"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang/prismaschema"
	"github.com/corbulo-ai/scrinia/internal/lang/sqlfile"
)

// ownSource is this package's own Go: the input of its code version (codeversion.Of), never another package's.
//
//go:embed *.go
var ownSource embed.FS

// codePackages are the packages of the code this stage's units run: its own and every package of this module it imports, directly or not
// (codeversion.OfPackages; conformance TestCodePackagesCoverTheImports holds the list to the imports).
var codePackages = append([]codeversion.Package{
	{Path: "internal/lang/prismafile", Source: ownSource},
	{Path: "internal/lang/prismaschema", Source: prismaschema.CodeSource()},
}, sqlfile.CodePackages()...)

// CodePackages are the packages of the code this stage's units run (codePackages).
func CodePackages() []codeversion.Package { return codePackages }
