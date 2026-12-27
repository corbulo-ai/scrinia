package memgraph

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ownCode: whether a function is the repository's own code: a function of a file of class Source, or one a deployable
// contract of such a file has from a base in a library's copy in the checkout, its bases' bases included. What the
// contract runs then stands in the library's file, and its path says so. What another contract of the library (a mock,
// a script, an example) has from the same base counts for nothing.
//
// Of the functions of one slot (name and parameter types, as the link posts them) the contract has that of the first
// type in its linearisation; a private function is replaced by none. A replaced function is the contract's own only
// where the contract still runs it: a function of the contract names it by its base (a call, a value), or as super, which runs the
// one of the first type after the caller's. The constructor of every base runs. A function made in another (the body a
// modifier wraps) is the contract's own where that one is.
//
// The bases are held for the languages whose types are deployed (basesOf). A file made before its types stated whether
// they are abstract gives every one as deployable.
func init() {
	registerAttrs(&heldAttr{Name: "ownCode", Carriers: kinds(KindCallable, KindFile), FromOwner: ownedK, Vocab: yesNo, Valid: yesNoValid, Asked: true,
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			switch gr.Kinds[n] {
			case KindCallable:
				if _, ok := gr.classOf[n]; ok {
					visit(yesNoOf(gr.ownCode(n)))
				}
			case KindFile:
				if c := gr.g.Manifest.Files.Class[n-gr.fileBase]; c != model.CodeClassInvalid {
					visit(yesNoOf(c == model.CodeClassSource))
				}
			}
		}},
		// ownReplaced: a function of the repository's own code that stands in a library's copy and that every contract
		// having it replaces: what code outside calls is the function replacing it, though another contract of the
		// library may offer this one.
		&heldAttr{Name: "ownReplaced", Carriers: kinds(KindCallable), Vocab: yesNo, Valid: yesNoValid, Asked: true,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindCallable {
					offered, has := gr.inherited[n]
					visit(yesNoOf(has && !offered))
				}
			}})
}

// ownCode reports whether function n is the repository's own code.
func (gr *Graph) ownCode(n uint32) bool {
	_, has := gr.inherited[n]
	return has || gr.classOf[n] == model.CodeClassSource
}

// ownCodePass is what one pass over the deployable contracts reads more than once.
type ownCodePass struct {
	lines   map[string]map[string]bool // per such contract the types it is made of
	gr      *Graph
	members map[string][]uint32      // a type's functions, of the types some contract has as a base
	slots   map[uint32]model.KeyHash // per such function the slot it fills; zero: none
	runs    map[uint32][]runs        // per function read, what its calls name
	of      map[string][]string      // per type its bases' keys that are held, in the order the language reads them
}

// runs is a function a call names itself (super false), or the candidates of a call of super.
type runs struct {
	to    []uint32
	super bool
}

// holdInherited holds the library's functions that are the repository's own (ownCode), one contract after another: the
// work is the functions each has from its bases, and their calls, read once each.
func (gr *Graph) holdInherited(ctx context.Context) error {
	p := newOwnCodePass(gr)
	if len(p.lines) == 0 {
		return nil
	}
	if err := p.readSlots(ctx); err != nil {
		return err
	}
	for key, line := range p.lines {
		p.contract(key, line)
	}
	return nil
}

// newOwnCodePass finds the contracts with a base in a library's copy and the functions of their types.
func newOwnCodePass(gr *Graph) *ownCodePass {
	gr.inherited = map[uint32]bool{}
	p := &ownCodePass{gr: gr, lines: map[string]map[string]bool{}, members: map[string][]uint32{}, slots: map[uint32]model.KeyHash{},
		runs: map[uint32][]runs{}, of: map[string][]string{}}
	for key, t := range gr.basesOf {
		if t.class != model.CodeClassSource || t.iface || t.abstract || len(t.bases) == 0 {
			continue
		}
		if line, library := p.line(key); library {
			p.lines[key] = line
			for k := range line {
				p.members[k] = nil
			}
		}
	}
	if len(p.lines) == 0 {
		return p
	}
	for n := range gr.classOf {
		k, inner := gr.typeOfMember(n)
		ms, asked := p.members[k]
		if inner || !asked {
			continue
		}
		p.members[k] = append(ms, n)
		p.slots[n] = model.KeyHash{}
		if kind := gr.kindOf(n); kind == model.CallableReceive || kind == model.CallableFallback {
			p.slots[n] = model.KeyHash{byte(kind)} // no member call names it: one of each kind in a contract
		}
	}
	return p
}

