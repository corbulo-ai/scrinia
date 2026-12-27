package shape

import "fmt"

// Shorthands for writing shapes.
func name(n string) *Expr                { return &Expr{Kind: Name, Name: n} }
func this() *Expr                        { return &Expr{Kind: This} }
func field(x *Expr, f string) *Expr      { return &Expr{Kind: FieldOf, X: x, Name: f} }
func call(f string, args ...*Expr) *Expr { return &Expr{Kind: Call, Name: f, Args: args} }
func method(x *Expr, m string) *Expr     { return &Expr{Kind: CallMethod, X: x, Name: m} }
func lit(v uint64) *Expr                 { return &Expr{Kind: Lit, Int: v} }
func ref(t string) *Ref                  { return &Ref{Named: t} }
func do(x *Expr) Stmt                    { return Stmt{Kind: Do, X: x} }
func ret(x *Expr) Stmt                   { return Stmt{Kind: Return, X: x} }
func let(l string, x *Expr) Stmt         { return Stmt{Kind: Let, Local: l, X: x} }
func set(p, x *Expr) Stmt                { return Stmt{Kind: Assign, Place: p, X: x} }
func fname(prefix string, i int) string  { return fmt.Sprintf("%s%d", prefix, i) }

var intRef = &Ref{}

// Shapes are the matrix's shapes, each scaled by n.
func Shapes() []Shape {
	return []Shape{
		{Name: "closers", Make: func(m string, n int) Program { return closers(m, n, 4, false) }},
		{Name: "closers_callers", Make: func(m string, n int) Program { return closers(m, 4, n, false) }},
		{Name: "closers_held", Make: func(m string, n int) Program { return closers(m, n, 4, true) }},
		{Name: "chain", Make: chain},
		{Name: "fan_in", Make: fanIn},
		{Name: "fan_out", Make: fanOut},
		{Name: "recursion", Make: recursion},
		{Name: "closures", Make: closures},
		{Name: "dispatch", Make: dispatch},
		{Name: "carried_fields", Make: carriedFields},
		{Name: "popped_cells", Make: poppedCells},
		{Name: "field_callees", Make: fieldCallees},
		{Name: "channels", Make: channels},
		{Name: "handed_chain", Make: handedChain},
		{Name: "own_key_chain", Make: ownKeyChain},
		{Name: "dispatched_iterators", Make: dispatchedIterators},
		{Name: "caller_chain", Make: callerChain},
		{Name: "nested_chain", Make: nestedChain},
		{Name: "nested_writers", Make: nestedWriters},
	}
}

