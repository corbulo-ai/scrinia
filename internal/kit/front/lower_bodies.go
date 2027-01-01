package front

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/lower"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// lower lowers every callable of the file, so a decorator's row can name the op that applies it. A callable the
// language or the lowering fails on, a panic of the lowering included, is stored Absent too and fails alone (task.failed).
func (dw *declWriter) lower() error {
	env := lower.Env{Lang: dw.l.h.ID(), Pkg: dw.pkg, Rows: dw.l.rows, RecordValues: dw.l.recordValues()}
	for i := range dw.tasks {
		tk := &dw.tasks[i]
		var body *model.Body
		var st lower.Stats
		err := tk.fn.Err
		if err == nil {
			err = capacity.Recover(func() (err error) {
				body, st, err = lower.Body(env, tk.fn, tk.origin)
				return err
			})
		}
		if lang.FuseTripped(dw.ru, err) {
			// the MaxOpsPerCallable fuse: the callable is stored Absent, never partial; the file's other callables
			// keep their bodies (each callable is lowered on its own)
			if body, err = dw.absent(tk.fn, model.ReasonBudget); err != nil {
				return err
			}
			st, tk.fused = lower.Stats{}, true
		}
		if err != nil {
			tk.failed = err
			if body, err = dw.absent(tk.fn, model.ReasonInternalFailure); err != nil {
				return err
			}
			st = lower.Stats{}
		}
		tk.body, tk.stats = body, st
	}
	return nil
}

// absent is the body stored for callable f when its translation passed the MaxOpsPerCallable fuse or failed (why:
// translate.UntranslatedBody, anchored on the language's function-definition row). Its exit is Open: nothing translated
// shows whether it returns.
func (dw *declWriter) absent(f *ctree.Func, why model.Reason) (*model.Body, error) {
	no := dw.l.h.FunctionRow()
	r, ok := dw.l.rows[no]
	if !ok {
		return nil, fmt.Errorf("%s: the function-definition row %d is not in the construct table", dw.l.h.Name(), no)
	}
	return translate.UntranslatedBody(dw.l.h.ID(), r, int(f.Site.Start), int(f.Site.End), model.ProvOpen(model.BasisSyntax, why), why)
}
