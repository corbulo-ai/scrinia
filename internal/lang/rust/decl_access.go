package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// access is an item's declared visibility (model.Visibilities): its visibility and, for a module visibility, the
// module (a path in the crate, "a::b", as the fragment's module paths are written).
type access struct {
	vis   model.Visibility
	scope string
}

// accessOf is the visibility modifier text (as written; "" for none) of an item declared in module mod (Reference
// "Visibility and privacy"): pub is Public; none, pub(self) and pub(in self) Private (the module and the modules
// inside it); pub(crate), and a pub(super) or pub(in path) naming the crate root, Package; pub(super) and
// pub(in path) a Module visibility of the module they name (a path of the 2015 edition starting with no crate,
// self or super is the crate's). A path that leaves the crate root, or a modifier the grammar does not write, is a
// written error: Private, the narrowest, which rustc would refuse.
func accessOf(text, mod string) access {
	t := strings.Join(strings.Fields(text), "")
	switch t {
	case "pub":
		return access{vis: model.VisibilityPublic}
	case "", "pub(self)", "pub(inself)":
		return access{vis: model.VisibilityPrivate}
	case "pub(crate)", "crate":
		return access{vis: model.VisibilityPackage}
	}
	var path []string
	switch {
	case t == "pub(super)":
		path = []string{"super"}
	case strings.HasPrefix(t, "pub(in") && strings.HasSuffix(t, ")"):
		path = strings.Split(strings.TrimSuffix(strings.TrimPrefix(t, "pub(in"), ")"), "::")
	default:
		return access{vis: model.VisibilityPrivate}
	}
	var at []string // the module the path names, from the crate root
	if mod != "" {
		at = strings.Split(mod, "::")
	}
	for i, seg := range path {
		switch {
		case seg == "crate" && i == 0:
			at = nil
		case seg == "self" && i == 0:
		case seg == "super" && (i == 0 || path[i-1] == "super"):
			if len(at) == 0 {
				return access{vis: model.VisibilityPrivate}
			}
			at = at[:len(at)-1]
		case i == 0: // the 2015 edition: a path from the crate root
			at = []string{seg}
		default:
			at = append(at, seg)
		}
	}
	switch scope := strings.Join(at, "::"); scope {
	case "":
		return access{vis: model.VisibilityPackage}
	case mod:
		return access{vis: model.VisibilityPrivate}
	default:
		return access{vis: model.VisibilityModule, scope: scope}
	}
}

// itemAccess is the declared visibility of item n of module mod.
func (fw *fragWriter) itemAccess(n treesitter.Node, mod string) *access {
	a := accessOf(fw.w.visText(n), mod)
	return &a
}

// stateAccess states declaration d's visibility (nil: the item has none of its own: a trait implementation's
// member, whose visibility is its trait's).
func (fw *fragWriter) stateAccess(d model.DeclIx, a *access) {
	switch {
	case a == nil:
	case a.vis == model.VisibilityModule:
		fw.fb.AddModuleVisibility(d, a.scope)
	default:
		fw.fb.AddVisibility(d, a.vis)
	}
}
