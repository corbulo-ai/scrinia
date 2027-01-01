package cfamily

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Which headers code outside the repository can include. A library's headers are its interface; those of a program are
// its own, though nothing in C says so. A header is taken for a program's own only where three things agree: it lies in
// the directory of a program's main or below it, in no directory named include, and no build file above it that
// installs headers names it. Every other header may be included from outside.

// ReadConfig takes the unit's build files (front.ConfigReader): their install rules.
func (p *program) ReadConfig(config map[string][]byte) {
	for f, b := range config {
		if m := path.Base(f); (m == "CMakeLists.txt" || m == "Makefile") && installsHeaders.Match(b) {
			names := map[string]bool{}
			for _, h := range headerName.FindAll(b, -1) {
				names[path.Base(string(h))] = true
			}
			p.installs = append(p.installs, installRule{dir: path.Dir(f), names: names})
		}
	}
}

// installRule is a build file that installs headers: its directory, and the headers it names anywhere (names by their base
// name). One that names none, or names them by a pattern, installs any header below it.
type installRule struct {
	dir   string
	names map[string]bool
}

var (
	// installsHeaders is an install rule of CMake or make that names a header or a directory for them.
	installsHeaders = regexp.MustCompile(`(?i)install[^\n]*(include|header|\.h(h|pp|xx)?\b)|includedir|public_header`)
	headerName      = regexp.MustCompile(`[A-Za-z0-9_*./+-]*\.h(?:h|pp|xx)?\b`)
)

// covers reports that the rule may install header h.
func (r installRule) covers(h string) bool {
	if !below(h, r.dir) {
		return false
	}
	if len(r.names) == 0 || r.names[path.Base(h)] {
		return true
	}
	for n := range r.names {
		if strings.Contains(n, "*") {
			return true
		}
	}
	return false
}

// below reports that file f lies in directory dir or below it.
func below(f, dir string) bool { return dir == "." || strings.HasPrefix(f, dir+"/") }

// ownHeaders are the program's headers no code outside the repository includes, among those that declare something.
func (p *program) ownHeaders() map[string]bool {
	var programs []string // the directories of the mains, but those of tests and examples, which a library has too
	for _, d := range p.decls {
		if d.Main && d.Body != nil && !tryout(d.File) && !slices.Contains(programs, path.Dir(d.File)) {
			programs = append(programs, path.Dir(d.File))
		}
	}
	own := map[string]bool{}
	for _, d := range p.decls {
		if h := d.File; !own[h] && !slices.Contains(strings.Split(path.Dir(h), "/"), "include") &&
			slices.ContainsFunc(programs, func(dir string) bool { return below(h, dir) }) &&
			!slices.ContainsFunc(p.installs, func(r installRule) bool { return r.covers(h) }) {
			own[h] = true
		}
	}
	return own
}

// tryoutName is a file or a directory of tests, examples or measurements by its name.
var tryoutName = regexp.MustCompile(`(?i)^(.*[_-])?(tests?|testing|unittests?|examples?|samples?|demos?|bench(marks?)?|fuzz(ing|er)?)([_.-].*)?$`)

// tryout reports a file whose main tries the code out and is no program the repository is made for.
func tryout(f string) bool { return slices.ContainsFunc(strings.Split(f, "/"), tryoutName.MatchString) }
