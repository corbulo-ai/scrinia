package link

import (
	"context"
	"errors"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// classResolver finds the method an exact instance of a class runs for a member name, as a typed call of it finds
// it: a class of a type surface by its method set (link's RepoTypes and RepoMethods), a nominal class
// (model.DeclNominal: Python's) by its linearisation, the first class of it declaring a method of the name, each
// read over the units the class's unit touches as its own link unit reads them; a library class's method by the
// symbol a typed call of it names.
type classResolver struct {
	ctx     context.Context
	in      Input
	scans   []run.Result
	mods    *modules
	parts   *partReader
	lookups map[int]*lookup // per declaring unit, the lookup over its touched units
	exports map[int]map[model.KeyHash]int
	opened  []*touched
	work    int64 // the hierarchy rows read
}

func newClassResolver(ctx context.Context, in Input, scans []run.Result, m *Merged) (*classResolver, error) {
	mods, err := newModules(in.Units, in.FileModules)
	if err != nil {
		return nil, err
	}
	return &classResolver{ctx: ctx, in: in, scans: scans, mods: mods, parts: newPartReader(ctx, in.Reader, m),
		lookups: map[int]*lookup{}, exports: map[int]map[model.KeyHash]int{}}, nil
}

func (r *classResolver) close() error {
	var errs []error
	for _, t := range r.opened {
		errs = append(errs, t.close())
	}
	return errors.Join(append(errs, r.parts.close())...)
}

// lookupOf is the lookup over the units unit u touches (its own link unit's record), built on first need, and its
// export rows by key; nil when its scan failed.
func (r *classResolver) lookupOf(u int) (*lookup, map[model.KeyHash]int, error) {
	if lk, ok := r.lookups[u]; ok {
		return lk, r.exports[u], nil
	}
	if r.scans[u].State == run.StateFailed {
		r.lookups[u] = nil
		return nil, nil, nil
	}
	t, err := touchedOf(r.ctx, r.in.Reader, r.in.Units, r.scans, r.mods.units, u, true, r.in.Catalog)
	if err != nil {
		return nil, nil, err
	}
	r.opened = append(r.opened, t)
	byFile := make([]bool, len(t.index))
	for k, x := range t.index {
		byFile[k] = r.mods.byFile[x]
	}
	rec, err := newRecord(t.units, t.scans, byFile)
	if err != nil {
		return nil, nil, err
	}
	lk := newLookup(rec)
	ex := map[model.KeyHash]int{}
	for i, k := range rec.Exports.Key {
		if _, dup := ex[k]; !dup {
			ex[k] = i
		}
	}
	r.lookups[u], r.exports[u] = lk, ex
	return lk, ex, nil
}

// methods are the methods instances of classes run for member name, one per class; why is the reason the call is
// not narrowed when one class's is not established (no declaration of the class, no one method of the name, a field
// of the name an instance's own value shadows, a method replaced at run time, a hierarchy not all known).
func (r *classResolver) methods(classes []classRef, name string) ([]NarrowedTarget, string, error) {
	var out []NarrowedTarget
	for _, c := range classes {
		if !c.Repo {
			out = append(out, NarrowedTarget{Pkg: c.Pkg, Recv: c.Name, Name: name})
			continue
		}
		us := r.mods.units[c.Pkg]
		if len(us) != 1 {
			return nil, "class of no one unit", nil
		}
		lk, ex, err := r.lookupOf(us[0])
		if err != nil {
			return nil, "", err
		}
		if lk == nil {
			return nil, "class unit not scanned", nil
		}
		var key model.KeyHash
		var why string
		if t, ok := lk.typ(c.Pkg, c.Name); ok {
			key, why = surfaceMethod(lk, t, name)
		} else {
			key, why = r.nominalMethod(lk, ex, c, name)
		}
		if why != "" {
			return nil, why, nil
		}
		rec := lk.r
		row, ok := ex[key]
		if !ok || rec.Exports.Kind[row] != model.DeclCallable || model.CallableKind(rec.Exports.Sub[row]) != model.CallableMethod ||
			rec.Exports.Flags[row]&(model.ExportNoBody|model.ExportUnlinked) != 0 {
			return nil, "method with no body of its own", nil
		}
		for _, f := range lk.resolve(nil, sym{kind: model.SymField, pkg: c.Pkg, recv: c.Name, name: name}) {
			if f.repo && rec.Exports.Kind[f.row] == model.DeclField {
				return nil, "an instance field of the name", nil
			}
		}
		rows, absent, err := r.parts.hierarchyRows(key)
		if err != nil {
			return nil, "", err
		}
		if absent != model.ReasonInvalid {
			return nil, "hierarchy part absent", nil
		}
		for _, h := range rows {
			if h.kind == model.HierarchyComputed {
				return nil, "method replaced at run time", nil
			}
		}
		out = append(out, NarrowedTarget{Pkg: lk.str(rec.Exports.Path[row]), Recv: lk.str(rec.Exports.Recv[row]), Name: lk.str(rec.Exports.Name[row]),
			Ord: rec.Exports.Ord[row], Repo: true, Key: key})
	}
	return out, "", nil
}

// surfaceMethod is the key of the one method of name type row t's method set holds.
func surfaceMethod(lk *lookup, t int, name string) (key model.KeyHash, why string) {
	rec := lk.r
	found := 0
	for m := rec.Types.MethFirst[t]; m < rec.Types.MethFirst[t]+rec.Types.MethCount[t]; m++ {
		if lk.str(rec.Methods.Method[m]) == name {
			key, found = rec.Methods.Key[m], found+1
		}
	}
	if found != 1 {
		return key, "no one method of the name"
	}
	return key, ""
}

// nominalMethod is the key of the method of name an exact instance of nominal class c runs: the one method of the
// name the first class of c's linearisation declaring one declares (nominalReader.linearise, C3 over the hierarchy
// rows). A linearisation not all known (a base whose own bases are not known: a library's, a computed one; a
// hierarchy part absent; code the index does not see) leaves it unknown: a class it does not name may come first.
func (r *classResolver) nominalMethod(lk *lookup, ex map[model.KeyHash]int, c classRef, name string) (key model.KeyHash, why string) {
	rec := lk.r
	var cls model.KeyHash
	found := false
	for _, t := range lk.resolve(nil, sym{kind: model.SymType, pkg: c.Pkg, name: c.Name}) {
		if t.repo && rec.Exports.Kind[t.row] == model.DeclTypeDecl && rec.Exports.Flags[t.row]&model.ExportNominal != 0 {
			cls, found = t.key, true
		}
	}
	if !found {
		return cls, "class with no declaration"
	}
	nr := &nominalReader{pr: r.parts, work: &r.work, rows: map[model.KeyHash][]hierPosting{}, lins: map[model.KeyHash][]model.KeyHash{},
		linWhy: map[model.KeyHash]model.Reason{}, langs: r.mods.langs}
	nr.openHidden(cls) // a unit's code the index does not see may declare a class of the linearisation
	lin := nr.linearise(cls)
	if nr.err != nil || nr.reason() != model.ReasonInvalid {
		return cls, "class hierarchy not all known"
	}
	for _, y := range lin {
		row, ok := ex[y]
		if !ok {
			return cls, "class hierarchy not all known"
		}
		var ms []target
		for _, t := range lk.resolve(nil, sym{kind: model.SymMethod, pkg: lk.str(rec.Exports.Path[row]),
			recv: joinOwner(lk.str(rec.Exports.Recv[row]), lk.str(rec.Exports.Name[row])), name: name}) {
			if t.repo {
				ms = append(ms, t)
			}
		}
		switch len(ms) {
		case 0:
			continue
		case 1:
			return ms[0].key, ""
		default:
			return cls, "no one method of the name"
		}
	}
	return cls, "no one method of the name"
}
