package rust

import (
	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/artifact"
	"github.com/corbulo-ai/scrinia/internal/lang/rust/shapes"
	"github.com/corbulo-ai/scrinia/internal/localchain/published"
	"github.com/corbulo-ai/scrinia/internal/settingedit"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// codePackages are the packages of the code this stage's units run: its own and every package of this module it
// imports, directly or not, but the stored format, the runtime and the catalogue (codeversion.OfPackages;
// conformance TestCodePackagesCoverTheImports holds the list to the imports).
var codePackages = []codeversion.Package{
	{Path: "internal/lang/rust", Source: ownSource},
	{Path: "internal/featureset", Source: featureset.CodeSource()},
	{Path: "internal/lang", Source: lang.CodeSource()},
	{Path: "internal/lang/artifact", Source: artifact.CodeSource()},
	{Path: "internal/lang/rust/shapes", Source: shapes.CodeSource()},
	{Path: "internal/sqlread", Source: sqlread.CodeSource()},
	{Path: "internal/translate", Source: translate.CodeSource()},
	{Path: "internal/translate/treesitter", Source: treesitter.CodeSource()},
	{Path: "internal/localchain/published", Source: published.CodeSource()},
	{Path: "internal/settingedit", Source: settingedit.CodeSource()},
	{Path: "internal/withheld", Source: withheld.CodeSource()},
}

// CodePackages are the packages of the code this stage's units run (codePackages): what a version of code that runs
// this stage lists of it (registry.CodeSources, held.CodeSources).
func CodePackages() []codeversion.Package { return codePackages }
