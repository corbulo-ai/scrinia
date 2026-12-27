package dockerfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// reader reads the file line by line.
type reader struct {
	src    string
	pos    int    // the byte the next line starts at
	line   int    // the lines read
	escape byte   // the character that continues a line and escapes a byte (# escape=`)
	dir    string // the stage's working directory so far, as written
	in     string // the same, absolute; "" when the file does not say it
	shell  bool   // the stage's build steps are run by a POSIX shell, as far as the file says
	ends   map[string]stageEnd
}

// stageEnd is what a stage starting from another takes over from it: its directory, and whether a POSIX shell runs steps.
type stageEnd struct {
	in    string
	shell bool
}

// Parse reads a build file into a key tree:
//
//	ARG:    a list of the ARG instructions before the first FROM, each a map of the arguments it declares
//	stages: a map of the build's stages by name (FROM … AS name; its position for one with no name), each a map of
//	        FROM: the image or stage it starts from, as written
//	        ENV:  a list of its ENV instructions, each a map of the variables it sets
//	        ARG:  a list of its ARG instructions
//	        ENTRYPOINT, CMD: the program started and its words (a list), or the line a shell runs (a scalar)
//	        HEALTHCHECK: a map of its options and its command (test), or the scalar NONE
//	        WORKDIR, USER, STOPSIGNAL: as the last such instruction leaves them; a relative WORKDIR is below the one before
//	        EXPOSE: a list of ports
//	        RUN: a list of the commands its build steps run, each a map of the directory it runs in (dir, when the file
//	             says it), its words (a list) the files its redirections write (into), the one of
//	             those that takes what it prints (prints) and the variables set for it alone (sets, NAME=value). One the line alone does
//	             not say runs has the member perhaps; one with neither words nor files is what cannot be read as
//	             commands: another shell's line, a here-document of commands
//	        COPY: a list of the paths its COPY and ADD instructions bring, each a map of the source as written, the
//	             destination (to: absolute where the file says the directory), the stage or image it is from (from) and
//	             the paths below the source it leaves out (except)
//
// In RUN and COPY a text is marked literal where it is exactly what the build uses, and unquoted where the shell or the
// build replaces a part of it.
//
// Of ENTRYPOINT, CMD and HEALTHCHECK the last one of a stage counts, as in the build. Their text is the program's or the
// shell's: the build expands nothing in it, so it is marked literal.
//
// An argument declared with no default is a member with no value (DataBare). Every other instruction is passed over: it
// states no key. An instruction of ONBUILD runs in the build of another image and is passed over too. A value's quotes
// and escapes are decoded. When the value refers to a variable, a dollar or backslash that is text is written \$ or \\;
// when it refers to none, the text is exact, and marked single-quoted (literal) if it holds a dollar.
//
// A line that starts no instruction, an ENV or ARG the build rejects, an unterminated quote, reference or here-document
// and a stage instruction before any FROM are errors, with the line. No error quotes the file's text.
func Parse(content []byte) (*lang.DataNode, error) {
	r := &reader{src: string(content), escape: '\\', ends: map[string]stageEnd{}}
	r.directives()
	end := uint32(len(content))
	args := &lang.DataNode{Kind: lang.DataList, Key: "ARG"}
	stages := &lang.DataNode{Kind: lang.DataMap, Key: "stages"}
	var stage *lang.DataNode
	for {
		in, ok, err := r.next()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if in.name != "FROM" && in.name != "ARG" && stage == nil {
			return nil, fmt.Errorf("line %d: an instruction before the first FROM", in.line)
		}
		switch in.name {
		case "FROM":
			if stage, err = r.from(in, len(stages.Members)); err != nil {
				return nil, fmt.Errorf("line %d: %w", in.line, err)
			}
			r.dir, r.in, r.shell = "", "", r.escape == '\\'
			if e, ok := r.ends[strings.ToLower(stage.Members[0].Text)]; ok {
				r.in, r.shell = e.in, e.shell
			}
			stages.Members = append(stages.Members, stage)
		case "ENV", "ARG":
			n, err := r.assignments(in)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", in.line, err)
			}
			list := args
			if stage != nil {
				list = listOf(stage, in.name)
			}
			list.Members = append(list.Members, n)
			list.Site = span(list.Members)
		case "ENTRYPOINT", "CMD", "HEALTHCHECK", "WORKDIR", "USER", "STOPSIGNAL", "EXPOSE":
			if err := r.runs(stage, in); err != nil {
				return nil, fmt.Errorf("line %d: %w", in.line, err)
			}
		case "RUN":
			r.step(stage, in)
		case "COPY", "ADD":
			r.brings(stage, in)
		case "SHELL":
			r.shell = false
		}
		if stage != nil {
			r.ends[stage.Key] = stageEnd{in: r.in, shell: r.shell}
		}
	}
	root := &lang.DataNode{Kind: lang.DataMap, Site: model.Site{End: end}}
	if len(args.Members) > 0 {
		root.Members = append(root.Members, args)
	}
	if len(stages.Members) > 0 {
		for i, s := range stages.Members { // a stage runs to the next one
			s.Site.End = end
			if i+1 < len(stages.Members) {
				s.Site.End = stages.Members[i+1].Site.Start
			}
		}
		stages.Site = span(stages.Members)
		root.Members = append(root.Members, stages)
	}
	return root, nil
}