// closers is the shape of the large project's below blowup: an interface Closer; an adapter funcCloser whose Close
// runs the function value it holds (a large project's closeFunc), and, with held, an adapter heldCloser whose Close runs the
// Closer it holds (a large project's syncCtx); mk makes one as a Closer; a struct Set of n Closer fields that newSet writes from mk, closing the whole Set on a failure after each; Set's
// Close closes a list of its fields in a loop; m callers close a Set through the Closer interface.
func closers(m string, n, callers int, held bool) Program {
	closeSig := Ref{Func: &Sig{Result: intRef}}
	p := Program{Module: m}
	p.Types = append(p.Types,
		TypeDecl{Name: "Closer", Kind: Interface, Methods: []FuncDecl{{Name: "Close", Result: intRef}}},
		TypeDecl{Name: "funcCloser", Kind: Struct, Implements: []string{"Closer"}, Fields: []Field{{Name: "fn", Type: closeSig}},
			Methods: []FuncDecl{{Name: "Close", Result: intRef, Body: []Stmt{ret(&Expr{Kind: CallValue, X: field(this(), "fn")})}}}},
	)
	mkFunc := []Stmt{let("f", &Expr{Kind: New, Name: "funcCloser"}), set(field(name("f"), "fn"), &Expr{Kind: FuncRef, Name: "zero"}), ret(name("f"))}
	mk := mkFunc
	if held {
		p.Types = append(p.Types, TypeDecl{Name: "heldCloser", Kind: Struct, Implements: []string{"Closer"}, Fields: []Field{{Name: "inner", Type: Ref{Named: "Closer"}}},
			Methods: []FuncDecl{{Name: "Close", Result: intRef, Body: []Stmt{ret(method(field(this(), "inner"), "Close"))}}}})
		mk = []Stmt{{Kind: If, X: name("k"), Body: mkFunc,
			Else: []Stmt{let("h", &Expr{Kind: New, Name: "heldCloser"}), set(field(name("h"), "inner"), call("mk", lit(0))), ret(name("h"))}},
			ret(call("mk", lit(0)))}
	}
	setType := TypeDecl{Name: "Set", Kind: Struct, Implements: []string{"Closer"}}
	var all []*Expr
	newSet := []Stmt{let("s", &Expr{Kind: New, Name: "Set"})}
	for i := 0; i < n; i++ {
		f := fname("F", i)
		setType.Fields = append(setType.Fields, Field{Name: f, Type: Ref{Named: "Closer"}})
		all = append(all, field(this(), f))
		newSet = append(newSet, set(field(name("s"), f), call("mk", lit(uint64(i)))),
			Stmt{Kind: If, X: call("zero"), Body: []Stmt{do(method(name("s"), "Close"))}})
	}
	newSet = append(newSet, ret(name("s")))
	setType.Methods = []FuncDecl{{Name: "Close", Result: intRef, Body: []Stmt{
		{Kind: ForEach, Local: "c", X: &Expr{Kind: List, Elem: Ref{Named: "Closer"}, Args: all}, Body: []Stmt{do(method(name("c"), "Close"))}},
		ret(lit(0)),
	}}}
	p.Types = append(p.Types, setType)
	p.Funcs = append(p.Funcs,
		FuncDecl{Name: "zero", Result: intRef, Body: []Stmt{ret(lit(0))}},
		FuncDecl{Name: "mk", Params: []Param{{Name: "k", Type: Ref{}}}, Result: ref("Closer"), Body: mk},
		FuncDecl{Name: "newSet", Result: ref("Set"), Body: newSet},
		FuncDecl{Name: "closeAll", Params: []Param{{Name: "c", Type: Ref{Named: "Closer"}}}, Result: intRef, Body: []Stmt{ret(method(name("c"), "Close"))}},
	)
	for i := 0; i < callers; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("user", i), Result: intRef, Body: []Stmt{
			let("s", call("newSet")), let("c", call("asCloser", name("s"))), ret(call("closeAll", name("c"))),
		}})
	}
	p.Funcs = append(p.Funcs, FuncDecl{Name: "asCloser", Params: []Param{{Name: "s", Type: Ref{Named: "Set"}}}, Result: ref("Closer"),
		Body: []Stmt{ret(name("s"))}})
	p.Probes = []Probe{{Role: "closeAll", Kind: ProbeCallable, Func: "closeAll"}, {Role: "mk", Kind: ProbeCallable, Func: "mk"},
		{Role: "Set.Close", Kind: ProbeCallable, Func: "Set.Close"}}
	return p
}

// chain is n functions, each returning the one before's result.
func chain(m string, n int) Program {
	p := Program{Module: m}
	p.Funcs = append(p.Funcs, FuncDecl{Name: "c0", Result: intRef, Body: []Stmt{ret(lit(1))}})
	for i := 1; i < n; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("c", i), Result: intRef, Body: []Stmt{ret(call(fname("c", i-1)))}})
	}
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: []Stmt{ret(call(fname("c", n-1)))}})
	p.Probes = []Probe{{Role: "first", Kind: ProbeCallable, Func: "c0"}, {Role: "main", Kind: ProbeCallable, Func: "main"}}
	return p
}

