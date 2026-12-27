package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// From a declaration to the code that runs. The repository's code names a library callable by its declaration: a
// declaration file's, or — a package without declarations — the source file's own. The code of a declaration
// file's callable is found through the package's entries, as a consumer reaches it: an entry whose declaration
// file exports the callable (or the class or namespace it is a member of) under some name, the run-time file the
// same import resolves to, and what that file exports under the same name. Nothing is matched by file layout or by
// name alone: when no entry exports the declaration, or the run-time file exports no declared callable under the
// name, the code is not established and the summary is open.

// staticPrefix starts the receiver of a class's static member.
const staticPrefix = "typeof "

// declared is the code of callable c under configuration ci, or why it is not established: DeclarationWithoutBody
// when the package ships declarations and no run-time code is in a library of the run, DynamicCode when the
// run-time file's exports are not all stated, OpenDispatch when no declared callable of the run-time file stands
// behind the declaration (a member installed at run time).
func (w *runtimeWorld) declared(ci int, c lang.LibraryCallable) (code *lang.SummaryCode, reason model.Reason, about string, err error) {
	if !isDeclarationFile(c.Pkg) {
		code, reason, err = (&runtimeSource{w: w, ci: ci}).SummaryCode(c.Identity())
		return code, reason, "", err
	}
	static := strings.HasPrefix(c.Recv, staticPrefix)
	path := strings.Split(joinRecv(strings.TrimPrefix(c.Recv, staticPrefix), c.Name), ".")
	top := path[0]
	reason, about = model.ReasonDeclarationWithoutBody, "no run-time file of the package is in a library of the run"
	for _, entry := range w.entries() {
		sf := w.z.surfaces[entry]
		if sf == nil {
			continue
		}
		for _, exported := range sf.sortedNames() {
			t := sf.names[exported]
			if t.outcome != exExact || t.sym.Pkg != c.Pkg || t.sym.Recv != "" || t.sym.Name != top {
				continue
			}
			for _, rt := range w.pairs[entry] {
				code, why, err := w.exported(ci, rt, exported, path[1:], static)
				if err != nil {
					return nil, model.ReasonInvalid, "", err
				}
				if why == model.ReasonInvalid {
					return code, model.ReasonInvalid, "", nil
				}
				reason, about = why, rt+" exports no declared callable as "+strings.Join(append([]string{exported}, path[1:]...), ".")
			}
		}
	}
	return nil, reason, about, nil
}

// exported is the code of what run-time module rt exports as name (members: the member path below it, static: a
// static member of the class): the function the name is, the closure a binding of that name holds, or the member
// of the class the name is. The names an ES default export and a CommonJS export assignment go by stand for each
// other (a consumer's default import of a CommonJS module is its export assignment).
func (w *runtimeWorld) exported(ci int, rt, name string, members []string, static bool) (*lang.SummaryCode, model.Reason, error) {
	if _, reason := w.load(ci, rt); reason != model.ReasonInvalid {
		return nil, reason, nil
	}
	sf := w.surfacesOf(ci).of(rt)
	if sf == nil {
		return nil, model.ReasonOpenDispatch, nil
	}
	names := []string{name}
	switch name {
	case "default":
		names = append(names, "export=")
	case "export=":
		names = append(names, "default")
	}
	for _, n := range names {
		t, ok := sf.names[n]
		if !ok || t.outcome != exExact {
			continue
		}
		m, reason := w.load(ci, t.sym.Pkg)
		if reason != model.ReasonInvalid {
			return nil, reason, nil
		}
		recv, last := "", t.sym.Name
		if len(members) > 0 {
			recv, last = strings.Join(append([]string{t.sym.Name}, members[:len(members)-1]...), "."), members[len(members)-1]
			if static {
				recv = staticPrefix + recv
			}
		}
		i := find(m, recv, last)
		if i < 0 && len(members) == 1 && !static {
			i = constructed(m, recv, last)
		}
		if i < 0 && len(members) == 0 {
			if held, ok := t.held[""]; ok {
				i = m.closureAt(held.Recv, held.Name, held.Ord)
			}
		}
		if i < 0 {
			continue
		}
		return w.translate(ci, m, i)
	}
	if (name == "export=" || name == "default") && len(members) > 0 {
		// a member of the module value of a CommonJS module is its export of that name (module.exports.create is
		// the export create)
		if _, isValue := sf.names["export="]; !isValue || sf.names["export="].outcome != exExact {
			return w.exported(ci, rt, members[0], members[1:], static)
		}
	}
	if sf.open {
		return nil, model.ReasonDynamicCode, nil
	}
	return nil, model.ReasonOpenDispatch, nil
}

// closureAt is the closure of module m link names recv.name with ordinal ord (closureRef); -1 when none.
func (m *mod) closureAt(recv, name string, ord uint32) int {
	for i := range m.decls {
		d := &m.decls[i]
		if d.kind != model.DeclCallable || d.sub != uint8(model.CallableClosure) || d.body == noNode {
			continue
		}
		if ref := m.closureRef(i); ref.Recv == recv && ref.Name == name && ref.Ord == ord {
			return i
		}
	}
	return -1
}
