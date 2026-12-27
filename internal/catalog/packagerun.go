package catalog

import (
	"slices"
	"strings"
)

// PackageRunCall is a call of a tool that makes the program of one package and runs it (go run): the package is made of Files,
// or is the one Package names; both are empty where a variable decides which it is. Unsaid are the words a variable decides that may be flags
// or name the package, Runner is the program it is handed to, and with Nothing it is not run.
type PackageRunCall struct {
	Form    *PackageTestForm
	Files   []string
	Package string
	Unsaid  []string
	Runner  string
	Nothing bool
}

// Outside reports a package of a stated version, which the tool takes from where modules are published, whatever the checkout holds.
func (c *PackageRunCall) Outside() bool {
	return strings.Contains(c.Package, "@") && !local(c.Package)
}

// local reports a word that names a package by its directory.
func local(word string) bool {
	return word == "." || word == ".." || strings.HasPrefix(word, "./") || strings.HasPrefix(word, "../") || strings.HasPrefix(word, "/")
}

// packageRun reads the words after a tool of rule r that runs the program of a package: its flags, the package, and the words the program is
// given. ok is false where a flag is none of the rule's, and where no package is named.
func (r *CommandRule) packageRun(words []CommandWord) (p Program, ok bool) {
	f := r.PackageRun
	call := &PackageRunCall{Form: f}
	for len(words) > 0 {
		w := words[0]
		if w.Exact && w.Text == "--" {
			words = words[1:]
			break
		}
		if !strings.HasPrefix(w.Text, "-") {
			if w.Exact || local(w.Text) {
				break
			}
			call.Unsaid, words = append(call.Unsaid, w.Text), words[1:] // flags, or the package
			continue
		}
		name, value, joined := strings.Cut(w.Text, "=")
		name = "-" + strings.TrimPrefix(strings.TrimPrefix(name, "-"), "-")
		words = words[1:]
		if slices.Contains(r.Alone, name) || slices.Contains(f.Tagged, name) || slices.Contains(r.Nothing, name) {
			switch {
			case joined && !w.Exact:
				call.Unsaid = append(call.Unsaid, w.Text)
			case slices.Contains(r.Nothing, name):
				call.Nothing = !joined || value != off
			}
			continue
		}
		if !slices.Contains(r.Values, name) && name != f.Tags && name != f.Runner && name != f.Dir {
			return p, false
		}
		v := CommandWord{Text: value, Exact: w.Exact, One: w.One}
		if !joined {
			if len(words) == 0 {
				return p, false
			}
			v, words = words[0], words[1:]
		}
		if !v.Exact && !v.One { // more words may be made of it
			call.Unsaid = append(call.Unsaid, v.Text)
		}
		switch name {
		case f.Runner:
			call.Runner = v.Text
		case f.Dir:
			p.Dir = v.Path()
		}
	}
	files := 0
	for files < len(words) && strings.HasSuffix(words[files].Text, f.Source) {
		if strings.HasSuffix(words[files].Text, f.Tests) {
			return p, false // the tool refuses it
		}
		files++
	}
	switch {
	case files > 0:
		for _, w := range words[:files] {
			if !w.Exact {
				call.Unsaid = append(call.Unsaid, w.Text)
				continue
			}
			call.Files = append(call.Files, w.Text)
		}
		words = words[files:]
	case len(words) > 0 && words[0].Exact && (len(call.Unsaid) == 0 || local(words[0].Text)):
		call.Package, words = words[0].Text, words[1:]
	case len(words) > 0:
		if !words[0].Exact {
			call.Unsaid = append(call.Unsaid, words[0].Text)
		}
		words = nil // which of them are the program's is not known
	case len(call.Unsaid) == 0:
		return p, false
	}
	p.Run, p.Args = call, words
	return p, true
}
