package memgraph

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The configuration an origins answer's end gives the start's value (a field's default is the value of the
// field the start reads, not of the whole struct the environment fills). The member the end holds the start's value
// at is read backward along the answer's own edges, from its start to each end, with field-follow's member vocabulary
// (memmember.go: accessOf, pathEnter, pathHead, pathNames, pathUnknown): the start's value sits at a member path of
// the value at each node (outermost member first), the empty path at the start.
//   - a field read reaching a memory node reads the member chain its expression names: its member after those of the
//     field reads its base is (c.Queue.Depth: Queue, Depth). A cell of a field's own variable (a field partition)
//     holds the innermost member's value, so the chain is pending (what writes the cell writes it); any other cell
//     holds the whole object, so the path enters the chain;
//   - a memory node to the value written into it (mem-value): a pending chain is ended by a field write of its
//     innermost member (the cell's value is the written one) and entered by a whole write; with none pending, a field
//     write of member X takes X off the path's head, and a write of another member writes no part of the value (the
//     trajectory is not one of the start's value: dropped); a whole write keeps the path;
//   - a memory node to a memory node, and a step to or from a slot (an argument, a result), keep the path;
//   - a value to a value: an argument, a result, a definition and use and a merge keep it; an operand keeps it from a
//     whole access or a field write (its stored value), and enters the member from a field read (its base);
//   - any other step, while the path is not empty, forgets it: the end's member is not known, with that reason,
//     never guessed.
//
// The answer's origins follow itself is not changed: this reads its trajectories once it is answered.

// endState is a walk's state at a node: the member path of the start's value within the node's value and the field
// declarations of its members (both outermost first), a member chain pending at a field variable's cell (its
// declarations likewise), and why the path is not known.
type endState struct {
	path     string
	decls    []uint32
	pending  string
	pendDcls []uint32
	why      string
}

func (s endState) key() string {
	b := make([]byte, 0, 16+len(s.path)+len(s.pending)+4*len(s.decls)+4*len(s.pendDcls))
	for _, d := range append(slices.Clone(s.decls), s.pendDcls...) {
		b = binary.AppendUvarint(b, uint64(d))
	}
	return s.path + "\x00" + s.pending + "\x00" + string(b) + "\x00" + s.why
}

func unknownState(why string) endState {
	return endState{path: pathUnknown, why: why}
}

// ConfigEnds answers origins answer s's configuration ends (query.Reader).
func (r *reader) ConfigEnds(ctx context.Context, s *query.Section) ([]query.ConfigEnd, error) {
	return r.gr.configEnds(ctx, s)
}

// configEnds are, per end of origins answer s (a result) and per member path it is reached by, the configuration the
// start's value is read from there: the field and its variable, or the variable a key read names, with every value
// the variable may take, each with where it is stated.
func (gr *Graph) configEnds(ctx context.Context, s *query.Section) ([]query.ConfigEnd, error) {
	if len(s.Query.Starts) != 1 {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("configuration ends read an answer of one start, not %d", len(s.Query.Starts)))
	}
	states, err := gr.endStates(ctx, s)
	if err != nil {
		return nil, err
	}
	var out []query.ConfigEnd
	for _, id := range s.Result {
		x, err := gr.NodeOf(id)
		if err != nil {
			return nil, err
		}
		seen := map[[3]string]bool{} // member paths giving one field and variable are one row
		for _, k := range slices.Sorted(maps.Keys(states[id])) {
			c, err := gr.configEnd(ctx, x, states[id][k])
			if err != nil {
				return nil, err
			}
			if sk := [3]string{c.Field, c.Key, c.Unknown}; !seen[sk] {
				seen[sk] = true
				c.End = id
				out = append(out, c)
			}
		}
	}
	return out, nil
}

