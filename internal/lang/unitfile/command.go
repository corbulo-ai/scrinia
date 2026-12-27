package unitfile

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// commands adds the commands value states to list, the commands of the service in the order it runs them: the words of the
// only one, or, of several, a list of each one's. whole is false when the service manager skips the value from a command on,
// which it does at a quote of the path that does not end, and at anything it cannot take of a command marked with a minus; for
// any other command it does not load the service.
func commands(list *lang.DataNode, value string, site model.Site) (whole bool, _ error) {
	ws, whole := split(value, command)
	for from := 0; from < len(ws); {
		to := from
		for to < len(ws) && ws[to].raw != ";" {
			to++
		}
		one, last := ws[from:to], to == len(ws)
		from = to + 1
		if len(one) == 0 {
			continue
		}
		c, taken, err := commandOf(one, !last || whole, site)
		if err != nil || !taken {
			return false, err
		}
		switch {
		case len(list.Members) == 0:
			list.Members = c.Members
			continue
		case list.Members[0].Kind == lang.DataScalar: // the first of several
			list.Members = []*lang.DataNode{{Kind: lang.DataList, Site: list.Members[0].Site, Members: list.Members}}
		}
		list.Members = append(list.Members, c)
	}
	return whole, nil
}

// commandOf is the command of words ws, its path first; ends is false where a quote of it does not. Before the path stand how
// it is run and, a minus, that its failure is none: one the service manager cannot take is then skipped, not taken. After an @
// the second word is the name the program is given, none of its arguments; after a colon a dollar is a dollar
// (systemd.service(5), command lines).
func commandOf(ws []word, ends bool, site model.Site) (_ *lang.DataNode, taken bool, _ error) {
	program, forgiven, named, variables, rights := ws[0].text, false, false, true, false
	not := func(why string) (*lang.DataNode, bool, error) {
		if forgiven {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("%s: %w", why, errNotLoaded)
	}
marks:
	for ; program != ""; program = program[1:] {
		switch c := program[0]; {
		case c == '-' && !forgiven:
			forgiven = true
		case c == '@' && !named:
			named = true
		case c == ':' && variables:
			variables = false
		case c == '+' && !rights:
			rights = true
		case c == '!' && !rights:
			rights = true
			if strings.HasPrefix(program, "!!") {
				program = program[1:]
			}
		default:
			break marks
		}
	}
	args := ws[1:]
	_, _, known := expanded(program, false)
	switch {
	case !ends:
		return not("a quote of a command does not end")
	case program == "", strings.HasSuffix(program, "/"), !strings.HasPrefix(program, "/") && strings.Contains(program, "/"), program == ".", program == "..",
		!known, named && len(args) == 0, special.MatchString(program):
		return not(fmt.Sprintf("a command of %q", ws[0].text))
	}
	if named {
		args = args[1:]
	}
	if strings.HasPrefix(program, "/") {
		program = path.Clean(program)
	}
	c := &lang.DataNode{Kind: lang.DataList, Site: site, Members: make([]*lang.DataNode, 0, 1+len(args))}
	for i, written := 0, program; ; i++ {
		text, exact, known := expanded(written, variables)
		if !known {
			return not(fmt.Sprintf("a specifier of %q", written))
		}
		c.Members = append(c.Members, scalar("", text, exact, site))
		if i == len(args) {
			return c, true, nil
		}
		w := args[i]
		if written = w.text; w.raw == `\;` {
			written = ";" // a word that ends no command
		}
	}
}

// word is a word of a value: its text, and as written.
type word struct{ text, raw string }

// split are the words of text: quotes, single or double, hold spaces, and a backslash the character after it. The service
// manager takes quotes inside a word too (Environment=A="b c" sets A to b c), which its manual does not promise. whole is
// false where a quote does not end, or, but for a command, a backslash stands for nothing: the words before are given.
func split(text string, of kind) (out []word, whole bool) {
	var w strings.Builder
	from, open := -1, byte(0) // where the word starts, -1 between words; the quote it is in
	end := func(at int) {
		if from >= 0 {
			out = append(out, word{w.String(), text[from:at]})
		}
		w.Reset()
		from = -1
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if from < 0 && c != ' ' && c != '\t' {
			from = i
		}
		switch {
		case c == '\\' && i+1 < len(text):
			if of == names { // the character itself, whatever it is
				i++
				w.WriteByte(text[i])
				continue
			}
			n, known := escaped(&w, text[i:])
			if !known && of != command {
				return out, false
			}
			i += n - 1
		case open != 0 && c == open:
			open = 0
		case open == 0 && (c == '"' || c == '\''):
			open = c
		case open == 0 && (c == ' ' || c == '\t'):
			end(i)
		default:
			w.WriteByte(c)
		}
	}
	if open != 0 {
		return out, false
	}
	end(len(text))
	return out, true
}

// escaped writes to w what the backslash that text starts with and the characters after it stand for, and gives the length of
// them: those of C (systemd.syntax(7), quoting) and \s for a space. One that stands for nothing (known: false) is written as it is.
func escaped(w *strings.Builder, text string) (n int, known bool) {
	switch c := text[1]; c {
	case 's':
		w.WriteByte(' ')
		return 2, true
	case '"', '\'':
		w.WriteByte(c)
		return 2, true
	}
	r, multi, rest, err := strconv.UnquoteChar(text, 0) // C's, as Go has them
	switch {
	case err != nil:
		w.WriteString(text[:2])
		return 2, false
	case multi:
		w.WriteRune(r)
	default:
		w.WriteByte(byte(r))
	}
	return len(text) - len(rest), true
}
