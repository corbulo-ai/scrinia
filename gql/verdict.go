package gql

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// verdict answers a stored yes/no question (reachable, recovered) from a handle: the engine's verdict on the claim
// the stored query states, its witness the ends of the trajectories that decided it.
func (e *Engine) verdict(ctx context.Context, name, h string) (*obj, error) {
	s, err := storedStep(name, []string{h}, false)
	if err != nil {
		return nil, err
	}
	sec, id, err := e.answer(ctx, recipe{s}, "Verdict")
	if err != nil {
		return nil, err
	}
	if sec.Verdict == nil {
		return nil, fmt.Errorf("gql: the stored question %s states no claim", name)
	}
	o := newObj("Verdict")
	o.vals["answer"] = id
	o.vals["gaps"] = e.gapsOf(recipe{s}, sec)
	o.vals["testCodeLeftOut"] = sec.TestCodeLeftOut
	o.vals["result"] = outcome(sec.Verdict.Outcome)
	var wit []string
	seen := map[string]bool{}
	for _, gid := range sec.Verdict.Witness {
		g, ok := sec.byID[gid]
		if !ok {
			continue
		}
		n, ok := sec.byID[attr(g, "trajectoryEnd")]
		if !ok || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		ek := strings.Join(attrs(n, "entryKind"), ",")
		if ek == "" {
			ek = attr(n, "end")
		}
		wit = append(wit, fmt.Sprintf("%s (%s) %s", e.short(n.Name), ek, place(n)))
	}
	witnesses(o, len(wit), func(i int) (string, error) { return wit[i], nil })
	way, err := e.wayOf(sec)
	if err != nil {
		return nil, err
	}
	if name != "recovered" { // the question goes back from what runs last
		slices.Reverse(way)
	}
	o.vals["path"] = way
	o.vals["assumed"], o.vals["assumedTotal"], o.vals["ifCallsReturn"] = []*obj{}, 0, (*obj)(nil) // a stored question states no assumption
	e.here(o, sec.Verdict)
	return o, nil
}

// reachable is Function.reachable of the function at handle h, asks the fields the document selects of it (nil: not known). Its
// path begins at the nearest entry, whatever else is asked. What leads to the function besides is followed only where more than
// the result and the path is asked.
func (e *Engine) reachable(ctx context.Context, h string, asks []string) (*obj, error) {
	nearest := func(ctx context.Context) (*section, error) {
		s, err := storedStep("reachable", []string{h}, false)
		if err != nil {
			return nil, err
		}
		s.NearestWay = true
		sec, err := e.rn.run(ctx, recipe{s})
		if err != nil {
			return nil, err
		}
		if g := sec.Query.Generation; g != "" {
			if err := e.sess.pin(g); err != nil {
				return nil, err
			}
		}
		return e.rn.wrap(sec), nil
	}
	path := func(sec *section) ([]*obj, error) {
		way, err := e.wayOf(sec)
		slices.Reverse(way) // the question goes back from what runs last
		return way, err
	}
	if len(asks) > 0 && !slices.ContainsFunc(asks, func(f string) bool { return f != "result" && f != "path" && f != "__typename" }) {
		sec, err := nearest(ctx)
		if err != nil {
			return nil, err
		}
		o := newObj("Verdict")
		o.vals["result"] = outcome(sec.Verdict.Outcome)
		o.vals["path"], err = path(sec)
		return o, err
	}
	o, err := e.verdict(ctx, "reachable", h)
	if err != nil {
		return nil, err
	}
	delete(o.vals, "path")
	o.lazy["path"] = func(ctx context.Context, _ call) (any, error) {
		sec, err := nearest(ctx)
		if err != nil {
			return nil, err
		}
		return path(sec)
	}
	return o, nil
}

// wayOf are the operations on the path that the verdict of sec names (query.Verdict Way), in the order the question took them.
func (e *Engine) wayOf(sec *section) ([]*obj, error) {
	out := []*obj{}
	if sec.Verdict == nil {
		return out, nil
	}
	for _, id := range sec.Verdict.Way {
		n, ok := sec.byID[id]
		if !ok {
			return nil, fmt.Errorf("gql: the verdict's path passes %s, no node of its answer", id)
		}
		if isValue(n) {
			out = append(out, e.opRow(n, sec))
		}
	}
	return out, nil
}