// fanIn is n callers of one callee.
func fanIn(m string, n int) Program {
	p := Program{Module: m}
	p.Funcs = append(p.Funcs, FuncDecl{Name: "hub", Params: []Param{{Name: "x", Type: Ref{}}}, Result: intRef, Body: []Stmt{ret(name("x"))}})
	for i := 0; i < n; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("caller", i), Result: intRef, Body: []Stmt{ret(call("hub", lit(uint64(i))))}})
	}
	p.Probes = []Probe{{Role: "hub", Kind: ProbeCallable, Func: "hub"}}
	return p
}

// fanOut is one caller of n callees.
func fanOut(m string, n int) Program {
	p := Program{Module: m}
	var body []Stmt
	for i := 0; i < n; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("callee", i), Result: intRef, Body: []Stmt{ret(lit(uint64(i)))}})
		body = append(body, let(fname("v", i), call(fname("callee", i))))
	}
	body = append(body, ret(name(fname("v", n-1))))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: body})
	p.Probes = []Probe{{Role: "main", Kind: ProbeCallable, Func: "main"}}
	return p
}

// recursion is a ring of n mutually recursive functions, and one function calling itself at n sites.
func recursion(m string, n int) Program {
	p := Program{Module: m}
	for i := 0; i < n; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("r", i), Params: []Param{{Name: "x", Type: Ref{}}}, Result: intRef, Body: []Stmt{
			{Kind: If, X: name("x"), Body: []Stmt{ret(lit(0))}}, ret(call(fname("r", (i+1)%n), name("x"))),
		}})
	}
	self := []Stmt{{Kind: If, X: name("x"), Body: []Stmt{ret(lit(0))}}}
	for i := 0; i < n; i++ {
		self = append(self, let(fname("v", i), call("self", name("x"))))
	}
	self = append(self, ret(name("v0")))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "self", Params: []Param{{Name: "x", Type: Ref{}}}, Result: intRef, Body: self})
	p.Probes = []Probe{{Role: "ring", Kind: ProbeCallable, Func: "r0"}, {Role: "self", Kind: ProbeCallable, Func: "self"}}
	return p
}

// closures is n closures capturing one value, each handed to one runner that calls it.
func closures(m string, n int) Program {
	sig := Ref{Func: &Sig{Result: intRef}}
	p := Program{Module: m}
	p.Funcs = append(p.Funcs, FuncDecl{Name: "run", Params: []Param{{Name: "f", Type: sig}}, Result: intRef,
		Body: []Stmt{ret(&Expr{Kind: CallValue, X: name("f")})}})
	body := []Stmt{let("v", lit(7))}
	for i := 0; i < n; i++ {
		body = append(body, let(fname("r", i), call("run", &Expr{Kind: Closure, Result: intRef, Captures: []string{"v"}, Body: []Stmt{ret(name("v"))}})))
	}
	body = append(body, ret(name("r0")))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: body})
	p.Probes = []Probe{{Role: "run", Kind: ProbeCallable, Func: "run"}, {Role: "main", Kind: ProbeCallable, Func: "main"}}
	return p
}

// dispatch is an interface of n implementers, called through it at 4 sites.
func dispatch(m string, n int) Program {
	p := Program{Module: m}
	p.Types = append(p.Types, TypeDecl{Name: "I", Kind: Interface, Methods: []FuncDecl{{Name: "M", Result: intRef}}})
	var mk []Stmt
	for i := 0; i < n; i++ {
		t := fname("A", i)
		p.Types = append(p.Types, TypeDecl{Name: t, Kind: Struct, Implements: []string{"I"}, Fields: []Field{{Name: "n", Type: Ref{}}},
			Methods: []FuncDecl{{Name: "M", Result: intRef, Body: []Stmt{ret(field(this(), "n"))}}}})
		mk = append(mk, Stmt{Kind: If, X: name("k"), Body: []Stmt{let(fname("a", i), &Expr{Kind: New, Name: t}), ret(name(fname("a", i)))}})
	}
	mk = append(mk, ret(&Expr{Kind: New, Name: "A0"}))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "mk", Params: []Param{{Name: "k", Type: Ref{}}}, Result: ref("I"), Body: mk})
	for i := 0; i < 4; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("use", i), Result: intRef, Body: []Stmt{ret(method(call("mk", lit(uint64(i))), "M"))}})
	}
	p.Probes = []Probe{{Role: "use", Kind: ProbeCallable, Func: "use0"}, {Role: "mk", Kind: ProbeCallable, Func: "mk"}}
	return p
}

