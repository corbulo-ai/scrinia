package gql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/fanout"
	"github.com/corbulo-ai/scrinia/internal/comments"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// sourceLines finds lines by their text. The text is read from the checkout when it is asked, so the index holds none of it; the digest
// the index has of a file says whether the file is the one it means.

// lineOfText is one line found.
type lineOfText struct {
	file *query.Node
	line uint32
	at   int // the first byte of the match in the file
	text string
	// comment is whether the match begins in a comment; nil: not known for the file's language
	comment *bool
}

// textFile is what one file gave.
type textFile struct {
	node  *query.Node
	lines []lineOfText
	read  bool   // it was searched
	held  int    // lines that were not searched, as they may hold a secret
	gone  string // why nothing of it was searched; "": it was
}

// sourceLines answers the lines of the files the index lists that hold a text or match an expression.
func (e *Engine) sourceLines(ctx context.Context, a map[string]any) (any, error) {
	re, err := lineExpression(a)
	if err != nil {
		return nil, err
	}
	if e.cfg.Checkout == "" {
		return nil, refuse("sourceLines reads the files of the checkout, and none is given here")
	}
	if e.cfg.CallRoles == nil { // what of a setting or a command is a secret is not known
		return nil, errNoCallRoles
	}
	asked, left, generation, err := e.textFiles(ctx, a)
	if err != nil {
		return nil, err
	}
	set, err := e.settingLines(ctx, strArg(a, "in"))
	if err != nil {
		return nil, err
	}
	files, err := e.searched(ctx, append(slices.Clone(asked), left...), re, set.hidden)
	if err != nil {
		return nil, err
	}
	if err := e.withoutUsedSecrets(ctx, files, set); err != nil {
		return nil, err
	}
	var rows []lineOfText
	gaps := []*obj{}
	held, secret, first := 0, 0, ""
	whole, gone := 0, 0
	for _, f := range files[:len(asked)] {
		rows = append(rows, f.lines...)
		switch {
		case f.gone != "":
			gone++
			gaps = append(gaps, buildGap("OutsideCode", f.node.Name+":0", f.node.Name+": "+f.gone))
		case f.held > 0:
			if secret++; first == "" {
				first = f.node.Name + ":0"
			}
			held += f.held
		case f.read:
			whole++
		}
	}
	if held > 0 {
		gaps = append(gaps, buildGap("OutsideCode", first, fmt.Sprintf("%d lines in %d files that are no code may hold a secret and were not searched, this file the first; "+
			"with in: the same of one folder or file", held, secret)))
	}
	if place := firstSetting(asked, set); place != "" { // said whether one was found or not: what was, would tell the secret
		gaps = append(gaps, buildGap("OutsideCode", place, "a line that gives a variable a value which code uses as a secret is not told if it is found"))
	}
	gaps = append(gaps, leftOutLines(files[len(asked):])...)
	o := pagedList("SourceLineList", rows, gaps, e.sourceLineRow)
	o.vals["searched"] = searchedText(whole, secret, held, gone)
	o.lazy["answer"] = func(context.Context, call) (any, error) { return e.linesAnswer(generation, rows) }
	return o, nil
}

// searchedText says in one line how much was searched: whole files, secret more without the held lines that may hold a secret, and gone not at all.
func searchedText(whole, secret, held, gone int) string {
	out := fmt.Sprintf("%d files were searched whole", whole)
	if secret > 0 {
		out += fmt.Sprintf(", and %d but for %d lines that may hold a secret", secret, held)
	}
	if gone > 0 {
		out += fmt.Sprintf("; %d were not searched (gaps)", gone)
	}
	return out
}

