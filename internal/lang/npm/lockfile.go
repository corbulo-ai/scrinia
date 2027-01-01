package npm

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// LockNames are the lockfiles whose exact versions stubs are matched against and requirements are selected by.
var LockNames = map[string]bool{"package-lock.json": true, "npm-shrinkwrap.json": true, "yarn.lock": true, "pnpm-lock.yaml": true,
	BunLock: true, BunBinaryLock: true}

// BunBinaryLock is Bun's binary lockfile (Bun before 1.2): not read, a lockfile that cannot be (a project's
// requirements under it are Open, Configuration) unless a bun.lock beside it is the project's.
const BunBinaryLock = "bun.lockb"

// Names of the other files the clients read beside a lockfile, and of Bun's text lockfile. YarnrcName is Yarn Berry's project
// configuration: the registries a Yarn Berry lockfile's packages come from.
const (
	BunLock      = "bun.lock"
	ManifestName = "package.json"
	YarnrcName   = ".yarnrc.yml"
)

// LockEntry is what a lockfile states for one installed package: its version, where it came from, its content hash
// and the line of its entry.
type LockEntry struct {
	Name      string // the package's own name when the entry installs it under another (an "npm:" alias); "" otherwise
	Version   string
	Resolved  string // the tarball URL, git URL or path it was installed from ("" when the lockfile states none)
	Integrity string // the content hash the lockfile states ("" when none)
	Line      uint32 // 1-based line of the entry's key
	// protocol is the protocol of a Yarn Berry entry's resolution ("<name>@<protocol>:<rest>": npm, workspace,
	// patch, portal, link, file, git, https, …); "" for an entry of any other lockfile.
	protocol string
}

// Lockfile is one lockfile's entries: per importer directory (relative to the lockfile), name → entry; yarn.lock has
// no importers and keys entries by "name@range".
type Lockfile struct {
	Path, Dir string
	Err       string
	importers map[string]map[string]LockEntry
	Members   map[string]bool      // the importer directories the lockfile lists (npm's package keys, pnpm's importers)
	ranges    map[string]LockEntry // yarn: "name@range" → entry
	// installed are npm's installed copies by their "packages" key, nested copies included
	// ("node_modules/a/node_modules/b"), and bun.lock's under the same keys: what a library package's own
	// dependencies are read from (library_lock.go).
	installed map[string]LockEntry
	// V1 is npm's lockfile version 1: it states every installed copy and no importer, so Err says it is not read, and At
	// alone, which asks for no importer, answers from its copies.
	V1 bool
	// hoisted: the client installs a workspace member's dependency at the root's node_modules unless the member has
	// its own copy (npm, Bun)
	hoisted bool
	Berry   *BerryLock // a Yarn Berry lockfile's own facts; nil for any other lockfile (yarn v1 included)
}

// BerryLock is what a Yarn Berry lockfile (yarn.lock with __metadata) installs from beyond its entries: its cache
// key, the patched entries, and from the project's .yarnrc.yml and package.json the npm registries and resolutions.
type BerryLock struct {
	cacheKey string
	// patched are the entries a "patch:" resolution installs, by "<name>#<patch path>": a resolutions value names
	// its patch by the same path.
	patched map[string]LockEntry
	// registry is .yarnrc.yml's npmRegistryServer ("" for Yarn's default), scopes its npmScopes registries by scope
	// ("@corp"); rcErr is why the .yarnrc.yml beside the lockfile cannot be read.
	registry string
	scopes   map[string]string
	rcErr    string
	// Resolutions are the project package.json's "resolutions" ("<name>" or "<name>@<range>" → the descriptor
	// Yarn installs instead): a declared range they name is looked up as the descriptor.
	Resolutions map[string]string
}

// ReadLockfile reads the lockfile at p, b its content, by its file name; one that cannot be read keeps why in Err.
func ReadLockfile(p string, b []byte) *Lockfile {
	l := &Lockfile{Path: p, Dir: path.Dir(p), importers: map[string]map[string]LockEntry{}, Members: map[string]bool{},
		ranges: map[string]LockEntry{}, installed: map[string]LockEntry{}}
	var err error
	switch path.Base(p) {
	case "package-lock.json", "npm-shrinkwrap.json":
		l.hoisted = true
		err = l.readNPM(b)
	case "yarn.lock":
		err = l.readYarn(b)
	case "pnpm-lock.yaml":
		err = l.readPNPM(b)
	case BunLock:
		l.hoisted = true
		err = l.readBun(b)
	case BunBinaryLock:
		err = fmt.Errorf("it is Bun's binary lockfile, which is not read (Bun 1.2 and later write the text bun.lock)")
	}
	if err != nil {
		l.Err = fmt.Sprintf("%s does not parse: %v", p, err)
	}
	return l
}

