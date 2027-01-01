package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// breaksAt records fact f's breaks (expand: steps hops taken, named an end reached), its otherwise break and, in a
// sub-query's tabulation, its dead end.
func (r *run) breaksAt(f fact, steps int, named bool) {
	gr, d, n, e := r.gr, r.d, f.node, f.entry
	r.givenPrivate(f)
	r.forwardBreaks(f)
	r.givenEnds(f)
	named = r.insideBreak(f, named) || named
	named = r.pointeeBreak(f, steps) || named
	r.unstatedBreaks(n)
	if d.Direction == query.Backward && r.members && gr.memberMade(f.read, n) == madeCopied {
		head, _, _ := pathHead(gr.memberPath(f.read))
		at, _ := gr.copyInto(n, head)
		r.brkKey("", ResBreak{At: at, Kind: "not_modelled", Reason: model.ReasonNotBuilt, Far: at, NoneStored: true,
			Detail: "the member is copied from another object of the type: the copy is not followed"})
	}
	if d.Direction == query.Backward && r.members && gr.memberMade(f.read, n) == madeUnstated {
		r.brkKey("", unsetBreak(n, n))
	}
	if r.crossing(f.read, n) {
		return // a written cell crossing other code: no break of its own (memforward.go)
	}
	// the read a fact carries on its other-code chain (a read carried on a memory chain the object predicate decides
	// is that chain's, memobject.go)
	ocRead := f.read != noRead && gr.otherCode(n)
	for i := range d.Breaks {
		br := &d.Breaks[i]
		why, cellHolds := r.cellEntryHolds(br.CellEntry, f)
		if br.UnlessStoredCallers && r.storedCallers {
			continue
		}
		if br.UnlessHeldCell && r.heldCell(f) {
			continue
		}
		if ofCallers(br) && cellHolds && r.importable(n) && (!br.Alone || steps == 0) && in(br.InLanes, f.lane) && br.Context.holds(e) && (!br.NoRead || !ocRead) {
			when := br.When
			when.OwnerOpen = No
			if r.holds(&when, n) {
				r.otherModuleCalls(n) // the index takes the caller set for closed: a main.go stands in the root of the module
				continue
			}
		}
		if cellHolds && (!br.Alone || steps == 0) && in(br.InLanes, f.lane) && br.Context.holds(e) && (!br.NoRead || !ocRead) &&
			(!br.Below || ocRead) && (!br.CleanupOpen || r.gr.cleanupOpen(n)) && r.holdsAt(len(d.Rules)+len(d.Ends)+i, &br.When, n) {
			if ofCallers(br) && r.othersToo(n) {
				named = true
				r.otherModuleCalls(n)
				continue
			}
			if br.Below {
				dec := r.decideCallFor(n, f.read)
				if !dec.breaks() {
					continue
				}
				named = true
				if r.variableStated(f) {
					continue // whatever the call runs, the variable's own writers are all there are (memvariable.go)
				}
				r.writtenBelowOnce(n, f, dec.writers)
				reason := dec.reason
				if reason == model.ReasonInvalid {
					reason = br.Reason // writers below, no open decision: the rule's stated reason
				}
				if r.subTabulation() {
					r.log.broke(f.id, reason, br.Kind)
					continue
				}
				far, err := gr.farKeyOf(n, br, r.candidateCode())
				if err != nil {
					r.err = err
					return
				}
				r.brkKey(fmt.Sprint(dec.key), ResBreak{At: n, Kind: br.Kind, Reason: reason, Detail: br.Detail,
					Candidates: gr.callCandidates(n, dec), Far: far})
				continue
			}
			named = true
			if br.CellEntry != CellEntryAny && r.variableStated(f) {
				continue
			}
			far, err := gr.farKeyOf(n, br, r.candidateCode())
			if err != nil {
				r.err = err
				return
			}
			reason := gr.breakReason(n, far, br, r.candidateCode())
			if why := r.entryReason(f); br.FromEntry && why != model.ReasonInvalid {
				reason = why
			}
			if why != model.ReasonInvalid {
				reason = why
			}
			if r.subTabulation() {
				r.log.broke(f.id, reason, breakKindOf(br.Kind, reason, br.Detail))
				continue
			}
			cands := gr.candidates(n, far, br, r.candidateCode())
			if br.FromEdge && gr.onlyPrints(n, cands) {
				reason = model.ReasonPrintedValue
			}
			b := ResBreak{At: n, Kind: br.Kind, Reason: reason, Detail: gr.breakDetail(n, br, cands),
				Candidates: cands, Far: far, NoneStored: br.NoneStored}
			sub := ""
			if e, _ := r.entryAt(n, f.read); br.CellEntry == CellEntryOwn && e != nil && e.unruled.n > 0 {
				if c, ok := gr.cellAt(f.read); ok {
					b.Unruled, b.Read = e.unruled, c.read
					sub = fmt.Sprint(c.read) // one gap for each read
				}
			}
			r.brkKey(sub, b)
		}
	}
	if r.fg != nil && r.err == nil && steps == 0 && !named && d.Otherwise != "" && (r.entryDecided(f) || r.provenNone(n)) {
		r.fg.closed[n] = true
	}
	// (a run a failed or cancelled sub-query stopped took no hop for that reason: it states nothing, r.err is its answer)
	if r.err == nil && steps == 0 && !named && d.Otherwise != "" && in(d.OtherwiseInLanes, f.lane) && !r.entryDecided(f) && r.holds(&d.OtherwiseWhen, n) &&
		!r.provenNone(n) {
		what := gr.Kinds[n].String()
		if gr.Kinds[n] == KindValue {
			what = gr.Op[n].String()
		}
		// no stored hop into a node that is no origin is an index defect, reported as one
		b := ResBreak{At: n, Kind: d.Otherwise, Reason: model.ReasonInternalFailure,
			Detail: "no stored edge the question follows leaves this " + what, Far: n, NoneStored: true}
		observeDefect(d.Name, gr, b)
		r.brkKey("", b)
	}
	if r.subTabulation() && steps == 0 && !named && !r.log.facts[f.id].brk && !r.entryDecided(f) {
		// a sub-query's trajectory that takes no hop and reaches no end and no break ends where no stored fact
		// authorises an end: a dead end is no closed set, so the sub-query is not closed. A fact whose
		// entry decision is made with no reason of its own ends with no answer of its own (as for the otherwise
		// break): its cell's state there is its other chains' (covered, mementry.go). At an object
		// that is no internal fault: what the object becomes beyond its cells (what holds it in place) is a fact the
		// index does not hold, so the dead end names that (objectEnd). Any other dead end names no reason or kind of
		// its own: the answer's are its real breaks', InternalFailure (no_stored_hop's) only when dead ends are all
		// it has (answer)
		if r.members && inElements(gr.memberPath(f.read)) && gr.chanObject(n) {
			// a channel's elements, entered by a send: they leave the channel only at its receives, which the send's
			// own cell (its memory node: the reads it reaches, the elements node its stored rows name, or its
			// state_at_call break) follows. Nothing else holds them, so no fact is missing here
			return
		}
		if why, ok := gr.objectEnd(n); ok {
			r.log.broke(f.id, why, "no_stored_hop")
			return
		}
		r.log.broke(f.id, model.ReasonInvalid, "")
	}
}

