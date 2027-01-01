package verification

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"
)

// namedDocument asks what stands at a place.
//
//go:embed named.graphql
var namedDocument string

// nameAll gives each candidate that the graph has no name for the best that its place has: what is handed over there and
// to whom, else the function it is in.
func (r *KindRead) nameAll(ctx context.Context, s *shared, asker func(kind string) (Ask, error)) error {
	var ask Ask
	for _, c := range r.Candidates {
		f, err := fileOf(map[string]any{fileMember: map[string]any(s.files[pathOf(c.Place)])})
		if err != nil {
			return err
		}
		if c.Name != "" || f.Language.or("") == "" {
			continue // a place in a file of settings has no code
		}
		if ask == nil {
			if ask, err = asker(r.Name); err != nil {
				return err
			}
		}
		var maker FunctionAt
		if c.Name, maker, err = standsAt(ctx, ask, c.Place); err != nil {
			return err
		}
		if maker.Place != "" && len(c.Functions) == 0 {
			c.Functions = []FunctionAt{maker}
		}
	}
	return nil
}

func standsAt(ctx context.Context, ask Ask, place string) (name string, maker FunctionAt, err error) {
	variables, err := json.Marshal(given{At: place})
	if err != nil {
		return "", maker, err
	}
	data, _, err := (&Row{Document: namedDocument}).ask(ctx, ask, "named", variables)
	if err != nil {
		return "", maker, err
	}
	name, maker = nameAt(objects(objectAt(data, "at"), listRows))
	return name, maker, nil
}

// nameAt is what the operations of one place say of what stands there, and the function that makes it, where one of the
// application's does: what it runs is made in there.
func nameAt(ops []map[string]any) (name string, maker FunctionAt) {
	given := map[string]bool{} // what a call at the place makes and another one there takes
	runs := func(op map[string]any) FunctionAt {
		if of := objects(op, "callee"); len(of) > 0 {
			return functionAt(of[len(of)-1]) // a call that also runs what it is given has itself last
		}
		return FunctionAt{}
	}
	callee := func(op map[string]any) string { return runs(op).Name }
	for _, op := range ops {
		for _, a := range objects(op, "arguments") {
			given[callee(objectAt(a, "op"))] = true
		}
	}
	in := ""
	for _, op := range ops {
		if in == "" {
			in = text(objectAt(op, "owner"), "name")
		}
		to := callee(op)
		if to == "" || given[to] {
			continue
		}
		var what []string
		for _, a := range objects(op, "arguments") {
			if is := whatIs(objectAt(a, "op"), callee); is != "" {
				what = append(what, shortName(is))
				if maker.Place == "" {
					maker = runs(objectAt(a, "op"))
				}
			}
		}
		if len(what) > 0 {
			return strings.Join(what, " and ") + ", handed to " + shortName(to), maker
		}
	}
	if in != "" {
		return "in " + shortName(in), maker
	}
	return "", maker
}

// whatIs names an argument: the call that makes it, the field or the local it is read from, else its type.
func whatIs(op map[string]any, callee func(map[string]any) string) string {
	for _, name := range []string{callee(op), text(objectAt(op, "field"), "name"), text(op, "local"), strings.TrimLeft(text(op, "type"), "*")} {
		if name != "" && text(op, "op") != "Literal" {
			return name
		}
	}
	return ""
}
