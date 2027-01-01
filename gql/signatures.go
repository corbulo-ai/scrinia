package gql

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Signatures and per-call arguments (memgraph signatures.go): a function's parameter and result declarations are
// nodes its stored rows follow to; a call's arguments are its argument count and forms, with the parameters its
// stored argument rows bind. Nothing is computed here: each field reads one node's attributes or one follow.

// signatureFields adds a function's parameters, results and doc comment. A function whose generation does not record
// its signature facts (written before they were: which parameters no position binds, defaults, doc comments) refuses
// them, saying so; one outside the repository has none held.
func (e *Engine) signatureFields(o *obj, n *query.Node) {
	h, name := n.Handle, e.short(n.Name)
	recorded := func() error {
		switch attr(n, "signatureRecorded") {
		case "yes":
			return nil
		case "no":
			return refuse("%s: this generation does not record its signature (the parameters no position binds, defaults, doc comments): indexed before they were stored", name)
		}
		return refuse("%s: the graph holds no declaration of its signature (a function outside the repository)", name)
	}
	for field, family := range map[string]string{"parameters": "parameter", "results": "result"} {
		o.lazy[field] = func(ctx context.Context, _ call) (any, error) {
			if err := recorded(); err != nil {
				return nil, err
			}
			if family == "result" && attr(n, "resultsUnrecorded") == "yes" {
				o, err := e.signatureList(ctx, h, family)
				if err != nil {
					return nil, err
				}
				addGaps(o, []*obj{buildGap("NotBuilt", place(n), "a function value: the result types that its text declares are not recorded; the operations it returns have theirs: exits { rows { returned { type } } }")})
				return o, nil
			}
			return e.signatureList(ctx, h, family)
		}
	}
	o.lazy["doc"] = func(context.Context, call) (any, error) {
		if err := recorded(); err != nil {
			return nil, err
		}
		return nilIfEmpty(attr(n, "doc")), nil
	}
}

// signatureList is the follow of family (parameter, result) from function h, its rows in signature order: the
// receiver first, then by position (a result by its slot, the order its declaration rows were held in).
func (e *Engine) signatureList(ctx context.Context, h, family string) (*obj, error) {
	r, err := relationRecipe(h, []typeRule{{family: family, adj: "out", to: []string{"decl", "value"}}}, false)
	if err != nil {
		return nil, err
	}
	s, id, err := e.answer(ctx, r, "Parameter")
	if err != nil {
		return nil, err
	}
	rows := slices.Clone(s.results()) // the answer's own result list is shared: sorted as a copy
	rank := func(n *query.Node) int {
		if attr(n, "paramKind") == "Receiver" {
			return -1
		}
		p, err := strconv.Atoi(attr(n, "position")) // every parameter and result shows one (memgraph signatures.go)
		if err != nil {
			return 1 << 30
		}
		return p
	}
	sort.SliceStable(rows, func(i, j int) bool { return rank(rows[i]) < rank(rows[j]) })
	return e.pageOf(&page{id: id, kind: "Parameter", recipe: r, sec: s, rows: rows, row: e.parameterRow, groupable: true}), nil
}

// parameterRow is a parameter's or result's declaration row (a result has no kind and no position).
func (e *Engine) parameterRow(n *query.Node, _ *section) *obj {
	o := newObj("Parameter")
	o.vals["name"] = nilIfEmpty(attr(n, "paramName"))
	o.vals["type"] = nilIfEmpty(attr(n, "declType"))
	o.vals["kind"] = nilIfEmpty(attr(n, "paramKind"))
	o.vals["default"] = nil
	if vs := attrs(n, "paramDefault"); len(vs) == 1 {
		o.vals["default"] = vs[0]
	}
	o.lazy["position"] = func(context.Context, call) (any, error) {
		if k := attr(n, "paramKind"); k == "Receiver" || k == "" {
			return nil, nil // no argument binds the receiver by position; a result has a slot, no position
		}
		return numAttr(n, "position")
	}
	o.lazy["hasDefault"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "hasDefault") }
	return o
}

// parameterOf is the declaration of the parameter Param op h defines (its stored param-decl row); null for any
// other operation, and for a parameter no declaration row of the generation names.
func (e *Engine) parameterOf(ctx context.Context, h string) (any, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "param-decl", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	for _, ed := range s.Edges {
		if d, ok := w.byID[ed.To]; ok && d.Handle != h {
			return e.parameterRow(d, w), nil
		}
	}
	return (*obj)(nil), nil
}

