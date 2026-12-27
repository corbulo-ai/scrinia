package gql

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// A configuration file of a repository may state a key: a developer's own, or an example's. No answer shows one. A value is
// withheld where any of three says so:
//   - its form is a key's, or that of the words one is made of, wherever in the text it stands; and, where a script calls code
//     that is not held, that of an address with credentials in it: that code may read any variable by itself;
//   - its variable is met on the way back from an argument that takes a key (the role table's entries of kind secret_key and
//     its KeyLibraries);
//   - a script reads its variable and what the script does with it is not known: it goes to a call whose function cannot be
//     told (a name no list has, a copy of a library named by its path, code the index does not hold), or what a function that
//     takes a key is given is not known whole. The lack itself withholds it, so a name not found never shows a key.
// The last two hide more than keys and never less: a value withheld says so, and for the last, and for a form where such code is
// called, that its use is not known (ConfigValue.withheld, useUnknown).

// keyKind is the kind of a credential entry whose argument is a key, or the words a key is made of.
const keyKind = "secret_key"

// accountForm is an account's address: 20 bytes, which is no key.
var accountForm = regexp.MustCompile(`^\s*0[xX][0-9a-fA-F]{40}\s*$`)

// secretVariables are the variables whose values are withheld: used, those met on the way back from an argument that takes a
// key; possible, those a script reads whose use is not known (see above).
//
// notHeld says that a script calls a function that cannot be told, or whose code is not held: it may read any variable by
// itself, so that what the scripts do with one does not tell all its uses.
type secretVariables struct {
	used, possible map[string]bool
	notHeld        bool
}

// hides reports whether value, stated for variable key, is withheld, and whether only as its use is not known. An account's address is not: some forms of a function that
// takes a key take the account instead, and the callee's name does not tell which form a call has.
func (s *secretVariables) hides(key, value string) (hidden, unknown bool) {
	switch {
	case s == nil:
		return withheld.Key(value), false
	case accountForm.MatchString(value):
		return false, false
	case s.used[key]:
		return true, false
	case s.possible[key]:
		return true, true
	case withheld.Key(value):
		return true, s.notHeld
	}
	byForm := s.notHeld && withheld.Address(value)
	return byForm, byForm
}

// secretsOf are the document's secret variables, asked once and only where configuration end c states a value.
func (e *Engine) secretsOf(ctx context.Context, c query.ConfigEnd) (*secretVariables, error) {
	if c.Key == "" || !slices.ContainsFunc(c.Values, func(v query.ConfigValue) bool { return v.Value != "" }) {
		return nil, nil
	}
	if e.rn.secrets == nil {
		if e.cfg.CallRoles == nil {
			return nil, errNoCallRoles
		}
		s := &secretVariables{used: map[string]bool{}, possible: map[string]bool{}}
		if err := e.entrySecrets(ctx, s); err != nil {
			return nil, err
		}
		if err := e.librarySecrets(ctx, e.cfg.CallRoles.keys, s); err != nil {
			return nil, err
		}
		e.rn.secrets = s
	}
	return e.rn.secrets, nil
}

// callsOf are the calls whose callee matches regex, test code among them: a script that signs is test code to the index.
func (e *Engine) callsOf(ctx context.Context, regex string) (*query.Section, error) {
	w := when{"ops": []string{"Call"}}
	names(w, nameOf("callee", regex))
	find, err := queryStep(findQuery([]string{"value"}, w), nil, true)
	if err != nil {
		return nil, err
	}
	return e.rn.run(ctx, recipe{find})
}

