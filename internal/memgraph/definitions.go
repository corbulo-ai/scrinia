package memgraph

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Definitions answers from the rows held of the derived facts (DefUses, MergeTable, MergeInputs) and of the body (a Merge op's
// incoming values); query.Reader.
func (r *reader) Definitions(ctx context.Context, handles []string) (map[string][]query.Definition, error) {
	nodes, err := r.nodes(handles)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]query.Definition, len(nodes))
	joins := map[*fnInfo]map[model.BlockIx][]uint32{} // the joins of a function by their block, made once for all its blocks
	for i, n := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, ok := r.gr.fnAt(n)
		if !ok || f.d.Head.Status != model.DeriveComplete {
			continue
		}
		var rows []query.Definition
		if r.gr.Kinds[n] == KindBlock {
			if joins[f] == nil {
				joins[f] = map[model.BlockIx][]uint32{}
				for m, b := range f.d.Merges.Block {
					joins[f][b] = append(joins[f][b], uint32(m))
				}
			}
			for _, m := range joins[f][model.BlockIx(n-f.off[1])] {
				d, err := r.definition(ctx, f, uint32(len(f.b.Ops.Kind))+m)
				if err != nil {
					return nil, err
				}
				rows = append(rows, d)
			}
		} else if rows, err = r.valueDefinitions(ctx, f, n); err != nil {
			return nil, err
		}
		out[handles[i]] = rows
	}
	return out, nil
}

// Returned answers from the values that a block's exit holds; query.Reader.
func (r *reader) Returned(ctx context.Context, blocks []string) (map[string][]query.Definition, error) {
	nodes, err := r.nodes(blocks)
	if err != nil {
		return nil, err
	}
	out := map[string][]query.Definition{}
	for i, n := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, blk, ok := r.gr.blockOf(n)
		if !ok || f.b.Blocks.Exit[blk] != model.ExitReturn {
			continue
		}
		args := f.b.Blocks.Args[blk]
		values := make([]query.Definition, 0, args.N)
		for _, v := range f.b.Operands[args.Off : args.Off+args.N] {
			d, err := r.definition(ctx, f, uint32(v))
			if err != nil {
				return nil, err
			}
			values = append(values, d)
		}
		out[blocks[i]] = values
	}
	return out, nil
}

// valueDefinitions are the definitions of value node n of f.
func (r *reader) valueDefinitions(ctx context.Context, f *fnInfo, n uint32) ([]query.Definition, error) {
	if r.gr.Kinds[n] != KindValue {
		return nil, fmt.Errorf("memgraph: definitions of %s, which is no block and no value", r.gr.NodeID(n))
	}
	var rows []query.Definition
	i := n - f.off[0]
	if m := i - uint32(len(f.b.Ops.Kind)); i >= uint32(len(f.b.Ops.Kind)) {
		sp := f.d.Merges.In[m]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			d := query.Definition{}
			if v := f.d.In.Value[k]; v != model.NoIndex {
				var err error
				if d, err = r.definition(ctx, f, v); err != nil {
					return nil, err
				}
			}
			d.From = strconv.Itoa(int(f.d.In.From[k]))
			rows = append(rows, d)
		}
		return rows, nil
	}
	if merge, is := f.b.AsMerge(model.OpIx(i)); is {
		for _, in := range merge.Incoming() {
			d, err := r.definition(ctx, f, uint32(in.Value))
			if err != nil {
				return nil, err
			}
			d.From = strconv.Itoa(int(in.From))
			rows = append(rows, d)
		}
		return rows, nil
	}
	var failed error
	r.gr.Rev.Edges(n, graphaccess.FamDefUse, func(k uint32) {
		d, err := r.definition(ctx, f, r.gr.Rev.To[k]-f.off[0])
		failed = errors.Join(failed, err)
		d.Reason = model.DefUseReason(r.gr.Rev.Aux[k]).String()
		rows = append(rows, d)
	})
	return rows, failed
}

// definition is derived value v of f as what gives another its value.
func (r *reader) definition(ctx context.Context, f *fnInfo, v uint32) (query.Definition, error) {
	n := f.value(v)
	d := query.Definition{Value: r.gr.handle(n).String()}
	if v < uint32(len(f.b.Ops.Kind)) {
		op, err := r.gr.place(ctx, n)
		if err != nil {
			return d, err
		}
		op.Attrs = r.gr.sortedAttrs(op.Attrs)
		d.Op = &op
		return d, nil
	}
	m := v - uint32(len(f.b.Ops.Kind))
	d.Join = &query.Join{ID: r.gr.NodeID(n), Block: strconv.Itoa(int(f.d.Merges.Block[m])), Recovered: f.d.Merges.Flags[m]&model.MergeRecovered != 0}
	if l := uint32(f.d.Merges.Local[m]); l < uint32(len(f.b.Locals.Name)) && f.b.Locals.Name[l] != model.NoStr {
		d.Join.Local = f.b.Strings.At(f.b.Locals.Name[l])
	}
	return d, nil
}
