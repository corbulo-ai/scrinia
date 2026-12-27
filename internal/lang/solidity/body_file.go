package solidity

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// secBodyRows is a bodyRowsRecord: the counters of one file's body translation, kept with its output so a reused
// sub-unit still reports them.
const secBodyRows = secResolve + 1

// bodyRows are the counters of a file's body translation: the counters every language keeps, and every construct
// row of the bodies' syntax, translated or pending (by the stage whose code will translate it).
type bodyRows struct {
	lang.Counters
	Pending map[uint16]int64
}

func newBodyRows() *bodyRows {
	return &bodyRows{Counters: lang.NewCounters(), Pending: map[uint16]int64{}}
}

// bodyRowsRecord is bodyRows in the store layout: one key and count per counter.
type bodyRowsRecord struct {
	Key     []model.StrIx
	N       []int64
	Strings model.Strings
}

const (
	statBodies  = "bodies"
	statOps     = "ops"
	statMaxOps  = "max ops"
	statTrunc   = "truncated"
	statOpaque  = "opaque "
	statRow     = "row "
	statPending = "pending "
)

func (s *bodyRows) record() *bodyRowsRecord {
	r := &bodyRowsRecord{}
	in := model.NewInterner(&r.Strings)
	add := func(k string, n int64) {
		if n != 0 {
			r.Key, r.N = append(r.Key, in.Intern(k)), append(r.N, n)
		}
	}
	add(statBodies, s.Bodies)
	add(statOps, s.Ops)
	add(statMaxOps, s.MaxOps)
	add(statTrunc, s.Truncated)
	for _, k := range sortedNames(s.Opaque) {
		add(statOpaque+k, s.Opaque[k])
	}
	for _, no := range sortedRows(s.Rows) {
		add(rowKey(statRow, no), s.Rows[no])
	}
	for _, no := range sortedRows(s.Pending) {
		add(rowKey(statPending, no), s.Pending[no])
	}
	return r
}

// bodyRowsOf reads the counters of a body sub-unit's output.
func bodyRowsOf(out []byte) (*bodyRows, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secBodyRows)
	if !ok {
		return nil, fmt.Errorf("%w: a body output without its counters", store.ErrCorrupt)
	}
	var r bodyRowsRecord
	if err := b.View(i, secBodyRows, &r); err != nil {
		return nil, err
	}
	if len(r.Key) != len(r.N) {
		return nil, fmt.Errorf("%w: body counter columns differ", store.ErrCorrupt)
	}
	s := newBodyRows()
	for k := range r.Key {
		if int(r.Key[k]) >= r.Strings.Len() {
			return nil, fmt.Errorf("%w: body counter key %d", store.ErrCorrupt, r.Key[k])
		}
		key, n := r.Strings.At(r.Key[k]), r.N[k]
		row := func(prefix string) (uint16, bool) {
			v, err := strconv.ParseUint(strings.TrimPrefix(key, prefix), 10, 16)
			return uint16(v), err == nil
		}
		switch {
		case key == statBodies:
			s.Bodies = n
		case key == statOps:
			s.Ops = n
		case key == statMaxOps:
			s.MaxOps = n
		case key == statTrunc:
			s.Truncated = n
		case strings.HasPrefix(key, statOpaque):
			s.Opaque[strings.TrimPrefix(key, statOpaque)] = n
		case strings.HasPrefix(key, statRow):
			no, ok := row(statRow)
			if !ok {
				return nil, fmt.Errorf("%w: body counter %q", store.ErrCorrupt, key)
			}
			s.Rows[no] = n
		case strings.HasPrefix(key, statPending):
			no, ok := row(statPending)
			if !ok {
				return nil, fmt.Errorf("%w: body counter %q", store.ErrCorrupt, key)
			}
			s.Pending[no] = n
		default:
			return nil, fmt.Errorf("%w: body counter %q", store.ErrCorrupt, key)
		}
	}
	return s, nil
}