// endStates are the states the answer's edges carry to each node from the start.
func (gr *Graph) endStates(ctx context.Context, s *query.Section) (map[string]map[string]endState, error) {
	ids := make(map[string]uint32, len(s.Nodes))
	for _, n := range s.Nodes {
		if n.Kind == query.NodeGroup {
			continue
		}
		x, err := gr.NodeOf(n.ID)
		if err != nil {
			return nil, err
		}
		ids[n.ID] = x
	}
	out := map[string][]query.Edge{}
	for _, e := range s.Edges {
		if _, ok := ids[e.From]; ok && e.Family != query.FamilyMember {
			out[e.From] = append(out[e.From], e)
		}
	}
	start := s.Query.Starts[0]
	if _, ok := ids[start]; !ok {
		return nil, fmt.Errorf("memgraph: the answer's start %s is none of its nodes", start)
	}
	states := map[string]map[string]endState{start: {endState{}.key(): {}}}
	queue := []string{start}
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		u := queue[0]
		queue = queue[1:]
		for _, st := range states[u] {
			for _, e := range out[u] {
				v, ok := ids[e.To]
				if !ok {
					continue
				}
				nx, live := gr.endStep(ids[u], v, e.Family, st)
				if !live {
					continue
				}
				k := nx.key()
				if states[e.To] == nil {
					states[e.To] = map[string]endState{}
				}
				if _, ok := states[e.To][k]; ok {
					continue
				}
				states[e.To][k] = nx
				queue = append(queue, e.To)
			}
		}
	}
	return states, nil
}

// endStep is state st carried from node u to node v by an answer edge of family fam (see above); live false when the
// step carries no part of the start's value.
func (gr *Graph) endStep(u, v uint32, fam string, st endState) (endState, bool) {
	if st.why != "" {
		return st, true
	}
	switch ku, kv := gr.Kinds[u], gr.Kinds[v]; {
	case ku == KindSlot || kv == KindSlot:
		return st, true // a call's argument or result: the value itself
	case ku == KindValue && kv == KindMemory:
		if st.pending != "" {
			return unknownState("a member is pending where a value is read"), true
		}
		switch acc, _ := gr.accessOf(u); acc {
		case accessWhole:
			return st, true // the cell holds the value itself
		case accessMember:
			chain, decls, why := gr.memberChain(u)
			if why != "" {
				return unknownState(why), true
			}
			if _, _, pk, _ := gr.MemNode(v); pk == model.PartitionField {
				st.pending, st.pendDcls = chain, decls // the field's own variable: its cell holds the innermost member's value
				return st, true
			}
			return enterChain(st, chain, decls), true
		}
		if st.path == "" {
			return st, true
		}
		return unknownState("a read whose member identity is not stored"), true
	case ku == KindMemory && kv == KindMemory:
		return st, true
	case ku == KindMemory && kv == KindValue:
		if acc, name := gr.accessOf(v); acc == accessMember && gr.isFieldWrite(v) {
			if st.pending != "" {
				if last(st.pending) != name {
					return unknownState("a field variable's cell is written by another member's write"), true
				}
				st.pending, st.pendDcls = "", nil // the cell's value is the written one
				return st, true
			}
			head, rest, ok := pathHead(st.path)
			switch {
			case !ok:
				return unknownState("a member write of a value read whole"), true
			case head != name:
				return st, false // a write of another member: no part of the start's value
			}
			st.path, st.decls = rest, st.decls[1:]
			return st, true
		}
		kind, ref, pk, _ := gr.MemNode(u)
		f := gr.fns[gr.Owner[u]]
		switch {
		case kind != model.MemDef || gr.Owner[v] != gr.Owner[u] || ref >= uint32(len(f.b.Ops.Kind)):
			// written in another function, through a call's binding (a field write is read above)
			if st.path == "" && st.pending == "" {
				return st, true
			}
			return unknownState("a definition bound through a call whose member identity is not stored"), true
		case v == f.value(ref):
			// the definition's own value, written whole (a parameter, a result defining a local)
			if st.pending != "" {
				p, d := st.pending, st.pendDcls
				st.pending, st.pendDcls = "", nil
				return enterChain(st, p, d), true // the field's cell holds the chain's member of the value written whole
			}
			return st, true
		case st.pending != "":
			// the value the definition stores into the cell
			if acc, _ := gr.accessOf(f.value(ref)); acc == accessWhole {
				p, d := st.pending, st.pendDcls
				st.pending, st.pendDcls = "", nil
				return enterChain(st, p, d), true // a whole aggregate stored: the cell holds its chain's member
			}
			// a member's value stored (a field write, an object made with its fields): the cell must be the pending
			// member's own
			if pk != model.PartitionField || gr.memPartKey(u) != gr.declKey(st.pendDcls[len(st.pendDcls)-1]) {
				return unknownState("a member is pending at a cell of another field"), true
			}
			st.pending, st.pendDcls = "", nil // the cell's value is the stored one
			return st, true
		}
		if acc, _ := gr.accessOf(f.value(ref)); acc == accessWhole || st.path == "" {
			return st, true // stored whole
		}
		return unknownState("a definition whose member identity is not stored"), true
	case ku == KindValue && kv == KindValue:
		if st.pending != "" {
			return unknownState("a member is pending where a value flows"), true
		}
		if st.path == "" {
			return st, true
		}
		switch fam {
		case FamilyName(FamArg), FamilyName(FamRet), FamilyName(graphaccess.FamDefUse), FamilyName(graphaccess.FamMerge):
			return st, true
		case FamilyName(graphaccess.FamOperand):
			acc, name := gr.accessOf(u)
			switch {
			case acc == accessWhole || acc == accessMember && gr.isFieldWrite(u):
				return st, true
			case acc == accessMember:
				d, ok := gr.memberDecl(u)
				if !ok {
					return unknownState("a field read names no one field declaration"), true
				}
				return enterChain(st, pathEnter(name, ""), []uint32{d}), true
			}
		}
		return unknownState("a " + fam + " step whose member identity is not stored"), true
	}
	if st.path == "" && st.pending == "" {
		return st, true
	}
	return unknownState("a step between nodes of no member access"), true
}

