package withheld

import (
	"regexp"
	"strings"
)

// A command stands in a file as text (a package script, a recipe's line, a workflow's step), with what the file's own tool puts into it
// not yet there ($(X), ${{ secrets.X }}), or as a list of its words. Lang/shellscript, which has a script's commands parsed, cuts
// them by the same options and the same Value; testdata/commands.txt holds the two to one answer.

// variableForm is a word that names a variable, a shell's, make's or a workflow's, and holds no value of it.
var variableForm = regexp.MustCompile(`^(\$\w+|\$\{\w+\}|\$\(\w+\)|\$\$\w+|\$\$\{\w+\}|\$\{\{[\w.\s-]+\}\}|%\w+%)$`)

// assigned is the name of a variable a word gives a value.
var assigned = regexp.MustCompile(`^[A-Za-z_]\w*$`)

// shellCommand is the option after which a shell takes a command (sh -c, bash -lc).
var shellCommand = regexp.MustCompile(`^-[a-z]*c$`)

// redirected is the sign a word that sends or takes a stream begins with (>f, 2>&1); what follows it says where, and is no word of the program.
var redirected = regexp.MustCompile(`^[0-9&]*(>>?|<)[|&]?`)

// leading are the words a command may stand after: the shell's own, and programs that run the one they are given.
var leading = map[string]bool{"{": true, "!": true, "if": true, "then": true, "elif": true, "else": true, "while": true, "until": true, "do": true, "time": true, "exec": true, "command": true, "sudo": true}

// maxNested is how many quotes and substitutions one inside the other are read. Each is read again for the commands in it, so
// the cost of a text is its length times this; what is deeper is cut.
const maxNested = 8

// commandReader reads commands; read counts the characters it looked at.
type commandReader struct {
	options Options
	read    int
	command bool // the text names a program of options, or gives one of them a secret
}

// Command is the command text with Mark for each secret in it: what the options give that take one, and what Value says is one. A
// variable stays: it is a name. A command inside a quoted word (sh -c "…") or a substitution is read the same way.
func (o Options) Command(text string) string {
	return (&commandReader{options: o}).without(text, 0)
}

// CommandIn is a text that may be a command and may be any value (a makefile's variable): Command of it where it names a program of the
// options, or gives one of them a secret, and else the text as it is.
func (o Options) CommandIn(text string) string {
	r := &commandReader{options: o}
	if left := r.without(text, 0); r.command {
		return left
	}
	return text
}

// Words is a command given as the list of its words, as Command is one given as text; before are the words that stand in front of
// them in another list (the entrypoint an image's command is given to).
func (o Options) Words(before, words []string) []string {
	r, options, last := &commandReader{options: o}, o.Reader(), ""
	for _, w := range before {
		options.Next(w)
		last = w
	}
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = r.element(w, last, options)
		last = flagOf(w, out[i])
	}
	return out
}

// element is word of a list, the one after last in the command that options read, without its secrets.
func (r *commandReader) element(word, last string, options *Reader) string {
	at, known := options.Next(word)
	if at >= 0 {
		return word[:at] + unlessVariable(word[at:], word[at:])
	}
	if shellCommand.MatchString(last) {
		return r.without(word, 1)
	}
	as, value := valueIn(word, last, known)
	name := word[:len(word)-len(value)]
	if Named(as) && (variableForm.MatchString(value) || Value(as, value) == ByName) {
		return name + unlessVariable(value, value)
	}
	if strings.ContainsAny(value, " \t\n") { // it may be a command of its own
		value = r.without(value, 1)
	}
	return name + withoutSecrets(as, value)
}

// flagOf is word as the one before the next; none where it is an option with its value in it (-psecret), which left is without: that
// says nothing of the next.
func flagOf(word, left string) string {
	if strings.HasPrefix(word, "-") && strings.Contains(left, Mark) {
		return ""
	}
	return word
}

// valueIn is whose value a word is, or what follows its =, and that value; known: it is no secret, whatever it looks like.
func valueIn(word, last string, known bool) (as, value string) {
	name, value, joined := strings.Cut(word, "=")
	joined = joined && (assigned.MatchString(name) || Flag(name))
	if !joined {
		name, value = "", word
		if Flag(last) && !strings.HasPrefix(word, "-") {
			name = last
		}
	}
	if known {
		name = NoSecret
	}
	return name, value
}

