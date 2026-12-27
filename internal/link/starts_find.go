package link

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/shellrun"
)

// What find prints: its words are read as GNU findutils 4.8 and POSIX have them, and asked of what the checkout holds.

// findEntry is a file find looks at: its path as it prints it, what it is (find's own letter, 0 where that is not known), and how
// far below the directory given it is.
type findEntry struct {
	path  string
	kind  byte
	depth int
}

// findAnswer is what an expression says of one entry. Unread is the condition that could not be asked of it.
type findAnswer struct {
	printed, pruned bool
	unread          string
}

type findTest func(e *findEntry, a *findAnswer) bool

// findCall is a command find.
type findCall struct {
	from     []string // the files and directories it starts from, as written
	min, max int      // how far below them, -1 for any
	test     findTest // nil: of every one
	acts     bool     // the expression says itself what is printed
	line     bool     // -print
	null     bool     // -print0
	words    []string // what is left to read
	unread   string   // the first word that is not read

	does, asks int // how many -prune and -print, and how many conditions, were read so far
}

// readFind reads the words after find.
func readFind(words []string) *findCall {
	c := &findCall{max: -1, words: words}
	for len(c.words) > 0 && c.words[0] == "-P" { // links are not followed: so it is without a word
		c.words = c.words[1:]
	}
	for len(c.words) > 0 && !option(c.words[0]) && !slices.Contains([]string{"(", ")", "!", ","}, c.words[0]) {
		c.from, c.words = append(c.from, c.words[0]), c.words[1:]
	}
	if len(c.from) == 0 {
		c.from = []string{"."}
	}
	if len(c.words) > 0 {
		c.test = c.either()
		if len(c.words) > 0 && c.unread == "" {
			c.unread = c.words[0]
		}
	}
	if c.line && c.null {
		c.unread = "-print beside -print0"
	}
	return c
}

func (c *findCall) next(words ...string) bool {
	if len(c.words) == 0 || !slices.Contains(words, c.words[0]) {
		return false
	}
	c.words = c.words[1:]
	return true
}

func (c *findCall) either() findTest {
	first := c.both()
	for c.unread == "" && c.next("-o", "-or") {
		x, y := first, c.both()
		first = func(e *findEntry, a *findAnswer) bool { return x(e, a) || y(e, a) }
	}
	return first
}

// both reads conditions that must all hold. GNU find may ask one that stands after -prune or -print
// before it: then what is pruned, or printed, is not said.
func (c *findCall) both() findTest {
	does := c.does
	first := c.one()
	for c.unread == "" {
		if !c.next("-a", "-and") && (len(c.words) == 0 || slices.Contains([]string{"-o", "-or", ")", ","}, c.words[0])) {
			break
		}
		did, asks := c.does > does, c.asks
		x, y := first, c.one()
		if did && c.asks > asks && c.unread == "" {
			c.unread = "a condition after -prune or -print"
		}
		first = func(e *findEntry, a *findAnswer) bool { return x(e, a) && y(e, a) }
	}
	return first
}