// lineExpression is the one expression of what a asks for.
func lineExpression(a map[string]any) (*regexp.Regexp, error) {
	texts, pattern := listArg(a, "text"), strArg(a, "regex")
	switch {
	case (len(texts) == 0) == (pattern == ""):
		return nil, refuse("sourceLines takes text or regex, one of the two")
	case slices.Contains(texts, ""):
		return nil, refuse("sourceLines(text:): an empty text is in every line")
	case slices.ContainsFunc(texts, func(t string) bool { return strings.ContainsAny(t, "\r\n") }):
		return nil, refuse("sourceLines(text:): a text with a line end is in no line; ask for the lines one by one")
	case pattern == "":
		for i, t := range texts {
			texts[i] = regexp.QuoteMeta(t)
		}
		pattern = strings.Join(texts, "|")
	}
	if boolArg(a, "ignoreCase") {
		pattern = "(?i:" + pattern + ")"
	}
	// its time is linear in the text it reads, whatever it is; one that would need a large machine is refused here
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, refuse("sourceLines(regex:): %v; the syntax is RE2's, which has no look-around and no back-reference", err)
	}
	return re, nil
}

// aside are the classes of files a list leaves out unless it is asked for them (scope).
var aside = []string{testsLeftOut.class, "Generated", "Vendored"}

// textFiles are the files to search, in the order of their paths, and those whose lines are told as left out.
func (e *Engine) textFiles(ctx context.Context, a map[string]any) (asked, left []*query.Node, generation string, err error) {
	w := when{"codeOrigin": []string{"Repository"}} // a library's files are not in the checkout
	if in := strArg(a, "in"); in != "" {
		w["name"] = nameOf("path", "^"+regexp.QuoteMeta(in))
	}
	if l := strArg(a, "language"); l != "" {
		w["language"] = []string{l}
	}
	st, err := findStep([]string{"file"}, w)
	if err != nil {
		return nil, nil, "", err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, nil, "", err
	}
	for _, n := range e.rn.wrap(s).results() {
		if !boolArg(a, "tests") && slices.Contains(aside, attr(n, "fileClass")) {
			left = append(left, n)
		} else {
			asked = append(asked, n)
		}
	}
	if strArg(a, "in") != "" && len(asked) == 0 { // who names a folder of such files asks of it (placed)
		for _, n := range left {
			if attr(n, "fileClass") != testsLeftOut.class {
				asked = append(asked, n)
			}
		}
		left = slices.DeleteFunc(left, func(n *query.Node) bool { return attr(n, "fileClass") != testsLeftOut.class })
	}
	byPath := func(a, b *query.Node) int { return strings.Compare(a.Name, b.Name) }
	slices.SortFunc(asked, byPath)
	slices.SortFunc(left, byPath)
	same := func(a, b *query.Node) bool { return a.Name == b.Name }
	return slices.CompactFunc(asked, same), slices.CompactFunc(left, same), s.Query.Generation, nil
}

// settings are the lines of configuration files that state a value.
type settings struct {
	hidden map[string]map[uint32]bool                // by file: no answer shows the value
	open   map[string]map[uint32][]query.FileSetting // by file: the code decides, by what it uses the variable for (secretsOf)
}

// variableName is a key that may be the name of a variable code reads.
var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// settingLines are the settings of the files under in. What the code uses a value for is asked only of what is found: it takes longer than the search.
func (e *Engine) settingLines(ctx context.Context, in string) (settings, error) {
	out := settings{hidden: map[string]map[uint32]bool{}, open: map[string]map[uint32][]query.FileSetting{}}
	set, err := e.rn.rd.FileSettings(ctx, in)
	if err != nil {
		return out, fmt.Errorf("gql: the settings the files under %q state: %w", in, err)
	}
	for _, r := range set.Rows {
		hide := r.Withheld
		if !hide && r.Value != "" {
			hide = e.hides(nil, r)
		}
		switch {
		case hide:
			if out.hidden[r.Path] == nil {
				out.hidden[r.Path] = map[uint32]bool{}
			}
			out.hidden[r.Path][r.Line] = true
		case r.Value != "" && (variableName.MatchString(r.Key) || withheld.Address(r.Value)):
			if out.open[r.Path] == nil {
				out.open[r.Path] = map[uint32][]query.FileSetting{}
			}
			out.open[r.Path][r.Line] = append(out.open[r.Path][r.Line], r)
		}
	}
	return out, nil
}

