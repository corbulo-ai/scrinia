package typescript

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// pkgJSON is one package.json of the checkout, as resolution reads it.
type pkgJSON struct {
	path, dir     string // the file and its directory ("." at the root)
	err           string // why it cannot be read (every fact resting on it is Configuration)
	name          string
	typ           string // "module", "commonjs" or ""
	main, types   string // main; types or typings
	exports       *npm.Value
	imports       *npm.Value
	bin           *npm.Value // a command path, or command names to paths
	typesVersions *npm.Value
	tsconfigField string   // the "tsconfig" field (a package's config for extends)
	workspaces    []string // npm/yarn workspace globs; nil when the field is absent
	private       bool
	deps          map[string]string // dependencies, devDependencies, peerDependencies, optionalDependencies: name → range
	version       string            // the declared "version" ("" when absent)
	// resolutions are the "resolutions" field's string entries (yarn: "<name>" or "<name>@<range>" → descriptor)
	resolutions map[string]string
	// requires are the dependency entries of the four dependency fields, field by field in document order, each
	// with its key's line: the module portion's requirement rows (one per entry).
	requires []pkgRequire
	// depsErr is why the dependency fields cannot be read as requirements (a field or an entry of the wrong type,
	// a version that is not a string): the module is Open and states no requirement.
	depsErr string
	// scripts are the "scripts" field's entries, in document order, each with its key's line. npm takes no other form of
	// the field, or of an entry, for one.
	scripts []pkgScript
	// manager is the "packageManager" field as written (an address without credentials), on line managerLine: the client and version the package is for.
	manager     string
	managerLine uint32
	// publishes are the registries its publishConfig states, by the setting's name.
	publishes []managerSetting
}

// pkgScript is one entry of a package.json's "scripts".
type pkgScript struct {
	name, text string
	line       uint32
}

// pkgRequire is one entry of a package.json dependency field.
type pkgRequire struct {
	field, name, spec string
	line              uint32
}

// readPackageJSON reads a package.json; a file that does not parse, or whose fields have the wrong types, keeps
// its error.
func readPackageJSON(p string, b []byte) *pkgJSON {
	pk := &pkgJSON{path: p, dir: dirOf(p), deps: map[string]string{}}
	v, err := npm.ParseJSON(b)
	if err == nil && v.Kind != npm.KindObject {
		err = fmt.Errorf("not a JSON object")
	}
	if err != nil {
		pk.err = fmt.Sprintf("%s does not parse: %v", p, err)
		return pk
	}
	if err := pk.fill(v); err != nil {
		pk.err = fmt.Sprintf("%s: %v", p, err)
		return pk
	}
	pk.depsErr = pk.readRequires(v, b)
	if s, ok := v.Get("scripts"); ok && s.Kind == npm.KindObject {
		for i, k := range s.Keys {
			if s.Vals[i].Kind == npm.KindString {
				pk.scripts = append(pk.scripts, pkgScript{name: k, text: s.Vals[i].Str, line: npm.LineAt(b, s.Offs[i])})
			}
		}
	}
	for i, k := range v.Keys {
		if k == "packageManager" && v.Vals[i].Kind == npm.KindString {
			pk.manager, pk.managerLine = withheld.WithoutCredentials(v.Vals[i].Str), npm.LineAt(b, v.Offs[i])
		}
		if c := v.Vals[i]; k == publishField && c.Kind == npm.KindObject {
			for n, name := range c.Keys {
				if c.Vals[n].Kind == npm.KindString && isRegistry(name) {
					pk.publishes = append(pk.publishes, managerSetting{name: publishField + "." + name, value: withheld.WithoutCredentials(c.Vals[n].Str), line: npm.LineAt(b, c.Offs[n])})
				}
			}
		}
	}
	return pk
}

func (pk *pkgJSON) fill(v *npm.Value) error {
	str := func(key string, dst *string) error {
		m, ok := v.Get(key)
		if !ok || m.Kind == npm.KindNull {
			return nil
		}
		if m.Kind != npm.KindString {
			return fmt.Errorf("field %q is not a string", key)
		}
		*dst = m.Str
		return nil
	}
	// A slice, not a map: with several mistyped fields the first in this order is the error, the same on every
	// read (the text enters unit keys and the run cache).
	for _, f := range []struct {
		key string
		dst *string
	}{{"name", &pk.name}, {"type", &pk.typ}, {"main", &pk.main}, {"tsconfig", &pk.tsconfigField}} {
		if err := str(f.key, f.dst); err != nil {
			return err
		}
	}
	if err := str("types", &pk.types); err != nil {
		return err
	}
	if pk.types == "" {
		if err := str("typings", &pk.types); err != nil {
			return err
		}
	}
	pk.exports, _ = v.Get("exports")
	pk.bin, _ = v.Get("bin")
	pk.imports, _ = v.Get("imports")
	pk.typesVersions, _ = v.Get("typesVersions")
	if b, ok := v.Get("private"); ok && b.Kind == npm.KindBool {
		pk.private = b.Bool
	}
	if w, ok := v.Get("workspaces"); ok {
		if w.Kind == npm.KindObject { // yarn's { "packages": [...], "nohoist": [...] }
			w, ok = w.Get("packages")
			if !ok {
				return fmt.Errorf(`"workspaces" has no "packages"`)
			}
		}
		globs, err := w.Strings()
		if err != nil {
			return fmt.Errorf(`"workspaces": %w`, err)
		}
		pk.workspaces = append([]string{}, globs...)
	}
	pk.resolutions = npm.Resolutions(v)
	deps, err := npm.Ranges(v)
	pk.deps = deps
	return err
}

// readRequires reads the dependency entries of v with their lines in b, and the declared version; it returns why
// they cannot be read ("" when they can).
func (pk *pkgJSON) readRequires(v *npm.Value, b []byte) string {
	if ver, ok := v.Get("version"); ok && ver.Kind != npm.KindNull {
		if ver.Kind != npm.KindString {
			return `"version" is not a string`
		}
		pk.version = ver.Str
	}
	for _, field := range npm.DependencyFields {
		d, ok := v.Get(field)
		if !ok || d.Kind == npm.KindNull {
			continue
		}
		if d.Kind != npm.KindObject {
			return fmt.Sprintf("%q is not an object", field)
		}
		for i, k := range d.Keys {
			if d.Vals[i].Kind != npm.KindString {
				return fmt.Sprintf("%q entry %q is not a string", field, k)
			}
			pk.requires = append(pk.requires, pkgRequire{field: field, name: k, spec: withheld.WithoutCredentials(d.Vals[i].Str), line: npm.LineAt(b, d.Offs[i])})
		}
	}
	return ""
}

// dirOf is a path's directory ("." for a root file).
func dirOf(p string) string { return path.Dir(p) }

// under reports whether p is dir or inside it.
func under(p, dir string) bool {
	return dir == "." || p == dir || strings.HasPrefix(p, dir+"/")
}

// join joins a directory and a relative path, cleaned; "" when it leaves the checkout.
func join(dir, rel string) string {
	j := path.Clean(path.Join(dir, rel))
	if j == ".." || strings.HasPrefix(j, "../") || strings.HasPrefix(rel, "/") {
		return ""
	}
	return j
}

// sortedKeys returns m's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
