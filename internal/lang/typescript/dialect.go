package typescript

import (
	"path"
	"strings"

	tsjs "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-javascript/bindings/go"
	tsts "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-typescript/bindings/go"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Dialects of the language (FileHeader.Dialect). The values are stored: never renumber.
const (
	DialectTypeScript  model.DialectID = iota + 1 // .ts .mts .cts: the typescript grammar
	DialectTSX                                    // .tsx: the tsx grammar (TypeScript with JSX)
	DialectJavaScript                             // .js .jsx .mjs .cjs: the javascript grammar (JSX included)
	DialectDeclaration                            // .d.ts .d.mts .d.cts and .d.<ext>.ts: declarations only (typescript grammar)
)

var dialectNames = map[model.DialectID]string{DialectTypeScript: "typescript", DialectTSX: "tsx",
	DialectJavaScript: "javascript", DialectDeclaration: "declaration"}

// languageNames are the languages the dialects are written in, as a failure message names them.
var languageNames = map[model.DialectID]string{DialectTypeScript: "TypeScript", DialectTSX: "TypeScript (TSX)",
	DialectJavaScript: "JavaScript", DialectDeclaration: "TypeScript"}

// grammarID is which vendored grammar parses a dialect.
type grammarID uint8

const (
	grammarTypeScript grammarID = iota + 1 // tree-sitter-typescript, typescript
	grammarTSX                             // tree-sitter-typescript, tsx
	grammarJavaScript                      // tree-sitter-javascript
)

// grammars are the three vendored grammars bound to the runtime.
type grammars struct {
	ts, tsx, js *treesitter.Grammar
}

// grammarSpecs are the bindings and their source fingerprints.
var grammarSpecs = map[grammarID]treesitter.Spec{
	grammarTypeScript: {Name: "typescript", Version: "tree-sitter-typescript v0.23.2-local", Binding: tsts.LanguageTypescript,
		Sources: []string{tsts.TypeScriptParserFingerprint(), tsts.ScannerFingerprint()}},
	grammarTSX: {Name: "tsx", Version: "tree-sitter-typescript v0.23.2-local", Binding: tsts.LanguageTSX,
		Sources: []string{tsts.TSXParserFingerprint(), tsts.ScannerFingerprint()}},
	grammarJavaScript: {Name: "javascript", Version: "tree-sitter-javascript v0.25.0-local", Binding: tsjs.Language,
		Sources: []string{tsjs.ParserFingerprint(), tsjs.ScannerFingerprint()}},
}

func loadGrammars() (*grammars, error) {
	g := &grammars{}
	for id, dst := range map[grammarID]**treesitter.Grammar{grammarTypeScript: &g.ts, grammarTSX: &g.tsx, grammarJavaScript: &g.js} {
		gr, err := treesitter.NewGrammar(grammarSpecs[id])
		if err != nil {
			return nil, err
		}
		*dst = gr
	}
	return g, nil
}

// all returns the grammars in a fixed order.
func (g *grammars) all() []*treesitter.Grammar { return []*treesitter.Grammar{g.ts, g.tsx, g.js} }

// of returns the grammar of a dialect.
func (g *grammars) of(d model.DialectID) *treesitter.Grammar {
	switch d {
	case DialectTSX:
		return g.tsx
	case DialectJavaScript:
		return g.js
	}
	return g.ts
}

// sourceExts are the source extensions, each with its dialect and the module format it forces (formatNone: the
// nearest package.json "type" decides).
var sourceExts = map[string]struct {
	dialect model.DialectID
	format  moduleFormat
}{
	".ts": {DialectTypeScript, formatNone}, ".mts": {DialectTypeScript, formatESM}, ".cts": {DialectTypeScript, formatCJS},
	".tsx": {DialectTSX, formatNone},
	".js":  {DialectJavaScript, formatNone}, ".jsx": {DialectJavaScript, formatNone}, ".mjs": {DialectJavaScript, formatESM},
	".cjs": {DialectJavaScript, formatCJS},
}

// dialectOf returns a source path's dialect and forced format; ok is false for a path that is no source file.
// A declaration file is .d.ts/.d.mts/.d.cts, or .d.<anything>.ts (allowArbitraryExtensions).
func dialectOf(p string) (model.DialectID, moduleFormat, bool) {
	base := path.Base(p)
	ext := path.Ext(base)
	e, ok := sourceExts[ext]
	if !ok {
		return 0, formatNone, false
	}
	if e.dialect == DialectTypeScript && isDeclarationName(base, ext) {
		return DialectDeclaration, e.format, true
	}
	return e.dialect, e.format, true
}

// isDeclarationName reports a declaration file name: "x.d.ts", "x.d.mts", "x.d.cts", or "x.d.css.ts".
func isDeclarationName(base, ext string) bool {
	stem := strings.TrimSuffix(base, ext)
	if strings.HasSuffix(stem, ".d") {
		return len(stem) > len(".d")
	}
	if ext != ".ts" {
		return false
	}
	i := strings.LastIndex(stem, ".d.")
	return i > 0 && i+len(".d.") < len(stem)
}
