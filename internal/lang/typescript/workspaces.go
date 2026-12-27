package typescript

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// wsKind is the tool whose workspace a root is.
type wsKind uint8

const (
	wsNPM   wsKind = iota + 1 // npm or yarn "workspaces": members are linked at the root (hoisted)
	wsPNPM                    // pnpm-workspace.yaml: a member is linked only into the packages declaring it
	wsLerna                   // lerna.json "packages": linked at the root, as the npm client lerna drives does
)

// workspace is one workspace root and its members.
type workspace struct {
	root      string
	kind      wsKind
	file      string   // the manifest that declares it
	globs     []string // member globs as written
	members   []string // member package directories, in order
	unmatched []string // globs that match no package
	err       string   // the manifest does not parse: links under the root are unknown
}

// readWorkspaces finds every workspace: package.json "workspaces", pnpm-workspace.yaml and lerna.json.
func (m *manifests) readWorkspaces(files []string) {
	for _, p := range sortedKeys(m.pkgs) {
		pk := m.pkgs[p]
		if pk.err != "" || pk.workspaces != nil {
			// an unreadable package.json may declare a workspace: its root's links are unknown
			m.workspaces = append(m.workspaces, &workspace{root: pk.dir, kind: wsNPM, file: p, globs: pk.workspaces, err: pk.err})
		}
	}
	for _, p := range files {
		w := &workspace{root: dirOf(p), file: p}
		var err error
		if path.Base(p) == "pnpm-workspace.yaml" {
			w.kind = wsPNPM
			var y struct {
				Packages []string `yaml:"packages"`
			}
			err = yaml.Unmarshal(m.content[p], &y)
			w.globs = y.Packages
		} else {
			w.kind = wsLerna
			var v *npm.Value
			if v, err = npm.ParseJSON(m.content[p]); err == nil {
				w.globs, err = lernaPackages(v)
			}
		}
		if err != nil {
			w.err = fmt.Sprintf("%s does not parse: %v", p, err)
		}
		m.workspaces = append(m.workspaces, w)
	}
	sort.SliceStable(m.workspaces, func(i, j int) bool { return m.workspaces[i].root < m.workspaces[j].root })
	dirs := m.sortedPkgDirs()
	for _, w := range m.workspaces {
		if w.err == "" {
			w.members, w.unmatched = matchMembers(w.root, w.globs, dirs)
		}
	}
}

// lernaPackages reads lerna.json "packages" (lerna's default when absent: packages/*).
func lernaPackages(v *npm.Value) ([]string, error) {
	p, ok := v.Get("packages")
	if !ok {
		return []string{"packages/*"}, nil
	}
	return p.Strings()
}

// matchMembers returns the package directories under root matching the globs (a "!" glob removes matches),
// and the globs matching none.
func matchMembers(root string, globs, dirs []string) (members, unmatched []string) {
	in := map[string]bool{}
	for _, g := range globs {
		neg := strings.HasPrefix(g, "!")
		pat := newGlob(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(g, "!"), "./"), "/"), false)
		hit := false
		for _, d := range dirs {
			if d == root || !hasPrefixDir(d, root) {
				continue
			}
			rel := strings.TrimPrefix(d, root+"/")
			if root == "." {
				rel = d
			}
			if pat.match(rel) {
				hit = true
				if neg {
					delete(in, d)
				} else {
					in[d] = true
				}
			}
		}
		if !hit && !neg {
			unmatched = append(unmatched, g)
		}
	}
	return sortedKeys(in), unmatched
}

// linkPackages builds the node_modules view: workspace members (hoisted to the root for npm, yarn and lerna;
// into each declaring package for pnpm, and for the workspace: protocol everywhere), and file: or link:
// dependencies under the declaring package.
func (m *manifests) linkPackages() {
	for _, w := range m.workspaces {
		byName := map[string]string{}
		for _, d := range w.members {
			if pk := m.pkgs[join(d, "package.json")]; pk != nil && pk.err == "" && pk.name != "" {
				byName[pk.name] = d
			}
		}
		for _, name := range sortedKeys(byName) {
			if w.kind != wsPNPM {
				m.link(w.root, name, byName[name])
			}
		}
		for _, d := range append([]string{w.root}, w.members...) {
			pk := m.pkgs[join(d, "package.json")]
			if pk == nil || pk.err != "" {
				continue
			}
			for _, dep := range sortedKeys(pk.deps) {
				if to, ok := byName[dep]; ok && (w.kind == wsPNPM || strings.HasPrefix(pk.deps[dep], "workspace:")) {
					m.link(d, dep, to)
				}
			}
		}
	}
	for _, p := range sortedKeys(m.pkgs) {
		pk := m.pkgs[p]
		for _, dep := range sortedKeys(pk.deps) {
			r := pk.deps[dep]
			for _, proto := range []string{"file:", "link:"} {
				if rel, ok := strings.CutPrefix(r, proto); ok && !strings.HasSuffix(rel, ".tgz") {
					if to := join(pk.dir, rel); to != "" {
						m.link(pk.dir, dep, to)
					}
				}
			}
		}
	}
}

// unknownLinks reports a workspace root at or above dir whose manifest does not parse: what its node_modules
// holds is unknown.
func (m *manifests) unknownLinks(dir string) (string, bool) {
	for _, w := range m.workspaces {
		if w.err != "" && under(dir, w.root) {
			return w.err, true
		}
	}
	return "", false
}
