package across

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// pathPieces is the most pieces of one path pathParts tells apart: what is put together of more (a text built by doubling
// itself) is told from there on as one part that is no constant.
const pathPieces = 64

// recordPathParts writes AcrossWiring.PathParts, after the effect rows (which operand of a call is a format) and the places of
// the arguments of the calls that compose a text (recordParts): for each item whose path argument is no constant, the text the
// function puts together for it: DynamicPart alone where no part of it is constant.
func (a *fn) recordPathParts(x *model.AcrossFacts, items []wiringItem) {
	t := &x.Wiring
	var places map[model.OpIx]map[uint32]uint32
	for n, it := range items {
		a.w.Add(1)
		t.PathParts = append(t.PathParts, model.NoStr)
		if !it.pathDynamic || t.Path[n] != model.NoStr {
			continue
		}
		if places == nil {
			places = map[model.OpIx]map[uint32]uint32{}
			l := &x.Library
			for r, p := range l.Part {
				a.w.Add(1)
				if p == model.NoPart {
					continue
				}
				if places[l.Call[r]] == nil {
					places[l.Call[r]] = map[uint32]uint32{}
				}
				places[l.Call[r]][l.From[r]] = p
			}
		}
		r := partReader{a: a, x: x, places: places, on: map[model.Operand]bool{}}
		r.read(it.pathOperand)
		text := r.text.String()
		if it.prefixed {
			if token, rest, cut := strings.Cut(text, " "); cut {
				if m, known := a.requestMethod(token); known {
					t.Method[n], text = m, strings.TrimSpace(rest)
				}
			}
		}
		t.PathParts[n] = a.strs.Intern(text)
	}
}

// partReader reads the parts of one text.
type partReader struct {
	a      *fn
	x      *model.AcrossFacts
	places map[model.OpIx]map[uint32]uint32 // AcrossLibrary.Part by call and operand slot
	on     map[model.Operand]bool           // the operands being read: a text made of itself ends there
	text   strings.Builder
	pieces int
	open   bool // the last piece written was no constant: the next such adds nothing
}

func (r *partReader) constant(s string) {
	if s != "" {
		r.text.WriteString(s)
		r.open = false
	}
}

// variable writes that the part is variable ix of kind (model.DynamicRef).
func (r *partReader) variable(kind byte, ix uint32) {
	r.text.WriteString(model.DynamicRef(kind, ix))
	r.open = false
}

func (r *partReader) dynamic() {
	if !r.open {
		r.text.WriteString(model.DynamicPart)
	}
	r.open = true
}

// read writes the text of operand v: a string literal; what a local's one definition gives it; the two sides of a
// concatenation; the pieces of a constant format and its arguments; and for anything else that its text is not known here.
func (r *partReader) read(v model.Operand) {
	a := r.a
	a.w.Add(1)
	r.pieces++
	if !a.valid(v) || r.on[v] || r.pieces > pathPieces {
		r.dynamic()
		return
	}
	if s, ok := a.constString(v); ok {
		r.constant(s)
		return
	}
	r.on[v] = true
	defer delete(r.on, v)
	o := &a.b.Ops
	k := o.Kind[v]
	if k == model.OpUse {
		if d, ok := a.exactDefs()[uint32(v)]; ok && int(d) < len(o.Kind) && o.Kind[d] != model.OpMerge {
			r.read(model.Operand(d))
			return
		}
		r.variable(model.DynamicLocal, uint32(o.A[v]))
		return
	}
	if k == model.OpGlobalRead {
		r.variable(model.DynamicGlobal, uint32(o.A[v]))
		return
	}
	if k == model.OpConvert && a.isString(o.A[v]) {
		r.read(o.A[v])
		return
	}
	if k == model.OpOperator && model.OperatorKind(o.Sub[v]) == model.OperatorAdd && (a.isString(v) || a.isString(o.A[v]) || a.isString(o.B[v])) {
		r.read(o.A[v])
		r.read(o.B[v])
		return
	}
	if k == model.OpCall && r.format(model.OpIx(v)) {
		return
	}
	r.dynamic()
}

// format writes the text of call c when it fills a constant format whose every argument's place is stated; false: it is none.
func (r *partReader) format(c model.OpIx) bool {
	places := r.places[c]
	if len(places) == 0 {
		return false
	}
	var pieces []string
	byPart := map[uint32]uint32{}
	for slot, p := range places {
		r.a.w.Add(1)
		if p != model.PartTemplate {
			byPart[p] = slot
			continue
		}
		role, ok := r.formatRole(c, slot)
		if !ok {
			return false
		}
		format, ok := r.a.constString(r.a.operand(int(c), slot))
		if !ok {
			return false
		}
		if pieces, ok = model.FormatPieces(role, format); !ok {
			return false
		}
	}
	if len(pieces) == 0 {
		return false
	}
	for i, s := range pieces {
		r.a.w.Add(1)
		if i > 0 {
			if slot, ok := byPart[uint32(i-1)]; ok {
				r.read(r.a.operand(int(c), slot))
			} else {
				r.dynamic()
			}
		}
		r.constant(s)
	}
	return true
}

// formatRole is the format role the effect rows give operand slot of call c.
func (r *partReader) formatRole(c model.OpIx, slot uint32) (model.EffectRole, bool) {
	e := &r.x.Effects
	for i, at := range e.Call {
		r.a.w.Add(1)
		if at == c && e.Operand[i] == slot && model.FormatRole(e.Role[i]) {
			return e.Role[i], true
		}
	}
	return model.EffectRoleInvalid, false
}
