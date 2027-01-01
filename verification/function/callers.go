package function

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
)

// The graph's words this reads of a call and of who calls.
const (
	isCall       = "Call"
	plainMode    = "Plain"
	byPosition   = "Positional"
	spread       = "Spread"
	mayBeLeftOut = "Optional"
	testClass    = "Test"
	generated    = "Generated"
	exportedOnly = "Exported"
	openCallers  = "open_caller_set"
	outsideCode  = "OutsideCode"
)

// The graph's answers on who calls a function.
type (
	calledRow struct {
		Place    *string  `json:"place"`
		Entry    []string `json:"entry"`
		Outside  *bool    `json:"outside"`
		Reached  *bool    `json:"reached"`
		TestOnly *bool    `json:"testOnly"`
		Async    *bool    `json:"async"`
		Ops      list[struct {
			ID        string `json:"id"`
			Parameter *struct {
				Position *int    `json:"position"`
				Kind     *string `json:"kind"`
			} `json:"parameter"`
		}] `json:"ops"`
		Callers struct {
			list[*callRow]
			OnlyOtherModules []string `json:"onlyOtherModules"` // all callers but those of a module that imports this one are known
			Gaps             []struct {
				Kind   string  `json:"kind"`
				Reason *string `json:"reason"`
			} `json:"gaps"`
		} `json:"callers"`
	}
	callRow struct {
		ID             string  `json:"id"`
		Place          string  `json:"place"`
		Op             *string `json:"op"`
		Mode           *string `json:"mode"`
		CalleeComplete bool    `json:"calleeComplete"`
		Callee         []struct {
			Name string `json:"name"`
		} `json:"callee"`
		Arguments []struct {
			Form  string `json:"form"`
			Op    *named `json:"op"`
			Binds []struct {
				Position *int `json:"position"`
			} `json:"binds"`
		} `json:"arguments"`
		Owner struct {
			Name      string   `json:"name"`
			FileClass *string  `json:"fileClass"`
			Role      []string `json:"role"`
			Reached   *bool    `json:"reached"`
			TestOnly  *bool    `json:"testOnly"`
		} `json:"owner"`

		args map[int]string // the operations whose values it passes, by the position of the parameter
		sure bool
	}
)

// functionOf is the graph's own part of an operation's id: that of the function that has it.
func functionOf(id string) string { return id[:strings.LastIndexByte(id, ':')+1] }

// callee reads which parameters of the function called name the call gives values to. What a call that is none, or that
// may be of another function, passes is not followed.
func (c *callRow) callee(name string) {
	c.args = map[int]string{}
	runs := func(n struct {
		Name string `json:"name"`
	}) bool {
		return n.Name == name
	}
	if text(c.Op) != isCall || text(c.Mode) != plainMode || !slices.ContainsFunc(c.Callee, runs) {
		return
	}
	c.sure = c.CalleeComplete && len(c.Callee) == 1
	for _, a := range c.Arguments {
		if a.Form == spread { // how many parameters it fills is not known, and so not which the others are for
			clear(c.args)
			return
		}
		if a.Form != byPosition || a.Op == nil || len(a.Binds) == 0 || a.Binds[0].Position == nil {
			continue
		}
		at := *a.Binds[0].Position
		elsewhere := false // whichever of the functions the call runs, it goes to the parameter at that position
		for _, b := range a.Binds {
			elsewhere = elsewhere || b.Position == nil || *b.Position != at
		}
		if _, twice := c.args[at]; !elsewhere && !twice {
			c.args[at] = a.Op.ID
		}
	}
}

func (c *callRow) inTest() bool { return text(c.Owner.FileClass) == testClass || len(c.Owner.Role) > 0 }

func holds(p *bool) bool { return p != nil && *p }

// reached says whether an entry is known to reach the function that calls, by the rule of the map: one of a test is none,
// and generated code has no impact of its own.
func (c *callRow) reached() bool {
	return holds(c.Owner.Reached) && c.Owner.TestOnly != nil && !*c.Owner.TestOnly && text(c.Owner.FileClass) != generated
}

// chase follows a place that fails for some value of a parameter to those who call the function, and to those who call
// them where they pass on a parameter of their own, as far as it goes. All of it is one model, which has each function
// once (join); a function is asked about with all of it below, from where control enters the function. It ends, for a
// function that comes to itself is not followed.
//
// A function is asked about again exactly when one in the model it was asked with gets a call that was not in it then:
// what was found without that call says nothing of it.
type chase struct {
	languages Languages
	ask       Ask
	engine    Engine
	panics    []string
	place     string // the operation that may fail

	asked []*asked // in the order they were found, the function of the place first
	next  []*asked // those whose callers have to be asked for
	work  verification.Work
}

