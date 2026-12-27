package rust

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// fileBodies holds what the translations of one file's bodies share: the file parsed again (each task's syntax is
// found by its span), its macro expansions parsed, the typer, and every task's body as it is translated. It is made
// on the first group translated (open) and closed when the file's groups are settled.
type fileBodies struct {
	p      *plan
	u      *unit
	tasks  []bodyTask
	us     *unitShapes
	e      *env
	tr     *treesitter.Tree
	ty     *typer
	fc     *fileCtx
	nodes  map[[2]uint32]treesitter.Node
	bodies []*model.Body
}

// openFileBodies parses the file again and prepares its tasks' translation.
func (p *plan) openFileBodies(ctx context.Context, u *unit, content []byte, t *crateTable, e *env, us *unitShapes, tasks []bodyTask, fe *fileExp) (fb *fileBodies, err error) {
	fe.fill(content)
	tr, err := treesitter.Parse(ctx, p.lang.grammar, content)
	if err != nil {
		return nil, err
	}
	fb = &fileBodies{p: p, u: u, tasks: tasks, us: us, e: e, tr: tr, bodies: make([]*model.Body, len(tasks))}
	defer func() {
		if err != nil {
			err = errors.Join(err, fb.close())
			fb = nil
		}
	}()
	ty, err := newTyper(p.lang.grammar, tr, content, t, u.id)
	if err != nil {
		return nil, err
	}
	ty.w.src, ty.w.fe = fe.ext, fe
	fb.ty = ty
	fb.fc = &fileCtx{ctx: ctx, src: fe.ext, grammar: p.lang.grammar, fe: fe, blocks: map[span]treesitter.Node{}}
	nodes := map[[2]uint32]treesitter.Node{}
	var index func(n treesitter.Node)
	index = func(n treesitter.Node) {
		nodes[[2]uint32{n.Start(), n.End()}] = n
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok {
				index(c)
			}
		}
	}
	index(tr.Root())
	if err := fb.cfgSelectNodes(tr.Root(), index); err != nil {
		return nil, err
	}
	blockOf := map[*segment]treesitter.Node{}
	for _, s := range fe.segs { // the expansions: their nodes are the bodies' too
		st, err := parseSegment(ctx, p.lang.grammar, fe, s)
		if err != nil {
			return nil, err
		}
		fb.fc.trees = append(fb.fc.trees, st)
		ty.w.placed(s, st.Root())
		index(st.Root())
		if err := fb.cfgSelectNodes(st.Root(), index); err != nil {
			return nil, err
		}
		if fn, ok := st.Root().NamedChild(0); ok && ty.w.kind(fn) == "function_item" {
			if b, ok := fn.Field(ty.fld["body"]); ok {
				blockOf[s] = b
			}
		}
	}
	for k := range fe.bodies {
		if segs := fe.byCall[k]; len(segs) == 1 {
			if b, ok := blockOf[segs[0]]; ok {
				fb.fc.blocks[k] = b
			}
		}
	}
	fb.nodes = nodes
	return fb, nil
}