// one is a condition, or an action.
func (c *findCall) one() findTest {
	always := func(*findEntry, *findAnswer) bool { return true }
	if len(c.words) == 0 {
		c.unread = "its end"
		return always
	}
	word := c.words[0]
	c.words = c.words[1:]
	switch word {
	case "!", "-not":
		x := c.one()
		return func(e *findEntry, a *findAnswer) bool { return !x(e, a) }
	case "(":
		x := c.either()
		if !c.next(")") && c.unread == "" {
			c.unread = word
		}
		return x
	case "-true":
		return always
	case "-false":
		return func(*findEntry, *findAnswer) bool { return false }
	case "-print", "-print0":
		c.does++
		c.acts, c.line, c.null = true, c.line || word == "-print", c.null || word == "-print0"
		return func(_ *findEntry, a *findAnswer) bool { a.printed = true; return true }
	case "-prune":
		c.does++
		return func(_ *findEntry, a *findAnswer) bool { a.pruned = true; return true }
	case "-name", "-iname", "-path", "-wholename", "-ipath", "-iwholename", "-type", "-maxdepth", "-mindepth":
	default:
		c.unread = word
		return always
	}
	if len(c.words) == 0 {
		c.unread = word
		return always
	}
	value := c.words[0]
	c.words = c.words[1:]
	c.asks++
	switch word {
	case "-maxdepth", "-mindepth":
		n, err := strconv.Atoi(value)
		switch {
		case err != nil || n < 0:
			c.unread = word + " " + value
		case word == "-maxdepth":
			c.max = n
		default:
			c.min = n
		}
		return always
	case "-type":
		kinds := strings.Split(value, ",")
		if slices.ContainsFunc(kinds, func(k string) bool { return len(k) != 1 || strings.IndexByte("fdlbcps", k[0]) < 0 }) {
			c.unread = word + " " + value
		}
		return func(e *findEntry, a *findAnswer) bool {
			if e.kind == 0 && a.unread == "" {
				a.unread = word + " of " + e.path
			}
			return slices.Contains(kinds, string(e.kind))
		}
	}
	folds := word[1] == 'i'
	if folds {
		value = strings.ToLower(value)
	}
	whole := !baseTests[word]
	return func(e *findEntry, a *findAnswer) bool {
		s := e.path
		if !whole {
			if s = strings.TrimRight(s, "/"); s == "" {
				s = "/"
			}
			s = s[strings.LastIndexByte(s, '/')+1:]
		}
		if folds {
			// the language says which letters outside ASCII are one: it counts where the pattern has one, or a name one whose small letter is in ASCII
			if strings.ContainsFunc(value, func(c rune) bool { return c > unicode.MaxASCII }) ||
				strings.ContainsFunc(s, func(c rune) bool { return c > unicode.MaxASCII && unicode.ToLower(c) <= unicode.MaxASCII }) {
				a.unread = cmp.Or(a.unread, word+" "+value)
			}
			s = strings.ToLower(s)
		}
		is, ok := shellrun.Fits(value, s)
		if !ok && a.unread == "" {
			a.unread = word + " " + value
		}
		return is
	}
}

// ask asks the expression of e.
func (c *findCall) ask(e *findEntry) findAnswer {
	var a findAnswer
	if e.depth < c.min || c.max >= 0 && e.depth > c.max {
		return a
	}
	is := c.test == nil || c.test(e, &a)
	a.printed = a.printed || is && !c.acts
	return a
}

// finds is what find prints, its words given, run in directory dir, and whether a NUL ends each name; ok is false, with a gap, where
// that is not known.
func (r *scripter) finds(words []catalog.CommandWord, dir string, at startPlace) (names []string, null, ok bool) {
	unread := func(what string) ([]string, bool, bool) {
		r.gap(model.ReasonUnexpandedMacro, at, "which files find names: "+what)
		return nil, false, false
	}
	var texts []string
	for _, w := range words {
		if !w.Exact {
			return unread(w.Path() + " decides it")
		}
		texts = append(texts, w.Text)
	}
	c := readFind(texts)
	if c.unread != "" {
		return unread(c.unread + " is not read")
	}
	for _, from := range c.from {
		all, ok := r.entries(shellline.Join(dir, from), at)
		if !ok {
			return nil, false, false
		}
		if w := r.find(shellline.Join(dir, from), true); w.source == "." {
			all = slices.DeleteFunc(all, func(e startEntry) bool {
				return e.rel == ".git" || strings.HasPrefix(e.rel, buildstep.GitDirectory+"/")
			})
			all = append(all, startEntry{rel: ".git", dir: true, odd: model.SkipVCSMetadata})
			for _, v := range buildstep.GitKeeps {
				all = append(all, startEntry{rel: ".git/" + v, dir: v == "hooks", odd: model.SkipVCSMetadata})
			}
		}
		pruned := map[string]bool{}
		for _, e := range append([]startEntry{{dir: true}}, all...) {
			f := findEntry{path: from, kind: 'f'}
			if e.rel != "" {
				f.path, f.depth = strings.TrimSuffix(from, "/")+"/"+e.rel, 1+strings.Count(e.rel, "/")
				if up := path.Dir(e.rel); pruned[up] {
					pruned[e.rel] = true
					continue
				}
			}
			switch {
			case e.dir:
				f.kind = 'd'
			case e.odd == model.SkipSymlink:
				f.kind = 'l'
			case e.odd == model.SkipNotRegular, e.odd == model.SkipMissing:
				f.kind = 0
			}
			a := c.ask(&f)
			if a.unread != "" {
				return unread(a.unread + " is not read")
			}
			if a.pruned && e.rel != "" {
				pruned[e.rel] = true
			} else if a.pruned {
				if a.printed {
					names = append(names, f.path)
				}
				break
			}
			if !a.printed {
				continue
			}
			if e.odd == model.SkipVCSMetadata || e.odd == model.SkipMissing {
				return unread(f.path + " is one, which the checkout is not read with")
			}
			names = append(names, f.path)
		}
	}
	slices.Sort(names)
	return slices.Compact(names), c.null, true
}