func (l *Lockfile) add(importer, name string, e LockEntry) {
	if l.importers[importer] == nil {
		l.importers[importer] = map[string]LockEntry{}
	}
	l.importers[importer][name] = e
}

// readNPM reads package-lock.json v2/v3 "packages": "" is the root importer and a key without node_modules a
// workspace member's; "node_modules/x" is installed for the root (and hoisted for its members), "a/node_modules/x"
// for the importer a; deeper nesting is a transitive copy. A v1 lockfile (no "packages") states no importer: it is
// not read, and says so.
func (l *Lockfile) readNPM(b []byte) error {
	v, err := ParseJSON(b)
	if err != nil {
		return err
	}
	pkgs, ok := v.Get("packages")
	if !ok {
		if deps, ok := v.Get("dependencies"); ok && deps.Kind == KindObject {
			l.V1 = true
			l.installV1(b, deps, "")
		}
		return fmt.Errorf(`no "packages" map (lockfile v1 is not read)`)
	}
	for i, k := range pkgs.Keys {
		if !strings.Contains(k, "node_modules/") {
			l.Members[path.Clean(k)] = true // "" cleans to "."
			continue
		}
		e := pkgs.Vals[i]
		ver, ok := e.StringAt("version")
		if !ok {
			continue // a link to a workspace member: no version of its own
		}
		before, name, _ := strings.Cut(k, "node_modules/")
		nested := strings.Contains(name, "node_modules/")
		if nested {
			name = k[strings.LastIndex(k, "node_modules/")+len("node_modules/"):]
		}
		own, _ := e.StringAt("name")
		if own == name {
			own = ""
		}
		resolved, _ := e.StringAt("resolved")
		resolved = withheld.WithoutCredentials(resolved)
		integrity, _ := e.StringAt("integrity")
		le := LockEntry{Name: own, Version: ver, Resolved: resolved, Integrity: integrity, Line: LineAt(b, pkgs.Offs[i])}
		l.installed[k] = le
		if nested {
			continue // a transitive copy: no importer of the checkout sees it
		}
		importer := "."
		if before != "" {
			importer = path.Clean(strings.TrimSuffix(before, "/"))
		}
		l.add(importer, name, le)
	}
	return nil
}

// installV1 records the installed copies of a version 1 lockfile's "dependencies" tree, each at the place npm unpacks it:
// an entry's own "dependencies" are the copies below it. An entry installed from anything but a registry has its source as its
// version, or stands for an alias ("npm:<name>@<version>").
func (l *Lockfile) installV1(b []byte, deps *Value, below string) {
	for i, name := range deps.Keys {
		d, key := deps.Vals[i], below+"node_modules/"+name
		version, ok := d.StringAt("version")
		if !ok || strings.HasPrefix(version, "file:") {
			continue // a package of the checkout
		}
		resolved, _ := d.StringAt("resolved")
		integrity, _ := d.StringAt("integrity")
		e := LockEntry{Version: withheld.WithoutCredentials(version), Resolved: withheld.WithoutCredentials(resolved), Integrity: integrity, Line: LineAt(b, deps.Offs[i])}
		if alias, ok := strings.CutPrefix(version, "npm:"); ok {
			if at := strings.LastIndexByte(alias, '@'); at > 0 {
				e.Name, e.Version = alias[:at], alias[at+1:]
			}
		} else if strings.Contains(version, ":") && resolved == "" {
			e.Resolved = e.Version
		}
		l.installed[key] = e
		if nested, ok := d.Get("dependencies"); ok && nested.Kind == KindObject {
			l.installV1(b, nested, key+"/")
		}
	}
}

