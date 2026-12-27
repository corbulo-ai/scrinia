package rust

import (
	"context"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// cfg_select! (std's, Reference "Conditional compilation"): `pred => { items } … _ => { items }` compiles the
// items of the first arm whose predicate holds. Its arms are conditional item lists: each arm's items carry the
// arm's predicate and the negation of every earlier arm's (a `_` arm holds when no earlier one does). The arms'
// token trees are parsed again as items with the same grammar, in a buffer in which the arm stands at its own offsets,
// so they are the file's.

// cfgArm is one arm: its condition and its body's interior (offsets in the file).
type cfgArm struct {
	cond       *cond
	start, end int
}

// isCfgSelect reports a cfg_select! invocation (bare, or std::/core::).
func isCfgSelect(path string) bool {
	p := strings.ReplaceAll(path, " ", "")
	return p == "cfg_select" || p == "std::cfg_select" || p == "core::cfg_select" || p == "crate::cfg_select"
}

// cfgSelectArms reads the arms of a cfg_select! invocation n (src is the file); false when they do not read (the
// invocation then stays an unexpanded macro).
func cfgSelectArms(n treesitter.Node, src []byte, kind func(treesitter.Node) string) ([]cfgArm, bool) {
	var tt treesitter.Node
	found := false
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && kind(c) == "token_tree" {
			tt, found = c, true
		}
	}
	if !found {
		return nil, false
	}
	var arms []cfgArm
	var prev []*cond
	predStart := -1
	arrow := -1
	for i := range tt.ChildCount() {
		c, ok := tt.Child(i)
		if !ok {
			continue
		}
		text := string(src[c.Start():c.End()])
		switch {
		case i == 0 || i == tt.ChildCount()-1 && !c.IsNamed():
			continue // the invocation's own delimiters
		case text == "," && arrow < 0:
			continue
		case predStart < 0 && text != ",":
			predStart = int(c.Start())
		}
		if text == "=>" {
			arrow = int(c.Start())
			continue
		}
		if arrow >= 0 && kind(c) == "token_tree" {
			pred := strings.TrimSpace(string(src[predStart:arrow]))
			var own *cond
			if pred != "_" {
				p, err := parseCond(pred)
				if err != nil {
					return nil, false
				}
				own = p
			}
			c2 := own
			for _, q := range prev {
				c2 = and(c2, notCond(q))
			}
			arms = append(arms, cfgArm{cond: c2, start: int(c.Start()) + 1, end: int(c.End()) - 1})
			if own != nil {
				prev = append(prev, own)
			}
			predStart, arrow = -1, -1
		}
	}
	return arms, len(arms) > 0
}

// notCond is the negation of a condition.
func notCond(c *cond) *cond { return &cond{op: model.CondNot, kids: []*cond{c}} }

// reparseItems parses src[s:e] again as items at their own offsets, in scratch buffer bt: nothing else is read.
// The caller closes the tree.
func reparseItems(ctx context.Context, g *treesitter.Grammar, bt *blankText, src []byte, s, e int) (*treesitter.Tree, error) {
	return bt.parse(ctx, g, src, e, piece{at: s, text: src[s:e]})
}

// semiMacro is the macro invocation an item-position `name!(…);` or `name![…];` is: the grammar parses it as an
// expression statement (the Reference's MacroInvocationSemi is an item).
func semiMacro(n treesitter.Node, kind func(treesitter.Node) string) (treesitter.Node, bool) {
	if kind(n) != "expression_statement" || n.NamedChildCount() != 1 {
		return treesitter.Node{}, false
	}
	m, ok := n.NamedChild(0)
	if !ok || kind(m) != "macro_invocation" {
		return treesitter.Node{}, false
	}
	return m, true
}
