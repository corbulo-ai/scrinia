// Package scope is a repository's scope — what each of its trees is — and the one rule that reads it: the index and
// every analysis lane of the product decide through it which files are the repository's own source, so a file one of
// them reports is a file the others read or refuse by name.
package scope

import (
	"path"
	"strings"
)

// The ONE authored-source scope rule for a repository's analyzer ignore
// patterns. The graph indexer, the Semgrep scan, the static lane's report
// admission and every engine lane read the patterns through it, so a file
// Semgrep reports is a file the indexer indexed, or a file refused by name.
// Three copies disagreed before: the indexer re-admitted spec/ and honored
// features/, while the static lane dropped features/ as a first-party source
// directory and did not know spec/ as test code; keygen's Cucumber step
// definitions reached validation with no indexed file behind them.

// AnalyzerIgnoreSet is one analyzer config's contribution to a repository's
// ignore scope: the component root it analyzes and its ignore patterns.
type AnalyzerIgnoreSet struct {
	ComponentPath string
	Patterns      []string
}

// firstPartySourceDirs are conventional first-party SOURCE directory names. An
// ignore pattern that is nothing but one of these names (no path qualifier) is
// almost always a detection error: it would exclude that directory wherever it
// appears, hiding real application code from analysis. A path-qualified pattern
// (`vendor/lib`, `third_party/src`) targets a specific location and is honored.
//
// Not honoring one of these is SAFE even when the directory holds non-code (a
// repo where public/ is static assets): the language filter skips non-source
// files and the minified tripwire skips bundles, so only real first-party
// SOURCE gets analyzed. The failure mode this prevents is the opposite and
// worse — grafana's frontend lives under public/app, discourse's under
// plugins/, cal.com's under packages/*/lib; excluding those blinds the whole
// pipeline to that code. features/ is one of them: a JS monorepo's
// packages/features/ is product code, and a Rails repository's features/ holds
// Cucumber step definitions, authored test code both lanes admit.
var firstPartySourceDirs = map[string]bool{
	"lib": true, "libs": true, "src": true, "app": true, "apps": true,
	"pkg": true, "packages": true, "internal": true, "core": true,
	"common": true, "shared": true, "modules": true, "client": true,
	"server": true, "components": true, "features": true, "services": true,
	"service": true, "hooks": true, "pages": true, "api": true, "apis": true,
	"utils": true, "util": true, "helpers": true, "helper": true,
	"domain": true, "models": true, "handlers": true, "controllers": true,
	"routes": true, "middleware": true, "providers": true, "templates": true,
	// Frontend / plugin source that varies by repo: public/ (grafana, sentry),
	// plugins|plugin/ (discourse, grafana), static|assets|web|frontend|ui/ (SPA roots).
	"public": true, "plugins": true, "plugin": true, "static": true,
	"assets": true, "web": true, "frontend": true, "ui": true, "www": true,
}

// IsFirstPartySourceDirPattern reports whether an ignore pattern would
// blanket-exclude a conventional first-party source directory. Only an
// UNQUALIFIED single-segment directory name is; a glob or a path-qualified
// pattern is specific enough to honor as written.
func IsFirstPartySourceDirPattern(pattern string) bool {
	q := strings.TrimSpace(pattern)
	q = strings.TrimPrefix(q, "./")
	q = strings.Trim(q, "/")
	if q == "" || strings.ContainsAny(q, "*?[") || strings.Contains(q, "/") {
		return false
	}
	return firstPartySourceDirs[strings.ToLower(q)]
}

// IgnorePatterns is the repository's honored ignore set: every config's
// patterns once, in config order, except a pattern that would exclude a
// config's component root (that component is analyzed by its own config) and
// a first-party source directory pattern, which is returned in dropped so the
// caller names it.
//
// A pattern matches a component root as the matcher applies it: anywhere in
// the path. A config's patterns are relative to its own component and are
// applied repository-wide, so candle's candle-pyo3 config ignoring `py_src/`
// would exclude the Python component rooted at candle-pyo3/py_src.
func IgnorePatterns(sets []AnalyzerIgnoreSet) (honored, dropped []string) {
	var componentRoots []string
	for _, set := range sets {
		if root := strings.Trim(set.ComponentPath, "/. "); root != "" {
			componentRoots = append(componentRoots, root)
		}
	}
	seen := make(map[string]bool)
	for _, set := range sets {
		for _, pattern := range set.Patterns {
			if seen[pattern] {
				continue
			}
			seen[pattern] = true
			switch {
			case excludesComponentRoot(pattern, componentRoots):
			case IsFirstPartySourceDirPattern(pattern):
				dropped = append(dropped, pattern)
			default:
				honored = append(honored, pattern)
			}
		}
	}
	return honored, dropped
}