// entrySecrets adds the variables among the origins of every argument a role entry says takes a key. One question covers the
// calls of one argument position; only a call it finds a variable for is then asked alone, as the variable a field is filled
// from is read along the way from one start.
func (e *Engine) entrySecrets(ctx context.Context, out *secretVariables) error {
	keys := map[int][]string{} // argument → the callees that take a key there
	for _, es := range e.cfg.CallRoles.byKey {
		for _, en := range es {
			if en.Kind != keyKind {
				continue
			}
			for _, a := range en.Args {
				keys[a] = append(keys[a], regexp.QuoteMeta(en.Key))
			}
		}
	}
	for arg, callees := range keys {
		slices.Sort(callees)
		calls, err := e.callsOf(ctx, "^("+strings.Join(callees, "|")+")$")
		if err != nil {
			return err
		}
		if len(calls.Result) == 0 {
			continue
		}
		found, handles := wrap(calls), make([]string, len(calls.Result))
		for i, id := range calls.Result {
			handles[i] = found.byID[id].Handle
		}
		s, err := e.argumentOrigins(ctx, handles, arg)
		if err != nil {
			return err
		}
		variablesRead(s, out.used)
		starts, err := startsWithVariable(s)
		if err != nil {
			return err
		}
		for _, h := range starts {
			one, err := argumentOriginsOf([]string{h}, theValue)
			if err != nil {
				return err
			}
			ends, err := e.configEnds(ctx, one)
			if err != nil {
				return err
			}
			for _, c := range ends {
				if c.Key != "" {
					out.used[c.Key] = true
				}
			}
		}
	}
	return nil
}

// toldFunctions are the functions told by name, of libs and of their languages: keys the arguments that take a key, by function;
// others those that take none; name matches each of both, and the languages' own functions, as a callee names them, and signs
// those of keys.
type toldFunctions struct {
	keys   map[string][]int
	others map[string]bool
	name   string
	signs  string
}

func functionsTold(libs []KeyLibrary) toldFunctions {
	t := toldFunctions{keys: map[string][]int{}, others: map[string]bool{}}
	var ns, signs []string
	for _, l := range libs {
		ns = append(ns, regexp.QuoteMeta(l.Runtime)+".*")
		for _, ty := range l.Types {
			at := l.Package + "." + ty + "."
			for f, args := range l.Keys {
				t.keys[at+f] = args
				signs = append(signs, regexp.QuoteMeta(at+f))
			}
			for f := range l.Others {
				t.others[at+f] = true
				ns = append(ns, regexp.QuoteMeta(at+f))
			}
		}
	}
	one := func(ns []string) string {
		slices.Sort(ns)
		return "^(" + strings.Join(slices.Compact(ns), "|") + ")$"
	}
	t.signs = one(signs)
	t.name = one(append(ns, signs...))
	return t
}

// tells reports whether call n is of a function told, or of its language's own.
func (t toldFunctions) tells(n *query.Node) bool {
	return attr(n, "libGap") == "Runtime" || slices.ContainsFunc(n.CalleeNames(), func(k string) bool {
		return t.others[k] || t.keys[k] != nil
	})
}

// librarySecrets adds the variables met on the way back from every argument of the functions of libs that takes a key
// (keyOrigins), and those whose use is not known (unknownUses).
func (e *Engine) librarySecrets(ctx context.Context, libs []KeyLibrary, out *secretVariables) error {
	if len(libs) == 0 {
		return nil
	}
	reads, err := e.variableReads(ctx, libs)
	if err != nil {
		return err
	}
	told := functionsTold(libs)
	if out.notHeld, err = e.callsNotHeld(ctx, libs, told); err != nil {
		return err
	}
	calls, err := e.callsOf(ctx, told.signs)
	if err != nil {
		return err
	}
	starts := map[int][]string{} // by argument, the calls that take a key there
	found := wrap(calls)
	for _, id := range calls.Result {
		n := found.byID[id]
		for _, k := range n.CalleeNames() {
			for _, a := range told.keys[k] {
				starts[a] = append(starts[a], n.Handle)
			}
		}
	}
	// an index that does not say which library its copies are of cannot tell which calls take a key. Where only a remapping says
	// it, nothing counts the copy: a key is then withheld by its form
	open := e.rn.rd.CopiesUnnamed() > 0
	for arg, hs := range starts {
		q := keyOrigins(told.name)
		q["startArgument"] = arg
		way, err := queryStep(wholeFlow(q, "every variable a key may come from"), hs, true)
		if err != nil {
			return err
		}
		s, err := e.rn.run(ctx, recipe{way})
		if err != nil {
			return err
		}
		variablesRead(s, out.used)
		w := wrap(s)
		// a read of a variable whose name is computed is such a stop: it may be any
		open = open || !wayKnown(w, told) || len(deadEnds(w)) > 0
	}
	return e.unknownUses(ctx, reads, told, open, out)
}

// calleeNamed is a call whose callee's name matches regex.
func calleeNamed(regex string) when {
	w := when{"ops": []string{"Call"}}
	names(w, nameOf("callee", regex))
	return w
}

