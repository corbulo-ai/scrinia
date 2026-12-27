package withheld

import (
	"regexp"
	"strings"
)

var (
	// says is a command, or a function of make, that puts out what is written in it.
	says = regexp.MustCompile(`(^|[\s|;&(])(echo|printf)\s|^(or|and|if|strip|subst|patsubst|filter|filter-out|sort|word|wordlist|firstword|lastword|join|addprefix|addsuffix|foreach|call|value)\s`)
	// expression is one a workflow puts the result of in the text, and written a text it holds.
	expression = regexp.MustCompile(`^\$\{\{.*?\}\}`)
	written    = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	// index and indexed are what stands before and after a text of an expression that is an index of a context, or of a member of one.
	index   = regexp.MustCompile(`[\w*\]-]\s*\[\s*$`)
	indexed = regexp.MustCompile(`^\s*\]`)
	// preset is the start of a shell's variable with the text that stands in its place, or in the place of its value
	preset = regexp.MustCompile(`^\$\{\w+:?[-=+]`)
)

// cut is text, a secret, with Mark for what the text itself holds of it. A command whose result is a part of it (KEY=$(vault read k)) stays: it
// says where the secret is, and it runs. Its own secrets are gone already. So does a workflow's expression, which may put anything there, but
// for the texts written in it that are values (valuesCut), and a variable with what stands in its place (${KEY:-value}), but for that text.
// Quotes stay where any of that is between them.
func cut(text string) string {
	left, _ := cutIn(text, 0)
	return left
}

// Left is what is stored of a text that is withheld whole, but for the commands and expressions in it (cut).
func Left(text string) string { return cut(text) }

// cutAfter is word as cut has it, but for what gives its first at characters, as a shell gives them to the program (plain is the
// whole of it so): those stay. A word that names a variable there stays whole, and so does one with nothing there. Where all that
// follows them is hidden, the word's quotes go with it.
func cutAfter(word, plain string, at int) string {
	if plain[at:] == "" || variableForm.MatchString(plain[at:]) {
		return word
	}
	quote, i := "", 0 // the quotes that are open at i
	for given := 0; given < at && i < len(word); {
		switch q := quoteAt(word[i:]); {
		case q == "":
			given++
			i++
			continue
		case quote == "":
			quote = q
		case quote == q:
			quote = ""
		}
		i += len(quoteAt(word[i:]))
	}
	if unquoted(word[:i]) != plain[:at] { // a secret of a command in it is gone from there
		return plain[:at] + Mark
	}
	head, rest, after := word[:i], word[i:], ""
	if quote != "" {
		if end := closing(rest, quote); end >= 0 {
			rest, after = rest[:end], rest[end+len(quote):]
		} else {
			head, quote = plain[:at], ""
		}
	}
	left, stays := cutIn(rest, 0)
	more, some := cutIn(after, 0)
	if !stays && !some {
		return plain[:at] + cut(plain[at:])
	}
	return head + left + quote + more
}

// quoteAt is the quote text starts with, "" for none.
func quoteAt(text string) string {
	for _, q := range []string{`\"`, `"`, `'`} {
		if strings.HasPrefix(text, q) {
			return q
		}
	}
	return ""
}

// closing is where quote ends the quoted text that text starts in, outside the commands and expressions there; -1: nowhere.
func closing(text, quote string) int {
	for i := 0; i < len(text); {
		if strings.HasPrefix(text[i:], quote) {
			return i
		}
		part, _ := substitution(text[i:])
		i += len(part)
	}
	return -1
}

var noMarks = strings.NewReplacer(Published, "", Unpublished, "", Mark, "")

// hidden reports that nothing of a text is left but Mark.
func hidden(left string) bool {
	return noMarks.Replace(left) == ""
}

// cutIn is cut of a text within nested others; stays: a command, an expression or a variable is left of it.
func cutIn(text string, nested int) (left string, stays bool) {
	if nested > maxNested {
		return Mark, false
	}
	var out, held strings.Builder // held: the text since the last command
	for text != "" {
		if q := quoteAt(text); q != "" {
			if end := closing(text[len(q):], q); end >= 0 {
				inside := text[len(q) : len(q)+end]
				if part, some := cutIn(inside, nested+1); some {
					if held.Len() > 0 {
						out.WriteString(MarkOf(held.String()))
						held.Reset()
					}
					out.WriteString(q + part + q)
					stays = true
				} else {
					held.WriteString(strings.ReplaceAll(unquoted(inside), `\`, ""))
				}
				text = text[len(q)+end+len(q):]
				continue
			}
		}
		if m := preset.FindString(text); m != "" {
			if q := new(commandReader).quoted(text); q.shut > 0 {
				if held.Len() > 0 {
					out.WriteString(MarkOf(held.String()))
					held.Reset()
				}
				value := text[len(m) : q.length-q.shut]
				if !variableForm.MatchString(value) {
					value, _ = cutIn(value, nested+1)
				}
				out.WriteString(m + value + "}")
				stays = true
				text = text[q.length:]
				continue
			}
		}
		part, runs := substitution(text)
		switch {
		case runs:
			if held.Len() > 0 {
				out.WriteString(MarkOf(held.String()))
			}
			if strings.HasPrefix(part, "${{") {
				part = valuesCut(part)
				text = text[len(expression.FindString(text)):]
			} else {
				text = text[len(part):]
			}
			out.WriteString(part)
			held.Reset()
			stays = true
			continue
		case part != `"` && part != `'` && part != `\`:
			held.WriteString(part)
		}
		text = text[len(part):]
	}
	if held.Len() > 0 {
		out.WriteString(MarkOf(held.String()))
	}
	return out.String(), stays
}

// valuesCut is a workflow's expression with Mark for each text written in it. A text that is an index (secrets['OLD'], steps.a.outputs['b']) says
// which secret or value is meant, as a name after a dot does, and stays; not one that is written as a secret is.
func valuesCut(expr string) string {
	var out strings.Builder
	from := 0
	for _, at := range written.FindAllStringIndex(expr, -1) {
		before, text := expr[from:at[0]], expr[at[0]:at[1]]
		if !index.MatchString(before) || !indexed.MatchString(expr[at[1]:]) || Value("", text[1:len(text)-1]) != No {
			text = text[:1] + Mark + text[len(text)-1:]
		}
		out.WriteString(before + text)
		from = at[1]
	}
	return out.String() + expr[from:]
}

// substitution is the first part of a text that is not empty: a command run for its result (runs), with a makefile's second dollar, a workflow's
// expression, or what is neither, one character at the least.
func substitution(text string) (part string, runs bool) {
	if e := expression.FindString(text); e != "" {
		return e, true
	}
	dollar := 0
	if strings.HasPrefix(text, "$$(") {
		dollar = 1
	}
	rest := text[dollar:]
	if !strings.HasPrefix(rest, "$(") && rest[0] != '`' {
		return text[:1], false
	}
	q := new(commandReader).quoted(rest)
	part = text[:dollar+q.length]
	return part, !variableForm.MatchString(part) && !says.MatchString(rest[q.open:q.length])
}

// bare is word without its quotes; a command run for its result and an expression keep those in them.
func bare(word string) string {
	var out strings.Builder
	from := 0
	for at := 0; at < len(word); {
		part, runs := substitution(word[at:])
		if runs {
			out.WriteString(unquoted(word[from:at]) + part)
			from = at + len(part)
		}
		at += len(part)
	}
	return out.String() + unquoted(word[from:])
}
