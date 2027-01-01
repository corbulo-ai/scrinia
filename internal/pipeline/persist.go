package pipeline

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// persistInput is what a persisted-data run is given besides its graph: the languages whose files are schema sources,
// the statement steps of the one format that reads statements, and the catalogue's store rules.
type persistInput struct {
	schemaLangs map[model.LanguageID]bool
	ddl         memgraph.StatementSteps
	rules       *storeRules
}

func persistInputs(formats []lang.Format, cat *catalog.Catalog) (persistInput, error) {
	in := persistInput{schemaLangs: map[model.LanguageID]bool{}, rules: newStoreRules(cat)}
	for _, f := range formats {
		if _, ok := f.(lang.SchemaReader); ok {
			in.schemaLangs[f.ID()] = true
		}
		if sr, ok := f.(lang.StatementReader); ok {
			if in.ddl != nil {
				return persistInput{}, fmt.Errorf("pipeline: two formats read statements into schema steps (%s too)", f.Name())
			}
			in.ddl = sr.StatementSteps
		}
	}
	return in, nil
}

func (in persistInput) run(ctx context.Context, gr *memgraph.Graph) (*model.PersistRecord, error) {
	return gr.PersistRun(ctx, in.schemaLangs, in.rules, in.ddl)
}

// PersistRecord is the persisted-data record the publication's persist unit makes of graph gr (memgraph.PersistRun,
// given the formats' schema readers and the catalogue's store rules), outside a run: what a check of the run against
// another reading of the same graph compares.
func PersistRecord(ctx context.Context, gr *memgraph.Graph, formats []lang.Format, cat *catalog.Catalog) (*model.PersistRecord, error) {
	in, err := persistInputs(formats, cat)
	if err != nil {
		return nil, err
	}
	return in.run(ctx, gr)
}

