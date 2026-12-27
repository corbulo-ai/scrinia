package catalog

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PackageTestForm is how a tool runs the tests of the packages its words name (go test). Module is the file at the top of the
// packages one pattern may name, Workspace the one that joins several such; Source and Tests are the endings of a package's files and
// of those that hold its tests, Left the directories Wildcard never enters. The flags stand with one dash: Names, Skips and
// Benchmarks choose the functions, Tags sets build tags and Tagged is each flag that sets the one of its name; with one of Nothing the
// tests are not started; with one of Lists, or of Never (flag=value), they are and no function is chosen; Runner hands the tests to another program; after Rest every word is the test's own.
type PackageTestForm struct {
	Module, Workspace, Source, Tests string
	Wildcard, All                    string
	Left                             []string
	Names, Skips, Benchmarks         string
	Tags, Runner, Rest, Dir          string
	Tagged, Nothing, Never, Lists    []string
	Alone, Values                    []string // every other flag of the tool's, without a value and with one
	Prefix                           string   // what a flag's name may start with besides
	Host                             []string // the build conditions the system, the machine and the tool chain decide; with * at the end each that starts so
}

// PackageTestCall is a call that runs the tests of packages: those named, none for the one of the directory it runs in. Of Names, Skips
// and Benchmarks nil is a flag not given. Unsaid are the words a variable decides that may name packages or be flags.
type PackageTestCall struct {
	Form                     *PackageTestForm
	Named                    []CommandWord
	Names, Skips, Benchmarks *CommandWord
	Tags                     []CommandWord
	Unsaid                   []string
	Runner                   string
	Nothing, None            bool // the tests are not started; they are, and none is chosen
}

// off is the value that takes a flag without a value back.
const off = "false"

// read reads the words after a tool of f's own as the tool does: packages stand in one row, before a flag it does not know, and from a
// word that can be neither on all is the test's own.
func (f *PackageTestForm) read(words []CommandWord) (call *PackageTestCall, dir string) {
	call = &PackageTestCall{Form: f}
	open, in := true, false // whether a package may still be named, and whether the last word named one
	unknown := false        // the last word was a flag the tool does not know, which may take this one
	for i := 0; i < len(words); i++ {
		w := words[i]
		after := unknown
		unknown = false
		if !strings.HasPrefix(w.Text, "-") || w.Text == "-" {
			if !w.Exact {
				call.Unsaid = append(call.Unsaid, w.Text)
				in = true
				continue
			}
			if !open || !in && len(call.Named) > 0 {
				if after {
					continue
				}
				return call, dir
			}
			call.Named, in = append(call.Named, w), true
			continue
		}
		in = false
		name, value, joined := strings.Cut(w.Text, "=")
		name = "-" + strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(name, "-"), "-"), f.Prefix)
		if name == "-" || name == f.Rest {
			return call, dir
		}
		if slices.Contains(f.Alone, name) || slices.Contains(f.Tagged, name) || slices.Contains(f.Nothing, name) {
			switch on := !joined || value != off; {
			case joined && !w.Exact:
				call.Unsaid = append(call.Unsaid, w.Text)
			case on && slices.Contains(f.Tagged, name):
				call.Tags = append(call.Tags, CommandWord{Text: name[1:], Exact: true})
			case slices.Contains(f.Nothing, name):
				call.Nothing = on
			}
			continue
		}
		of := []string{f.Names, f.Skips, f.Benchmarks, f.Tags, f.Runner, f.Dir}
		if !slices.Contains(f.Values, name) && !slices.Contains(of, name) {
			if !w.Exact && !joined { // it may be any flag
				call.Unsaid = append(call.Unsaid, w.Text)
			}
			open, unknown = false, !joined
			continue
		}
		v := CommandWord{Text: value, Exact: w.Exact, One: w.One}
		if !joined {
			i++
			if i == len(words) {
				return call, dir
			}
			v = words[i]
		}
		if !v.Exact && !v.One && !slices.Contains(of[:5], name) { // more words may be made of it; what one of those does not say is a gap by itself
			call.Unsaid = append(call.Unsaid, v.Text)
		}
		switch name {
		case f.Names:
			call.Names = &v
		case f.Skips:
			call.Skips = &v
		case f.Benchmarks:
			call.Benchmarks = &v
		case f.Tags:
			call.Tags = append(slices.DeleteFunc(call.Tags, func(t CommandWord) bool { return !slices.Contains(f.Tagged, "-"+t.Text) }), v) // the last one counts
		case f.Runner:
			call.Runner = v.Text
		case f.Dir:
			dir = v.Path()
		}
		call.None = call.None || slices.Contains(f.Lists, name) || slices.Contains(f.Never, name+"="+v.Text)
	}
	return call, dir
}

// Program is the name the tool gives the program it makes of the package at an import path: the path's last element, and where that is a major
// version (v2) the one before it. "" for none.
func (f *PackageTestForm) Program(importPath string) string {
	dir, base := path.Split(path.Clean(importPath))
	if n, major := strings.CutPrefix(base, "v"); major && n != "" && n[0] != '0' && n != "1" && strings.Trim(n, "0123456789") == "" {
		base = path.Base(dir)
	}
	if base == "." || base == "/" {
		return ""
	}
	return base
}

