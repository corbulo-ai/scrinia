package derive

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// lengthBounds states row r's least length on each side when it compares a length with an integer constant c (the
// comparison normalised to length op c, model.LengthBounds).
func (p *predBuilder) lengthBounds(r uint32) {
	t := &p.t
	if t.Origin[r] != model.OriginLen {
		return
	}
	c, ok := model.IntLiteral(&p.b.Lits, &p.b.Strings, t.Lit[r])
	if !ok {
		return
	}
	if onTrue, onFalse, known := model.LengthBounds(t.Op[r], c); known {
		t.LenTrue[r], t.LenFalse[r] = onTrue, onFalse
	}
}