// excludesComponentRoot reports whether a directory pattern excludes one of
// the component roots, or a directory above one.
func excludesComponentRoot(pattern string, roots []string) bool {
	matcher := CompileIgnorePatterns([]string{pattern})
	for _, root := range roots {
		if matcher.MatchDirectory(root) {
			return true
		}
	}
	return false
}

// nonAuthoredTestSegments name test-support trees whose content is data,
// doubles or recorded output rather than authored test logic, and dependency
// or generator trees that may sit under a test tree. A pattern naming one is
// never an authored-test exclusion.
var nonAuthoredTestSegments = map[string]bool{
	"testdata": true, "fixtures": true, "fixture": true, "mocks": true, "mock": true,
	"__mocks__": true, "__snapshots__": true, "snapshots": true, "static_repo": true,
	"vendor": true, "node_modules": true, "generated": true, "__generated__": true,
}

// IsAuthoredTestIgnorePattern reports whether an analyzer ignore pattern
// excludes authored test code: a test tree (test/, spec/, src/test/,
// __tests__/, features/step_definitions/, …), or test files by name
// (*_test.*, *.spec.ts, test_*.py, *Test.java). The vocabulary is
// IsTestTreeName's and IsTestName's, so a path this rule re-admits is a
// path IsTestPath calls test code. Fixture, mock, snapshot, test-data,
// vendored and generated patterns are not authored test code.
func IsAuthoredTestIgnorePattern(pattern string) bool {
	p := strings.TrimSpace(pattern)
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	for strings.HasPrefix(p, "**/") {
		p = strings.TrimPrefix(p, "**/")
	}
	for trimmed := ""; trimmed != p; {
		trimmed = p
		p = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(p, "/"), "/**"), "/*")
	}
	if p == "" {
		return false
	}
	segments := strings.Split(p, "/")
	authoredDir := false
	for _, segment := range segments {
		lower := strings.ToLower(segment)
		if nonAuthoredTestSegments[lower] {
			return false
		}
		if !strings.ContainsAny(segment, "*?[") && IsTestTreeName(lower) {
			authoredDir = true
		}
	}
	if authoredDir {
		return true
	}
	name := segments[len(segments)-1]
	if strings.ContainsAny(name, "*?[") {
		return isTestNameGlob(name)
	}
	return IsTestName(strings.ToLower(name), name)
}

// isTestNameGlob reports whether a file-name glob selects test files by the
// naming conventions IsTestName reads.
func isTestNameGlob(glob string) bool {
	literal := strings.NewReplacer("*", "", "?", "").Replace(glob)
	lower := strings.ToLower(literal)
	for _, marker := range []string{"_test.", ".test.", ".spec.", "_spec.", ".e2e-spec."} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	for _, suffix := range []string{"_test", "_spec", ".test", ".spec"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	if strings.HasPrefix(lower, "test_") {
		return true
	}
	for _, cased := range []string{"Test.", "Tests.", "IT.", "Spec."} {
		if strings.HasPrefix(literal, cased) {
			return true
		}
	}
	for _, suffix := range testNameSuffixesCased {
		if strings.HasSuffix(literal, suffix) {
			return true
		}
	}
	return false
}

// AdmitAuthoredTestCode removes the authored-test exclusions from an ignore
// set, for the scopes that analyze tests: the graph index, the Semgrep scan
// and its report admission, and a change's own test files.
func AdmitAuthoredTestCode(patterns []string) []string {
	kept := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		if !IsAuthoredTestIgnorePattern(pattern) {
			kept = append(kept, pattern)
		}
	}
	return kept
}

