package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/spelling"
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
	own, err := ownRoutes(true, m, strArg(a, "prefix"), strArg(a, "in"))
	if err != nil {
		return nil, err
	}
	few, err := ownRoutes(false, m, strArg(a, "prefix"), strArg(a, "in"))
	if err != nil {
		return nil, err
	}
	mine, err := e.nodesOf(ctx, own)
	if err != nil {
		return nil, err
	}
	if len(preds) == 0 && m == "" {
		return e.routeList(ctx, combined(query.AskUnion, r, own), "", own, few, len(mine))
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
	known := combined(query.AskIntersect, r, combined(query.AskUnion, sides[0], sides[1]))
	return e.routeList(ctx, combined(query.AskUnion, known, own), strArg(a, "in"), own, few, len(mine))
}

// ownRoutes are the calls that register a route in the form of a router of the program's own (memgraph own_routes.go), of the method,
// with the path prefix and under the directory given ("": any).
// many false: the calls of the form whose method has it at too few places to be taken for one that registers routes.
func ownRoutes(many bool, method, prefix, in string) (recipe, error) {
	w := production(false)
	w["ownRoute"] = yesNo(many)
	if method != "" {
		w["ownRouteMethod"] = []string{method}
	}
	var preds []map[string]any
	if prefix != "" {
		preds = append(preds, nameOf("ownRoute", "^"+regexp.QuoteMeta(prefix)))
	}
	if in != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(in)))
	}
	if len(preds) > 0 {
		names(w, preds...)
	}
	s, err := findStep([]string{"value", "callable"}, w) // a call that registers one, or the function that a file served by its place exports
	if err != nil {
		return nil, err
	}
	export := when{} // or the export itself, where the function is not the route's alone: a file's of the repository's own code, which a declaration doesn't say
	for k, v := range w {
		if k != "repo" && k != "ownCode" {
			export[k] = v
		}
	}
	d, err := findStep([]string{"decl"}, export)
	return combined(query.AskUnion, recipe{s}, recipe{d}), err
}

// ownRoutesGaps are what a list of routes rests on where the program registers some with a router of its own, listed of them rows of the
// list, and that the calls of few may be routes. The files of unreadRoutes, asked before, are named by its gap.
func (e *Engine) ownRoutesGaps(ctx context.Context, own, few recipe, listed int) ([]*obj, error) {
	var gaps []*obj
	add := func(rows []*query.Node, read string) {
		if len(rows) > 0 {
			g := newObj("Gap")
			g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"], g.vals["read"] = "no_rule", "NotBuilt", place(rows[0]), nil, read
			gaps = append(gaps, g)
		}
	}
	all, err := e.nodesOf(ctx, own)
	if err != nil {
		return nil, err
	}
	whole := len(all)
	all = slices.DeleteFunc(slices.Clone(all), func(n *query.Node) bool { return attr(n, "ownRouteLibrary") != "" }) // a library's, by its import
	here := ""
	if listed != whole && len(all) == whole {
		here = fmt.Sprintf(", %d of them listed here", listed)
	}
	add(all, fmt.Sprintf("%d routes are registered with a router of the program's own (ownRouter: true)%s: that they are routes is read off the form of the calls, and a "+
		"registration of another form is not listed. Read what the router does with them, and whether it asks for something itself", len(all), here))
	if all, err = e.nodesOf(ctx, few); err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(n *query.Node) bool { return slices.Contains(e.unreadRouteFiles, n.File) })
	add(all, fmt.Sprintf("%d calls give a method a constant path and a function, as a registration with a router of the program's own does, but each method at fewer than five "+
		"places: they may be routes, and are not listed", len(all)))
	return gaps, nil
}

// nodesOf are the results of r; none of no recipe.
func (e *Engine) nodesOf(ctx context.Context, r recipe) ([]*query.Node, error) {
	if len(r) == 0 {
		return nil, nil
	}
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, err
	}
	return e.rn.wrap(s).results(), nil
}

