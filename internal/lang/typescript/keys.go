package typescript

import (
	"crypto/sha256"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// bodyKeys computes every callable's body key (design note §3) from prefix, the unit's inputs without the language's
// version (inputs): the fragment stores it (model.Callables.CacheKey) and its translate sub-unit is keyed by it with
// the version (runBodies). A top-level callable's (a module or
// namespace function, a class member, a module-level function value, the module init) is its own source plus the
// hash of the declarations it can see — each name it uses from outside itself, by what it resolves to (a
// declaration of the module by its signature, an import by its export surface entry, a global by its ambient
// declaration) — so editing another callable's body leaves it unchanged and changing an imported module's export
// surface changes it. A nested closure is translated with its top-level callable and shares its key. The module
// init's source is the file with every callable body cut out; it sees the whole module scope.
func (p *plan) bodyKeys(prefix [][]byte, m *mod, w *fragWriter) map[int][32]byte {
	keys := map[int][32]byte{}
	x := m.index()
	rows := map[int][]byte{} // each sub-unit's rows: the rows its output stores bodies at
	for _, i := range x.order {
		top := m.top(i)
		rows[top] = append(rows[top], []byte(fmt.Sprintf("row %d %d", i, x.rows[i]))...)
	}
	for i := range m.decls {
		d := &m.decls[i]
		if d.body == noNode || m.top(i) != i {
			continue
		}
		var src []byte
		var visible [][]byte
		if d.kind == model.DeclCallable && d.sub == uint8(model.CallablePackageInit) {
			src = m.s.signatureText(m.s.root(), noNode)
			visible = m.moduleView(w)
		} else {
			src = m.s.src[m.s.start[d.body]:m.s.end[d.body]]
			around, names := m.contextView(i, w)
			visible = append(m.view(i, w), around)
			visible = append(visible, sortedLines(names)...)
		}
		// the callable's identity, kind and rows: two callables of one source and view (an accessor field's getter
		// and setter, two equal closures) are two sub-units, and a reused output stores its bodies at their rows
		parts := append(append([][]byte(nil), prefix...), []byte("body"), []byte(m.path),
			[]byte(fmt.Sprintf("%d %d %s", d.kind, d.sub, d.path())), rows[i], src)
		keys[i] = run.KeyOf(append(parts, visible...)...)
	}
	for i := range m.decls {
		if m.decls[i].body != noNode {
			keys[i] = keys[m.top(i)] // a closure is translated with its top-level callable (declared before or after it)
		}
	}
	return keys
}

// top is the top-level callable whose translation holds callable i: itself unless it is a closure of another
// callable than the module init.
func (m *mod) top(i int) int {
	for {
		d := &m.decls[i]
		if d.sub != uint8(model.CallableClosure) || d.parent < 0 {
			return i
		}
		pd := &m.decls[d.parent]
		if pd.kind != model.DeclCallable || pd.sub == uint8(model.CallablePackageInit) {
			return i
		}
		i = d.parent
	}
}

// view is what callable i can see from outside its own source: one line per name it uses that resolves outside
// its span, sorted, and the signature of its enclosing class. A direct eval or with inside makes it see the whole
// module.
func (m *mod) view(i int, w *fragWriter) [][]byte {
	s := m.s
	d := &m.decls[i]
	start, end := s.start[d.body], s.end[d.body]
	lines := map[string]bool{}
	for _, rf := range m.b.refsIn(s, start, end) {
		if rf.dynamic {
			return m.moduleView(w)
		}
		switch rf.kind {
		case refBinding:
			b := &m.b.binds[rf.binding]
			if s.start[b.node] >= start && s.start[b.node] < end {
				continue
			}
			lines[m.bindingLine(rf.binding, w)] = true
		case refGlobal:
			lines[w.globalLine(rf.name, rf.typ)] = true
		case refThis, refArguments:
			if sc := m.b.scopes[rf.scope]; s.start[sc.node] < start || s.start[sc.node] >= end {
				lines[fmt.Sprintf("%s of %s", rf.name, scopeNames[sc.kind])] = true
			}
		}
	}
	for k, fc := range m.h.Facts {
		if (fc.Form == formRequire || fc.Form == formDynamicImport) && !fc.Dynamic && fc.Start >= start && fc.Start < end {
			lines[m.loadLine(k, w)] = true
		}
	}
	for p := d.parent; p >= 0; p = m.decls[p].parent {
		if m.decls[p].kind == model.DeclTypeDecl {
			lines[fmt.Sprintf("class %x", m.declHash(p))] = true
			break
		}
	}
	if l := m.jsxLine(w); l != "" {
		lines[l] = true
	}
	return sortedLines(lines)
}

// moduleView is everything the module scope binds, by what it resolves to.
func (m *mod) moduleView(w *fragWriter) [][]byte {
	lines := map[string]bool{fmt.Sprintf("module format=%d script=%v cjs=%v", m.format, m.script, m.cjs): true}
	for i := range m.b.binds {
		if m.b.binds[i].scope == 0 {
			lines[m.bindingLine(i, w)] = true
		}
	}
	if l := m.jsxLine(w); l != "" {
		lines[l] = true
	}
	return sortedLines(lines)
}

// bindingLine describes binding b to a callable using it: its kind and whether it is written, and the
// declaration's signature, or for an import the export surface entry it resolves to.
func (m *mod) bindingLine(b int, w *fragWriter) string {
	bd := &m.b.binds[b]
	line := fmt.Sprintf("%s %s written=%v dynamic=%v scope=%d", bindNames[bd.kind], bd.name, bd.written, bd.dynamic, bd.scope)
	if bd.kind == bImport {
		if fb, ok := m.importFact(b); ok {
			t := w.importMember(fb[0], fb[1])
			line += fmt.Sprintf(" -> %d %+v %d %v %x", t.outcome, t.sym, t.reason, t.typeOnly, t.hash)
			if c, ok := w.importCode(fb[0], fb[1], t); ok {
				line += fmt.Sprintf(" code %+v %x", c.sym, c.hash)
			}
			return line
		}
	}
	if l, ok := m.loadedBinding(b); ok {
		line += fmt.Sprintf(" %s of %s", m.loadedName(l), m.loadLine(l.fact, w))
	}
	if d, ok := m.of[b]; ok {
		return line + fmt.Sprintf(" decl %x", m.declHash(d))
	}
	return line
}

// globalLine describes a global: the ambient declaration of the configuration it resolves to, or the
// environment's.
func (w *fragWriter) globalLine(name string, typ bool) string {
	space := spValue
	if typ {
		space = spType
	}
	if g, ok := w.p.ambientGlobal(w.u.config, name, space); ok {
		return fmt.Sprintf("global %s ambient %+v %x", name, g, w.p.ambient[w.u.config].hash)
	}
	return "global " + name
}

func sortedLines(set map[string]bool) [][]byte {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][]byte, len(keys))
	for i, k := range keys {
		h := sha256.Sum256([]byte(k))
		out[i] = h[:]
	}
	return out
}