// persistRun writes the persisted-data run (memgraph.PersistRun: the schema the generation's schema sources state,
// every store call's accesses) of the generation g names, as one unit of a publication step of its own, as the sync
// run is (syncRun), within the run's limits (QuestionMemory its step's budget, the held generation its cost). It
// follows origins (a receiver through an interface), so it runs after the reach run. Its key is the manifest, the code
// that computes the record (its name, store.GenPersistName), the catalogue's version (the store rules a call
// through an interface reads) and the reach record's presence; a record the manifest has under that name is reused
// while it lacks no input, or the same one (lacksNow). With the reach record absent the run goes on without it: a caller set the origins read is Open for the reach record's reason, and the record states it was made
// without it (Head.Lacks). A unit that fails, fails alone: the generation gets an Absent record with
// the failure's class and reason, and the publication goes on. Its lines: the collections, fields, accesses, gaps and
// schema statements not read, the input it was made without, or its absence.
func persistRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph,
	formats []lang.Format, cat *catalog.Catalog) ([]run.CoverageLine, error) {
	var lines []run.CoverageLine
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "persist run " + label, N: n, Written: written})
	}
	code := memgraph.PersistCode()
	// lacks is the reach record's Absent reason: the input a persisted-data record made now goes without
	lacks := func() (model.Reason, error) {
		rr, ok, err := g.Reach(ctx, memgraph.ReachCode())
		if err != nil {
			return model.ReasonInvalid, err
		}
		if !ok {
			return model.ReasonInvalid, fmt.Errorf("%w: the persist run found no reach record %s", store.ErrCorrupt, store.GenReachName(memgraph.ReachCode()))
		}
		return rr.Head.Absent, nil
	}
	stored := func() (bool, error) {
		r, ok, err := g.Persist(ctx, code)
		if err != nil || !ok || r.Head.Absent != model.ReasonInvalid {
			return false, err
		}
		want, err := lacks()
		return lacksNow(r.Head.Lacks, want), err
	}
	in, err := persistInputs(formats, cat)
	if err != nil {
		return nil, err
	}
	cv := cat.Version()
	built := int64(0)
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "persist " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()),
		// its shared tabulations are charged as they grow (UseCharge); past its step's budget it stops, and the
		// generation's persisted-data record is Absent with reason Budget
		StopAtBudget: true,
		Key: func([]run.Result) (run.Key, error) {
			without, err := lacks()
			if err != nil {
				return run.Key{}, err
			}
			return run.KeyOf([]byte("persist run"), []byte(g.Pointer.Manifest), []byte(store.GenPersistName(code)), cv[:],
				[]byte(without.String())), nil
		},
		Work: attempt(&lines, &built, func(ctx context.Context, u run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			without, err := lacks()
			if err != nil {
				return nil, err
			}
			start := exec.Now()
			prof := run.NewProfile(exec.Now)                                    // the unit's phases and questions
			prof.Announce(func(phase string) { exec.UnitPhase(u.ID(), phase) }) // where it is while it runs
			exec.UnitProfile(u.ID(), prof)                                      // a run closed before the unit settles reports its phases so far
			endLoad := prof.Phase("load")
			gr, loads := held, int64(0)
			if gr != nil && !gr.Joined() {
				if _, err := gr.JoinReach(ctx); err != nil {
					return nil, err
				}
			}
			if gr == nil {
				var err error
				if gr, _, err = memgraph.Profile(ctx, g, lim, nil, nil); err != nil {
					return nil, err
				}
				loads = 1
			}
			endLoad()
			endRun := prof.Phase("run")
			gr.UseProfile(prof)
			gr.UsePortions(unitPortions(g, u, "persist", code))
			chargeUnit(ctx, gr, u)               // the run's shared tabulations are the unit's
			gr.UseRelations(lim, exec.Scratch()) // the network reading's origin relations spill to the unit's scratch
			r, err := in.run(ctx, gr)
			gr.UseRelations(nil, "")
			gr.UseCharge(nil, nil)
			gr.UsePortions(nil)
			gr.UseProfile(nil)
			endRun()
			if err != nil {
				return nil, err
			}
			r.Head.Lacks = without
			ran := exec.Now()
			endStore := prof.Phase("store")
			if _, err := g.PutPersist(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			built = 1
			line("generation loads", loads, true)
			line("microseconds", ran.Sub(start).Microseconds(), true)
			lines = append(lines, prof.Lines(model.StagePublish, "persist run")...)
			return []byte{1}, nil
		}),
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err != nil {
		return nil, err
	}
	if len(res) != 1 {
		return nil, fmt.Errorf("the persist step returned %d results for its one unit", len(res))
	}
	if res[0].State == run.StateFailed {
		if _, err := g.PutPersist(ctx, code, store.AbsentPersist(res[0].Err.Reason, absentDetail(res[0].Err))); err != nil {
			return nil, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, nil
	}
	r, ok, err := g.Persist(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the persist unit settled but the generation has no persist record %s", store.ErrCorrupt, store.GenPersistName(code))
	}
	if err != nil {
		return nil, err
	}
	if r.Head.Lacks != model.ReasonInvalid {
		line(madeWithout("reach", r.Head.Lacks), 1, false)
	}
	line("collections", int64(r.Head.Collections), false)
	line("fields", int64(r.Head.Fields), false)
	line("accesses", int64(r.Head.Accesses), false)
	line("store calls not read", int64(r.Head.Gaps), false)
	line("schema statements not read", int64(r.Head.Open), false)
	line("made this run (0: reused)", built, true)
	return lines, nil
}

// storeRules are the catalogue's rules of library methods that run a statement: labelled Store, with a statement
// operand (EffectQuery) at an argument, and their parameters (EffectQueryParam) from an argument on.
type storeRules struct {
	handles  []catalog.HandleRule
	byMethod map[catalog.Callee]memgraph.StoreRule
	names    map[string]bool
	returns  map[catalog.Callee][][2]string
	rows     map[catalog.Callee]bool
	made     map[string]bool // Made
}

func newStoreRules(cat *catalog.Catalog) *storeRules {
	s := &storeRules{byMethod: map[catalog.Callee]memgraph.StoreRule{}, names: map[string]bool{}, returns: map[catalog.Callee][][2]string{},
		rows: map[catalog.Callee]bool{}}
	for _, p := range cat.Packages() {
		s.handles = append(s.handles, p.Handles...)
	}
	for _, c := range cat.Ruled() {
		for _, e := range cat.Lookup(c) {
			for _, t := range e.ResultTypes {
				// a type expression naming one library type: its package, then its name after the last dot
				if i := strings.LastIndexByte(t, '.'); i > 0 && i < len(t)-1 && !strings.ContainsAny(t, "[]<>(), *|") {
					s.returns[c] = append(s.returns[c], [2]string{t[:i], t[i+1:]})
				}
			}
		}
		labelled, query, params, variadic, tx := false, model.NoIndex, model.NoIndex, false, model.NoIndex
		table, fields, rowsSrc := model.NoIndex, model.NoIndex, model.NoIndex
		for _, e := range cat.Lookup(c) {
			for _, l := range e.Labels {
				labelled = labelled || l == model.LabelStore
			}
			for _, r := range e.Roles {
				if r.At.Kind != model.PositionArg || r.At.Field != "" {
					continue
				}
				slot := 3 + uint32(r.At.Index)
				switch {
				case r.Role == model.EffectQuery:
					query = slot
				case r.Role == model.EffectQueryParam && (params == model.NoIndex || slot < params):
					params, variadic = slot, e.RolesVariadic
				case r.Role == model.EffectTable:
					table = slot
				case r.Role == model.EffectFields:
					fields = slot
				case r.Role == model.EffectData:
					rowsSrc = slot
				}
			}
			for _, r := range e.Roles {
				if r.Role == model.EffectStatementRows && r.At.Kind == model.PositionReceiver {
					s.rows[c] = true
				}
				if r.Role == model.EffectTransaction && r.At.Kind == model.PositionReceiver {
					tx = 1
				}
			}
		}
		if labelled && query != model.NoIndex {
			s.byMethod[c] = memgraph.StoreRule{Query: query, Params: params, Variadic: variadic, Tx: tx, Table: model.NoIndex,
				Fields: model.NoIndex, Rows: model.NoIndex}
			s.names[c.Name] = true
		}
		if labelled && query == model.NoIndex && table != model.NoIndex && fields != model.NoIndex {
			// a bulk write: rows copied into a table's fields (pgx's CopyFrom)
			s.byMethod[c] = memgraph.StoreRule{Query: model.NoIndex, Params: model.NoIndex, Tx: tx, Table: table, Fields: fields, Rows: rowsSrc}
			s.names[c.Name] = true
		}
	}
	types := map[[2]string]bool{}
	for _, ts := range s.returns {
		for _, t := range ts {
			types[t] = true
		}
	}
	s.made = map[string]bool{}
	for c := range s.byMethod {
		s.made[c.Name] = s.made[c.Name] || types[[2]string{c.Pkg, c.Recv}]
	}
	for c := range s.rows {
		s.made[c.Name] = s.made[c.Name] || types[[2]string{c.Pkg, c.Recv}]
	}
	return s
}

// Method is the store rule of method m of library type pkg.typ.
func (s *storeRules) Method(pkg, typ, m string) (memgraph.StoreRule, bool) {
	r, ok := s.byMethod[catalog.Callee{Pkg: pkg, Recv: typ, Name: m}]
	return r, ok
}

// Methods are the library methods named m that have a store rule, by package and type.
func (s *storeRules) Methods(m string) []memgraph.StoreMethod {
	var out []memgraph.StoreMethod
	for c, r := range s.byMethod {
		if c.Name == m {
			out = append(out, memgraph.StoreMethod{Pkg: c.Pkg, Typ: c.Recv, Rule: r})
		}
	}
	slices.SortFunc(out, func(a, b memgraph.StoreMethod) int {
		return cmp.Or(strings.Compare(a.Pkg, b.Pkg), strings.Compare(a.Typ, b.Typ))
	})
	return out
}

// Returns are the library types the result of library callee pkg.recv.name is (its rules' ResultTypes).
func (s *storeRules) Returns(pkg, recv, name string) [][2]string {
	return s.returns[catalog.Callee{Pkg: pkg, Recv: recv, Name: name}]
}

// Rows reports whether method m of library type pkg.typ returns the rows of its receiver's last statement.
func (s *storeRules) Rows(pkg, typ, m string) bool {
	return s.rows[catalog.Callee{Pkg: pkg, Recv: typ, Name: m}]
}

// Made reports whether a rule's ResultTypes name a type that has a method m with a store rule, or one that returns rows.
func (s *storeRules) Made(m string) bool { return s.made[m] }

// Named reports whether a store rule is of a method named m.
func (s *storeRules) Named(m string) bool { return s.names[m] }

func (s *storeRules) Handle(typ string) (coll, field string, ok bool) {
	return catalog.Handle(s.handles, typ)
}