// keyOrigins is the origins question for a key: it goes on, too, from a call of a function told to each of its arguments, as what
// it gives is made of them, and from a call of a function a contract inherits to what each candidate returns, any of its results, and
// back out of it.
func keyOrigins(told string) map[string]any {
	return map[string]any{"ask": "follow", "extends": "origins", "rules+": []any{
		map[string]any{"via": "result ← argument of a function told", "family": "operand", "adj": "in", "from": calleeNamed(told),
			"edge": map[string]any{"aux": []string{"RoleArg"}}},
		map[string]any{"via": "one result ← the call", "family": "operand", "adj": "in", "from": when{"ops": []string{"Extract"}},
			"edge": map[string]any{"aux": []string{"RoleFlow"}}},
		map[string]any{"via": "result ← candidate", "family": "ret", "adj": "in"},
		map[string]any{"via": "parameter ← argument of a call that may run it", "family": "arg", "adj": "in"},
	}}
}

// valueUses is the reach question for a value that may be a key: it goes on, too, through a call of a function told, into each
// candidate of a call and back out of it; reach itself goes from a store to that field's reads. It is about what the value
// holds: a key may be one of a list's.
func valueUses(told string) map[string]any {
	return map[string]any{"ask": "follow", "extends": "reach", "content": true, "rules+": []any{
		map[string]any{"via": "argument of a function told → result", "family": "operand", "adj": "out", "to": calleeNamed(told),
			"edge": map[string]any{"aux": []string{"RoleArg", "RoleReceiver"}}},
		map[string]any{"via": "argument → parameter of a candidate", "family": "arg", "adj": "out"},
		map[string]any{"via": "result → a call that may run it", "family": "ret", "adj": "out"},
	}}
}

// wayKnown reports whether every place answer w, of keyOrigins or of valueUses, stops at is known: the read of a variable; a
// call of a function told, or a contract's call of its own function with a candidate, which the question goes on through; a
// result taken by a call; and a store into a field only code held reads, whose reads the question goes on to. Any other stop
// is a place that cannot be told.
func wayKnown(w *section, told toldFunctions) bool {
	candidates := map[string]bool{} // the calls a break names candidates of
	for _, b := range w.Breaks {
		candidates[b.FarKey] = candidates[b.FarKey] || len(b.Candidates) > 0
	}
	stored := storesRead(w)
	return !slices.ContainsFunc(w.Breaks, func(b query.Break) bool {
		n, far := w.byID[b.At], w.byID[b.FarKey]
		switch b.Kind {
		case "alias_unknown", "state_at_call":
			return !stored
		case "cell":
			return b.Reason != "NoPointsTo"
		case "open_dispatch", "no_rule":
			if n == nil {
				return true
			}
			call := far
			switch {
			case len(attrs(n, "keyRead")) > 0 && (far == nil || far == n):
				return false
			case n.Kind == "slot":
				return false
			case far == nil || far == n:
				call = resultOf(w, n)
			}
			if call == nil {
				return true
			}
			own := candidates[call.ID] && attr(call, "op") == "Call" && attr(call, "internalCall") == "yes"
			return !own && !told.tells(call)
		}
		return true
	})
}

// resultOf is the call that gives value n: n itself, or the one n is one result of.
func resultOf(w *section, n *query.Node) *query.Node {
	if attr(n, "op") != "Extract" {
		return n
	}
	for _, ed := range w.Edges {
		if ed.Family == "operand" && ed.To == n.ID {
			return w.byID[ed.From]
		}
		if ed.Family == "operand" && ed.From == n.ID {
			return w.byID[ed.To]
		}
	}
	return nil
}

// storesRead reports whether every store of answer w is into a field all of whose readers are held.
func storesRead(w *section) bool {
	closed := map[string]bool{}
	for _, ed := range w.Edges {
		if d := w.byID[ed.To]; ed.Family == "link" && d != nil && attr(d, "readers") == "Closed" {
			closed[ed.From] = true
		}
	}
	stored := false
	for _, ed := range w.Edges {
		if ed.Family != "operand" || ed.Form != "RoleStored" {
			continue
		}
		if x := w.byID[ed.To]; x != nil && attr(x, "op") != "Define" && attr(x, "op") != "Assign" { // a local's own value is followed
			if !closed[x.ID] {
				return false
			}
			stored = true
		}
	}
	return stored
}

