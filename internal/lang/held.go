package lang

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// The held directory is the download cache of library slices: libfetch writes each fetched dependency
// version there, and an index run reads the slices it imports from it. It is evicted freely: nothing else is kept
// between runs.

// HeldVerified is the file written last into a fetched version's directory: its first line the lock hash the version
// was fetched under, then (a version whose archive hash came from its registry, YarnChecksumPrefix) a line stating
// the signed integrity the archive was checked against and the signing key, or (a version of GitEcosystem) a line for
// each entry of the commit's tree that is not held: `link "<path>"`, a symbolic link, and `submodule "<path>" <commit>`,
// the code of another repository. A version directory without it is an
// unfinished fetch.
const HeldVerified = "VERIFIED"

// HashListSep joins the hashes of a lock entry that lists several, one per archive of the version (a Pipfile.lock
// entry, a requirements line with several --hash options): the entry's hash is the list, and an archive matching any
// one of them is the version's (pip's hash-checking mode).
const HashListSep = ","

// HeldDir is the directory a dependency version's source is unpacked into: <held>/<ecosystem>/<module>/@v/<version>,
// the module path's upper-case letters written as '!' and the lower-case letter (the module proxy's case encoding,
// so two paths differing in case never share a directory). A PyPI distribution is named by its PEP 503 name
// (PyPIName): a lock's own spelling (MarkupSafe), a report's and a library unit's (markupsafe) name one directory,
// whoever writes or looks it up. A part that could leave held is an error.
func HeldDir(held, ecosystem, module, version string) (string, error) {
	if ecosystem == pypiEcosystem {
		module = PyPIName(module)
	}
	for _, p := range []string{ecosystem, module, version} {
		if p == "" || strings.Contains(p, "..") || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
			return "", fmt.Errorf("%q cannot name a directory", p)
		}
	}
	if strings.Contains(version, "/") || strings.Contains(ecosystem, "/") {
		return "", fmt.Errorf("%s %s: a version or an ecosystem holds a path separator", module, version)
	}
	var b strings.Builder
	for _, r := range module {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return filepath.Join(held, ecosystem, b.String(), "@v", version), nil
}

// pypiEcosystem is the ecosystem name of a Python distribution version, as the held directory names it.
const pypiEcosystem = "pypi"

// PyPIName is a Python distribution name as PEP 503 compares them: lower case, each run of '-', '_' and '.' one '-'.
func PyPIName(name string) string {
	return strings.ToLower(pypiNameRun.ReplaceAllString(name, "-"))
}

var pypiNameRun = regexp.MustCompile(`[-_.]+`)

// HeldHash is the lock hash a held version directory was fetched under (HeldVerified's first line); ok is false when
// the directory holds no finished fetch.
func HeldHash(dir string) (hash string, ok bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, HeldVerified))
	switch {
	case os.IsNotExist(err):
		return "", false, nil
	case err != nil:
		return "", false, err
	}
	first, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(first), true, nil
}

// LibraryRunRoot is the directory of module version mod@ver of ecosystem eco in a run's paths: every file of a
// library slice is under it. No checkout path starts with "@lib/".
func LibraryRunRoot(eco, mod, ver string) string { return LibraryRunPrefix(eco) + mod + "@" + ver }

// LibraryRunPrefix starts the run path of every library slice file of ecosystem eco.
func LibraryRunPrefix(eco string) string { return libraryRunPrefix + eco + "/" }

const libraryRunPrefix = "@lib/"

// LibraryOfRunPath is the ecosystem, module and version of a library slice's run path (a directory or file under
// LibraryRunRoot); ok is false for a path of the checkout.
func LibraryOfRunPath(p string) (eco, mod, ver string, ok bool) {
	rest, isLib := strings.CutPrefix(p, libraryRunPrefix)
	if !isLib {
		return "", "", "", false
	}
	eco, rest, found := strings.Cut(rest, "/")
	if !found {
		return "", "", "", false
	}
	// The version starts at the first "@" after the module's first character: a module may begin with one (a scoped
	// package name) and holds no other.
	if rest == "" {
		return "", "", "", false
	}
	at := strings.Index(rest[1:], "@")
	if at < 0 {
		return "", "", "", false
	}
	mod, rest = rest[:at+1], rest[at+2:]
	if mod == "@" {
		return "", "", "", false
	}
	ver, _, _ = strings.Cut(rest, "/")
	return eco, mod, ver, ver != ""
}
