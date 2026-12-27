package callertest

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// through are the edges a value passes unchanged: a use to what it reads, a parameter to its argument within the answer's own
// calls, a call to what it returns, a local where branches meet to what each gave it.
var through = []string{"def", "merge input", "argument", "capture", "result", "returned"}

// endsOf are the values v can be, by what makes each: past copies, parameters, results and conversions.
func (a *answer) endsOf(v string) []string {
	if out, ok := a.ends[v]; ok {
		return out
	}
	var out []string
	seen := map[string]bool{v: true}
	for todo := []string{v}; len(todo) > 0; {
		x := todo[0]
		todo = todo[1:]
		if a.message(x) { // in the message msg.sender is this contract: what f reads there is not this caller's
			out = append(out, x)
			continue
		}
		var next []string
		for _, via := range through {
			next = append(next, a.to(via, x)...)
		}
		if a.attr(x, "op") == "Convert" {
			next = append(next, a.to("operand", x)...)
		}
		if len(next) == 0 {
			out = append(out, x)
		}
		for _, n := range next {
			if !seen[n] {
				seen[n] = true
				todo = append(todo, n)
			}
		}
	}
	a.ends[v] = out
	return out
}

// identity is whose identity v can be ("" for nobody's).
func (a *answer) identity(v string) Whose {
	for _, e := range a.endsOf(v) {
		if w := a.returnsIdentity(e); w != "" {
			return w
		}
		for _, in := range a.attrs(e, "inputSources") {
			switch in {
			case "Principal":
				return Caller
			case "Signer":
				return Signer
			}
		}
	}
	return ""
}

// ofCaller reports whether the caller has a part in what condition p tests, however it comes to it.
func (a *answer) ofCaller(p string) bool {
	return slices.ContainsFunc(a.parts(p, true), a.isPrincipal) || a.readsStored(a.parts(p, true))
}

// passedOn is ofCaller but for what another contract answers when it is given the caller (msg.sender.call{value: n}("")).
func (a *answer) passedOn(p string) bool {
	return slices.ContainsFunc(a.parts(p, false), a.isPrincipal) || a.readsStored(a.parts(p, false))
}

func (a *answer) isPrincipal(x string) bool {
	in := a.attrs(x, "inputSources")
	return x == unseenWrite || slices.Contains(in, "Principal") || slices.Contains(in, "Signer") || a.returnsOfCaller(x)
}

// returnsIdentity is whose identity library call c returns (_msgSender()), by every summary of it; "" for nobody's.
func (a *answer) returnsIdentity(c string) Whose {
	var who Whose
	for i, s := range a.library[c] {
		l := &libraryCall{answer: a, at: c, x: a.operands("operand", c)}
		w := l.identity(s.Results[0])
		if w == "" || i > 0 && w != who {
			return ""
		}
		who = w
	}
	return who
}

// returnsOfCaller reports whether the caller has a part in what library call c returns, other than by what it is handed.
func (a *answer) returnsOfCaller(c string) bool {
	return slices.ContainsFunc(a.library[c], func(s *query.CallSummary) bool {
		for _, v := range s.Results {
			if readsCaller(v) {
				return true
			}
		}
		return false
	})
}

// readsCaller reports whether the callee's own msg.sender or tx.origin is in v.
func readsCaller(v *query.LibraryValue) bool {
	if v.Kind == query.LibraryResult && strings.HasSuffix(v.Pkg, ":builtin") && (v.Recv+"."+v.Name == "msg.sender" || v.Recv+"."+v.Name == "tx.origin") {
		return true
	}
	return slices.ContainsFunc(v.Of, readsCaller)
}

// part is a value or condition that has a part in another; member is what is read of it, where it is an object ("" for all of it).
type part struct{ at, member string }

// parts are the values and conditions that have a part in what condition or value p is: what it is made of, what the memory it reads was
// given, and the conditions that choose between several. With calls, what is handed to another contract has a part in its answer.
func (a *answer) parts(p string, calls bool) []string {
	k := p + "\x00" + strconv.FormatBool(calls)
	if _, ok := a.made[k]; !ok {
		a.made[k] = a.partsOf(p, calls)
	}
	return a.made[k]
}

