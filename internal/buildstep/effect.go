// Package buildstep is what a command run while an image is built does to the files of it: read by the catalogue's command
// rules, whether a build file or a makefile's recipe states the command.
package buildstep

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// UnsaidDir stands for a directory no file says: a path it starts holds a dollar, so it is none a file says.
const UnsaidDir = "$PWD"

// AnyFile is the path of a command that may write any file.
const AnyFile = "$"

// Command is a command as it is run: its words, the files its redirections write, the variables set for it alone
// (NAME=value), the directory it runs in ("" for one no file says), and whether it runs or not (Perhaps): with Otherwise only
// where the one before it fails. One of no words
// and no files stands for commands that are not read.
type Command struct {
	Words, Into, Sets []catalog.CommandWord
	Prints            int  // which of Into takes what it prints, counted from 1, 0 for none known
	Adds              bool // that is put after what the file holds
	Dir               string
	Perhaps           bool
	Otherwise         bool
	Regardless        bool // it runs whatever became of the one before it
	Starts            bool // though Perhaps, it is started: an & has it run beside others
	Beside            bool // what comes after it does not wait for it
}

// Effect is what a command does to one path: it makes the file To from From ("" when that is not known), or, with
// May, it may write it or not. With Run it runs targets instead: To is the directory it runs in, Sets the variables set
// for it. With Words it runs a tool that runs something else, in directory To: which files that writes is known where the
// files it reads are; with May that command runs or not. With Adds it makes To only where there is nothing: what is there stays. With Copy To is From itself, or
// is a directory it is put in. With Packages it makes a file in directory To for each program among the packages that word names to a command
// in directory In (catalog.CommandPackages).
type Effect struct {
	To, From string
	May      bool
	Adds     bool
	Copy     bool
	Run      *catalog.CommandRun
	Words    []catalog.CommandWord
	Sets     []catalog.CommandWord
	Packages string
	In       string
	Form     *catalog.PackageTestForm
	Unsaid   bool // a variable gives the command words that may name other packages
}

// Effects are the effects of a command, by rules, every path absolute where it is known. A command no rule reads may
// write any file.
func Effects(rules []catalog.CommandRule, l *Command) []Effect {
	var out []Effect
	for _, w := range l.Into {
		if to := absolute(l.Dir, w.Path()); !strings.HasPrefix(to, "/dev/") { // a device keeps nothing
			out = append(out, Effect{To: to, May: l.Perhaps})
		}
	}
	anything := append(slices.Clone(out), Effect{To: AnyFile, May: true})
	if len(l.Words) == 0 {
		if len(l.Into) > 0 {
			return out
		}
		return anything
	}
	if p, ok := catalog.ReadProgram(rules, l.Words); ok && p.Leaves() {
		if p.Options == "" && p.Paths == nil && len(p.Also)+len(p.Settings) == 0 {
			return out
		}
		dir := l.Dir // a variable, or a file of settings, may have the tool load a file of the repository all the same
		if dir == "" {
			dir = UnsaidDir
		}
		return append(out, Effect{To: dir, Words: l.Words, Sets: l.Sets})
	} else if ok && !p.Starts() && (!l.Perhaps || p.Builds != nil) && l.Dir != "" {
		return append(out, Effect{To: l.Dir, Words: l.Words, Sets: l.Sets, May: l.Perhaps})
	}
	c, ok := catalog.ReadCommand(rules, l.Words)
	if !ok && !l.Perhaps && l.Dir != "" && MayRunScript(l.Words) {
		return append(out, Effect{To: l.Dir, Words: l.Words, Sets: l.Sets})
	}
	if !ok || c.Runs != nil && (l.Perhaps || !c.Runs.Exact) {
		return anything
	}
	dir := l.Dir
	if c.Dir != "" {
		if dir = shellline.Join(dir, c.Dir); shellline.Varies(c.Dir) {
			dir = ""
		}
	}
	if c.Runs != nil {
		if dir == "" {
			return anything
		}
		sets := l.Sets
		if c.Dir != "" { // a tool that changes its directory itself leaves PWD as the shell set it
			sets = append(slices.Clone(sets), catalog.CommandWord{Text: "PWD=" + l.Dir, Exact: l.Dir != ""})
		}
		return append(out, Effect{To: dir, Run: c.Runs, Sets: sets})
	}
	for _, w := range catalog.Added(rules, l.Words) {
		out = append(out, Effect{To: absolute(dir, w.Path()), Adds: true})
	}
	packages := catalog.ReadPackages(rules, l.Words)
	for i, f := range c.Files {
		e := Effect{To: absolute(dir, f.To), May: l.Perhaps}
		if f.From != "" && !e.May {
			if e.From = shellline.Join(dir, f.From); f.Copy {
				if e.From = absolute(dir, f.From); shellline.Varies(f.From) && f.From[0] != '$' && !strings.HasPrefix(f.From, "/") && dir != "" {
					e.From = dir + "/" + f.From // below it, whatever the variable is
				}
			}
			e.Copy = f.Copy
		}
		if at := slices.IndexFunc(packages, func(p catalog.CommandPackages) bool { return p.File == i }); at >= 0 && !e.May && dir != "" {
			e.Packages, e.In, e.Form = packages[at].Word, dir, packages[at].Form
			e.Unsaid = packages[at].Unsaid
		}
		out = append(out, e)
	}
	return out
}

// Kept are the effects of a command as they are told of the build file alone. Which programs a build of all packages of a pattern makes is known
// where the files of the checkout are: such a command is an effect with its Words, for who holds them.
func Kept(rules []catalog.CommandRule, l *Command) []Effect {
	out := Effects(rules, l)
	i := slices.IndexFunc(out, func(e Effect) bool { return e.Packages != "" })
	if i < 0 {
		return out
	}
	into := min(i, len(l.Into)) // the files the shell writes stand first
	dir := l.Dir
	if dir == "" { // the command says its directory itself (go build -C /src)
		dir = UnsaidDir
	}
	return append(out[:into:into], Effect{To: dir, Words: l.Words, Sets: l.Sets})
}

// shells are the shells whose scripts are read.
var shells = []string{"sh", "bash", "dash", "ash", "busybox"}

// MayRunScript reports words that a shell script of the checkout may be run by: a shell's, or those of a program written by its path.
func MayRunScript(words []catalog.CommandWord) bool {
	if len(words) == 0 || !words[0].Exact {
		return false
	}
	name := path.Base(words[0].Text)
	return name != words[0].Text || slices.Contains(shells, name)
}

// absolute is path p as a command in directory dir ("" for one no file says) reads it, a slash at its end kept.
func absolute(dir, p string) string {
	if shellline.Varies(p) {
		return p
	}
	at := shellline.Join(dir, p)
	if at == "" {
		return UnsaidDir + "/" + strings.TrimPrefix(p, "./")
	}
	if at != "/" && (strings.HasSuffix(p, "/") || p == ".") {
		at += "/"
	}
	return at
}

// WordText is word w as a file fragment stores it: as written, with a dollar in it where it is not exactly known.
func WordText(w catalog.CommandWord) string {
	if w.Exact || shellline.Varies(w.Text) {
		return w.Text
	}
	return AnyFile + w.Text
}

// WordOf is the word stored as text.
func WordOf(text string) catalog.CommandWord {
	return catalog.CommandWord{Text: text, Exact: !shellline.Varies(text)}
}
