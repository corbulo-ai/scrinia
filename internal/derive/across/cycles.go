package across

// An interior object's parents may hold the object itself: a loop that reads a part of a value back into the value
// (p = p.next; info = section.Value with section ranging over info) makes the object of the read one of its own
// parents, so the objects below a trie node can lead back to that node. A decision taken over the objects below a
// node (the greatest standing, the union of given roots) is a join over them, and a node met again while it is
// being decided adds nothing to the join: it counts as the join's identity there. A decision that met a node above
// itself on the path is not final, since that node's join may still grow, and is not memoised; the highest node of
// a cycle is final when its decision ends, and a later decision of a lower node meets it memoised. Without this the
// recursion over a cycle never ends and the run dies of a stack overflow, which no unit isolation can catch.

// cyclePath is the decisions under way of one recursive join, by their depth on the path.
type cyclePath[K comparable] struct {
	depth map[K]int
	low   int // the least depth of a decision on the path the current decision met again
}

// decideOnce decides k by decide unless k is already being decided, when it returns identity and marks the
// decisions below k on the path not final. final reports that the decision met no decision above itself: the
// caller may memoise it.
func decideOnce[K comparable, V any](p *cyclePath[K], k K, identity V, decide func() V) (v V, final bool) {
	if p.depth == nil {
		p.depth = map[K]int{}
	}
	if d, ok := p.depth[k]; ok {
		p.low = min(p.low, d)
		return identity, false
	}
	d := len(p.depth) + 1
	p.depth[k] = d
	saved := p.low
	p.low = d + 1
	v = decide()
	delete(p.depth, k)
	final = p.low > d
	if final {
		p.low = saved
	} else {
		p.low = min(saved, p.low)
	}
	return v, final
}
