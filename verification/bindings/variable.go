package bindings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// variable is a variable that a function shares with functions made in it: a state, for each of them may write it before
// another reads it. Only one that is declared once in a run of its function is modelled: of one that is declared in a loop
// there is a new one in each round, and which of them a function has is not known.
type variable struct {
	key    string // of its state; the same in every function that has it
	of     model.Subject
	home   named             // the function that declares it
	given  map[string]object // the operations of this function that give it a value, or have it from the one around
	from   string            // of these, the one that has it from there
	inner  []named           // the functions made in this one that share it
	reads  bool              // a variable of its name that is read in this function is this one
	once   bool              // one operation alone gives it a value, whichever function has it
	copy   bool              // this function has a copy of it, and writes only that
	refers bool              // something may write it that is not in given or in a function of inner: by a reference to it, or since the graph does not know all
}

type capture struct {
	Local  string `json:"local"`
	Mode   string `json:"mode"`
	Inside struct {
		ID    string `json:"id"`
		Owner struct {
			named
			Ops list[toucher] `json:"ops"` // where it gives a local a value, takes a reference to one, or makes a function
		} `json:"owner"`
	} `json:"inside"`
	Definitions list[definition] `json:"definitions"`
}

type ofLocal struct {
	Local string `json:"local"`
}

type toucher struct {
	ofLocal
	Op       string    `json:"op"`
	Captures []ofLocal `json:"captures"`
}

type definition struct {
	object
	Owner named `json:"owner"`
}

// shares says whether both functions have the one variable, and the graph says what gives it a value. A copy is as good as the variable
// where one operation alone gives that its value.
func (k *capture) shares() bool {
	line, _ := Of(Captures, k.Mode)
	return k.Local != "" && len(k.Definitions.Rows) > 0 && (line.Acts == model.Read || k.copies() && k.Definitions.Complete && len(k.Definitions.Rows) == 1)
}

func (k *capture) copies() bool {
	line, _ := Of(Captures, k.Mode)
	return line.Keeps
}

// writes says whether the function that is made there may write the variable: itself, or one made in it.
func (k *capture) writes() bool {
	line, _ := Of(Captures, k.Mode)
	it := func(o ofLocal) bool { return o.Local == k.Local || o.Local == "" }
	return line.Acts == model.Read && (!k.Inside.Owner.Ops.Complete || slices.ContainsFunc(k.Inside.Owner.Ops.Rows, func(o toucher) bool {
		return o.Op != "Closure" && it(o.ofLocal) || slices.ContainsFunc(o.Captures, it)
	}))
}

// outer are the variables that the function shares with the one around it, by name. That one is made first.
func (c *Code) outer(ctx context.Context, ask Ask, row *functionRow) (map[string]*variable, error) {
	out := map[string]*variable{}
	for _, k := range row.Captures {
		if !k.shares() {
			continue
		}
		around, err := c.function(ctx, ask, k.Definitions.Rows[0].Owner)
		if errors.Is(err, errNoFlow) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, v := range around.shared {
			if v.has(&k) && (!k.copies() || v.once) {
				out[k.Local] = &variable{once: v.once, copy: k.copies(), key: v.key, of: v.of, home: v.home, given: map[string]object{k.Inside.ID: {}}, from: k.Inside.ID, refers: !k.Definitions.Complete}
			}
		}
	}
	return out, nil
}

// has says whether what gives the captured variable a value gives it to this one.
func (v *variable) has(k *capture) bool {
	_, is := v.given[k.Definitions.Rows[0].ID]
	return is
}

// share finds the variables that the function shares: outer with the one around it, and those that functions made in it have.
func (b *builder) share(outer map[string]*variable) {
	for name, v := range outer {
		if b.declares(name) {
			continue // another variable of the name hides it, from where on is not known
		}
		if v.copy && b.valued(name) > 1 {
			continue // it does not keep what it was given
		}
		for _, ops := range b.blocks {
			for _, o := range ops {
				if o.assigns() && o.Local == name {
					v.given[o.ID] = object{ID: o.ID, Place: o.Place}
				}
			}
		}
		b.shared = append(b.shared, v)
	}
	for _, ops := range b.blocks {
		for _, o := range ops {
			for i := range o.Captures {
				if k := &o.Captures[i]; k.shares() && (!k.copies() || b.once(k.Local)) {
					b.captured(k)
				}
			}
		}
	}
	slices.SortFunc(b.shared, func(x, y *variable) int { return strings.Compare(x.key, y.key) })
	for _, v := range b.shared {
		v.reads = true
		for _, ops := range b.blocks {
			for _, o := range ops {
				_, gives := v.given[o.ID]
				v.reads = v.reads && (gives || !o.assigns() || o.Local != v.of.Name)
				v.refers = v.refers || o.Op == "AddrLocal" && o.Local == v.of.Name
			}
		}
	}
}

