package gql

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Roles of calls that write into a buffer in the program's memory, and that write out what is in it.
const (
	fillsBuffer = "EffectFillsBuffer"
	flushes     = "EffectFlushes"
)

// syncsNotRecorded is the gap of a generation made before calls stated which file they sync and which buffer they flush.
const syncsNotRecorded = "the generation does not record which calls sync a file or flush a buffer: index the repository again"

// flushTimers answers Op.flushTimers for op node n; nil where its rule names no buffer it fills. What is not read here is a gap each:
// a buffer kept in no field, a timer that is no time.Ticker, and a round of which it is not known whether it comes to a flush.
func (e *Engine) flushTimers(ctx context.Context, n *query.Node) (any, error) {
	if attr(n, "op") != "Call" {
		return (*obj)(nil), nil
	}
	o := newObj("FlushTimers")
	o.vals["rows"], o.vals["complete"], o.vals["gaps"] = []*obj{}, true, []*obj{}
	if !e.rn.rd.SyncsRecorded() {
		addGaps(o, []*obj{notRecorded(syncsNotRecorded)})
		return o, nil
	}
	into, _, err := e.operandIn(ctx, n.Handle, "effect-operand", query.Forward, fillsBuffer)
	if err != nil {
		return nil, err
	}
	if into == nil {
		return (*obj)(nil), nil
	}
	p := &stateRecipe{}
	one, err := queryStep(bufferFields(), []string{into.Handle}, false)
	if err != nil {
		return nil, err
	}
	fields := p.add(one)
	flush := p.find(ofCall(when{"has": []any{withRoleTo(flushes, readOf(map[string]any{"in": "fields"}))}}), map[string]int{"fields": fields})
	ticks := p.find(when{"repo": "yes", "ops": []string{"ChanRecv"}, "has": []any{map[string]any{"family": "operand", "adj": "in",
		"to": map[string]any{"ops": []string{"FieldRead"}, "has": []any{map[string]any{"family": "operand", "adj": "in", "to": map[string]any{"opType": []string{tickerType}}}}}}}}, nil)
	waits := map[string]any{"kinds": []string{"value"}, "ops": []string{"ChanRecv"}}
	comes := p.union(flush, p.comesTo(flush, p.union(p.find(waits, nil), p.openCalls())))
	in := map[string]int{"comes": comes, "endless": p.endless(), "failed": p.from(ticks, failure(), nil)}
	rounds := p.groupOf(ticks, laterClaim(toComes(), waits), query.GroupVerdict, query.Holds, in)
	open := p.groupOf(ticks, laterClaim(toComes(), waits), query.GroupVerdict, query.Unresolved, in)
	other := p.find(when(calledAs(`^time\.(Tick|After|AfterFunc|NewTimer)$`)), nil)
	if p.err != nil {
		return nil, p.err
	}
	read := func(step int) ([]*query.Node, error) {
		s, err := e.rn.run(ctx, p.upTo(step))
		if err != nil {
			return nil, err
		}
		return wrap(s).results(), nil
	}
	kept, err := read(fields)
	if err != nil {
		return nil, err
	}
	if len(kept) == 0 {
		addGaps(o, []*obj{notRecorded("the buffer is kept in no field that is seen: a timer that flushes one kept in a variable is not read")})
		return o, nil
	}
	timers, err := read(rounds)
	if err != nil {
		return nil, err
	}
	o.vals["rows"] = headRows(timers, e.timerRow)
	for _, not := range []struct {
		step int
		says string
	}{{open, "whether a round of this timer comes to a flush of the buffer is not known"}, {other, "this starts a timer whose rounds are not read: they may flush the buffer"}} {
		at, err := read(not.step)
		if err != nil {
			return nil, err
		}
		if len(at) > 0 {
			addGaps(o, headRows(at, func(c *query.Node, _ *section) *obj {
				g := notRecorded(not.says)
				g.vals["place"], g.vals["at"] = place(c), e.short(c.Name)
				return g
			}))
		}
	}
	return o, nil
}

