package gql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// addUnseen adds to the answer o of a list asked with arguments a the gaps of the functions of name it cannot list.
func (e *Engine) addUnseen(ctx context.Context, o *obj, a map[string]any, sc scope, name string) error {
	gaps, err := e.unseenGaps(ctx, a, sc, name, nil)
	if err == nil && len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return err
}

// unseenOwner is addUnseen of a list of what stands in the functions a names as owner; with none it adds nothing.
func (e *Engine) unseenOwner(ctx context.Context, o *obj, a map[string]any, sc scope) error {
	if name := strArg(a, "owner"); name != "" {
		return e.addUnseen(ctx, o, a, sc, name)
	}
	return nil
}

// unseenGaps are the gaps of a list of the functions code outside can call, or of a list asked with a function's name
// (of the functions, or of what stands in them): per type, one for each base that is
// no code of the repository's own and gives the type such functions (query.Reader UnseenMembers), where the generation does
// not record them, naming the base alone. The arguments that say where a function is (in, unit: where the type is that has
// it) and name, what it is named, hold for a gap too; of
// every other one (what a function calls, reads, is named by) it is not known whether the function passes it, so the gap
// stays. A function is the type's and its base's: a name that says either means it. A member the graph holds in a library's copy is listed, and no gap, where the list is of every class of code
// (tests); nor is one that listed has, where the question selects that list (nil: a list that names none beside its rows).
func (e *Engine) unseenGaps(ctx context.Context, a map[string]any, sc scope, name string, listed *inheritedList) ([]*obj, error) {
	types, err := e.rn.rd.UnseenMembers(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the functions types have from bases outside the repository's own code: %w", err)
	}
	named, err := regexp.Compile(nameRegex(name))
	if err != nil {
		return nil, fmt.Errorf("gql: the name asked: %w", err)
	}
	// a function's name the name asked can mean, for a base whose functions are not known
	text, _ := askedName(name)
	_, member, _ := memberOf(text)
	some := strings.ReplaceAll(member, "*", "x")
	var out []*obj
	for _, t := range types {
		if !sc.all && t.Class != "Source" && !slices.Contains(sc.place, t.Class) || !strings.HasPrefix(t.Path, strArg(a, "in")) {
			continue
		}
		if l := strArg(a, "language"); l != "" && l != t.Language {
			continue
		}
		if u := strArg(a, "unit"); u != "" && u != t.Unit {
			continue
		}
		place := fmt.Sprintf("%s:%d", t.Path, t.Line)
		type from struct {
			base, pkg, reason, library string
			held                       bool
			inherited                  bool // in the list beside the rows, which the question does not select
		}
		var bases []from
		names := map[from][]string{}
		for _, m := range t.Members {
			// a library's copy: its functions are listed, where neither in: nor unit: keeps them out
			if m.Held && (sc.all || !t.NotRecorded && strArg(a, "in") == "" && strArg(a, "unit") == "") {
				continue
			}
			short, _, _ := strings.Cut(m.Name, "(")
			if m.Name == "" {
				short = some
			}
			if name != "" && !named.MatchString(m.Package+"."+m.Base+"."+short) && !named.MatchString(t.Path+"."+t.Name+"."+short) {
				continue
			}
			in, known := listed.take(e, &t, &m)
			if known && (!in || listed.asked) {
				continue
			}
			b := from{m.Base, m.Package, m.Reason, m.Library, m.Held, in}
			if !slices.Contains(bases, b) {
				bases = append(bases, b)
			}
			if m.Name != "" {
				names[b] = append(names[b], m.Name)
			}
		}
		for _, b := range bases {
			base := b.base
			if b.pkg != "" {
				base += " of " + b.pkg
			}
			g := newObj("Gap")
			g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "absent", b.reason, place, t.Type
			ns, in := strings.Join(names[b], ", "), ""
			if b.library != "" {
				in = " (the library " + b.library + ")"
			}
			switch {
			case t.NotRecorded:
				g.vals["kind"] = "not_modelled"
				g.vals["read"] = fmt.Sprintf("%s inherits %s: the generation does not record which functions it has from it", t.Name, base)
			case b.held:
				g.vals["read"] = fmt.Sprintf("%s also has %s from %s, the checkout's copy of a library: functions(entry: Exported) without in: and unit: lists them", t.Name, ns, base)
			case b.inherited:
				g.vals["read"] = fmt.Sprintf("%s also has %s from %s%s: %s", t.Name, ns, base, in, inheritedNotAsked(len(names[b])))
			case ns != "" && b.reason == "LibraryBodyNotImported":
				g.vals["read"] = fmt.Sprintf("%s also has %s from %s%s: what they do, and what guards them, is in the library's source and not in the graph", t.Name, ns, base, in)
			case ns != "":
				g.vals["read"] = fmt.Sprintf("%s also has %s from %s, whose source is not held%s: what they do, and what guards them, is read there", t.Name, ns, base, in)
			default:
				g.vals["read"] = fmt.Sprintf("%s inherits %s, which was not found%s: the functions it has from it are not known", t.Name, base, in)
			}
			out = append(out, g)
		}
	}
	return out, nil
}
