package python

import (
	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/kit/lower"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
	"github.com/corbulo-ai/scrinia/internal/localchain/published"
	"github.com/corbulo-ai/scrinia/internal/settingedit"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// codePackages are the packages of the code this stage's units run: its own and every package of this module it
// imports, directly or not, but the stored format, the runtime and the catalogue (codeversion.OfPackages;
// conformance TestCodePackagesCoverTheImports holds the list to the imports).
var codePackages = []codeversion.Package{
	{Path: "internal/lang/python", Source: ownSource},
	{Path: "internal/kit/ctree", Source: ctree.CodeSource()},
	{Path: "internal/kit/front", Source: front.CodeSource()},
	{Path: "internal/kit/lower", Source: lower.CodeSource()},
	{Path: "internal/lang", Source: lang.CodeSource()},
	{Path: "internal/lang/python/pyemit", Source: pyemit.CodeSource()},
	{Path: "internal/sqlread", Source: sqlread.CodeSource()},
	{Path: "internal/translate", Source: translate.CodeSource()},
	{Path: "internal/localchain/published", Source: published.CodeSource()},
	{Path: "internal/settingedit", Source: settingedit.CodeSource()},
	{Path: "internal/withheld", Source: withheld.CodeSource()},
}

// CodePackages are the packages of the code this stage's units run (codePackages): what a version of code that runs
// this stage lists of it (registry.CodeSources, held.CodeSources).
func CodePackages() []codeversion.Package { return codePackages }
