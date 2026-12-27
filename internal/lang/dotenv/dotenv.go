// Package dotenv is the format of environment files (.env, .env.*, *.env): one KEY=VALUE assignment per line, as
// the dotenv loaders read them. It reads the syntax into a key tree of one document; what a file of
// the family is to a tool (set, documented) is the catalogue's document-kind rules (catalog/envfile).
package dotenv

import (
	"errors"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// byteOrderMark is the UTF-8 encoding of U+FEFF, which editors on Windows write before a file's first character.
const byteOrderMark = "\ufeff"

// ID is the format's identity.
const ID model.LanguageID = 64

// Format is the dotenv format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "dotenv", code)}, nil
}

// Claims reports an environment file: .env, .env.<name>, <name>.env.
func (*Format) Claims(p string) bool { return withheld.EnvironmentFile(p) }

// Classify classifies a claimed file by its content as well as its name: a file named like an environment file
// whose lines hold an INI section header ("[exabgp.api]": FRRouting's tests/topotests/*/exabgp.env are INI files
// for ExaBGP) is no environment file — no dotenv loader reads a section — so it is none of the format's
// (IgnoredNotLanguage). Any other content is read by Read, whose errors fail the file.
func (f *Format) Classify(p string, content []byte, t lang.Tree) (lang.Classification, error) {
	c, err := f.FormatBase.Classify(p, content, t)
	if err != nil {
		return c, err
	}
	if iniSections(content) {
		c.Ignored, c.KnownForm = lang.IgnoredNotLanguage, true
	}
	return c, nil
}

// iniSections reports a line, outside a quoted value's continuation, that is an INI section header: [name].
// Every line before the first one parses as the format's (a comment, an assignment or a bare name): a file whose
// first lines already fail is the format's file with an error, which Read reports.
func iniSections(content []byte) bool {
	s := strings.TrimPrefix(string(content), byteOrderMark)
	for _, l := range strings.Split(s, "\n") {
		t := strings.TrimSpace(l)
		if len(t) > 2 && t[0] == '[' && t[len(t)-1] == ']' && !strings.ContainsAny(t[1:len(t)-1], "[]=") {
			return true
		}
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if _, _, err := Parse([]byte(l)); err != nil {
			return false
		}
	}
	return false
}

// Read reads the file's assignments: one document.
func (f *Format) Read(file lang.File, content []byte) (*lang.DataFile, error) {
	root, unread, err := Parse(content)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	return &lang.DataFile{Docs: []lang.DataDoc{{Root: root, Site: model.Site{End: uint32(len(content))}}}, Skipped: unread}, nil
}

// Parse reads an environment file into a map of its assignments, in file order: KEY=VALUE or KEY: VALUE, an
// optional "export " before the key; a value unquoted (to the end of the line or a " #" comment, trimmed),
// single-quoted (literal) or double-quoted (with \n, \t, \r, \", \\ escapes, across lines). A comment line holding
// an assignment ("# KEY=value") is a commented member. A line holding a name alone ("KEY", "export KEY") is a member
// with no value (DataBare): the file names the variable and states nothing of its value (Docker's --env-file takes
// it from the caller's environment, as compose-go's dotenv package does; motdotla/dotenv reads no assignment). Below an assignment
// whose unquoted value may run on, such a line may be the rest of the value, which may be a password: it is unread, as the lines below it
// that have that form are, and a name with nothing but a = behind it that ends them. "export KEY" is no such rest. A UTF-8 byte-order mark before the first
// line is no part of it. A line that is neither, a key that is no name and an unterminated quote are errors, with
// the line and never its text, which may be a password. An unquoted value that begins a key in PEM form runs to the line
// that ends it: its lines are no names. The site of an assignment is that of its key: it does not tell how long the value is.
func Parse(content []byte) (root *lang.DataNode, unread []model.Site, _ error) {
	root = &lang.DataNode{Kind: lang.DataMap}
	runsOn, within := false, false // the value above may run on; the line above is unread for that
	s := string(content)
	line := 1
	for i := len(s) - len(strings.TrimPrefix(s, byteOrderMark)); i < len(s); {
		end := strings.IndexByte(s[i:], '\n')
		if end < 0 {
			end = len(s)
		} else {
			end += i
		}
		text := s[i:end]
		trimmed := strings.TrimSpace(text)
		lead := i + strings.Index(text, trimmed)
		skip := func() { unread = append(unread, model.Site{Start: uint32(lead), End: uint32(lead + 1)}) }
		switch {
		case trimmed == "":
			runsOn, within = false, false
		case strings.HasPrefix(trimmed, "#"):
			runsOn, within = false, false
			body := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
			if n, next, err := assignment(s, lead+strings.Index(trimmed, body), body, true); err == nil {
				n.Commented = true
				root.Members = append(root.Members, n)
				if next > end {
					line += strings.Count(s[end:next], "\n")
					end = next
				}
			}
		case runsOn && validKey(trimmed):
			skip()
			within = true
		case validKey(strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))):
			runsOn, within = false, false
			key := strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
			at := lead + strings.LastIndex(trimmed, key)
			root.Members = append(root.Members, &lang.DataNode{Kind: lang.DataBare, Key: key,
				Site: model.Site{Start: uint32(at), End: uint32(at + len(key))}})
		default:
			n, next, err := assignment(s, lead, trimmed, false)
			if err != nil {
				return nil, nil, fmt.Errorf("line %d: %w", line, err)
			}
			if within && next == 0 && (n.Text == "" || n.Text == "=") {
				skip()
				runsOn, within = false, false
				break
			}
			runsOn, within = next == 0 && n.Text != "", false
			root.Members = append(root.Members, n)
			if next > end {
				newEnd := len(s)
				if k := strings.IndexByte(s[next:], '\n'); k >= 0 {
					newEnd = next + k
				}
				line += strings.Count(s[end:newEnd], "\n")
				end = newEnd
			}
		}
		line++
		i = end + 1
	}
	return root, unread, nil
}