// provenNone reports a node whose stored facts prove that it yields nothing (Desc.OtherwiseUnless), and keeps that the
// answer met one: an answer empty for that reason is whole (endless).
func (r *run) provenNone(n uint32) bool {
	if r.d.OtherwiseUnless == nil || !r.holds(r.d.OtherwiseUnless, n) {
		return false
	}
	r.none = true
	return true
}

// endless records a break at each start of a whole answer that names no origin and no open step, of a question every
// reached value has an answer to (Desc.Endless): such an answer says nothing, and an answer that says nothing is never
// complete. Not at a start no path reaches, nor where the facts prove there is nothing (provenNone), nor in an answer
// cut on purpose (an earlier answer's mask, test code left out), which says so itself.
func (r *run) endless() {
	d, res := r.d, r.res
	if !d.Endless || r.none || len(res.Ends)+len(res.Breaks)+len(res.Frontier) > 0 || r.mask != nil || res.TestCodeLeftOut > 0 {
		return
	}
	for _, s := range res.Starts {
		if dead, ok := r.gr.unreached(s); ok && dead || !r.holds(&d.OtherwiseWhen, s) {
			continue
		}
		r.brkKey("", ResBreak{At: s, Kind: d.Otherwise, Reason: model.ReasonNotBuilt,
			Detail: "the trajectories from here reach no origin and no open step", Far: s, NoneStored: true})
	}
}

// chanObject reports whether object node n, of a function with facts, is a channel: the value of the op naming it
// (a make, the read that gives it, a parameter) has a channel type.
func (gr *Graph) chanObject(n uint32) bool {
	if gr.Kinds[n] != KindObject || !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return false
	}
	f := gr.fns[gr.Owner[n]]
	op := f.x.Objects.Op[n-f.off[3]]
	if int(op) >= len(f.b.Ops.Type) {
		return false
	}
	t := f.b.Ops.Type[op]
	return t != model.NoType && int(t) < len(f.b.Types.Kind) && f.b.Types.Kind[t] == model.TypeChan
}

// objectEnd is the reason of a dead end at object node n (false: n is no object of a function with facts): the open
// origin it is reached from (an interior or read object whose base's set is Open: that set's reason), else NotBuilt,
// the missing fact being what holds the object or where it goes beyond its cells (no stored hop leaves it).
func (gr *Graph) objectEnd(n uint32) (model.Reason, bool) {
	if gr.Kinds[n] != KindObject || !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return model.ReasonInvalid, false
	}
	f := gr.fns[gr.Owner[n]]
	x := f.x
	o := n - f.off[3]
	if p := x.Objects.Parent[o]; p != model.SetID(model.NoIndex) && x.Sets.Reason[p] != model.ReasonInvalid {
		return x.Sets.Reason[p], true
	}
	return model.ReasonNotBuilt, true
}
