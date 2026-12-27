package link

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Nominal overrides (for model.DeclNominal types: Python, C++, Solidity). A member of a nominal class
// replaces the member its class's linearisation gives for its slot after the class itself (C3 over the merged
// HierarchyBase rows, nominalReader: the first type after the class declaring a member of the member's match key),
// when that member may be replaced (virtual, an interface's, or one with no body). Which member that is is known only
// over the merged hierarchy, generation-wide, so ParamStep finds it after the first round and the member's own link
// unit writes its EdgeTOverrides row in the second (overrideRows), as it writes a narrowed call's rows: one
// implementation of the linearisation, the nodes step's. A linearisation not all known (a base whose own bases and
// members are not known, an absent hierarchy part, code the index does not see) leaves the row Open with its reason:
// a base the index does not know may declare the member first. A member the known part replaces nothing of, in a
// linearisation not all known, has no row and is counted open.

// NominalOverride is one member of a nominal class (its declaration key) and the inherited member it replaces: the
// replaced member's declaring unit and key, and why the linearisation that gives it is not all known (ReasonInvalid:
// it is).
type NominalOverride struct {
	Member model.KeyHash
	Unit   OverrideUnit
	Base   model.KeyHash
	Why    model.Reason
}

// OverrideUnit is a link unit's identity as the hierarchy postings name it (unitID).
type OverrideUnit struct {
	Path, Config, Variant, Dir string
	Kind                       model.LinkUnitKind
}

func overrideUnit(id unitID) OverrideUnit {
	return OverrideUnit{Path: id.path, Config: id.config, Variant: id.variant, Dir: id.dir, Kind: id.kind}
}

func (o OverrideUnit) id() unitID {
	return unitID{path: o.Path, config: o.Config, variant: o.Variant, dir: o.Dir, kind: o.Kind}
}

// exportFacts is what the override rule reads of a declaration's export row: its callable kind and flags.
type exportFacts struct {
	sub   model.CallableKind
	flags uint32
}

// replacing reports a member kind that replaces an inherited member of its slot: a method, an interface's method, a
// public state variable's getter (Solidity: it implements an external function) and a modifier. A constructor has a
// slot (a super call names it) and replaces nothing.
func replacing(k model.CallableKind) bool {
	switch k {
	case model.CallableMethod, model.CallableInterfaceMethod, model.CallableImplicitGetter, model.CallableModifier:
		return true
	case model.CallableInvalid, model.CallableFunction, model.CallableClosure, model.CallableInitFunc, model.CallablePackageInit,
		model.CallableConstructor, model.CallableGetter, model.CallableSetter, model.CallableReceive, model.CallableFallback:
	}
	return false
}

// overridable reports a member a subtype's member of its slot replaces: one declared virtual, an interface's, or one
// without a body (abstract). A C++ member that is none of these is hidden by a subtype's, never replaced.
func overridable(e exportFacts) bool {
	return e.sub == model.CallableInterfaceMethod || e.flags&(model.ExportVirtual|model.ExportNoBody) != 0
}

