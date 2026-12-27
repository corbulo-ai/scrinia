package shellline

import (
	"cmp"
	"slices"
	"strings"
)

// deepestRead is how many substitutions within each other Commands reads: past it the commands are taken as not known. A word holds
// the text of all within it, so what the commands of a line take would grow with the square of their number.
const deepestRead = 16

// within adds the commands that the substitutions of n's own words run, before n runs.
func (s *view) within(n *Node) {
	ps := slices.Concat(parts(n.Sets), parts(n.Words), parts(n.Test.words()))
	for _, r := range n.Redirects {
		ps = append(ps, r.Target.Parts...)
		if r.Here != nil {
			ps = append(ps, r.Here.Parts...)
		}
	}
	slices.SortStableFunc(ps, func(a, b Part) int { return cmp.Compare(a.I, b.I) })
	s.substituted(ps)
}

// parts are the parts of ws, and of the words of an array one of them sets. An index is not read: a command in it is one not known.
func parts(ws []Word) []Part {
	var out []Part
	for _, w := range ws {
		out = append(out, w.Parts...)
		if w.Set == nil {
			continue
		}
		out = append(out, parts(w.Set.Words)...)
		if substitutes(w.Set.Index) {
			out = append(out, Part{Kind: PartCommand, Unread: true, I: w.I, J: w.J})
		}
	}
	return out
}

// substitutes reports that text, whose parts are not read, may hold a substitution.
func substitutes(text string) bool {
	return strings.Contains(text, "`") || strings.Contains(text, "$(")
}

// substituted adds the commands that parts ps run, each in a shell of its own: what it sets or where it changes to does not reach
// the line.
func (s *view) substituted(ps []Part) {
	for _, p := range ps {
		switch {
		case p.Unread, len(p.Run) > 0 && s.deep == deepestRead, p.Kind == PartExt && substitutes(p.Text):
			s.out = append(s.out, Command{Within: true})
			continue
		}
		for _, r := range p.Run {
			certain, perhaps, _ := (&view{dir: s.dir, set: slices.Clip(s.set), deep: s.deep + 1}).commands(r.List, false)
			for _, c := range append(certain, perhaps...) {
				c.Within, c.Sets = true, slices.Clone(c.Sets)
				if p.Apart {
					r.place(c.Words)
					r.place(c.Into)
					r.place(c.Sets[min(len(s.set), len(c.Sets)):]) // those before are words of the outer line
				}
				s.out = append(s.out, c)
			}
		}
		s.substituted(p.Index)
		s.substituted(p.Arg)
		s.substituted(p.Arg2)
	}
}

// place gives words read from a text the line holds another way their places in it: the first has all of it, the others its end.
func (r *Complete) place(ws []Word) {
	for i := range ws {
		if ws[i].I, ws[i].J = r.J, r.J; i == 0 {
			ws[i].I = r.I
		}
	}
}

// enclosed is the length of text up to where the bracket at its second byte ends, by its brackets alone; -1 where it does not.
func enclosed(text string) int {
	open, end := text[1], byte(')')
	if open == '{' {
		end = '}'
	}
	depth := 0
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case open:
			depth++
		case end:
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}