// witnessesShown is how many ends of a verdict's paths are written unless more are asked (Verdict.witness(first:)).
const witnessesShown = 5

// witnesses gives verdict o its n witnesses, written by write as they are asked, and their number.
func witnesses(o *obj, n int, write func(int) (string, error)) {
	o.vals["witnessTotal"] = n
	o.lazy["witness"] = func(_ context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", witnessesShown)
		if err != nil {
			return nil, err
		}
		out := []string{}
		for i := range min(max(first, 0), n) {
			w, err := write(i)
			if err != nil {
				return nil, err
			}
			if w != "" {
				out = append(out, w)
			}
		}
		return out, nil
	}
}

func outcome(o string) string {
	switch o {
	case query.HereGroup(query.Holds):
		return "HoldsHere"
	case query.HereGroup(query.Refuted):
		return "RefutedHere"
	case "holds":
		return "Holds"
	case "refuted":
		return "Refuted"
	}
	return "Unresolved"
}

func orEmpty(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

// then is a control-flow path question from one operation, within its function (Op.then):
// SomePath, a path reaches a matching operation; EveryPath, every path passes one before the function returns.
// The engine decides the claim.
func (e *Engine) then(ctx context.Context, h string, a map[string]any) (any, error) {
	q, unknown, err := e.thenQuery(ctx, a)
	if err != nil {
		return nil, err
	}
	return e.claim(ctx, h, a, q, unknown)
}

// claim answers path question q (a then claim, or happens-before) from operation h as a Verdict, with the gaps unknown.
func (e *Engine) claim(ctx context.Context, h string, a, q map[string]any, unknown []*obj) (any, error) {
	if entry, _ := a["fromEntry"].(bool); entry {
		q["startEntry"] = true
	}
	if err := e.lockKnown(ctx, h, a); err != nil {
		return nil, err
	}
	r, err := thenRecipe(q, []string{h}, a)
	if err != nil {
		return nil, err
	}
	sec, id, err := e.answer(ctx, r, "Verdict")
	if err != nil {
		return nil, err
	}
	o, err := e.claimed(r, sec, id)
	if err == nil && len(unknown) > 0 {
		addGaps(o, unknown)
	}
	return o, err
}

// claimed is answer id of path question r as a Verdict: its outcome, the paths that show it, what it assumed.
func (e *Engine) claimed(r recipe, sec *section, id string) (*obj, error) {
	o := newObj("Verdict")
	o.vals["answer"] = id
	o.vals["gaps"] = e.gapsOf(r, sec)
	o.vals["testCodeLeftOut"] = sec.TestCodeLeftOut
	o.vals["result"] = "Unresolved"
	var wit []string
	if v := sec.Verdict; v != nil {
		o.vals["result"] = outcome(v.Outcome)
		wit = v.Witness
	}
	witnesses(o, len(wit), func(i int) (string, error) { return e.witness(sec, wit[i]) })
	way, err := e.wayOf(sec)
	if err != nil {
		return nil, err
	}
	o.vals["path"] = way
	assumed, err := e.assumedCallsOf(sec, sec.Verdict)
	if err != nil {
		return nil, err
	}
	o.vals["assumed"], o.vals["assumedTotal"], o.vals["ifCallsReturn"] = assumed, len(assumed), (*obj)(nil)
	e.here(o, sec.Verdict)
	if v := sec.Verdict; v != nil && v.IfReturns != nil {
		then := newObj("ConditionalVerdict")
		calls, err := e.assumedCallsOf(sec, v.IfReturns)
		if err != nil {
			return nil, err
		}
		then.vals["result"], then.vals["calls"], then.vals["callsTotal"] = outcome(v.IfReturns.Outcome), calls, len(calls)
		witnesses(then, len(v.IfReturns.Witness), func(i int) (string, error) { return e.witness(sec, v.IfReturns.Witness[i]) })
		o.vals["ifCallsReturn"] = then
	}
	return o, nil
}

// here gives verdict o what v is for this repository alone, and the types at which another module could change it; null where that is not so.
func (e *Engine) here(o *obj, v *query.Verdict) {
	o.vals["inThisRepository"], o.vals["onlyOtherModules"] = nil, nil
	if v == nil || v.Here == "" {
		return
	}
	modules := make([]string, len(v.OtherModules))
	for i, m := range v.OtherModules {
		modules[i] = e.short(m)
	}
	o.vals["inThisRepository"], o.vals["onlyOtherModules"] = outcome(v.Here), modules
}

// assumedCallsOf are the calls that verdict v of answer sec takes to return.
func (e *Engine) assumedCallsOf(sec *section, v *query.Verdict) ([]*obj, error) {
	out := []*obj{}
	if v == nil {
		return out, nil
	}
	for _, a := range v.Assumed {
		n, ok := sec.byID[a.At]
		if !ok {
			return nil, fmt.Errorf("gql: the verdict assumed at %s, no node of its answer", a.At)
		}
		c := newObj("AssumedCall")
		c.vals["kind"] = string(a.Kind)
		c.vals["place"], c.vals["source"] = nilIfEmpty(place(n)), nilIfEmpty(e.source(n.File, n.Line))
		callees := []string{}
		for _, x := range attrs(n, "callee") {
			callees = append(callees, e.short(x))
		}
		c.vals["callee"] = callees
		out = append(out, c)
	}
	return out, nil
}

// witness writes one witness trajectory of a path verdict: where it ends, or, for a path leaving the function,
// the last line on it.
func (e *Engine) witness(s *section, gid string) (string, error) {
	g, ok := s.byID[gid]
	if !ok {
		return "", nil
	}
	end, ok := s.byID[attr(g, "trajectoryEnd")]
	if !ok {
		return "", nil
	}
	leaves := end.Line == 0
	if leaves {
		ms, err := s.members(gid)
		if err != nil {
			return "", err
		}
		for _, id := range ms {
			if m, ok := s.byID[id]; ok && m.Line > 0 && (end.Line == 0 || m.Line > end.Line) {
				end = m
			}
		}
	}
	what := "path ends at"
	if leaves {
		what = "path leaves the function after"
	}
	at := place(end)
	if at == "" {
		at = e.short(end.Name)
	}
	if src := e.source(end.File, end.Line); src != "" {
		at += "  | " + src
	}
	return what + " " + at, nil
}

// originKind is the OriginKind of each end of the stored origins query (memgraph/queries/origins.json), the one
// translation; an end it does not name fails the row's field, never renders as text. It names every end the query
// can state (TestOriginKind_EveryStoredEnd), each a decided end: "address" is a value the program makes (a pointer
// into the object holding a repository field), "unreached" a value of code no path reaches, which is never computed
// (the function's dominator tree decides it, as NoCaller is decided by the stored callers).
var originKind = map[string]string{"literal": "Literal", "zero_value": "Zero", "entry_input": "EntryInput",
	"external_source": "ExternalSource", "configuration": "Configuration", "library_result": "LibraryResult",
	"absent_argument": "AbsentArgument", "global_outside": "GlobalOutside", "allocation": "Allocation",
	"function": "Function", "runtime_panic": "RuntimePanic", "no_caller": "NoCaller", "unbound_method": "UnboundMethod",
	"address": "Address", "unreached": "Unreached"}

// origins is the stored origins follow from an operation, or from argument n of a call: the engine moves the start
// to the value the call passes there (startArgument) and refuses an op that is no call.
// With threat, the answer is narrowed to the input origins of those threats (threatened).
func (e *Engine) origins(ctx context.Context, h string, args map[string]any) (any, error) {
	const why = "Op.origins lists every origin"
	q := storedQuery("origins")
	from := map[string]any{"ask": "follow", "extends": "origins"}
	if argument := args["argument"]; argument != nil {
		n, err := intArg(map[string]any{"argument": argument}, "argument", 0)
		if err != nil {
			return nil, err
		}
		from["startArgument"] = n
		q = from
	}
	s, err := queryStep(wholeFlow(q, why), []string{h}, false)
	if err != nil {
		return nil, err
	}
	path, _ := args["path"].(bool)
	s.Routes = path
	base := recipe{s}
	r := base
	if threats := listArg(args, "threat"); args["threat"] != nil {
		if from, err = threatened(maps.Clone(from), threats); err != nil {
			return nil, err
		}
		if s, err = queryStep(wholeFlow(from, why), []string{h}, false); err != nil {
			return nil, err
		}
		r = recipe{s}
	}
	return e.pathList(ctx, r, base, path, "Origin", func(n *query.Node, sec *section) *obj {
		return e.originRow(n, sec, base)
	})
}

// OriginKinds is a copy of the OriginKind of each end of the stored origins query: what a reader outside the
// package checks against the query's ends and the schema's enum.
func OriginKinds() map[string]string {
	out := make(map[string]string, len(originKind))
	for end, kind := range originKind {
		out[end] = kind
	}
	return out
}

// originInputs are the input sources of n, an origins answer's end: its own, or, for a value a library call writes
// from outside the program (env.Parse(&c); flag.StringVar(&s, …), also a configuration read), those the end states (the
// call's own value holds none).
func originInputs(n *query.Node) []string {
	ins := attrs(n, "inputSources")
	if len(ins) > 0 || attr(n, "end") != "external_source" && !slices.Contains(attrs(n, "end"), "configuration") {
		return ins
	}
	return attrs(n, "external_source.input")
}

// knownInputs is the defect of an origin (its node's id) that holds an input source the schema does not name.
func knownInputs(id string, ins []string) error {
	for _, in := range ins {
		if _, ok := inputThreat[in]; !ok {
			return defect("origin %s holds input sources %v: %q is no InputSource", id, ins, in)
		}
	}
	return nil
}

// originRow is an origins answer's end n; base is the whole origins answer it is an end of (Origin.config reads its
// trajectories).
func (e *Engine) originRow(n *query.Node, s *section, base recipe) *obj {
	o := newObj("Origin")
	o.vals["path"] = (*obj)(nil) // an origins(path: true) row's own
	end := attr(n, "end")
	if ends := attrs(n, "end"); slices.Contains(ends, "configuration") {
		// a configuration read naming its variable is that read, whatever other ends its library rule makes it
		// (a result the library makes, an absent default argument, an external source): the row's kind is the
		// configuration, the others are the forms the read takes
		end = "configuration"
	}
	o.vals["at"] = e.opRow(n, s)
	o.lazy["kind"] = func(context.Context, call) (any, error) {
		k, ok := originKind[end]
		if !ok {
			return nil, defect("origin end %q has no OriginKind", end)
		}
		return k, nil
	}
	ins := originInputs(n)
	o.lazy["input"] = func(context.Context, call) (any, error) {
		if err := knownInputs(n.ID, ins); err != nil || len(ins) != 1 {
			return nil, err // several: inputs lists them
		}
		return ins[0], nil
	}
	o.lazy["inputs"] = func(context.Context, call) (any, error) {
		if err := knownInputs(n.ID, ins); err != nil {
			return nil, err
		}
		out := slices.Clone(orEmpty(ins))
		slices.Sort(out)
		return slices.Compact(out), nil
	}
	id := n.ID
	o.lazy["keys"] = func(ctx context.Context, _ call) (any, error) { return e.inputKeys(ctx, base, id) }
	if end == "configuration" || end == "external_source" && slices.Contains(ins, "Env") {
		o.lazy["config"] = func(ctx context.Context, _ call) (any, error) { return e.configOf(ctx, base, id) }
	} else {
		o.vals["config"] = (*obj)(nil)
	}
	if end != "entry_input" {
		o.vals["entry"] = (*obj)(nil)
	} else {
		h := n.Handle
		o.lazy["entry"] = func(ctx context.Context, _ call) (any, error) {
			fn, err := e.ownerNode(ctx, o.hops, h)
			if err != nil || fn == nil {
				return nil, err
			}
			return entryKindsOf(attrs(fn, "entryKind"))
		}
	}
	return o
}

// objectAnswer names the per-start object answer of each SameObject value.
var objectAnswer = map[string]string{"Subject": "subject", "Result": "result", "Lock": "lock"}

// objectQuestion is the question whose answer from a start is the object that same: kind means.
func objectQuestion(kind string) map[string]any {
	if kind == "Lock" { // the field or variable that holds the lock the start takes or gives back
		return map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "object"},
			"rules": []any{map[string]any{"via": "acts on", "family": "event", "adj": "out", "edge": map[string]any{"aux": lockEvents},
				"inLanes": []string{"value"}, "lane": "object", "stop": true}},
			"ends": []any{map[string]any{"name": "target", "inLanes": []string{"object"}, "when": map[string]any{"kinds": []string{"decl", "value"}}}}}
	}
	return wholeFlow(map[string]any{"ask": "follow", "extends": "object", "startSubject": kind == "Subject"},
		"every object the operation may act on is a member of the answer an in predicate reads")
}