// scriptNames are the files the words of a script's commands name, where the script finds them: by find, or by a pattern.
type scriptNames struct {
	r    *scripter
	x    *shellAnswer
	at   startPlace
	read map[int]namesRead // by the number of the piece, which tells two apart
	each map[int]string    // what an OneOf is now
}

type namesRead struct {
	names []string
	ok    bool
}

// words are the words a word that may be any number of them is; ok is false where that is not known.
func (l *scriptNames) words(v shellrun.Value) (names []string, ok bool) {
	if len(v) == 1 && v[0].Kind != shellrun.Text && v[0].Name != shellrun.Files {
		p := v[0]
		switch {
		case p.By > 0:
			return l.once(p.N, func() ([]string, bool) { return l.printed(v, "") })
		case p.Kind == shellrun.Unknown && p.Name == shellrun.EachOf:
			return l.once(p.N, func() ([]string, bool) { return l.rounds(p.X) })
		}
	}
	if slices.ContainsFunc(v, func(p shellrun.Piece) bool { return p.Kind == shellrun.Unknown && p.Name == shellrun.Files }) {
		return l.pattern(v)
	}
	return nil, false
}

func (l *scriptNames) once(n int, f func() ([]string, bool)) ([]string, bool) {
	a, seen := l.read[n]
	if !seen {
		a.names, a.ok = f()
		l.read[n] = a
	}
	return a.names, a.ok
}

// rounds is v once for each file of the OneOf in it.
func (l *scriptNames) rounds(v shellrun.Value) (out []string, ok bool) {
	of := slices.IndexFunc(v, isOneOf)
	if of < 0 {
		return nil, false
	}
	names, ok := l.oneOf(&v[of])
	for _, n := range names {
		var b strings.Builder
		for i, p := range v {
			switch {
			case i == of:
				b.WriteString(n)
			case p.Kind == shellrun.Text:
				b.WriteString(p.Text)
			default:
				return nil, false
			}
		}
		out = append(out, b.String())
	}
	return out, ok
}

func isOneOf(p shellrun.Piece) bool {
	return p.Kind == shellrun.Unknown && p.Name == shellrun.OneOf
}

// oneOf are the words p may be, in turn.
func (l *scriptNames) oneOf(p *shellrun.Piece) ([]string, bool) {
	return l.once(p.N, func() ([]string, bool) {
		if p.Text == "" {
			return l.words(p.X)
		}
		return l.printed(p.X, p.Text)
	})
}

