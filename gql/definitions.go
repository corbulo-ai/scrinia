package gql

import (
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// What a value is taken from that is not computed where it stands: a local where it is read (Op.definitions), a local at the start
// of a block (Block.joins), a Merge (Op.inputs), a result of the function where it is left (Block.returned).

// definitions are those of the rows of a batch, read together.
type definitions struct {
	of    map[string][]query.Definition // by the row's handle; nil: not known
	joins *hopBatch                     // the joins among them, whose own are read together
}

// readDefinitions are those that read has for h, asked with the rows of b that are not in d yet.
func (d *definitions) readDefinitions(ctx context.Context, b *hopBatch, h string, read func(context.Context, []string) (map[string][]query.Definition, error)) ([]query.Definition, error) {
	if _, is := d.of[h]; is {
		return d.of[h], nil
	}
	b.add(h)
	asked := slices.DeleteFunc(slices.Clone(b.rows), func(r string) bool { _, is := d.of[r]; return is })
	asked = b.parts.next("definitions", asked, h)
	got, err := read(ctx, asked)
	if err != nil {
		return nil, err
	}
	for _, r := range asked {
		d.of[r] = nil
		if is, known := got[r]; known {
			d.of[r] = append([]query.Definition{}, is...)
		}
		for _, x := range got[r] {
			if x.Join != nil {
				d.joins.add(x.Value)
			}
		}
	}
	return d.of[h], nil
}

// batched is the batch b with what its rows are taken from; one of its own where a row stands alone (nil).
func batched(b *hopBatch) *hopBatch {
	if b == nil {
		b = &hopBatch{}
	}
	if b.defined == nil {
		b.defined = &definitions{of: map[string][]query.Definition{}, joins: &hopBatch{}}
		b.returned = &definitions{of: map[string][]query.Definition{}}
	}
	return b
}

// definitionRows are the definitions of h as rows of typ; null where they are not known.
func (e *Engine) definitionRows(ctx context.Context, b *hopBatch, h, typ string) (any, error) {
	b = batched(b)
	of, err := b.defined.readDefinitions(ctx, b, h, e.rn.rd.Definitions)
	if err != nil || of == nil {
		return any(nil), err
	}
	out := []*obj{}
	for _, x := range of {
		o := newObj(typ)
		o.vals["reason"], o.vals["from"], o.vals["op"], o.vals["join"] = x.Reason, x.From, (*obj)(nil), (*obj)(nil)
		if x.Join != nil {
			o.vals["join"] = e.joinRow(b.defined.joins, x)
		} else if x.Op != nil {
			o.vals["op"] = e.opRow(x.Op, nil)
		}
		out = append(out, o)
	}
	return out, nil
}

// joinRow is the join that x is, one of batch b.
func (e *Engine) joinRow(b *hopBatch, x query.Definition) *obj {
	o := newObj("Join")
	o.vals["id"], o.vals["local"], o.vals["block"], o.vals["recovered"] = x.Join.ID, nilIfEmpty(x.Join.Local), x.Join.Block, x.Join.Recovered
	o.lazy["inputs"] = func(ctx context.Context, _ call) (any, error) { return e.definitionRows(ctx, b, x.Value, "JoinInput") }
	return o
}

// opDefinitions is Op.definitions of value node n: null for one that reads no local.
func (e *Engine) opDefinitions(ctx context.Context, b *hopBatch, n *query.Node) (any, error) {
	if attr(n, "op") != "Use" {
		return any(nil), nil
	}
	return e.definitionRows(ctx, b, n.Handle, "Definition")
}

// opInputs is Op.inputs of value node n: null for one that is no Merge.
func (e *Engine) opInputs(ctx context.Context, b *hopBatch, n *query.Node) (any, error) {
	if attr(n, "op") != "Merge" {
		return any(nil), nil
	}
	return e.definitionRows(ctx, b, n.Handle, "JoinInput")
}

// blockJoins is Block.joins of the block of handle h.
func (e *Engine) blockJoins(ctx context.Context, b *hopBatch, h string) (any, error) {
	b = batched(b)
	of, err := b.defined.readDefinitions(ctx, b, h, e.rn.rd.Definitions)
	if err != nil || of == nil {
		return any(nil), err
	}
	out := []*obj{}
	for _, x := range of {
		out = append(out, e.joinRow(b.defined.joins, x))
	}
	return out, nil
}

// blockReturned is Block.returned of the block of handle h.
func (e *Engine) blockReturned(ctx context.Context, b *hopBatch, h string) (any, error) {
	b = batched(b)
	of, err := b.returned.readDefinitions(ctx, b, h, e.rn.rd.Returned)
	if err != nil || of == nil {
		return any(nil), err
	}
	out := []*obj{}
	for _, x := range of {
		out = append(out, e.opRow(x.Op, nil))
	}
	return out, nil
}