// valued is how many operations of the function give the local a value.
func (b *builder) valued(name string) (n int) {
	for _, ops := range b.blocks {
		for _, o := range ops {
			if o.assigns() && o.Local == name {
				n++
			}
		}
	}
	return n
}

// once says whether the local gets its value from one operation alone: no other in this function gives it one, none in a function made
// here, and nothing has a reference to it.
func (b *builder) once(name string) bool {
	return b.valued(name) == 1 && !b.anytime()[name]
}

func (b *builder) declares(name string) bool {
	return slices.ContainsFunc(b.blocks, func(ops []*placed) bool {
		return slices.ContainsFunc(ops, func(o *placed) bool { return o.Local == name && (o.Op == "Define" || o.Op == "Param") })
	})
}

func (b *builder) captured(k *capture) {
	for _, v := range b.shared {
		if v.has(k) {
			v.inner, v.refers = append(v.inner, k.Inside.Owner.named), v.refers || !k.Definitions.Complete
			return
		}
	}
	v := &variable{once: b.once(k.Local), home: b.row.named, given: map[string]object{}, inner: []named{k.Inside.Owner.named}, refers: !k.Definitions.Complete}
	for _, d := range k.Definitions.Rows {
		o := b.ops[d.ID]
		if o == nil || o.Op == "CaptureIn" || o.Op != "Assign" && b.again(o.block) {
			return // it is of the function around, or there is a new one in each round
		}
		v.given[d.ID] = object{ID: o.ID, Place: o.Place}
	}
	first := slices.MinFunc(k.Definitions.Rows, func(x, y definition) int {
		return comparePlaces(b.ops[x.ID], b.ops[y.ID])
	})
	v.of = model.Subject{Type: "Variable", Key: v.home.key(), Name: k.Local, Place: b.ops[first.ID].Place}
	v.key = fmt.Sprintf("Variable %s %s %s", v.home.key(), k.Local, b.ops[first.ID].number)
	b.shared = append(b.shared, v)
}

// again says whether control may come to the block more than once in one run.
func (b *builder) again(block int) bool {
	for head := range b.order.Back {
		if len(b.order.Back[head]) > 0 {
			for in := range b.order.Loop(head) {
				if in == block {
					return true
				}
			}
		}
	}
	return false
}

// sharing is what the operation does to a variable that functions share; it does "" where it does nothing to one. A read of which
// the graph says what gave it its value is none.
func (b *builder) sharing(o *placed) act {
	a := act{of: o, state: model.None}
	for _, v := range b.shared {
		if v.of.Name != o.Local {
			continue
		}
		_, gives := v.given[o.ID]
		switch {
		case o.Op == "CaptureIn" && gives:
			a.does = model.Read
		case gives:
			a.does = model.Write
		case o.Op == "Use" && v.reads && (o.otherGave() || b.loose[o.Local]):
			a.does = model.Read
		default:
			continue
		}
		a.state = b.stateOf(v.key, model.State{Of: v.of, Is: anything, Run: true}, v.key)
		return a
	}
	return a
}

// anytime are the locals that other code may write whatever this function gives them, and whenever: those that a function made
// here writes, and those that a reference is taken of. Where the reference goes is not looked at: what is given it may keep
// it, or start a function with it that still runs when this one goes on.
func (b *builder) anytime() map[string]bool {
	out := map[string]bool{}
	for _, ops := range b.blocks {
		for _, o := range ops {
			for i := range o.Captures {
				if k := &o.Captures[i]; k.writes() {
					out[k.Local] = true
				}
			}
			if o.Op == "AddrLocal" {
				out[o.Local] = true
			}
		}
	}
	return out
}

// otherGave says whether the graph knows of a read of a variable only that other code may have given it its value.
func (o *placed) otherGave() bool {
	return slices.ContainsFunc(o.Definitions, func(by definedBy) bool {
		line, _ := Of(Definitions, by.Reason)
		return !line.Keeps
	})
}

// writersOf are who writes the variable, over all the functions that share it.
func (c *Code) writersOf(ctx context.Context, ask Ask, v *variable) (*touchers, error) {
	out := &touchers{whole: true}
	seen := map[string]bool{}
	for next := []named{v.home}; len(next) > 0; next = next[1:] {
		if seen[next[0].key()] {
			continue
		}
		seen[next[0].key()] = true
		f, err := c.function(ctx, ask, next[0])
		if errors.Is(err, errNoFlow) {
			out.whole = false
			continue
		}
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(f.shared, func(own *variable) bool { return own.key == v.key })
		if i < 0 {
			out.whole = false
			continue
		}
		own := f.shared[i]
		out.whole = out.whole && !own.refers
		for _, o := range own.given {
			if o.ID != "" {
				out.writers = append(out.writers, touch{ID: o.ID, Place: o.Place, Owner: next[0], reads: o.ID == own.from})
			}
		}
		next = append(next, own.inner...)
	}
	slices.SortFunc(out.writers, func(x, y touch) int { return strings.Compare(x.ID, y.ID) })
	return out, nil
}