// pattern are the files pattern v names.
func (l *scriptNames) pattern(v shellrun.Value) (out []string, ok bool) {
	pattern := ""
	for _, p := range v {
		pattern += p.Text
		if p.Kind != shellrun.Text && p.Name != shellrun.Files {
			return nil, false // a value that is not known decides it: it stands in the word
		}
	}
	n, ok := shellrun.NamesOf(v)
	switch {
	case !ok:
		l.r.gap(model.ReasonUnexpandedMacro, l.at, "which files "+pattern+" names: the pattern is not read")
		return nil, false
	case n.Off.Unsure:
		l.r.gap(model.ReasonUnexpandedMacro, l.at, "which files "+pattern+" names: an option of the shell decides it, which may be set or not")
		return nil, false
	case n.Deep, n.Up:
		l.r.gap(model.ReasonUnexpandedMacro, l.at, "which files "+pattern+" names: the directory itself, or the one above, may be one")
		return nil, false
	}
	from := l.x.word(n.In, nil)
	if !path.IsAbs(n.From) && !from.Exact {
		l.r.gap(model.ReasonConfiguration, l.at, "which files "+pattern+" names: the directory the script is in there is not known")
		return nil, false
	}
	for _, e := range l.r.fitting(n, shellline.Join(from.Text, n.From), pattern, l.at) {
		name := n.From + e.rel
		if n.Dirs {
			name += "/"
		}
		out = append(out, name)
	}
	if len(out) == 0 && !n.Off.None { // the shell leaves the pattern as it is
		out = []string{pattern}
	}
	return out, true
}

// printed are the names the command that prints v does, each with end after it, or with "" as the words the shell makes of them; ok is
// false where that is not known, with a gap where find is what names them.
func (l *scriptNames) printed(v shellrun.Value, end string) (names []string, ok bool) {
	names, null, by, ok := l.output(v)
	if !ok {
		if by != "" {
			l.r.gap(model.ReasonUnexpandedMacro, l.at, "which files find names: "+by+" decides which of them are left")
		}
		return nil, false
	}
	odd := func(n string) bool { return strings.ContainsAny(n, " \t\n\\*?['\"") }
	switch {
	case null != (end == "\x00"):
		l.r.gap(model.ReasonUnexpandedMacro, l.at, "which files find names: what ends each name is not what the script reads to")
		return nil, false
	case null: // what stands at the ends of a name, or before a backslash, a read may take away
		odd = func(n string) bool { return strings.TrimSpace(n) != n || strings.ContainsRune(n, '\\') }
	case end != "":
		odd = func(n string) bool { return strings.TrimSpace(n) != n || strings.ContainsAny(n, "\\\n") }
	}
	if i := slices.IndexFunc(names, odd); i >= 0 {
		l.r.gap(model.ReasonUnexpandedMacro, l.at, "which files find names: the script may take "+strconv.Quote(names[i])+" apart")
		return nil, false
	}
	return names, true
}

// output is what the command that prints v does, by the commands each of which reads the one before. By is that of them which
// changes what find prints, where one does.
func (l *scriptNames) output(v shellrun.Value) (names []string, null bool, by string, ok bool) {
	if len(v) != 1 || v[0].By == 0 {
		return nil, false, "", false
	}
	run := &l.x.Runs[v[0].By-1]
	words := l.x.words(run.Words, map[int]bool{})
	if len(words) == 0 || !words[0].Exact {
		return nil, false, "", false
	}
	name, args := path.Base(words[0].Text), words[1:]
	if name == "find" {
		names, null, ok = l.r.finds(args, exactValue(run.Dir), l.at)
		return names, null, "", ok
	}
	names, null, by, ok = l.output(run.Reads)
	if !ok {
		return nil, false, by, false
	}
	sorts := name == "sort"
	reads := false
	for _, w := range args {
		if w.Text == "--zero-terminated" {
			reads = true
			continue
		}
		letters, is := strings.CutPrefix(w.Text, "-")
		sorts = sorts && w.Exact && is && letters != "" && strings.Trim(letters, "bdfirnuVz") == ""
		reads = reads || strings.ContainsRune(letters, 'z')
	}
	if !sorts || reads != null || strings.ContainsRune(joined(args), 'u') && strings.ContainsAny(joined(args), "bdfinV") { // of two that are alike there but not the same one is left out
		return nil, false, name, false
	}
	return names, null, "", true
}

