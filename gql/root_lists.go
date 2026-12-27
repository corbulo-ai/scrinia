package gql

import (
	"context"
	"regexp"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// routes answers the stored routes query; method, prefix and in (the registering file's path) narrow it by an
// intersect with a find over the route registrations carrying them.
func (e *Engine) routes(ctx context.Context, a map[string]any) (any, error) {
	r, err := routesRecipe()
	if err != nil {
		return nil, err
	}
	var preds []map[string]any
	if p := strArg(a, "prefix"); p != "" {
		preds = append(preds, nameOf("route", "^"+regexp.QuoteMeta(p)))
	}
	if p := strArg(a, "in"); p != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(p)))
	}
	m := strArg(a, "method")
	if len(preds) == 0 && m == "" {
		return e.routeList(ctx, r, "")
	}
	// a route is a registration item (entryMethod) or a call of a wrapper whose registration it reaches (instMethod);
	// the intersect with the routes answer keeps routes alone
	var sides []recipe
	for _, side := range []struct{ kind, method string }{{"wiring", "entryMethod"}, {"value", "instMethod"}} {
		w := when{}
		if m != "" {
			w[side.method] = []string{m}
		}
		names(w, preds...)
		f, err := findStep([]string{side.kind}, w)
		if err != nil {
			return nil, err
		}
		sides = append(sides, recipe{f})
	}
	return e.routeList(ctx, combined(query.AskIntersect, r, combined(query.AskUnion, sides[0], sides[1])), strArg(a, "in"))
}

// routeList is the list of the routes of r, with the gap of the files under in whose routes no rule reads.
func (e *Engine) routeList(ctx context.Context, r recipe, in string) (any, error) {
	o, err := e.list(ctx, r, "Route", e.routeRow)
	if err != nil {
		return nil, err
	}
	g, err := e.unreadRoutes(ctx, in)
	if err != nil {
		return nil, err
	}
	if g != nil {
		addGaps(o, []*obj{g})
	}
	return o, nil
}

// routesRecipe is the program's routes: the stored routes question's routes, less the calls of a framework's route
// registration no rule states.
func routesRecipe() (recipe, error) {
	// the routes question also ends at the middleware in front of a route (Route.middleware reads them); its rows
	// are the routes alone
	s, err := queryStep(map[string]any{"ask": "follow", "extends": "routes", "keepEnds": []string{"route"}}, nil, false)
	if err != nil {
		return nil, err
	}
	// the calls of a framework's route registration no rule states (held routesStated: never decided there) taken
	// from the routes: they remove none (no call is a route), and each one's gap makes the answer incomplete where
	// the source registers routes the index cannot list
	unruled, err := findStep([]string{"value"}, when{"routesStated": yesNo(false)})
	if err != nil {
		return nil, err
	}
	return combined(query.AskMinus, recipe{s}, recipe{unruled}), nil
}

// fields answers the fields and package variables of the repository: a find over the declarations that are one
// (the engine's name source variable; a constant, or a name outside the repository, is none).
func (e *Engine) fields(ctx context.Context, a map[string]any) (any, error) {
	w := when{}
	var preds []map[string]any
	if s := strArg(a, "named"); s != "" {
		preds = append(preds, nameOf("variable", nameRegex(s)))
	}
	if s := strArg(a, "of"); s != "" {
		preds = append(preds, nameOf("variable", membersRegex(s)))
	}
	if len(preds) == 0 {
		preds = append(preds, nameOf("variable", "."))
	}
	if s := strArg(a, "in"); s != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(s)))
	}
	names(w, preds...)
	if ks := listArg(a, "kind"); len(ks) > 0 {
		w["storage"] = ks
	}
	if v, ok := a["value"].(string); ok {
		w["declValue"] = []string{v}
	}
	s, err := findStep([]string{"decl"}, w)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Field", e.fieldRow)
}