// asked is a function on the ways to the place.
type asked struct {
	id, name string
	of       *Function      // nil where no question at hand needs it
	at       map[string]int // the positions of its parameters, once it is asked who calls it
	calls    []*callRow
	to       []*asked // whom calls[i] runs
	found    []verification.Found
	reached  bool // an entry is known to reach it
	open     bool // what its callers pass may decide the place
	// lacks is what is not known of who calls it, and outside says that it is only whether code outside the repository does.
	lacks    []verification.Missing
	outside  bool
	noCaller *verification.Found // the graph knows that nobody does
	noOther  *verification.Found // all who do are known but for other modules: what is found rests on none of them doing so
}

// follow is what is found of the place in the function f as each of its callers calls it, where found is what is found of
// it in the function alone, and asks what they pass. It ends with the first caller with which the place is Broken.
func (c *chase) follow(ctx context.Context, f *Function, found []verification.Found) ([]verification.Found, error) {
	first := &asked{id: functionOf(c.place), name: f.Name, of: f, found: found, open: true}
	c.asked, c.next, c.work.Together = []*asked{first}, []*asked{first}, 1
	for len(c.next) > 0 {
		n := c.next[len(c.next)-1]
		c.next = c.next[:len(c.next)-1]
		broken, err := c.callersOf(ctx, n)
		if err != nil {
			return nil, fmt.Errorf("who calls %s: %w", n.name, err)
		}
		if broken != nil {
			return broken.found, nil
		}
	}
	var out []verification.Found
	for _, n := range c.asked {
		out = append(out, n.stands()...)
	}
	return out, nil
}

// stands is what is found with n that its callers do not decide. What needs a value they pass is found of each of them,
// and stands only for those that are not known.
func (n *asked) stands() []verification.Found {
	if !n.open {
		return n.found
	}
	out := slices.DeleteFunc(slices.Clone(n.found), func(f verification.Found) bool { return f.Asks })
	if n.noCaller != nil {
		out = append(out, *n.noCaller)
	}
	if n.noOther != nil {
		out = append(out, *n.noOther)
	}
	if len(n.lacks) == 0 {
		return out
	}
	for _, f := range n.found {
		if f.Asks {
			out = append(out, f.Lacking(n.lacks, n.outside))
		}
	}
	return out
}

// callersOf asks about each function that calls n, and gives the one with which the place is Broken, if one is.
func (c *chase) callersOf(ctx context.Context, n *asked) (*asked, error) {
	called, lacks, err := c.read(ctx, n)
	if err != nil {
		return nil, err
	}
	if lacks != "" {
		n.lacks = append(n.lacks, verification.Missing{Kind: verification.LacksCallers, What: "who calls it: " + lacks})
		return nil, nil
	}
	n.at = called.positions()
	below := n.below()
	c.keep(below)
	for _, x := range below {
		if err := c.load(ctx, x); err != nil {
			return nil, err
		}
		if len(x.of.Blocks) == 0 || len(x.of.Blocks[0].In) > 0 {
			n.lacks = append(n.lacks, verification.Missing{Kind: verification.LacksWay, What: "what comes back to the start of " + x.name})
			return nil, nil
		}
	}
	starts := !holds(called.Async) && called.Async != nil && !n.of.Paused
	var by []*asked
	var again []verification.Missing
	calls := map[*asked][]*callRow{}
	for _, call := range called.Callers.Rows {
		c.work.Calls++
		if call.inTest() {
			c.work.TestCalls++
			continue
		}
		call.callee(n.name)
		call.sure = call.sure && starts
		id := functionOf(call.ID)
		i := slices.IndexFunc(c.asked, func(a *asked) bool { return a.id == id })
		if i < 0 {
			i, c.asked = len(c.asked), append(c.asked, &asked{id: id, name: call.Owner.Name, reached: call.reached()})
		}
		g := c.asked[i]
		if slices.Contains(below, g) {
			again = append(again, verification.Missing{Kind: verification.LacksCallers, What: "what it passes where it comes to itself", Places: placesOf(call.Place)})
			continue
		}
		if calls[g] == nil {
			by = append(by, g)
		}
		calls[g] = append(calls[g], call)
	}
	for _, g := range by {
		for _, call := range calls[g] {
			g.calls, g.to = append(g.calls, call), append(g.to, n)
		}
		for _, x := range c.above(g) {
			if err := c.about(ctx, x); err != nil {
				return nil, fmt.Errorf("as %s calls it: %w", x.name, err)
			}
			if slices.ContainsFunc(x.found, verification.Found.Broken) {
				return x, nil
			}
		}
		c.keep(below)
	}
	return nil, c.others(ctx, n, called, len(by) > 0, again)
}

