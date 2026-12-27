package typescript

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// bodyRun is the body translate sub-units of one module, run but not yet settled: the file's fragment is built
// after them, from the decorator applications they record (decor_attrs.go), and settled before them.
type bodyRun struct {
	ids   []run.UnitID
	res   []run.Result
	calls []decorCall
}

// runBodies translates the callable bodies of owned module m of unit i: every callable's row named on the file (so a
// reused sub-unit's bodies are named as a computed one's), then one translate sub-unit per top-level callable,
// keyed by the language's version and its body key and typed over env (a group past the MaxOpsPerCallable fuse
// settled with Absent bodies, its failure counted in total); the decorator applications every
// sub-unit's output records are collected for the fragment.
func (p *plan) runBodies(ru run.Unit, i int, m *mod, sc *surfaces, env *tenv, keys map[int][32]byte, fw *lang.UnitFile,
	total *lang.Counters) (*bodyRun, error) {
	u := p.units[i]
	x := m.index()
	for _, d := range x.order {
		line, _ := m.s.pos(m.s.start[m.decls[d].node])
		if m.decls[d].sub == uint8(model.CallablePackageInit) {
			line = 1
		}
		fw.Names[x.rows[d]], fw.LineOf[x.rows[d]] = x.names[d], line
	}
	br := &bodyRun{}
	for _, top := range x.order {
		if m.top(top) != top {
			continue
		}
		id := run.UnitID{Step: model.StageTranslate, Kind: run.UnitFunction, Name: fmt.Sprintf("%s:%s [%s]", m.path, x.names[top], p.configs[u.config].label)}
		v, k := p.lang.Version(), keys[top]
		res, err := ru.Sub(id, run.KeyOf(v[:], k[:]), func() ([]byte, error) { return p.translateGroup(u, m, sc, env, ru, top) })
		if err != nil {
			return nil, err
		}
		// The MaxOpsPerCallable fuse: the sub-unit failed alone and the unit stores Absent bodies in its place.
		res, err = total.SettleFused(res, func() ([]byte, error) { return p.absentGroup(m, top) })
		if err != nil {
			return nil, err
		}
		if res.State != run.StateFailed {
			calls, err := decorCallsOf(res.Output)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", id.Name, err)
			}
			br.calls = append(br.calls, calls...)
		}
		br.ids, br.res = append(br.ids, id), append(br.res, res)
	}
	return br, nil
}

// settle settles the module's body sub-units on the file, their counters added to the unit's (rows, coverage,
// record counts) and their bodies captured for -explain.
func (br *bodyRun) settle(p *plan, m *mod, fw *lang.UnitFile, total *lang.Counters, rows map[uint16]int64, stats map[string]int64) error {
	x := m.index()
	for k, res := range br.res {
		if !settleSub(fw, res, total) {
			continue
		}
		bs, err := bodyStatsOf(res.Output)
		if err != nil {
			return fmt.Errorf("%s: %w", br.ids[k].Name, err)
		}
		total.Add(&bs.Counters)
		lang.AddCounts(rows, bs.Rows)
		bs.counts(stats)
		if p.explain != nil && p.explain.file == m.path {
			names := map[uint32]string{}
			for d, r := range x.rows {
				names[r] = x.names[d]
			}
			if err := p.explain.captureBodies(res.Output, names); err != nil {
				return err
			}
		}
	}
	return nil
}