// carriedFields is one object of n function-valued fields, each written by a registrar of its own, then handed down
// a chain of helpers that never touch those fields.
func carriedFields(m string, n int) Program {
	sig := Ref{Func: &Sig{Result: intRef}}
	p := Program{Module: m}
	ctx := TypeDecl{Name: "Ctx", Kind: Struct, Fields: []Field{{Name: "n", Type: Ref{}}}}
	p.Funcs = append(p.Funcs,
		FuncDecl{Name: "h", Result: intRef, Body: []Stmt{ret(lit(1))}},
		FuncDecl{Name: "walk", Params: []Param{{Name: "c", Type: Ref{Named: "Ctx"}}}, Body: []Stmt{do(call("step1", name("c"))), do(call("step1", name("c")))}},
		FuncDecl{Name: "step1", Params: []Param{{Name: "c", Type: Ref{Named: "Ctx"}}}, Body: []Stmt{do(call("step2", name("c"))), do(call("step2", name("c")))}},
		FuncDecl{Name: "step2", Params: []Param{{Name: "c", Type: Ref{Named: "Ctx"}}}, Body: []Stmt{set(field(name("c"), "n"), lit(1))}},
	)
	main := []Stmt{let("c", &Expr{Kind: New, Name: "Ctx"})}
	for i := 0; i < n; i++ {
		f := fname("F", i)
		ctx.Fields = append(ctx.Fields, Field{Name: f, Type: sig})
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("reg", i), Params: []Param{{Name: "c", Type: Ref{Named: "Ctx"}}},
			Body: []Stmt{set(field(name("c"), f), &Expr{Kind: FuncRef, Name: "h"}), do(call("walk", name("c")))}})
		main = append(main, do(call(fname("reg", i), name("c"))))
	}
	main = append(main, ret(&Expr{Kind: CallValue, X: field(name("c"), "F0")}))
	p.Types = append(p.Types, ctx)
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: main})
	p.Probes = []Probe{{Role: "main", Kind: ProbeCallable, Func: "main"}, {Role: "walk", Kind: ProbeCallable, Func: "walk"}}
	return p
}

// poppedCells is n callees each making an object, writing a function value into it and returning it to one caller,
// which hands each to one call.
func poppedCells(m string, n int) Program {
	sig := Ref{Func: &Sig{Result: intRef}}
	p := Program{Module: m}
	p.Types = append(p.Types, TypeDecl{Name: "T", Kind: Struct, Fields: []Field{{Name: "f", Type: sig}}})
	p.Funcs = append(p.Funcs,
		FuncDecl{Name: "h", Result: intRef, Body: []Stmt{ret(lit(1))}},
		FuncDecl{Name: "use", Params: []Param{{Name: "t", Type: Ref{Named: "T"}}}, Result: intRef, Body: []Stmt{ret(&Expr{Kind: CallValue, X: field(name("t"), "f")})}},
	)
	var main []Stmt
	for i := 0; i < n; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("mk", i), Result: ref("T"), Body: []Stmt{
			let("t", &Expr{Kind: New, Name: "T"}), set(field(name("t"), "f"), &Expr{Kind: FuncRef, Name: "h"}), ret(name("t")),
		}})
		main = append(main, let(fname("a", i), call(fname("mk", i))), do(call("use", name(fname("a", i)))))
	}
	main = append(main, ret(lit(0)))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: main})
	p.Probes = []Probe{{Role: "main", Kind: ProbeCallable, Func: "main"}, {Role: "use", Kind: ProbeCallable, Func: "use"}}
	return p
}

