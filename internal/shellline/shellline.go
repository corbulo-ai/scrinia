// Package shellline reads what a shell runs: a script into its commands (Parse), and a line into the simple commands it runs,
// as far as the line alone says what they are (Commands): the words of each, the directory each runs in, and nothing past
// what the shell decides when it runs.
package shellline

import (
	"path"
	"slices"
	"strings"
)

// Word is one word of a command: its text with the quotes and escapes taken off, whether that is exactly what the
// program gets (Exact: it holds no expansion), and the bytes of the line it is written at. Parts are what it is made of, and Set
// what it sets when it is written as an assignment.
type Word struct {
	Text  string
	Exact bool
	I, J  int
	Parts []Part
	Set   *Assign
}

// Command is one simple command: its words, without the assignments before them and its redirections, and the absolute
// directory it runs in ("" when the line does not say).
type Command struct {
	Words []Word
	Dir   string
	Into  []Word // the files its redirections write
	// Prints is which of Into takes what it prints, counted from 1, 0 for none; with Adds that is put after what the file holds.
	Prints int
	Adds   bool
	// Sets are the variables the line sets for it: NAME=value before its words, and what a command before it exports. A
	// word that is not Exact gives a value the line does not say; one whose name holds a dollar may set any variable.
	Sets []Word
	// Within marks a command that a substitution of the line runs ($(…), `…`, <(…)), for what it prints: before the command
	// whose word holds it, and whether it succeeds nothing asks.
	Within bool
	// Otherwise marks a command that runs only where the one before it on the line fails.
	Otherwise bool
	// Regardless marks a command that runs whatever became of the one before it on the line, unless the shell ends at a failure (set -e).
	Regardless bool
	// Beside marks a command of a part of the line that ends in &: what stands after it does not wait for it.
	Beside bool

	// Starts marks a command of perhaps that is started all the same: only an & before it, or after it, says how it runs beside the others.
	Starts bool
}

// ends are the commands after which the shell runs nothing more of its line.
var ends = map[string]bool{"exit": true, "exec": true, "return": true}

// tests are the commands run for whether they fail.
var tests = map[string]bool{"test": true, "[": true, "[[": true, "false": true, "grep": true, "cmp": true, "diff": true, "command": true, "which": true, "type": true}

// anySet is a command that may set any variable for those after it.
var anySet = Word{Text: "$"}

// setters are the commands that change the variables of the shell itself in a way their words do not say.
var setters = map[string]bool{"source": true, ".": true, "eval": true, "unset": true, "declare": true, "typeset": true, "readonly": true}

// view reads the commands of a parsed line.
type view struct {
	dir   string // the directory the next command runs in
	moved bool   // a cd ran, or not, in a part whose end is not followed
	set   []Word // what the commands read set for those after them (carry)
	apart *view  // the directory and the variables a statement that runs beside the others was started with
	stops bool   // the shell ends where a command fails (set -e)
	deep  int    // how many substitutions the commands are within
	out   []Command
}

// carry gives command c the variables set before it, and keeps those it sets for the commands after it: a value without
// export reaches a program only where the variable is exported already, so it is not known.
func (s *view) carry(c *Command) {
	own := c.Sets
	c.Sets = slices.Clip(s.set)
	c.Sets = append(c.Sets, own...)
	if len(c.Words) == 0 {
		for _, w := range own {
			name, _, _ := strings.Cut(w.Text, "=")
			s.set = append(s.set, Word{Text: name + "=$", I: w.I, J: w.J})
		}
		return
	}
	switch first := c.Words[0].Text; {
	case setters[first]:
		s.set = append(s.set, anySet)
	case first == "set":
		for _, w := range c.Words[1:] {
			if option := strings.HasPrefix(w.Text, "-") && !strings.HasPrefix(w.Text, "--") && strings.Contains(w.Text, "e"); option || w.Text == "errexit" {
				s.stops = c.Words[1].Text != "+o"
			} else if strings.HasPrefix(w.Text, "+") && strings.Contains(w.Text, "e") {
				s.stops = false
			}
			if w.Text == "allexport" || strings.HasPrefix(w.Text, "-") && !strings.HasPrefix(w.Text, "--") && strings.Contains(w.Text, "a") {
				s.set = append(s.set, anySet)
			}
		}
	case first == "export":
		for _, w := range c.Words[1:] {
			switch name, _, given := strings.Cut(w.Text, "="); {
			case strings.HasPrefix(w.Text, "-"), strings.Contains(name, "$"):
				w = anySet
			case !given: // with the value it has: the one set before, or none
				w = Word{Text: name + "=$", I: w.I, J: w.J}
			}
			s.set = append(s.set, w)
		}
	}
}

