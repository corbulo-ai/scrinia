package typescript

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Put is a call of a library that writes a field by its name (catalog Entry.Puts): method Call of type Recv of module Module
// writes its argument Value into the field that the literal text of its argument Name names, of interface Of of the module.
type Put struct {
	Module, Recv, Call, Of string
	Name, Value            int
}

// setPuts has the language read the calls of puts as writes; its version holds them: a translation depends on them.
func (l *Language) setPuts(puts []Put) {
	if len(puts) == 0 {
		return
	}
	l.puts = map[string][]Put{}
	lines := make([]string, len(puts))
	for i, p := range puts {
		l.puts[p.Call] = append(l.puts[p.Call], p)
		lines[i] = fmt.Sprintf("%q", p)
	}
	slices.Sort(lines)
	l.version = codeversion.Salted(l.version, strings.Join(lines, "\n"))
}

// puts writes what call n of callee c puts into a field by its name, after the call: into the field that a file of the program
// declares on the interface (merge.go). A name that is no literal text, a field nobody declares, and an object that
// states a getter or a setter in the value's place write none: what the field then holds stays open.
func (f *fn) puts(n nid, c callee, args callArgs) {
	s := f.s
	e := s.unwrapParens(s.child(n, "function"))
	if s.k(e) != "member_expression" || c.recv == model.NoOp || len(args.spreads) > 0 {
		return
	}
	call := propName(s, e)
	for _, p := range f.g.p.lang.puts[call] {
		at := s.children(s.child(n, "arguments"))
		if len(at) != len(args.vals) || p.Name >= len(at) || p.Value >= len(at) || !f.ofLibrary(f.vt[c.recv], call, p) || f.statesAccessor(at[p.Value]) {
			continue
		}
		name, ok := s.str(s.unwrapParens(at[p.Name]))
		if !ok {
			continue
		}
		m, ok := f.addedTo(p.Module, p.Of, name)
		if !ok {
			continue
		}
		base := c.recv
		if p.Of != p.Recv { // the field of an object made later: each request's
			base = f.typed(f.b.Ops().ConstructObject(f.head(n, f.unknown(), typedOpen), model.ObjectNew), f.unknown())
		}
		f.b.Ops().FieldWrite(f.stmtHead(n, typedOpen), model.AssignReference, base, f.tb.Sym(memberSym(model.SymField, m.file, m.recv, name)), args.vals[p.Value])
	}
}

// ofLibrary reports whether member call of a value of type t is put p's: that of its type, as the module's source declares it or, where
// that is not read, as a file of the program adds to it.
func (f *fn) ofLibrary(t model.TypeIx, call string, p Put) bool {
	r := f.lookup(t, call)
	if !r.ok {
		return false
	}
	_, recv, quoted := strings.Cut(r.recv, strconv.Quote(p.Module)+".")
	if quoted {
		return recv == p.Recv
	}
	return r.recv == p.Recv && strings.HasPrefix(r.pkg, "@lib/npm/"+p.Module+"@") || r.pkg == "npm:"+p.Module && r.recv == p.Recv
}

// addedTo is the member name that a file of the program adds to interface of of module module.
func (f *fn) addedTo(module, of, name string) (addedMember, bool) {
	ci := f.g.u.config
	if ci >= len(f.g.p.ambient) || f.g.p.ambient[ci] == nil {
		return addedMember{}, false
	}
	t := f.g.p.ambient[ci]
	r, ok := t.moduleType(module, of)
	if !ok {
		return addedMember{}, false
	}
	m, ok := t.added[tname{pkg: r.file, recv: strconv.Quote(module), name: of}][name]
	return m, ok
}

// statesAccessor reports whether v is an object literal that states a getter or a setter.
func (f *fn) statesAccessor(v nid) bool {
	s := f.s
	v = s.unwrapParens(v)
	if s.k(v) != "object" {
		return false
	}
	return slices.ContainsFunc(s.children(v), func(m nid) bool {
		switch s.k(m) {
		case "pair":
			k := propertyName(s, s.child(m, "key"))
			return k == "getter" || k == "setter"
		case "method_definition":
			k := propertyName(s, s.child(m, "name"))
			return k == "getter" || k == "setter"
		}
		return false
	})
}
