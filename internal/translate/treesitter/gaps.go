package treesitter

// Gap is a span of a file the grammar could not parse: an ERROR node, or a MISSING node the parser inserted. A
// language records each as a SyntaxGap (U5).
type Gap struct {
	Start, End uint32 // byte range; Start == End for a missing node
	Missing    bool   // a MISSING node (else an ERROR node)
	Kind       Kind   // the missing node's kind; KindError for an ERROR node
}

// collectGaps lists the outermost ERROR nodes and every MISSING node outside them, in document order. Subtrees
// without an error are skipped whole.
func (t *Tree) collectGaps() []Gap {
	if !t.root.HasError() {
		return nil
	}
	var gaps []Gap
	c := t.Walk(t.root)
	defer c.Close()
	for {
		n := c.Node()
		descend := false
		switch {
		case n.IsError():
			gaps = append(gaps, Gap{Start: n.Start(), End: n.End(), Kind: KindError})
		case n.IsMissing():
			gaps = append(gaps, Gap{Start: n.Start(), End: n.End(), Missing: true, Kind: n.Kind()})
		case n.HasError():
			descend = true
		}
		if descend && c.FirstChild() {
			continue
		}
		for !c.NextSibling() {
			if !c.Parent() {
				return gaps
			}
		}
	}
}

// Gaps are the tree's syntax gaps in document order; nil for a file that parsed cleanly.
func (t *Tree) Gaps() []Gap { return t.gaps }