// Commands are the simple commands of line, started in directory dir ("" for one not known). out are those that run one
// after another, each started only when the ones before it did not end the line. perhaps are those of the part after
// them, where the line alone does not say what runs, how often or where: a command run only when another fails, one in
// the background or beside another in a pipe, the commands of a compound command, a function or a subshell, those after
// an exit, and those after a test (test -f x && …) whose line goes on when it fails. Any other command is taken to
// succeed where the line goes on whether it does or not (a; b). One of no words and no files stands for what cannot be
// read as commands (a quote left open). all says that there is no such part. The commands a substitution runs are in the
// part of the command that holds it, before it, Within.
func Commands(line, dir string) (out, perhaps []Command, all bool) {
	whole, list, unread := (&parser{text: line, bad: -1, aside: new([]Aside), passes: true}).parsed()
	var read List
	for _, c := range whole {
		read = append(read, c.List...)
	}
	return (&view{dir: dir}).commands(append(read, list...), unread >= 0)
}

// commands is Commands of list; unread says that something follows it that cannot be read.
func (s *view) commands(list List, unread bool) (out, perhaps []Command, all bool) {
	if i := slices.IndexFunc(list, func(st Statement) bool { return hasHere(List{st}, (*Here).cut) }); i >= 0 {
		list, unread = list[:i], true
	}
	rest := func(own, from List, otherwise bool) ([]Command, []Command, bool) { // own is what is left of the statement reached
		out := s.out
		s.out = nil
		s.list(own, otherwise)
		if s.apart != nil { // the statement runs beside what follows, which stands where it was started
			s.dir, s.moved, s.set, s.apart = s.apart.dir, false, s.apart.set, nil
		}
		began := len(s.out)
		s.list(from, false)
		s.regardless(began)
		if unread {
			s.out = append(s.out, Command{})
		}
		return out, s.out, len(s.out)+len(own)+len(from) == 0
	}
	for i, st := range list {
		if st.Background {
			s.apart = &view{dir: s.dir, set: slices.Clip(s.set)}
		}
		began := len(s.out)
		for j, pipe := range st.Pipes {
			last := j == len(st.Ops)
			after := func(j int) (own, from List) { // what is left of the line from pipeline j on
				for k := began; st.Background && k < len(s.out); k++ {
					s.out[k].Beside = true
				}
				if j < len(st.Pipes) {
					own = List{{Pipes: st.Pipes[j:], Ops: st.Ops[min(j, len(st.Ops)):], Background: st.Background}}
				}
				return own, list[i+1:]
			}
			n := pipe.Commands[0]
			beside := slices.ContainsFunc(n.Redirects, func(r Redirect) bool { return strings.HasPrefix(r.Op, "&") }) // a shell that has no &> runs it so
			if alone := len(pipe.Commands) == 1 && !pipe.Not && (n.Kind == Simple || n.single()) && !beside; !alone || last && st.Background {
				own, from := after(j)
				out, perhaps, all := rest(own, from, false)
				if alone {
					next, _, _ := (&view{}).commands(from, unread)
					starts := map[int]bool{n.I: true}
					for _, c := range next {
						starts[c.at()] = true
					}
					for k := range perhaps {
						perhaps[k].Starts = starts[perhaps[k].at()]
					}
				}
				return out, perhaps, all
			}
			s.within(n)
			c := s.simple(n)
			if n.Kind == Test {
				c = s.test(n)
			}
			first := Word{}
			if len(c.Words) > 0 {
				first = c.Words[0]
			}
			switch {
			case !c.is():
			case first.Text == "cd":
				s.dir = changed(s.dir, c.Words)
			default:
				s.out = append(s.out, c)
				if i > 0 && j == 0 {
					s.regardless(len(s.out) - 1)
				}
			}
			switch {
			case first.Exact && (ends[first.Text] || tests[first.Text] && !last && st.Ops[j] == "&&" && passes(st, j, i == len(list)-1 && !unread)),
				!last && st.Ops[j] == "||": // what follows runs only when this one failed
				own, from := after(j + 1)
				return rest(own, from, !last && st.Ops[j] == "||")
			}
		}
	}
	return rest(nil, nil, false)
}