// channels is one channel made by main, handed to n senders main spawns, each sending one value on it, and received
// from n times by main.
func channels(m string, n int) Program {
	ch := Ref{Chan: &Ref{}}
	p := Program{Module: m}
	main := []Stmt{let("c", &Expr{Kind: MakeChan, Elem: Ref{}})}
	for i := 0; i < n; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("send", i), Params: []Param{{Name: "c", Type: ch}},
			Body: []Stmt{{Kind: Send, Place: name("c"), X: lit(uint64(i))}}})
		main = append(main, Stmt{Kind: Spawn, X: call(fname("send", i), name("c"))})
	}
	for i := 0; i < n; i++ {
		main = append(main, let(fname("v", i), &Expr{Kind: Recv, X: name("c")}))
	}
	main = append(main, ret(name("v0")))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: main})
	p.Probes = []Probe{{Role: "main", Kind: ProbeCallable, Func: "main"}, {Role: "send", Kind: ProbeCallable, Func: "send0"}}
	return p
}

// handedChain is a function value handed down a chain of n helpers, the last of which runs it, and handed by hub to
// every helper of the chain: how each helper runs its parameter is known one helper later than the next one's, so
// hub's run of its parameter reads n callees whose summaries are decided one after another (the below run's run
// summary). hub is declared first, the chain from its far end's caller down.
func handedChain(m string, n int) Program {
	p := Program{Module: m}
	fn := Ref{Func: &Sig{Result: intRef}}
	var hub []Stmt
	for i := 0; i < n; i++ {
		hub = append(hub, do(call(fname("c", i), name("g"))))
	}
	hub = append(hub, ret(lit(0)))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "hub", Params: []Param{{Name: "g", Type: fn}}, Result: intRef, Body: hub})
	for i := 0; i < n-1; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("c", i), Params: []Param{{Name: "g", Type: fn}}, Result: intRef,
			Body: []Stmt{ret(call(fname("c", i+1), name("g")))}})
	}
	p.Funcs = append(p.Funcs, FuncDecl{Name: fname("c", n-1), Params: []Param{{Name: "g", Type: fn}}, Result: intRef,
		Body: []Stmt{ret(&Expr{Kind: CallValue, X: name("g")})}},
		FuncDecl{Name: "zero", Result: intRef, Body: []Stmt{ret(lit(0))}},
		FuncDecl{Name: "main", Result: intRef, Body: []Stmt{ret(call("hub", &Expr{Kind: FuncRef, Name: "zero"}))}})
	p.Probes = []Probe{{Role: "hub", Kind: ProbeCallable, Func: "hub"}}
	return p
}

// ownKeyChain is a chain of n functions each writing its own field of one struct and calling the next: what is written
// at or below the chain's i-th function is i fields, so a set of keys per function flattened from everything below
// it holds n²/2 keys in all (the below run's key sets).
func ownKeyChain(m string, n int) Program {
	p := Program{Module: m}
	t := TypeDecl{Name: "T", Kind: Struct}
	param := []Param{{Name: "t", Type: Ref{Named: "T"}}}
	for i := 0; i < n; i++ {
		t.Fields = append(t.Fields, Field{Name: fname("f", i), Type: Ref{}})
		body := []Stmt{set(field(name("t"), fname("f", i)), lit(uint64(i)))}
		if i > 0 {
			body = append(body, do(call(fname("c", i-1), name("t"))))
		}
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("c", i), Params: param, Body: body})
	}
	p.Types = append(p.Types, t)
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: []Stmt{let("t", &Expr{Kind: New, Name: "T"}),
		do(call(fname("c", n-1), name("t"))), ret(lit(0))}})
	p.Probes = []Probe{{Role: "main", Kind: ProbeCallable, Func: "main"}, {Role: "first", Kind: ProbeCallable, Func: "c0"}}
	return p
}

