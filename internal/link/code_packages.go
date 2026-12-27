package link

import (
	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/localchain"
	"github.com/corbulo-ai/scrinia/internal/localchain/published"
	"github.com/corbulo-ai/scrinia/internal/osv"
	"github.com/corbulo-ai/scrinia/internal/settingedit"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/shellrun"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// codePackages are the packages of the code this stage's units run: its own and every package of this module it
// imports, directly or not, but the stored format, the runtime and the catalogue (codeversion.OfPackages;
// conformance TestCodePackagesCoverTheImports holds the list to the imports).
var codePackages = []codeversion.Package{
	{Path: "internal/link", Source: ownSource},
	{Path: "internal/buildstep", Source: buildstep.CodeSource()},
	{Path: "internal/featureset", Source: featureset.CodeSource()},
	{Path: "internal/lang", Source: lang.CodeSource()},
	{Path: "internal/localchain", Source: localchain.CodeSource()},
	{Path: "internal/localchain/published", Source: published.CodeSource()},
	{Path: "internal/osv", Source: osv.CodeSource()},
	{Path: "internal/settingedit", Source: settingedit.CodeSource()},
	{Path: "internal/shellline", Source: shellline.CodeSource()},
	{Path: "internal/shellrun", Source: shellrun.CodeSource()},
	{Path: "internal/sqlread", Source: sqlread.CodeSource()},
	{Path: "internal/withheld", Source: withheld.CodeSource()},
}
