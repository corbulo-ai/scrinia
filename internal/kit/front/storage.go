package front

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// storage states what global g's declaration says of its storage on its row gs: read-only, and the literal value it
// is initialised with (model.DeclaredValuesStated); a value that is no literal is the front end's defect.
func (dw *declWriter) storage(g *ctree.Global, gs *model.DeclSpec) error {
	if g.ReadOnly {
		gs.Flags |= model.DeclReadOnly
	}
	v := g.Value
	if v == nil {
		return nil
	}
	if v.Kind != ctree.ExprLit {
		return fmt.Errorf("%s: global %s: value is a %v, not a literal", dw.file.Path, g.Name, v.Kind)
	}
	gs.Value = dw.fb.Lit(v.Lit, v.Bits, v.Text)
	return nil
}