// assignment reads the assignment starting at byte start of s (its line's text is text); in a comment (commented)
// only a whole single-line assignment counts, and a key in PEM form. next is the byte where the assignment ends (past a
// multi-line value).
func assignment(s string, start int, text string, commented bool) (*lang.DataNode, int, error) {
	rest := strings.TrimPrefix(text, "export ")
	seps := "=:"
	if commented {
		seps = "="
	}
	sep := strings.IndexAny(rest, seps)
	if sep <= 0 {
		return nil, 0, errors.New("its text, withheld, is no KEY=VALUE assignment")
	}
	key := strings.TrimSpace(rest[:sep])
	if !validKey(key) {
		return nil, 0, errors.New("what it assigns to, withheld, is no variable name")
	}
	vstart := start + (len(text) - len(rest)) + sep + 1
	raw := strings.TrimLeft(rest[sep+1:], " \t")
	vstart += len(rest[sep+1:]) - len(raw)
	n := &lang.DataNode{Kind: lang.DataScalar, Key: key}
	n.Site = model.Site{Start: uint32(start), End: uint32(start + len(text) - len(rest) + len(strings.TrimRight(rest[:sep], " \t")))}
	switch {
	case strings.HasPrefix(raw, "'"), strings.HasPrefix(raw, `"`):
		q := raw[0]
		val, end, ok := quoted(s, vstart, q)
		if !ok || commented && strings.Contains(s[vstart:end], "\n") {
			return nil, 0, fmt.Errorf("an unterminated %c quote in the value of %s", q, key)
		}
		n.Text, n.Quote = val, lang.QuoteDouble
		if q == '\'' {
			n.Quote = lang.QuoteSingle
		}
		if tail := strings.TrimSpace(lineRest(s, end)); tail != "" && !strings.HasPrefix(tail, "#") {
			return nil, 0, fmt.Errorf("text after the quoted value of %s", key)
		}
		return n, end, nil
	}
	if strings.HasPrefix(raw, pemBegin) {
		if i := strings.Index(s[vstart:], pemEnd); i >= 0 {
			end := vstart + i + len(lineRest(s, vstart+i))
			n.Text = strings.TrimSpace(s[vstart:end])
			return n, end, nil
		}
	}
	if i := strings.Index(raw, " #"); i >= 0 {
		raw = raw[:i]
	}
	n.Text = strings.TrimSpace(raw)
	return n, 0, nil
}

// pemBegin and pemEnd begin the first and the last line of a key in PEM form (RFC 7468).
const pemBegin, pemEnd = "-----BEGIN ", "-----END "

// quoted reads a value quoted by q from byte at (the opening quote); end is past the closing quote.
func quoted(s string, at int, q byte) (val string, end int, ok bool) {
	var b strings.Builder
	for i := at + 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == q:
			return b.String(), i + 1, true
		case c == '\\' && q == '"' && i+1 < len(s):
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			default:
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, false
}

// lineRest is the rest of the line from byte at.
func lineRest(s string, at int) string {
	if i := strings.IndexByte(s[at:], '\n'); i >= 0 {
		return s[at : at+i]
	}
	return s[at:]
}

// keyStart and keyRest are the bytes a variable name starts with and continues with (the loaders accept dots and
// dashes after the first byte).
const (
	keyStart = "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	keyRest  = keyStart + "0123456789.-"
)

// validKey reports a variable name: a letter or underscore, then letters, digits, underscores, dots or dashes.
func validKey(k string) bool {
	if k == "" || strings.IndexByte(keyStart, k[0]) < 0 {
		return false
	}
	for i := 1; i < len(k); i++ {
		if strings.IndexByte(keyRest, k[i]) < 0 {
			return false
		}
	}
	return true
}
