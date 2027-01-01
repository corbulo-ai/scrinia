package memgraph

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// rawRule is a rule item before decoding, with the scope it decodes in; a field a use's set gave it decodes in the
// scope of the query that wrote the set (set, by field), so a set naming "@barrier" names the using query's def.
type rawRule struct {
	s   scope
	obj map[string]json.RawMessage
	set map[string]scope
}

// expandRules is the list's rule items with every use replaced by the rules it names (except and set applied).
func (s scope) expandRules(items []json.RawMessage) ([]rawRule, error) {
	var out []rawRule
	err := s.each(mustList(items), func(s scope, it json.RawMessage) error {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(it, &m); err != nil {
			return s.errf("a rule object expected: %v", err)
		}
		if _, ok := m["use"]; !ok {
			out = append(out, rawRule{s: s, obj: m})
			return nil
		}
		var u qUse
		if err := strict(it, &u); err != nil {
			return s.errf("use: %v", err)
		}
		list, ls, err := s.useList(u.Use, "rules")
		if err != nil {
			return err
		}
		if len(u.Lanes) > 0 {
			ls.rename = map[string]string{}
			for k, v := range s.rename {
				ls.rename[k] = v
			}
			for k, v := range u.Lanes {
				ls.rename[k] = v
			}
		}
		inner, err := ls.expandRules(list)
		if err != nil {
			return err
		}
		if u.Except != nil {
			for _, f := range u.Except.Families {
				if _, err := famOf(s, f); err != nil {
					return s.errf("use %s except: %v", u.Use, err)
				}
				found := false
				kept := inner[:0:0]
				for _, r := range inner {
					var fam string
					if err := json.Unmarshal(r.obj["family"], &fam); err != nil {
						return r.s.errf("use %s: a rule's family: %v", u.Use, err)
					}
					if fam == f {
						found = true
						continue
					}
					kept = append(kept, r)
				}
				if !found {
					return s.errf("use %s except: family %s matches no rule", u.Use, f)
				}
				inner = kept
			}
		}
		// a rule of a list used with its lanes renamed that names no lanes applies in any lane it is used with: the
		// lanes the use maps (not every lane of the using query)
		mapped, err := json.Marshal(slices.Sorted(maps.Keys(u.Lanes)))
		if err != nil {
			return s.errf("use %s lanes: %v", u.Use, err)
		}
		for i := range inner {
			m := map[string]json.RawMessage{}
			for k, v := range inner[i].obj {
				m[k] = v
			}
			if _, named := m["inLanes"]; len(u.Lanes) > 0 && !named {
				m["inLanes"] = mapped
			}
			set := maps.Clone(inner[i].set)
			if set == nil && len(u.Set) > 0 {
				set = map[string]scope{}
			}
			for k, v := range u.Set {
				m[k] = v
				set[k] = s
			}
			inner[i].obj, inner[i].set = m, set
		}
		out = append(out, inner...)
		return nil
	})
	return out, err
}

func mustList(items []json.RawMessage) json.RawMessage {
	b, err := json.Marshal(items)
	if err != nil {
		return nil
	}
	return b
}

// useList is the list a use names: "<def>", "<file>/<def>", or "<query>/rules|ends|breaks" (a query's own list).
func (s scope) useList(name, what string) ([]json.RawMessage, scope, error) {
	if i := strings.IndexByte(name, '/'); i >= 0 {
		f, ok := s.d.qs.files[name[:i]]
		if !ok {
			return nil, s, s.errf("use %s: no query file %s.json", name, name[:i])
		}
		if name[i+1:] == what {
			ls := s
			ls.defs = f
			switch what {
			case "rules":
				return f.Rules, ls, nil
			case "ends":
				return f.Ends, ls, nil
			default:
				return f.Breaks, ls, nil
			}
		}
	}
	v, rs, err := s.ref("@" + name)
	if err != nil {
		return nil, s, err
	}
	var list []json.RawMessage
	if err := json.Unmarshal(v, &list); err != nil {
		return nil, s, s.errf("use %s: not a list: %v", name, err)
	}
	rs.lanes, rs.rename = s.lanes, s.rename
	return list, rs, nil
}

func (s scope) rules(items []json.RawMessage) ([]Rule, error) {
	raws, err := s.expandRules(items)
	if err != nil {
		return nil, err
	}
	out := make([]Rule, 0, len(raws))
	for _, r := range raws {
		b, err := json.Marshal(r.obj)
		if err != nil {
			return nil, err
		}
		ru, err := r.s.rule(b, r.set)
		if err != nil {
			return nil, err
		}
		out = append(out, ru)
	}
	return out, nil
}