// readBun reads bun.lock (Bun 1.2 and later; JSON with trailing commas). "workspaces" are the importers by
// directory ("" the root). "packages" are the installed copies by their install path — "a" at the root, "a/b" b
// nested under a, "w/b" b in workspace member w's own node_modules — each an array whose first item is
// "<name>@<resolution>": an npm package's resolution is its version, followed by its registry ("" the default),
// its dependency info and its integrity (the npm archive's, as package-lock.json states it); any other resolution
// (workspace:, file:, link:, git+…, github:, a tarball URL) names its source and is installed from no registry.
func (l *Lockfile) readBun(b []byte) error {
	b = stripJSONC(b) // the lines stay where they were
	v, err := ParseJSON(b)
	if err != nil {
		return err
	}
	if ver, _ := v.Get("lockfileVersion"); ver == nil || ver.Str != "0" && ver.Str != "1" {
		return fmt.Errorf("lockfileVersion is not 0 or 1")
	}
	ws, _ := v.Get("workspaces")
	members := map[string]string{} // a member's package name → its directory
	if ws != nil {
		for i, dir := range ws.Keys {
			d := path.Clean(dir) // "" cleans to "."
			l.Members[d] = true
			if name, ok := ws.Vals[i].StringAt("name"); ok && d != "." {
				members[name] = d
			}
		}
	}
	pkgs, ok := v.Get("packages")
	if !ok {
		return fmt.Errorf(`no "packages" map`)
	}
	for i, key := range pkgs.Keys {
		e := pkgs.Vals[i]
		if e.Kind != KindArray || len(e.Items) == 0 || e.Items[0].Kind != KindString {
			return fmt.Errorf("package %q is no [\"<name>@<resolution>\", …] array", key)
		}
		ident := withheld.WithoutCredentials(e.Items[0].Str)
		name, version, ok := bunIdent(ident)
		if !ok {
			return fmt.Errorf("package %q: %q is no <name>@<resolution>", key, ident)
		}
		names := bunPath(key)
		le := LockEntry{Version: version, Line: LineAt(b, pkgs.Offs[i])}
		if name != names[len(names)-1] {
			le.Name = name // an alias: installed under another name
		}
		if strings.Contains(version, ":") {
			le.Resolved = ident // installed from its source, which names it
		} else if len(e.Items) >= 4 && e.Items[1].Kind == KindString && e.Items[3].Kind == KindString {
			le.Integrity = e.Items[3].Str
			if reg := strings.TrimSuffix(withheld.WithoutCredentials(e.Items[1].Str), "/"); reg != "" {
				le.Resolved = reg + "/" + name + "/-/" + path.Base(name) + "-" + version + ".tgz"
			}
		}
		importer := "."
		if dir, own := members[names[0]]; own && len(names) > 1 {
			importer, names = dir, names[1:] // a member's own copy
		}
		k := ""
		if importer != "." {
			k = importer + "/"
		}
		for j, p := range names {
			if j > 0 {
				k += "/"
			}
			k += "node_modules/" + p
		}
		l.installed[k] = le
		if len(names) == 1 {
			l.add(importer, names[0], le)
		}
	}
	return nil
}

// bunIdent splits a bun.lock package's "<name>@<resolution>" (the name may be scoped).
func bunIdent(s string) (name, resolution string, ok bool) {
	at := strings.Index(s[min(1, len(s)):], "@") + min(1, len(s))
	if at < 1 || at >= len(s)-1 {
		return "", "", false
	}
	return s[:at], s[at+1:], true
}

// bunPath is a bun.lock install path's package names, outermost first ("@s/a/b" → "@s/a", "b").
func bunPath(key string) []string {
	var out []string
	segs := strings.Split(key, "/")
	for i := 0; i < len(segs); i++ {
		if strings.HasPrefix(segs[i], "@") && i+1 < len(segs) {
			out = append(out, segs[i]+"/"+segs[i+1])
			i++
			continue
		}
		out = append(out, segs[i])
	}
	return out
}

