package shellline

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// What a here-document holds is a text given to a program, often a file with its passwords: nothing of it is stored but how many lines it
// has. Aside.Without says so of a script's, WithoutHeres of those in a command that another file holds.

// Without is what is stored of a, an aside of text: nothing of a comment, and of a here-document as many empty lines, after mark where they
// hold a command. One of a command `…` with backslashes has no place of its own, and mark stands for that whole command.
func (a Aside) Without(text, mark string) string {
	lines := strings.Repeat("\n", strings.Count(text[a.I:a.J], "\n"))
	switch {
	case a.Apart:
		return "`" + mark + lines + "`"
	case !a.Here:
		return ""
	case a.Runs:
		return mark + lines
	}
	return lines
}

// nestedHeres is how deep here-documents in the commands of others are read; what is deeper is not stored.
const nestedHeres = 8

// expression is one a workflow puts the result of in the text before a shell reads it, also in a here-document.
var expression = regexp.MustCompile(`\$\{\{.*?\}\}`)

// WithoutHeres is text, the lines of a command as a file of data holds them, with mark for what each line of a here-document holds itself. The
// commands and a workflow's expressions in those lines run whoever is given them: of each, left says what is stored. The lines stay as
// many. ended says to leave a here-document alone that text does not end: its lines may be commands of their own (a makefile's recipe).
func WithoutHeres(text, mark string, ended bool, left func(command string) string) string {
	return withoutHeres(text, mark, ended, left, 0)
}

func withoutHeres(text, mark string, ended bool, left func(string) string, nested int) string {
	if !strings.Contains(text, "<<") || !strings.Contains(text, "\n") {
		return text
	}
	if nested > nestedHeres {
		return mark + strings.Repeat("\n", strings.Count(text, "\n"))
	}
	var out strings.Builder
	at := 0
	for _, a := range heres(strings.ReplaceAll(text, "$$", "_$"), ended) { // a makefile's dollar for the shell is two
		if a.I < at {
			continue
		}
		out.WriteString(text[at:a.I])
		at = a.J
		if a.Apart {
			out.WriteString(a.Without(text, mark))
			continue
		}
		a.lines(&out, text, mark, func(command string) string {
			stored := left(withoutHeres(command, mark, false, left, nested+1))
			return stored + strings.Repeat("\n", max(0, strings.Count(command, "\n")-strings.Count(stored, "\n")))
		})
	}
	out.WriteString(text[at:])
	return out.String()
}

// lines writes the lines of here-document a of text: mark for each part of one that is a text, and what left says of the others.
func (a Aside) lines(out *strings.Builder, text, mark string, left func(string) string) {
	kept := slices.Clone(a.Commands)
	for _, m := range expression.FindAllStringIndex(text[a.I:a.J], -1) {
		kept = append(kept, [2]int{a.I + m[0], a.I + m[1]})
	}
	slices.SortFunc(kept, func(x, y [2]int) int { return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(y[1], x[1])) })
	at := a.I
	hide := func(to int) {
		for i, part := range strings.Split(text[at:to], "\n") {
			if i > 0 {
				out.WriteByte('\n')
			}
			if strings.TrimSpace(part) != "" {
				part = mark
			}
			out.WriteString(part)
		}
	}
	for _, k := range kept {
		if k[0] < at {
			continue
		}
		if k[0] > at && text[k[0]-1] == '$' { // a makefile's $$(…)
			k[0]--
		}
		hide(k[0])
		out.WriteString(left(text[k[0]:k[1]]))
		at = k[1]
	}
	hide(a.J)
}

// heres are the here-documents of text in their order, of two one of which holds the other the outer first; with ended those alone whose end
// it holds.
func heres(text string, ended bool) []Aside {
	whole, _, unread := (&parser{text: text, bad: -1, aside: new([]Aside), passes: true}).parsed()
	var out []Aside
	for _, c := range whole {
		for _, a := range c.Asides {
			switch {
			case !a.Here:
			case a.Open && ended && !a.Apart: // it took the lines of those after it for its own
				for _, b := range heres(text[a.I:], ended) {
					out = append(out, b.moved(a.I))
				}
			default:
				out = append(out, a)
			}
		}
	}
	if unread >= 0 {
		out = append(out, sought(text, unread, ended)...)
	}
	slices.SortStableFunc(out, func(a, b Aside) int { return cmp.Or(cmp.Compare(a.I, b.I), cmp.Compare(b.J, a.J)) })
	return out
}

// moved is a as it stands n bytes further on.
func (a Aside) moved(n int) Aside {
	a.I, a.J, a.Commands = a.I+n, a.J+n, slices.Clone(a.Commands)
	for i := range a.Commands {
		a.Commands[i][0] += n
		a.Commands[i][1] += n
	}
	return a
}

// opens is what starts a here-document, with the word that ends it. A shift has a number before it.
var opens = regexp.MustCompile(`(?:^|[^<0-9])<<(-?)[ \t]*(\\?[\w.-]+|'[^'\n]*'|"[^"\n]*")`)

// sought are the here-documents from byte at of text on, which cannot be read as commands, by their first and last lines.
func sought(text string, at int, ended bool) []Aside {
	var out []Aside
	for at < len(text) {
		line, _, more := strings.Cut(text[at:], "\n")
		if !more {
			break
		}
		at += len(line) + 1
		for _, m := range opens.FindAllStringSubmatch(line, -1) {
			a := Aside{I: at, J: len(text), Here: true, Runs: true, Open: true}
			for i := at; i < len(text) && a.Open; {
				line, _, _ := strings.Cut(text[i:], "\n")
				if m[1] != "" {
					line = strings.TrimLeft(line, "\t")
				}
				if line == strings.Trim(m[2], `\'"`) {
					a.J, a.Open = i, false
				}
				i += strings.IndexByte(text[i:]+"\n", '\n') + 1
			}
			if a.Open && ended {
				continue
			}
			out = append(out, a)
			at = a.J
		}
	}
	return out
}
