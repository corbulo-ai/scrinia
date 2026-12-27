package typescript

import (
	"path"
	"strings"
)

// glob is a slash-separated path pattern: "**" matches any number of directory segments, "*" any characters of
// one segment, "?" one character of one segment. tsStyle applies TypeScript's include rules: "**" never enters a
// directory whose name starts with "." or a package directory (node_modules, bower_components, jspm_packages),
// and a "*" never matches a ".min.js" file name.
type glob struct {
	segs    []string
	tsStyle bool
}

// packageDirs are the directories TypeScript's wildcards never enter.
var packageDirs = map[string]bool{"node_modules": true, "bower_components": true, "jspm_packages": true}

func newGlob(pattern string, tsStyle bool) glob {
	return glob{segs: strings.Split(path.Clean(pattern), "/"), tsStyle: tsStyle}
}

// match reports whether p (slash-separated, relative like the pattern) matches.
func (g glob) match(p string) bool { return g.matchSegs(g.segs, strings.Split(p, "/")) }

func (g glob) matchSegs(pat, segs []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			rest := pat[1:]
			for i := 0; i <= len(segs); i++ {
				if g.matchSegs(rest, segs[i:]) {
					return true
				}
				if i < len(segs) && g.tsStyle && (strings.HasPrefix(segs[i], ".") || packageDirs[segs[i]]) {
					return false
				}
			}
			return false
		}
		if len(segs) == 0 || !matchSeg(pat[0], segs[0]) {
			return false
		}
		if g.tsStyle && len(segs) == 1 && strings.Contains(pat[0], "*") && strings.HasSuffix(segs[0], ".min.js") {
			return false
		}
		pat, segs = pat[1:], segs[1:]
	}
	return len(segs) == 0
}

// matchSeg matches one segment against a pattern of "*", "?" and literal characters.
func matchSeg(pat, s string) bool {
	if pat == s {
		return true
	}
	if !strings.ContainsAny(pat, "*?") {
		return false
	}
	var rec func(pi, si int) bool
	rec = func(pi, si int) bool {
		for pi < len(pat) {
			switch pat[pi] {
			case '*':
				for k := si; k <= len(s); k++ {
					if rec(pi+1, k) {
						return true
					}
				}
				return false
			case '?':
				if si >= len(s) {
					return false
				}
			default:
				if si >= len(s) || s[si] != pat[pi] {
					return false
				}
			}
			pi, si = pi+1, si+1
		}
		return si == len(s)
	}
	return rec(0, 0)
}

// hasWildcard reports a pattern segment with a wildcard.
func hasWildcard(seg string) bool { return strings.ContainsAny(seg, "*?") }

// includeGlob is a TypeScript include pattern rooted at dir: a last segment with neither an extension nor a
// wildcard names a directory, whose every file it includes.
func includeGlob(dir, pattern string) (glob, bool) {
	full := join(dir, pattern)
	if full == "" {
		return glob{}, false
	}
	last := path.Base(full)
	if !hasWildcard(last) && path.Ext(last) == "" {
		full = path.Join(full, "**", "*")
	}
	if full == "." {
		full = "**/*"
	}
	return newGlob(full, true), true
}

// excludeGlob is a TypeScript exclude pattern rooted at dir: it excludes a matching file and everything under a
// matching directory.
func excludeGlob(dir, pattern string) (glob, bool) {
	full := join(dir, pattern)
	if full == "" {
		return glob{}, false
	}
	return newGlob(full, false), true
}

// excludes reports whether the exclude glob matches p or a directory holding it.
func (g glob) excludes(p string) bool {
	segs := strings.Split(p, "/")
	for i := 1; i <= len(segs); i++ {
		if g.matchSegs(g.segs, segs[:i]) {
			return true
		}
	}
	return false
}