// arguments are call h's arguments in order (node n): each argument's position, how it binds (its stored form, the
// keyword a keyword argument names) and the callee parameters its stored argument rows bind; null for an operation
// that is no call.
func (e *Engine) arguments(ctx context.Context, n *query.Node) (any, error) {
	count, err := numAttr(n, "argCount")
	if err != nil || count == nil {
		return nil, err
	}
	args := make([]*obj, count.(int))
	for j := range args {
		a := newObj("Argument")
		a.vals["position"], a.vals["form"], a.vals["keyword"] = j, "Positional", nil
		a.vals["binds"], a.vals["exact"], a.vals["op"] = []*obj{}, false, (*obj)(nil)
		a.vals["role"] = []string{}
		args[j] = a
	}
	for _, f := range attrs(n, "argForm") {
		parts := strings.SplitN(f, " ", 3)
		j, err := strconv.Atoi(parts[0])
		if err != nil || j < 0 || j >= len(args) || len(parts) < 2 {
			return nil, defect("%s's argument form %q names no argument of its %d", n.ID, f, len(args))
		}
		args[j].vals["form"] = parts[1]
		if len(parts) == 3 {
			args[j].vals["keyword"] = parts[2]
		}
	}
	if err := e.argumentValues(ctx, n, args); err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "binds", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	candidate := make([]bool, len(args))
	for _, ed := range s.Edges {
		d, ok := w.byID[ed.To]
		if !ok || d.Handle == n.Handle {
			continue
		}
		if !ed.HasSlot || int(ed.Slot) >= len(args) {
			return nil, defect("%s's binding row names no argument of its %d", n.ID, len(args))
		}
		a := args[ed.Slot]
		a.vals["binds"] = append(a.vals["binds"].([]*obj), e.parameterRow(d, w))
		candidate[ed.Slot] = candidate[ed.Slot] || ed.Form == "candidate"
	}
	if err := e.argumentRoles(ctx, n, args); err != nil {
		return nil, err
	}
	for j, a := range args {
		a.vals["exact"] = len(a.vals["binds"].([]*obj)) == 1 && !candidate[j]
	}
	return args, nil
}

// argumentRoles sets what each of call n's arguments args is to the effect of the call, by the rule that states its effect.
func (e *Engine) argumentRoles(ctx context.Context, n *query.Node, args []*obj) error {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "effect-operand", Dir: query.Forward}})
	if err != nil {
		return err
	}
	for _, ed := range s.Edges {
		// a role past the call's own arguments is of an element of the last one, the list that holds the arguments of a variadic
		// parameter (model.PackedSlot)
		role, j := e.argumentRole(ed.Form), min(int(ed.Slot)-firstArgument, len(args)-1)
		if role == "" || !ed.HasSlot || j < 0 {
			continue
		}
		if of := args[j].vals["role"].([]string); !slices.Contains(of, role) {
			args[j].vals["role"] = append(of, role)
		}
	}
	return nil
}

// argumentRole is the ArgumentRole of a stored effect role; "" for one that is no part of what a call does beyond the program.
func (e *Engine) argumentRole(form string) string {
	role := strings.TrimPrefix(form, "Effect")
	switch role {
	case "TemplateText":
		role = "Template"
	case "QueryPart":
		role = "Query"
	}
	for _, v := range e.schema.Types["ArgumentRole"].EnumValues {
		if v.Name == role {
			return role
		}
	}
	return ""
}

// argumentValues sets the operation each of call n's arguments args passes: its RoleArg operands in slot order, the last ones where the
// first is a receiver written as an argument (a method expression's), which no argument position counts. A call with no operand rows (its
// function's facts are absent) sets none.
func (e *Engine) argumentValues(ctx context.Context, n *query.Node, args []*obj) error {
	passed, err := e.slottedAs(ctx, n.Handle, "operand", "RoleArg", query.Backward, query.NodeValue, e.opRow)
	if err != nil || len(passed) == 0 {
		return err
	}
	if len(passed) < len(args) {
		return defect("%s has %d argument operands of its %d arguments", n.ID, len(passed), len(args))
	}
	for j, op := range passed[len(passed)-len(args):] {
		args[j].vals["op"] = op
	}
	return nil
}
