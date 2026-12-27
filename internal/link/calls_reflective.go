package link

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// escapesKey is what a calls unit's key holds of its accessor group's result: the address of the type escapes it
// reads, or that the group failed.
func escapesKey(r run.Result) []byte {
	if r.State == run.StateFailed {
		return []byte("accessors failed " + r.Err.Reason.String())
	}
	o, err := readAccessors(r.Output)
	if err != nil {
		return []byte("accessors unreadable")
	}
	return append([]byte("escapes "), o.Escapes[:]...)
}

// librarySelections are what of the whole repository opens the caller sets of methods no stored row names a call
// of (reflectiveMethods):
//
//   - selects: some unit names a library callee whose rule selects a method of its receiver value's dynamic type by
//     reflection (catalog.Summary.SelectsMethods: reflect.Value's Method and MethodByName);
//
//   - callbacks: the methods, by name, a rule-stated callback calls on an operand whose dynamic type its call site
//     does not know (an Open OpenDispatch callback row: fmt's String on an any operand, callbackMethod), so the
//     library may call that method of any type whose values are boxed into an interface.
//
//   - filters: the reflective method filters of the catalogued registrations some unit names (catalog.MethodFilter
//     Reflective: testify's suite.Run, net/rpc's Register, Temporal's RegisterActivity): a registration the
//     repository never calls registers nothing, so its filter opens no method.
//
// All are read from each link unit's output (its catalogue lookups, its callback rows). A unit whose link failed
// may name any of them: what it names is not known, so selects holds, every method a catalogued callback names is
// in callbacks and every catalogued reflective filter is in filters.
type librarySelections struct {
	selects   bool
	callbacks map[string]bool
	filters   []catalog.MethodFilter // in catalogue order, each once
}

// key is what a calls unit's key holds of s.
func (s librarySelections) key() []byte {
	names := make([]string, 0, len(s.callbacks))
	for n := range s.callbacks {
		names = append(names, n)
	}
	sort.Strings(names)
	return []byte(fmt.Sprintf("selects %t callbacks %q filters %+v", s.selects, names, s.filters))
}

// selectionsOf reads the repository's librarySelections from its link units' outputs.
func selectionsOf(ctx context.Context, in Input, links []run.Result) (librarySelections, error) {
	out := librarySelections{callbacks: map[string]bool{}}
	keys := map[model.KeyHash]bool{}
	var catalogued []string                 // every method a catalogued callback names
	filterKeys := map[model.KeyHash][]int{} // a registration callee's key → its reflective filters, by index in filters
	var filters []catalog.MethodFilter      // every catalogued reflective filter, once, in catalogue order
	named := map[int]bool{}                 // the filters some unit's registration names
	if in.Catalog != nil {
		for _, p := range in.Catalog.Packages() {
			for i := range p.Entries {
				for _, w := range p.Entries[i].Wiring {
					if w.Kind == catalog.WireRegister && w.Methods != nil && w.Methods.Reflective() {
						j := slices.IndexFunc(filters, func(f catalog.MethodFilter) bool { return reflect.DeepEqual(f, *w.Methods) })
						if j < 0 {
							j = len(filters)
							filters = append(filters, *w.Methods)
						}
						k := catalog.Key(p.Entries[i].Callee.String())
						filterKeys[k] = append(filterKeys[k], j)
					}
				}
				s := p.Entries[i].Summary
				if s == nil {
					continue
				}
				if s.SelectsMethods {
					keys[catalog.Key(p.Entries[i].Callee.String())] = true
				}
				for _, cb := range s.Callbacks {
					if cb.Method != nil {
						catalogued = append(catalogued, cb.Method.Name)
					}
				}
			}
		}
	}
	for i := range links {
		if links[i].State == run.StateFailed {
			out.selects = out.selects || len(keys) > 0
			for _, n := range catalogued {
				out.callbacks[n] = true
			}
			for j := range filters {
				named[j] = true
			}
			continue
		}
		v, err := openLink(ctx, in.Reader, links[i].Output)
		if err != nil {
			return librarySelections{}, err
		}
		o := v.tables
		for _, k := range o.Lookups.Key {
			out.selects = out.selects || keys[k]
			for _, j := range filterKeys[k] {
				named[j] = true
			}
		}
		names := map[[2]any]string{}
		for j := range o.Names.Key {
			names[[2]any{o.Names.Unit[j], o.Names.Key[j]}] = optAt(&o.Strings, o.Names.Name[j])
		}
		c := &o.Calls
		for j, k := range c.Kind {
			if k == model.EdgeKCallback && c.Reason[j] == model.ReasonOpenDispatch {
				if n := names[[2]any{c.Dst[j].Unit, c.Dst[j].Key}]; n != "" {
					out.callbacks[n] = true
				}
			}
		}
		if err := v.close(); err != nil {
			return librarySelections{}, err
		}
	}
	for j := range filters {
		if named[j] {
			out.filters = append(out.filters, filters[j])
		}
	}
	return out, nil
}

