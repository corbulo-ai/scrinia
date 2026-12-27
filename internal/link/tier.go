package link

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// tier is what kind of code an external declaration is: the standard library (a package the catalogue's
// standard-library artifact lists), a known third-party module (a stub serves it, or the catalogue has rules for
// the callee), or unknown.
func (l *linker) tier(t target) uint8 { return tierOf(l.cat, t) }

// tierOf is the tier of external target t under catalogue cat.
func tierOf(cat *catalog.Catalog, t target) uint8 {
	if cat == nil {
		return model.TierUnknown
	}
	switch {
	case cat.Standard(t.ext.path):
		return model.TierStandard
	case t.ext.kind == model.LinkUnitLibrary || len(cat.Lookup(t.callee(t.ext.path))) > 0:
		return model.TierKnown
	}
	return model.TierUnknown
}
