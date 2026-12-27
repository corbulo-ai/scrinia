package memgraph

import (
	"context"
	"encoding/hex"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Where a contract keeps its variables (model.StorageSlots, StorageBases), read from its file's rows when it is asked and never held.

// declarationOf is the declaration of the node handle names; ok false where the generation holds none.
func (r *reader) declarationOf(ctx context.Context, handle string) (f *model.FileFragment, x model.DeclIx, ok bool, err error) {
	ns, err := r.nodes([]string{handle})
	if err != nil {
		return nil, 0, false, err
	}
	unit, key := model.NoIndex, model.KeyHash{}
	if k, isDecl := r.gr.Decl(ns[0]); isDecl {
		unit, key = k.Unit, k.Key
	} else if r.gr.Kinds[ns[0]] == KindCallable {
		unit, key = r.gr.cl.Nodes.Unit[ns[0]], r.gr.cl.Nodes.Key[ns[0]]
	}
	if unit == model.NoIndex {
		return nil, 0, false, nil
	}
	return r.gr.g.Declaration(ctx, unit, key)
}

// StorageLayout is where a type keeps its variables (query.Reader StorageLayout).
func (r *reader) StorageLayout(ctx context.Context, handle string) (*query.StorageLayout, error) {
	f, x, ok, err := r.declarationOf(ctx, handle)
	if err != nil {
		return nil, fmt.Errorf("memgraph: the declaration of %s: %w", handle, err)
	}
	if !ok {
		return nil, nil
	}
	out := &query.StorageLayout{}
	stated := false
	b, s := &f.Bases, &f.Slots
	for i, h := range b.Holder {
		if h != x {
			continue
		}
		stated = true
		if b.Why[i] != model.ReasonInvalid {
			out.Why = b.Why[i].String()
			continue
		}
		out.Base = "0x" + hex.EncodeToString(b.Slot[i][:])
	}
	for i, h := range s.Holder {
		if h != x {
			continue
		}
		stated = true
		if s.Why[i] != model.ReasonInvalid {
			out.Why = s.Why[i].String()
			continue
		}
		out.Rows = append(out.Rows, query.StoragePlace{Variable: symbolName(f, s.Var[i]), Slot: "0x" + hex.EncodeToString(s.Slot[i][:]),
			Offset: int(s.Offset[i]), Transient: s.Space[i] == model.StorageSpaceTransient})
	}
	if !stated {
		return nil, nil
	}
	return out, nil
}

// symbolName is the whole name of symbol s of file f, as an answer's declaration has it.
func symbolName(f *model.FileFragment, s model.SymIx) string {
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x) + "."
	}
	name := at(f.Syms.Pkg[s]) + at(f.Syms.Recv[s]) + at(f.Syms.Name[s])
	if name == "" {
		return ""
	}
	return name[:len(name)-1]
}