// ownRoutesServedBy are the calls of r, routes of an own router, whose handler is a result of functions; none where there is none.
func (e *Engine) ownRoutesServedBy(ctx context.Context, r, functions recipe) (recipe, int, error) {
	routes, err := e.nodesOf(ctx, r)
	if err != nil || len(routes) == 0 {
		return nil, 0, err
	}
	fns, err := e.nodesOf(ctx, functions)
	if err != nil {
		return nil, 0, err
	}
	serves := make(map[string]bool, len(fns))
	for _, f := range fns {
		serves[f.Handle] = true
	}
	var of []string
	for _, n := range routes {
		if serves[attr(n, "ownRouteHandler")] {
			of = append(of, n.Handle)
		}
	}
	if len(of) == 0 {
		return nil, 0, nil
	}
	a, err := selfStep(of, "value")
	if err != nil {
		return nil, 0, err
	}
	b, err := selfStep(of, "callable")
	if err != nil {
		return nil, 0, err
	}
	c, err := selfStep(of, "decl")
	return combined(query.AskUnion, combined(query.AskUnion, recipe{a}, recipe{b}), recipe{c}), len(of), err
}

// routeList is the list of the routes of r, with the gap of the files under in whose routes no rule reads, and those of the routes of an
// own router (own, few: ownRoutesGaps), listed of them in r.
func (e *Engine) routeList(ctx context.Context, r recipe, in string, own, few recipe, listed int) (any, error) {
	if _, err := e.unreadChecks(ctx); err != nil {
		return nil, err
	}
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
	if g, err = e.fileRoutes(ctx, in); err != nil {
		return nil, err
	}
	if g != nil {
		addGaps(o, []*obj{g})
	}
	o.lazy["middlewareOpen"] = func(context.Context, call) (any, error) { return e.routesOpen(o), nil }
	gaps, err := e.ownRoutesGaps(ctx, own, few, listed)
	if err != nil {
		return nil, err
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return o, nil
}

// openPlace is the place a reason of Route.middlewareOpen begins with: "a/b.py:12: in front only when …".
var openPlace = regexp.MustCompile(`^(\S+):(\d+): `)

// routesOpen are the reasons of list o's routes (Route.middlewareOpen), each once, by the number of routes.
func (e *Engine) routesOpen(o *obj) []*obj {
	out := []*obj{}
	if o.page == nil || o.page.sec == nil {
		return out
	}
	count := map[string]int{}
	for _, n := range o.page.sec.results() {
		for _, why := range e.frontOpen(n) {
			count[why]++
		}
	}
	reasons := slices.Collect(maps.Keys(count))
	slices.SortFunc(reasons, func(a, b string) int { return cmp.Or(count[b]-count[a], strings.Compare(a, b)) })
	for _, why := range reasons {
		r := newObj("RoutesOpen")
		r.vals["routes"], r.vals["place"], r.vals["source"] = count[why], nil, nil
		if m := openPlace.FindStringSubmatch(why); m != nil {
			line, err := strconv.ParseUint(m[2], 10, 32)
			if err == nil {
				r.vals["place"], r.vals["source"] = m[1]+":"+m[2], nilIfEmpty(strings.TrimSpace(e.source(m[1], uint32(line))))
				why = why[len(m[0]):]
			}
		} else if strings.Count(why, " ") == 1 { // a break's kind and reason
			why = "what else the program does with the route's router is not followed to its end (" + why + ")"
		}
		r.vals["reason"] = why
		out = append(out, r)
	}
	return out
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
	if err := holding(w, a, "value", "declValue", "value", preds...); err != nil {
		return nil, err
	}
	if ks := listArg(a, "kind"); len(ks) > 0 {
		w["storage"] = ks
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
		if boolArg(a, "ignoreCase") {
			return nil, refuse("ignoreCase is about literal, which is not read beside name; names are compared in their case")
		}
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
			var near []string
			for _, list := range []string{"fields", "functions"} {
				names, err := e.nearNames(ctx, list, name)
				if err != nil {
					return nil, err
				}
				near = append(near, names...)
			}
			return nil, refuse("no constant, variable or function is named %s%s", text, spelling.Text(near))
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
	if _, ok := a["literal"].(string); ok {
		w := production(tests)
		if err := holding(w, a, "literal", "lit", "literal"); err != nil {
			return nil, err
		}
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
	if err := holding(w, a, "literal", "lit", "literal", preds...); err != nil {
		return nil, err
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