// hides reports whether an answer shows the value of r not at all or not whole.
func (e *Engine) hides(secrets *secretVariables, r query.FileSetting) bool {
	text, _, hidden, _ := e.shown(secrets, r.Key, r.ConfigValue)
	return hidden || text != r.Value
}

// withoutUsedSecrets takes out of files the lines found that state a value which the code uses as a secret.
func (e *Engine) withoutUsedSecrets(ctx context.Context, files []textFile, set settings) error {
	for i := range files {
		open := set.open[files[i].node.Name]
		if len(open) == 0 {
			continue
		}
		var failed error
		files[i].lines = slices.DeleteFunc(files[i].lines, func(l lineOfText) bool {
			return slices.ContainsFunc(open[l.line], func(r query.FileSetting) bool {
				secrets, err := e.secretsOf(ctx, query.ConfigEnd{Key: "any", Values: []query.ConfigValue{r.ConfigValue}})
				failed = errors.Join(failed, err)
				return err != nil || e.hides(secrets, r)
			})
		})
		if failed != nil {
			return failed
		}
	}
	return nil
}

// firstSetting is the place of the first setting in files whose value the code decides about; "" for none.
func firstSetting(files []*query.Node, set settings) string {
	for _, f := range files {
		if open := set.open[f.Name]; len(open) > 0 {
			lines := make([]uint32, 0, len(open))
			for l := range open {
				lines = append(lines, l)
			}
			return fmt.Sprintf("%s:%d", f.Name, slices.Min(lines))
		}
	}
	return ""
}

// searched is what each of files gives, read side by side: reading and searching one is work of a processor.
func (e *Engine) searched(ctx context.Context, files []*query.Node, re *regexp.Regexp, hidden map[string]map[uint32]bool) ([]textFile, error) {
	out := make([]textFile, len(files))
	if len(files) == 0 {
		return out, nil
	}
	width := fanout.Width{Lane: "source lines", N: runtime.GOMAXPROCS(0), Derivation: "one file a processor: a file is in memory while it is searched"}
	g, err := fanout.NewGroup(ctx, fanout.Config{Width: width.Within(len(files))})
	if err != nil {
		return nil, err
	}
	for i, n := range files {
		if err := g.Go(fanout.Unit{Index: i, Name: n.Name}, func(ctx context.Context) error {
			var err error
			out[i], err = e.searchFile(ctx, n, re, hidden[n.Name])
			return err
		}); err != nil {
			break // stopped: Wait says why
		}
	}
	if err := g.Wait(); err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		return nil, err
	}
	return out, nil
}

// noLines are the files of the index's list that hold no lines of the checkout.
var noLines = []string{"Symlink", "NotRegular", "VCSMetadata"}

// checkedEvery is how many lines are read between two looks at whether the document's time is over.
const checkedEvery = 1024

// searchFile searches one file. What is not searched in it does not say whether it would have been found.
func (e *Engine) searchFile(ctx context.Context, n *query.Node, re *regexp.Regexp, hidden map[uint32]bool) (textFile, error) {
	out := textFile{node: n}
	if slices.Contains(noLines, attr(n, "skip")) {
		return out, nil
	}
	if withheld.EnvironmentFile(n.Name) {
		out.gone = "an environment file: nothing of it is shown, and it was not searched"
		return out, nil
	}
	src, err := e.checkoutFile(n.Name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		out.gone = "it is not in the checkout any more"
		return out, nil
	case err != nil:
		out.gone = "it can't be read"
		return out, nil
	}
	if d := attr(n, "digest"); d != "" {
		if sum := sha256.Sum256(src); hex.EncodeToString(sum[:]) != d {
			out.gone = "it changed since the index was made, so its lines are not the ones the graph means; index again"
			return out, nil
		}
	}
	if bytes.IndexByte(src[:min(len(src), 8000)], 0) >= 0 { // as git tells a file that is no text
		return out, nil
	}
	out.read = true
	language := attr(n, "language")
	_, code := comments.Of(language, nil)
	guarded := secretLines{e: e, hidden: hidden}
	var spans comments.Spans
	for at, line := 0, uint32(1); at < len(src); line++ {
		if line%checkedEvery == 0 && ctx.Err() != nil {
			return out, ctx.Err()
		}
		end := len(src)
		if k := bytes.IndexByte(src[at:], '\n'); k >= 0 {
			end = at + k
		}
		text := bytes.TrimSuffix(src[at:end], []byte("\r"))
		if !code && guarded.holds(line, string(text)) {
			out.held++
		} else if m := re.FindIndex(text); m != nil {
			l := lineOfText{file: n, line: line, at: at + m[0], text: strings.ToValidUTF8(strings.TrimSpace(string(text)), string(utf8.RuneError))}
			if code {
				if spans == nil {
					spans, _ = comments.Of(language, src)
				}
				in := spans.Holds(l.at)
				l.comment = &in
			}
			out.lines = append(out.lines, l)
		}
		at = end + 1
	}
	return out, nil
}