// nonAuthoredSourceSegments name directories whose content is not source the
// repository's authors maintain as part of the product: dependency and vendored
// trees, build and coverage output, tool caches and environments, generator
// output, test data and doubles, localization catalogs, examples and
// documentation. Schema migrations are not among them: a migration is
// authored schema history the index holds for its schema facts
// (sqlschema), while a lint scope may still skip it. Every directory pattern of the deterministic
// analyzer defaults (analysis.universalIgnorePatterns and
// analysis.defaultIgnorePatterns) names one of them or a hidden tool
// directory. Membership is exact and case-insensitive.
var nonAuthoredSourceSegments = map[string]bool{
	// Dependencies and vendored third-party code.
	"vendor": true, "vendored": true, "third_party": true, "third-party": true, "thirdparty": true,
	"external": true, "node_modules": true, "bower_components": true, "dependencies": true, "deps": true,
	// Build, packaging and coverage output.
	"dist": true, "build": true, "out": true, "target": true, "bin": true, "obj": true,
	"bundles": true, "coverage": true, "htmlcov": true, "storybook-static": true,
	"artifacts": true, "typechain": true, "typechain-types": true,
	// Tool caches, environments and runtime state.
	"__pycache__": true, "venv": true, "env": true, "tmp": true, "log": true, "cache": true, "storage": true,
	// Generator output.
	"generated": true, "__generated__": true, "gen": true,
	// Test data and doubles (authored test logic is admitted by AdmitAuthoredTestCode).
	"testdata": true, "test_data": true, "test-data": true, "fixtures": true, "fixture": true,
	"mocks": true, "mock": true, "__mocks__": true, "mockresponses": true, "mock-data": true,
	"testmocks": true, "snapshots": true, "__snapshots__": true, "static_repo": true,
	// Localization catalogs.
	"i18n": true, "l10n": true, "locale": true, "locales": true, "translations": true,
	"localization": true, "lang": true,
	// Examples and documentation.
	"examples": true, "example": true, "docs": true, "doc": true,
}

// namesNonAuthoredSource reports whether a directory pattern names a
// non-authored tree: one of its segments is a nonAuthoredSourceSegments member
// or a hidden tool directory (.github/, .venv/, .next/, ...).
func namesNonAuthoredSource(pattern string) bool {
	p := strings.TrimSpace(pattern)
	p = strings.TrimPrefix(p, "./")
	for strings.HasPrefix(p, "**/") {
		p = strings.TrimPrefix(p, "**/")
	}
	p = strings.Trim(p, "/")
	for _, segment := range strings.Split(p, "/") {
		lower := strings.ToLower(segment)
		if nonAuthoredSourceSegments[lower] || (len(lower) > 1 && strings.HasPrefix(lower, ".")) {
			return true
		}
	}
	return false
}

// isFileNamePattern reports whether a pattern selects files by name: a glob,
// or a literal name with an extension and no trailing slash
// (azure-pipelines.yml).
func isFileNamePattern(pattern string) bool {
	trimmed := strings.TrimSpace(pattern)
	if strings.ContainsAny(strings.TrimSuffix(trimmed, "/"), "*?[") {
		return true
	}
	if strings.HasSuffix(trimmed, "/") {
		return false
	}
	name := path.Base(trimmed)
	return strings.LastIndexByte(name, '.') > 0
}

// IndexIgnorePatterns is the graph index's share of a repository's honored
// ignore set (IgnorePatterns): authored test code is admitted
// (AdmitAuthoredTestCode), file-name patterns are kept, and a directory
// pattern is kept only when it names a non-authored tree
// (namesNonAuthoredSource).
// Every other directory pattern names authored source a lint scope may skip
// but the index must hold for callback traces, reachability and proofs: the
// project-specific patterns analyzer detection proposes are a lint scope, and
// they named shipped code — kolide's ee/tables/dev_table_tooling/ (an osquery
// table the launcher registers), dokploy's docker/ (its dashboard and server
// Docker modules), lmnr's types/ and proto/. Those are returned in notHonored
// so the caller names them. The index scope is a superset of every lane's
// scope, so a file a lane reports is still a file the index holds.
func IndexIgnorePatterns(patterns []string) (honored, notHonored []string) {
	for _, pattern := range AdmitAuthoredTestCode(patterns) {
		if isFileNamePattern(pattern) || namesNonAuthoredSource(pattern) {
			honored = append(honored, pattern)
			continue
		}
		notHonored = append(notHonored, pattern)
	}
	return honored, notHonored
}