// at is where the first word of c stands, -1 for one of none.
func (c *Command) at() int {
	if len(c.Words) == 0 {
		return -1
	}
	return c.Words[0].I
}

// cut reports a here-document whose lines start and do not end. One the line ends before is none: whoever reads the file the line is
// of has passed over its text.
func (h *Here) cut() bool { return h.Missing && h.J > 0 }

// passes reports that the line goes on after statement st when a command of it from pipeline j on fails, or may; end says that
// nothing follows the statement.
func passes(st Statement, j int, end bool) bool {
	if !end || st.Background || slices.Contains(st.Ops[j:], "||") {
		return true
	}
	return slices.ContainsFunc(st.Pipes[j:], func(p Pipeline) bool {
		return len(p.Commands) > 1 || p.Not || p.Commands[0].Kind != Simple && !p.Commands[0].single()
	})
}

// is reports a command of the line: words, or a redirection alone.
func (c Command) is() bool { return len(c.Words)+len(c.Into) > 0 }

// simple is simple command n, as it runs now.
func (s *view) simple(n *Node) Command {
	c := Command{Words: n.Words, Into: into(n), Dir: s.dir}
	c.Prints, c.Adds = prints(n)
	for _, w := range n.Sets {
		if w.Set.Append || w.Set.Index != "" || w.Set.List { // not what the variable then is
			w.Text, w.Exact = w.Set.Name+"=$", false
		}
		c.Sets = append(c.Sets, w)
	}
	s.carry(&c)
	return c
}

// into are the files the redirections of n write.
func into(n *Node) []Word {
	var out []Word
	for i := range n.Redirects {
		if r := &n.Redirects[i]; r.writes() {
			out = append(out, r.Target)
		}
	}
	return out
}

// writes reports that r writes a file, and does not send one stream to where another goes.
func (r *Redirect) writes() bool {
	return strings.Contains(r.Op, ">") && (!strings.HasSuffix(r.Op, "&") || strings.Trim(r.Target.Text, digits+"-") != "")
}

// prints is which file of into(n) takes what n prints, and whether it adds to it: the last redirection of that stream says it.
func prints(n *Node) (at int, adds bool) {
	files := 0
	for i := range n.Redirects {
		r := &n.Redirects[i]
		file := r.writes()
		if file {
			files++
		}
		switch output := r.Stream == "1" || r.Stream == "" && r.Op != "<>" && strings.Contains(r.Op, ">"); {
		case output && file:
			at, adds = files, strings.Contains(r.Op, ">>")
		case output:
			at, adds = 0, false
		}
	}
	return at, adds
}

// regardless says of the command at row i, the first of a statement that stands after another, that it runs whatever became of that.
func (s *view) regardless(i int) {
	if i < len(s.out) {
		s.out[i].Regardless = !s.stops
	}
}

// list adds the commands of l, whatever decides whether each runs; otherwise says that the first runs where the one before the
// list fails.
func (s *view) list(l List, otherwise bool) {
	for at, st := range l {
		before, dir, moved, set := len(s.out), s.dir, s.moved, slices.Clip(s.set)
		for i, pipe := range st.Pipes {
			failed := at == 0 && i == 0 && otherwise || i > 0 && st.Ops[i-1] == "||"
			for k, n := range pipe.Commands {
				s.node(n, k == len(pipe.Commands)-1 && i < len(st.Ops) && st.Ops[i] == "&&", failed && k == 0 && !pipe.Not)
			}
		}
		if at > 0 {
			s.regardless(before)
		}
		if !st.Background {
			continue
		}
		s.dir, s.moved, s.set = dir, moved, set // a shell of its own runs it
		for i := before; i < len(s.out); i++ {
			s.out[i].Beside = true
		}
	}
}

