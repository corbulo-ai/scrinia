package memgraph

// Owner-derived attributes: an attribute a callable carries — its file class, its path, whether it is a repository
// callable, its name — holds on every node of the callable's own range (localKinds: a value, a block, a wiring
// item…) as it holds on the callable. The schema states it (heldAttr.FromOwner, attrFromOwner, nameSource.fromOwner):
// the check (S3) accepts such a predicate on those kinds and the engine tests it at the node's owner, the callable
// whose stored range the node is loaded from (Graph.Owner). It is a join over that stored column when the predicate
// is tested; no fact is computed at load.

// ownedK are the kinds of a callable's own range: each node of one has the callable as its owner.
var ownedK = kinds(localKinds[:]...)

// attrFromOwner are the plain predicate fields (attrKinds) the nodes of the kinds given read at their owner.
var attrFromOwner = map[string]kindSet{"repo": ownedK}

// fieldCarriers are the kinds a predicate on plain field f may name: those carrying it and those reading it at
// their owner.
func fieldCarriers(f string) kindSet { return attrKinds[f] | attrFromOwner[f] }

// carriers are the kinds a predicate on h may name: those carrying it and those reading it at their owner.
func (h *heldAttr) carriers() kindSet { return h.Carriers | h.FromOwner }

// attrAt is the node whose value of h node n holds: n on a kind carrying h, n's owner on a kind reading h there; ok
// false when n holds no value of h (another kind, or a node of no callable).
func (gr *Graph) attrAt(h *heldAttr, n uint32) (uint32, bool) {
	return gr.carrierAt(h.Carriers, h.FromOwner, n)
}

// carrierAt is n when its kind is in own, n's owner callable when its kind is in fromOwner and it has one.
func (gr *Graph) carrierAt(own, fromOwner kindSet, n uint32) (uint32, bool) {
	k := kinds(gr.Kinds[n])
	switch {
	case own&k != 0:
		return n, true
	case fromOwner&k != 0 && gr.local(n):
		return gr.Owner[n], true
	}
	return 0, false
}
