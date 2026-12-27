package solidity

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// The npm packages a checkout installs and does not hold: what an import finds in a node_modules directory
// once the client has run. The project's lockfile says which version stands where (lang/npm, the reader the JavaScript
// tooling's language uses too), so a package is a mount as a submodule is: a directory, and the version of a library that
// stands there. A lockfile lists hundreds of packages of which a contract imports a few, so one is looked for only when
// an import's path leads to its directory.

// npmManifest is what a package.json says of the packages of its directory.
type npmManifest struct {
	ranges map[string]string // by name (npm.Ranges)
	peers  map[string]bool   // those the package takes from whoever installs it
	value  *npm.Value
}

// packageOf is the npm package whose files a checkout path is one of, by the innermost node_modules directory of the path
// that a lockfile installs the named package in; nil for none, and for one the checkout holds.
func (p *plan) packageOf(fp string) *mount {
	for end := len(fp); ; {
		i := strings.LastIndex("/"+fp[:end], "/node_modules/")
		if i < 0 {
			return nil
		}
		name, rest := packageName(fp[i+len("node_modules/"):])
		if rest != "" {
			if m := p.packageIn(strings.TrimSuffix(fp[:i], "/"), name); m != nil {
				return m
			}
		}
		end = i
	}
}

// packageName splits what an import names in a node_modules directory into the package (a scoped one has two segments) and
// the slash and path after it, "" when the text names no more than the package.
func packageName(s string) (name, rest string) {
	i := strings.IndexByte(s, '/')
	if i > 0 && s[0] == '@' {
		if j := strings.IndexByte(s[i+1:], '/'); j >= 0 {
			i += 1 + j
		} else {
			i = -1
		}
	}
	if i <= 0 {
		return s, ""
	}
	return s[:i], s[i:]
}

// packageIn is the package name in the node_modules of directory dir, opened when the run holds its version; nil when no
// lockfile installs it there, and when the checkout holds it.
func (p *plan) packageIn(dir, name string) *mount {
	at := joinPath(dir, "node_modules/"+name)
	if m, ok := p.packages[at]; ok {
		return m
	}
	p.packages[at] = nil
	pin, ok := p.pinIn(dir, name)
	if !ok || p.checkedOut(at) {
		return nil
	}
	m := &mount{dir: at, module: pin.Name, commit: pin.Version, pin: &pin, why: pin.Planned().NotFetchable}
	p.packages[at] = m
	if err := p.openPackage(m); err != nil {
		p.fail(err)
	}
	return m
}

// openPackage finds whether the run holds m's version.
func (p *plan) openPackage(m *mount) error {
	disk := p.packageDir(m)
	if disk == "" {
		return nil
	}
	_, held, err := lang.HeldHash(disk)
	if err != nil {
		return fmt.Errorf("the held source of %s: %w", m.name(), err)
	}
	if held {
		m.disk = disk
	}
	return nil
}

// packageDir is where the run would hold m's version, "" for nowhere: it holds no libraries, or none can be fetched as m. A
// version that names no directory is one, and the plan says so of it.
func (p *plan) packageDir(m *mount) string {
	if m.why != "" || p.lang.libs == nil || p.lang.libs.Held == "" {
		return ""
	}
	disk, err := lang.HeldDir(p.lang.libs.Held, npm.Ecosystem, m.module, m.commit)
	if err != nil {
		m.why = err.Error()
	}
	return disk
}

// pinIn is the version of package name a lockfile installs in the node_modules of directory dir.
func (p *plan) pinIn(dir, name string) (npm.Pin, bool) {
	locks := p.locksOver(dir)
	if len(locks) == 0 {
		return npm.Pin{}, false
	}
	rng := ""
	if man := p.manifestIn(dir); man != nil {
		rng = man.ranges[name]
	}
	return locks.At(dotted(dir), name, rng)
}

// dotted is a directory as lang/npm names it: "." for the checkout's root.
func dotted(dir string) string {
	if dir == "" {
		return "."
	}
	return dir
}

// locksOver are the lockfiles at or above directory dir, the nearest first.
func (p *plan) locksOver(dir string) npm.Lockfiles {
	var out npm.Lockfiles
	for {
		if !underNodeModules(dir + "/") { // the lockfile a package was published with says nothing of its installation
			out = append(out, p.locksIn(dir)...)
		}
		if dir == "" {
			return out
		}
		dir = dirOf(dir)
	}
}

