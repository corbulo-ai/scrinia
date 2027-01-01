package ruby

// maker makes nodes that stand at node at: code a library runs and no source of the program writes, put where what the
// program writes for it stands.
type maker struct{ at *Node }

func (k maker) node(t string, fields ...field) *Node {
	return &Node{T: t, S: k.at.S, E: k.at.E, doc: k.at.doc, fields: fields}
}

func nullField(name string) field             { return field{name: name, kind: fNull} }
func nodeField(name string, n *Node) field    { return nodeOr(field{name: name, kind: fNode, node: n}) }
func listField(name string, n ...*Node) field { return field{name: name, kind: fList, list: n} }

// nodeOr is f, null where it holds no node.
func nodeOr(f field) field {
	if f.node == nil {
		f.kind = fNull
	}
	return f
}

// call is on.name(args) (on nil: no receiver).
func (k maker) call(on *Node, name string, args ...*Node) *Node {
	a := nullField("arguments")
	if len(args) > 0 {
		a = nodeField("arguments", k.node("ArgumentsNode", listField("arguments", args...)))
	}
	return k.node("CallNode", nodeField("receiver", on), field{name: "name", kind: fStr, str: name}, a, nullField("block"))
}

func (k maker) body(stmts ...*Node) *Node {
	return k.node("StatementsNode", listField("body", stmts...))
}

// cond is `then if test`, or unless with not.
func (k maker) cond(test, then *Node, not bool) *Node {
	if not {
		return k.node("UnlessNode", nodeField("predicate", test), nodeField("statements", k.body(then)), nullField("else_clause"))
	}
	return k.node("IfNode", nodeField("predicate", test), nodeField("statements", k.body(then)), nullField("subsequent"))
}

func (k maker) not(n *Node) *Node { return k.call(n, "!") }

func (k maker) and(l, r *Node) *Node {
	return k.node("AndNode", nodeField("left", l), nodeField("right", r))
}

func (k maker) or(l, r *Node) *Node {
	return k.node("OrNode", nodeField("left", l), nodeField("right", r))
}

func (k maker) ret(v *Node) *Node {
	return k.node("ReturnNode", nodeField("arguments", k.node("ArgumentsNode", listField("arguments", v))))
}

func (k maker) truth(v bool) *Node {
	if v {
		return k.node("TrueNode")
	}
	return k.node("FalseNode")
}

func (k maker) symbol(s string) *Node {
	return k.node("SymbolNode", field{name: "unescaped", kind: fStr, str: s})
}

// block is a block without parameters.
func (k maker) block(body *Node) *Node {
	return k.node("BlockNode", field{name: "locals", kind: fStrs}, nullField("parameters"), nodeField("body", body))
}