// uncheckedProbe, when set (tests only), is called with every translated body and the values translated inside its
// unchecked blocks (order 3b reads them to mark the checked arithmetic).
var uncheckedProbe func(name string, b *model.Body, unchecked []model.ValIx)

// fileBodies are the bodies of file f's callables (translateBodies) in one output: a SecBody section per callable, keyed by
// its row, the counters, and the calls of held library functions.
func (p *plan) fileBodies(ctx context.Context, ru run.Unit, f int, content []byte, tasks []bodyTask) (out []byte, err error) {
	ft, err := p.translateBodies(ctx, f, content, tasks, func(err error) bool { return lang.FuseTripped(ru, err) })
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	for k, tk := range tasks {
		if err := b.Add(store.SecBody, 0, tk.row, ft.bodies[k]); err != nil {
			return nil, err
		}
	}
	if err := b.Add(secBodyRows, 0, 0, ft.stats.record()); err != nil {
		return nil, err
	}
	if calls := p.libraryCallsOf(ft); calls != nil {
		if err := b.Add(secLibraryCalls, 0, 0, calls); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

// translateBodies translates the bodies of file f's callables (tasks, in Callables row order). The file is parsed again; each
// task's syntax is found by its span. tripped reports an error that is a callable past the op fuse: its body is Absent.
func (p *plan) translateBodies(ctx context.Context, f int, content []byte, tasks []bodyTask, tripped func(error) bool) (_ *fileTr, err error) {
	w, err := p.lang.newWalker(content)
	if err != nil {
		return nil, err
	}
	tr, err := treesitter.Parse(ctx, p.lang.grammar, content)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	w.t = tr
	fl, err := p.lang.bodyFields()
	if err != nil {
		return nil, err
	}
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
	ft := &fileTr{tasks: tasks, bodies: make([]*model.Body, len(tasks)), stats: newBodyRows(), outside: make([]map[model.Site]bool, len(tasks))}
	for k, tk := range tasks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if tk.kind == taskChain || tk.kind == taskYul {
			continue // translated inside the body creating or defining it
		}
		x := newBx(p, f, w, fl, nodes, tk)
		x.file, x.ix = ft, k
		if err := x.finish(x.translate()); err != nil {
			if !tripped(err) {
				return nil, fmt.Errorf("%s: %w", tk.name, err)
			}
			if err := ft.absentGroup(k); err != nil {
				return nil, err
			}
		}
	}
	for k, tk := range tasks {
		if ft.bodies[k] == nil {
			return nil, fmt.Errorf("%s: no body was translated", tk.name)
		}
	}
	return ft, nil
}

// absentGroup replaces the bodies of task top and of the continuations and Yul functions translated inside it when
// its translation passed the MaxOpsPerCallable fuse (translate.Body.Finish): an Absent body (translate.AbsentBody,
// anchored on the function_definition row) for each, counted as one truncated callable (and one failed translation:
// work).
// The file's other callables keep their bodies; nothing of the group is stored partial.
func (ft *fileTr) absentGroup(top int) error {
	r, ok := rowByNo(rFunctionDefinition)
	if !ok {
		return fmt.Errorf("no construct row %d", rFunctionDefinition)
	}
	for k, tk := range ft.tasks {
		if !ft.inGroup(k, top) {
			continue
		}
		body, err := translate.AbsentBody(ID, r.Row, int(tk.start), int(tk.end), model.ProvOpen(model.BasisSyntax, model.ReasonBudget))
		if err != nil {
			return fmt.Errorf("%s: %w", tk.name, err)
		}
		ft.bodies[k] = body
	}
	ft.stats.Truncated++
	return nil
}

// inGroup reports whether task k is top or is translated inside it (its parent chain reaches top).
func (ft *fileTr) inGroup(k, top int) bool {
	for ; k >= 0; k = ft.tasks[k].parent {
		if k == top {
			return true
		}
		if ft.tasks[k].kind != taskChain && ft.tasks[k].kind != taskYul {
			return false
		}
	}
	return false
}