// reflectiveMethods opens the caller sets of the unit's methods a library could run on a value whose type no call
// site fixes (audit C05-F6, C08-F5), of a type reflection reaches (a value of it is boxed into an
// interface: its accessor group's type escapes):
//   - a registration's operand of an interface type (testify's suite.Run(t, s) with s a suite.TestingSuite) runs the
//     methods the reflective filter of a registration the repository names (ls.filters) selects (a Test prefix,
//     net/rpc's shape, Temporal's exported methods), of whatever value it holds;
//   - when ls.selects (the repository names reflect.Value's Method or MethodByName), any exported method can be the
//     one a reflective lookup gives and its Call runs;
//   - a method ls.callbacks names: a library callback on an operand of unknown dynamic type calls it (OpenDispatch).
//
// Which value it is only the value's flow decides, at query time. No stored row names those calls, so
// such a method has no complete caller set: Open, Reflection (OpenDispatch for a callback alone). When the accessor
// group failed, which types escape is not known: every such method is Open, InternalFailure; so is a method of a
// type the escape table marks Failed (how a container holding it is reached is unknown).
func (uc *unitCalls) reflectiveMethods(ctx context.Context, in Input, scan []byte, ls librarySelections, escapes run.Result) error {
	filters := ls.filters
	if len(filters) == 0 && !ls.selects && len(ls.callbacks) == 0 {
		return nil
	}
	var reached map[model.KeyHash]bool // nil: every type may be reached
	failed := map[model.KeyHash]bool{}
	if escapes.State != run.StateFailed {
		te, err := readEscapes(ctx, in.Reader, escapes.Output)
		if err != nil {
			return err
		}
		reached = map[model.KeyHash]bool{}
		for k, key := range te.Key {
			if te.Reflection[k] != 0 || te.Failed[k] != 0 {
				reached[key] = true
			}
			if te.Failed[k] != 0 {
				failed[key] = true
			}
		}
	}
	return withScan(ctx, in.Reader, scan, func(sc *model.LinkScan) error {
		str := func(x model.StrIx) string { return sc.Strings.At(x) }
		own := map[[2]string]model.KeyHash{} // the unit's methods by (receiver, name)
		for r, k := range sc.Exports.Key {
			if sc.Exports.Kind[r] == model.DeclCallable && sc.Exports.Recv[r] != model.NoStr {
				own[[2]string{str(sc.Exports.Recv[r]), str(sc.Exports.Name[r])}] = k
			}
		}
		ms := &sc.Methods
		for t := range ms.Pkg {
			if ms.Flags[t]&model.SurfaceInterface != 0 || reached != nil && !reached[ms.Decl[t]] {
				continue
			}
			for _, span := range [][2]uint32{{ms.ValueFirst[t], ms.ValueCount[t]}, {ms.PtrFirst[t], ms.PtrCount[t]}} {
				for j := span[0]; j < span[0]+span[1]; j++ {
					name := str(ms.DeclName[j])
					sel := ls.selects && exported(name)
					for _, f := range filters {
						sel = sel || selected(f, name, ms.Shape[j])
					}
					reason := model.ReasonReflection
					if !sel && ls.callbacks[name] {
						sel, reason = true, model.ReasonOpenDispatch
					}
					if reached == nil || failed[ms.Decl[t]] {
						reason = model.ReasonInternalFailure
					}
					if !sel {
						continue
					}
					if k, ok := own[[2]string{str(ms.DeclRecv[j]), name}]; ok {
						if i, ok := uc.at[k]; ok {
							uc.mark(i, reason)
						}
					}
				}
			}
		}
		return nil
	})
}