// listOf is the stage's list of the instructions named key.
func listOf(stage *lang.DataNode, key string) *lang.DataNode {
	if n, ok := stage.Member(key); ok {
		return n
	}
	n := &lang.DataNode{Kind: lang.DataList, Key: key}
	stage.Members = append(stage.Members, n)
	return n
}

// runs adds what an instruction says of how the stage's image is run.
func (r *reader) runs(stage *lang.DataNode, in *instruction) error {
	i := len(in.text) - len(strings.TrimLeft(in.text, " \t"))
	j := len(strings.TrimRight(in.text, " \t"))
	if i >= j {
		return nil // no words: the build states nothing by it
	}
	switch in.name {
	case "ENTRYPOINT", "CMD":
		set(stage, command(in, in.name, i, j))
	case "HEALTHCHECK":
		n := &lang.DataNode{Kind: lang.DataMap, Key: in.name, Site: in.site(i, j)}
		for _, w := range r.words(in.text) {
			option, isOption := strings.CutPrefix(in.text[w.i:w.j], "--")
			if isOption {
				name, value, _ := strings.Cut(option, "=")
				n.Members = append(n.Members, &lang.DataNode{Kind: lang.DataScalar, Key: name, Text: value, Quote: lang.QuoteSingle, Site: in.site(w.i, w.j)})
				continue
			}
			rest := w.j + len(in.text[w.j:j]) - len(strings.TrimLeft(in.text[w.j:j], " \t"))
			switch {
			case strings.EqualFold(in.text[w.i:w.j], "NONE"):
				n = &lang.DataNode{Kind: lang.DataScalar, Key: in.name, Text: "NONE", Quote: lang.QuoteSingle, Site: in.site(w.i, w.j)}
			case strings.EqualFold(in.text[w.i:w.j], "CMD") && rest < j:
				n.Members = append(n.Members, command(in, "test", rest, j))
			default:
				return errors.New("HEALTHCHECK takes options and CMD with a command, or NONE")
			}
			break
		}
		set(stage, n)
	case "EXPOSE":
		list := listOf(stage, in.name)
		for _, w := range r.words(in.text) {
			text, quote, err := r.value(in.text[w.i:w.j])
			if err != nil {
				return err
			}
			list.Members = append(list.Members, &lang.DataNode{Kind: lang.DataScalar, Text: text, Quote: quote, Site: in.site(w.i, w.j)})
		}
		list.Site = span(list.Members)
	case "WORKDIR", "USER", "STOPSIGNAL":
		written := in.text[i:j]
		if in.name == "WORKDIR" {
			if r.dir != "" && !absolute(written) {
				written = strings.TrimSuffix(r.dir, "/") + "/" + written
			}
			r.dir = written
		}
		text, quote, err := r.value(written)
		if err != nil {
			return err
		}
		if in.name == "WORKDIR" {
			r.in = r.directory(in.text[i:j])
		}
		set(stage, &lang.DataNode{Kind: lang.DataScalar, Key: in.name, Text: text, Quote: quote, Site: in.site(i, j)})
	}
	return nil
}