// locksIn are the lockfiles in directory dir, in the order npm.Lockfiles.Pinned takes those of one directory: the two
// languages that read a checkout with several choose the same version.
func (p *plan) locksIn(dir string) npm.Lockfiles {
	if ls, ok := p.npmLocks[dir]; ok {
		return ls
	}
	names := make([]string, 0, len(npm.LockNames))
	for name := range npm.LockNames {
		names = append(names, name)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	var ls npm.Lockfiles
	for _, name := range names {
		fp := joinPath(dir, name)
		b, ok := p.readManifest(fp)
		if !ok {
			continue
		}
		if name == npm.BunBinaryLock {
			if _, text := p.readManifest(joinPath(dir, npm.BunLock)); text {
				continue // Bun reads the text lockfile beside it
			}
		}
		l := npm.ReadLockfile(fp, b)
		if l.Err != "" && !l.V1 {
			p.unreadManifests = append(p.unreadManifests, l.Err)
		}
		if l.Berry != nil {
			rc := joinPath(dir, npm.YarnrcName)
			if b, ok := p.readManifest(rc); ok {
				l.Berry.ReadYarnrc(rc, b)
			}
			if man := p.manifestIn(dir); man != nil {
				l.Berry.Resolutions = npm.Resolutions(man.value)
			}
		}
		ls = append(ls, l)
	}
	p.npmLocks[dir] = ls
	return ls
}

// manifestIn is the package.json of directory dir, the checkout's or that of the held package standing there; nil when it
// has none that reads.
func (p *plan) manifestIn(dir string) *npmManifest {
	if man, ok := p.npmManifests[dir]; ok {
		return man
	}
	p.npmManifests[dir] = nil
	fp := joinPath(dir, npm.ManifestName)
	b, ok := p.readManifest(fp)
	if !ok {
		_, at := p.heldAt(fp)
		if at == "" {
			return nil
		}
		var err error
		if b, err = os.ReadFile(at); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				p.fail(err)
			}
			return nil
		}
	}
	v, err := npm.ParseJSON(b)
	if err != nil {
		p.unreadManifests = append(p.unreadManifests, fp+": "+err.Error())
		return nil
	}
	man := &npmManifest{value: v, peers: map[string]bool{}}
	if man.ranges, err = npm.Ranges(v); err != nil {
		p.unreadManifests = append(p.unreadManifests, fp+": "+err.Error())
	}
	if peers, ok := v.Get("peerDependencies"); ok {
		for _, k := range peers.Keys {
			man.peers[k] = true
		}
	}
	p.npmManifests[dir] = man
	return man
}

// inNodeModules resolves name, the direct path file f imports, in the node_modules directories at or above it, as Node does.
// The nearest copy of the package decides: one the run does not hold is the library the import is of, and the search ends
// there, since a copy further up may be another version.
func (p *plan) inNodeModules(f int, name string) (hit int, in *mount, ok bool) {
	pkg, _ := packageName(name)
	from := p.packageOf(p.place(f))
	for dir := dirOf(p.place(f)); ; dir = dirOf(dir) {
		if path.Base(dir) != "node_modules" { // Node looks in no node_modules/node_modules
			if hit, ok := p.source(joinPath(dir, "node_modules/"+name)); ok {
				return hit, nil, true
			}
			if m := p.packageIn(dir, pkg); m != nil {
				if m.disk == "" {
					return 0, m, false
				}
				if in == nil {
					in = m
				}
			}
		}
		if from != nil && dir == from.dir && !p.seesAbove(from, pkg) {
			return 0, &mount{dir: joinPath(dir, "node_modules/"+pkg), module: pkg, pin: &npm.Pin{Name: pkg}, why: "no lockfile states which version " + from.name() + " is installed with"}, false
		}
		if dir == "" {
			return 0, in, false
		}
	}
}

// seesAbove reports whether a copy of package pkg above the held package from is the one from's files import: always when
// the lockfile places every copy; else only for a package from takes from whoever installs it, since the lockfile states
// no place, and from's own version of any other package is not known.
func (p *plan) seesAbove(from *mount, pkg string) bool {
	if from.pin.Placed() {
		return true
	}
	man := p.manifestIn(from.dir)
	return man != nil && man.peers[pkg]
}

// lockedVersion is the version of package name a lockfile installs for project pr: in the nearest node_modules at or above
// its root.
func (p *plan) lockedVersion(pr *project, name string) (npm.Pin, bool) {
	for dir := pr.root; ; dir = dirOf(dir) {
		if pin, ok := p.pinIn(dir, name); ok {
			return pin, true
		}
		if dir == "" {
			return npm.Pin{}, false
		}
	}
}

// installsPackages reports a lockfile over a package.json of directory dir that declares packages: the client makes a
// node_modules directory there, which the checkout does not hold.
func (p *plan) installsPackages(dir string) bool {
	man := p.manifestIn(dir)
	return man != nil && len(man.ranges) > 0 && len(p.locksOver(dir)) > 0
}