func joined(words []catalog.CommandWord) string {
	var b strings.Builder
	for _, w := range words {
		if w.Text != "--zero-terminated" {
			b.WriteString(w.Text)
		}
	}
	return b.String()
}

// passed are the words of the command xargs runs with what run reads; ok is false where run is no such call, or not all of it is read.
func passed(run *shellrun.Run) (words []shellrun.Word, ok bool) {
	text := func(i int) string {
		if i < len(run.Words) && !run.Words[i].Many && !run.Words[i].Group {
			return exactValue(run.Words[i].Value)
		}
		return ""
	}
	if path.Base(text(0)) != "xargs" || run.Reads == nil {
		return nil, false
	}
	end, put, i := "", "", 1
options:
	for ; ; i++ {
		s := text(i)
		switch {
		case s == "-0", s == "--null":
			end = "\x00"
		case s == "-r", s == "-t", s == "--no-run-if-empty", s == "-r0", s == "-0r":
			if strings.ContainsRune(s, '0') {
				end = "\x00"
			}
		case s == "-n", s == "-P", s == "-L", s == "-I":
			i++
			if v := text(i); v == "" {
				return nil, false
			} else if s == "-I" {
				put = v
			}
		case len(s) > 2 && slices.Contains([]string{"-n", "-P", "-L", "-I"}, s[:2]):
			if s[:2] == "-I" {
				put = s[2:]
			}
		case s == "" || s[0] == '-':
			return nil, false
		default:
			break options
		}
	}
	if put != "" && end == "" {
		end = "\n"
	}
	name := shellrun.Piece{Kind: shellrun.Unknown, Name: shellrun.OneOf, Text: end, N: -1, X: run.Reads}
	if put == "" {
		each := shellrun.Piece{Kind: shellrun.Unknown, Name: shellrun.EachOf, N: -2, X: shellrun.Value{name}}
		return append(slices.Clone(run.Words[i:]), shellrun.Word{Many: true, Value: shellrun.Value{each}}), true
	}
	for ; i < len(run.Words); i++ {
		w := run.Words[i]
		if s := text(i); strings.Contains(s, put) {
			w.Value = nil
			for k, t := range strings.Split(s, put) {
				if k > 0 {
					w.Value = append(w.Value, name)
				}
				if t != "" {
					w.Value = append(w.Value, shellrun.Piece{Kind: shellrun.Text, Text: t})
				}
			}
		}
		words = append(words, w)
	}
	return words, true
}

// turns is the OneOf a command is run with in turn, in its words or in the directory it runs in; nil where it is none, or more than one.
func turns(ws []shellrun.Word, dir shellrun.Value) *shellrun.Piece {
	var some *shellrun.Piece
	more := false
	var value func(v shellrun.Value)
	value = func(v shellrun.Value) {
		for i := range v {
			switch p := &v[i]; {
			case p.Kind == shellrun.Choice:
				value(p.X)
				value(p.Y)
			case isOneOf(*p):
				more = more || some != nil && some.N != p.N
				some = p
			}
		}
	}
	var words func(ws []shellrun.Word)
	words = func(ws []shellrun.Word) {
		for _, w := range ws {
			value(w.Value)
			words(w.X)
			words(w.Y)
		}
	}
	value(dir)
	words(ws)
	if more {
		return nil
	}
	return some
}

// lists reports words of which one may be any number of them.
func lists(ws []shellrun.Word) bool {
	return slices.ContainsFunc(ws, func(w shellrun.Word) bool { return w.Many || lists(w.X) || lists(w.Y) })
}

// baseTests are the tests of find that look at a file's own name, as others look at its path.
var baseTests = map[string]bool{"-name": true, "-iname": true}

// option reports a word written as an option is.
func option(word string) bool { return word != "" && word[0] == '-' }