// fieldCallees is one object whose function-valued field f each of n functions rewrites to the next (g(i) sets s.f to
// g(i+1)), main calling through s.f n times: every call's callee is read from the field the calls before it may have
// rewritten.
func fieldCallees(m string, n int) Program {
	sig := Ref{Func: &Sig{Params: []Ref{{Named: "S"}}}}
	p := Program{Module: m}
	p.Types = append(p.Types, TypeDecl{Name: "S", Kind: Struct, Fields: []Field{{Name: "f", Type: sig}}})
	for i := 0; i < n; i++ {
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("g", i), Params: []Param{{Name: "s", Type: Ref{Named: "S"}}},
			Body: []Stmt{set(field(name("s"), "f"), &Expr{Kind: FuncRef, Name: fname("g", (i+1)%n)})}})
	}
	main := []Stmt{let("s", &Expr{Kind: New, Name: "S"}), set(field(name("s"), "f"), &Expr{Kind: FuncRef, Name: "g0"})}
	for i := 0; i < n; i++ {
		main = append(main, do(&Expr{Kind: CallValue, X: field(name("s"), "f"), Args: []*Expr{name("s")}}))
	}
	main = append(main, ret(lit(0)))
	p.Funcs = append(p.Funcs, FuncDecl{Name: "main", Result: intRef, Body: main})
	p.Probes = []Probe{{Role: "main", Kind: ProbeCallable, Func: "main"}, {Role: "g", Kind: ProbeCallable, Func: "g0"}}
	return p
}

// dispatchedIterators is the shape of the large project's chan-origins blowup: n iterator types (the generated contract
// bindings' event iterators), each implementing Iter; each one's Next receives from the channel its sub field's Err
// gives (a call through the Sub interface: the chan-origins question asks the callee query of the field read); one
// helper, drain, calls Next twice through Iter on every iterator (cltest.GetLogs's `for logs.Next()`). The callee
// query of each Next's field read climbs to drain's dispatch, and the read's cell, followed back past drain's first
// Next call, enters every implementation of Iter: n questions each entering n bodies.
func dispatchedIterators(m string, n int) Program {
	chanRef := Ref{Chan: &Ref{}}
	p := Program{Module: m}
	p.Types = append(p.Types,
		TypeDecl{Name: "Sub", Kind: Interface, Methods: []FuncDecl{{Name: "Err", Result: &chanRef}}},
		TypeDecl{Name: "subImpl", Kind: Struct, Implements: []string{"Sub"},
			Methods: []FuncDecl{{Name: "Err", Result: &chanRef, Body: []Stmt{let("c", &Expr{Kind: MakeChan, Elem: Ref{}}), ret(name("c"))}}}},
		TypeDecl{Name: "Iter", Kind: Interface, Methods: []FuncDecl{{Name: "Next", Result: intRef}}},
	)
	main := []Stmt{}
	for i := 0; i < n; i++ {
		t := fname("It", i)
		p.Types = append(p.Types, TypeDecl{Name: t, Kind: Struct, Implements: []string{"Iter"}, Fields: []Field{{Name: "sub", Type: Ref{Named: "Sub"}}},
			Methods: []FuncDecl{{Name: "Next", Result: intRef, Body: []Stmt{
				let("v", &Expr{Kind: Recv, X: method(field(this(), "sub"), "Err")}), ret(name("v"))}}}})
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("mk", i), Result: ref("Iter"), Body: []Stmt{
			let("t", &Expr{Kind: New, Name: t}), set(field(name("t"), "sub"), call("newSub")), ret(name("t"))}})
		main = append(main, do(call("drain", call(fname("mk", i)))))
	}
	main = append(main, ret(lit(0)))
	p.Funcs = append(p.Funcs,
		FuncDecl{Name: "newSub", Result: ref("Sub"), Body: []Stmt{let("s", &Expr{Kind: New, Name: "subImpl"}), ret(name("s"))}},
		FuncDecl{Name: "drain", Params: []Param{{Name: "it", Type: Ref{Named: "Iter"}}}, Result: intRef, Body: []Stmt{
			do(method(name("it"), "Next")), ret(method(name("it"), "Next"))}},
		FuncDecl{Name: "main", Result: intRef, Body: main},
	)
	p.Probes = []Probe{{Role: "drain", Kind: ProbeCallable, Func: "drain"}, {Role: "It0.Next", Kind: ProbeCallable, Func: "It0.Next"}}
	return p
}