func (r *commandReader) without(text string, nested int) string {
	if nested > maxNested {
		return Mark
	}
	var out []string // the text without its secrets, by its words and what stands between them
	options := r.options.Reader()
	last := "" // the command's last word: after a shell's -c, a quoted one is a command
	// logins are the words of a pipeline so far that hold name:password, by their place in out, as they are left where one of its
	// programs reads such lines (reads); printed those a program prints, or that are passed as they stand (<<<), as they are left where one
	// reads a secret from its input
	logins, reads := map[int]string{}, false
	printed, begins, puts, passes, sends := map[int]string{}, true, false, false, false
	braces := 0 // what is printed within { … } is printed together
	for text != "" {
		w, end := r.nextWord(text)
		between := text[:w]
		if strings.ContainsAny(between, ";|&()\n") && !continued(between) && (!sends || between != "&") { // 2>&1 goes on
			before := options.last
			options, last = r.options.Reader(), ""
			if strings.Trim(between, " \t\r\n") == "" { // the lines of a .netrc are parted as its words are
				options.last = before
			}
			begins, reads, puts, passes, sends = true, false, false, false, false
			if sign := strings.Trim(between, " \t\r\n\\()"); sign != "|" && sign != "|&" && braces == 0 {
				clear(logins)
				clear(printed)
			}
		}
		word := text[w:end]
		text = text[end:]
		left := r.shown(word, last, options, nested)
		out = append(out, between, left)
		plain := unquoted(word)
		at := -1
		switch here, passed := strings.CutPrefix(plain, "<<<"); {
		case passed:
			if passes = here == ""; !passes && Printed(here) >= 0 {
				at = len("<<<")
			}
		case passes:
			at, passes = Printed(plain), false
		case sends: // where the stream goes
			sends = false
		case redirected.MatchString(word):
			sends = redirected.FindString(word) == word
		case puts:
			at = Printed(plain)
		}
		if at >= 0 {
			printed[len(out)-1] = cutAfter(left, plain, at)
		}
		switch plain {
		case "{":
			braces++
		case "}":
			braces = max(0, braces-1)
		}
		if name, _, set := strings.Cut(plain, "="); begins && plain != "" && !leading[plain] && (!set || !assigned.MatchString(name)) { // after what is set for it
			begins, puts = false, Prints(plain)
		}
		last = flagOf(plain, left)
		r.command = r.command || r.options.names(last)
		reads = reads || r.options.Reads(last)
		if at := Password(last); at >= 0 {
			logins[len(out)-1] = last[:at] + Mark
		}
		if reads {
			for i, as := range logins {
				out[i] = as
			}
			clear(logins)
		}
		if options.Input() && len(printed) > 0 {
			for i, as := range printed {
				out[i] = as
			}
			clear(printed)
			r.command = true
		}
	}
	return strings.Join(out, "")
}

// shown is word without its secrets, the one after last in the command that options read.
func (r *commandReader) shown(word, last string, options *Reader, nested int) string {
	if word == "" {
		return ""
	}
	plain := unquoted(word)
	if redirected.MatchString(word) { // no value of the option before it
		last = ""
	}
	at, known := options.Next(plain)
	r.command = r.command || at >= 0
	inside := r.withinQuotes(word, nested) // what a command inside is given is no longer there
	switch {
	case at >= 0:
		return cutAfter(inside, plain, at)
	case shellCommand.MatchString(last) && r.quoted(word).length == len(word):
		return inside
	}
	as, value := valueIn(plain, last, known)
	if name := plain[:len(plain)-len(value)]; name != "" { // NAME=value, --name=value
		if Named(as) && (variableForm.MatchString(value) || Value(as, value) == ByName) {
			return cutAfter(inside, plain, len(name))
		}
		open, body, shut := r.unwrapped(inside)
		given, held := strings.CutPrefix(body, name)
		if !held { // quotes within the name
			open, shut = "", ""
			_, given, _ = strings.Cut(bare(inside), "=")
		}
		from, given, to := r.unwrapped(given)
		if left := withoutSecrets(as, given); left != given {
			if hidden(left) {
				from, to = "", ""
			}
			return open + name + from + left + to + shut
		}
		return inside
	}
	if Value(as, plain) == ByName {
		return unlessVariable(plain, inside)
	}
	open, body, shut := r.unwrapped(inside)
	if left := withoutSecrets(as, body); hidden(left) && left != body {
		return left
	} else if left != body {
		return open + left + shut
	}
	return inside
}