// readYarn reads yarn.lock (v1 and berry): an entry header lists its "name@range" keys; its version, resolved
// (berry: resolution) and integrity (berry: checksum) lines follow, indented.
func (l *Lockfile) readYarn(b []byte) error {
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, len(b)+1)
	var keys []string
	var e LockEntry
	var cacheKey string
	flush := func() {
		switch {
		case len(keys) == 1 && keys[0] == "__metadata": // Yarn Berry's: its lock version and cache key
			l.Berry = &BerryLock{cacheKey: cacheKey, patched: map[string]LockEntry{}}
		case e.Version != "":
			if l.Berry != nil {
				l.berryEntry(&e)
			}
			for _, k := range keys {
				l.ranges[strings.Replace(k, "@npm:", "@", 1)] = e
			}
		}
		keys, e = nil, LockEntry{}
	}
	field := func(line, name string) (string, bool) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), name)
		if !ok || rest == "" || (rest[0] != ' ' && rest[0] != ':') {
			return "", false
		}
		return strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ":")), `"`), true
	}
	n := uint32(0)
	for sc.Scan() {
		n++
		line := sc.Text()
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case !strings.HasPrefix(line, " ") && strings.HasSuffix(line, ":"):
			flush()
			for _, k := range strings.Split(strings.TrimSuffix(line, ":"), ",") {
				keys = append(keys, withheld.WithoutCredentials(strings.Trim(strings.TrimSpace(k), `"`)))
			}
			e.Line = n
		case strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "    "):
			if v, ok := field(line, "version"); ok {
				e.Version = withheld.WithoutCredentials(v)
			} else if v, ok := field(line, "resolved"); ok {
				e.Resolved = withheld.WithoutCredentials(v)
			} else if v, ok := field(line, "resolution"); ok {
				e.Resolved = withheld.WithoutCredentials(v)
			} else if v, ok := field(line, "integrity"); ok {
				e.Integrity = v
			} else if v, ok := field(line, "checksum"); ok {
				e.Integrity = v
			} else if v, ok := field(line, "cacheKey"); ok {
				cacheKey = v
			}
		}
	}
	flush()
	return sc.Err()
}

// berryEntry completes Yarn Berry entry e: its resolution's protocol and package name, a checksum as the
// Hash it is recorded under (lang.YarnChecksumPrefix: never an archive's hash), and a patched entry by its patch.
func (l *Lockfile) berryEntry(e *LockEntry) {
	name, protocol, rest, ok := berryResolution(e.Resolved)
	if !ok {
		return
	}
	e.Name, e.protocol = name, protocol
	if e.Integrity != "" {
		sum := e.Integrity
		if !strings.Contains(sum, "/") { // a lock of cache key N writes the bare hash; later locks "<key>/<hash>"
			sum = l.Berry.cacheKey + "/" + sum
		}
		e.Integrity = lang.YarnChecksumPrefix + sum
	}
	if protocol == "patch" {
		if p, ok := patchPath(rest); ok {
			l.Berry.patched[name+"#"+p] = *e
		}
	}
}

// berryResolution splits a Yarn Berry resolution "<name>@<protocol>:<rest>" (the name may be scoped: "@s/n").
func berryResolution(r string) (name, protocol, rest string, ok bool) {
	at := strings.Index(r[min(1, len(r)):], "@") + min(1, len(r))
	if at < 1 || at >= len(r) {
		return "", "", "", false
	}
	protocol, rest, ok = strings.Cut(r[at+1:], ":")
	return r[:at], protocol, rest, ok && protocol != ""
}

// patchPath is the patch file a patch descriptor or resolution names: "<source>#<path>[::<parameters>]".
func patchPath(rest string) (string, bool) {
	_, p, ok := strings.Cut(rest, "#")
	p, _, _ = strings.Cut(p, "::")
	return p, ok && p != ""
}

// rangeEntry is the entry a range-keyed lockfile (yarn) installs for name declared as rng: under a Yarn Berry
// project's resolutions the descriptor they name instead ("<name>@<range>" first, then "<name>"), a patch descriptor
// being the patched entry of the same patch file.
func (l *Lockfile) rangeEntry(name, rng string) (LockEntry, bool) {
	if b := l.Berry; b != nil {
		if to, ok := b.Resolutions[name+"@"+rng]; ok {
			rng = to
		} else if to, ok := b.Resolutions[name]; ok {
			rng = to
		}
		if rest, ok := strings.CutPrefix(rng, "patch:"); ok {
			p, ok := patchPath(rest)
			e, found := b.patched[name+"#"+p]
			return e, ok && found
		}
	}
	e, ok := l.ranges[name+"@"+strings.TrimPrefix(rng, "npm:")]
	return e, ok
}

// registryOf is the npm registry a Yarn Berry lockfile's project installs package name from: its scope's
// npmScopes registry, else npmRegistryServer, else "" (Yarn's default, a mirror of npm's).
func (b *BerryLock) registryOf(name string) string {
	if scope, _, ok := strings.Cut(name, "/"); ok && strings.HasPrefix(scope, "@") {
		if r, ok := b.scopes[scope]; ok {
			return r
		}
	}
	return b.registry
}

// yarnrc is the part of a .yarnrc.yml the lockfile's fetch reads.
type yarnrc struct {
	NPMRegistryServer string `yaml:"npmRegistryServer"`
	NPMScopes         map[string]struct {
		NPMRegistryServer string `yaml:"npmRegistryServer"`
	} `yaml:"npmScopes"`
}

