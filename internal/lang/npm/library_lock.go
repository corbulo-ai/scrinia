package npm

import "strings"

// Pin is the version a lockfile installs a package at for one importer, and where: the lockfile and, for npm's, the
// installed copy's key in its "packages" map (the copy's own dependencies are looked up from there, as Node walks
// node_modules upwards from the copy).
type Pin struct {
	lock    *Lockfile
	key     string // npm: the installed copy's "packages" key; "" for a lockfile keyed by range or importer only
	Name    string // the package's own name (the entry's, for an alias)
	Version string
	// integrity and resolved are the lock entry's content hash and where it installs the package from, as the
	// lockfile states them ("" when it states none): what a fetch of the version is checked against and taken from.
	Integrity, Resolved string
	// protocol is a Yarn Berry entry's resolution protocol ("" for any other lockfile's), berry its lockfile's
	// Berry facts (the registry it installs from, nil for any other lockfile).
	protocol string
	Berry    *BerryLock
}

// Pinned is the pin of package name for the repository package in directory dir, declared as rng: the nearest
// readable lockfile at or above dir that installs it — the importer's own copy, else the copy hoisted to the
// lockfile's root, else the entry keyed by the declared range.
func (ls Lockfiles) Pinned(dir, name, rng string) (Pin, bool) {
	for i := len(ls) - 1; i >= 0; i-- {
		l := ls[i]
		if l.Err != "" || !l.above(dir) {
			continue
		}
		rel := l.rel(dir)
		keys := []string{"node_modules/" + name}
		if rel != "." {
			keys = []string{rel + "/node_modules/" + name, "node_modules/" + name}
		}
		for _, key := range keys {
			if e, ok := l.installed[key]; ok {
				return pinOf(l, key, name, e), true
			}
		}
		if e, ok := l.importers[rel][name]; ok {
			return pinOf(l, "", name, e), true
		}
		if e, ok := l.importers["."][name]; ok {
			return pinOf(l, "", name, e), true
		}
		if e, ok := l.rangeEntry(name, rng); ok {
			return pinOf(l, "", name, e), true
		}
	}
	return Pin{}, false
}

// At is the pin of the copy of package name that a lockfile installs in the node_modules of directory dir itself: the first
// of ls at or above dir that installs one there. npm and Bun state each copy's place, one below another package's
// directory too; pnpm the directory of the package that declares it; Yarn none, so its entry is the one of rng, what
// dir's package.json declares for name ("" for nothing). A copy the client hoists above the directory that declares it
// is at that directory for Yarn and pnpm: the package found from there is the same.
func (ls Lockfiles) At(dir, name, rng string) (Pin, bool) {
	for _, l := range ls {
		if l.Err != "" && !l.V1 || !l.above(dir) {
			continue
		}
		rel := l.rel(dir)
		key := "node_modules/" + name
		if rel != "." {
			key = rel + "/" + key
		}
		if e, ok := l.installed[key]; ok {
			return pinOf(l, key, name, e), true
		}
		if l.hoisted {
			continue
		}
		if e, ok := l.importers[rel][name]; ok {
			return pinOf(l, "", name, e), true
		}
		if rng != "" {
			if e, ok := l.rangeEntry(name, rng); ok {
				return pinOf(l, "", name, e), true
			}
		}
	}
	return Pin{}, false
}

// Placed reports a pin of a lockfile that states where each copy stands, those a package installs for itself included: a
// package found nowhere above such a copy is installed for it nowhere.
func (at Pin) Placed() bool { return at.key != "" }

func pinOf(l *Lockfile, key, name string, e LockEntry) Pin {
	if e.Name != "" {
		name = e.Name
	}
	return Pin{lock: l, key: key, Name: name, Version: e.Version, Integrity: e.Integrity, Resolved: e.Resolved, protocol: e.protocol,
		Berry: l.Berry}
}

// Dependency is the pin of package name for the installed copy at: the copy nested nearest above it in npm's
// "packages" map (its own node_modules first, then each enclosing copy's, then the root's); for a lockfile keyed by
// range, the entry of the range the copy's own manifest declares.
func (at Pin) Dependency(name, rng string) (Pin, bool) {
	l := at.lock
	if l == nil {
		return Pin{}, false
	}
	if at.key != "" {
		for k := at.key; ; {
			if e, ok := l.installed[k+"/node_modules/"+name]; ok {
				return pinOf(l, k+"/node_modules/"+name, name, e), true
			}
			i := strings.LastIndex(k, "/node_modules/")
			if i < 0 {
				break
			}
			k = k[:i]
		}
		if before, _, ok := strings.Cut(at.key, "node_modules/"); ok && before != "" {
			if e, ok := l.installed[before+"node_modules/"+name]; ok { // a workspace member's own copy
				return pinOf(l, before+"node_modules/"+name, name, e), true
			}
		}
		if e, ok := l.installed["node_modules/"+name]; ok {
			return pinOf(l, "node_modules/"+name, name, e), true
		}
		return Pin{}, false
	}
	if e, ok := l.rangeEntry(name, rng); ok {
		return pinOf(l, "", name, e), true
	}
	return Pin{}, false
}