// node adds the commands n is made of; then says that what follows runs only after it, otherwise that it runs where the one
// before it fails.
func (s *view) node(n *Node, then, otherwise bool) {
	s.within(n)
	switch n.Kind {
	case Simple:
		stood := len(s.set)
		c := s.simple(n)
		for i := stood; i < len(s.set); i++ { // the command that sets it may not run
			if name, _, given := strings.Cut(s.set[i].Text, "="); given {
				s.set[i] = Word{Text: name + "=$", I: s.set[i].I, J: s.set[i].J}
			}
		}
		if len(c.Words) > 0 && c.Words[0].Text == "cd" {
			s.dir, s.moved, c = changed(s.dir, c.Words), true, Command{}
		}
		if c.is() {
			c.Otherwise = otherwise
			s.out = append(s.out, c)
		}
	case Arith: // it sets variables, and runs nothing
		s.set = append(s.set, anySet)
	case Test:
		s.out = append(s.out, s.test(n))
	case If, Case, For, ForArith, While, Until, Group, Subshell, Function, Select:
		s.list(n.Cond, false)
		if n.Kind == Function { // its name, and the patterns of a case below, are among what a line may run: a word too many
			s.out = append(s.out, Command{Words: n.Words, Dir: s.dir, Sets: slices.Clone(s.set)})
		}
		for i, a := range n.Arms {
			if k := len(a.Patterns); k > 1 || k == 1 && i > 0 {
				s.out = append(s.out, Command{Words: a.Patterns[k-1:], Dir: s.dir, Sets: slices.Clone(s.set)})
			}
			s.substituted(parts(a.Patterns))
			s.list(a.Cond, false)
			s.list(a.Body, false)
		}
		s.list(n.Body, false)
		if w := into(n); len(w) > 0 {
			s.out = append(s.out, Command{Into: w, Dir: s.dir, Sets: slices.Clone(s.set)})
		}
	}
	if s.moved && !then {
		s.dir = ""
	}
}

// single reports a [[ … ]] of one test, which runs as any command does.
func (n *Node) single() bool { return n.Kind == Test && n.Test.X == nil && len(n.Redirects) == 0 }

// test is [[ … ]] as a command: its operators and operands between its brackets.
func (s *view) test(n *Node) Command {
	words := append([]Word{{Text: "[[", Exact: true, I: n.I, J: n.I + len("[[")}}, n.Test.words()...)
	words = append(words, Word{Text: "]]", Exact: true, I: n.J - len("]]"), J: n.J})
	return Command{Words: words, Dir: s.dir, Sets: slices.Clone(s.set)}
}

// words are the words of a condition in their order.
func (c *Condition) words() []Word {
	if c == nil {
		return nil
	}
	op := []Word{c.At}
	if c.At.Text == "" { // a word alone
		op = nil
	}
	if len(c.Words) == 1 || c.X != nil && c.Y == nil {
		return slices.Concat(op, c.X.words(), c.Words)
	}
	return slices.Concat(c.X.words(), c.Words[:min(1, len(c.Words))], op, c.Words[min(1, len(c.Words)):], c.Y.words())
}

// changed is the directory after a cd of the words given.
func changed(dir string, words []Word) string {
	if len(words) != 2 || !words[1].Exact || strings.HasPrefix(words[1].Text, "-") {
		return ""
	}
	return Join(dir, words[1].Text)
}

// Join is path p as a command in directory dir reads it: absolute, without . and ..; "" when p is relative and dir is
// not known.
func Join(dir, p string) string {
	switch {
	case strings.HasPrefix(p, "/"):
		return path.Clean(p)
	case dir == "":
		return ""
	}
	return path.Join(dir, p)
}

// Varies reports that the text of a word holds an expansion: a variable or a command decides what it is.
func Varies(text string) bool { return strings.Contains(text, "$") }

// NamesDirectory reports that p is written as a directory: a command puts a file into it, under the file's own name.
func NamesDirectory(p string) bool { return strings.HasSuffix(p, "/") }