// lockEvents are the events by which an operation takes or gives back a lock.
var lockEvents = []string{"LockAcquire", "RLockAcquire", "LockTryAcquire", "RLockTryAcquire", "LockRelease", "RLockRelease"}

// actsOnLock is an operation that takes or gives back a lock whose field or variable is known, of those that x holds of (nil: any).
func actsOnLock(x map[string]any) map[string]any {
	e := map[string]any{"family": "event", "adj": "out", "edge": map[string]any{"aux": lockEvents}}
	if x != nil {
		e["to"] = x
	}
	return e
}

// thenRecipe is the claim follow q from starts, after the object answers its same predicates name (the written
// query object from each start's subject or result, TASKS D5).
func thenRecipe(q map[string]any, starts []string, a map[string]any) (recipe, error) {
	var r recipe
	in := map[string]int{}
	same := []string{strArg(a, "same")}
	if b, ok := a["before"].(map[string]any); ok {
		same = append(same, strArg(b, "same"))
	}
	for _, kind := range []string{"Subject", "Result", "Lock"} {
		if !slices.Contains(same, kind) {
			continue
		}
		obj, err := queryStep(objectQuestion(kind), starts, false)
		if err != nil {
			return nil, err
		}
		obj.EachStart = true
		in[objectAnswer[kind]] = len(r)
		r = append(r, obj)
	}
	s, err := queryStep(q, starts, false)
	if err != nil {
		return nil, err
	}
	if len(in) > 0 {
		s.In = in
	}
	return append(r, s), nil
}

