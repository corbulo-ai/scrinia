package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The held attribute buildConstraint (KindFile, KindCallable; every node of a callable's range reads it at its
// callable): the presence condition the file is stored with (FileHeader.Cond), written as a build constraint
// expression — atoms, !, && and || with parentheses where precedence needs them. A Go file states its //go:build
// expression and the OS and architecture its name selects (client_linux.go: linux), so
// "msteamsMock" is a file built only under that tag and "linux && amd64" one built only on that platform. A file
// with no condition holds none. The fragment is read at load beside the declarations (constantRows).
func init() {
	registerAttrs(&heldAttr{Name: "buildConstraint", Carriers: kinds(KindFile, KindCallable), FromOwner: ownedK,
		Keys: func(gr *Graph, n uint32, visit func(string)) {
			file := n
			if gr.Kinds[n] == KindCallable {
				if !gr.Fn(n) {
					return
				}
				file = gr.fns[n].fileNode
			}
			if s, ok := gr.buildConds[file-gr.fileBase]; ok {
				visit(s)
			}
		}})
}

// The held attribute declaredUnder (KindCallable): the presence condition the callable's own declaration is stored with
// (Decls.Cond), beside its file's: in Rust #[cfg(test)] on it or on a module it stands in.
func init() {
	registerAttrs(&heldAttr{Name: "declaredUnder", Carriers: kinds(KindCallable),
		Keys: func(gr *Graph, n uint32, visit func(string)) {
			if s, ok := gr.declConds[n]; ok {
				visit(s)
			}
		}})
}

// holdDeclCond holds callable c's own presence condition as its expression.
func (gr *Graph) holdDeclCond(c uint32, f *model.FileFragment, cond model.CondIx) {
	if cond == model.NoCond || int(cond) >= len(f.Conds.Op) {
		return
	}
	var b strings.Builder
	writeCond(&b, &f.Conds, &f.Strings, cond, 0)
	gr.declConds[c] = b.String()
}

// holdBuildCond holds file row r's presence condition as its expression.
func (gr *Graph) holdBuildCond(r uint32, f *model.FileFragment) {
	if f.Header.Cond == model.NoCond || int(f.Header.Cond) >= len(f.Conds.Op) {
		return
	}
	var b strings.Builder
	writeCond(&b, &f.Conds, &f.Strings, f.Header.Cond, 0)
	gr.buildConds[r], gr.buildWhen[r] = b.String(), conditionOf(&f.Conds, &f.Strings, f.Header.Cond)
}

// conditionOf is condition ix without the fragment that holds it.
func conditionOf(c *model.Conds, s *model.Strings, ix model.CondIx) *catalog.BuildCondition {
	out := &catalog.BuildCondition{Op: c.Op[ix]}
	if out.Op == model.CondAtom {
		out.Name = strings.Clone(s.At(c.Atom[ix]))
		return out
	}
	args := c.Args[ix]
	for _, ch := range c.Children[args.Off : args.Off+args.N] {
		out.Of = append(out.Of, *conditionOf(c, s, ch))
	}
	return out
}

// condPrecedence orders the operators of an expression: a child of a tighter operator needs no parentheses.
const (
	precOr = iota + 1
	precAnd
	precNot
)

func writeCond(b *strings.Builder, c *model.Conds, s *model.Strings, ix model.CondIx, outer int) {
	switch c.Op[ix] {
	case model.CondTrue:
		b.WriteString("true")
	case model.CondInvalid:
		b.WriteString("invalid")
	case model.CondAtom:
		b.WriteString(s.At(c.Atom[ix]))
	case model.CondNot:
		b.WriteByte('!')
		writeCond(b, c, s, c.Children[c.Args[ix].Off], precNot)
	case model.CondAnd, model.CondOr:
		prec, sep := precAnd, " && "
		if c.Op[ix] == model.CondOr {
			prec, sep = precOr, " || "
		}
		if prec < outer {
			b.WriteByte('(')
		}
		args := c.Args[ix]
		for i, ch := range c.Children[args.Off : args.Off+args.N] {
			if i > 0 {
				b.WriteString(sep)
			}
			writeCond(b, c, s, ch, prec+1)
		}
		if prec < outer {
			b.WriteByte(')')
		}
	}
}