// checkoutFile reads a file of the checkout; a path that leads out of it, by a link too, is none.
func (e *Engine) checkoutFile(name string) ([]byte, error) {
	root, err := os.OpenRoot(e.cfg.Checkout)
	if err != nil {
		return nil, err
	}
	b, err := root.ReadFile(filepath.FromSlash(name))
	return b, errors.Join(err, root.Close())
}

// secretLines tells the lines of a file that is no code which may hold a secret: those of a setting whose value is withheld, with what
// stands further in below it, those of a private key, and those that read as a secret given to a name or a command.
type secretLines struct {
	e      *Engine
	hidden map[uint32]bool
	key    bool // within a private key
	below  int  // the indentation of the withheld setting above; -1 and 0: none
}

var (
	keyBegins = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY`)
	keyEnds   = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY`)
	// given is a name and the text it is given, as the formats of settings write it
	given = regexp.MustCompile(`^[\s\-*#;/]*(?:export\s+|set\s+)?["'` + "`" + `]?([A-Za-z_][\w.\-]*)["'` + "`" + `]?\s*[:=]\s*["'` + "`" + `]?(.*?)["'` + "`" + `]?[,;]?\s*$`)
)

func (s *secretLines) holds(line uint32, text string) bool {
	if s.key || keyBegins.MatchString(text) {
		s.key = !keyEnds.MatchString(text)
		return true
	}
	in := len(text) - len(strings.TrimLeft(text, " \t"))
	if s.hidden[line] {
		s.below = in + 1
		return true
	}
	if s.below > 0 {
		if strings.TrimSpace(text) != "" && in >= s.below {
			return true
		}
		if strings.TrimSpace(text) != "" {
			s.below = 0
		}
	}
	if m := given.FindStringSubmatch(text); m != nil && m[2] != "" && secretSetting(m[1], m[2]) {
		return true
	}
	return s.e.withoutKeys(text) != text
}

// leftOutLines are the gaps for what was found in files the question leaves out, one for each class of them.
func leftOutLines(files []textFile) []*obj {
	var out []*obj
	for _, class := range aside {
		n, first := 0, ""
		for _, f := range files {
			if attr(f.node, "fileClass") != class || len(f.lines) == 0 {
				continue
			}
			if n += len(f.lines); first == "" {
				first = fmt.Sprintf("%s:%d", f.node.Name, f.lines[0].line)
			}
		}
		if n == 0 {
			continue
		}
		where := testsLeftOut.of
		for _, c := range leftOutClasses {
			if c.class == class {
				where = c.of
			}
		}
		out = append(out, buildGap("OutsideCode", first, fmt.Sprintf("%d lines %s: tests: true lists them", n, where)))
	}
	return out
}

