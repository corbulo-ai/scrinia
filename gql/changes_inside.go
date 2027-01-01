package gql

import (
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// readOps are the operations whose value is one that a field or a variable held; addressOps take the address of one, which Rust does to
// write an element.
var (
	readOps    = []string{"FieldRead", "GlobalRead"}
	addressOps = []string{"AddrField", "AddrGlobal"}
)

// changesInside answers whether the function of read n changes what is inside the value that was read: writes or removes an element of
// it, appends to it or copies elements into it, also through a local, a part (`x[a:b]`) or an element of it. false: no operation that does
// is known to take the value; a call that is given it may still do so. null for an operation that is no read, and for an address with which
// no such operation is known: what is written through it is another question.
func (e *Engine) changesInside(ctx context.Context, n *query.Node) (any, error) {
	read := slices.Contains(readOps, attr(n, "op"))
	if !read && !slices.Contains(addressOps, attr(n, "op")) {
		return nil, nil
	}
	value := map[string]any{"kinds": []string{"value"}}
	into := func(role string, slot int, ops ...string) map[string]any {
		return map[string]any{"via": "changed by", "family": "operand", "adj": "out", "from": value,
			"edge": map[string]any{"aux": []string{role}, "slot": []int{slot}}, "to": map[string]any{"ops": ops}, "inLanes": []string{"value"}, "lane": "changed", "stop": true}
	}
	pass := func(role string, ops ...string) map[string]any {
		return map[string]any{"via": "the same value, or one inside it", "family": "operand", "adj": "out", "from": value,
			"edge": map[string]any{"aux": []string{role}}, "to": map[string]any{"ops": ops}, "inLanes": []string{"value"}}
	}
	st, err := queryStep(map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "changed"},
		"rules": []any{
			into("RoleBase", 0, "ElemWrite", "Invalidate"), into("RoleFlow", 0, "Append", "CopyElems"),
			pass("RoleStored", "Define", "Assign"), pass("RoleBase", "ElemRead"), pass("RoleFlow", "Slice"),
			map[string]any{"via": "def→use", "family": "def-use", "adj": "out", "from": value, "to": value, "inLanes": []string{"value"}},
		},
		"ends": []any{map[string]any{"name": "target", "inLanes": []string{"changed"}, "when": value}}}, []string{n.Handle}, true)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	if len(s.Result) == 0 && !read {
		return nil, nil
	}
	return len(s.Result) > 0, nil
}
