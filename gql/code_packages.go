package gql

import (
	"io/fs"

	"github.com/corbulo-ai/scrinia/gql/callertest"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/localchain/published"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// CodeSources are the packages of the code the GraphQL interface runs, by path, this package's own included: what a
// version of code that asks through it lists of it (detect.codePackages; conformance TestCodePackagesCoverTheImports
// holds it to the imports).
func CodeSources() map[string]fs.FS {
	out := held.CodeSources()
	out["gql"] = ownSource
	out["internal/localchain/published"] = published.CodeSource()
	out["gql/callertest"] = callertest.CodeSource()
	out["internal/shellline"] = shellline.CodeSource()
	out["internal/withheld"] = withheld.CodeSource()
	return out
}