// subjectIn is an operation whose subject (its channel, base or receiver operand) is what x matches.
func subjectIn(x map[string]any) map[string]any {
	return map[string]any{"family": "operand", "adj": "in", "edge": map[string]any{"aux": []string{"RoleBase", "RoleReceiver"}}, "to": x}
}

// objectNodes is a node of the start's own object answer name: a value of the object.
func objectNodes(name string) map[string]any {
	return map[string]any{"in": map[string]any{"answer": name, "over": "nodes", "per": "start"}}
}

// sharesObject is a value that may point to an object of the start's object answer name (in one function: the
// objects are a function's own).
func sharesObject(name string) map[string]any {
	return map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "origins", "adj": "out",
		"to": map[string]any{"kinds": []string{"set"}, "has": []any{map[string]any{"family": "members", "adj": "out", "to": objectNodes(name)}}}}}}
}

// configEnds are the configuration ends of origins answer r, each answer's read once.
func (e *Engine) configEnds(ctx context.Context, r recipe) ([]query.ConfigEnd, error) {
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, err
	}
	ends, ok := e.rn.configs[s]
	if !ok {
		if ends, err = e.rn.rd.ConfigEnds(ctx, s); err != nil {
			return nil, err
		}
		e.rn.configs[s] = ends
	}
	return ends, nil
}

