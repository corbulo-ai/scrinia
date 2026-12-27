package memgraph

import (
	"path"
	"slices"
)

// topicIndex finds the subscriptions (or the names registrations are under) a publication's topics reach, of the
// publication's protocol, as topicMatches decides one pair, by a hash join: an exact text is found by
// the topic's text, a prefix through the trie of the protocol's prefixes (one node per byte of the topic), and only
// the globs (path.Match) are tried one by one. Each entry is added under its id.
type topicIndex struct {
	exact  map[protoText][]int
	prefix map[string]*prefixNode  // per protocol, the trie of its prefix texts
	glob   map[string][]topicEntry // per protocol, its glob texts
	steps  int64                   // the work of the lookups: entries, trie nodes and globs visited
}

// protoText is a text of a protocol.
type protoText struct{ proto, text string }

// prefixNode is a node of a prefix trie: the entries whose prefix ends here, and the next node per byte.
type prefixNode struct {
	ids  []int
	next map[byte]*prefixNode
}

// topicEntry is one glob text, under its entry's id.
type topicEntry struct {
	id   int
	text string
}

// add adds entry id: a text of protocol proto, matching a topic as form says.
func (x *topicIndex) add(id int, proto string, form topicForm, text string) {
	switch form {
	case topicExact:
		if x.exact == nil {
			x.exact = map[protoText][]int{}
		}
		k := protoText{proto, text}
		x.exact[k] = append(x.exact[k], id)
	case topicPrefix:
		if x.prefix == nil {
			x.prefix = map[string]*prefixNode{}
		}
		n := x.prefix[proto]
		if n == nil {
			n = &prefixNode{}
			x.prefix[proto] = n
		}
		for i := 0; i < len(text); i++ {
			if n.next == nil {
				n.next = map[byte]*prefixNode{}
			}
			c := n.next[text[i]]
			if c == nil {
				c = &prefixNode{}
				n.next[text[i]] = c
			}
			n = c
		}
		n.ids = append(n.ids, id)
	case topicGlob:
		if x.glob == nil {
			x.glob = map[string][]topicEntry{}
		}
		x.glob[proto] = append(x.glob[proto], topicEntry{id: id, text: text})
	}
}

// reach returns out with the ids of the entries a publication of protocol proto to one of topics reaches appended,
// ascending, each once (out is given empty: a buffer reused).
func (x *topicIndex) reach(proto string, topics []string, out []int) []int {
	for _, t := range topics {
		for _, id := range x.exact[protoText{proto, t}] {
			x.steps++
			out = append(out, id)
		}
		// every prefix of t a prefix entry is: the trie's nodes along t's bytes
		for i, n := 0, x.prefix[proto]; n != nil; i++ {
			x.steps += 1 + int64(len(n.ids))
			out = append(out, n.ids...)
			if i == len(t) {
				break
			}
			n = n.next[t[i]]
		}
		for _, e := range x.glob[proto] {
			x.steps++
			if ok, err := path.Match(e.text, t); err == nil && ok {
				out = append(out, e.id)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