// callerChain is the shape of the large project's chan-origins question that dominated before
// (managedSubscriptionImpl.Unsubscribe, 16.3M facts in one question): managed's Unsubscribe
// receives from its own Err, whose value is its subscription field's Err, a call through the Sub interface; the
// callee query of that field read climbs to every caller of managed.Err, among them each holder.use<i>'s call of Err
// on its own field s<i>. Each such read's cell climbs to Big's call of use<i> and walks Big's chain back over every
// earlier call: n reads times Big's n calls (the cell chain keyed by its read).
func callerChain(m string, n int) Program {
	chanRef := Ref{Chan: &Ref{}}
	p := Program{Module: m}
	holder := TypeDecl{Name: "holder", Kind: Struct}
	var big []Stmt
	for i := 0; i < n; i++ {
		f := fname("s", i)
		holder.Fields = append(holder.Fields, Field{Name: f, Type: Ref{Named: "Sub"}})
		holder.Methods = append(holder.Methods, FuncDecl{Name: fname("use", i), Result: intRef, Body: []Stmt{
			let("v", &Expr{Kind: Recv, X: method(field(this(), f), "Err")}), ret(name("v"))}})
		big = append(big, do(method(name("h"), fname("use", i))))
	}
	big = append(big, ret(lit(0)))
	p.Types = append(p.Types,
		TypeDecl{Name: "Sub", Kind: Interface, Methods: []FuncDecl{{Name: "Err", Result: &chanRef}}},
		TypeDecl{Name: "managed", Kind: Struct, Implements: []string{"Sub"}, Fields: []Field{{Name: "subscription", Type: Ref{Named: "Sub"}}},
			Methods: []FuncDecl{
				{Name: "Err", Result: &chanRef, Body: []Stmt{ret(method(field(this(), "subscription"), "Err"))}},
				{Name: "Unsubscribe", Result: intRef, Body: []Stmt{let("v", &Expr{Kind: Recv, X: method(this(), "Err")}), ret(name("v"))}},
			}},
		holder,
	)
	p.Funcs = append(p.Funcs, FuncDecl{Name: "Big", Params: []Param{{Name: "h", Type: Ref{Named: "holder"}}}, Result: intRef, Body: big})
	p.Probes = []Probe{{Role: "Big", Kind: ProbeCallable, Func: "Big"}, {Role: "managed.Err", Kind: ProbeCallable, Func: "managed.Err"}}
	return p
}

// subscription are caller_chain's types: Sub, an interface whose Err returns a channel, and managed, a Sub whose Err
// returns the Err of the Sub it holds.
func subscription() []TypeDecl {
	chanRef := Ref{Chan: &Ref{}}
	return []TypeDecl{
		{Name: "Sub", Kind: Interface, Methods: []FuncDecl{{Name: "Err", Result: &chanRef}}},
		{Name: "managed", Kind: Struct, Implements: []string{"Sub"}, Fields: []Field{{Name: "subscription", Type: Ref{Named: "Sub"}}},
			Methods: []FuncDecl{{Name: "Err", Result: &chanRef, Body: []Stmt{ret(method(field(this(), "subscription"), "Err"))}}}},
	}
}