// callsNotHeld reports whether a program of the libraries' languages calls a function whose code is not held, or that cannot be
// told; a function told and the language's own are none.
func (e *Engine) callsNotHeld(ctx context.Context, libs []KeyLibrary, told toldFunctions) (bool, error) {
	for _, w := range []when{
		{"ops": []string{"Call"}, "all": []string{"Gap"}},
		{"ops": []string{"Call"}, "all": []string{"OpenDispatch"}},
		{"ops": []string{"OpaqueCall"}}, // one the compiler could not resolve
	} {
		find, err := queryStep(findQuery([]string{"value"}, w), nil, true)
		if err != nil {
			return false, err
		}
		s, err := e.rn.run(ctx, recipe{find})
		if err != nil {
			return false, err
		}
		w := wrap(s)
		for _, id := range s.Result {
			n := w.byID[id]
			own := attr(n, "op") == "Call" && attr(n, "internalCall") == "yes" && attr(n, "libGap") == "" // a library's function not held is called so too
			if told.tells(n) || own ||
				!slices.ContainsFunc(libs, func(l KeyLibrary) bool { return l.Language == attr(n, "language") }) {
				continue
			}
			return true, nil
		}
	}
	return false, nil
}

// variableReads are the calls by which the programs of the libraries' languages read a variable of the environment, test code
// among them, from the stored table of such reads: by handle, with the variable's name, "" for one the program computes. The
// table is by the read, whatever name its function has.
func (e *Engine) variableReads(ctx context.Context, libs []KeyLibrary) (map[string]string, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doAggregate, Agg: &query.AggregateSpec{Table: query.AggKeyReads}}})
	if err != nil {
		return nil, err
	}
	w, out := wrap(s), map[string]string{}
	for _, id := range s.Result {
		row := w.byID[id]
		for _, n := range members(row, w) {
			if slices.ContainsFunc(libs, func(l KeyLibrary) bool { return l.Language == attr(n, "language") }) {
				out[n.Handle] = attr(row, "keyText")
			}
		}
	}
	return out, nil
}

// unknownUses adds the variables a script reads (reads) whose use is not known: all of them where the way back from a key is
// open, or a variable whose name is computed goes to a place that cannot be told, as it may be any; else each whose value goes to
// such a place (useKnown).
func (e *Engine) unknownUses(ctx context.Context, reads map[string]string, told toldFunctions, open bool, out *secretVariables) error {
	for _, h := range slices.Sorted(maps.Keys(reads)) {
		if open {
			break
		}
		known, err := e.useKnown(ctx, h, told)
		if err != nil {
			return err
		}
		if name := reads[h]; !known && name != "" {
			out.possible[name] = true
		} else if !known {
			open = true
		}
	}
	if open {
		for _, name := range reads {
			out.possible[name] = true
		}
	}
	return nil
}

// useKnown reports whether every place the value of call read goes to can be told (valueUses, wayKnown).
func (e *Engine) useKnown(ctx context.Context, read string, told toldFunctions) (bool, error) {
	q, err := queryStep(wholeFlow(valueUses(told.name), "every place a value that may be a key goes"), []string{read}, true)
	if err != nil {
		return false, err
	}
	s, err := e.rn.run(ctx, recipe{q})
	if err != nil {
		return false, err
	}
	// a function told that takes a key takes it: the way back from it says so
	w := wrap(s)
	if !wayKnown(w, told) {
		return false, nil
	}
	written := declarationsWritten(w)
	if len(written) == 0 {
		return endsFollowed(w, nil), nil
	}
	if q, err = queryStep(readsOfDeclarations, written, true); err != nil {
		return false, err
	}
	if s, err = e.rn.run(ctx, recipe{q}); err != nil {
		return false, err
	}
	return s.Complete && endsFollowed(w, wrap(s)), nil
}