func (a *answer) partsOf(p string, calls bool) []string {
	seen, listed := map[part]bool{{at: p}: true}, map[string]bool{p: true}
	out := []string{p}
	todo := []part{{at: p}}
	add := func(member string, next ...string) {
		for _, n := range next {
			if k := (part{n, member}); !seen[k] {
				seen[k] = true
				todo = append(todo, k)
			}
			if !listed[n] {
				listed[n] = true
				out = append(out, n)
			}
		}
	}
	for ; len(todo) > 0; todo = todo[1:] {
		x := todo[0]
		add("", a.deciders(x.at)...)
		add("", a.to("joins", x.at)...)
		add("", a.to("compares", x.at)...)
		add("", a.to("chosen by", x.at)...)
		for _, via := range through {
			add(x.member, a.to(via, x.at)...)
		}
		ops, op := a.operands("operand", x.at), a.attr(x.at, "op")
		if x.member != "" || op == "ConstructObject" || op == "ConstructCollection" {
			for _, w := range a.writes(x) {
				if w == unseenWrite {
					add("", w)
				}
				for slot, o := range a.operands("operand", w) {
					if slot != 0 { // the object itself
						add("", o)
					}
				}
			}
		}
		switch {
		case op == "FieldRead":
			add(a.attr(x.at, "field"), ops[0])
			delete(ops, 0)
		case op == "Convert" || op == "Merge":
			for _, o := range ops {
				add(x.member, o)
			}
			continue
		case op == "OpaqueCall" || op == "Call" && a.attr(x.at, "internalCall") == "no":
			if !calls {
				continue
			}
		}
		for _, o := range ops {
			add("", o)
		}
		if readsMemory[builtin(a.attr(x.at, "callee"))] {
			for _, w := range a.storesBeside(x.at) {
				add("", a.to("operand", w)...)
			}
		}
	}
	return slices.DeleteFunc(out, func(n string) bool { return n == "" })
}

// unseenWrite stands, among the writes into an object, for those of a function the answer does not enter: they may be of the caller.
const unseenWrite = "?"

// handedOn are the values given to a function that is a value itself: which one runs is not followed, and it may write into an object.
func (a *answer) handedOn() map[string]bool {
	if a.handed == nil {
		a.handed = map[string]bool{}
		for c, es := range a.out["operand"] {
			if a.attr(c, "op") != "Call" || a.attr(c, "dispatch") != "function_value" {
				continue
			}
			for _, e := range es {
				a.handed[e.To] = true
			}
		}
	}
	return a.handed
}

