package translate

import (
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PrintFile writes a file's declaration fragment in the canonical notation: the file line, one line per
// declaration, attribute, file-level not-modeled or unresolved record, and the callables with bodies.
func PrintFile(w io.Writer, f *model.FileFragment) error {
	n := Names{strs: &f.Strings, syms: &f.Syms, types: &f.Types, mems: &f.TypeMembers, lits: &f.Lits}
	var out strings.Builder
	p := func(format string, args ...any) { out.WriteString(fmt.Sprintf(format, args...) + "\n") }
	cond := func(c model.CondIx) string { return condText(n, &f.Conds, c) }
	dialect := ""
	if d := f.Header.Dialect; d != 0 {
		dialect = fmt.Sprintf(" dialect %d", d)
	}
	p("file %s package %s class %v cond %s%s", n.s(f.Header.Path), n.s(f.Header.Package), f.Header.Class, cond(f.Header.Cond), dialect)
	d := &f.Decls
	for i := range d.Kind {
		s := fmt.Sprintf("d%d %v", i, d.Kind[i])
		if e := model.DeclSubEnum(d.Kind[i]); e != model.SubNone {
			s += "." + model.SubName(e, d.Sub[i])
		}
		name := n.s(d.Name[i])
		if name == "" {
			name = "_"
		}
		s += " " + name
		if r := n.s(d.Recv[i]); r != "" {
			s += " recv " + r
		}
		if d.Target[i] != model.NoSym {
			s += " -> " + n.sym(d.Target[i])
		}
		if d.Type[i] != model.NoType {
			s += " : " + n.Type(d.Type[i])
		}
		if d.Parent[i] != model.NoDecl {
			s += fmt.Sprintf(" parent d%d", d.Parent[i])
		}
		if d.Kind[i] == model.DeclParam || d.Kind[i] == model.DeclResult || d.Kind[i] == model.DeclField || d.Kind[i] == model.DeclTypeParam ||
			d.Kind[i] == model.DeclBase {
			s += " order " + strconv.Itoa(int(d.Order[i]))
		}
		if d.Value[i] != model.NoLit {
			s += " value " + n.Lit(d.Value[i])
		}
		if d.Cond[i] != model.NoCond {
			s += " cond " + cond(d.Cond[i])
		}
		if fl := d.Flags[i]; fl != 0 {
			s += " [" + strings.ReplaceAll(fl.String(), "|", " ") + "]"
		}
		p("%s%s", s, prov(d.Prov[i]))
	}
	a := &f.Attributes
	for i := range a.Kind {
		target := "file"
		if a.Target[i] != model.NoDecl {
			target = fmt.Sprintf("d%d", a.Target[i])
		}
		key := n.s(a.Key[i])
		if key == "" {
			key = "-"
		}
		ref := ""
		if a.Scope[i] != model.NoDecl {
			ref += fmt.Sprintf(" evaluated d%d op %d", a.Scope[i], a.Call[i])
		}
		if a.Ref[i] != model.NoSym {
			ref += " ref " + n.sym(a.Ref[i])
		}
		p("attr %v %s %s %s%s", a.Kind[i], target, key, strconv.Quote(n.s(a.Value[i])), ref)
	}
	for i := range f.Opaques.Kind {
		p("opaque o%d %v %v row %d", i, f.Opaques.Kind[i], f.Opaques.Reason[i], f.Opaques.Construct[i].Row)
	}
	for i := range f.Unresolveds.Kind {
		p("unresolved %v %s %v", f.Unresolveds.Kind[i], n.s(f.Unresolveds.Name[i]), f.Unresolveds.Reason[i])
	}
	printAccess(p, n, f)
	for i, c := range f.Callables.Decl {
		if r := f.Callables.Role[i]; r != model.RoleNone {
			p("callable d%d role %v", c, r)
			continue
		}
		p("callable d%d", c)
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func condText(n Names, c *model.Conds, i model.CondIx) string {
	if i == model.NoCond {
		return "-"
	}
	kids := func() []string {
		var out []string
		sp := c.Args[i]
		for _, ch := range c.Children[sp.Off : sp.Off+sp.N] {
			out = append(out, condText(n, c, ch))
		}
		return out
	}
	switch c.Op[i] {
	case model.CondTrue:
		return "true"
	case model.CondAtom:
		return n.s(c.Atom[i])
	case model.CondNot:
		return "!" + kids()[0]
	case model.CondAnd:
		return "(" + strings.Join(kids(), " && ") + ")"
	case model.CondOr:
		return "(" + strings.Join(kids(), " || ") + ")"
	case model.CondInvalid:
	}
	return "?"
}

// printAccess writes the declaration-keyed tables: visibilities, state effects, overrides, storage slots per holding
// type, storage base slots and member attachments.
func printAccess(p func(string, ...any), n Names, f *model.FileFragment) {
	for i, d := range f.Visibility.Decl {
		p("visibility d%d %v", d, f.Visibility.Vis[i])
	}
	for i, d := range f.Effects.Decl {
		p("effect d%d %v", d, f.Effects.Effect[i])
	}
	for i, d := range f.Overrides.Decl {
		p("override d%d -> %s", d, n.sym(f.Overrides.Base[i]))
	}
	s := &f.Slots
	for i, d := range s.Holder {
		if s.Why[i] != model.ReasonInvalid {
			p("slot d%d open %v", d, s.Why[i])
			continue
		}
		p("slot d%d %s %v %s offset %d", d, n.sym(s.Var[i]), s.Space[i], new(big.Int).SetBytes(s.Slot[i][:]), s.Offset[i])
	}
	b := &f.Bases
	for i, d := range b.Holder {
		if b.Why[i] != model.ReasonInvalid {
			p("storage-base d%d open %v", d, b.Why[i])
			continue
		}
		p("storage-base d%d %s", d, new(big.Int).SetBytes(b.Slot[i][:]))
	}
	u := &f.UsingFor
	for i := range u.Scope {
		scope := "file"
		if u.Scope[i] != model.NoDecl {
			scope = fmt.Sprintf("d%d", u.Scope[i])
		}
		line := fmt.Sprintf("using %s %s", scope, n.sym(u.Attached[i]))
		if u.Op[i] != model.OperatorInvalid {
			line += fmt.Sprintf(" as %v", u.Op[i])
		}
		target := "*"
		if u.Target[i] != model.NoType {
			target = n.Type(u.Target[i])
		}
		line += " for " + target
		if u.Flags[i]&model.UsingGlobal != 0 {
			line += " global"
		}
		p("%s", line)
	}
}
