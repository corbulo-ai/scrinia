package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Counter key prefixes of a resolve record, summed by the run report's coverage (Coverage): declarations by kind,
// unresolved records of the fragments by kind and reason, export surface names by outcome, and body translation's
// counters; Open declarations of the fragments by reason.
const (
	countDecl       = "decl "
	countUnresolved = "unresolved "
	countExport     = "export "
	countRole       = "role "
	countBody       = "body "
	countOpenDecl   = "open decl "
)

// roleCounts counts a module's callables by the roles the language states.
func roleCounts(roles map[int]callableRole, into map[string]int64) {
	for _, r := range roles {
		if r.role != model.RoleInvalid && r.role != model.RoleNone {
			into[countRole+r.role.String()]++
		}
		if r.outside {
			into[countRole+"Outside"]++
		}
	}
}

// declCounts counts a module's declarations by kind and sub-kind.
func declCounts(m *mod, into map[string]int64) {
	for i := range m.decls {
		d := &m.decls[i]
		k := d.kind.String()
		if e := model.DeclSubEnum(d.kind); e != model.SubNone {
			k += "." + model.SubName(e, d.sub)
		}
		into[countDecl+k]++
	}
}

// fragmentCounts counts the unresolved records of a settled fragment by kind and reason, and its Open declarations
// by reason (read back from its output, so a reused fragment counts as a computed one does).
func fragmentCounts(out []byte, into map[string]int64) error {
	b, err := store.Parse(out)
	if err != nil {
		return err
	}
	i, ok := b.First(store.SecFile)
	if !ok {
		return nil
	}
	var f model.FileFragment
	if err := b.View(i, store.SecFile, &f); err != nil {
		return err
	}
	for k := range f.Unresolveds.Kind {
		into[countUnresolved+f.Unresolveds.Kind[k].String()+": "+f.Unresolveds.Reason[k].String()]++
	}
	for _, p := range f.Decls.Prov {
		if p.Compl == model.CompletenessOpen {
			into[countOpenDecl+p.Why.String()]++
		}
	}
	return nil
}

// surfaceCounts counts a module's exported names by outcome (and reason).
func surfaceCounts(sf *surface, into map[string]int64) {
	for _, t := range sf.names {
		k := exportOutcomeNames[t.outcome]
		if t.reason != model.ReasonInvalid {
			k += ": " + t.reason.String()
		}
		into[countExport+k]++
	}
	if sf.open {
		into[countExport+"open module: DynamicCode"]++
	}
}
