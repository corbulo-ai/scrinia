package memgraph

import (
	"cmp"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The run summary at each call: a call handing a function value to a repository function that runs it after
// it returns (model.BelowRecord.Runs, belowrun_runs.go) behaves as a library call stating the callback does — the
// function value is spawned or run later at the call:
//   - the call is effect Spawn (EventSpawn) or Schedule (EventSchedule), and its events list that kind (no object:
//     the helper's own objects are the helper's, as a spawn statement has none);
//   - its callbacks are the function values it hands, with the summary's timing (FamCallbackEntry rows, which
//     happens-before steps);
//   - where library code invokes the value (the helper hands it on to a library callback), the call registers it
//     (FamRegistration: its caller is the call, Open OutsideCode, an entry of kind Registered) and the creation's
//     run is the library's (FamCallbackCall, Open OutsideCode), as at the library call itself; where repository
//     code calls it, its stored calls name its callers and no row is added (a second row would list one caller twice);
//   - where the run of a function value it hands is not decided (stored into memory, handed to code with no facts),
//     callbacksOpen says why: the callbacks it lists may miss one.
// A call's callees are its call rows' (through dispatch nodes to their candidates): a callee a function value resolved
// across functions calls is not named here.

// runsHeld is the run summary as a load holds it, per call value.
type runsHeld struct {
	at   map[uint32][]heldRun    // call value → the runs of the function values it hands, in (slot, when, event, outside) order
	open map[uint32]model.Reason // call value → why the run of a function value it hands is not decided (the least reason)
	// joined: the rows and labels the summary makes are on the graph (a reader's load makes them with its rows; a
	// publication load, made before the below run, joins them once the record is stored: JoinRuns)
	joined bool
}

// heldRun is one run at a call: the operand slot of the function value, when and how it runs, and whether library
// code invokes it.
type heldRun struct {
	slot    uint32
	when    model.CallbackWhen
	event   model.EventKind
	outside bool
}

// holdRuns holds rec's run summary at each call of the load (nil or Absent: none), and labels each call with a run
// Spawn or Schedule.
func (gr *Graph) holdRuns(rec *model.BelowRecord) {
	gr.runs = runsHeld{at: map[uint32][]heldRun{}, open: map[uint32]model.Reason{}}
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return
	}
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		gr.helperRunsAt(f, rec, func(c uint32, row int) {
			v := f.value(c)
			slot := rec.RunSlot[row]
			if rec.RunWhen[row] == model.WhenInvalid {
				fn := false
				gr.invokedMade(f, c, slot, func(*fnInfo, uint32) { fn = true })
				if why, seen := gr.runs.open[v]; fn && (!seen || rec.RunWhy[row] < why) {
					gr.runs.open[v] = rec.RunWhy[row]
				}
				return
			}
			r := heldRun{slot: slot, when: rec.RunWhen[row], event: rec.RunEvent[row], outside: rec.RunOutside[row] != 0}
			if !slices.Contains(gr.runs.at[v], r) {
				gr.runs.at[v] = append(gr.runs.at[v], r)
			}
		})
	}
	for v, rs := range gr.runs.at {
		slices.SortFunc(rs, func(a, b heldRun) int {
			return cmp.Or(cmp.Compare(a.slot, b.slot), cmp.Compare(a.when, b.when), cmp.Compare(a.event, b.event), boolCmp(a.outside, b.outside))
		})
		for _, r := range rs {
			if r.event == model.EventSpawn {
				gr.addLabel(v, model.LabelSpawn)
			} else {
				gr.addLabel(v, model.LabelSchedule)
			}
		}
	}
}

// helperCallbacks visits each function value a call op c of f hands to a repository function that runs it after it
// returns: the callable it makes, the value making it, the run's timing and whether library code invokes it.
func (gr *Graph) helperCallbacks(f *fnInfo, visit func(c uint32, g *fnInfo, when model.CallbackWhen, made uint32, outside bool)) {
	if len(gr.runs.at) == 0 {
		return
	}
	for i, k := range f.b.Ops.Kind {
		if k != model.OpCall {
			continue
		}
		for _, r := range gr.runs.at[f.value(uint32(i))] {
			gr.invokedMade(f, uint32(i), r.slot, func(g *fnInfo, made uint32) { visit(uint32(i), g, r.when, made, r.outside) })
		}
	}
}

// helperCallbackRows are the callback rows of the runs at the calls of the load: per call and function value it
// hands, a FamCallbackEntry row to the start of the callable's entry block, and, where library code invokes it, a
// FamCallbackCall row from the value making it, Open OutsideCode.
func (gr *Graph) helperCallbackRows(rows []row) []row {
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		seen := map[row]bool{}
		add := func(x row) {
			if !seen[x] {
				seen[x] = true
				rows = append(rows, x)
			}
		}
		gr.helperCallbacks(f, func(c uint32, g *fnInfo, when model.CallbackWhen, made uint32, outside bool) {
			v := f.value(c)
			if outside && made != model.NoIndex {
				add(row{from: made, to: v, fam: FamCallbackCall, aux: uint32(when), compl: model.CompletenessOpen, reason: model.ReasonOutsideCode})
			}
			if len(g.b.Blocks.Exit) > 0 {
				add(row{from: v, to: g.blockStart(0), fam: FamCallbackEntry, aux: uint32(when)})
			}
		})
	}
	return rows
}

// JoinRuns holds below record rec's run summary on a load whose rows were made without it (a publication load, made
// before the below run stored it): the registration rows are made again with it, the callback rows it adds join the
// held ones, and its calls are labelled. A load that holds the summary already (a reader's load, or one joined
// before) is left as it is, and so is one given no record (nil: none stored yet).
func (gr *Graph) JoinRuns(rec *model.BelowRecord) {
	if gr.runs.joined || rec == nil {
		return // held already, or no record to join yet (a publication load holds none until the below run stores it)
	}
	gr.holdRuns(rec)
	gr.runs.joined = true
	if len(gr.runs.at) == 0 {
		return
	}
	reg := gr.registrationRows(nil)
	fams := map[graphaccess.Family]bool{FamRegistration: true}
	gr.Fwd = replaceFamilies(&gr.Fwd, fams, reg, false)
	gr.Rev = replaceFamilies(&gr.Rev, fams, reg, true)
	gr.Stats.Edges[FamRegistration] = len(reg)
	cb := append(heldRows(&gr.Fwd, FamCallbackEntry), heldRows(&gr.Fwd, FamCallbackCall)...)
	cb = gr.helperCallbackRows(cb)
	cfams := map[graphaccess.Family]bool{FamCallbackEntry: true, FamCallbackCall: true}
	gr.Fwd = replaceFamilies(&gr.Fwd, cfams, cb, false)
	gr.Rev = replaceFamilies(&gr.Rev, cfams, cb, true)
	gr.forgetKept()
	gr.forgetCallerSites() // families of the adjacency callers are read from were replaced
	gr.forgetKeyIndexes()  // and those the key indexes read (start_keys.go)
	gr.Stats.Edges[FamCallbackEntry], gr.Stats.Edges[FamCallbackCall] = 0, 0
	for _, r := range cb {
		gr.Stats.Edges[r.fam]++
	}
}
