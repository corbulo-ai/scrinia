package ctree

import "github.com/corbulo-ai/scrinia/internal/model"

// Param is a parameter, identified in the body by Local.
type Param struct {
	Name  string
	Local LocalID
	Type  *TypeRef
	Site  Site
	// Kind: how a call binds it (zero: positional); Default: the caller may omit it (model.DeclDefault); DefaultValue:
	// its default's ExprLit (nil: none, or no literal)
	Kind         model.ParamKind
	Default      bool
	DefaultValue *Expr
}