// Matches is what a pattern of packages asks of a path below its start: the start, the part before the wildcard, and which of the
// directories at or below it are named.
func (f *PackageTestForm) Matches(pattern string) (from string, is func(p string) bool) {
	before, _, some := strings.Cut(pattern, f.Wildcard)
	if !some {
		return path.Clean(pattern), func(p string) bool { return p == path.Clean(pattern) }
	}
	from = path.Clean(before)
	if !strings.HasSuffix(before, "/") {
		from = path.Dir(before)
	}
	form := strings.ReplaceAll(regexp.QuoteMeta(path.Clean(pattern)), regexp.QuoteMeta(f.Wildcard), ".*")
	if rest, ends := strings.CutSuffix(form, "/.*"); ends {
		form = rest + "(/.*)?"
	}
	if path.Clean(pattern) == f.Wildcard { // everything below the directory it runs in
		form = ".*"
	}
	re := regexp.MustCompile("^(?:" + form + ")$")
	return from, func(p string) bool {
		rest := p
		if from != "." {
			rest = strings.TrimPrefix(strings.TrimPrefix(p, from), "/")
		}
		if p != from && slices.ContainsFunc(strings.Split(rest, "/"), func(e string) bool {
			return e != "" && (e[0] == '.' || e[0] == '_') || slices.Contains(f.Left, e)
		}) {
			return false
		}
		return re.MatchString(p)
	}
}

// TestChoice is which functions of a package's test files its runner calls.
type TestChoice struct {
	names, skips, benchmarks [][]*regexp.Regexp // of each alternative its parts, the first for the function
	tags                     map[string]bool
	host                     []string
	open                     bool // a tag more may be set
}

// OpenTag stands among the tags of a run for those a variable decides.
const OpenTag = "$"

// NewTestChoice is the choice of a run by its patterns, "" for one not given, the tags it sets and those its host decides (PackageTestForm).
func NewTestChoice(names, skips, benchmarks string, tags, host []string) (*TestChoice, error) {
	c := &TestChoice{tags: map[string]bool{}, host: host}
	for _, p := range []struct {
		text string
		into *[][]*regexp.Regexp
	}{{names, &c.names}, {skips, &c.skips}, {benchmarks, &c.benchmarks}} {
		if p.text == "" {
			continue
		}
		var err error
		if *p.into, err = testPattern(p.text); err != nil {
			return nil, err
		}
	}
	for _, t := range tags {
		if t == OpenTag {
			c.open = true
		} else {
			c.tags[t] = true
		}
	}
	return c, nil
}

// testPattern splits a pattern as testing.splitRegexp does: at slashes and bars that stand in no brackets.
func testPattern(s string) ([][]*regexp.Regexp, error) {
	var out [][]*regexp.Regexp
	var parts []*regexp.Regexp
	square, round, start := 0, 0, 0
	end := func(at int) error {
		re, err := regexp.Compile(s[start:at])
		if err != nil {
			return fmt.Errorf("the pattern %s of tests: %w", s, err)
		}
		parts, start = append(parts, re), at+1
		return nil
	}
	for i := 0; i < len(s); i++ {
		switch b := s[i]; {
		case b == '\\':
			i++
		case b == '[':
			square++
		case b == ']':
			square = max(square-1, 0)
		case b == '(' && square == 0:
			round++
		case b == ')' && square == 0:
			round--
		case (b == '/' || b == '|') && square == 0 && round == 0:
			if err := end(i); err != nil {
				return nil, err
			}
			if b == '|' {
				out, parts = append(out, parts), nil
			}
		}
	}
	if err := end(len(s)); err != nil {
		return nil, err
	}
	return append(out, parts), nil
}

// NoTest is a pattern that fits no function's name.
const NoTest = "^$"

// around is the function the runner calls in place of the tests of a package that has one, whatever pattern is given.
const around = "TestMain"

// Runs reports whether the runner calls the function name, written with its package or without; output says that it does only where a comment of the function
// states what it prints.
func (c *TestChoice) Runs(name string, role model.CallableRole) (runs, output bool) {
	name = name[strings.LastIndexByte(name, '.')+1:]
	by := c.names
	switch role {
	case model.RoleTestEntry:
		if name == around {
			return true, false
		}
	case model.RoleFuzz:
	case model.RoleExample:
		output = true
	case model.RoleBenchmark:
		if by = c.benchmarks; by == nil {
			return false, false
		}
	case model.RoleInvalid, model.RoleNone, model.RoleMain, model.RoleInit, model.RoleSynthetic:
		return false, false
	}
	is := func(of []*regexp.Regexp) bool { return of[0].MatchString(name) }
	if by != nil && !slices.ContainsFunc(by, is) {
		return false, false
	}
	// The first alternative that fits decides: one of several parts skips only what the function runs within itself.
	if i := slices.IndexFunc(c.skips, is); i >= 0 && len(c.skips[i]) == 1 {
		return false, false
	}
	return true, output
}

// BuildCondition is a condition a file is built under, as model.Conds holds it: Name for an atom, Of for the others.
type BuildCondition struct {
	Op   model.CondOp
	Name string
	Of   []BuildCondition
}

// Built reports whether a file under condition b is built; known is false where the system, the machine or the tool chain decides it, or a
// variable of the command.
func (c *TestChoice) Built(b *BuildCondition) (built, known bool) {
	switch b.Op {
	case model.CondTrue:
		return true, true
	case model.CondAtom:
		if c.tags[b.Name] {
			return true, true
		}
		return false, !c.open && !slices.ContainsFunc(c.host, func(h string) bool {
			start, some := strings.CutSuffix(h, "*")
			return h == b.Name || some && strings.HasPrefix(b.Name, start)
		})
	case model.CondNot:
		built, known = c.Built(&b.Of[0])
		return known && !built, known
	case model.CondAnd, model.CondOr: // one that is known to be what decides it decides alone
		either, all := b.Op == model.CondOr, true
		for i := range b.Of {
			built, known = c.Built(&b.Of[i])
			if known && built == either {
				return either, true
			}
			all = all && known
		}
		return all && !either, all
	case model.CondInvalid:
	}
	return false, false
}