// inputKeys is Origin.keys of end id of origins answer base, each answer's read once.
func (e *Engine) inputKeys(ctx context.Context, base recipe, id string) (any, error) {
	s, err := e.rn.run(ctx, base)
	if err != nil {
		return nil, err
	}
	keys, ok := e.rn.keys[s]
	if !ok {
		if keys, err = e.rn.rd.InputKeys(ctx, s); err != nil {
			return nil, err
		}
		e.rn.keys[s] = keys
	}
	return orEmpty(keys[id]), nil
}

// configOf is Origin.config of end id of origins answer base: per member path the answer reaches it by, the field
// the start's value is read from, its variable and every value it may take (query.ConfigEnd).
func (e *Engine) configOf(ctx context.Context, base recipe, id string) (any, error) {
	s, err := e.rn.run(ctx, base)
	if err != nil {
		return nil, err
	}
	ends, err := e.configEnds(ctx, base)
	if err != nil {
		return nil, err
	}
	out := []*obj{}
	for _, c := range ends {
		if c.End != id {
			continue
		}
		secrets, err := e.secretsOf(ctx, c)
		if err != nil {
			return nil, err
		}
		o := newObj("ConfigRead")
		o.vals["key"], o.vals["flag"], o.vals["unknown"] = nilIfEmpty(c.Key), nilIfEmpty(c.Flag), nilIfEmpty(c.Unknown)
		if c.FlagByArgument {
			delete(o.vals, "flag")
			delete(o.vals, "unknown")
			o.lazy["flag"] = func(ctx context.Context, _ call) (any, error) {
				name, _, err := e.flagName(ctx, s, id)
				return nilIfEmpty(name), err
			}
			elsewhere := c.Unknown
			o.lazy["unknown"] = func(ctx context.Context, _ call) (any, error) {
				_, why, err := e.flagName(ctx, s, id)
				return nilIfEmpty(strings.Join(slices.DeleteFunc([]string{why, elsewhere}, func(w string) bool { return w == "" }), "; ")), err
			}
		}
		o.vals["defaultRecorded"] = !c.DefaultsOpen
		if c.Field == "" {
			o.vals["field"] = (*obj)(nil)
		} else {
			field := c.Field
			o.lazy["field"] = func(ctx context.Context, _ call) (any, error) {
				ns, err := fromEngine(e.rn.rd.Get(ctx, []string{field}))
				if err != nil {
					return nil, err
				}
				if len(ns) != 1 {
					return nil, defect("configuration field %s reads %d nodes", field, len(ns))
				}
				return e.fieldRow(&ns[0], nil), nil
			}
		}
		vs := make([]*obj, len(c.Values))
		for i, v := range c.Values {
			vo := newObj("ConfigValue")
			vo.vals["source"], vo.vals["literal"] = string(v.Source), v.Literal
			vo.vals["withheld"], vo.vals["useUnknown"] = v.Withheld, false
			if v.Value != "" {
				v.Value, vo.vals["literal"], vo.vals["withheld"], vo.vals["useUnknown"] = e.shown(secrets, c.Key, v)
			}
			vo.vals["value"], vo.vals["scope"] = nilIfEmpty(v.Value), nilIfEmpty(v.Scope)
			if v.Path == "" {
				vo.vals["place"] = nil
			} else {
				vo.vals["place"] = fmt.Sprintf("%s:%d", v.Path, v.Line)
			}
			vs[i] = vo
		}
		o.vals["values"] = vs
		o.vals["valuesComplete"] = len(c.Absent) == 0
		o.vals["gaps"] = absentConfig(c.Absent)
		out = append(out, o)
	}
	return out, nil
}