// ReadYarnrc sets a Yarn Berry lockfile's registries from the .yarnrc.yml at rcPath (b its content); a file that
// does not parse keeps its error, and every npm entry of the lockfile is refused with it.
func (b *BerryLock) ReadYarnrc(rcPath string, content []byte) {
	var rc yarnrc
	if err := yaml.Unmarshal(content, &rc); err != nil {
		b.rcErr = fmt.Sprintf("%s does not parse: %v", rcPath, err)
		return
	}
	b.registry = strings.TrimSuffix(withheld.WithoutCredentials(rc.NPMRegistryServer), "/")
	b.scopes = map[string]string{}
	for scope, s := range rc.NPMScopes {
		if s.NPMRegistryServer != "" {
			b.scopes["@"+strings.TrimPrefix(scope, "@")] = strings.TrimSuffix(withheld.WithoutCredentials(s.NPMRegistryServer), "/")
		}
	}
}

// pnpmVersion reads a dependency's version from either form: a mapping with specifier and version (lockfile v6 and
// later) or a version (v5).
func pnpmVersion(n *yaml.Node) (string, error) {
	if n.Kind == yaml.ScalarNode {
		return n.Value, nil
	}
	var m struct {
		Version string `yaml:"version"`
	}
	if err := n.Decode(&m); err != nil {
		return "", err
	}
	return m.Version, nil
}

// pnpmAddress reads a version that is where the package comes from: an address ("https://…/archive.tar.gz", "git+ssh://git@host/…#<commit>"), an
// archive beside the checkout ("file:../a.tgz"), or a repository of a known host as the locks before version 9 write it
// ("github.com/<owner>/<repository>/<commit>"); own is the name before it ("<name>@<address>"), "" where there is none. ok is
// false for a version of a registry and for a directory.
func pnpmAddress(v string) (own, from string, ok bool) {
	from = v
	if at := strings.IndexByte(v[min(1, len(v)):], '@') + 1; at > 0 && !strings.ContainsAny(v[:at], ":#") {
		if name := strings.TrimPrefix(v[:at], "/"); strings.Count(name, "/") == 0 || strings.HasPrefix(name, "@") {
			own, from = name, v[at+1:]
		}
	}
	switch {
	case strings.Contains(from, "://"):
		return own, from, true
	case strings.HasPrefix(from, "file:"):
		return own, from, strings.HasSuffix(from, ".tgz") || strings.HasSuffix(from, ".tar.gz") || strings.HasSuffix(from, ".tar")
	}
	host, _, path := strings.Cut(from, "/")
	return "", v, path && v == from && strings.Contains(host, ".") && !strings.ContainsAny(host, "@:")
}

// mapping returns the value of key in mapping node n (nil when absent or n is no mapping).
func mapping(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// readPNPM reads pnpm-lock.yaml: every document of it. Since version 11 pnpm writes what it needs of itself (the importer's
// packageManagerDependencies and configDependencies) as a first document, before the one of the project.
func (l *Lockfile) readPNPM(b []byte) error {
	for docs := yaml.NewDecoder(bytes.NewReader(b)); ; {
		var doc yaml.Node
		if err := docs.Decode(&doc); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if len(doc.Content) == 0 {
			continue
		}
		if err := l.readPNPMDocument(doc.Content[0]); err != nil {
			return err
		}
	}
}

// readPNPMDocument reads the importers of one document (a single-package lockfile lists its dependencies at the top level), each
// entry's integrity from the document's packages (keyed "name@version", "/name@version" or v5's "/name/version").
func (l *Lockfile) readPNPMDocument(root *yaml.Node) error {
	integrity := map[string]string{}
	if pk := mapping(root, "packages"); pk != nil && pk.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(pk.Content); i += 2 {
			k := strings.TrimPrefix(withheld.WithoutCredentials(pk.Content[i].Value), "/")
			if j := strings.IndexByte(k, '('); j >= 0 {
				k = k[:j]
			}
			if at := strings.LastIndexByte(k, '@'); at <= 0 {
				if s := strings.LastIndexByte(k, '/'); s > 0 {
					k = k[:s] + "@" + k[s+1:] // v5: /name/version
				}
			}
			if in := mapping(mapping(pk.Content[i+1], "resolution"), "integrity"); in != nil {
				integrity[k] = in.Value
			}
		}
	}
	importers := map[string]*yaml.Node{}
	if im := mapping(root, "importers"); im != nil && im.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(im.Content); i += 2 {
			importers[im.Content[i].Value] = im.Content[i+1]
		}
	} else {
		importers["."] = root
	}
	for _, imp := range slices.Sorted(maps.Keys(importers)) {
		l.Members[path.Clean(imp)] = true
		for _, field := range []string{"dependencies", "devDependencies", "optionalDependencies"} {
			deps := mapping(importers[imp], field)
			if deps == nil || deps.Kind != yaml.MappingNode {
				continue
			}
			for i := 0; i+1 < len(deps.Content); i += 2 {
				name := deps.Content[i].Value
				v, err := pnpmVersion(deps.Content[i+1])
				if err != nil {
					return fmt.Errorf("importer %s, %s: %w", imp, name, err)
				}
				v = withheld.WithoutCredentials(v)
				if j := strings.IndexByte(v, '('); j >= 0 {
					v = v[:j] // peer-dependency suffix
				}
				e := LockEntry{Line: uint32(deps.Content[i].Line)}
				if own, from, ok := pnpmAddress(v); ok {
					e.Name, e.Version, e.Resolved = own, from, from
				} else if v == "" || strings.HasPrefix(v, "link:") || strings.HasPrefix(v, "file:") {
					continue // a directory: code of the checkout
				} else {
					e.Version = strings.TrimPrefix(v, "/")
				}
				if at := strings.LastIndexByte(e.Version, '@'); at > 0 && e.Resolved == "" { // an alias: "own@version" (v6: "/own@version")
					e.Name, e.Version = e.Version[:at], e.Version[at+1:]
				}
				own := e.Name
				if own == "" {
					own = name
				}
				e.Integrity = integrity[own+"@"+e.Version]
				l.add(path.Clean(imp), name, e)
			}
		}
	}
	return nil
}

