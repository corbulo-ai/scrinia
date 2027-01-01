package typescript

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// manifests are the checkout's package manifests, configs, workspaces, package links and lockfiles: every one is a
// file of the census, so a change to any re-plans resolution (each resolve unit's key holds the manifests its
// resolutions read).
type manifests struct {
	pkgs       map[string]*pkgJSON          // by package.json path
	schemas    []string                     // the files that a client of a database is written from (generated_client.go)
	raw        map[string]*rawConfig        // tsconfig and jsconfig files by path
	configs    map[string]*config           // the same, resolved over their extends chains
	workspaces []*workspace                 // in root order
	links      map[string]map[string]string // directory → package name → linked package directory (its node_modules)
	locks      npm.Lockfiles                // in path order
	sources    map[string]bool              // source files of the language (what a resolution may land on)
	settings   []managerSetting             // what the files of the tools that run scripts say of what they run (manager_settings.go, ts_node.go)
	outputs    []outputLayout               // where the configurations write their build, in path order (readOutputs)
	content    map[string][]byte            // manifest bytes by path (their hashes enter unit keys)
	lib        *libraries                   // the library packages and files resolutions may land on (library.go)
}

// pkgAt is the package manifest at path p: the repository's, else a library package's (nil when none).
func (m *manifests) pkgAt(p string) *pkgJSON {
	if pk := m.pkgs[p]; pk != nil {
		return pk
	}
	return m.lib.pkg(p)
}

// readManifests reads every manifest among the files. A manifest that does not parse is kept with its error; a
// file that cannot be read stops the run (the checkout changed under it).
func readManifests(ctx context.Context, files []lang.File, src lang.Source) (*manifests, error) {
	m := &manifests{pkgs: map[string]*pkgJSON{}, raw: map[string]*rawConfig{}, configs: map[string]*config{},
		links: map[string]map[string]string{}, sources: map[string]bool{}, content: map[string][]byte{}}
	var wsFiles, lockFiles []string
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.Role == lang.RoleSource {
			m.sources[f.Path] = true
			continue
		}
		if f.Role != lang.RoleManifest || f.Class != model.CodeClassConfig {
			continue
		}
		base := path.Base(f.Path)
		read := func() ([]byte, error) {
			b, err := src.Read(f.Path)
			if err == nil {
				m.content[f.Path] = b
			}
			return b, err
		}
		switch {
		case base == "package.json":
			b, err := read()
			if err != nil {
				return nil, err
			}
			m.pkgs[f.Path] = readPackageJSON(f.Path, b)
		case isConfigName(base):
			b, err := read()
			if err != nil {
				return nil, err
			}
			m.raw[f.Path] = readRawConfig(f.Path, b)
		case base == "pnpm-workspace.yaml" || base == "lerna.json":
			if _, err := read(); err != nil {
				return nil, err
			}
			wsFiles = append(wsFiles, f.Path)
		case base == "index.html" || base == "nest-cli.json":
			if _, err := read(); err != nil {
				return nil, err
			}
		case npm.LockNames[base]:
			if _, err := read(); err != nil {
				return nil, err
			}
			lockFiles = append(lockFiles, f.Path)
		case base == npmrcName:
			b, err := read()
			if err != nil {
				return nil, err
			}
			m.settings = append(append(m.settings, readNpmrc(f.Path, b)...), readRegistries(f.Path, b)...)
		case isSchema(base):
			if _, err := read(); err != nil {
				return nil, err
			}
			m.schemas = append(m.schemas, f.Path)
		case base == npm.YarnrcName:
			if _, err := read(); err != nil {
				return nil, err
			}
		}
	}
	m.readWorkspaces(wsFiles)
	m.linkPackages()
	for _, p := range lockFiles {
		if path.Base(p) == npm.BunBinaryLock && m.content[join(dirOf(p), npm.BunLock)] != nil {
			continue // Bun reads the text lockfile beside it
		}
		l := npm.ReadLockfile(p, m.content[p])
		if l.Berry != nil {
			m.readBerryProject(l)
		}
		m.locks = append(m.locks, l)
		m.settings = append(m.settings, lockManager(l, m.content[p])...)
	}
	projects := sortedKeys(m.raw)
	if err := m.readBases(ctx, projects, src); err != nil {
		return nil, err
	}
	for _, p := range projects {
		m.configs[p] = m.resolveConfig(m.raw[p])
		m.settings = append(m.settings, m.tsNodeSettings(p)...)
	}
	return m, nil
}