// directory is the directory after a WORKDIR of the text written: absolute, "" when the file does not say it.
func (r *reader) directory(written string) string {
	text, exact := r.exact(written)
	if !exact || strings.Contains(text, `\`) {
		return ""
	}
	return shellline.Join(r.in, text)
}

// exact is a word's text, and whether the build uses exactly it: it refers to no variable.
func (r *reader) exact(written string) (string, bool) {
	text, _, err := r.value(written)
	if err != nil {
		return written, false
	}
	if names := strings.Contains(strings.NewReplacer(`\\`, "", `\$`, "").Replace(text), "$"); names {
		return text, false
	}
	return strings.NewReplacer(`\\`, `\`, `\$`, "$").Replace(text), true
}

// step adds the commands a RUN runs.
func (r *reader) step(stage *lang.DataNode, in *instruction) {
	i, j := len(in.text)-len(strings.TrimLeft(in.text, " \t")), len(strings.TrimRight(in.text, " \t"))
	for _, w := range r.words(in.text) { // the step's own options (--mount)
		if !strings.HasPrefix(in.text[w.i:w.j], "--") {
			i = w.i
			break
		}
		i = w.j
	}
	if i >= j {
		return
	}
	add := func(dir string, words, into, sets []*lang.DataNode, prints int, perhaps bool, site model.Site) {
		c := &lang.DataNode{Kind: lang.DataMap, Site: site}
		if dir != "" {
			c.Members = append(c.Members, &lang.DataNode{Kind: lang.DataScalar, Key: "dir", Text: dir, Quote: lang.QuoteSingle, Site: site})
		}
		if len(words) > 0 {
			c.Members = append(c.Members, &lang.DataNode{Kind: lang.DataList, Key: "words", Members: words, Site: span(words)})
		}
		if len(into) > 0 {
			c.Members = append(c.Members, &lang.DataNode{Kind: lang.DataList, Key: "into", Members: into, Site: span(into)})
		}
		if len(sets) > 0 {
			c.Members = append(c.Members, &lang.DataNode{Kind: lang.DataList, Key: "sets", Members: sets, Site: span(sets)})
		}
		if prints > 0 {
			c.Members = append(c.Members, &lang.DataNode{Kind: lang.DataScalar, Key: "prints", Text: into[prints-1].Text, Quote: into[prints-1].Quote, Site: site})
		}
		if perhaps {
			c.Members = append(c.Members, &lang.DataNode{Kind: lang.DataScalar, Key: "perhaps", Text: "true", Quote: lang.QuoteSingle, Site: site})
		}
		list := listOf(stage, "RUN")
		list.Members = append(list.Members, c)
		list.Site = span(list.Members)
	}
	whole := in.site(i, j)
	if n := command(in, "words", i, j); n.Kind == lang.DataList { // no shell: the words are the program's
		add(r.in, n.Members, nil, nil, 0, false, n.Site)
		return
	}
	cs, perhaps, _ := shellline.Commands(in.text[i:j], r.in)
	if !r.shell || in.script && len(cs)+len(perhaps) == 0 { // a shell of its own, or lines the step's here-document holds
		add("", nil, nil, nil, 0, true, whole)
		return
	}
	for k, c := range append(slices.Clip(cs), perhaps...) {
		nodes := func(ws []shellline.Word) []*lang.DataNode {
			var out []*lang.DataNode
			for _, w := range ws {
				quote := lang.QuoteNone
				if w.Exact {
					quote = lang.QuoteSingle
				}
				out = append(out, &lang.DataNode{Kind: lang.DataScalar, Text: w.Text, Quote: quote, Site: in.site(i+w.I, i+w.J)})
			}
			return out
		}
		words, into := nodes(c.Words), nodes(c.Into)
		site := whole
		if all := append(slices.Clip(words), into...); len(all) > 0 {
			site = span(all)
		}
		add(c.Dir, words, into, nodes(c.Sets), c.Prints, k >= len(cs) || c.Within, site)
	}
}

// brings adds the paths a COPY or an ADD brings. Of one that names its source in a here-document, or keeps the source's
// directories (--parents), the source is not a path the destination ends in: it is given as not exact.
func (r *reader) brings(stage *lang.DataNode, in *instruction) {
	i, j := len(in.text)-len(strings.TrimLeft(in.text, " \t")), len(strings.TrimRight(in.text, " \t"))
	var from *lang.DataNode
	odd := false
	var except []*lang.DataNode
	scalar := func(key, text string, exact bool, site model.Site) *lang.DataNode {
		quote := lang.QuoteNone
		if exact {
			quote = lang.QuoteSingle
		}
		return &lang.DataNode{Kind: lang.DataScalar, Key: key, Text: text, Quote: quote, Site: site}
	}
	for _, w := range r.words(in.text) {
		option, isOption := strings.CutPrefix(in.text[w.i:w.j], "--")
		if !isOption {
			i = w.i
			break
		}
		i = w.j
		switch name, value, _ := strings.Cut(option, "="); name {
		case "from":
			text, exact := r.exact(value)
			from = scalar("from", text, exact, in.site(w.i, w.j))
		case "parents":
			odd = true
		case "exclude":
			text, exact := r.exact(value)
			if !exact || strings.ContainsAny(text, "*?[!\\") { // a pattern: what it leaves out is not worked out
				odd = true
				continue
			}
			except = append(except, scalar("", path.Clean(text), true, in.site(w.i, w.j)))
		}
	}
	if i >= j {
		return
	}
	var paths []*lang.DataNode
	if n := command(in, "", i, j); n.Kind == lang.DataList {
		for _, m := range n.Members {
			text, exact := r.exact(m.Text)
			paths = append(paths, scalar("", text, exact, m.Site))
		}
	} else {
		for _, w := range r.words(in.text[i:j]) {
			text, exact := r.exact(in.text[i+w.i : i+w.j])
			paths = append(paths, scalar("", text, exact, in.site(i+w.i, i+w.j)))
		}
	}
	if len(paths) < 2 {
		return
	}
	to := paths[len(paths)-1]
	to.Key = "to"
	if to.Quote == lang.QuoteSingle {
		at := shellline.Join(r.in, to.Text)
		if at == "" {
			to.Quote = lang.QuoteNone
		} else if dir := strings.HasSuffix(to.Text, "/") || strings.HasSuffix(to.Text, "/.") || to.Text == "."; dir && at != "/" {
			at += "/"
		}
		if at != "" {
			to.Text = at
		}
	}
	list := listOf(stage, "COPY")
	for _, source := range paths[:len(paths)-1] {
		source.Key = "source"
		if odd || len(except) > 0 && path.Clean(source.Text) != "." || strings.HasPrefix(source.Text, "<<") || strings.Contains(source.Text, "://") {
			source.Quote = lang.QuoteNone
		}
		// each path has a destination of its own: a rule claims a key once
		dest := *to
		c := &lang.DataNode{Kind: lang.DataMap, Site: source.Site, Members: []*lang.DataNode{source, &dest}}
		if from != nil {
			f := *from
			c.Members = append(c.Members, &f)
		}
		if len(except) > 0 {
			c.Members = append(c.Members, &lang.DataNode{Kind: lang.DataList, Key: "except", Members: except, Site: span(except)})
		}
		list.Members = append(list.Members, c)
	}
	list.Site = span(list.Members)
}

// absolute reports that a directory as written is not below the one before it: it starts at a root, or with a
// reference, whose value is not known here.
func absolute(dir string) bool {
	dir = strings.TrimLeft(dir, `"'`)
	return strings.HasPrefix(dir, "/") || strings.HasPrefix(dir, `\`) || strings.HasPrefix(dir, "$") || len(dir) > 1 && dir[1] == ':'
}

// command is the command written at bytes i to j of the instruction: a JSON list of words, or the line a shell runs.
func command(in *instruction, key string, i, j int) *lang.DataNode {
	site := in.site(i, j)
	var words []string
	if strings.HasPrefix(in.text[i:j], "[") && json.Unmarshal([]byte(in.text[i:j]), &words) == nil {
		n := &lang.DataNode{Kind: lang.DataList, Key: key, Site: site}
		for _, w := range words {
			n.Members = append(n.Members, &lang.DataNode{Kind: lang.DataScalar, Text: w, Quote: lang.QuoteSingle, Site: site})
		}
		return n
	}
	return &lang.DataNode{Kind: lang.DataScalar, Key: key, Text: in.text[i:j], Quote: lang.QuoteSingle, Site: site}
}

// set makes n the stage's member of its key, in place of one an earlier instruction gave.
func set(stage, n *lang.DataNode) {
	for i, m := range stage.Members {
		if m.Key == n.Key {
			stage.Members[i] = n
			return
		}
	}
	stage.Members = append(stage.Members, n)
}

// span is the site from the first of ns to the last.
func span(ns []*lang.DataNode) model.Site {
	return model.Site{Start: ns[0].Site.Start, End: ns[len(ns)-1].Site.End}
}

// instructions are the build's instructions; true for one that may hold here-documents.
var instructions = map[string]bool{"FROM": false, "RUN": true, "CMD": false, "LABEL": false, "MAINTAINER": false, "EXPOSE": false,
	"ENV": false, "ADD": true, "COPY": true, "ENTRYPOINT": false, "VOLUME": false, "USER": false, "WORKDIR": false, "ARG": false,
	"ONBUILD": true, "STOPSIGNAL": false, "HEALTHCHECK": false, "SHELL": false}

// instruction is one instruction: its name in upper case, the text after it with its continued lines joined, and the
// byte of the file each byte of that text is.
type instruction struct {
	name   string
	text   string
	at     []int
	line   int  // 1-based, of its first line
	start  int  // byte of its name
	script bool // it holds a here-document
}

// site is the file's bytes of the instruction's text from i to j (j > i).
func (in *instruction) site(i, j int) model.Site {
	return model.Site{Start: uint32(in.at[i]), End: uint32(in.at[j-1] + 1)}
}

// readLine is the next line without its end, and the byte it starts at.
func (r *reader) readLine() (text string, at int, ok bool) {
	if r.pos >= len(r.src) {
		return "", 0, false
	}
	at = r.pos
	text, _, _ = strings.Cut(r.src[at:], "\n")
	r.pos = at + len(text) + 1
	r.line++
	return strings.TrimSuffix(text, "\r"), at, true
}

// directives reads the parser directives (# name=value lines at the top of the file): escape is the one that changes
// how the file is read.
func (r *reader) directives() {
	r.pos = len(r.src) - len(strings.TrimPrefix(r.src, "\ufeff"))
	for {
		pos, line := r.pos, r.line
		text, _, ok := r.readLine()
		body, comment := strings.CutPrefix(strings.TrimSpace(text), "#")
		name, value, set := strings.Cut(body, "=")
		name = strings.TrimSpace(name)
		if !ok || !comment || !set || name == "" || strings.ContainsAny(name, " \t") {
			r.pos, r.line = pos, line
			return
		}
		if strings.EqualFold(name, "escape") && strings.TrimSpace(value) == "`" {
			r.escape = '`'
		}
	}
}