// memberChain is the member chain field read n's expression names, outermost first, with each member's field
// declaration: the members of the field reads its base is, then its own (c.Queue.Depth: Queue, Depth).
func (gr *Graph) memberChain(n uint32) (chain string, decls []uint32, why string) {
	for {
		acc, name := gr.accessOf(n)
		if acc != accessMember {
			return chain, decls, ""
		}
		d, ok := gr.memberDecl(n)
		if !ok {
			return "", nil, "a field read names no one field declaration"
		}
		if pathNames(chain, name) {
			return "", nil, "a member read inside itself (a recursive position)"
		}
		chain, decls = pathEnter(name, chain), append([]uint32{d}, decls...)
		f, i, _ := gr.opOf(n)
		if f.b.Ops.Kind[i] != model.OpFieldRead {
			return chain, decls, "" // an address of a field: the chain ends at its base's object
		}
		b := uint32(f.b.Ops.A[i])
		if b >= uint32(len(f.b.Ops.Kind)) {
			return chain, decls, ""
		}
		n = f.value(b)
	}
}

// last is non-empty member path p's innermost member.
func last(p string) string {
	var m string
	for p != "" {
		h, rest, ok := pathHead(p)
		if !ok {
			return ""
		}
		m, p = h, rest
	}
	return m
}

// memberDecl is the one field declaration link's rows name for field access n (a read's row ends at n, a write's
// leaves it): a declaration that is no type's, constant or package variable (a field of a struct type also names
// its type's declaration).
func (gr *Graph) memberDecl(n uint32) (uint32, bool) {
	found, k := uint32(0), 0
	see := func(d uint32) {
		if gr.Kinds[d] == KindDecl && gr.Flags[d]&(FlagConstant|FlagGlobal) == 0 && !gr.isTypeDecl(d) && (k == 0 || d != found) {
			found, k = d, k+1
		}
	}
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) { see(gr.Fwd.To[e]) })
	gr.Rev.Edges(n, graphaccess.FamLink, func(e uint32) { see(gr.Rev.To[e]) })
	return found, k == 1
}

// memPartKey is memory node n's variable's key (a field partition's: the field's declaration key).
func (gr *Graph) memPartKey(n uint32) model.KeyHash {
	f := gr.fns[gr.Owner[n]]
	return f.x.Partitions.Key[f.keys[n-f.off[2]].part]
}

// declKey is declaration node d's key.
func (gr *Graph) declKey(d uint32) model.KeyHash {
	k, _ := gr.Decl(d)
	return k.Key
}

// isFieldWrite reports whether value node n is a field write's.
func (gr *Graph) isFieldWrite(n uint32) bool {
	f, i, ok := gr.opOf(n)
	return ok && f.b.Ops.Kind[i] == model.OpFieldWrite
}