// readBases reads the configuration bases the extends chains of the project configs name that are no tsconfig or
// jsconfig file by name: TypeScript reads any JSON file an extends names (a workspace package's shared base,
// "@scope/tsconfig/react-library.json"). A base is read from the checkout when a chain names it, not claimed by the
// census (claiming every JSON file would take another language's, Solidity's ABI files); its bytes enter the keys of
// the configurations that extend it (configHash), so a change to it re-runs them. It is no project configuration
// itself. A base names its own bases in turn; the chains are read to their ends (a cycle is resolveConfig's
// Configuration error). A candidate that is not in the checkout is no base: the next candidate is tried.
func (m *manifests) readBases(ctx context.Context, projects []string, src lang.Source) error {
	queue := append([]string{}, projects...)
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		rc := m.raw[queue[0]]
		queue = queue[1:]
		for _, ext := range rc.extends {
			for _, cand := range m.extendsCandidates(rc.dir, ext) {
				if _, ok := m.raw[cand]; ok {
					break
				}
				if !strings.HasSuffix(cand, ".json") || inNodeModules(cand) {
					continue
				}
				b, err := src.Read(cand)
				if errors.Is(err, fs.ErrNotExist) || errors.Is(err, lang.ErrDirectory) {
					continue
				}
				if err != nil {
					return fmt.Errorf("reading the configuration base %s: %w", cand, err)
				}
				m.content[cand] = b
				m.raw[cand] = readRawConfig(cand, b)
				queue = append(queue, cand)
				break
			}
		}
	}
	return nil
}

// nearestPackage returns the package.json nearest above a file (nil when none).
func (m *manifests) nearestPackage(file string) *pkgJSON {
	for d := dirOf(file); ; d = dirOf(d) {
		if pk := m.pkgAt(join(d, "package.json")); pk != nil {
			return pk
		}
		if d == "." {
			return nil
		}
	}
}

// formatOf is a file's module format: forced by its extension, else the nearest package.json "type" (CommonJS
// when absent or when there is no package.json); unknown when that package.json does not parse.
func (m *manifests) formatOf(file string) moduleFormat {
	_, forced, _ := dialectOf(file)
	if forced != formatNone {
		return forced
	}
	pk := m.nearestPackage(file)
	switch {
	case pk == nil:
		return formatCJS
	case pk.err != "":
		return formatUnknown
	case pk.typ == "module":
		return formatESM
	}
	return formatCJS
}

// linkedPackage finds the package directory node_modules/name holds as seen from dir: the links of dir and its
// ancestors, nearest first.
func (m *manifests) linkedPackage(dir, name string) (string, bool) {
	for d := dir; ; d = dirOf(d) {
		if to, ok := m.links[d][name]; ok {
			return to, true
		}
		if d == "." {
			return "", false
		}
	}
}

// link records that dir/node_modules/name is the package at to.
func (m *manifests) link(dir, name, to string) {
	if m.links[dir] == nil {
		m.links[dir] = map[string]string{}
	}
	if _, ok := m.links[dir][name]; !ok {
		m.links[dir][name] = to
	}
}

// sortedPkgDirs returns the directories holding a package.json, in order.
func (m *manifests) sortedPkgDirs() []string {
	var out []string
	for p := range m.pkgs {
		out = append(out, dirOf(p))
	}
	sort.Strings(out)
	return out
}

// hasPrefixDir reports whether p is under dir (dir "." holds everything).
func hasPrefixDir(p, dir string) bool { return dir == "." || strings.HasPrefix(p, dir+"/") }

// readBerryProject reads what Yarn Berry lockfile l's project states beside it: the .yarnrc.yml of its directory
// (its npm registries) and its package.json's resolutions.
func (m *manifests) readBerryProject(l *npm.Lockfile) {
	if b, ok := m.content[path.Join(l.Dir, npm.YarnrcName)]; ok {
		l.Berry.ReadYarnrc(path.Join(l.Dir, npm.YarnrcName), b)
	}
	if pk := m.pkgs[path.Join(l.Dir, "package.json")]; pk != nil {
		l.Berry.Resolutions = pk.resolutions
	}
}
