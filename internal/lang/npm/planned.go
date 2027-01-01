package npm

import (
	"net/url"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// Ecosystem is the ecosystem of a package version, as the held directory and the library units name it.
const Ecosystem = "npm"

// DefaultRegistries are the hosts of the default npm registry as lockfiles name it (npm's and yarn's mirror of it).
var DefaultRegistries = map[string]bool{"registry.npmjs.org": true, "registry.yarnpkg.com": true, "registry.npmjs.com": true}

// Planned is pin p as a planned library: the version with its lock entry's integrity. An entry installed from a
// registry other than the default one names that registry; one installed from anything else (a git URL, a tarball
// URL outside a registry's layout, a path) cannot be fetched by hash from a registry, and says where it comes from.
func (p Pin) Planned() lang.PlannedLibrary {
	out := lang.PlannedLibrary{Library: lang.Library{Ecosystem: Ecosystem, Module: p.Name, Version: p.Version, Hash: p.Integrity}}
	if p.Berry != nil && p.protocol != "" {
		p.plannedBerry(&out)
		return out
	}
	if p.Resolved == "" {
		return out
	}
	archive := "/" + p.Name + "/-/" + path.Base(p.Name) + "-" + p.Version + ".tgz" // a registry's path of the version's archive
	u, err := url.Parse(p.Resolved)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || p.Version == p.Resolved:
		out.NotFetchable = "its lock entry installs it from " + p.Resolved + ", which is no registry"
	case !strings.HasSuffix(u.Path, archive):
		out.NotFetchable = "its lock entry installs it from " + p.Resolved + ", which is no registry's archive of " + p.Name + "@" + p.Version
	case !DefaultRegistries[u.Host]:
		out.Registry = u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path, archive)
	}
	return out
}

// plannedBerry completes the planned library of a Yarn Berry entry by its resolution's protocol. An npm: entry is
// the version from the project's npm registry (.yarnrc.yml; Yarn's default is a mirror of npm's), its Hash the
// lock's checksum (lang.YarnChecksumPrefix). Every other protocol installs something no registry serves by name
// and version, and says which.
func (p Pin) plannedBerry(out *lang.PlannedLibrary) {
	_, rest, _ := strings.Cut(p.Resolved, "@"+p.protocol+":")
	switch p.protocol {
	case "npm":
		reg := p.Berry.registryOf(p.Name)
		if p.Berry.rcErr != "" {
			out.NotFetchable = "its registry is unknown: " + p.Berry.rcErr
			return
		}
		if reg == "" {
			return
		}
		u, err := url.Parse(reg)
		switch {
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			out.NotFetchable = "its lock entry installs it from the npm registry " + reg + " (.yarnrc.yml), which is not a registry URL"
		case !DefaultRegistries[u.Host]:
			out.Registry = strings.TrimSuffix(reg, "/")
		}
	case "workspace":
		out.NotFetchable = "its lock entry is the workspace package " + rest + " (workspace:): the checkout's own code, not a registry's"
	case "patch":
		out.NotFetchable = "its lock entry installs it with a repository patch applied (" + p.Resolved +
			"): the registry's version plus the checkout's patch, and applying patches is not supported"
	case "portal", "link", "file":
		out.NotFetchable = "its lock entry takes it from the path " + rest + " (" + p.protocol + ":), which is no registry"
	default:
		out.NotFetchable = "its lock entry installs it from " + p.Resolved + " (" + p.protocol + ":), which is no registry"
	}
}