// unwrapped is a word that is one quoted text parted into its quotes and the text; another word is as a shell gives it to the program.
func (r *commandReader) unwrapped(word string) (open, body, shut string) {
	if q := r.quoted(word); q.length > 0 && q.length == len(word) && q.shut == q.open && word[0] != '`' {
		return word[:q.open], word[q.open : len(word)-q.shut], word[len(word)-q.shut:]
	}
	return "", bare(word), ""
}

// Text is text, one thing that may be named or addressed, with Mark for what of it is written as a secret is, or what it gives itself to a name that says so.
func Text(text string) string { return withoutSecrets("", text) }

// withoutSecrets is text, the value of name ("" for none), with Mark for what is written as a secret is, or what the text itself
// gives to a name that says so (a header, a parameter).
func withoutSecrets(name, text string) string {
	text = Addresses(text)
	if at := Given(text); at >= 0 && Value(name, text[:at]) == No { // what stands before it says whose it is
		text = text[:at] + cut(text[at:])
	}
	if Value(name, text) != No {
		return cut(text)
	}
	if at := Inside(text); at >= 0 {
		text = text[:at] + cut(text[at:])
	}
	return text
}

// unlessVariable is word, which reads plain, but cut where it is more than a variable's name.
func unlessVariable(plain, word string) string {
	if variableForm.MatchString(plain) {
		return word
	}
	return cut(word)
}

// continued reports whether what stands between two words is a line carried on (\ before its end).
func continued(between string) bool {
	return strings.Contains(between, "\n") && !strings.ContainsAny(between, ";|&()") && strings.Contains(between, "\\")
}

const wordEnds = " \t\r\n;|&()"

// nextWord is where the next word of text starts and ends: up to white space or a sign that ends a command, outside quotes and
// outside a substitution ($(…), ${…}). A quote that is not closed runs to the end.
func (r *commandReader) nextWord(text string) (start, end int) {
	for start < len(text) && (strings.IndexByte(wordEnds, text[start]) >= 0 ||
		text[start] == '\\' && start+1 < len(text) && strings.IndexByte("\r\n", text[start+1]) >= 0) {
		start++
	}
	r.read += start
	for end = start; end < len(text); {
		if q := r.quoted(text[end:]); q.length > 0 {
			end += q.length
			continue
		}
		if strings.IndexByte(wordEnds, text[end]) >= 0 {
			return start, end
		}
		end++
		r.read++
	}
	return start, end
}

// quotes are what a quoted part or a substitution starts and ends with.
var quotes = [][2]string{{`\"`, `\"`}, {`"`, `"`}, {`'`, `'`}, {"`", "`"}, {"$(", ")"}, {"${", "}"}}

// quotedPart is the quoted part or the substitution a text begins with: its length (0: none), and the lengths of its start and
// its end; the end is 0 where it is not closed, and it then runs to the end of the text.
type quotedPart struct{ length, open, shut int }

func (r *commandReader) quoted(text string) quotedPart {
	for _, q := range quotes {
		if !strings.HasPrefix(text, q[0]) {
			continue
		}
		depth := 1
		for i := len(q[0]); i < len(text); i++ {
			r.read++
			switch {
			case strings.HasPrefix(text[i:], q[1]):
				depth--
				if depth == 0 {
					return quotedPart{i + len(q[1]), len(q[0]), len(q[1])}
				}
			case q[0] != q[1] && text[i] == q[0][1]:
				depth++
			case q[0] == `"` && text[i] == '\\':
				i++ // the next character is none that ends it
			}
		}
		return quotedPart{length: len(text), open: len(q[0])}
	}
	return quotedPart{}
}

var noQuotes = strings.NewReplacer(`\"`, "", `"`, "", `'`, "")

// unquoted is word as a shell gives it to the program, its quotes left out.
func unquoted(word string) string { return noQuotes.Replace(word) }

// withinQuotes is word with the commands its quoted parts and substitutions hold read as commands.
func (r *commandReader) withinQuotes(word string, nested int) string {
	var out strings.Builder
	for word != "" {
		q := r.quoted(word)
		if q.length == 0 {
			out.WriteByte(word[0])
			word = word[1:]
			continue
		}
		inside, open := q.length-q.shut, max(q.open, len(preset.FindString(word))) // of ${KEY:-value} the value
		out.WriteString(word[:open] + r.without(word[open:inside], nested+1) + word[inside:q.length])
		word = word[q.length:]
	}
	return out.String()
}