func (s scope) rule(raw json.RawMessage, set map[string]scope) (Rule, error) {
	var r Rule
	var q qRule
	if err := strict(raw, &q); err != nil {
		return r, s.errf("rule: %v", err)
	}
	// in is the scope field decodes in: the using query's for a field its set gave
	in := func(field string) scope {
		if fs, ok := set[field]; ok {
			return fs
		}
		return s
	}
	if q.Via == "" {
		return r, s.errf("rule: via is required")
	}
	var err error
	r.Via = q.Via
	if r.Fam, err = famOf(s, q.Family); err != nil {
		return r, s.errf("rule %q: %v", q.Via, err)
	}
	if r.Adj, err = adjOf(s, q.Adj); err != nil {
		return r, s.errf("rule %q: %v", q.Via, err)
	}
	if r.From, err = in("from").pred(q.From); err != nil {
		return r, err
	}
	if r.Edge, err = in("edge").edge(q.Edge, r.Fam); err != nil {
		return r, err
	}
	if r.To, err = in("to").pred(q.To); err != nil {
		return r, err
	}
	switch q.Label {
	case "":
	case "push":
		r.Label = Push
	case "pop":
		r.Label = Pop
	default:
		return r, s.errf("rule %q: label %q is not push or pop", q.Via, q.Label)
	}
	if q.Through != nil {
		// a step through a hub binds a call: its site is on the call's side of the hub (Rule.Through)
		if r.Label == Plain || q.Stop || q.Carry || q.Object != "" {
			return r, s.errf("rule %q: a rule through a hub is a push or a pop, and neither stops, carries a read nor tests an object", q.Via)
		}
		h := &Hop{}
		if h.Fam, err = famOf(s, q.Through.Family); err != nil {
			return r, s.errf("rule %q through: %v", q.Via, err)
		}
		if h.Adj, err = adjOf(s, q.Through.Adj); err != nil {
			return r, s.errf("rule %q through: %v", q.Via, err)
		}
		if h.Edge, err = in("through").edge(q.Through.Edge, h.Fam); err != nil {
			return r, err
		}
		if h.As, err = famOf(s, q.Through.As); err != nil {
			return r, s.errf("rule %q through as: %v", q.Via, err)
		}
		if h.Edge.Narrow != nil || r.Edge.Narrow != nil {
			return r, s.errf("rule %q: a rule through a hub narrows no edge by a sub-query", q.Via)
		}
		r.Through = h
	}
	r.Stop, r.Carry, r.Aside = q.Stop, q.Carry, q.Aside
	if q.Break != nil {
		if q.Break.Kind == "" {
			return r, s.errf("rule %q break: kind is required", q.Via)
		}
		r.Break = &ArrivalBreak{Kind: q.Break.Kind, Detail: q.Break.Detail}
		if q.Break.Reason != "" {
			why, ok := reasonVocab()[q.Break.Reason]
			if !ok {
				return r, s.errf("rule %q break: unknown reason %q", q.Via, q.Break.Reason)
			}
			r.Break.Reason = why
		}
	}
	if r.Object, err = objectCheckOf(q.Object, r.Fam, r.Adj); err != nil {
		return r, s.errf("rule %q: %v", q.Via, err)
	}
	if r.Member, err = memberStepOf(q.Member); err != nil {
		return r, s.errf("rule %q: %v", q.Via, err)
	}
	if r.Member != MemberNone && r.Stop {
		return r, s.errf("rule %q: a stop rule names no member step: the node it reaches is not followed", q.Via)
	}
	if r.Pathed = q.Pathed; r.Pathed && r.Member == MemberNone {
		return r, s.errf("rule %q: a pathed rule names a member step: a step forgetting the path tests none", q.Via)
	}
	if r.InLanes, err = in("inLanes").laneList(q.InLanes); err != nil {
		return r, err
	}
	if r.Context, err = s.callContext(q.Context); err != nil {
		return r, err
	}
	if q.Lane != "" {
		if r.Lane, err = in("lane").lane(q.Lane); err != nil {
			return r, err
		}
		r.SetsLane = true
	}
	return r, nil
}