func comment(text string) bool { return strings.HasPrefix(strings.TrimLeft(text, " \t"), "#") }

// startsInstruction reports that the first line of the file that is no comment starts an instruction (a file with no
// such line states nothing, and is read).
func startsInstruction(content []byte) bool {
	r := &reader{src: string(content)}
	r.directives()
	for {
		text, _, ok := r.readLine()
		if !ok {
			return true
		}
		if f := strings.Fields(text); len(f) > 0 && !comment(text) {
			_, known := instructions[strings.ToUpper(f[0])]
			return known
		}
	}
}

// continued reports that the line goes on in the next one: its last byte but blanks is an escape no other escapes.
func (r *reader) continued(text string) (kept string, more bool) {
	t := strings.TrimRight(text, " \t")
	n := len(t)
	if n == 0 || t[n-1] != r.escape || n > 1 && t[n-2] == r.escape {
		return text, false
	}
	return t[:n-1], true
}

// next is the next instruction, past the here-documents it holds.
func (r *reader) next() (*instruction, bool, error) {
	in := &instruction{}
	var b strings.Builder
	for {
		text, at, ok := r.readLine()
		if !ok {
			break
		}
		if comment(text) || strings.TrimSpace(text) == "" { // also between the lines of one instruction
			continue
		}
		if in.line == 0 {
			in.line = r.line
			text, at = strings.TrimLeft(text, " \t"), at+len(text)-len(strings.TrimLeft(text, " \t"))
			in.start = at
		}
		kept, more := r.continued(text)
		b.WriteString(kept)
		for i := range len(kept) {
			in.at = append(in.at, at+i)
		}
		if !more {
			break
		}
	}
	if in.line == 0 {
		return nil, false, nil
	}
	all := b.String()
	n := strings.IndexAny(all, " \t")
	if n < 0 {
		n = len(all)
	}
	in.name, in.text, in.at = strings.ToUpper(all[:n]), all[n:], in.at[n:]
	heredocs, known := instructions[in.name]
	if !known {
		return nil, false, fmt.Errorf("line %d: a line that starts with no instruction", in.line)
	}
	if heredocs {
		if err := r.heredocs(in); err != nil {
			return nil, false, fmt.Errorf("line %d: %w", in.line, err)
		}
	}
	return in, true, nil
}