// timerRow is the receive tick, which starts a round of a timer, as a FlushTimer.
func (e *Engine) timerRow(tick *query.Node, _ *section) *obj {
	o := newObj("FlushTimer")
	o.vals["at"] = e.opRow(tick, nil)
	o.lazy["setBy"] = func(ctx context.Context, _ call) (any, error) {
		r, err := tickerOf(tick)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, r, "Op", e.opRow)
	}
	o.lazy["limit"] = func(ctx context.Context, _ call) (any, error) {
		l, _, err := e.tickEvery(ctx, tick)
		return l, err
	}
	o.lazy["seconds"] = func(ctx context.Context, _ call) (any, error) {
		l, of, err := e.tickEvery(ctx, tick)
		if err != nil || of == nil {
			return nil, err
		}
		return e.secondsOf(ctx, l, of, unitNanoseconds)
	}
	return o
}

// readOf is a read of a field x holds of.
func readOf(x map[string]any) map[string]any {
	return map[string]any{"ops": []string{"FieldRead"}, "has": []any{map[string]any{"family": "link", "adj": "in", "edge": map[string]any{"kinds": []string{"VFieldRead"}}, "to": x}}}
}

// bufferFields is the follow of a buffer to the field it is read from.
func bufferFields() map[string]any {
	return map[string]any{"name": "the field it is kept in", "ask": "follow", "direction": "backward", "rules": append(sameRules([]string{"value"}, "value"),
		map[string]any{"via": "read of", "family": "link", "adj": "in", "from": map[string]any{"ops": []string{"FieldRead"}}, "edge": map[string]any{"kinds": []string{"VFieldRead"}}}),
		"lanes": []string{"value"}, "ends": []any{map[string]any{"name": query.EndTarget, "when": map[string]any{"storage": []string{"Field"}}}}}
}

// tickerOf are the calls that set how often the ticker received from at tick ticks: that make what is stored in its field, or
// reset it there, whatever the object.
func tickerOf(tick *query.Node) (recipe, error) {
	via := func(name, family, adj, from string, to, edge, lane string) map[string]any {
		r := map[string]any{"via": name, "family": family, "adj": adj, "inLanes": []string{from}, "lane": lane}
		if edge != "" && family == "link" {
			r["edge"] = map[string]any{"kinds": []string{edge}}
		} else if edge != "" {
			r["edge"] = map[string]any{"aux": []string{edge}}
		}
		if to != "" {
			r["to"] = map[string]any{"opType": []string{to}}
		}
		return r
	}
	reset := calledAs(`^time\.Ticker\.Reset$`)
	makes := calledAs(`^time\.NewTicker$`)
	resets := via("reset by", "operand", "out", "reads", "", "RoleReceiver", "call")
	resets["to"] = reset
	rules := append([]any{
		via("the channel", "operand", "in", "value", "", "", "channel"),
		via("the ticker", "operand", "in", "channel", tickerType, "", "ticker"),
		via("the field it is read from", "link", "in", "ticker", "", "VFieldRead", "field"),
		via("what is stored in it", "link", "in", "field", "", "VFieldWrite", "store"),
		via("the value stored", "operand", "in", "store", "", "RoleStored", "made"),
		via("read elsewhere", "link", "out", "field", "", "VFieldRead", "reads"),
		resets,
	}, append(sameRules([]string{"ticker"}, "ticker"), append(sameRules([]string{"made"}, "made"), sameRules([]string{"reads"}, "reads")...)...)...)
	s, err := queryStep(map[string]any{"name": "what sets a ticker's period", "ask": "follow", "direction": "backward",
		"lanes": []string{"value", "channel", "ticker", "field", "store", "made", "reads", "call"}, "rules": rules,
		"ends": []any{map[string]any{"name": query.EndTarget, "when": makes, "inLanes": []string{"made", "ticker"}},
			map[string]any{"name": query.EndTarget, "when": reset, "inLanes": []string{"call"}}}}, []string{tick.Handle}, false)
	return recipe{s}, err
}

const tickerType = "*time.Ticker"

// tickEvery is how often the ticker received from at tick ticks, and the operand that says so: Unknown where not one call alone
// sets it.
func (e *Engine) tickEvery(ctx context.Context, tick *query.Node) (*obj, *query.Node, error) {
	r, err := tickerOf(tick)
	if err != nil {
		return nil, nil, err
	}
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	calls := wrap(s).results()
	if len(calls) != 1 {
		return e.fixedLimit(tick.Handle, limitUnknown), nil, nil
	}
	of, w, err := e.operandIn(ctx, calls[0].Handle, "operand", query.Backward, "RoleArg")
	if err != nil || of == nil {
		return e.fixedLimit(tick.Handle, limitUnknown), nil, err
	}
	l, err := e.limit(ctx, of, w, meaning{limitUnknown, limitUnknown, limitUnknown})
	return l, of, err
}