// flagName is the name of the flag the call id, an end of answer s, reads: the one string its argument 0 may be, also
// where that is a member of an object made elsewhere (cli.IntFlag{Name: "fee"}, read as FeeFlag.Name). why says what is
// not known of it: "" and the reason where the argument may be several strings or something else than a string of the
// program; the name and the first place the answer stops at where it does not see every write of it.
func (e *Engine) flagName(ctx context.Context, s *query.Section, id string) (name, why string, err error) {
	n, ok := wrap(s).byID[id]
	if !ok {
		return "", "", defect("the flag read %s is no node of the answer it is an end of", id)
	}
	st, err := queryStep(wholeFlow(map[string]any{"ask": "follow", "extends": "origins", "startArgument": 0},
		"ConfigRead.flag reads every origin of the name"), []string{n.Handle}, false)
	if err != nil {
		return "", "", err
	}
	run, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return "", "", err
	}
	named := wrap(run)
	var names []string
	for _, r := range named.Result {
		switch end := named.byID[r]; attr(end, "end") {
		case "literal":
			names = append(names, attr(end, "lit"))
		case "allocation": // the object the name is a member of, not a value of the name
		default:
			return "", "the flag's name: not every value of the argument is a string written in the program", nil
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	switch {
	case len(names) == 0:
		return "", "the flag's name: no string of the program reaches the argument", nil
	case len(names) > 1:
		return "", "the flag's name: one of " + strings.Join(names, ", "), nil
	}
	if gaps := e.gaps(named); len(gaps) > 0 {
		return names[0], fmt.Sprintf("whether the name was changed before the read: %v at %v", gaps[0].vals["read"], gaps[0].vals["place"]), nil
	}
	return names[0], "", nil
}

// pathList is list r of kind, each row with its path when asked (path): the route answer base, whose question kept its
// routes, came to the row by. A row whose route is not told has none, and the list a gap that says so.
func (e *Engine) pathList(ctx context.Context, r, base recipe, path bool, kind string, row rowFunc) (*obj, error) {
	if !path {
		return e.list(ctx, r, kind, row)
	}
	l, err := e.list(ctx, r, kind, func(n *query.Node, sec *section) *obj {
		o, id := row(n, sec), n.ID
		delete(o.vals, "path")
		o.lazy["path"] = func(ctx context.Context, _ call) (any, error) { return e.pathTo(ctx, base, id) }
		return o
	})
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, base)
	if err != nil {
		return nil, err
	}
	untold := map[query.Untold]int{}
	for _, n := range l.page.rows {
		if why := s.Routes.Why(n.ID); why != 0 {
			untold[why]++
		}
	}
	var gaps []*obj
	for _, w := range []struct {
		why          query.Untold
		reason, read string
	}{
		{query.UntoldSeveralCallers, "SeveralCallers", "a function on the way is entered by several callers, which give it the function it calls or enter it as one: through which of them the value came is not known"},
		{query.UntoldLength, "Budget", "calls nested in calls make it longer than a number counts"},
		{query.UntoldDefect, "InternalFailure", "the question recorded no step to it"},
	} {
		if n := untold[w.why]; n > 0 {
			g := newObj("Gap")
			g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "path_not_told", w.reason, nil, nil
			g.vals["read"] = fmt.Sprintf("%d row%s without a path: %s", n, plural(n), w.read)
			gaps = append(gaps, g)
		}
	}
	if len(gaps) > 0 {
		addGaps(l, gaps)
	}
	return l, nil
}

