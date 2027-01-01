package rust

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// lockPackage is one [[package]] entry of a Cargo.lock.
type lockPackage struct {
	Name         string   `toml:"name"`
	Version      string   `toml:"version"`
	Source       string   `toml:"source"`
	Checksum     string   `toml:"checksum"`
	Dependencies []string `toml:"dependencies"`
	line         uint32   // 1-based line of its [[package]] header
}

// lockfile is a Cargo.lock: the exact versions a workspace builds with.
type lockfile struct {
	path     string
	Version  int64         `toml:"version"`
	Packages []lockPackage `toml:"package"`
	// Metadata is a version 1 lock's [metadata] table: each registry package's checksum under the key
	// "checksum <name> <version> (<source>)" (later versions state it on the package).
	Metadata map[string]string `toml:"metadata"`
	err      string            // why it does not read: its selections are Open (ReasonConfiguration)
}

// readLock parses a Cargo.lock; an error is the lockfile's, recorded, never a skip.
func readLock(p string, raw []byte) *lockfile {
	l := &lockfile{path: p}
	if _, err := toml.NewDecoder(bytes.NewReader(raw)).Decode(l); err != nil {
		l.err = fmt.Sprintf("%s: %v", p, err)
		l.Packages = nil
		return l
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(nil, len(raw)+1)
	n, k := uint32(0), 0
	for sc.Scan() {
		n++
		if strings.TrimSpace(sc.Text()) == "[[package]]" && k < len(l.Packages) {
			l.Packages[k].line = n
			k++
		}
	}
	if k != len(l.Packages) {
		l.err = fmt.Sprintf("%s: %d [[package]] headers for %d entries", p, k, len(l.Packages))
	}
	for i := range l.Packages {
		e := &l.Packages[i]
		if e.Checksum == "" && e.Source != "" {
			e.Checksum = l.Metadata["checksum "+e.Name+" "+e.Version+" ("+e.Source+")"]
		}
		// both sides of selected's comparison
		e.Source = withheld.WithoutCredentials(e.Source)
		for j, d := range e.Dependencies {
			e.Dependencies[j] = withheld.WithoutCredentials(d)
		}
	}
	return l
}

// entry finds the lock entry of a package of the workspace (no source) by name and version, else the only one of its name: a
// release that raises a package's version and does not write the lock leaves the version before in it, and Cargo builds such a
// workspace with the lock's library versions (it refuses under --locked alone). Of several of the name with other versions none is
// the package's for certain.
func (l *lockfile) entry(name, version string) (*lockPackage, bool) {
	var only *lockPackage
	own := 0
	for i := range l.Packages {
		e := &l.Packages[i]
		if e.Name != name || e.Source != "" {
			continue
		}
		if version == "" || e.Version == version {
			return e, true
		}
		only = e
		own++
	}
	return only, own == 1
}

// selected is the lock entry a package's dependency on pkgName resolves to: the importer's dependencies list names
// it as "name", "name version" or "name version (source)" (Cargo writes the version only when several versions of
// the name are locked); ok is false when the importer's entry lists no such dependency.
func (l *lockfile) selected(importer *lockPackage, pkgName string) (*lockPackage, bool) {
	for _, d := range importer.Dependencies {
		fs := strings.Fields(d)
		if len(fs) == 0 || fs[0] != pkgName {
			continue
		}
		version, source := "", ""
		if len(fs) > 1 {
			version = fs[1]
		}
		if len(fs) > 2 {
			source = strings.Trim(strings.Join(fs[2:], " "), "()")
		}
		for i := range l.Packages {
			e := &l.Packages[i]
			if e.Name == pkgName && (version == "" || e.Version == version) && (source == "" || e.Source == source) {
				return e, true
			}
		}
	}
	return nil, false
}