// uses answers every reference to a declaration (the stored uses query from the declarations named) or to a function
// (the operations naming it as their callee: its calls, and the function values made of it), or every operation
// holding a literal.
func (e *Engine) uses(ctx context.Context, a map[string]any) (any, error) {
	tests := boolArg(a, "tests")
	if name := strArg(a, "name"); name != "" {
		f, err := findStep([]string{"decl"}, when{"name": nameOf("decl", nameRegex(name))})
		if err != nil {
			return nil, err
		}
		decls, err := e.rn.run(ctx, recipe{f})
		if err != nil {
			return nil, err
		}
		fw := production(true) // whose file it is in does not matter: its uses in the code asked do
		names(fw, nameOf("callable", nameRegex(name)))
		fs, err := findStep([]string{"callable"}, fw)
		if err != nil {
			return nil, err
		}
		fns, err := e.rn.run(ctx, recipe{fs})
		if err != nil {
			return nil, err
		}
		if len(decls.Result) == 0 && len(fns.Result) == 0 {
			text, _ := askedName(name)
			return nil, refuse("no constant, variable or function is named %s", text)
		}
		var r recipe
		calls := func(sc scope) (recipe, error) {
			return e.opsRecipe(map[string]any{"callee": []any{name}}, nil, sc)
		}
		if len(fns.Result) > 0 {
			if r, err = calls(scopeOf(tests)); err != nil {
				return nil, err
			}
		}
		// what the calls leave out; the stored uses, readers and writers follow every file but the tests'
		list := func(r recipe) (any, error) {
			o, err := e.list(ctx, r, "Op", e.opRow)
			if err != nil || len(fns.Result) == 0 {
				return o, err
			}
			return o, e.leftOutGaps(ctx, o, a, scopeOf(tests), []string{"name"}, calls)
		}
		if len(decls.Result) == 0 {
			return list(r)
		}
		// a constant's references are the stored uses; a field's or a package variable's are its stored readers and
		// writers (uses holds none of theirs, so asking it would answer empty and complete), and so are a declaration's
		// outside the repository (a library module's variable, py:ssl.CERT_NONE: its reads are link rows)
		var consts, vars []string
		for _, n := range wrap(decls).results() {
			if n.Kind == query.NodeField || n.Kind == query.NodeGlobal || n.Kind == "declaration" {
				vars = append(vars, n.Handle)
			} else {
				consts = append(consts, n.Handle)
			}
		}
		for _, part := range []struct {
			name    string
			handles []string
		}{{"uses", consts}, {"readers", vars}, {"writers", vars}} {
			if len(part.handles) == 0 {
				continue
			}
			s, err := storedStep(part.name, part.handles, tests)
			if err != nil {
				return nil, err
			}
			if r == nil {
				r = recipe{s}
			} else {
				r = combined(query.AskUnion, r, recipe{s})
			}
		}
		return list(r)
	}
	if lit, ok := a["literal"].(string); ok {
		w := production(tests)
		w["lit"] = []any{literalValue(lit)}
		s, err := findStep([]string{"value"}, w)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, recipe{s}, "Op", e.opRow)
	}
	return nil, refuse("uses takes name or literal")
}

// conditions answers the branch conditions: a find over predicates.
func (e *Engine) conditions(ctx context.Context, a map[string]any) (any, error) {
	find := func(sc scope) (recipe, error) { return conditionsFind(a, sc) }
	sc, err := e.placed(ctx, a)
	if err != nil {
		return nil, err
	}
	r, err := find(sc)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, r, "Condition", e.predicateRow)
	if err != nil {
		return nil, err
	}
	if err := e.leftOutGaps(ctx, o, a, sc, []string{"owner", "field"}, find); err != nil {
		return nil, err
	}
	return o, e.unseenOwner(ctx, o, a, sc)
}

// conditionsFind is the recipe of conditions over the code of sc.
func conditionsFind(a map[string]any, sc scope) (recipe, error) {
	w := sc.find()
	var preds []map[string]any
	if s := strArg(a, "in"); s != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(s)))
	}
	if s := strArg(a, "owner"); s != "" {
		preds = append(preds, nameOf("callable", nameRegex(s)))
		sc.own(w)
	}
	names(w, preds...)
	if s, ok := a["literal"].(string); ok {
		w["lit"] = []any{literalValue(s)}
	}
	if s := strArg(a, "language"); s != "" {
		w["language"] = []string{s}
	}
	if s := strArg(a, "kind"); s != "" {
		if s == MiddlewareGuard {
			return nil, refuse("conditions(kind: Middleware): Middleware is the kind of a guard that is a function in front of a route, never of a branch condition; ask a route's middleware, or the guards of its handler")
		}
		w["pred"] = []string{s}
	}
	if xs := listArg(a, "operator"); len(xs) > 0 {
		w["predOp"] = xs
	}
	if xs := listArg(a, "origin"); len(xs) > 0 {
		w["predSubject"] = xs
	}
	if xs := listArg(a, "covers"); len(xs) > 0 {
		w["predCovers"] = xs
	}
	if s := strArg(a, "field"); s != "" {
		// a test operand that reads the field (its member name or its declaration's name)
		w["has"] = []any{map[string]any{"family": "pred-operand", "adj": "out", "to": map[string]any{"kinds": []string{"value"},
			"has": []any{map[string]any{"family": "link", "adj": "in", "to": sc.own(map[string]any{"kinds": []string{"decl"},
				"name": nameOf("decl", nameRegex(s))})}}}}}
	}
	s, err := findStep([]string{"pred"}, w)
	return recipe{s}, err
}

// files answers the repository's files: a find over file nodes.
func (e *Engine) files(ctx context.Context, a map[string]any) (any, error) {
	w := when{}
	if s := strArg(a, "in"); s != "" {
		w["name"] = nameOf("path", "^"+regexp.QuoteMeta(s))
	}
	if s := strArg(a, "class"); s != "" {
		w["fileClass"] = []string{s}
	}
	if s := strArg(a, "scope"); s != "" {
		w["fileScope"] = []string{s}
	}
	if s := strArg(a, "role"); s != "" {
		w["fileRole"] = []string{fileRoleStored(s)}
	}
	if s := strArg(a, "unit"); s != "" {
		w["package"] = []string{s}
	}
	if s := strArg(a, "origin"); s != "" {
		w["codeOrigin"] = []string{s}
	}
	s, err := findStep([]string{"file"}, w)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "File", e.fileRow)
}