func (gr *Graph) kindOf(n uint32) model.CallableKind {
	if p, i, ok := gr.aggRow(n); ok && i < uint32(len(p.Metrics.Kind)) {
		return p.Metrics.Kind[i]
	}
	return model.CallableInvalid
}

// readSlots reads the slot of each function of members that a member call names.
func (p *ownCodePass) readSlots(ctx context.Context) error {
	_, err := p.gr.g.EachHierarchyPostings(ctx, func(h *model.HierarchyPostings) error {
		for r, kind := range h.Kind {
			if kind != model.HierarchyMember {
				continue
			}
			d, err := p.gr.postingDecl(&h.Units, &h.Strings, h.Unit[r], h.Key[r])
			if err != nil {
				return err
			}
			if n, ok := p.gr.repo[unitKey{d.Unit, d.Key}]; ok {
				if _, asked := p.slots[n]; asked {
					p.slots[n] = h.Sub[r]
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("memgraph: the slots of the functions contracts inherit: %w", err)
	}
	return nil
}

// line is type key and its bases, their bases included, and whether one is of a library's copy.
func (p *ownCodePass) line(key string) (line map[string]bool, library bool) {
	line = map[string]bool{key: true}
	for next := []string{key}; len(next) > 0; {
		k := next[len(next)-1]
		next = next[:len(next)-1]
		library = library || p.gr.basesOf[k].class == model.CodeClassVendored
		for _, b := range p.bases(k) {
			if !line[b] {
				line[b] = true
				next = append(next, b)
			}
		}
	}
	return line, library
}

func (p *ownCodePass) bases(key string) []string {
	bs, ok := p.of[key]
	if !ok {
		for _, b := range p.gr.basesOf[key].bases {
			if k := b.Package + "." + b.Base; p.gr.held(k) {
				bs = append(bs, k)
			}
		}
		p.of[key] = bs
	}
	return bs
}

func (gr *Graph) held(typ string) bool {
	_, ok := gr.basesOf[typ]
	return ok
}

// typeOfMember is the key of the type (basesOf) function n is declared in, "" for none, and whether it stands in
// another function of it: its own key without its last names.
func (gr *Graph) typeOfMember(n uint32) (typ string, inner bool) {
	for key := gr.keys[n]; ; inner = true {
		dot := strings.LastIndexByte(key, '.')
		if dot < 0 {
			return "", false
		}
		if key = key[:dot]; gr.held(key) {
			return key, inner
		}
	}
}

// contract marks what the contract key, made of the types of line, has from a library's copy: the functions no type
// before theirs replaces, the constructors, and the replaced ones a call of these names.
func (p *ownCodePass) contract(key string, line map[string]bool) {
	order := p.order(key)
	first := map[model.KeyHash]int{} // per slot the place of the first type filling it
	for k := range line {
		for _, n := range p.members[k] {
			if at, filled := first[p.slots[n]]; !filled || order[k] < at {
				first[p.slots[n]] = order[k]
			}
		}
	}
	var next []uint32
	own := map[uint32]bool{}
	add := func(n uint32) {
		if !own[n] {
			own[n] = true
			next = append(next, n)
		}
	}
	for k := range line {
		for _, n := range p.members[k] {
			s := p.slots[n]
			replaced := s != model.KeyHash{} && order[k] > first[s] && p.gr.visibility[n] != model.VisibilityPrivate
			if !replaced && p.gr.classOf[n] == model.CodeClassVendored {
				p.gr.inherited[n] = true
			}
			if !replaced || p.gr.kindOf(n) == model.CallableConstructor {
				add(n)
			}
		}
	}
	for len(next) > 0 {
		n := next[len(next)-1]
		next = next[:len(next)-1]
		if p.gr.classOf[n] == model.CodeClassVendored {
			if _, held := p.gr.inherited[n]; !held {
				p.gr.inherited[n] = false // run, and offered by no contract seen so far
			}
		}
		for _, r := range p.callees(n) {
			var to []uint32
			for _, t := range r.to {
				if k, _ := p.gr.typeOfMember(t); line[k] {
					to = append(to, t)
				}
			}
			if r.super && len(to) > 1 {
				from, _ := p.gr.typeOfMember(n)
				to = p.after(to, order, order[from])
			}
			for _, t := range to {
				add(t)
			}
		}
	}
}

// order is the place of each type in the linearisation of type key; empty where the language gives none: then
// no function is known to be replaced.
func (p *ownCodePass) order(key string) map[string]int {
	lin, _, _ := model.Linearise(key, p.bases, p.gr.held, nil)
	at := make(map[string]int, len(lin))
	for i, k := range lin {
		at[k] = i
	}
	return at
}

// after is the function of to whose type is the first after place from in order; every one of to where order is empty.
func (p *ownCodePass) after(to []uint32, order map[string]int, from int) []uint32 {
	if len(order) == 0 {
		return to
	}
	var first []uint32
	least := len(order)
	for _, t := range to {
		k, _ := p.gr.typeOfMember(t)
		if at := order[k]; at > from && at < least {
			first, least = []uint32{t}, at
		}
	}
	return first
}

// callees are what the calls of function n name, a function itself or as super, and the functions made in n.
func (p *ownCodePass) callees(n uint32) []runs {
	if out, read := p.runs[n]; read {
		return out
	}
	gr := p.gr
	var out []runs
	gr.Rev.Edges(n, FamLexicalParent, func(r uint32) { out = append(out, runs{to: []uint32{gr.Rev.To[r]}}) })
	if gr.Fn(n) && gr.fns[n].b != nil {
		f := gr.fns[n]
		o := &f.b.Ops
		for i, k := range o.Kind {
			if k == model.OpFuncRef && model.FuncRefForm(o.Sub[i]) == model.FuncRefMethodValue {
				// a function passed as a value, by its base's name or as one nothing replaces: whoever has it calls it
				gr.Fwd.Edges(f.value(uint32(i)), graphaccess.FamLink, func(r uint32) {
					if x := gr.Fwd.To[r]; callKinds[gr.Fwd.Kind[r]] && gr.Kinds[x] == KindCallable && gr.Fn(x) {
						out = append(out, runs{to: []uint32{x}})
					}
				})
			}
			if k != model.OpCall {
				continue
			}
			ref, ok := f.b.CallOperand(model.OpIx(i), 0)
			super := ok && uint32(ref) < uint32(len(o.Kind)) && o.Kind[ref] == model.OpFuncRef && model.FuncRefForm(o.Sub[ref]) == model.FuncRefSuper
			gr.Fwd.Edges(f.value(uint32(i)), graphaccess.FamLink, func(r uint32) {
				x := gr.Fwd.To[r]
				switch {
				case !callKinds[gr.Fwd.Kind[r]] || gr.Kinds[x] != KindCallable:
				case gr.Fn(x):
					out = append(out, runs{to: []uint32{x}})
				case super:
					c := runs{super: true}
					gr.Fwd.Edges(x, graphaccess.FamCall, func(r uint32) { c.to = append(c.to, gr.Fwd.To[r]) })
					out = append(out, c)
				}
			})
		}
	}
	p.runs[n] = out
	return out
}