// pathEdges is answer r and the edges of the fewest that lead from its start to its end id over all of them. Only an
// answer with no calls to match and no member to keep is read so (Type.ancestors: the distance along inherits edges).
func (e *Engine) pathEdges(ctx context.Context, r recipe, id string) (*query.Section, []query.Edge, error) {
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	x, ok := e.rn.trails[s]
	if !ok {
		if x, err = query.NewTrailIndex(s, query.GroupEnd); err != nil {
			return nil, nil, err
		}
		e.rn.trails[s] = x
	}
	edges, err := x.Path(query.Trail{Group: id, By: query.GroupEnd, End: id})
	if err != nil {
		return nil, nil, err
	}
	return s, edges, nil
}

// pathTo is the path of answer r, whose question kept its routes, from its start to its end id: how the question itself
// came to it (query.Routes), one step per edge it took; null where the route is not told. Only the steps of the page
// asked are made.
func (e *Engine) pathTo(ctx context.Context, r recipe, id string) (*obj, error) {
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, err
	}
	total, ok := s.Routes.Len(id)
	if !ok {
		return nil, nil
	}
	return e.path(e.rn.wrap(s), total, func(skip, n int) []uint32 { return s.Routes.Edges(id, skip, n) }), nil
}

// path is a path of total steps over answer s: edges gives at most n of them after the first skip, as positions in the
// answer's edges.
func (e *Engine) path(s *section, total int, edges func(skip, n int) []uint32) *obj {
	o := newObj("PathStepList")
	o.vals["total"] = total
	o.lazy["rows"] = func(ctx context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 20)
		if err != nil {
			return nil, err
		}
		start := 0
		if a, ok := c.args["after"].(string); ok && a != "" {
			if start, err = strconv.Atoi(a); err != nil || start < 0 {
				return nil, refuse("after %q: give the number of steps already shown", a)
			}
		}
		way := edges(start, first)
		steps := make([]query.Edge, len(way))
		for i, k := range way {
			steps[i] = s.Edges[k]
		}
		return e.pathSteps(ctx, s, steps)
	}
	return o
}

// pathSteps are the steps edges make, each the place its edge leads to.
func (e *Engine) pathSteps(ctx context.Context, w *section, edges []query.Edge) ([]*obj, error) {
	why, err := e.rn.rd.DefUseReasons(ctx, edges)
	if err != nil {
		return nil, err
	}
	steps := make([]*obj, len(edges))
	for i, ed := range edges {
		n, ok := w.byID[ed.To]
		if !ok {
			return nil, defect("path edge %s → %s reaches no node of its answer", ed.From, ed.To)
		}
		st := newObj("PathStep")
		st.vals["place"], st.vals["node"], st.vals["name"] = nilIfEmpty(place(n)), n.Kind, e.short(n.Name)
		st.vals["op"] = (*obj)(nil)
		if attr(n, "op") != "" {
			st.vals["op"] = e.opRow(n, w)
		}
		st.vals["via"], st.vals["family"], st.vals["edgeKind"] = ed.Kind, nilIfEmpty(ed.Family), nilIfEmpty(ed.EdgeKind)
		st.vals["evidence"], st.vals["defUse"] = string(ed.Evidence), nilIfEmpty(why[i])
		steps[i] = st
	}
	return steps, nil
}