// nestedChain is a chain of n functions each writing its own field of a holder and calling the next (own_key_chain's
// writes), below one call of Big, which then receives from the holder's Sub: what is written below Big's call is n
// fields, below the chain's i-th function n-i, so def-use edges classing each call by the keys below it would hold
// n²/2 rows; the call is one point of Big's chain.
func nestedChain(m string, n int) Program {
	p := Program{Module: m}
	holder := TypeDecl{Name: "holder", Kind: Struct, Fields: []Field{{Name: "sub", Type: Ref{Named: "Sub"}}}}
	param := []Param{{Name: "h", Type: Ref{Named: "holder"}}}
	for i := 0; i < n; i++ {
		holder.Fields = append(holder.Fields, Field{Name: fname("w", i), Type: Ref{}})
		body := []Stmt{set(field(name("h"), fname("w", i)), lit(uint64(i)))}
		if i+1 < n {
			body = append(body, do(call(fname("step", i+1), name("h"))))
		}
		p.Funcs = append(p.Funcs, FuncDecl{Name: fname("step", i), Params: param, Result: intRef, Body: append(body, ret(lit(0)))})
	}
	p.Types = append(subscription(), holder)
	p.Funcs = append(p.Funcs, FuncDecl{Name: "Big", Params: param, Result: intRef, Body: []Stmt{
		do(call("step0", name("h"))), let("v", &Expr{Kind: Recv, X: method(field(name("h"), "sub"), "Err")}), ret(name("v"))}})
	p.Probes = []Probe{{Role: "Big", Kind: ProbeCallable, Func: "Big"}, {Role: "managed.Err", Kind: ProbeCallable, Func: "managed.Err"}}
	return p
}

// nestedWriters is caller_chain's Big with a writer before each use: Big calls write<i>(h) then use<i>(h) for each i,
// write<i> calling write<i-1> and writing the holder's field w<i>, use<i> receiving from the holder's Sub s<i>. Every
// write call writes keys below it, so each use's cell, climbing to Big, is decided at every write call before it:
// reads × calls, today and with the def-use edges, which keep such a call in every key's class (classing it by
// the keys below it would flatten the written-below sets).
func nestedWriters(m string, n int) Program {
	p := Program{Module: m}
	holder := TypeDecl{Name: "holder", Kind: Struct}
	param := []Param{{Name: "h", Type: Ref{Named: "holder"}}}
	var big []Stmt
	for i := 0; i < n; i++ {
		holder.Fields = append(holder.Fields, Field{Name: fname("s", i), Type: Ref{Named: "Sub"}}, Field{Name: fname("w", i), Type: Ref{}})
		var write []Stmt
		if i > 0 {
			write = append(write, do(call(fname("write", i-1), name("h"))))
		}
		write = append(write, set(field(name("h"), fname("w", i)), lit(uint64(i))), ret(lit(0)))
		p.Funcs = append(p.Funcs,
			FuncDecl{Name: fname("write", i), Params: param, Result: intRef, Body: write},
			FuncDecl{Name: fname("use", i), Params: param, Result: intRef, Body: []Stmt{
				let("v", &Expr{Kind: Recv, X: method(field(name("h"), fname("s", i)), "Err")}), ret(name("v"))}})
		big = append(big, do(call(fname("write", i), name("h"))), do(call(fname("use", i), name("h"))))
	}
	p.Types = append(subscription(), holder)
	p.Funcs = append(p.Funcs, FuncDecl{Name: "Big", Params: param, Result: intRef, Body: append(big, ret(lit(0)))})
	p.Probes = []Probe{{Role: "Big", Kind: ProbeCallable, Func: "Big"}, {Role: "managed.Err", Kind: ProbeCallable, Func: "managed.Err"}}
	return p
}
