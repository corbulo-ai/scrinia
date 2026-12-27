package typescript

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// stubEntry is one module a consumer may import from a package: its specifier, the exports key it comes from ("."
// for the root) and, once resolved, the declaration file it reaches.
type stubEntry struct {
	spec, key string
	file, via string
}

// stubEntries lists a package's entry modules as package.json declares them: with "exports", its subpath keys in
// key order ("." first; a pattern key is expanded over the package's declaration files its targets match; the
// package.json key and JSON modules are no modules); without, the root then every declaration file's own subpath
// (any file is importable: next/link is next's link.d.ts, a directory's index its directory), shallower paths
// first, then in path order.
func stubEntries(name string, pk *pkgJSON, decls []string) []stubEntry {
	if pk.exports == nil || pk.exports.Kind != npm.KindObject || !hasDotKeys(pk.exports) {
		out := []stubEntry{{spec: name, key: "."}}
		seen := map[string]bool{name: true}
		for _, d := range append([]string(nil), decls...) {
			sub := stem(d)
			if sub == "index" {
				continue
			}
			sub = strings.TrimSuffix(sub, "/index")
			if spec := name + "/" + sub; !seen[spec] {
				seen[spec] = true
				out = append(out, stubEntry{spec: spec, key: "./" + sub})
			}
		}
		// a shallower path first (next/router before the build file next/dist/client/router it re-exports): a
		// declaration is published at the first entry exporting it
		depth := func(e stubEntry) int { return strings.Count(e.spec, "/") }
		sort.SliceStable(out[1:], func(a, b int) bool {
			x, y := out[1+a], out[1+b]
			if depth(x) != depth(y) {
				return depth(x) < depth(y)
			}
			return x.spec < y.spec
		})
		return out
	}
	var out []stubEntry
	seen := map[string]bool{}
	add := func(sub, key string) {
		spec := name
		if sub != "" {
			spec = name + "/" + sub
		}
		if !seen[spec] {
			seen[spec] = true
			out = append(out, stubEntry{spec: spec, key: key})
		}
	}
	keys := append([]string(nil), pk.exports.Keys...)
	sort.SliceStable(keys, func(a, b int) bool { return keys[a] == "." && keys[b] != "." })
	for _, k := range keys {
		switch {
		case k == ".":
			add("", k)
		case !strings.HasPrefix(k, "./") || strings.HasSuffix(k, ".json"):
		case strings.Contains(k, "*"):
			v, _ := pk.exports.Get(k)
			for _, sub := range patternSubpaths(k, v, decls) {
				add(sub, k)
			}
		default:
			add(strings.TrimPrefix(k, "./"), k)
		}
	}
	return out
}

// patternSubpaths expands a pattern exports key over the package's declaration files: every string target holding
// "*" is matched, extension aside, against each declaration file, and the key's "*" takes what the target's matched.
func patternSubpaths(key string, target *npm.Value, decls []string) []string {
	kpre, ksuf, _ := strings.Cut(strings.TrimPrefix(key, "./"), "*")
	var subs []string
	seen := map[string]bool{}
	var walk func(v *npm.Value)
	walk = func(v *npm.Value) {
		switch v.Kind {
		case npm.KindString:
			t := strings.TrimPrefix(v.Str, "./")
			pre, suf, ok := strings.Cut(stem(t), "*")
			if !ok {
				return
			}
			ext := declExt(t)
			for _, f := range decls {
				if ext != "" && declExt(f) != ext {
					continue
				}
				s := stem(f)
				if len(s) < len(pre)+len(suf) || !strings.HasPrefix(s, pre) || !strings.HasSuffix(s, suf) {
					continue
				}
				sub := kpre + s[len(pre):len(s)-len(suf)] + ksuf
				if !seen[sub] {
					seen[sub] = true
					subs = append(subs, sub)
				}
			}
		case npm.KindArray:
			for _, it := range v.Items {
				walk(it)
			}
		case npm.KindObject:
			for _, it := range v.Vals {
				walk(it)
			}
		case npm.KindNull, npm.KindBool, npm.KindNumber:
		}
	}
	walk(target)
	sort.Strings(subs)
	return subs
}

// declExt is the declaration extension a target names: its own, or the one declaring a module file (.js → .d.ts,
// .mjs → .d.mts, .cjs → .d.cts); "" for any other.
func declExt(p string) string {
	for _, e := range [][2]string{{".d.ts", ".d.ts"}, {".d.mts", ".d.mts"}, {".d.cts", ".d.cts"}, {".js", ".d.ts"}, {".mjs", ".d.mts"}, {".cjs", ".d.cts"}} {
		if strings.HasSuffix(p, e[0]) {
			return e[1]
		}
	}
	return ""
}

// stem is a path without its module or declaration extension.
func stem(p string) string {
	for _, ext := range []string{".d.ts", ".d.mts", ".d.cts", ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts"} {
		if strings.HasSuffix(p, ext) {
			return strings.TrimSuffix(p, ext)
		}
	}
	return p
}

// renamed is a package.json with its name set to name: a DefinitelyTyped package (@types/react) is linked in the
// stub checkout under the name it types (react). Every other field is kept as written.
func renamed(b []byte, name string) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return nil, fmt.Errorf("package.json does not parse: %w", err)
	}
	n, err := json.Marshal(name)
	if err != nil {
		return nil, err
	}
	fields["name"] = n
	return json.Marshal(fields)
}
