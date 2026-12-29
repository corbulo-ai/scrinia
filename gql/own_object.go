package gql

import (
	"context"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// ownObjectFields sets, on an operation's row, the identity of the value it computes, whether that value is the
// code's own instance, whether a call runs on it, and the storage an access names. Each is the load's attribute of
// the node (memgraph value_identity.go, held_receiver.go, held_paths.go); a node that shows none answers null.
func (e *Engine) ownObjectFields(o *obj, n *query.Node) {
	o.vals["valueIdentity"] = nilIfEmpty(attr(n, "valueClass"))
	o.lazy["ownInstance"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "ownInstance") }
	o.lazy["ownCall"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "internalCall") }
	how, why := runsAs(n)
	o.vals["runsAs"], o.vals["runsAsOpen"] = nilIfEmpty(how), nilIfEmpty(why)
	o.vals["access"] = (*obj)(nil)
	if path := attr(n, "accessPath"); path != "" {
		delete(o.vals, "access")
		o.lazy["access"] = func(ctx context.Context, _ call) (any, error) { return e.accessOf(ctx, n, path) }
	}
}

// accessOf is the storage access n names: its path, and the ends of its stored access-path rows in slot order: the
// value its chain starts at (slot 0), then each element step's key operand (slot 1 + the step's position), which is
// the path's order. The load writes the path and the rows from one stored row, the starting value's first: an access
// with a path and no row is a defect.
func (e *Engine) accessOf(ctx context.Context, n *query.Node, path string) (*obj, error) {
	ends, err := e.slotted(ctx, n.Handle, "access-path", query.Forward, query.NodeValue, e.opRow)
	if err != nil {
		return nil, err
	}
	if len(ends) == 0 {
		return nil, defect("%s names the storage path %q and no value it starts at", n.ID, path)
	}
	o := newObj("Access")
	o.vals["path"], o.vals["root"], o.vals["keys"], o.vals["variable"] = path, ends[0], ends[1:], (*obj)(nil)
	if v := attr(n, "accessVariable"); v != "" {
		cut := strings.LastIndexByte(v, ' ') // a field's name holds none
		if cut < 0 {
			return nil, defect("%s names the start of its storage path as %q", n.ID, v)
		}
		h, name := v[:cut], v[cut+1:]
		delete(o.vals, "variable")
		o.lazy["variable"] = func(ctx context.Context, _ call) (any, error) { return e.fieldOf(ctx, nil, h, name) }
	}
	return o, nil
}
