package gql

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Found is an entry of the schema whose name or description holds what was searched.
type Found struct {
	Name string // "Op.then", "Op.then(same:)", "EventKind.LockAcquire", "HeldLock"
	Type string // of a field or an argument
	Text string // its description
}

// SearchSchema are the types, fields, arguments and values of the schema that hold every one of words in their name or description,
// without regard to case; those named by one come first, then
// those whose name holds one.
func SearchSchema(words ...string) ([]Found, error) {
	schema, err := loadSchema()
	if err != nil {
		return nil, fmt.Errorf("reading the schema: %w", err)
	}
	var exact, named, told []Found
	add := func(name, typ, text string) {
		n, t := strings.ToLower(name), strings.ToLower(text)
		own := strings.TrimSuffix(n[strings.LastIndexAny(n, ".(")+1:], ":)")
		is, inName := false, false
		for _, w := range words {
			w = strings.ToLower(w)
			if !strings.Contains(n, w) && !strings.Contains(t, w) {
				return
			}
			is, inName = is || own == w, inName || strings.Contains(own, w)
		}
		f := Found{Name: name, Type: typ, Text: strings.Join(strings.Fields(text), " ")}
		switch {
		case is:
			exact = append(exact, f)
		case inName:
			named = append(named, f)
		default:
			told = append(told, f)
		}
	}
	var defs []*ast.Definition
	for _, d := range schema.Types {
		if !d.BuiltIn && !strings.HasPrefix(d.Name, "__") {
			defs = append(defs, d)
		}
	}
	slices.SortFunc(defs, func(a, b *ast.Definition) int { return strings.Compare(a.Name, b.Name) })
	for _, d := range defs {
		add(d.Name, "", d.Description)
		for _, f := range d.Fields {
			if strings.HasPrefix(f.Name, "__") {
				continue
			}
			add(d.Name+"."+f.Name, f.Type.String(), f.Description)
			for _, a := range f.Arguments {
				add(d.Name+"."+f.Name+"("+a.Name+":)", a.Type.String(), a.Description)
			}
		}
		for _, v := range d.EnumValues {
			add(d.Name+"."+v.Name, "", v.Description)
		}
	}
	return slices.Concat(exact, named, told), nil
}
