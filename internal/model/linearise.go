package model

import "slices"

// Linearise is the C3 linearisation of node root, most specific first: root, then the merge of its bases'
// linearisations and the list of its bases, each step taking the first head no list holds in its tail (Python's
// method resolution order; Solidity's linearisation, its bases passed in the order solc reads them). bases gives a
// read node's bases in that order; read reports whether a node's own bases are known: a node whose bases are not
// (a base the run does not read) stands alone in its linearisation. ok is false when the bases cycle or C3 cannot
// merge them: the language refuses the type, and lin and known are empty.
//
// known is how many leading nodes of lin keep their place whatever the unread nodes' own bases are: it ends at the
// first unread node, and before the first node x an unread node u could be a subclass of — u is no ancestor of x
// (a cycle otherwise) and mayHold(u, x) does not exclude it (nil: nothing is excluded). A node emitted before u keeps
// its place unless u's own linearisation holds it: adding nodes to u's list only adds tails that block a head. All
// of lin is known when no node is unread.
func Linearise[K comparable](root K, bases func(K) []K, read func(K) bool, mayHold func(u, x K) bool) (lin []K, known int, ok bool) {
	return LineariseIn(root, bases, nil, nil, read, mayHold)
}

// mixedIn is the linearisation of x whose bases, by their linearisations, are mixed in one after another, the last of ls first (Ruby's
// include_modules_at): each goes directly behind x, its own bases behind it, but one that is there already keeps its place and the
// rest of them goes behind that. What the superclass has (sup) isn't taken in again.
func mixedIn[K comparable](x K, ls [][]K, sup []K) []K {
	own := []K{x}
	for i := len(ls) - 1; i >= 0; i-- {
		at := 0
		for _, y := range ls[i] {
			if slices.Contains(sup, y) {
				continue
			}
			if j := slices.Index(own, y); j >= 0 {
				at = j
				continue
			}
			at++
			own = slices.Insert(own, at, y)
		}
	}
	return append(own, sup...)
}

// LineariseIn is Linearise in a language that orders the types among whose members it looks for one in a way of its own. before gives those of a
// read node's bases that stand before the node itself (BasePrepends), most specific first: they come with their own linearisations before the
// node, which is then not the first of its own; what is among them is not repeated in the rest. mixed reports a node whose bases are mixed in
// (DeclMixesIn), and whether the last of them is its superclass; C3 merges those of any other. nil: no node has any, or is one.
func LineariseIn[K comparable](root K, bases, before func(K) []K, mixed func(K) (mixed, derived bool), read func(K) bool,
	mayHold func(u, x K) bool) (lin []K, known int, ok bool) {
	mixes := func(x K) (bool, bool) {
		if mixed == nil {
			return false, false
		}
		return mixed(x)
	}
	memo := map[K][]K{}
	busy := map[K]bool{}
	var unread []K
	seenUnread := map[K]bool{}
	var of func(x K) ([]K, bool)
	of = func(x K) ([]K, bool) {
		if !read(x) {
			if !seenUnread[x] {
				seenUnread[x] = true
				unread = append(unread, x)
			}
			return []K{x}, true
		}
		if l, done := memo[x]; done {
			return l, true
		}
		if busy[x] {
			return nil, false
		}
		busy[x] = true
		defer delete(busy, x)
		bs := bases(x)
		seqs := make([][]K, 0, len(bs)+1)
		for _, b := range bs {
			l, good := of(b)
			if !good {
				return nil, false
			}
			seqs = append(seqs, append([]K(nil), l...))
		}
		var out []K
		if in, derived := mixes(x); in {
			var sup []K
			if derived && len(seqs) > 0 {
				seqs, sup = seqs[:len(seqs)-1], seqs[len(seqs)-1]
			}
			out = mixedIn(x, seqs, sup)
		} else {
			seqs = append(seqs, append([]K(nil), bs...))
			merged, good := c3Merge(x, seqs)
			if !good {
				return nil, false
			}
			out = merged
		}
		if before != nil {
			var front []K
			for _, b := range before(x) {
				l, good := of(b)
				if !good {
					return nil, false
				}
				for _, y := range l {
					if y != x && !slices.Contains(front, y) {
						front = append(front, y)
					}
				}
			}
			for _, y := range out {
				if !slices.Contains(front, y) {
					front = append(front, y)
				}
			}
			out = front
		}
		memo[x] = out
		return out, true
	}
	lin, ok = of(root)
	if !ok {
		return nil, 0, false
	}
	ancestor := func(u, x K) bool { // u is in x's linearisation beside x
		for _, y := range memo[x] {
			if y == u && y != x {
				return true
			}
		}
		return false
	}
	keeps := func(x K) bool {
		for _, u := range unread {
			if !ancestor(u, x) && (mayHold == nil || mayHold(u, x)) {
				return false
			}
		}
		return true
	}
	for i, x := range lin {
		if !read(x) || i > 0 && !keeps(x) {
			break
		}
		known++
	}
	return lin, known, true
}

// c3Merge is head followed by the merge of seqs (which it consumes); false when no list's head is free of every
// tail before the lists are empty.
func c3Merge[K comparable](head K, seqs [][]K) ([]K, bool) {
	out := []K{head}
	inTail := func(x K) bool {
		for _, s := range seqs {
			for _, y := range s[min(1, len(s)):] {
				if y == x {
					return true
				}
			}
		}
		return false
	}
	for {
		var next K
		picked, empty := false, true
		for _, s := range seqs {
			if len(s) == 0 {
				continue
			}
			empty = false
			if !inTail(s[0]) {
				next, picked = s[0], true
				break
			}
		}
		if empty {
			return out, true
		}
		if !picked {
			return nil, false
		}
		out = append(out, next)
		for i, s := range seqs {
			if len(s) > 0 && s[0] == next {
				seqs[i] = s[1:]
			}
		}
	}
}
