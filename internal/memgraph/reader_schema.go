package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Schema is what a written query may name, from the declarations the schema check holds every query to
// (schema.go, held.go): each node kind with the predicate attributes and flags it carries, and each family a rule
// may step with its kind pairs. A family with no declared pair (no pass loads it) is left out: no query may step it.
func (r *reader) Schema() query.Schema {
	var out query.Schema
	for k := KindInvalid + 1; k < kindCount; k++ {
		sk := query.SchemaKind{Name: k.String(), Attributes: []string{}, Flags: []string{}, AnswerLocal: k == KindGroup}
		// each attribute the kind carries, or holds from its owner (owner_attrs.go)
		add := func(name string, carriers, fromOwner kindSet) {
			switch {
			case carriers&kinds(k) != 0:
				sk.Attributes = append(sk.Attributes, name)
			case fromOwner&kinds(k) != 0:
				sk.FromOwner = append(sk.FromOwner, name)
			}
		}
		for name, carriers := range attrKinds {
			add(name, carriers, attrFromOwner[name])
		}
		for _, a := range heldAttrs {
			add(a.Name, a.Carriers, a.FromOwner)
		}
		for of, src := range nameSources {
			c := src.carriers
			if src.also != nil {
				c |= src.also.allCarriers()
			}
			add("name."+of, c, src.fromOwner) // a "name" predicate's of (held_names.go)
		}
		sort.Strings(sk.Attributes)
		sort.Strings(sk.FromOwner)
		for _, f := range flagTable {
			if f.Kinds&kinds(k) != 0 {
				sk.Flags = append(sk.Flags, f.Name)
			}
		}
		out.Kinds = append(out.Kinds, sk)
	}
	for _, f := range Families {
		d := familyDecl(f)
		if len(d.Pairs) == 0 {
			continue
		}
		sf := query.SchemaFamily{Name: FamilyName(f)}
		if d.SlotInAnswer {
			sf.Slot = d.SlotMeans
		}
		for _, p := range d.Pairs {
			sf.Pairs = append(sf.Pairs, [2]string{p[0].String(), p[1].String()})
		}
		out.Families = append(out.Families, sf)
	}
	for k := range breakKinds {
		out.BreakKinds = append(out.BreakKinds, k)
	}
	sort.Strings(out.BreakKinds)
	// a group answer's own families (group.go): a group → each node it groups (any kind), → its key's held node
	// (beside the held member family of value classes: the same edge name, held in no generation)
	member := query.SchemaFamily{Name: query.FamilyMember, AnswerLocal: true}
	for k := KindInvalid + 1; k < kindCount; k++ {
		member.Pairs = append(member.Pairs, [2]string{KindGroup.String(), k.String()})
	}
	keyed := query.SchemaFamily{Name: query.FamilyKeyedBy, AnswerLocal: true}
	for _, k := range []Kind{KindFile, KindUnit, KindCallable} {
		keyed.Pairs = append(keyed.Pairs, [2]string{KindGroup.String(), k.String()})
	}
	out.Families = append(out.Families, member, keyed)
	return out
}