// enterChain is st with the start's value inside member chain chain (declarations decls, outermost first) of the
// value: a member already on the path is a recursive position, not known.
func enterChain(st endState, chain string, decls []uint32) endState {
	if st.path == pathUnknown {
		return st
	}
	for p := chain; p != ""; {
		h, rest, _ := pathHead(p)
		if pathNames(st.path, h) {
			return unknownState("a member entered twice on one path (a recursive position)")
		}
		p = rest
	}
	st.path = chain + st.path
	st.decls = append(slices.Clone(decls), st.decls...)
	return st
}

// flagElsewhere is what is not known of a flag read whose library also takes the value from other places.
const flagElsewhere = "the environment variable or file the flag's definition may also take the value from"

// configEnd is the configuration end x gives the start's value in state st.
func (gr *Graph) configEnd(ctx context.Context, x uint32, st endState) (query.ConfigEnd, error) {
	var c query.ConfigEnd
	switch {
	case st.why != "":
		c.Unknown = st.why
		return c, nil
	case st.pending != "":
		c.Unknown = "the value is read from a member whose writer the answer does not reach"
		return c, nil
	case len(st.decls) == 0:
		// the end's value itself: the variable its key read names
		keys := gr.keyReads[x]
		switch len(keys) {
		case 0:
			switch fr := gr.flagRead(x); {
			case !fr.is:
				c.Unknown = "the end reads no variable of a stated name"
			case fr.name == "" && !fr.byArgument:
				c.Unknown = "the end defines a flag whose name is no constant at the call"
			default:
				c.Flag, c.FlagByArgument = fr.name, fr.byArgument
				if fr.elsewhere {
					c.Unknown = flagElsewhere
				}
			}
			return c, nil
		case 1:
			c.Key = keys[0]
		default:
			c.Unknown = "the end reads one of several variables: " + strings.Join(keys, ", ")
			return c, nil
		}
	default:
		d := st.decls[len(st.decls)-1]
		key, why := gr.fieldKey(st.decls)
		c.Field = gr.handle(d).String()
		if why != "" {
			c.Unknown = why
			return c, nil
		}
		c.Key = key
		for _, v := range gr.tagDefaults[d] {
			c.Values = append(c.Values, query.ConfigValue{Source: query.ConfigDefault, Value: v, Literal: true})
		}
		if gr.tagDefaultsOpen[d] {
			c.DefaultsOpen = true
		}
	}
	vs, err := gr.envEntries(ctx, c.Key)
	if err != nil {
		return c, err
	}
	c.Values = append(c.Values, vs...)
	held, err := gr.dataRows(ctx)
	if err != nil {
		return c, err
	}
	c.Absent = gr.configAbsent(held)
	return c, nil
}

// flagRead is the command-line flag library call x defines or reads by its name. A call is one when its rule names a flag
// by an argument (a bind item) and takes a value from the command line. A read of an environment variable takes none, and
// a setting read by a key from any of several places (viper) has no such item: that key is no flag's.
type flagRead struct {
	is bool
	// name is the one name the call's bind items state; "" where the name is no literal at the call.
	name string
	// byArgument: the name is the value of the call's only argument, which is then the one its rule names.
	byArgument bool
	// elsewhere: the value may also be the environment's or a file's.
	elsewhere bool
}

func (gr *Graph) flagRead(x uint32) flagRead {
	f, i, ok := gr.opOf(x)
	if !ok || f.x == nil || f.b.Ops.Kind[i] != model.OpCall {
		return flagRead{}
	}
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, i)
	out := flagRead{elsewhere: !onlyCommandLine(l, lo, hi)}
	if out.elsewhere && !takesCommandLine(l, lo, hi) {
		return flagRead{}
	}
	name, open, w := model.NoStr, false, &f.x.Wiring
	for r, op := range w.Op {
		if uint32(op) != i || w.Kind[r] != model.ItemConfigBind {
			continue
		}
		out.is = true
		switch {
		case w.Path[r] == model.NoStr:
			open = true
		case name != model.NoStr && name != w.Path[r]:
			return flagRead{}
		default:
			name = w.Path[r]
		}
	}
	switch {
	case name != model.NoStr:
		out.name = f.x.Strings.At(name)
	case open:
		out.byArgument = f.b.Ops.Extra[i].N == 1
	}
	return out
}

// takesCommandLine reports whether library rows lo to hi, one call's, take a value from the command line, alone or not.
func takesCommandLine(l *model.AcrossLibrary, lo, hi int) bool {
	for n := lo; n < hi; n++ {
		if l.Pass[n] == model.PassExternal && l.Source[n] == model.InputArgs {
			return true
		}
	}
	return false
}

