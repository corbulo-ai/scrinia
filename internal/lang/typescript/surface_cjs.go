package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// cjsTarget resolves a CommonJS export: exact when stated once by a statement that runs once when the module loads
// (its own declaration, a binding of the module, or what another module exports), else open.
func (sc *surfaces) cjsTarget(m *mod, e *cjsExport, set map[resolveKey]bool) exportTarget {
	if e.fact >= 0 && !e.open && e.count == 1 && !m.cjsOpen {
		// the value is what another module exports (requireOf): that module, or its member
		target := sc.factModule(m, e.fact)
		if e.from == "" {
			return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: target}}
		}
		if t, ok := sc.resolve(target, e.from, set); ok {
			return t
		}
		return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember(target, e.from)}
	}
	d := -1
	if e.local >= 0 {
		if i, ok := m.of[e.local]; ok {
			d = i
		}
	} else {
		d = m.cjsDeclOf(e)
	}
	var t exportTarget
	if d >= 0 {
		t = sc.declTarget(m, d, false)
	} else {
		t = exportTarget{outcome: exExact, sym: unknownMember(m.path, e.name)}
	}
	if e.open || e.count > 1 || m.cjsOpen {
		t.outcome, t.reason = exOpen, model.ReasonDynamicCode
	}
	return t
}
