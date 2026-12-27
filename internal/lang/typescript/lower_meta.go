package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// importMetaSym is the global ImportMeta interface: the type of import.meta (lib.es5.d.ts declares it empty; a
// bundler's or runtime's declarations add members, vite/client's env of type ImportMetaEnv, whose reads are the
// catalogue's EnvRead member rule).
var importMetaSym = translate.SymSpec{Kind: model.SymType, Pkg: "globalThis", Name: "ImportMeta"}

// importMeta is the module's import.meta object (ECMA-262 GetImportMeta): a global of the module, an object (never
// null or undefined) of the type ImportMeta, so its members are named on ImportMeta, resting on that declared
// type (Typed, Open, UncheckedType).
func (f *fn) importMeta(n nid) model.ValIx {
	t := f.named(importMetaSym)
	v := f.typed(f.b.Ops().GlobalRead(f.head(n, t, syntaxExact), f.tb.Sym(importMeta(f.m.path))), t)
	f.proveNotNil(v)
	return v
}
