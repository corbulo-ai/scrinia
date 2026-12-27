package scope

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// IgnoreMatcher is a compiled ignore set: directory patterns match a path
// segment sequence anywhere in a repo-relative path, case-insensitively; a
// glob without a path matches the file's base name; a glob with a path matches
// consecutive path segments starting at any directory, "**" standing for any
// number of directories, and names everything below a directory it ends at.
type IgnoreMatcher struct {
	// dirs are lowercase directory patterns; prefixes ("d/") and infixes
	// ("/d/") are their match forms.
	dirs     []string
	prefixes []string
	infixes  []string
	globs    []string
	// pathGlobs are the globs with a path, each split into its segments.
	pathGlobs [][]string
}

// CompileIgnorePatterns compiles an ignore set. A pattern with a glob
// character is a glob — of the base name, or of the path when it has one —
// and any other pattern is a directory.
func CompileIgnorePatterns(patterns []string) IgnoreMatcher {
	var matcher IgnoreMatcher
	for _, pattern := range patterns {
		pattern = strings.TrimSuffix(pattern, "/")
		if pattern == "" {
			continue
		}
		if strings.ContainsAny(pattern, "*?[") {
			if glob := strings.TrimPrefix(strings.TrimPrefix(pattern, "./"), "/"); strings.Contains(glob, "/") {
				matcher.pathGlobs = append(matcher.pathGlobs, strings.Split(glob, "/"))
			} else {
				matcher.globs = append(matcher.globs, pattern)
			}
		} else {
			dir := strings.ToLower(pattern)
			matcher.dirs = append(matcher.dirs, dir)
			matcher.prefixes = append(matcher.prefixes, dir+"/")
			matcher.infixes = append(matcher.infixes, "/"+dir+"/")
		}
	}
	return matcher
}

// ValidateIgnorePatterns fails on a glob pattern that is malformed, which
// CompileIgnorePatterns would never match.
func ValidateIgnorePatterns(patterns []string) error {
	for _, pattern := range patterns {
		trimmed := strings.TrimSuffix(pattern, "/")
		if !strings.ContainsAny(trimmed, "*?[") {
			continue
		}
		for _, segment := range strings.Split(trimmed, "/") {
			if _, err := path.Match(segment, ""); err != nil {
				return fmt.Errorf("invalid ignore glob %q: %w", pattern, err)
			}
		}
	}
	return nil
}

// Match reports whether a repo-relative file path is ignored.
func (m IgnoreMatcher) Match(filePath string) bool {
	normalized := strings.ToLower(filepath.ToSlash(filePath))
	for i, dir := range m.dirs {
		if normalized == dir || strings.HasPrefix(normalized, m.prefixes[i]) || strings.Contains(normalized, m.infixes[i]) {
			return true
		}
	}
	base := path.Base(filepath.ToSlash(filePath))
	for _, glob := range m.globs {
		if matched, _ := path.Match(glob, base); matched {
			return true
		}
	}
	return m.matchPathGlob(filepath.ToSlash(filePath))
}

// matchPathGlob reports whether a glob with a path names the slash-separated
// path p: the file itself, or a directory above it.
func (m IgnoreMatcher) matchPathGlob(p string) bool {
	if len(m.pathGlobs) == 0 {
		return false
	}
	segments := strings.Split(strings.Trim(p, "/"), "/")
	for _, glob := range m.pathGlobs {
		for start := range segments {
			if globNames(glob, segments[start:]) {
				return true
			}
		}
	}
	return false
}

// globNames reports whether the glob's segments match the leading segments of
// p: every segment of the glob is used, and what is left of p lies below what
// the glob names. "**" matches any number of segments.
func globNames(glob, p []string) bool {
	if len(glob) == 0 {
		return true
	}
	if glob[0] == "**" {
		for skip := 0; skip <= len(p); skip++ {
			if globNames(glob[1:], p[skip:]) {
				return true
			}
		}
		return false
	}
	if len(p) == 0 {
		return false
	}
	matched, _ := path.Match(glob[0], p[0])
	return matched && globNames(glob[1:], p[1:])
}

// MatchDirectory reports whether a repo-relative directory is ignored by a
// directory pattern, so a walk skips it whole.
func (m IgnoreMatcher) MatchDirectory(dir string) bool {
	normalized := strings.ToLower(strings.Trim(filepath.ToSlash(dir), "/")) + "/"
	for i := range m.dirs {
		if strings.HasPrefix(normalized, m.prefixes[i]) || strings.Contains(normalized, m.infixes[i]) {
			return true
		}
	}
	return m.matchPathGlob(filepath.ToSlash(dir))
}
