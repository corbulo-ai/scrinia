package lower

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// enter makes w where the ops lowered from now on were written, and returns what restores the one before it: the
// ops lowered in between carry w's expansion (model.Expansions), those after the restore the enclosing node's. A
// nil w (a node the language made, with no token of its own) keeps the enclosing node's.
func (l *lowerer) enter(w *ctree.Written) func() {
	if w == nil {
		return func() {}
	}
	l.mark()
	prev := l.written
	l.written = w
	return func() {
		l.mark()
		l.written = prev
	}
}

// mark gives the ops lowered since the last mark the expansion they were written by, if a macro wrote them.
func (l *lowerer) mark() {
	ops := l.b.Ops()
	n := ops.NumOps()
	if w := l.written; w != nil && w.Macro != "" {
		for i := l.marked; i < n; i++ {
			ops.AddExpansion(model.OpIx(i), w.Macro, w.File, w.At, w.Line, w.Expansion)
		}
	}
	l.marked = n
}