// items expands a list of ends or breaks: items, "@def" references and {"use": list} forms.
func (s scope) items(items []json.RawMessage, what string, fn func(scope, json.RawMessage) error) error {
	return s.each(mustList(items), func(s scope, it json.RawMessage) error {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(it, &m); err == nil {
			if _, ok := m["use"]; ok {
				var u qUse
				if err := strict(it, &u); err != nil {
					return s.errf("use: %v", err)
				}
				if u.Except != nil || len(u.Set) > 0 {
					return s.errf("use %s: except and set apply to rule lists only", u.Use)
				}
				list, ls, err := s.useList(u.Use, what)
				if err != nil {
					return err
				}
				if len(u.Lanes) == 0 {
					return ls.items(list, what, fn)
				}
				// renamed lanes, as a rule list's use: an item naming no lanes holds in the lanes the use maps
				ls.rename = maps.Clone(s.rename)
				if ls.rename == nil {
					ls.rename = map[string]string{}
				}
				maps.Copy(ls.rename, u.Lanes)
				mapped, err := json.Marshal(slices.Sorted(maps.Keys(u.Lanes)))
				if err != nil {
					return s.errf("use %s lanes: %v", u.Use, err)
				}
				return ls.items(list, what, func(is scope, it json.RawMessage) error {
					var m map[string]json.RawMessage
					if err := json.Unmarshal(it, &m); err != nil {
						return is.errf("an item object expected: %v", err)
					}
					if _, named := m["inLanes"]; !named {
						m["inLanes"] = mapped
						b, err := json.Marshal(m)
						if err != nil {
							return is.errf("use %s lanes: %v", u.Use, err)
						}
						it = b
					}
					return fn(is, it)
				})
			}
		}
		return fn(s, it)
	})
}

func (s scope) end(raw json.RawMessage) (EndRule, error) {
	var e EndRule
	var q qEnd
	if err := strict(raw, &q); err != nil {
		return e, s.errf("end: %v", err)
	}
	if q.Name == "" {
		return e, s.errf("end: name is required")
	}
	var err error
	e.EntryLibrary, e.LibraryInput = q.EntryLibrary, q.LibraryInput
	e.Name, e.Alone, e.Past, e.EntryMade, e.Whole, e.UnlessBuilt, e.MemberZero, e.Reference = q.Name, q.Alone, q.Past, q.EntryMade, q.Whole, q.UnlessBuilt, q.MemberZero, q.Reference
	if e.When, err = s.pred(q.When); err != nil {
		return e, err
	}
	for _, k := range slices.Sorted(maps.Keys(q.States)) {
		e.States = append(e.States, query.Attr{Name: k, Value: q.States[k]})
	}
	for _, as := range slices.Sorted(maps.Keys(q.Carry)) {
		h := heldAttrs[q.Carry[as]]
		listed := false
		for _, ap := range e.When.Attrs {
			listed = listed || ap.Attr == h
		}
		if h == nil || h.Vocab == nil || !listed {
			return e, s.errf("end %s: carry %s: %q is no enum held attribute its when lists", q.Name, as, q.Carry[as])
		}
		e.Carry = append(e.Carry, EndCarry{As: as, Held: h})
	}
	if e.InLanes, err = s.laneList(q.InLanes); err != nil {
		return e, err
	}
	e.Context, err = s.callContext(q.Context)
	return e, err
}

func (s scope) brk(raw json.RawMessage) (BreakRule, error) {
	var b BreakRule
	var q qBreak
	if err := strict(raw, &q); err != nil {
		return b, s.errf("break: %v", err)
	}
	if q.Kind == "" {
		return b, s.errf("break: kind is required")
	}
	b.Kind, b.Detail = q.Kind, q.Detail
	if q.Reason != "" {
		r, ok := reasonVocab()[q.Reason]
		if !ok {
			return b, s.errf("break %s: unknown reason %q", q.Kind, q.Reason)
		}
		b.Reason = r
	}
	b.FromNode, b.FromEdge, b.FromEntry, b.FromFar, b.FromAbsent, b.Alone, b.Below, b.NoRead = q.FromNode, q.FromEdge,
		q.FromEntry, q.FromFar, q.FromAbsent, q.Alone, q.Below, q.NoRead
	b.CleanupOpen, b.UnlessStoredCallers, b.UnlessHeldCell = q.CleanupOpen, q.UnlessStoredCallers, q.UnlessHeldCell
	if q.FromAttr != "" {
		if b.FromAttr = heldAttrs[q.FromAttr]; b.FromAttr == nil {
			return b, s.errf("break %s: fromAttr: %q is no held attribute", q.Kind, q.FromAttr)
		}
	}
	var err error
	if b.CellEntry, err = cellEntryCheckOf(q.CellEntry); err != nil {
		return b, s.errf("break %s: %v", q.Kind, err)
	}
	switch q.Far {
	case "":
	case "none_stored":
		b.NoneStored = true
	default:
		return b, s.errf("break %s: far %q is not none_stored (a far side with candidates states them)", q.Kind, q.Far)
	}
	if b.When, err = s.pred(q.When); err != nil {
		return b, err
	}
	if b.FarKey, err = s.farKey(q.Kind, q.FarKey); err != nil {
		return b, err
	}
	if b.InLanes, err = s.laneList(q.InLanes); err != nil {
		return b, err
	}
	if b.Context, err = s.callContext(q.Context); err != nil {
		return b, err
	}
	b.Candidates, err = s.steps(q.Candidates)
	return b, err
}