// readsOfDeclarations are all the reads the index holds of declarations and of their elements, whichever object they read.
var readsOfDeclarations = map[string]any{"ask": "follow", "direction": "forward",
	"rules": []any{map[string]any{"via": "read", "family": "link", "adj": "out", "from": map[string]any{"kinds": []string{"decl", "elems"}},
		"edge": map[string]any{"kinds": []string{"VFieldRead", "VGlobalRead", "VElemLoad", "VChanRecv"}}, "stop": true}},
	"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"value"}}}}}

// declarationsWritten are the declarations, and elements of them, answer w of valueUses comes to: by handle.
func declarationsWritten(w *section) []string {
	var out []string
	for i := range w.Nodes {
		if isDeclaration(&w.Nodes[i]) {
			out = append(out, w.Nodes[i].Handle)
		}
	}
	return out
}

func isDeclaration(n *query.Node) bool {
	return n.Kind == query.NodeField || n.Kind == query.NodeGlobal || n.Kind == "elements" || n.Kind == "declaration"
}

// endsFollowed reports whether answer w of valueUses goes on from every place the value comes to, but for its named ends and its
// breaks (wayKnown tells of those). A declaration, and with it the memory and the object the value is held in, is gone on from
// only where each of its reads is in w: reads, all there are of the declarations w comes to (nil: it comes to none). What
// the trace has a rule for does not matter: a place it has none for is not known.
func endsFollowed(w, reads *section) bool {
	if reads != nil {
		in := map[string]bool{}
		for i := range w.Nodes {
			in[w.Nodes[i].Handle] = true
		}
		for _, n := range reads.results() {
			if !in[n.Handle] {
				return false
			}
		}
	}
	return !slices.ContainsFunc(deadEnds(w), func(n *query.Node) bool {
		return !isDeclaration(n) && (reads == nil || n.Kind != "memory" && n.Kind != "object")
	})
}

// deadEnds are the places answer w stops at without a word: it does not go on from them, and they are no named end and no break.
func deadEnds(w *section) []*query.Node {
	broken := map[string]bool{}
	for _, b := range w.Breaks {
		broken[b.At] = true
	}
	var out []*query.Node
	for i := range w.Nodes {
		if n := &w.Nodes[i]; !broken[n.ID] && len(attrs(n, "end")) == 0 && len(w.edgesFrom(n.ID)) == 0 {
			out = append(out, n)
		}
	}
	return out
}

// theValue stands for a question about a value itself, where others are about an argument of a call.
const theValue = -1

// variablesRead adds to out the variables the nodes of answer s read by name.
func variablesRead(s *query.Section, out map[string]bool) {
	for i := range s.Nodes {
		for _, k := range attrs(&s.Nodes[i], "keyRead") {
			out[k] = true
		}
	}
}

// startsWithVariable are the starts of origins answer s, the arguments' values, that have a configuration read, or another
// value of the environment, among their origins: by handle.
func startsWithVariable(s *query.Section) ([]string, error) {
	w := wrap(s)
	var out []string
	add := func(id string) error {
		n := w.byID[id]
		if n == nil {
			return defect("an origins answer has no node of its start %s", id)
		}
		if !slices.Contains(out, n.Handle) {
			out = append(out, n.Handle)
		}
		return nil
	}
	if len(s.Query.Starts) == 1 { // the answer says of no node which start it belongs to
		err := add(s.Query.Starts[0])
		return out, err
	}
	for _, id := range s.Result {
		n := w.byID[id]
		if n == nil || !slices.Contains(attrs(n, "end"), "configuration") && !slices.Contains(attrs(n, "inputSources"), "Env") &&
			!slices.Contains(attrs(n, "external_source.input"), "Env") {
			continue
		}
		for _, k := range n.Starts {
			if err := add(s.Query.Starts[k]); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// argumentOrigins is the stored origins follow from argument arg of the calls starts, or from the values starts (theValue),
// answered.
func (e *Engine) argumentOrigins(ctx context.Context, starts []string, arg int) (*query.Section, error) {
	r, err := argumentOriginsOf(starts, arg)
	if err != nil {
		return nil, err
	}
	return e.rn.run(ctx, r)
}

func argumentOriginsOf(starts []string, arg int) (recipe, error) {
	ask := map[string]any{"ask": "follow", "extends": "origins"}
	if arg != theValue {
		ask["startArgument"] = arg
	}
	s, err := queryStep(wholeFlow(ask, "every variable a key may come from"), starts, true)
	if err != nil {
		return nil, err
	}
	return recipe{s}, nil
}
