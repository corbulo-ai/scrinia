package memgraph

import (
	"encoding/json"
	"slices"
)

// applySet applies a query's set entries to the rules it extends: each names rules by via and drops them, or sets their stop, their
// call context, or both. An entry that sets nothing, or names no rule, is an error.
func (s scope) applySet(desc *Desc, set []qSet) error {
	for _, st := range set {
		if st.Where.Via == "" || st.Stop == nil && st.Context == nil && !st.Drop {
			return s.errf("set: needs where.via and the field it sets (stop, context, drop)")
		}
		var cc CallContext
		if st.Context != nil {
			var err error
			if cc, err = s.callContext(*st.Context); err != nil {
				return err
			}
		}
		if st.Drop {
			if st.Stop != nil || st.Context != nil {
				return s.errf("set: a dropped rule (%s) takes no other field", st.Where.Via)
			}
			kept := slices.DeleteFunc(slices.Clone(desc.Rules), func(r Rule) bool { return r.Via == st.Where.Via })
			if len(kept) == len(desc.Rules) {
				return s.errf("set: where via %q matches no rule", st.Where.Via)
			}
			desc.Rules = kept
			continue
		}
		found := false
		for i := range desc.Rules {
			if desc.Rules[i].Via == st.Where.Via {
				if st.Stop != nil {
					desc.Rules[i].Stop = *st.Stop
				}
				if st.Context != nil {
					desc.Rules[i].Context = cc
				}
				found = true
			}
		}
		if !found {
			return s.errf("set: where via %q matches no rule", st.Where.Via)
		}
	}
	return nil
}

// settle keeps the ends and breaks desc extends from the values with an edge of one of the shapes raw states (Settled).
func (s scope) settle(desc *Desc, raw json.RawMessage) error {
	has, err := s.hasList(raw)
	if err != nil || len(has) == 0 {
		return err
	}
	but := func(p *NodePred) {
		if ks, _ := predKinds(p); ks&kinds(KindValue) != 0 { // one of another kind of node says nothing of a value
			p.HasNot = slices.Concat(p.HasNot, has)
		}
	}
	desc.Ends, desc.Breaks = slices.Clone(desc.Ends), slices.Clone(desc.Breaks)
	for i := range desc.Ends {
		but(&desc.Ends[i].When)
	}
	for i := range desc.Breaks {
		but(&desc.Breaks[i].When)
	}
	return nil
}
