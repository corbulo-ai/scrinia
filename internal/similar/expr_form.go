package similar

import (
	"strconv"
	"strings"
)

// formID is a node of a shaper's table of distinct forms.
type formID int32

// form is one distinct form: text[0], operand kids[0], text[1], ..., text[len(kids)]. A form with no operands is a
// leaf.
type form struct {
	text []string
	kids []formID
}

// formBuilder writes one form: its text, with its operands' forms between.
type formBuilder struct {
	text []string
	kids []formID
	cur  strings.Builder
}

func (f *formBuilder) str(s string) { f.cur.WriteString(s) }

func (f *formBuilder) kid(k formID) {
	f.text = append(f.text, f.cur.String())
	f.cur.Reset()
	f.kids = append(f.kids, k)
}

// node is the form f builds, one node per distinct form.
func (s *shaper) node(f *formBuilder) formID {
	f.text = append(f.text, f.cur.String())
	text := f.text
	var id strings.Builder
	for i, t := range text {
		id.WriteString(strconv.Quote(t))
		if i < len(f.kids) {
			id.WriteByte(' ')
			id.WriteString(strconv.Itoa(int(f.kids[i])))
			id.WriteByte(' ')
		}
	}
	if n, ok := s.formOf[id.String()]; ok {
		return n
	}
	n := formID(len(s.forms))
	s.forms = append(s.forms, form{text: text, kids: f.kids})
	s.formOf[id.String()] = n
	return n
}

// leaf is the node of a form with no operands.
func (s *shaper) leaf(text string) formID {
	var f formBuilder
	f.str(text)
	return s.node(&f)
}

// shape is op i's expression shape key.
func (s *shaper) shape(i uint32) string {
	var b strings.Builder
	s.render(&b, s.form(i), map[formID]int{})
	return b.String()
}

// render writes form n: a leaf as its text; a composite form written before in this key as ^k, k its order among the
// key's composite forms; any other in full.
func (s *shaper) render(b *strings.Builder, n formID, seen map[formID]int) {
	f := &s.forms[n]
	if len(f.kids) == 0 {
		b.WriteString(f.text[0])
		return
	}
	if k, ok := seen[n]; ok {
		b.WriteString("^" + strconv.Itoa(k))
		return
	}
	seen[n] = len(seen)
	for i, k := range f.kids {
		b.WriteString(f.text[i])
		s.render(b, k, seen)
	}
	b.WriteString(f.text[len(f.kids)])
}