// nominalOverrides finds, per unit (canonical position), the overrides of its nominal classes' members, in the
// order of the unit's hierarchy rows; open counts the members whose linearisation is not all known and gives them
// no replaced member.
func (pr *paramRun) nominalOverrides(ctx context.Context, scans, links []run.Result, m *Merged) (out map[int][]NominalOverride, open int64, err error) {
	out = map[int][]NominalOverride{}
	exports := map[int]map[model.KeyHash]exportFacts{}
	exportsOf := func(u int) (map[model.KeyHash]exportFacts, error) {
		if ex, ok := exports[u]; ok {
			return ex, nil
		}
		ex := map[model.KeyHash]exportFacts{}
		if scans[u].State == run.StateFailed {
			exports[u] = ex
			return ex, nil
		}
		err := withScan(ctx, pr.in.Reader, scans[u].Output, func(sc *model.LinkScan) error {
			e := &sc.Exports
			for i, k := range e.Key {
				if e.Kind[i] == model.DeclCallable {
					ex[k] = exportFacts{sub: model.CallableKind(e.Sub[i]), flags: e.Flags[i]}
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		exports[u] = ex
		return ex, nil
	}
	parts := newPartReader(ctx, pr.in.Reader, m)
	defer func() {
		if cerr := parts.close(); err == nil {
			err = cerr
		}
	}()
	var work int64
	nr := &nominalReader{pr: parts, work: &work, rows: map[model.KeyHash][]hierPosting{}, lins: map[model.KeyHash][]model.KeyHash{},
		linWhy: map[model.KeyHash]model.Reason{}, langs: unitLangs(pr.in.Units)}
	for u, r := range links {
		if r.State == run.StateFailed {
			continue
		}
		v, err := openLink(ctx, pr.in.Reader, r.Output)
		if err != nil {
			return nil, 0, fmt.Errorf("%s: %w", pr.in.Units[u].Name, err)
		}
		var members []hierPosting
		var keys []model.KeyHash
		if h := v.hier; h != nil {
			for i, k := range h.Kind {
				if k == model.HierarchyMember {
					members = append(members, hierPosting{kind: k, sub: h.Sub[i], owner: h.Owner[i]})
					keys = append(keys, h.Key[i])
				}
			}
		}
		if err := v.close(); err != nil {
			return nil, 0, err
		}
		if len(members) == 0 {
			continue
		}
		ex, err := exportsOf(u)
		if err != nil {
			return nil, 0, err
		}
		for j, x := range members {
			e, ok := ex[keys[j]]
			if !ok {
				return nil, 0, fmt.Errorf("%s: its hierarchy rows name member %x, which it does not export", pr.in.Units[u].Name, keys[j][:8])
			}
			if !replacing(e.sub) {
				continue
			}
			nr.why, nr.hidden = model.ReasonInvalid, model.ReasonInvalid
			nr.openHidden(x.owner) // a unit's code the index does not see may declare a class of the linearisation
			base, found := nr.resolve(x.owner, x.owner, x.sub)
			if nr.err != nil {
				return nil, 0, nr.err
			}
			if !found {
				if nr.reason() != model.ReasonInvalid {
					open++
				}
				continue
			}
			p, ok := pr.ux.row(base.id)
			if !ok {
				return nil, 0, fmt.Errorf("%s: member %x replaces a member of unit %s, which is not published", pr.in.Units[u].Name, keys[j][:8], base.id.path)
			}
			bex, err := exportsOf(p)
			if err != nil {
				return nil, 0, err
			}
			be, ok := bex[base.sub]
			if !ok {
				return nil, 0, fmt.Errorf("%s: its hierarchy rows name member %x, which it does not export", pr.in.Units[p].Name, base.sub[:8])
			}
			if !overridable(be) {
				continue // hidden, not replaced
			}
			out[u] = append(out[u], NominalOverride{Member: keys[j], Unit: overrideUnit(base.id), Base: base.sub, Why: nr.reason()})
		}
	}
	return out, open, nil
}

// overrideRows writes the unit's nominal override rows (ParamStep): per member the EdgeTOverrides row to the member
// it replaces, Resolved, Open with the reason when the linearisation that gives it is not all known; a replaced
// member without a body (abstract) is replaced all the same.
func (l *linker) overrideRows(os []NominalOverride) {
	for _, o := range os {
		prov, reason := model.Prov(model.BasisResolved, model.CompletenessExact), model.ReasonInvalid
		if o.Why != model.ReasonInvalid {
			prov, reason = model.Prov(model.BasisResolved, model.CompletenessOpen), o.Why
		}
		l.add(edge{kind: model.EdgeTOverrides, src: model.FullRef{Unit: 0, Key: o.Member}, dst: model.FullRef{Unit: l.unitRow(o.Unit.id()), Key: o.Base},
			prov: prov, reason: reason})
	}
}
