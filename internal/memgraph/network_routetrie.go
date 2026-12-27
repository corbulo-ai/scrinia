package memgraph

// A trie of routes' path segments: the network run matches each request's URL shape once over every route,
// its path automaton (network_pathmatch.go) at a trie node standing for every route that shares the segments read so
// far, instead of once per route and path (requests × routes automata, each with its own memo).

// trieEnd is a route path ending at a trie node: the route's index and its path's, and (a suffix trie's) the path
// segments a request's path must skip before the route's tail (matchShape's need).
type trieEnd struct {
	route, path int
	need        uint8
}

// trieNode is one node of a route trie: the segment its edge from its parent reads (the root none), its children by
// kind (constant ones by their first byte; a dynamic segment or an empty constant one matches nothing and has none),
// the paths ending at it, and (a catch-all's) every path ending at or under it. A constant child is found by its whole
// text (consts), so a segment read is one lookup whatever the count of constant siblings.
type trieNode struct {
	seg       routeSegment
	kids      map[routeSegment]uint32
	consts    map[string]uint32
	params    []uint32
	catchAlls []uint32
	ends      []trieEnd
	under     []trieEnd
}

// routeTrie is the trie of a set of route paths, node 0 its root.
type routeTrie struct {
	nodes []trieNode
}

func newRouteTrie() *routeTrie { return &routeTrie{nodes: []trieNode{{}}} }

// add adds path, ending with end.
func (t *routeTrie) add(path []routeSegment, end trieEnd) {
	n := uint32(0)
	for _, s := range path {
		c, ok := t.nodes[n].kids[s]
		if !ok {
			c = uint32(len(t.nodes))
			t.nodes = append(t.nodes, trieNode{seg: s})
			nd := &t.nodes[n]
			if nd.kids == nil {
				nd.kids = map[routeSegment]uint32{}
			}
			nd.kids[s] = c
			switch {
			case s.dynamic:
			case s.catchAll:
				nd.catchAlls = append(nd.catchAlls, c)
			case s.param:
				nd.params = append(nd.params, c)
			case s.text != "":
				if nd.consts == nil {
					nd.consts = map[string]uint32{}
				}
				nd.consts[s.text] = c
			}
		}
		n = c
	}
	t.nodes[n].ends = append(t.nodes[n].ends, end)
}

// seal fills each catch-all node's paths ending at or under it, once every path is added.
func (t *routeTrie) seal() {
	var below func(n uint32) []trieEnd
	below = func(n uint32) []trieEnd {
		out := append([]trieEnd(nil), t.nodes[n].ends...)
		for _, c := range t.nodes[n].kids {
			out = append(out, below(c)...)
		}
		return out
	}
	for n := range t.nodes {
		for _, c := range t.nodes[n].catchAlls {
			t.nodes[c].under = below(c)
		}
	}
}

// routeTries are the tries of routes: every path whole (the match from the start), and every path's tail after its
// last dynamic segment, or the whole path when none is dynamic (the suffix match: matchShape's), with its need.
func routeTries(routes []netRoute) (whole, suffix *routeTrie) {
	whole, suffix = newRouteTrie(), newRouteTrie()
	for ri, r := range routes {
		for pi, p := range r.paths {
			whole.add(p, trieEnd{route: ri, path: pi})
			if tail, need, ok := suffixTail(p); ok {
				suffix.add(tail, trieEnd{route: ri, path: pi, need: need})
			}
		}
	}
	whole.seal()
	suffix.seal()
	return whole, suffix
}

// suffixTail is the segments of route a suffix match reads: those after its last dynamic segment, or (none dynamic)
// all of them, and the path segments to skip before them, at least (a proper suffix of the path: 1; after a dynamic
// prefix: 0); false when no segment is left.
func suffixTail(route []routeSegment) (tail []routeSegment, need uint8, ok bool) {
	tail, prefixed := route, false
	for i, r := range route {
		if r.dynamic {
			tail, prefixed = route[i+1:], true
		}
	}
	if len(tail) == 0 {
		return nil, 0, false
	}
	need = 1
	if prefixed {
		need = 0
	}
	return tail, need, true
}