// onlyCommandLine reports whether library rows lo to hi, one call's, take a value from outside the program and every such
// value from the command line.
func onlyCommandLine(l *model.AcrossLibrary, lo, hi int) bool {
	args := false
	for n := lo; n < hi; n++ {
		if l.Pass[n] != model.PassExternal {
			continue
		}
		if l.Source[n] != model.InputArgs {
			return false
		}
		args = true
	}
	return args
}

// configAbsent are the configuration data files whose entries the generation does not hold (envEntries reads the
// configuration-class files of a unit): the files of class Config of every absent unit, in path order. Any of them may
// set the variable, so a read of its values is incomplete while one is absent, whatever repository holds it. With them are
// the lines of the files held that were skipped (envRows.skipped).
func (gr *Graph) configAbsent(held *envRows) []query.ConfigAbsent {
	out := append(slices.Clone(held.skipped), gr.absentFiles(func(class model.CodeClass, _ string) bool { return class == model.CodeClassConfig })...)
	slices.SortFunc(out, func(x, y query.ConfigAbsent) int {
		return cmp.Or(strings.Compare(x.Path, y.Path), cmp.Compare(x.Line, y.Line))
	})
	return out
}

// configOutOfScope are the configuration files the run's scope kept from being read as not code, by the entry of the scope
// that did, in the order of their first files. Copies of dependencies and what a build writes are not among them: they are not
// the repository's own.
func (gr *Graph) configOutOfScope() []query.OutOfScope {
	t, sc := &gr.g.Manifest.Files, &gr.g.Manifest.Scope
	at := map[uint32]int{}
	var out []query.OutOfScope
	for r, skip := range t.Skip {
		if skip != model.SkipScopeNotCode || t.Class[r] != model.CodeClassConfig {
			continue
		}
		entry := t.ScopeEntry[r]
		i, ok := at[entry]
		if !ok {
			i = len(out)
			at[entry] = i
			out = append(out, query.OutOfScope{Entry: gr.g.Manifest.Strings.At(sc.Pattern[entry])})
		}
		out[i].Paths = append(out[i].Paths, t.Strings.At(t.Path[r]))
	}
	for i := range out {
		slices.Sort(out[i].Paths)
	}
	slices.SortFunc(out, func(x, y query.OutOfScope) int { return strings.Compare(x.Paths[0], y.Paths[0]) })
	return out
}

// absentFiles are the files of the absent units that takes says are of the kind asked for, by class and path, in path order.
func (gr *Graph) absentFiles(takes func(class model.CodeClass, path string) bool) []query.ConfigAbsent {
	t := &gr.g.Manifest.Files
	seen := map[uint32]bool{}
	var out []query.ConfigAbsent
	add := func(row uint32, a unitAbsence) {
		if int(row) >= len(t.Class) || seen[row] || !takes(t.Class[row], t.Strings.At(t.Path[row])) {
			return
		}
		seen[row] = true
		out = append(out, query.ConfigAbsent{Path: t.Strings.At(t.Path[row]), Reason: a.reason.String()})
	}
	for _, a := range gr.absentUnits {
		switch gr.Kinds[a.node] {
		case KindFile:
			add(a.node-gr.fileBase, a)
		case KindUnit:
			if a.files != nil {
				for _, r := range a.files {
					add(r, a)
				}
				continue
			}
			u := a.node - gr.unitBase
			for r := range t.Unit {
				if t.Unit[r] == u {
					add(uint32(r), a)
				}
			}
		}
	}
	slices.SortFunc(out, func(x, y query.ConfigAbsent) int { return strings.Compare(x.Path, y.Path) })
	return out
}

// fieldKey is the variable of the field decls name (outermost first, the field itself last): its tag key after the
// prefixes of the fields enclosing it, outermost first.
func (gr *Graph) fieldKey(decls []uint32) (key, why string) {
	keys := gr.tagKeys[decls[len(decls)-1]]
	switch len(keys) {
	case 0:
		return "", "the field states no environment variable"
	case 1:
	default:
		return "", "the field states several environment variables: " + strings.Join(keys, ", ")
	}
	if gr.tagRolesOpen {
		return "", "the generation did not record the prefixes of enclosing fields"
	}
	var b strings.Builder
	for _, d := range decls[:len(decls)-1] {
		switch p := gr.tagPrefixes[d]; len(p) {
		case 0:
		case 1:
			b.WriteString(p[0])
		default:
			return "", "an enclosing field states several prefixes: " + strings.Join(p, ", ")
		}
	}
	return b.String() + keys[0], ""
}

