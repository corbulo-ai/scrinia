package libfetch

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/osv"
	"github.com/corbulo-ai/scrinia/internal/registry"
)

// malicious are the package versions an OSV report lists with a malicious-package advisory (an OSV record whose id
// or one of whose aliases starts with "MAL-", osv.IsMalicious), each with those advisory ids: such a version is never
// fetched.
//
// libfetch never queries OSV itself. The report (osv.Read) is the one the dependency advisory lane already reads: the
// pinned osv-scanner's JSON report over the same checkout's lockfiles, the lockfiles that select the versions fetched
// here. osv-scanner lists only packages with advisories, so a version the report does not name has none.
type malicious map[pkgKey][]string

// pkgKey is one package version in libfetch's ecosystem names.
type pkgKey struct {
	eco, module, version string
}

// osvEcosystems maps an OSV ecosystem name to libfetch's.
var osvEcosystems = map[string]string{"Go": ecoGo, "npm": ecoNPM, "crates.io": ecoCrates, "PyPI": ecoPyPI, "Maven": ecoMaven}

// readMalicious reads an osv-scanner JSON report (osv.Read: a package with no name, version or ecosystem is an
// error). A malicious advisory in an ecosystem libfetch does not know is an error (never skipped: it could be a
// version on the list). A PyPI name is compared in its PEP 503 normal form, as the plan writes it.
func readMalicious(r io.Reader) (malicious, error) {
	rep, err := osv.Read(r)
	if err != nil {
		return nil, err
	}
	langs, err := registry.Languages()
	if err != nil {
		return nil, err
	}
	out := malicious{}
	for _, res := range rep.Results {
		for _, p := range res.Packages {
			pk := p.Package
			var ids []string
			for _, v := range p.Vulnerabilities {
				if osv.IsMalicious(v.ID, v.Aliases) {
					ids = append(ids, v.ID)
				}
			}
			if len(ids) == 0 {
				continue
			}
			eco, ok := osvEcosystems[pk.Ecosystem]
			if !ok {
				return nil, fmt.Errorf("the OSV report lists %s %s@%s as malicious (%s), an ecosystem libfetch does not name",
					pk.Ecosystem, pk.Name, pk.Version, strings.Join(ids, ", "))
			}
			k := pkgKey{eco: eco, module: pk.Name, version: pk.Version}
			if lib, _, ok := lang.AdvisoryLibraryOf(langs, pk.Ecosystem, pk.Name, pk.Version); ok {
				k.version = lib.Version // as the language's lockfile spells it (a Go module's "v")
			}
			if eco == ecoPyPI {
				k.module = registry.PyPIName(pk.Name)
			}
			out[k] = append(out[k], ids...)
			sort.Strings(out[k])
		}
	}
	return out, nil
}

// of is the malicious advisories of it, nil when none.
func (m malicious) of(it item) []string {
	k := pkgKey{eco: it.eco, module: it.module, version: it.version}
	if it.eco == ecoPyPI {
		k.module = registry.PyPIName(it.module)
	}
	return m[k]
}