// cfgSelectNodes indexes the items in the arms of each cfg_select! among the items of scope, whose bodies are the file's
// too: an arm's items are in no tree but the one it is parsed into (reparseItems).
func (fb *fileBodies) cfgSelectNodes(scope treesitter.Node, index func(treesitter.Node)) error {
	w, fc := fb.ty.w, fb.fc
	for i := range scope.NamedChildCount() {
		n, ok := scope.NamedChild(i)
		if !ok {
			continue
		}
		if m, ok := semiMacro(n, w.kind); ok {
			n = m
		}
		switch w.kind(n) {
		case "mod_item":
			if body, ok := n.Field(fb.ty.fld["body"]); ok {
				if err := fb.cfgSelectNodes(body, index); err != nil {
					return err
				}
			}
		case "macro_invocation":
			name, ok := n.Field(fb.ty.fld["macro"])
			if !ok || !isCfgSelect(w.text(name)) {
				continue
			}
			arms, _ := cfgSelectArms(n, fc.src, w.kind) // one that does not read declares nothing
			for _, a := range arms {
				t, err := reparseItems(fc.ctx, fc.grammar, fc.fe.scratch(), fc.src, a.start, a.end)
				if err != nil {
					return err
				}
				fc.trees = append(fc.trees, t)
				index(t.Root())
				if err := fb.cfgSelectNodes(t.Root(), index); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// close closes the trees the file's translations parsed.
func (fb *fileBodies) close() error {
	var err error
	if fb.fc != nil {
		for _, t := range fb.fc.trees {
			err = errors.Join(err, t.Close())
		}
	}
	return errors.Join(err, fb.tr.Close())
}

// groupOf is the index of the task whose translation translates task k: k itself, or the outermost body enclosing
// a closure (a closure is translated inside its parent's body, which captures for it).
func groupOf(tasks []bodyTask, k int) int {
	for tasks[k].kind == taskClosure {
		k = tasks[k].parent
	}
	return k
}

// group translates task top and the closures it holds into one output: a SecBody section per callable, keyed by
// its row. Each group is its own translate sub-unit, so a body that does not translate fails alone: its callable
// and its closures are absent and named, every other callable of the file keeps its body.
func (fb *fileBodies) group(ctx context.Context, top int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body, err := translateInferred(func() *bx {
		x := newBx(fb.ty, fb.e, fb.tasks, top, fb.nodes, fb.fc.fe)
		x.bodies, x.fc, x.us = fb.bodies, fb.fc, fb.us
		return x
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", fb.tasks[top].name, err)
	}
	fb.bodies[top] = body
	b := store.NewBuilder(store.KindFragment, fb.p.lang.stamps())
	for k, tk := range fb.tasks {
		if groupOf(fb.tasks, k) != top {
			continue
		}
		if fb.bodies[k] == nil {
			return nil, fmt.Errorf("%s: its enclosing body did not translate it", tk.name)
		}
		if err := b.Add(store.SecBody, 0, tk.row, fb.bodies[k]); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

// absentGroup is the output of group top when its translation passed the MaxOpsPerCallable fuse: an Absent body
// (translate.AbsentBody, anchored on the function_item row) for the callable and each closure in it, in the rows
// the translation would have filled. Its exit is Open: nothing translated shows whether it returns.
func (p *plan) absentGroup(tasks []bodyTask, top int) ([]byte, error) {
	r, ok := rowByNo(rFunctionItem)
	if !ok {
		return nil, fmt.Errorf("no construct row %d", rFunctionItem)
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	for k, tk := range tasks {
		if groupOf(tasks, k) != top {
			continue
		}
		body, err := translate.AbsentBody(ID, r.Row, int(tk.start), int(tk.end), model.ProvOpen(model.BasisSyntax, model.ReasonBudget))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", tk.name, err)
		}
		if err := b.Add(store.SecBody, 0, tk.row, body); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

// settleBodies settles the bodies of one owned file's callables, one translate sub-unit per group (a callable and
// the closures in it: groupOf), on the file's work. The file is parsed again only when a group is not reused from
// the cache. A group that fails is counted and contributes no sections: its callables are absent, named by the
// failed sub-unit, and the file's other callables keep their bodies.
func (p *plan) settleBodies(ctx context.Context, ru run.Unit, i int, m member, digest []byte, u *unit, path string, content []byte,
	t *crateTable, e *env, us *unitShapes, tasks []bodyTask, fe *fileExp, fw *lang.UnitFile, total lang.Counters) (err error) {
	var fb *fileBodies
	defer func() {
		if fb != nil {
			err = errors.Join(err, fb.close())
		}
	}()
	for k, tk := range tasks {
		if tk.kind == taskClosure {
			continue
		}
		id := run.UnitID{Step: model.StageTranslate, Kind: run.UnitFunction, Name: path + ":" + tk.name + " [" + u.name + "]"}
		key := p.fileKey(i, m, append(append([]byte(nil), digest...), "body "+strconv.FormatUint(uint64(tk.row), 10)...))
		res, err := ru.Sub(id, key, func() ([]byte, error) {
			if fb == nil {
				var err error
				if fb, err = p.openFileBodies(ctx, u, content, t, e, us, tasks, fe); err != nil {
					return nil, err
				}
			}
			out, err := fb.group(ctx, k)
			return out, lang.Fused(ru, path+":"+tk.name, err)
		})
		if err != nil {
			return err
		}
		// The MaxOpsPerCallable fuse: the group's sub-unit failed alone and the file holds Absent bodies for it.
		res, err = total.SettleFused(res, func() ([]byte, error) {
			total.Truncated++
			return p.absentGroup(tasks, k)
		})
		if err != nil {
			return err
		}
		if res.State == run.StateFailed {
			total.Calls[lang.TranslateFailures]++
			fw.Failed = append(fw.Failed, res)
			continue
		}
		fw.Subs = append(fw.Subs, res)
		if p.explain != nil && p.explain.file == path {
			if err := p.explain.captureGroup(res.Output, tasks, k); err != nil {
				return err
			}
		}
	}
	return nil
}