// heredocs passes over the here-documents the instruction's words open (<<EOF, <<-"EOF", 3<<EOF).
func (r *reader) heredocs(in *instruction) error {
	for _, w := range r.words(in.text) {
		name, ok := strings.CutPrefix(strings.TrimLeft(in.text[w.i:w.j], "0123456789"), "<<")
		if !ok || strings.Contains(name, "<") {
			continue
		}
		name, tabs := strings.CutPrefix(name, "-")
		if name = strings.Trim(name, `"'`); name == "" || strings.Trim(name, nameRest) != "" {
			continue
		}
		for {
			text, _, ok := r.readLine()
			if !ok {
				return errors.New("an unterminated here-document")
			}
			if tabs {
				text = strings.TrimLeft(text, "\t")
			}
			if text == name {
				in.script = true
				break
			}
		}
	}
	return nil
}

// word is the bytes i to j of a text.
type word struct{ i, j int }

// words splits a text at the blanks outside its quotes; quotes and escapes stay in the words.
func (r *reader) words(s string) []word {
	var out []word
	start, quote := -1, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == 0 && (c == ' ' || c == '\t') {
			if start >= 0 {
				out, start = append(out, word{start, i}), -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
		switch {
		case c == r.escape && quote != '\'':
			i++
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case c == quote:
			quote = 0
		}
	}
	if start >= 0 {
		out = append(out, word{start, len(s)})
	}
	return out
}

// from is the stage a FROM instruction opens, the n-th of the file from 0.
func (r *reader) from(in *instruction, n int) (*lang.DataNode, error) {
	ws := r.words(in.text)
	for len(ws) > 0 && strings.HasPrefix(in.text[ws[0].i:ws[0].j], "--") {
		ws = ws[1:]
	}
	name := strconv.Itoa(n)
	switch {
	case len(ws) == 3 && strings.EqualFold(in.text[ws[1].i:ws[1].j], "AS"):
		name = strings.ToLower(in.text[ws[2].i:ws[2].j]) // the build tools compare stage names in lower case
	case len(ws) != 1:
		return nil, errors.New("FROM takes an image, or an image AS a name")
	}
	image := in.text[ws[0].i:ws[0].j]
	return &lang.DataNode{Kind: lang.DataMap, Key: name, Site: model.Site{Start: uint32(in.start)}, Members: []*lang.DataNode{
		{Kind: lang.DataScalar, Key: "FROM", Text: image, Site: in.site(ws[0].i, ws[0].j)}}}, nil
}

// assignments is the map of the keys one ENV or ARG instruction states: KEY=VALUE words, the ENV form of one key and
// the rest of the line as its value, or an ARG's names alone.
func (r *reader) assignments(in *instruction) (*lang.DataNode, error) {
	ws := r.words(in.text)
	if len(ws) == 0 {
		return nil, errors.New(in.name + " states no name")
	}
	out := &lang.DataNode{Kind: lang.DataMap}
	add := func(name string, value, w word) error {
		if name == "" {
			return errors.New(in.name + " states a value with no name")
		}
		text, quote, err := r.value(in.text[value.i:value.j])
		if err != nil {
			return err
		}
		out.Members = append(out.Members, &lang.DataNode{Kind: lang.DataScalar, Key: name, Text: text, Quote: quote, Site: in.site(w.i, w.j)})
		return nil
	}
	first := in.text[ws[0].i:ws[0].j]
	if in.name == "ENV" && !strings.Contains(first, "=") {
		if len(ws) < 2 {
			return nil, errors.New("ENV states a name with no value")
		}
		rest := word{ws[1].i, len(strings.TrimRight(in.text, " \t"))}
		if err := add(first, rest, word{ws[0].i, rest.j}); err != nil {
			return nil, err
		}
		out.Site = span(out.Members)
		return out, nil
	}
	for _, w := range ws {
		name, _, set := strings.Cut(in.text[w.i:w.j], "=")
		switch {
		case set:
			if err := add(name, word{w.i + len(name) + 1, w.j}, w); err != nil {
				return nil, err
			}
		case in.name == "ARG":
			out.Members = append(out.Members, &lang.DataNode{Kind: lang.DataBare, Key: name, Site: in.site(w.i, w.j)})
		default:
			return nil, errors.New("ENV mixes KEY=VALUE with a word that is none")
		}
	}
	out.Site = span(out.Members)
	return out, nil
}

// nameRest are the bytes of a variable name, and of a here-document's.
const nameRest = "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// value decodes the quotes and escapes of a value (Parse states the text's form).
func (r *reader) value(s string) (string, lang.Quote, error) {
	var exact, escaped strings.Builder // the text of a value without references, and with
	quote, refs := byte(0), false
	put := func(c byte) { // a byte that is text
		exact.WriteByte(c)
		if c == '$' || c == '\\' {
			escaped.WriteByte('\\')
		}
		escaped.WriteByte(c)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'' && c != '\'':
			put(c)
		case c == r.escape:
			if i+1 == len(s) {
				put(c)
				continue
			}
			i++
			if quote == '"' && s[i] != '"' && s[i] != '$' && s[i] != r.escape {
				put(c) // within double quotes any other escape is text
			}
			put(s[i])
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case quote != 0 && c == quote:
			quote = 0
		case c == '$' && i+1 < len(s) && s[i+1] == '{':
			n := closing(s[i:])
			if n < 0 {
				return "", 0, errors.New("an unterminated ${")
			}
			refs = true
			escaped.WriteString(s[i : i+n])
			i += n - 1
		case c == '$' && i+1 < len(s) && strings.IndexByte(nameRest+"@*#?-$!", s[i+1]) >= 0:
			refs = true
			escaped.WriteString(s[i : i+2])
			i++
		default:
			put(c)
		}
	}
	if quote != 0 {
		return "", 0, errors.New("an unterminated quote")
	}
	switch {
	case refs:
		return escaped.String(), lang.QuoteNone, nil
	case strings.Contains(exact.String(), "$"):
		return exact.String(), lang.QuoteSingle, nil
	}
	return exact.String(), lang.QuoteNone, nil
}

// closing is the length of the reference ${…} s starts with, the references inside it included; -1 when it is not
// closed.
func closing(s string) int {
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