// Lockfiles are the lockfiles of a checkout, by path.
type Lockfiles []*Lockfile

// above reports whether directory dir is the lockfile's own or inside it.
func (l *Lockfile) above(dir string) bool {
	return l.Dir == "." || dir == l.Dir || strings.HasPrefix(dir, l.Dir+"/")
}

// Locked returns the exact version the lockfiles above an importer package record for name (declared as rng).
func (ls Lockfiles) Locked(importerDir, name, rng string) (string, bool) {
	for i := len(ls) - 1; i >= 0; i-- {
		l := ls[i]
		if l.Err != "" || !l.above(importerDir) {
			continue
		}
		rel := l.rel(importerDir)
		if e, ok := l.importers[rel][name]; ok {
			return e.Version, true
		}
		if e, ok := l.importers["."][name]; ok {
			return e.Version, true
		}
		if e, ok := l.rangeEntry(name, rng); ok {
			return e.Version, true
		}
	}
	return "", false
}

// rel is directory dir (at or under the lockfile's) relative to the lockfile's directory ("." for its own).
func (l *Lockfile) rel(dir string) string {
	switch {
	case dir == l.Dir:
		return "."
	case l.Dir == ".":
		return dir
	}
	return strings.TrimPrefix(dir, l.Dir+"/")
}

// Covering is the lockfile that covers the package in directory dir: a lockfile in the same directory
// (npm-shrinkwrap.json before package-lock.json, then pnpm-lock.yaml, then yarn.lock); else the nearest lockfile
// above whose importers list the directory; else the nearest yarn.lock above (yarn keys entries by range, not by
// importer). nil when none covers it.
func (ls Lockfiles) Covering(dir string) *Lockfile {
	for _, l := range ls {
		if l.Dir == dir {
			return l
		}
	}
	var yarn *Lockfile
	for d := dir; d != "."; {
		d = path.Dir(d)
		for _, l := range ls {
			if l.Dir != d {
				continue
			}
			if l.Members[l.rel(dir)] {
				return l
			}
			if yarn == nil && path.Base(l.Path) == "yarn.lock" {
				yarn = l
			}
		}
	}
	return yarn
}

// Entry is the entry lockfile l installs for name, declared as spec by the importer in directory dir: the
// importer's own entry, else (npm, a workspace member) the entry hoisted to the root, else yarn's "name@spec".
func (l *Lockfile) Entry(dir, name, spec string) (LockEntry, bool) {
	rel := l.rel(dir)
	if e, ok := l.importers[rel][name]; ok {
		return e, true
	}
	if rel != "." && l.Members[rel] && l.hoisted {
		if e, ok := l.importers["."][name]; ok {
			return e, true
		}
	}
	return l.rangeEntry(name, spec)
}
