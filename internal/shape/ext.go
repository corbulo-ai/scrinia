package shape

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The shape language's own constructs, which the kit has no node for (ctree.Ext): channel operations and a spawned
// call, each written into the body through the kit's lowering as the model ops every language states them by.

// makeChanExt is MakeChan: a fresh unbuffered channel.
type makeChanExt struct{}

func (makeChanExt) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	return l.Ops().ChanMake(l.Head(e), model.NoOp)
}

// sendExt is Send: value Y sent on channel X.
type sendExt struct{}

func (sendExt) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	ch, v := l.Expr(e.X), l.Expr(e.Y)
	h := l.Head(e)
	h.Type, h.Panics = model.NoType, model.PanicSendOnClosed
	l.Ops().ChanSend(h, ch, v)
	return model.NoOp
}

// recvExt is Recv: a value received from channel X.
type recvExt struct{}

func (recvExt) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	return l.Ops().ChanRecv(l.Head(e), model.RecvPlain, l.Expr(e.X))
}

// spawnExt is Spawn: function value X called with Args in a new unit of execution (model.CallSpawn).
type spawnExt struct{}

func (spawnExt) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	callee := l.Expr(e.X)
	args := make([]model.ValIx, 0, len(e.Args))
	for _, a := range e.Args {
		args = append(args, l.Expr(a))
	}
	return l.Ops().Call(l.Head(e), model.CallSpawn, callee, model.NoOp, args...)
}
