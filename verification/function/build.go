package function

import (
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// builder makes the model of one function.
type builder struct {
	*Function
	says    dialect
	binds   bool // the types the code declares hold: a language that counts without bound or by floating numbers does not say so
	order   *model.Order
	loops   []map[int]bool // per block the loop it is the head of
	ops     map[string]*placed
	blocks  [][]*placed
	members map[string][]*placed // by value identity
	made    map[string]int       // the values already made, by what they are
	values  map[string]int       // of an operation
	held    map[held]int         // of a name at the start of a block
	truths  map[string]int       // of a condition where control leaves a block
	assigns []map[string]bool    // the names each block assigns
	types   map[string]Domain    // of a name: the domain of all its reads, Other where they differ
	users   map[string][]*placed // the operators that use an operation
	firsts  map[string][]string  // of a name: the places of the assignments to it before which it had no value
}

// placed is an operation with where it stands.
type placed struct {
	*operation
	block, at int
	number    string // its own in the function
}

type held struct {
	block int
	name  string
}

// none is no value: no assignment to the name is seen.
const none = -1

// model makes the function's model. Places are its operations that may panic in one of the ways given, and Calls those
// asked for.
func (ls Languages) model(of *flowOf, panics []string, calls []*callRow) (*Function, error) {
	f := &Function{Name: of.Name, Language: text(of.Language), Complete: of.Flow.Complete && len(of.Flow.Gaps) == 0}
	for _, g := range of.Flow.Gaps {
		f.Gaps = append(f.Gaps, Gap{Reason: strings.TrimSpace(g.Kind + " " + g.Reason + " " + text(g.At)), Place: text(g.Place), Read: text(g.Read)})
	}
	for _, short := range []bool{!of.Flow.Blocks.whole(), !of.Flow.Edges.whole()} {
		if short {
			f.lacks("the graph's list of its blocks or ways is not whole", "")
		}
	}
	b := &builder{Function: f, says: ls.of(f.Language), ops: map[string]*placed{}, members: map[string][]*placed{}, made: map[string]int{},
		values: map[string]int{}, held: map[held]int{}, truths: map[string]int{}, users: map[string][]*placed{}, types: map[string]Domain{}, firsts: map[string][]string{}}
	b.binds = b.says.all("Wraps", "Fails", "FailsOrWraps", "UndefinedWhenSigned")
	if err := b.place(of.Flow); err != nil {
		return nil, err
	}
	edges := of.Flow.Edges.Rows
	b.lead(edges)
	for _, ops := range b.blocks {
		for _, o := range ops {
			b.Paused = b.Paused || text(o.Op) == "Yield"
			if slices.ContainsFunc(o.MayPanic, func(p string) bool { return slices.Contains(panics, p) }) {
				b.Places = append(b.Places, b.failure(o))
			}
		}
	}
	for _, c := range calls {
		o := b.ops[c.ID]
		if o == nil {
			b.lacks("a call that leads to the place is in none of its blocks", c.Place)
			continue
		}
		call := Call{ID: c.ID, Place: o.Place, Block: o.block, Past: b.past(o), At: o.at, Args: map[int]int{}, Sure: c.sure}
		for _, position := range slices.Sorted(maps.Keys(c.args)) {
			if arg := b.ops[c.args[position]]; arg != nil && b.precedes(arg, o) {
				call.Args[position] = b.value(arg)
			}
		}
		b.Calls = append(b.Calls, call)
	}
	return f, nil
}

func (l list[T]) whole() bool { return l.Complete && len(l.Rows) == l.Total }

func (f *Function) lacks(reason, place string) {
	f.Complete = false
	f.Gaps = append(f.Gaps, Gap{Reason: reason, Place: place})
}

// place numbers the blocks, the entry first, and their operations.
func (b *builder) place(of *flow) error {
	rows := slices.Clone(of.Blocks.Rows)
	if of.Entry == nil {
		b.lacks("the graph does not say where it begins", "")
	} else if i := slices.IndexFunc(rows, func(r block) bool { return r.ID == of.Entry.ID }); i < 0 {
		return fmt.Errorf("its entry %s is no block of it", of.Entry.ID)
	} else {
		first := rows[i]
		rows = slices.Insert(slices.Delete(rows, i, i+1), 0, first)
	}
	for i, r := range rows {
		b.Blocks = append(b.Blocks, Block{ID: r.ID})
		var ops []*placed
		assigns := map[string]bool{}
		for at := range r.Ops {
			o := &placed{operation: &r.Ops[at], block: i, at: at}
			o.number = o.ID[strings.LastIndexByte(o.ID, ':')+1:]
			if b.ops[o.ID] != nil {
				return fmt.Errorf("the operation %s is in it twice", o.ID)
			}
			b.ops[o.ID] = o
			if id := text(o.ValueIdentity); id != "" {
				b.members[id] = append(b.members[id], o)
			}
			if text(o.Op) == "Operator" {
				for _, x := range o.Operands {
					b.users[x.Op.ID] = append(b.users[x.Op.ID], o)
				}
			}
			if name := text(o.Local); text(o.Op) == "Use" {
				if of, read := b.types[name]; read && !of.Same(b.domain(o)) {
					b.types[name] = Domain{Kind: Other}
				} else {
					b.types[name] = b.domain(o)
				}
			}
			if o.gives() {
				assigns[text(o.Local)] = true
			}
			ops = append(ops, o)
		}
		b.blocks, b.assigns = append(b.blocks, ops), append(b.assigns, assigns)
	}
	return nil
}

// gives says whether the operation gives a local a value.
func (o *placed) gives() bool {
	return slices.Contains([]string{"Param", "CaptureIn", "Define", "Assign"}, text(o.Op)) && text(o.Local) != ""
}

// lead makes the ways between the blocks, and orders the blocks by them.
func (b *builder) lead(edges []edge) {
	number := map[string]int{}
	for i, block := range b.Blocks {
		number[block.ID] = i
	}
	in := make([][]model.Into, len(b.Blocks))
	out := make([]int, len(b.Blocks)) // the ways that leave each block at its end
	for i, e := range edges {
		if e.Resumes != nil {
			if to, ok := number[e.Resumes.ID]; ok {
				in[to] = append(in[to], model.Into{From: Nowhere, Edge: i})
			}
		}
		if e.To == nil {
			continue
		}
		from, hasFrom := number[e.From.ID]
		to, hasTo := number[e.To.ID]
		if !hasFrom || !hasTo {
			b.lacks("a way leads from or to a block that is not listed", "")
			continue
		}
		in[to] = append(in[to], model.Into{From: from, Edge: i, Raises: !e.Exact})
		if e.Exact {
			out[from]++
		}
	}
	b.order = model.Ordered(in)
	if t := b.order.Tangled; t >= 0 {
		b.lacks("a loop is entered at more than one block", b.placeOf(t))
	}
	for i := range b.Blocks {
		b.Blocks[i].Place = b.placeOf(i)
		b.loops = append(b.loops, b.order.Loop(i))
	}
	for i, ws := range b.order.Ways {
		for _, w := range ws {
			way := Way{From: w.From, When: Always, MayRaise: w.Raises}
			if w.From != Nowhere {
				way.When, way.Is = b.decides(edges[w.Edge], w.From, out[w.From])
			}
			b.Blocks[i].In = append(b.Blocks[i].In, way)
		}
	}
	for i, ops := range b.blocks {
		for _, o := range ops {
			if v, ok := b.stopping(o); ok {
				b.Blocks[i].Runs = append(b.Blocks[i].Runs, v)
			}
		}
	}
}

// stopping is the value of the operation if its overflow stops control.
func (b *builder) stopping(o *placed) (int, bool) {
	if !slices.ContainsFunc(o.MayPanic, func(p string) bool { return p == overflows || p == overflowsByBuild }) {
		return none, false
	}
	v := b.value(o)
	return v, b.Values[v].Overflow == Stops || b.Values[v].Overflow == WrapsStops
}

// placeOf is the place of the first operation of the block, "" where it has none.
func (b *builder) placeOf(block int) string {
	if ops := b.blocks[block]; len(ops) > 0 {
		return ops[0].Place
	}
	return ""
}

// decides is the truth that decides the way of an edge that leaves the block from beside others, and on which side of it.
func (b *builder) decides(e edge, from, others int) (when int, is bool) {
	is = e.Kind == "CTrue"
	switch {
	case e.Condition != nil && (is || e.Kind == "CFalse"):
		return b.truthOf(e.Condition, from), is
	case others > 1 && e.Exact:
		return b.unknown(Value{Of: Domain{Kind: Truth}, Cause: Untold, Source: e.Kind, Places: placesOf(b.placeOf(from))}, "way "+strconv.Itoa(from)+" "+e.To.ID+" "+e.Kind), true
	}
	return Always, false
}

// past is how many operations before o in its block stop control where they overflow.
func (b *builder) past(o *placed) int {
	n := 0
	for _, before := range b.blocks[o.block][:o.at] {
		if _, ok := b.stopping(before); ok {
			n++
		}
	}
	return n
}

func placesOf(place string) []string {
	if place == "" {
		return nil
	}
	return []string{place}
}

// failure is what makes the operation fail: a division fails if what it divides by is 0.
func (b *builder) failure(o *placed) Failure {
	out := Failure{ID: o.ID, Place: o.Place, Block: o.block, Past: b.past(o), At: o.at}
	left, right := b.ops[o.operandAt(0)], b.ops[o.operandAt(1)]
	if text(o.Op) != "Operator" || !slices.Contains([]string{"Quo", "Rem"}, text(o.Sub)) || left == nil || right == nil {
		out.If = b.unknown(Value{Of: Domain{Kind: Truth}, Cause: NotRead, Source: strings.TrimSpace(text(o.Op) + " " + text(o.Sub)), Places: []string{o.Place}}, "fails "+o.ID)
		return out
	}
	of, by := b.value(left), b.value(right)
	out.Numbers = []int{of, by}
	out.ByNoNumber = b.Values[of].Of.Kind == NoNumber || b.Values[by].Of.Kind == NoNumber
	switch {
	case out.ByNoNumber:
		out.If = b.constant(Domain{Kind: Truth}, "false")
	case b.Values[by].Of.Kind == Truth: // where a truth value counts as a number, false is 0
		out.If = b.make(Value{Does: Neither, Of: Domain{Kind: Truth}, Args: []int{by}})
	default:
		out.If = b.make(Value{Does: Eq, Of: Domain{Kind: Truth}, Args: []int{b.asNumber(by), b.zero(unbounded)}})
	}
	return out
}

// asNumber is the value where it is known to be used as a number: of a constant of a type the graph only names, that number.
func (b *builder) asNumber(v int) int {
	if of := b.Values[v]; of.Does == Constant && of.Of.Kind == Other {
		if _, ok := new(big.Rat).SetString(of.Constant); ok {
			return b.constant(Domain{Kind: Number}, of.Constant)
		}
	}
	return v
}

// make is the value v, which is one with any other made of the same.
func (b *builder) make(v Value) int {
	return b.unknown(v, fmt.Sprintf("%s %v %v %q %s", v.Does, v.Of, v.Args, v.Constant, v.Overflow))
}

func (b *builder) constant(of Domain, literal string) int {
	return b.make(Value{Does: Constant, Of: of, Constant: literal})
}

func (b *builder) zero(of Domain) int { return b.constant(of, strconv.Itoa(0)) }

// unknown is the value v, which is one with any other of the same key. An operation left out is Unknown.
func (b *builder) unknown(v Value, key string) int {
	if at, ok := b.made[key]; ok {
		return at
	}
	if v.Does == "" {
		v.Does = Unknown
	}
	b.Values = append(b.Values, v)
	b.made[key] = len(b.Values) - 1
	return len(b.Values) - 1
}
