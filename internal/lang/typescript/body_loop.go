package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// loop translates a while, do-while or three-clause for statement (a for-in, for-of or for-await is forIn's).
func (f *fn) loop(n nid, label string) {
	switch f.s.k(n) {
	case "while_statement":
		f.whileStmt(n, label)
	case "do_statement":
		f.doStmt(n, label)
	case "for_statement":
		f.forStmt(n, label)
	case "for_in_statement":
		f.forIn(n, label)
	}
}

// condOf is a loop's test expression (noNode for none: an empty for test).
func (f *fn) condOf(c nid) nid {
	s := f.s
	switch s.k(c) {
	case "", "empty_statement":
		return noNode
	case "expression_statement":
		if ch := s.children(c); len(ch) == 1 {
			return ch[0]
		}
		return noNode
	}
	return c
}

// whileStmt tests in its head before every iteration.
func (f *fn) whileStmt(n nid, label string) {
	s := f.s
	f.kindRow(n)
	head, body, after := f.block(), f.block(), f.block()
	f.jump(n, model.EdgeCNext, head)
	f.b.Start(head)
	cond := f.truth(s.child(n, "condition"), f.expr(s.child(n, "condition")))
	f.branch(n, cond, body, after)
	f.push(frame{kind: frLoop, label: label, brk: after, cont: head})
	f.b.Start(body)
	f.stmt(s.child(n, "body"), "")
	if f.b.Live() {
		f.jump(n, model.EdgeCBack, head)
	}
	f.pop()
	f.region(model.RegionForLoop, head, after, label, 0, n)
	f.b.Start(after)
}

// doStmt runs its body first and tests after it.
func (f *fn) doStmt(n nid, label string) {
	s := f.s
	f.kindRow(n)
	body, test, after := f.block(), f.block(), f.block()
	f.jump(n, model.EdgeCNext, body)
	f.push(frame{kind: frLoop, label: label, brk: after, cont: test})
	f.b.Start(body)
	f.stmt(s.child(n, "body"), "")
	if f.b.Live() {
		f.jump(n, model.EdgeCNext, test)
	}
	f.pop()
	f.b.Start(test)
	cond := f.truth(s.child(n, "condition"), f.expr(s.child(n, "condition")))
	f.branch(n, cond, body, after)
	f.region(model.RegionForLoop, body, after, label, 0, n)
	f.b.Start(after)
}

// forStmt runs its initialiser, tests in its head, runs the body, then its update (the continue target) and loops
// back. A let or const of its head that a closure in the body captures is fresh per iteration (ECMA-262
// CreatePerIterationEnvironment): the body works on its own copy, copied back before the update.
func (f *fn) forStmt(n nid, label string) {
	s := f.s
	f.kindRow(n)
	if init := s.child(n, "initializer"); init != noNode && s.k(init) != "empty_statement" {
		switch s.k(init) {
		case "lexical_declaration", "variable_declaration":
			f.declaration(init)
		default:
			f.expr(f.condOf(init))
		}
	}
	condNode, update := f.condOf(s.child(n, "condition")), s.child(n, "increment")
	copies := f.perIteration(n)
	var head, body, post, after model.BlockIx
	kind := model.RegionForLoop
	if condNode != noNode {
		head, body = f.block(), f.block()
	} else {
		kind = model.RegionInfiniteLoop
		body = f.block()
		head = body
	}
	post, after = model.NoBlock, model.NoBlock
	if update != noNode || len(copies) > 0 {
		post = f.block()
	}
	if condNode != noNode {
		after = f.block()
	}
	f.jump(n, model.EdgeCNext, head)
	if condNode != noNode {
		f.b.Start(head)
		cond := f.truth(condNode, f.expr(condNode))
		f.branch(condNode, cond, body, after)
	}
	cont := head
	if post != model.NoBlock {
		cont = post
	}
	f.push(frame{kind: frLoop, label: label, brk: after, cont: cont, broken: after != model.NoBlock})
	f.b.Start(body)
	inner := map[int]model.LocalIx{}
	for _, b := range copies {
		v := f.use(n, f.slot(localKey{kind: keyBinding, id: b}, n), 0, syntaxExact)
		l := f.newSlot(localKey{kind: keyCopy, id: b}, f.m.b.binds[b].name, f.bindingType(b), model.LocalVar, n)
		f.b.Ops().Define(f.stmtHead(n, syntaxExact), model.AssignReference, l, v)
		inner[b] = l
		f.over[b] = l
	}
	f.stmt(s.child(n, "body"), "")
	for _, b := range copies {
		delete(f.over, b)
	}
	if f.b.Live() {
		if post != model.NoBlock {
			f.jump(n, model.EdgeCNext, post)
		} else {
			f.jump(n, model.EdgeCBack, head)
		}
	}
	if post != model.NoBlock {
		f.b.Start(post)
		for _, b := range copies {
			v := f.use(n, inner[b], 0, syntaxExact)
			f.b.Ops().Assign(f.stmtHead(n, syntaxExact), model.AssignReference, f.slot(localKey{kind: keyBinding, id: b}, n), v)
		}
		if update != noNode {
			f.expr(update)
		}
		f.jump(n, model.EdgeCBack, head)
	}
	brk := f.pop()
	if condNode != noNode {
		brk = after
	}
	f.region(kind, head, brk, label, 0, n)
	if brk != model.NoBlock {
		f.b.Start(brk)
	}
}

// perIteration lists the bindings of a for statement's head that are fresh per iteration and that a closure in
// the statement captures (only those need a copy: no other code can tell the iterations' bindings apart).
func (f *fn) perIteration(n nid) []int {
	m, s := f.m, f.s
	sc, ok := m.b.scopeAt[n]
	if !ok {
		return nil
	}
	var out []int
	x := m.index()
	for _, b := range x.bindsOf[sc] {
		if !m.b.binds[b].perIteration {
			continue
		}
		key := localKey{kind: keyBinding, id: b}
	closures:
		for i := range m.decls {
			d := &m.decls[i]
			if d.kind != model.DeclCallable || d.sub != uint8(model.CallableClosure) || d.node == noNode ||
				s.start[d.node] < s.start[n] || s.start[d.node] >= s.end[n] {
				continue
			}
			for _, k := range m.captures(i) {
				if k == key {
					out = append(out, b)
					break closures
				}
			}
		}
	}
	return out
}
