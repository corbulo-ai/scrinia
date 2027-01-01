package gql

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// In a language whose types are compared by their members (TypeScript), an object of a class is handed on as an interface
// that the class names nowhere, whose members may be properties: `interface Creator { create: Service["create"] }`. The graph
// has no edge from the interface to the class then, and a call through it is no caller of the class's method. What it has are the
// members of both: where the class has each that the interface asks for, the call may run the method.

// shape is a type of the program with a property that is called through it: every property it asks for, and by the property
// the reads of it that are called.
type shape struct {
	asks  []string
	calls map[string][]*query.Node
}

// shapedCalls are the reads of a property named member that are called, each through a type of the program whose every property
// class type of has a member for. Only a type that the compiler alone checks (UncheckedType) counts, as in no other language an
// object of a class that does not name the interface comes there.
func (e *Engine) shapedCalls(ctx context.Context, of, member string, tests bool) ([]*query.Node, error) {
	shapes, err := e.shapesOf(ctx, tests)
	if err != nil || len(shapes) == 0 {
		return nil, err
	}
	var has map[string]bool
	var out []*query.Node
	for _, x := range slices.Sorted(maps.Keys(shapes)) {
		s := shapes[x]
		if x == of || len(s.calls[member]) == 0 {
			continue
		}
		if has == nil {
			if has, err = e.membersOf(ctx, of); err != nil || len(has) == 0 {
				return nil, err
			}
		}
		if !slices.ContainsFunc(s.asks, func(m string) bool { return !has[m] }) {
			out = append(out, s.calls[member]...)
		}
	}
	return out, nil
}

// shapesOf are the shapes of the program by the type's name, found once for as long as the graph is held, like memberCalls.
func (e *Engine) shapesOf(ctx context.Context, tests bool) (map[string]*shape, error) {
	s, err := e.rn.rd.Kept(fmt.Sprintf("shapes\x00%t", tests), func() (any, int64, error) { return e.findShapes(ctx, tests) })
	if err != nil {
		return nil, err
	}
	return s.(map[string]*shape), nil
}

// findShapes are the shapesOf, and the bytes they hold. One question finds them: from every read of a declared property that is called to
// the property, the type that has it, and all that the type asks for.
func (e *Engine) findShapes(ctx context.Context, tests bool) (map[string]*shape, int64, error) {
	w := scopeOf(tests).find()
	maps.Copy(w, ofDeclaredType())
	w["ops"] = []string{"FieldRead"}
	hs, _ := w["has"].([]any)
	w["has"] = append(hs, map[string]any{"family": "operand", "adj": "out", "edge": map[string]any{"slot": []int{0}}, "to": map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}}})
	reads, err := findStep([]string{"value"}, w)
	if err != nil {
		return nil, 0, err
	}
	const readsIt, isOf, asksFor = "reads", "is of", "asks for"
	decl := map[string]any{"kinds": []string{"decl"}}
	up, err := queryStep(map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "read", "type", "property"}, "startsAsOne": true, "rules": []any{
		map[string]any{"via": readsIt, "family": "link", "adj": "in", "from": map[string]any{"kinds": []string{"value"}}, "to": decl, "inLanes": []string{"value"}, "lane": "read"},
		map[string]any{"via": isOf, "family": "type-field", "adj": "in", "from": decl, "to": decl, "inLanes": []string{"read"}, "lane": "type"},
		map[string]any{"via": asksFor, "family": "type-field", "adj": "out", "from": decl, "to": decl, "inLanes": []string{"type"}, "lane": "property", "stop": true}},
		"ends": []any{map[string]any{"name": "target", "inLanes": []string{"property"}, "when": decl}}}, nil, true)
	if err != nil {
		return nil, 0, err
	}
	up.Do, up.Args = doFrom, []int{0}
	s, err := e.rn.run(ctx, recipe{reads, up})
	if err != nil {
		return nil, 0, fmt.Errorf("gql: the calls through the properties of a type: %w", err)
	}
	sec := wrap(s)
	called := map[string][]*query.Node{} // by the property's node
	for _, ed := range s.Edges {
		if n := sec.byID[ed.From]; ed.Kind == readsIt && n != nil {
			own := *n // a copy: n is part of the whole answer, which is not kept
			called[ed.To] = append(called[ed.To], &own)
		}
	}
	shapes := map[string]*shape{}
	at := func(id string) *shape {
		x := sec.byID[id].Name
		if shapes[x] == nil {
			shapes[x] = &shape{calls: map[string][]*query.Node{}}
		}
		return shapes[x]
	}
	for _, ed := range s.Edges {
		switch ed.Kind {
		case isOf:
			member := lastOf(sec.byID[ed.From].Name)
			at(ed.To).calls[member] = append(at(ed.To).calls[member], called[ed.From]...)
		case asksFor:
			at(ed.From).asks = append(at(ed.From).asks, lastOf(sec.byID[ed.To].Name))
		}
	}
	held := capacity.MapBytes(len(shapes), capacity.SlotOf[string, *shape]())
	for name, x := range shapes {
		held += sizeOf[shape]() + int64(len(name)) + capacity.MapBytes(len(x.calls), capacity.SlotOf[string, []*query.Node]())
		for _, m := range x.asks {
			held += sizeOf[string]() + int64(len(m))
		}
		for _, reads := range x.calls {
			for _, n := range reads { // a read of a property of several types is counted with each
				held += nodeBytes(n) + pointerBytes
			}
		}
	}
	return shapes, held, nil
}

// membersOf are the names of the functions and fields that type x of the program declares; none where x is no type.
func (e *Engine) membersOf(ctx context.Context, x string) (map[string]bool, error) {
	if ms, ok := e.typeMembers[x]; ok {
		return ms, nil
	}
	ms := map[string]bool{}
	types, err := findStep([]string{"decl"}, when{"name": nameOf("type", "^"+regexp.QuoteMeta(x)+"$")})
	if err != nil {
		return nil, err
	}
	if ts, err := e.found(ctx, recipe{types}); err != nil {
		return nil, fmt.Errorf("gql: the type %s: %w", x, err)
	} else if len(ts) > 0 {
		for kind, of := range map[string]string{"decl": "decl", "callable": "callable"} {
			s, err := findStep([]string{kind}, when{"name": nameOf(of, "^"+regexp.QuoteMeta(x)+`\.[^.]+$`)})
			if err != nil {
				return nil, err
			}
			found, err := e.found(ctx, recipe{s})
			if err != nil {
				return nil, fmt.Errorf("gql: the members of %s: %w", x, err)
			}
			for _, n := range found {
				ms[lastOf(strings.TrimPrefix(n.Name, "node "))] = true
			}
		}
	}
	if e.typeMembers == nil {
		e.typeMembers = map[string]map[string]bool{}
	}
	e.typeMembers[x] = ms
	return ms, nil
}