// keep lets go of the models of all functions but the given: a function may have thousands of callers.
func (c *chase) keep(ns []*asked) {
	for _, x := range c.asked {
		if !slices.Contains(ns, x) {
			x.of = nil
		}
	}
}

// load makes the model of n with all its calls that lead to the place.
func (c *chase) load(ctx context.Context, n *asked) error {
	if n.of == nil || len(n.of.Calls) != len(n.calls) {
		var data struct {
			Functions list[*flowOf] `json:"functions"`
		}
		if err := c.answer(ctx, "functionNamed", functionAsked{Name: n.name}, &data); err != nil {
			return err
		}
		i := slices.IndexFunc(data.Functions.Rows, func(f *flowOf) bool { return f.Flow != nil && f.Flow.has(n.id) })
		if i < 0 {
			n.of = &Function{Name: n.name}
			n.of.lacks(fmt.Sprintf("it is none of the %d functions the graph finds by its name", data.Functions.Total), "")
			return nil
		}
		of, err := c.languages.model(data.Functions.Rows[i], c.panics, n.calls)
		if err != nil {
			return fmt.Errorf("the function %s: %w", n.name, err)
		}
		n.of = of
	}
	for i, v := range n.of.Values {
		if v.Does == Parameter {
			position, ok := n.at[v.ID]
			if !ok {
				position = none
			}
			n.of.Values[i].Position = position
		}
	}
	return nil
}

// has says whether it is the flow of the function that the operations with the given part of their ids are of.
func (f *flow) has(function string) bool {
	for _, b := range f.Blocks.Rows {
		if len(b.Ops) > 0 {
			return functionOf(b.Ops[0].ID) == function
		}
	}
	return false
}

// read asks for all calls of n. Where the graph does not give them, lacks says why.
func (c *chase) read(ctx context.Context, n *asked) (out *calledRow, lacks string, err error) {
	for {
		var data struct {
			Functions list[*calledRow] `json:"functions"`
		}
		given := functionAsked{Name: n.name}
		if out != nil {
			given.After = strconv.Itoa(len(out.Callers.Rows))
		}
		if err := c.answer(ctx, "callersOf", given, &data); err != nil {
			return nil, "", err
		}
		i := slices.IndexFunc(data.Functions.Rows, func(f *calledRow) bool {
			return len(f.Ops.Rows) > 0 && functionOf(f.Ops.Rows[0].ID) == n.id
		})
		if i < 0 {
			return nil, fmt.Sprintf("it is none of the %d functions the graph finds by its name", data.Functions.Total), nil
		}
		page := data.Functions.Rows[i]
		if out == nil {
			out = page
		} else {
			out.Callers.Rows = append(out.Callers.Rows, page.Callers.Rows...)
		}
		if len(out.Callers.Rows) >= out.Callers.Total {
			return out, "", nil
		}
		if len(page.Callers.Rows) == 0 {
			return nil, "", fmt.Errorf("the graph gives %d of its %d calls", len(out.Callers.Rows), out.Callers.Total)
		}
	}
}

// functionAsked are the variables of the operations that ask about a function by its name.
type functionAsked struct {
	Name  string `json:"name"`
	After string `json:"after,omitempty"` // how many calls the pages before had
}

func (c *chase) answer(ctx context.Context, operation string, given functionAsked, data any) error {
	variables, err := json.Marshal(given)
	if err != nil {
		return err
	}
	return read(ctx, c.ask, operation, variables, data)
}

// positions are those of the parameters that take the one argument at their position.
func (r *calledRow) positions() map[string]int {
	at := map[string]int{}
	for _, o := range r.Ops.Rows {
		if p := o.Parameter; p != nil && p.Position != nil && (text(p.Kind) == byPosition || text(p.Kind) == mayBeLeftOut) {
			at[o.ID] = *p.Position
		}
	}
	return at
}

// below are n and the functions that its calls lead to, each before those it calls.
func (n *asked) below() []*asked {
	var out []*asked
	seen := map[*asked]bool{}
	var visit func(*asked)
	visit = func(n *asked) {
		if seen[n] {
			return
		}
		seen[n] = true
		for _, to := range n.to {
			visit(to)
		}
		out = append(out, n)
	}
	visit(n)
	slices.Reverse(out)
	return out
}