// writes are the writes into object x, wherever the answer sees it go: those of the member read of it, or of any where that is not one
// field. When each runs is not asked.
func (a *answer) writes(x part) []string {
	var out []string
	in := part{at: x.at} // a member there is set once the member read is entered: all that is written in it counts
	seen := map[part]bool{in: true}
	for todo := []part{in}; len(todo) > 0; todo = todo[1:] {
		at := todo[0]
		wanted := func(n string) bool {
			f := a.attr(n, "field")
			return at.member != "" || x.member == "" || f == "" || f == x.member
		}
		if a.handedOn()[at.at] {
			out = append(out, unseenWrite)
		}
		for _, w := range a.to("written at", at.at) {
			if wanted(w) && !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
		for _, n := range a.to("goes to", at.at) {
			k := part{n, at.member}
			if op := a.attr(n, "op"); op == "FieldRead" || op == "ElemRead" {
				if !wanted(n) {
					continue
				}
				k.member = "in"
			}
			if !seen[k] {
				seen[k] = true
				todo = append(todo, k)
			}
		}
	}
	return out
}

// deciders are the conditions that choose which of several values x is: those of the branches its alternatives stand past, but for a
// branch that all of them stand past on one side, and for one whose other side reverts (a require in a loop's body): it chooses no value.
func (a *answer) deciders(x string) []string {
	alts := append(a.to("merge input", x), a.to("returned", x)...)
	if a.attr(x, "op") == "Merge" && len(a.to("chosen by", x)) == 0 {
		alts = append(alts, a.to("operand", x)...)
	}
	if len(alts) < 2 {
		return nil
	}
	var past []map[string]bool
	open := map[string]bool{x: true}
	for _, v := range alts {
		if g, ok := a.chosenPast(v, open); ok {
			past = append(past, g)
		}
	}
	var out []string
	for i, g := range past {
		for b, side := range g {
			p := first(a.to("chosen as", b))
			if p == "" || slices.Contains(out, p) || a.reverts(b, !side) {
				continue
			}
			for j, h := range past {
				if other, passed := h[b]; i != j && (!passed || other != side) {
					out = append(out, p)
					break
				}
			}
		}
	}
	return out
}

// reverts reports whether a run that takes side of branch b reverts, with no other branch deciding it.
func (a *answer) reverts(b string, side bool) bool {
	if a.refused == nil {
		a.refused = map[string]map[bool]bool{}
		for at, es := range a.out["past"] {
			if a.attr(at, "exit") != "Panic" {
				continue
			}
			for _, e := range es {
				if e.EdgeKind != "CTrue" && e.EdgeKind != "CFalse" {
					continue
				}
				if a.refused[e.To] == nil {
					a.refused[e.To] = map[bool]bool{}
				}
				a.refused[e.To][e.EdgeKind == "CTrue"] = true
			}
		}
	}
	return a.refused[b][side]
}

// chosenPast are the branches value v stands past, each with its side: of a local where branches meet, those all it can be stand past.
// ok is false for one that is being asked (a value of the round before, in a loop).
func (a *answer) chosenPast(v string, open map[string]bool) (map[string]bool, bool) {
	if b := first(a.to("chosen in", v)); b != "" {
		out := map[string]bool{}
		for near := a.out["chosen past"][b]; len(near) > 0; near = a.out["chosen past"][near[0].To] {
			if k := near[0].EdgeKind; k == "CTrue" || k == "CFalse" {
				out[near[0].To] = k == "CTrue"
			}
		}
		return out, true
	}
	if open[v] {
		return nil, false
	}
	open[v] = true
	var out map[string]bool
	for _, in := range a.to("merge input", v) {
		g, ok := a.chosenPast(in, open)
		switch {
		case !ok:
		case out == nil:
			out = maps.Clone(g)
		default:
			maps.DeleteFunc(out, func(b string, side bool) bool {
				other, passed := g[b]
				return !passed || other != side
			})
		}
	}
	return out, out != nil
}

// writtenElsewhere reports whether a value condition p tests is the result of a function whose body runs under a modifier: the body
// writes the result from there, which the answer does not follow back to it.
func (a *answer) writtenElsewhere(p string) bool {
	return slices.ContainsFunc(a.parts(p, true), func(x string) bool {
		return slices.ContainsFunc(a.to("returned", x), func(v string) bool {
			return slices.ContainsFunc(a.out["def"][v], func(e query.Edge) bool {
				return e.Evidence == query.Candidate && a.attr(e.To, "op") != "CaptureIn"
			})
		})
	})
}

// readsMemory are the builtins of assembly whose result is made of what the function put in memory before.
var readsMemory = map[string]bool{"yul.keccak256": true, "yul.mload": true, "yul.call": true, "yul.staticcall": true, "yul.delegatecall": true,
	"yul.callcode": true, "yul.create": true, "yul.create2": true}

// builtin is the name of the language's function callee, as assembly or Solidity writes it; "" for any other.
func builtin(callee string) string {
	_, name, _ := strings.Cut(callee, ":builtin.")
	return name
}

// delegates reports whether callee runs another account's code as this contract's own.
func delegates(callee string) bool {
	name := last(builtin(callee))
	return name == "delegatecall" || name == "callcode"
}

// storesBeside are the assembly stores into memory of the function that call c stands in.
func (a *answer) storesBeside(c string) []string {
	if a.inside == nil {
		a.inside = map[string]string{}
		for fn, es := range a.out["calls at"] {
			for _, e := range es {
				a.inside[e.To] = fn
			}
		}
	}
	return slices.DeleteFunc(a.to("calls at", a.inside[c]), func(w string) bool { return builtin(a.attr(w, "callee")) != "yul.mstore" })
}

// operands are the values operation or condition x takes by slot.
func (a *answer) operands(via, x string) map[uint32]string {
	out := map[uint32]string{}
	for _, e := range a.out[via][x] {
		out[e.Slot] = e.To
	}
	return out
}

// leaf is condition p, which joins no other, where side lets the call on.
func (a *answer) leaf(p string, side bool) *Test {
	t := &Test{Node: p, Side: &side}
	x := a.operands("compares", p)
	op, lit := a.attr(p, "predOp"), a.attr(p, "lit")
	if a.attr(p, "pred") == "Truth" && len(x) > 0 { // of a value a comparison made: what is compared
		if es := a.endsOf(x[0]); len(es) == 1 {
			if of := a.to("chosen by", es[0]); len(of) == 1 { // a && b, a || b: the tests it joins
				return a.test(of[0], side)
			}
			if sub := a.attr(es[0], "opSub"); comparison(sub) {
				x, op, lit = a.operands("operand", es[0]), sub, ""
			}
		}
	}
	if a.writtenElsewhere(p) {
		return a.notRead(p, "what the body under a modifier returns to "+a.condition(p)+" is not told")
	}
	if a.readsStored(a.parts(p, true)) {
		return a.notRead(p, a.condition(p)+" reads what this call may have written the caller to")
	}
	if a.identified(t, x, op, lit, side) {
		return t
	}
	if a.ofCaller(p) {
		return a.notRead(p, "how the caller has a part in "+a.condition(p)+" is not told")
	}
	t.Kind, t.Place = Condition, a.condition(p)
	return t
}

func comparison(op string) bool {
	return slices.Contains([]string{"Eq", "Ne", "Lt", "Le", "Gt", "Ge"}, op)
}

// identified fills t where the test is one of the forms an identity is tested in.
func (a *answer) identified(t *Test, x map[uint32]string, op, lit string, side bool) bool {
	left, right := x[0], x[1]
	if left == "" {
		return false
	}
	t.Kind, t.TellsApart, t.Lets = CallerTest, true, side != (op == "Ne")
	who, other := a.identity(left), a.identity(right)
	switch {
	case who != "" && other != "" && who != other:
		t.Form, t.Whose = AnyKey, Caller
		return op == "Eq" || op == "Ne"
	case (who != "") != (other != ""):
		if who == "" {
			who, left, right = other, right, left
		}
		t.Form, t.Whose, t.Place = Equal, who, lit
		if right != "" {
			t.Place = a.sought(t, right)
		}
		a.text(t, left) // the caller, or a parameter that is the caller in one call and another in the next
		return op == "Eq" || op == "Ne"
	case who != "":
		return false // two identities of one kind
	}
	if right != "" && a.keyed(left) == "" {
		left, right, op = right, left, turned(op)
	}
	if t.Whose = a.keyed(left); t.Whose == "" {
		return false
	}
	t.Form = Member
	if e := a.endsOf(left); a.attr(e[0], "op") == "Call" {
		t.Form, t.asks = Asked, e[0]
	}
	t.Place = a.text(t, left)
	if op != "" {
		t.Operator, t.Against = op, lit
		if right != "" {
			t.Against = a.text(t, right)
		}
		t.Lets = side // "who passes" is of the comparison as it stands: wards[caller] Eq 1
	}
	return true
}

// turned is the operator of a comparison read from its other side: f Le wards[caller] is wards[caller] Ge f.
func turned(op string) string {
	switch op {
	case "Lt":
		return "Gt"
	case "Le":
		return "Ge"
	case "Gt":
		return "Lt"
	case "Ge":
		return "Le"
	}
	return op // Eq and Ne read the same from both
}

// subtraction is what checked subtraction o asks: where it takes from the caller's own entry, that the entry holds as much. One
// the caller has no part in is no test of who calls.
func (a *answer) subtraction(o string) *Test {
	x, held := a.operands("operand", o), true
	t := &Test{Kind: CallerTest, Form: Member, Node: o, Side: &held, Lets: true, TellsApart: true, Operator: "Ge"}
	if a.readsStored(a.parts(o, true)) {
		return a.notRead(o, a.written(t, o)+" reads what this call may have written the caller to")
	}
	if t.Whose = a.keyed(x[0]); t.Whose != "" {
		t.Place, t.Against = a.text(t, x[0]), a.text(t, x[1])
		return t
	}
	if a.ofCaller(o) {
		return a.notRead(o, "how the caller has a part in "+a.written(t, o)+" is not told")
	}
	return &Test{Kind: noTest}
}

// outside is what call c of another contract asks: given the caller, that contract may refuse it by reverting, unless the
// revert is caught.
func (a *answer) outside(c string) *Test {
	if a.attr(c, "recoverCover") == "Covered" {
		return &Test{Kind: noTest}
	}
	for _, o := range a.out["operand"][c] {
		if who := a.identity(o.To); o.Slot > 1 && who != "" {
			held := true
			t := &Test{Kind: CallerTest, Form: Asked, Whose: who, Node: c, Side: &held, Lets: true, TellsApart: true, refuses: c}
			t.Place = a.written(t, c)
			return t
		}
	}
	for _, o := range a.out["operand"][c] {
		if o.Slot > 1 && a.carries(o.To) {
			return a.notRead(c, "whether "+last(a.attr(c, "callee"))+" refuses the caller, which it is given inside other data, is not told")
		}
	}
	return &Test{Kind: noTest}
}

// carries reports whether data v holds the caller's address as it is: in an object, a list or an encoding.
func (a *answer) carries(v string) bool {
	seen := map[string]bool{v: true}
	for todo := []string{v}; len(todo) > 0; todo = todo[1:] {
		x := todo[0]
		if a.isPrincipal(x) {
			return true
		}
		var next []string
		for _, via := range through {
			next = append(next, a.to(via, x)...)
		}
		switch op := a.attr(x, "op"); {
		case op == "ConstructObject" || op == "ConstructCollection":
			next = append(next, a.to("operand", x)...)
			for _, w := range a.writes(part{at: x}) {
				if w == unseenWrite {
					return true
				}
				next = append(next, a.to("operand", w)...)
			}
		case op == "FieldRead": // of an object made here: the member's value
			for _, base := range a.endsOf(a.operands("operand", x)[0]) {
				if a.attr(base, "op") == "ConstructObject" {
					for _, w := range a.writes(part{at: base, member: a.attr(x, "field")}) {
						if w == unseenWrite {
							return true
						}
						next = append(next, a.to("operand", w)...)
					}
				}
			}
		case op == "Convert" || op == "Merge" || op == "Extract" || strings.HasPrefix(builtin(a.attr(x, "callee")), "abi."):
			next = append(next, a.to("operand", x)...)
		}
		for _, n := range next {
			if !seen[n] {
				seen[n] = true
				todo = append(todo, n)
			}
		}
	}
	return false
}

// tested are the operations whose value a condition of the answer tests.
func (a *answer) tested() map[string]bool {
	if a.heard == nil {
		a.heard = map[string]bool{}
		for _, es := range a.out["compares"] {
			for _, e := range es {
				for _, v := range a.endsOf(e.To) {
					a.heard[v] = true
				}
			}
		}
	}
	return a.heard
}

// keyed is whose identity value v is read under: an entry's key, or an argument of another contract's answer.
func (a *answer) keyed(v string) Whose {
	es := a.endsOf(v)
	if len(es) != 1 {
		return ""
	}
	seen := map[string]bool{}
	for e := es[0]; !seen[e]; {
		seen[e] = true
		x := a.operands("operand", e)
		switch a.attr(e, "op") {
		case "ElemRead":
			if w := a.identity(x[1]); w != "" {
				return w
			}
		case "Call":
			for _, o := range a.out["operand"][e] {
				if w := a.identity(o.To); w != "" && o.Slot > 0 {
					return w
				}
			}
			return ""
		case "FieldRead":
		default:
			return ""
		}
		if es = a.endsOf(x[0]); len(es) != 1 {
			return ""
		}
		e = es[0]
	}
	return ""
}

// sought is value v, which the caller is compared with, in words. One that who calls passes itself is no stored account, and reads as
// a library's own function does: argument to, argument order.maker. Whoever passes its own address there goes on.
func (a *answer) sought(t *Test, v string) string {
	all := a.text(t, v)
	es := a.endsOf(v)
	if !slices.ContainsFunc(es, a.passedIn) {
		return all
	}
	var out []string
	for _, e := range es {
		s := a.written(t, e)
		if a.passedIn(e) {
			s = "argument " + s
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " | ")
}

// passedIn reports whether value e is an argument, or a member or an entry of one.
func (a *answer) passedIn(e string) bool {
	for seen := map[string]bool{}; !seen[e]; {
		seen[e] = true
		switch a.attr(e, "op") {
		case "Param":
			return a.attr(e, "local") != "this"
		case "FieldRead", "ElemRead":
			es := a.endsOf(a.operands("operand", e)[0])
			if len(es) != 1 {
				return false
			}
			e = es[0]
		default:
			return false
		}
	}
	return false
}

// isThis reports whether v is the contract itself.
func (a *answer) isThis(v string) bool {
	es := a.endsOf(v)
	return len(es) == 1 && a.attr(es[0], "op") == "Param" && a.attr(es[0], "local") == "this"
}

// text is value v as the source writes it, noting in t what it reads and whether it can be several.
func (a *answer) text(t *Test, v string) string {
	defer a.saying()()
	var out []string
	ends := a.endsOf(v)
	if a.attr(v, "op") == "Call" && (len(ends) > 1 || a.attr(ends[0], "op") == "Merge") {
		t.TellsApart = false
		return a.written(t, v) // chosen between several inside the call: the call is what the source names
	}
	for _, e := range ends {
		if s := a.written(t, e); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) > 1 {
		t.TellsApart = false
		slices.Sort(out) // the answer lists them in no order
	}
	return strings.Join(out, " | ")
}

// longText is the length past which a value is written in full once in a text: one computed from itself step after step would
// double it with every step.
const longText = 60

// saying starts a text, where none is being made; what it returns ends it.
func (a *answer) saying() func() {
	if a.said != nil {
		return func() {}
	}
	a.said = map[string]string{}
	return func() { a.said = nil }
}

func (a *answer) written(t *Test, e string) string {
	switch a.identity(e) {
	case Caller:
		return "caller"
	case Signer:
		return "signer"
	}
	defer a.saying()()
	if s, ok := a.said[e]; ok {
		if len(s) > longText {
			return "(as before)"
		}
		return s
	}
	s := a.spell(t, e)
	a.said[e] = s
	return s
}

// spell is value e in words, made of those of its operands.
func (a *answer) spell(t *Test, e string) string {
	if a.open[e] {
		return "…" // a value made from itself, round a loop
	}
	a.open[e] = true
	defer delete(a.open, e)
	x := a.operands("operand", e)
	switch op := a.attr(e, "op"); op {
	case "FieldRead":
		for _, d := range a.to("names", e) {
			if !slices.Contains(t.Decls, d) {
				t.Decls = append(t.Decls, d)
			}
		}
		if base := a.text(t, x[0]); base != "this" && base != "" {
			return base + "." + a.attr(e, "field")
		}
		return a.attr(e, "field")
	case "ElemRead":
		return a.text(t, x[0]) + "[" + a.text(t, x[1]) + "]"
	case "GlobalRead":
		return last(a.attr(e, "globalSymbol"))
	case "Param":
		return a.attr(e, "local")
	case "Call", "OpaqueCall":
		callee := last(a.attr(e, "callee"))
		if strings.Contains(a.attr(e, "callee"), ":builtin.") {
			_, callee, _ = strings.Cut(a.attr(e, "callee"), ":builtin.")
			return callee
		}
		args := make([]string, 0, len(x))
		base := ""
		for _, ed := range a.out["operand"][e] {
			switch {
			case a.attr(ed.To, "op") == "FuncRef":
			case ed.Slot == 1 && a.attr(e, "internalCall") == "no":
				base = a.text(t, ed.To) + "."
			case ed.Slot == 1 && a.message(e):
				base = "this."
			case a.isThis(ed.To):
			default:
				args = append(args, a.text(t, ed.To))
			}
		}
		return base + callee + "(" + strings.Join(args, ", ") + ")"
	case "Zero":
		return "0"
	case "Extract":
		return a.text(t, x[0])
	case "Merge": // c ? a : b
		t.TellsApart = false
		return "(" + a.text(t, x[0]) + " | " + a.text(t, x[1]) + ")"
	case "Operator":
		if len(x) == 2 {
			return "(" + a.text(t, x[0]) + " " + a.attr(e, "opSub") + " " + a.text(t, x[1]) + ")"
		}
		return a.attr(e, "opSub") + " " + a.text(t, x[0])
	default:
		if lit := a.attr(e, "lit"); lit != "" {
			return lit
		}
		return op
	}
}

// condition is condition p in words.
func (a *answer) condition(p string) string {
	defer a.saying()()
	x := a.operands("compares", p)
	var t Test
	var parts []string
	for _, c := range a.to("joins", p) {
		parts = append(parts, a.condition(c))
	}
	if len(parts) > 0 {
		return a.attr(p, "pred") + "(" + strings.Join(parts, ", ") + ")"
	}
	s := a.attr(p, "pred")
	if v, ok := x[0]; ok {
		s = a.text(&t, v)
	}
	op := a.attr(p, "predOp")
	if op == "" {
		return s
	}
	if v, ok := x[1]; ok {
		return s + " " + op + " " + a.text(&t, v)
	}
	return s + " " + op + " " + a.attr(p, "lit")
}