// envIndex holds the environment variable entries of the generation's configuration data files: read once, on the
// first question that names one (a read the question's context ends is not kept).
type envIndex struct {
	mu   sync.Mutex
	held *envRows
}

// envRows are the environment entries of the configuration data files as stored: the variables set or passed, by
// name; the keys of named deployment objects (a ConfigMap's), by object and key; and the imports of every key of an
// object, each in the scope importing it. An import is followed for the one variable a question names, never
// expanded into its object's keys.
type envRows struct {
	entries map[string][]envEntry
	objects map[string]map[string][]query.ConfigValue
	imports []envImport
	// the programs the files run, by place, and, until every file is read, what changes a part another file declares
	programs       []query.Program
	changes        []query.Program
	commands       []query.StartedCommand // the commands of package scripts and make targets, by place; commandsUnread: why they are not known, runUnread: why those a program runs are not
	commandsUnread string
	runUnread      string
	model          int                // the version that made the generation
	buildsUnread   string             // why it is not known which command built the programs
	callsUnread    string             // why it is not known what the commands do beside starting functions
	built          []builtProgram     // the programs a known command builds, each build once
	unnamed, unrun []query.StartAside // what is not followed (query.Programs)
	// the lines of images that no row tells (query.Programs)
	imageChains, imageContainers, imageSettings []query.StartAside
	compared                                    int                  // the properties joinChanges compared with what the changes state: its cost, one for each a program states itself
	skipped                                     []query.ConfigAbsent // the lines that state nothing the tool of their file can read
	makes                                       bool                 // a file has rules of make
	runsOpen                                    bool                 // a file was stored before programs were recorded (programsSince)
	steps                                       bool                 // a file has jobs with steps; stepsOpen: one was stored before when they run was recorded (workflowsSince)
	stepsOpen                                   bool
	deployed                                    deployedRows
}

// envEntry is one entry of a variable; object and key name the object key its whole value refers to ("" for none).
type envEntry struct {
	value       query.ConfigValue
	object, key string
}

// envImport is one import of every key of an object.
type envImport struct{ object, scope string }

// envEntries are the values the generation's configuration data files give variable key, in file order: each entry
// setting or passing it (a .env file's KEY=value) with its file, line and scope; for an entry whose value is a key of
// a named object, and for a scope importing every key of one, each value a file states for that key, at the line
// stating it, in the scope taking it. An entry whose object no file states has no value of its own. A data file of
// another class (a test's, a vendored copy's) states none.
func (gr *Graph) envEntries(ctx context.Context, key string) ([]query.ConfigValue, error) {
	held, err := gr.dataRows(ctx)
	if err != nil {
		return nil, err
	}
	var out []query.ConfigValue
	taken := func(object, k, scope string) bool {
		vs := held.objects[object][k]
		for _, v := range vs {
			v.Scope = scope
			out = append(out, v)
		}
		return len(vs) > 0
	}
	for _, e := range held.entries[key] {
		if e.object == "" || !taken(e.object, e.key, e.value.Scope) {
			out = append(out, e.value)
		}
	}
	for _, im := range held.imports {
		taken(im.object, key, im.scope)
	}
	return out, nil
}

// dataRows are the rows held of the configuration data files, read on the first question that needs them.
func (gr *Graph) dataRows(ctx context.Context) (*envRows, error) {
	gr.envIdx.mu.Lock()
	defer gr.envIdx.mu.Unlock()
	if gr.envIdx.held == nil {
		es, err := gr.readEnvEntries(ctx)
		if err != nil {
			return nil, err
		}
		gr.envIdx.held = es
	}
	return gr.envIdx.held, nil
}

// holdsData reports a file with data entries: a configuration file, or one a tool wrote that may hold a record beside what
// its language reads of it.
func holdsData(class model.CodeClass, path string) bool {
	return class == model.CodeClassConfig || class == model.CodeClassGenerated && lang.RecordFile(path)
}

