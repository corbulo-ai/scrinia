package python

import (
	"errors"
	"fmt"
	"sort"
)

// tree is one emitter output's module value with, for each object and list in it, where it ends. A node is read by
// stepping over its fields' values: a nested object or list is passed at once by its recorded end, so reading a node
// costs its own keys and not its subtree's bytes. Before, each node decoded its whole subtree's JSON (and copied it),
// so a tree n levels deep was decoded n times over: Sentry's library plan spent minutes in encoding/json.
//
// The bytes are a value encoding/json has decoded whole (decode's json.Unmarshal of the output), so they are valid
// JSON: the stepping reads structure, never checks it.
type tree struct {
	b []byte
	// opens are the offsets of the value's objects and lists in order, ends their ends (one past the closing byte)
	opens, ends []int
}

// span is where a value stands in a tree's bytes: [s, e).
type span struct{ s, e int }

// index records where each object and list of b ends, in one pass.
func index(b []byte) (*tree, error) {
	t := &tree{b: b}
	var stack []int // positions in opens of the objects and lists still open
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '"':
			i = stringEnd(b, i) - 1
		case '{', '[':
			stack = append(stack, len(t.opens))
			t.opens = append(t.opens, i)
			t.ends = append(t.ends, 0)
		case '}', ']':
			if len(stack) == 0 {
				return nil, fmt.Errorf("a %q closing nothing at %d", b[i], i)
			}
			t.ends[stack[len(stack)-1]] = i + 1
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) != 0 {
		return nil, errors.New("an object or a list not closed")
	}
	return t, nil
}

// stringEnd is one past the closing quote of the string whose opening quote is at i.
func stringEnd(b []byte, i int) int {
	for j := i + 1; j < len(b); j++ {
		switch b[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
	return len(b)
}

// end is one past the value starting at i.
func (t *tree) end(i int) int {
	switch t.b[i] {
	case '{', '[':
		k := sort.SearchInts(t.opens, i)
		return t.ends[k]
	case '"':
		return stringEnd(t.b, i)
	}
	j := i
	for j < len(t.b) && !delimiter(t.b[j]) {
		j++
	}
	return j
}

func delimiter(c byte) bool {
	switch c {
	case ',', '}', ']', ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

func (t *tree) space(i int) int {
	for i < len(t.b) {
		switch t.b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

// kind names the JSON value starting at i, for the error of a value read as what it is not.
func (t *tree) kind(i int) string {
	switch t.b[i] {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "bool"
	case 'n':
		return "null"
	}
	return "number"
}

// object calls f with each key of the object starting at i and where its value stands, in the order written.
func (t *tree) object(i int, f func(k string, v span) error) error {
	if t.b[i] != '{' {
		return fmt.Errorf("a node is an object, not a %s", t.kind(i))
	}
	for i = t.space(i + 1); t.b[i] != '}'; {
		ke := stringEnd(t.b, i)
		k, err := quoted(t.b[i:ke])
		if err != nil {
			return fmt.Errorf("a key at %d: %w", i, err)
		}
		v := t.space(t.space(ke) + 1) // past the colon
		e := t.end(v)
		if err := f(k, span{v, e}); err != nil {
			return err
		}
		if i = t.space(e); t.b[i] == ',' {
			i = t.space(i + 1)
		}
	}
	return nil
}

// array calls f with where each element of the list starting at i stands, in order.
func (t *tree) array(i int, f func(e span) error) error {
	if t.b[i] != '[' {
		return fmt.Errorf("a list of nodes is an array, not a %s", t.kind(i))
	}
	for i = t.space(i + 1); t.b[i] != ']'; {
		e := t.end(i)
		if err := f(span{i, e}); err != nil {
			return err
		}
		if i = t.space(e); t.b[i] == ',' {
			i = t.space(i + 1)
		}
	}
	return nil
}
