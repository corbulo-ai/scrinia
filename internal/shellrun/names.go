package shellrun

import (
	"slices"
	"strings"
)

// Names is a pattern a shell looks for files by, taken apart at its slashes.
type Names struct {
	From string // what stands before the first part that is a pattern, as it is written, with its slash
	Dirs bool   // it ends with a slash: directories alone, each with that slash
	Deep bool   // its last part is any number of directories
	Up   bool   // a part of it may be the directory itself, or the one above, which some shells take for names
	Off  Globs  // how it is read
	In   Value  // the directory it is looked for from

	parts []namePart
}

type namePart struct {
	deep    bool
	pattern []Pattern
}

// NamesOf is the pattern v is, of texts and Files; ok is false where v is none, or not read.
func NamesOf(v Value) (n *Names, ok bool) {
	n = &Names{}
	cur, text, plain, some := namePart{}, "", true, false
	next := func(last bool) bool {
		switch {
		case plain && !some:
			n.From += text
			if !last {
				n.From += "/"
			}
		case text == "" && len(cur.pattern) == 0:
			n.Dirs = n.Dirs || last
		case plain && (text == ".." || text == "."):
			return false // it may lead out of the directory, and a name has it as it is written
		default:
			some = true
			n.Up = n.Up || !plain && cur.pattern[0].Text != "" && (match(cur.pattern, ".") || match(cur.pattern, ".."))
			cur.deep = n.Off.Deep && text == "**" && len(cur.pattern) == 2
			n.parts = append(n.parts, cur)
			n.Deep = cur.deep
		}
		cur, text, plain = namePart{}, "", true
		return true
	}
	for _, p := range v {
		files := p.Kind == Unknown && p.Name == Files
		if files {
			n.Off, n.In = p.Globs, p.X
		} else if p.Kind != Text {
			return nil, false
		}
		for i, s := range strings.Split(p.Text, "/") {
			if i > 0 && !next(false) {
				return nil, false
			}
			if text += s; !files {
				if s != "" {
					cur.pattern = append(cur.pattern, Pattern{Text: s})
				}
				continue
			}
			more, read := patternOf(s)
			if !read {
				return nil, false
			}
			plain = plain && !strings.ContainsAny(s, "*?[")
			cur.pattern = append(cur.pattern, more...)
		}
	}
	if !next(true) || !some {
		return nil, false
	}
	return n, true
}

// PatternNames is NamesOf a text that is a pattern as a whole.
func PatternNames(text string, how Globs) (*Names, bool) {
	return NamesOf(Value{{Kind: Unknown, Name: Files, Text: text, Globs: how}})
}

// Fits reports that n names the path rel, from the directory of From. Above says that it may name one below rel, and ok is false where
// the language the shell is run in decides whether it does.
func (n *Names) Fits(rel string) (is, above, ok bool) {
	at := make([]bool, len(n.parts)+1) // the parts that may come next
	at[0] = true
	past := func() {
		for i, p := range n.parts {
			at[i+1] = at[i+1] || at[i] && p.deep
		}
	}
	past()
	for name := range strings.SplitSeq(rel, "/") {
		next := make([]bool, len(at))
		for i, p := range n.parts {
			if !at[i] || name[0] == '.' && !n.Off.Dots && (p.deep || p.pattern[0].Any || p.pattern[0].Many) {
				continue
			}
			if p.deep {
				next[i] = true
				continue
			}
			if !ascii(name) && slices.ContainsFunc(p.pattern, func(c Pattern) bool { return c.Any }) {
				return false, false, false
			}
			next[i+1] = next[i+1] || match(p.pattern, name)
		}
		at = next
		past()
	}
	return at[len(n.parts)], slices.Contains(at[:len(n.parts)], true), true
}

// Fits reports that s as a whole is of the pattern text, where a slash is a character as any other; ok is false where that is not
// read, or the language decides it.
func Fits(text, s string) (is, ok bool) {
	p, ok := patternOf(text)
	if !ok || !ascii(s) && slices.ContainsFunc(p, func(c Pattern) bool { return c.Any }) {
		return false, false
	}
	return match(p, s), true
}
