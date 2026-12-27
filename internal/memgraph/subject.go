package memgraph

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The subjects of handles: which handle kind names a node, and the node a handle names.

// subject is the kind of handle naming node n: fn for a call-layer node, call, read or op for an op's value (call
// ops are @call-ops of common.json; a read is an op reading a cell other code may write), value for a merge, and
// the Section node kind for every other node.
func (gr *Graph) subject(n uint32) query.HandleKind {
	switch gr.Kinds[n] {
	case KindCallable:
		return query.HandleFn
	case KindValue:
		f, i := gr.fns[gr.Owner[n]], gr.Local(n)
		if i >= uint32(len(f.b.Ops.Kind)) {
			return query.HandleValue
		}
		if k, ok := opSubjects[f.b.Ops.Kind[i]]; ok {
			return k
		}
		return query.HandleOp
	case KindDecl:
		switch gr.NodeID(n)[0] {
		case 'f':
			return query.HandleField
		case 'g':
			return query.HandleGlobal
		case 'k':
			return query.HandleConstant
		case 'y':
			return query.HandleTypeDecl
		}
		return query.HandleDecl
	}
	return query.HandleKind(sectionKind[gr.Kinds[n]])
}

// opSubjects are the ops whose value a narrower handle kind than op names.
var opSubjects = map[model.OpKind]query.HandleKind{model.OpCall: query.HandleCall, model.OpOpaqueCall: query.HandleCall,
	model.OpGlobalRead: query.HandleRead, model.OpFieldRead: query.HandleRead, model.OpElemRead: query.HandleRead,
	model.OpLoad: query.HandleRead, model.OpChanRecv: query.HandleRead}

// handle is node n's handle in the held generation.
func (gr *Graph) handle(n uint32) query.Handle {
	return query.Handle{Kind: gr.subject(n), Generation: gr.g.Pointer.Manifest, ID: gr.NodeID(n)}
}

// nodeOfHandle is the node handle s names. A handle of another generation is stale (never re-resolved); one whose
// id names no node is an unknown subject; one whose kind does not name the node is the wrong subject kind.
func (gr *Graph) nodeOfHandle(s string) (uint32, error) {
	h, err := query.ParseHandle(s)
	if err != nil {
		return 0, err
	}
	if h.Kind == query.HandleGroup {
		return 0, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s: %w", s, query.ErrAnswerLocal))
	}
	if h.Generation != gr.g.Pointer.Manifest {
		return 0, fmt.Errorf("%w: handle %s is of generation %s, the one read is %s", query.ErrStale, s, h.Generation,
			gr.g.Pointer.Manifest)
	}
	n, err := gr.NodeOf(h.ID)
	if err != nil {
		return 0, query.Refuse(query.UnknownSubject, err)
	}
	if sub := gr.subject(n); !h.Kind.Names(sub) {
		return 0, query.Refuse(query.WrongSubjectKind, fmt.Errorf("handle %s names a %s, not a %s", s, sub, h.Kind))
	}
	return n, nil
}

// PlaceOf places the node a node id or a handle names (Node.ID or Node.Handle of an answer, or a break's At or FarKey)
// as an answer's node: its id, handle, kind, name, and its file and line where it has them. A text naming no node of
// the held generation is refused; a handle of another generation is stale.
func (gr *Graph) PlaceOf(ctx context.Context, idOrHandle string) (query.Node, error) {
	id := idOrHandle
	if strings.Contains(idOrHandle, "|") {
		n, err := gr.nodeOfHandle(idOrHandle)
		if err != nil {
			return query.Node{}, err
		}
		return gr.placed(ctx, n)
	}
	n, err := gr.NodeOf(id)
	if err != nil {
		return query.Node{}, query.Refuse(query.UnknownSubject, err)
	}
	return gr.placed(ctx, n)
}
