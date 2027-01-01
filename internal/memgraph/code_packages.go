package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/localchain"
	"github.com/corbulo-ai/scrinia/internal/localchain/published"
	"github.com/corbulo-ai/scrinia/internal/osv"
	"github.com/corbulo-ai/scrinia/internal/pathlang"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/settingedit"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/shellrun"
	"github.com/corbulo-ai/scrinia/internal/similar"
	"github.com/corbulo-ai/scrinia/internal/spelling"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// codePackages are the packages of the code this stage's units run: its own and every package of this module it
// imports, directly or not, but the stored format, the runtime and the catalogue (codeversion.OfPackages;
// conformance TestCodePackagesCoverTheImports holds the list to the imports).
var codePackages = []codeversion.Package{
	{Path: "internal/memgraph", Source: ownSource},
	{Path: "internal/buildstep", Source: buildstep.CodeSource()},
	{Path: "internal/cellbind", Source: cellbind.CodeSource()},
	{Path: "internal/derive", Source: derive.CodeSource()},
	{Path: "internal/featureset", Source: featureset.CodeSource()},
	{Path: "internal/graphaccess", Source: graphaccess.CodeSource()},
	{Path: "internal/lang", Source: lang.CodeSource()},
	{Path: "internal/link", Source: link.CodeSource()},
	{Path: "internal/localchain", Source: localchain.CodeSource()},
	{Path: "internal/localchain/published", Source: published.CodeSource()},
	{Path: "internal/osv", Source: osv.CodeSource()},
	{Path: "internal/pathlang", Source: pathlang.CodeSource()},
	{Path: "internal/query", Source: query.CodeSource()},
	{Path: "internal/settingedit", Source: settingedit.CodeSource()},
	{Path: "internal/shellline", Source: shellline.CodeSource()},
	{Path: "internal/shellrun", Source: shellrun.CodeSource()},
	{Path: "internal/similar", Source: similar.CodeSource()},
	{Path: "internal/spelling", Source: spelling.CodeSource()},
	{Path: "internal/sqlread", Source: sqlread.CodeSource()},
	{Path: "internal/translate", Source: translate.CodeSource()},
	{Path: "internal/withheld", Source: withheld.CodeSource()},
}

// CodePackages are the packages of the code this stage's units run (codePackages): what a version of code that runs
// this stage lists of it (registry.CodeSources, held.CodeSources).
func CodePackages() []codeversion.Package { return codePackages }
