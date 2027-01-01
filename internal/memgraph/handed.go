package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A method of a Go type is called by a library that is handed a value of the type: log.SetOutput(w) has w.Write called, and no call in the program
// says so. That a method has no callers is then no answer: its caller set is open, for OutsideCode as an exported function's is. What is handed over is
// read of the turns into an interface in the program's code outside tests (turns): into one of a library, as an argument or in a field of a library's
// type, into any, or into one of the program whose values go on into one of these.
//
//   - Of a value that is in such an interface itself, and of what is embedded in it, the library may call each exported method; through an interface
//     of its own only one whose signature it can write (writable).
//   - Of a value inside another one, and of what a library's generic code is given, it calls a few methods by reflection (imports.Walked); a template
//     calls any, by the names in its text, on whatever it finds inside what it is given.
//
// What only prints or encodes a value calls the methods that the call says (printed.go): they have that call as their caller, and nothing is open. That a
// library takes the value and never calls it is not known of a library that is not read, so these sets are open too.

// handedOver is how a library gets a value of a type.
type handedOver struct {
	at     uint32 // the operation that turns it into an interface
	any    bool   // into any, or through one: what the library calls is no matter of an interface that it has written
	inside bool   // it is inside a value that is handed over
}

// handedTypes are the program's types of which a library gets a value, by key.
func (gr *Graph) handedTypes(h *turns) map[string]handedOver {
	o := &gr.ownIfaces
	out := map[string]handedOver{}
	var next []string
	put := func(t string, how handedOver) {
		if !o.own[t] || o.declared[t] != nil {
			return
		}
		was, known := out[t]
		if known && (was.any || !how.any) && (!was.inside || how.inside) {
			return
		}
		if known {
			how.any, how.inside = how.any || was.any, how.inside && was.inside
		}
		out[t] = how
		next = append(next, t)
	}
	interfaces := map[string]bool{anyInterface: true}
	for k := range h.types {
		interfaces[k] = true
	}
	for k := range h.from {
		interfaces[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(interfaces)) {
		if o.declared[k] != nil {
			continue // the program's own: a library gets what is in it where its values go on
		}
		types := h.handing(k)
		for _, t := range slices.Sorted(maps.Keys(types)) {
			put(t, handedOver{at: types[t], any: k == anyInterface})
		}
	}
	for _, b := range o.reach.boxes { // a slice, a map or a struct of the program's types
		if b.printed || b.to != "" && o.declared[b.to] != nil {
			continue
		}
		for _, t := range b.types {
			put(t, handedOver{at: model.NoIndex, inside: true})
		}
	}
	for _, g := range o.made {
		for t := range g.given {
			put(t, handedOver{at: model.NoIndex, inside: true})
		}
	}
	for len(next) > 0 {
		t := next[0]
		next = next[1:]
		how := out[t]
		for _, e := range o.reach.embeds[t] {
			put(e, how)
		}
		how.inside = true
		for _, e := range o.reach.holds[t] {
			put(e, how)
		}
	}
	return out
}

// openHanded opens the caller sets of the methods that a library may call on a value that it is handed.
func (gr *Graph) openHanded(ctx context.Context, h *turns) error {
	if h == nil {
		return nil
	}
	handed := gr.handedTypes(h)
	if len(handed) == 0 {
		return nil
	}
	o, nodes := &gr.ownIfaces, &gr.cl.Nodes
	gr.calledByLibrary = map[uint32]string{}
	texts := map[string]string{}
	for c, f := range gr.fns {
		if f == nil || !gr.ownGo(f.fileNode) {
			continue
		}
		t, method := gr.ownRecv(uint32(c))
		how, is := handed[t]
		_, name := gr.exportedAs(uint32(c))
		if !method || !is || name == "" || how.inside && !imports.Walked(name) && !h.templates {
			continue
		}
		if names, noted := o.reach.signatures[t+"."+name]; !how.any && !how.inside && noted && !o.writable(names) {
			continue
		}
		if texts[t] == "" {
			said, err := gr.handedText(ctx, how)
			if err != nil {
				return fmt.Errorf("memgraph: where a value of %s is handed to a library: %w", t, err)
			}
			texts[t] = said
		}
		gr.calledByLibrary[uint32(c)] = texts[t]
	}
	nodes.Compl, nodes.Reason = slices.Clone(nodes.Compl), slices.Clone(nodes.Reason) // the generation's own are not written
	if gr.reach != nil {
		rr := *gr.reach
		rr.Complete, rr.Why = slices.Clone(rr.Complete), slices.Clone(rr.Why)
		gr.reach = &rr
	}
	for c := range gr.calledByLibrary {
		if closedCompl(nodes.Compl[c]) || nodes.Reason[c] == model.ReasonUsedAsValue {
			nodes.Compl[c], nodes.Reason[c] = model.CompletenessOpen, model.ReasonOutsideCode
		}
		if gr.reach != nil && int(c) < len(gr.reach.Complete) && gr.reach.Complete[c] != 0 { // a record made before this was asked
			gr.reach.Complete[c], gr.reach.Why[c] = 0, model.ReasonOutsideCode
		}
	}
	return nil
}

// text is what the gap of the callers of a method says, which a library may call.
func (gr *Graph) handedText(ctx context.Context, how handedOver) (string, error) {
	said := "a library is handed a value of its type"
	if how.inside {
		said = "a library is handed a value that may hold one of its type"
	}
	if how.at != model.NoIndex {
		f, i, ok := gr.opOf(how.at)
		if !ok {
			return "", fmt.Errorf("memgraph: node %d is no operation", how.at)
		}
		c := gr.Owner[how.at]
		_, file, _, err := gr.callableNames(ctx, c)
		if err != nil {
			return "", err
		}
		row, err := gr.g.Callable(ctx, gr.cl.Nodes.Unit[c], gr.cl.Nodes.Row[c])
		if err != nil {
			return "", err
		}
		line, err := gr.g.Line(ctx, row, f.b.Ops.Site[i])
		if err != nil {
			return "", err
		}
		said += fmt.Sprintf(", at %s:%d,", file, line)
	}
	return said + " and may call it", nil
}

// handing is standing without what is turned into an interface only to be printed.
func (h *turns) handing(k string) map[string]uint32 {
	of := *h
	of.types = h.given
	types, _ := of.standing(k, func(string) bool { return false })
	return types
}

// printedArguments are the operations of body b whose values its calls only print or encode, which model.Prints covers.
func printedArguments(b *model.Body) map[uint32]bool {
	o, out := &b.Ops, map[uint32]bool{}
	for i, k := range o.Kind {
		if k != model.OpCall || uint32(o.A[i]) >= uint32(len(o.Kind)) || o.Kind[o.A[i]] != model.OpFuncRef {
			continue
		}
		key, _ := symKey(b, model.SymIx(o.A[o.A[i]]))
		p, ok := imports.Printers[key]
		if !ok || p.How == imports.PrintsAsTemplate { // it is handed what it prints: a template calls any method that its text names
			continue
		}
		for s := uint32(3 + p.From); ; s++ { //nolint:gosec // a printer's first argument is 0 or 1
			a, ok := b.CallOperand(model.OpIx(i), s)
			if !ok {
				break
			}
			out[uint32(a)] = true
		}
	}
	return out
}

// executesTemplate reports whether body b executes a template.
func executesTemplate(b *model.Body) bool {
	for i, k := range b.Ops.Kind {
		if k == model.OpFuncRef {
			key, _ := symKey(b, model.SymIx(b.Ops.A[i]))
			if imports.Printers[key].How == imports.PrintsAsTemplate {
				return true
			}
		}
	}
	return false
}

// FamRunBy is a library call of Go or TypeScript → each function of the program that it runs before it returns: the function that sync.Once.Do and sort.Slice are given.
// One that the library calls later is a registration (FamRegistration). Aux is when and how often (model.CallbackWhen).
const FamRunBy graphaccess.Family = 158

func init() {
	Families = append(Families, FamRunBy)
	familyNames[FamRunBy] = "run-by"
	familyDecls[FamRunBy] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindCallable}}, Compl: true,
		AuxValues: enumVocab(model.CallbackWhenValues())(), AuxInAnswer: func(_ model.EdgeKind, aux uint32) string { return model.CallbackWhen(aux).String() }}
}

// runByLanguages are the languages whose library calls have such rows: those in which what the rules say of a callback was checked.
var runByLanguages = []string{"Go", "TypeScript/JavaScript"}

// runByRows appends the rows of the functions that library calls in the code of these languages run before they return.
func (gr *Graph) runByRows(rows []row) []row {
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil || !gr.ownIn(f.fileNode, runByLanguages) {
			continue
		}
		seen := map[[2]uint32]bool{}
		gr.callbackEntries(f, func(c uint32, g *fnInfo, when model.CallbackWhen, made uint32, _ bool) {
			k := [2]uint32{c, gr.callableOf(g)}
			if when.After() || made == model.NoIndex || seen[k] { // a method has the call's own row (link's KCallback)
				return
			}
			seen[k] = true
			rows = append(rows, row{from: f.value(c), to: k[1], fam: FamRunBy, aux: uint32(when), compl: model.CompletenessClosedSet})
		})
	}
	return rows
}