// above are g, which has a new call, and the functions that have been asked about with it, each after those it calls.
func (c *chase) above(g *asked) []*asked {
	size := map[*asked]int{}
	out := []*asked{g}
	for _, x := range c.asked {
		if below := x.below(); x != g && slices.Contains(below, g) {
			size[x] = len(below) // more than those of any function below it
			out = append(out, x)
		}
	}
	slices.SortStableFunc(out[1:], func(a, b *asked) int { return size[a] - size[b] })
	return out
}

// about asks about the place as n comes to it, with all its calls that lead there.
func (c *chase) about(ctx context.Context, n *asked) error {
	order := n.below()
	parts := make([]part, 0, len(order))
	for _, x := range order {
		if err := c.load(ctx, x); err != nil {
			return err
		}
		p := part{Function: x.of}
		for _, to := range x.to {
			p.into = append(p.into, slices.Index(order, to))
		}
		parts = append(parts, p)
	}
	c.work.Together = max(c.work.Together, len(order))
	model, place := n.of, Failure{}
	if model.Complete { // those below it are, for they were asked about before
		model = join(parts)
		i := slices.IndexFunc(model.Places, func(p Failure) bool { return p.ID == c.place })
		if i < 0 {
			return fmt.Errorf("the operation %s is in no function that it calls", c.place)
		}
		place = model.Places[i]
	}
	found, err := Examine(ctx, c.engine, model, place)
	if err != nil {
		return err
	}
	n.found = nil
	asks := false
	for _, f := range found {
		n.found = append(n.found, n.as(f))
		asks = asks || f.Asks
	}
	if asks && !n.open {
		n.open, c.next = true, append(c.next, n)
	}
	return nil
}

// as is what is found with n as the function the way begins in.
func (n *asked) as(f verification.Found) verification.Found {
	f.As, f.ReachNotKnown = n.id, !n.reached
	if f.Sure != nil {
		sure := n.as(*f.Sure)
		f.Sure = &sure
	}
	return f
}

// others says of n what is not known of who calls it beside the calls that were followed: nothing where the graph knows
// all of them.
func (c *chase) others(ctx context.Context, n *asked, called *calledRow, known bool, again []verification.Missing) error {
	n.lacks = append(n.lacks, again...)
	at := placesOf(text(called.Place))
	lack := func(what string) {
		n.lacks = append(n.lacks, verification.Missing{Kind: verification.LacksCallers, What: what, Places: at})
	}
	if entries := slices.DeleteFunc(slices.Clone(called.Entry), func(kind string) bool { return kind == exportedOnly }); len(entries) > 0 {
		lack("what comes in where it is an entry: " + strings.Join(entries, ", "))
	}
	outside := holds(called.Outside)
	here := len(called.Callers.OnlyOtherModules) > 0 && !outside // the graph takes the program for one that nobody imports, and says so
	if here {
		n.noOther = &verification.Found{As: n.id, Never: true, RestsOn: []verification.Assumption{{Text: bindings.NoOtherCalls(called.Callers.OnlyOtherModules), Places: at}}}
	}
	switch whole := (called.Callers.Complete || here) && !outside; {
	case !whole:
		var why []string
		only := outside && known && len(n.lacks) == 0
		for _, g := range called.Callers.Gaps {
			only = only && g.Kind == openCallers && text(g.Reason) == outsideCode
			if reason := strings.TrimSpace(g.Kind + " " + text(g.Reason)); !slices.Contains(why, reason) {
				why = append(why, reason)
			}
		}
		if only {
			handed, err := c.madeValue(ctx, n)
			if err != nil {
				return err
			}
			only = !handed
		}
		if n.outside = only; only {
			lack("whether code outside the repository calls it, and what that passes")
		} else {
			lack(strings.TrimSpace("who else calls it: " + strings.Join(why, ", ")))
		}
	case known || len(n.lacks) > 0:
	case called.Reached != nil && !*called.Reached || holds(called.TestOnly):
		n.noCaller = &verification.Found{As: n.id, Never: true, NoCaller: true, RestsOn: []verification.Assumption{{Text: "nobody calls " + n.name, Places: at}}}
	default:
		lack("who calls it: no caller is known, and it is not known that no entry reaches it")
	}
	return nil
}

// madeValue says whether the function is made a value somewhere: who gets that may call it.
func (c *chase) madeValue(ctx context.Context, n *asked) (bool, error) {
	var data struct {
		Ops list[struct {
			Place string `json:"place"`
		}] `json:"ops"`
	}
	err := c.answer(ctx, "madeValue", functionAsked{Name: n.name}, &data)
	return data.Ops.Total > 0 || !data.Ops.Complete, err
}
