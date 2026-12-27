package rust

import (
	"bytes"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// syntaxGaps states the text the parser skipped within statement n of the body, before the statement's own ops: what
// it reads, writes and calls is not known. A statement of a block inside n states nothing twice.
func (x *bx) syntaxGaps(n treesitter.Node) {
	if !n.HasError() && !n.IsMissing() || itemKindsInBody[x.w.kind(n)] {
		return // an item in a body has bodies of its own
	}
	if n.IsError() || n.IsMissing() {
		s := x.site(n)
		if x.gaps[s] || !hidesCode([]byte(x.w.text(n))) {
			return
		}
		if x.gaps == nil {
			x.gaps = map[model.Site]bool{}
		}
		x.gaps[s] = true
		row, ok := rowByNo(rSyntaxGap)
		if !ok {
			x.fail("syntax gap at %d: no row %d", s.Start, rSyntaxGap)
		}
		x.b.OpaqueStmt(translate.OpaqueSpec{Row: row.Row, Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery, Open: model.LayerControl | model.LayerValue | model.LayerCall,
			Site: s, Sym: model.NoSym}, open(model.ReasonParseRecovery))
		return
	}
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok {
			x.syntaxGaps(c)
		}
	}
}

// hidesCode reports whether a place where the parser skipped text may declare, call, read or write what is not read.
// Around skipped text the rest is misread too (of `reset c.n = 9` only c is skipped), so every place may, but one whose
// text is one attribute of the language's own: the grammar takes none on the field of a pattern (#[cfg(test)] x: _),
// and reads the pattern as it stands.
func hidesCode(text []byte) bool {
	t := strings.TrimSpace(string(text))
	inner, ok := strings.CutPrefix(t, "#[")
	if !ok || !strings.HasSuffix(inner, "]") || bytes.Count(text, []byte("[")) != 1 {
		return true
	}
	name := inner[:len(inner)-1]
	if i := strings.IndexAny(name, "(= "); i >= 0 {
		name = name[:i]
	}
	switch attrRow(name) {
	case rAttrItem:
		return false
	case rAttrCfg:
		return name != "cfg" // cfg_attr may put on any attribute
	}
	return true // a derive or an attribute macro writes code
}
