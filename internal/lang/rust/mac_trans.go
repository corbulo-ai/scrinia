package rust

import (
	"fmt"
	"strconv"
	"strings"
)

// transcriber writes a rule's transcriber with its bindings.
type transcriber struct {
	b      map[string]*bnode
	call   span   // the invocation's span: the macro's own tokens stand for it
	ctx    uint32 // the hygiene context of this expansion
	crate  string // the token $crate becomes (the defining crate's path root)
	errors []string
}

// transNames are the metavariables a transcriber repetition names.
func transNames(els []mel) []string {
	var out []string
	for _, e := range els {
		switch e.kind {
		case melFrag:
			out = append(out, e.name)
		case melGroup, melRep:
			out = append(out, transNames(e.kids)...)
		case melMeta:
			if e.frag != "" {
				out = append(out, e.frag)
			}
		case melTok, melCrate:
		}
	}
	return out
}

// countLeaves counts the fragments a binding repeats.
func countLeaves(n *bnode) int {
	if n == nil {
		return 0
	}
	if !n.rep {
		return 1
	}
	c := 0
	for _, r := range n.reps {
		c += countLeaves(r)
	}
	return c
}

// run transcribes els with the repetition indices idx.
func (tr *transcriber) run(els []mel, idx []int) []tt {
	var out []tt
	own := func(t tt) tt {
		t.org, t.expanded = tr.call, true
		if t.kind == tkIdent || t.kind == tkLiteral { // a string literal's context is that of the names it captures
			t.ctx = tr.ctx
		}
		return t
	}
	for _, e := range els {
		switch e.kind {
		case melTok:
			out = append(out, own(e.tok))
		case melCrate:
			t := own(e.tok)
			t.text, t.ctx = tr.crate, 0
			out = append(out, t)
		case melGroup:
			g := own(e.tok)
			g.kids = tr.run(e.kids, idx)
			out = append(out, g)
		case melFrag:
			n := tr.lookup(e.name, idx)
			if n == nil {
				// `$x` naming no metavariable is not a substitution: the tokens stand (rustc errors when it is
				// meant as one; the expansion then fails to parse)
				out = append(out, own(tt{kind: tkPunct, text: "$"}), own(e.tok))
				continue
			}
			if n.rep {
				tr.errors = append(tr.errors, fmt.Sprintf("$%s is still repeating at this depth", e.name))
				continue
			}
			out = append(out, tr.fragment(n)...)
		case melMeta:
			out = append(out, tr.meta(e, idx)...)
		case melRep:
			count := -1
			for _, name := range transNames(e.kids) {
				n := tr.lookup(name, idx)
				if n == nil || !n.rep {
					continue
				}
				if count >= 0 && len(n.reps) != count {
					tr.errors = append(tr.errors, "repetitions of different lengths")
					return out
				}
				count = len(n.reps)
			}
			if count < 0 {
				tr.errors = append(tr.errors, "a repetition naming no repeating metavariable")
				continue
			}
			for i := range count {
				if i > 0 && e.sep != nil {
					out = append(out, own(*e.sep))
				}
				out = append(out, tr.run(e.kids, append(append([]int(nil), idx...), i))...)
			}
		}
	}
	return out
}

// fragment is a bound fragment's tokens as the caller wrote them; an expression of several tokens is parenthesised,
// as rustc's invisible delimiters keep it one operand.
func (tr *transcriber) fragment(n *bnode) []tt {
	if (n.frag == "expr" || n.frag == "expr_2021") && len(n.toks) > 1 {
		g := tt{kind: tkGroup, text: "(", org: tr.call, expanded: true, kids: n.toks}
		return []tt{g}
	}
	return n.toks
}

// lookup is name's binding at the repetition indices idx (descending as deep as its binding repeats).
func (tr *transcriber) lookup(name string, idx []int) *bnode {
	n := tr.b[name]
	for _, i := range idx {
		if n == nil || !n.rep {
			break
		}
		if i >= len(n.reps) {
			return nil
		}
		n = n.reps[i]
	}
	return n
}

// meta transcribes a metavariable expression: ignore → nothing; index(d) → the repetition index d levels out;
// len(d) → that repetition's length; count($x) → how many times $x repeats (all depths below).
func (tr *transcriber) meta(e mel, idx []int) []tt {
	lit := func(n int) []tt {
		return []tt{{kind: tkLiteral, text: strconv.Itoa(n), org: tr.call, expanded: true}}
	}
	switch e.name {
	case "ignore":
		return nil
	case "index":
		if k := len(idx) - 1 - e.depth; k >= 0 {
			return lit(idx[k])
		}
	case "len":
		if k := len(idx) - 1 - e.depth; k >= 0 {
			return lit(tr.repLen(idx[:k]))
		}
	case "count":
		n := tr.lookup(e.frag, idx)
		return lit(countLeaves(n))
	case "concat":
		var b strings.Builder
		for k := 0; k < len(e.parts); k++ {
			p := e.parts[k]
			switch {
			case p.text == ",":
			case p.text == "$" && k+1 < len(e.parts):
				k++
				n := tr.lookup(e.parts[k].text, idx)
				if n == nil || n.rep || len(n.toks) != 1 {
					tr.errors = append(tr.errors, "concat of $"+e.parts[k].text+", not one token")
					return nil
				}
				b.WriteString(strings.Trim(n.toks[0].text, `"`))
			default:
				b.WriteString(strings.Trim(p.text, `"`))
			}
		}
		return []tt{{kind: tkIdent, text: b.String(), org: tr.call, expanded: true, ctx: tr.ctx}}
	}
	tr.errors = append(tr.errors, "metavariable expression "+e.name+" outside a repetition")
	return nil
}

// repLen is the length of the repetition entered at indices idx: any repeating metavariable's there.
func (tr *transcriber) repLen(idx []int) int {
	for name := range tr.b {
		if n := tr.lookup(name, idx); n != nil && n.rep {
			return len(n.reps)
		}
	}
	return 0
}