func (gr *Graph) readEnvEntries(ctx context.Context) (*envRows, error) {
	out := &envRows{model: gr.g.Pointer.Model, entries: map[string][]envEntry{}, objects: map[string]map[string][]query.ConfigValue{}}
	ft := &gr.g.Manifest.Files
	for r := range ft.Path {
		if ft.Unit[r] == model.NoIndex {
			continue
		}
		p := ft.Strings.At(ft.Path[r])
		if !holdsData(ft.Class[r], p) {
			continue
		}
		f, err := gr.g.Fragment(ctx, store.FileRow{Path: p, Unit: ft.Unit[r], Part: ft.Part[r], Key: ft.File[r]})
		if err != nil {
			return nil, fmt.Errorf("memgraph: the data entries of %s: %w", p, err)
		}
		for i := range f.Data.Role {
			out.add(f, p, i)
		}
		for i, why := range f.Opaques.Reason {
			out.skipped = append(out.skipped, query.ConfigAbsent{Path: p, Reason: why.String(), Line: lineOf(f.LineStarts, f.Opaques.Site[i].Start)})
		}
		out.addPrograms(f, p)
		out.deployed.add(f, p)
	}
	out.joinChanges()
	if err := gr.addStarts(ctx, out); err != nil {
		return nil, err
	}
	if err := gr.joinDeployed(ctx, &out.deployed); err != nil {
		return nil, err
	}
	return out, nil
}

// add files entry i of data file f, at path p.
func (e *envRows) add(f *model.FileFragment, p string, i int) {
	d := &f.Data
	scope := dataScopeName(f, d.Scope[i])
	refersTo := func() string { // the object key the whole value or the import names
		if d.Refs[i].N != 1 || f.DataRefs.Cell[d.Refs[i].Off] != model.CellObjectKey {
			return ""
		}
		return f.Strings.At(f.DataRefs.Name[d.Refs[i].Off])
	}
	if d.Role[i] == model.KeyImportsAll {
		if o := refersTo(); o != "" {
			e.imports = append(e.imports, envImport{object: o, scope: scope})
		}
		return
	}
	if d.Key[i] == model.NoStr || d.Role[i] != model.KeySets && d.Role[i] != model.KeyPasses {
		return
	}
	v := query.ConfigValue{Source: query.ConfigDataFile, Path: p, Line: lineOf(f.LineStarts, d.Site[i].Start), Scope: scope}
	switch d.Value[i] {
	case model.ValueLiteral:
		v.Value, v.Literal = f.Strings.At(f.Lits.Text[d.Lit[i]]), true
	case model.ValueWithheld:
		v.Withheld = true
	case model.ValueInterpolated, model.ValueOpen:
		v.Value = f.Strings.At(f.Lits.Text[d.Lit[i]]) // text the format does not evaluate
	case model.ValueRef, model.ValueNone, model.ValueInvalid, model.ValueDefault:
		// a default is a property of a run, no variable's (addPrograms); any other is taken from another variable, an object's key or the outer environment: no value of its own
	}
	k := f.Strings.At(d.Key[i])
	switch d.Cell[i] {
	case model.CellEnv:
		n := envEntry{value: v}
		if d.Value[i] == model.ValueRef {
			n.object, n.key = cutLast(refersTo())
		}
		e.entries[k] = append(e.entries[k], n)
	case model.CellObjectKey:
		object, key := cutLast(k)
		if e.objects[object] == nil {
			e.objects[object] = map[string][]query.ConfigValue{}
		}
		e.objects[object][key] = append(e.objects[object][key], v)
	case model.CellInvalid, model.CellFlag, model.CellBuildArg, model.CellFile, model.CellImage, model.CellMake, model.CellAccount, model.CellCommand:
	}
}

// cutLast splits an object key's name, object/key, at its last slash (a key holds none).
func cutLast(name string) (object, key string) {
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		return name[:i], name[i+1:]
	}
	return "", name
}

// dataScopeName is scope row s's name, its enclosing scopes' first ("" for the file).
func dataScopeName(f *model.FileFragment, s uint32) string {
	var parts []string
	for s != model.NoIndex && int(s) < len(f.Scopes.Kind) {
		if n := f.Scopes.Name[s]; n != model.NoStr {
			parts = append(parts, f.Strings.At(n))
		}
		s = f.Scopes.Parent[s]
	}
	slices.Reverse(parts)
	return strings.Join(parts, "/")
}
