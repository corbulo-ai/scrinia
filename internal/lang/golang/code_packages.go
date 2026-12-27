package golang

import (
	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/golang/stdlib"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// codePackages are the packages of the code this stage's units run: its own and every package of this module it
// imports, directly or not, but the stored format, the runtime and the catalogue (codeversion.OfPackages;
// conformance TestCodePackagesCoverTheImports holds the list to the imports).
var codePackages = []codeversion.Package{
	{Path: "internal/lang/golang", Source: ownSource},
	{Path: "internal/lang", Source: lang.CodeSource()},
	{Path: "internal/lang/golang/stdlib", Source: stdlib.CodeSource()},
	{Path: "internal/sqlread", Source: sqlread.CodeSource()},
	{Path: "internal/translate", Source: translate.CodeSource()},
}

// CodePackages are the packages of the code this stage's units run (codePackages): what a version of code that runs
// this stage lists of it (registry.CodeSources, held.CodeSources).
func CodePackages() []codeversion.Package { return codePackages }