func (e *Engine) sourceLineRow(l lineOfText) *obj {
	o := newObj("SourceLine")
	place := fmt.Sprintf("%s:%d", l.file.Name, l.line)
	o.vals["place"], o.vals["source"], o.vals["checked"] = place, l.text, attr(l.file, "digest") != ""
	o.vals["comment"] = nil
	if l.comment != nil {
		o.vals["comment"] = *l.comment
	}
	o.lazy["file"] = func(context.Context, call) (any, error) { return e.fileRow(l.file, nil), nil }
	o.lazy["function"] = func(ctx context.Context, _ call) (any, error) {
		s, err := e.rn.run(ctx, recipe{linesStep(map[string][]uint32{l.file.Name: {l.line}}, true)})
		if err != nil {
			return nil, err
		}
		w := e.rn.wrap(s)
		for _, n := range w.results() {
			return e.functionRow(n, w), nil
		}
		return (*obj)(nil), nil
	}
	o.lazy["declares"] = func(ctx context.Context, _ call) (any, error) { return e.declaredOn(ctx, l) }
	o.lazy["ops"] = func(ctx context.Context, c call) (any, error) { return e.at(ctx, place, listArg(c.args, "op")) }
	return o
}

// declaredOn are the fields, variables and constants whose declaration begins on line l. Those of a file are asked once.
func (e *Engine) declaredOn(ctx context.Context, l lineOfText) (any, error) {
	w := when{}
	names(w, nameOf("variable", "."), nameOf("path", "^"+regexp.QuoteMeta(l.file.Name)+"$"))
	st, err := findStep([]string{"decl"}, w)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	out, sec := []*obj{}, e.rn.wrap(s)
	for _, n := range sec.results() {
		if n.Line == l.line {
			out = append(out, e.fieldRow(n, sec))
		}
	}
	return out, nil
}

// linesKind is the kind of an answer that is lines: within: takes its operations, or the functions around them.
const linesKind = "SourceLine"

// linesAnswer keeps the lines found as an answer of the session.
func (e *Engine) linesAnswer(generation string, rows []lineOfText) (any, error) {
	by := map[string][]uint32{}
	for _, l := range rows {
		by[l.file.Name] = append(by[l.file.Name], l.line)
	}
	if generation != "" {
		if err := e.sess.pin(generation); err != nil {
			return nil, err
		}
	}
	return e.sess.add(recipe{linesStep(by, false)}, linesKind), nil
}

func linesStep(lines map[string][]uint32, around bool) step {
	return step{Do: doLines, Lines: lines, Around: around}
}

// onLines answers step s: the operations that begin on its lines, or with Around the innermost functions the lines are in.
func (rn *runner) onLines(ctx context.Context, s step) (*query.Section, error) {
	var parts []*query.Section
	files := make([]string, 0, len(s.Lines))
	for f := range s.Lines {
		files = append(files, f)
	}
	slices.Sort(files)
	for _, f := range files {
		for _, l := range s.Lines[f] {
			at, err := fromEngine(rn.rd.At(ctx, f, l))
			if err != nil {
				return nil, err
			}
			if s.Around {
				at = functionsOf(at)
			}
			parts = append(parts, at)
		}
	}
	if len(parts) == 0 {
		none, err := findStep([]string{"value"}, when{"name": nameOf("path", "$.^")}) // a path no file has
		if err != nil {
			return nil, err
		}
		return fromEngine(rn.rd.Run(ctx, query.Written{Text: none.Text}))
	}
	for len(parts) > 1 { // a few at a time: a union looks each of its rows up in every answer it is of
		var next []*query.Section
		for some := range slices.Chunk(parts, unitedAtOnce) {
			if len(some) == 1 {
				next = append(next, some[0])
				continue
			}
			u, err := fromEngine(query.Combine(query.AskUnion, some...))
			if err != nil {
				return nil, err
			}
			next = append(next, u)
		}
		parts = next
	}
	return parts[0], nil
}

// unitedAtOnce is how many answers one union takes.
const unitedAtOnce = 32

// functionsOf is an answer of a line with the function around it as its result, where it has one.
func functionsOf(at *query.Section) *query.Section {
	out := *at
	out.Result = []string{}
	for _, n := range at.Nodes {
		unsure := slices.ContainsFunc(at.Breaks, func(b query.Break) bool { return b.At == n.ID }) // where it ends is not known
		if n.Kind == query.NodeCallable && !unsure {
			out.Result = append(out.Result, n.ID)
		}
	}
	return &out
}
