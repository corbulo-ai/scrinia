package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// By which name a value was taken out of an input: the request parameter, the header, the field of a body. It is read backward along the
// edges of an origins answer, from its start to each end, as the configuration's members are (endmembers.go): every read by name that the
// way goes through puts its name in front (params.require(:file)[:name]: file.name), and what is done to the value between two reads (a
// conversion, a choice between two) changes nothing of it. A name that is computed is unknownKey.

// unknownKey stands for a read whose name is computed: req.query[name].
const unknownKey = "?"

// nameEnd stands between two names of one key while it is read, as a name may hold a dot itself.
const nameEnd = "\x00"

// keyAgain stands in a key for the names that a loop takes out again and again, which have no end (a tree in a body: node = node.child): the key
// has the first name taken in the loop, this, and the last.
const keyAgain = "…"

// keyReads are the functions of libraries that take out of their receiver, or of their first argument, what is named by a text.
var keyReads = map[string]bool{"get": true, "getall": true, "getlist": true, "fetch": true, "require": true, "required": true, "dig": true, "param": true,
	"params": true, "query": true, "header": true, "formvalue": true, "postformvalue": true, "pathvalue": true, "urlparam": true, "queryparam": true,
	"postform": true, "getheader": true, "getparameter": true, "defaultquery": true, "formfile": true, "cookie": true, "delete": true, "expect": true,
	"argument_given": true, "getfirst": true, "[]": true, "pathparam": true, "form": true, "queries": true}

// InputKeys are, for each end of origins answer s, an answer of one start, the names the start's value was taken out of it by, sorted:
// "" where it is the whole of it.
func (r *reader) InputKeys(ctx context.Context, s *query.Section) (map[string][]string, error) {
	return r.gr.inputKeys(ctx, s)
}

func (gr *Graph) inputKeys(ctx context.Context, s *query.Section) (map[string][]string, error) {
	if len(s.Query.Starts) != 1 {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("input keys read an answer of one start, not %d", len(s.Query.Starts)))
	}
	type step struct{ to, family string }
	next := map[string][]step{}
	for _, e := range s.Edges {
		if e.Family != query.FamilyMember {
			next[e.From] = append(next[e.From], step{e.To, e.Family})
		}
	}
	start := s.Query.Starts[0]
	// the steps that lie on a loop of the answer: both ends in one component
	num, ids := map[string]uint32{start: 0}, []string{start}
	for i := 0; i < len(ids); i++ {
		for _, e := range next[ids[i]] {
			if _, ok := num[e.to]; !ok {
				num[e.to] = uint32(len(ids))
				ids = append(ids, e.to)
			}
		}
	}
	// the reads of a member of an object that was itself read out of a library's (libraryPartRows): the way back through that object has every
	// name; the one through memory to what was passed in skips those between
	inner := map[string]bool{}
	for from, es := range next {
		for _, e := range es {
			if n, err := gr.NodeOf(from); err == nil && e.family == FamilyName(FamLibFlow) && (gr.Op[n] == model.OpFieldRead || gr.Op[n] == model.OpElemRead) {
				inner[from] = true
			}
		}
	}
	comp := sccsOf(len(ids), func(v uint32, visit func(w uint32)) {
		for _, e := range next[ids[v]] {
			visit(num[e.to])
		}
	}).comp
	keys := map[string]map[string]bool{start: {"": true}}
	short := map[string]map[string]bool{} // per end that only the way that skips names comes to: a name not known stands for those
	type at struct {
		node, key string
		before    string // the key with which the way entered the loop it is in
		read      bool   // a name was taken in that loop
		skips     bool   // in memory, on the way that skips names (inner)
		written   bool   // reached from memory: a call there that writes into its receiver did that, and reads nothing
	}
	seen := map[at]bool{}
	for queue := []at{{node: start}}; len(queue) > 0; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		u := queue[0]
		queue = queue[1:]
		n, err := gr.NodeOf(u.node)
		if err != nil {
			return nil, err
		}
		for _, e := range next[u.node] {
			v := at{node: e.to, key: u.key, before: u.before, read: u.read, written: gr.Kinds[n] == KindMemory}
			if memory := FamilyName(graphaccess.FamHops); gr.Kinds[n] == KindMemory {
				v.skips = u.skips
			} else {
				v.skips = inner[u.node] && e.family == memory
			}
			if u.skips && e.family == FamilyName(FamEntryInput) {
				if short[e.to] == nil {
					short[e.to] = map[string]bool{}
				}
				short[e.to][withName(unknownKey, u.key)] = true
				continue
			}
			name := ""
			if op := gr.Op[n]; !(u.written && gr.writesReceiver(n)) && (op != model.OpParam || e.family == FamilyName(FamInvoke)) {
				name = gr.readName(n)
			}
			switch loop := comp[num[u.node]] == comp[num[e.to]]; {
			case !loop:
				v.key = withName(name, u.key)
				v.before, v.read = v.key, false
			case name != "" && u.read:
				v.key = withName(name, withName(keyAgain, u.before))
			case name != "":
				v.key, v.read = withName(name, u.key), true
			}
			if keys[e.to] == nil {
				keys[e.to] = map[string]bool{}
			}
			keys[e.to][v.key] = true
			if !seen[v] {
				seen[v] = true
				queue = append(queue, v)
			}
		}
	}
	out := map[string][]string{}
	for _, id := range s.Result {
		of := map[string]bool{}
		n, err := gr.NodeOf(id)
		if err != nil {
			return nil, err
		}
		if len(keys[id]) == 0 {
			keys[id] = short[id]
		}
		for k := range keys[id] {
			of[strings.ReplaceAll(withName(gr.readName(n), k), nameEnd, ".")] = true // the input may itself be a read by name: request.args.get("x")
		}
		out[id] = slices.Sorted(maps.Keys(of))
	}
	return out, nil
}

// writesReceiver reports whether value node n is a library call whose rule writes into its receiver.
func (gr *Graph) writesReceiver(n uint32) bool {
	f, i, ok := gr.opOf(n)
	return ok && !f.absent && f.b.Ops.Kind[i] == model.OpCall && libWritesInto(f, i, 1)
}

// withName is key with name in front.
func withName(name, key string) string {
	if name == "" || key == "" {
		return name + key
	}
	return name + nameEnd + key
}

// readName is the name by which value node n takes its value out of another: a member, an element under a constant text, a library's read
// by name; unknownKey for one that is computed, "" for any other value, an element under a number among them.
func (gr *Graph) readName(n uint32) string {
	f, i, ok := gr.opOf(n)
	if !ok || f.absent {
		return ""
	}
	o := &f.b.Ops
	if o.Kind[i] == model.OpParam {
		return gr.boundName(f, i)
	}
	if o.Kind[i] == model.OpFieldRead || o.Kind[i] == model.OpAddrField {
		if gr.readsOutside(n) && !ofReadObject(f, i) {
			return "" // a member of the library's own request, its query or its headers: no name that the client gives
		}
		name, _ := gr.memberName(n)
		return name
	}
	if o.Kind[i] == model.OpElemRead {
		return f.constantKey(uint32(o.B[i]), f.b.Ops.Type[o.B[i]])
	}
	c := o.A[i]
	if o.Kind[i] != model.OpCall || int(c) >= len(o.Kind) || o.Kind[c] != model.OpFuncRef {
		return ""
	}
	name := ""
	if sym := o.A[c]; int(sym) < len(f.b.Syms.Name) && f.b.Syms.Name[sym] != model.NoStr {
		name, _, _ = strings.Cut(f.b.Strings.At(f.b.Syms.Name[sym]), "(")
		name = name[strings.LastIndexAny(name, ".#:")+1:]
	}
	if !keyReads[strings.ToLower(name)] {
		return ""
	}
	computed := ""
	for _, s := range shapeOf(f.b, i, false).args {
		v, ok := f.b.CallOperand(model.OpIx(i), s)
		if !ok {
			continue
		}
		switch key := f.constantKey(uint32(v), o.Type[v]); key {
		case "":
		case unknownKey:
			computed = key
		default:
			return key
		}
	}
	return computed
}

// ofReadObject reports whether field read i of f reads a member of an object that was itself read out of another (req.query.name).
func ofReadObject(f *fnInfo, i uint32) bool {
	set, ok := cellbind.OriginSet(f.x, i, 0)
	return ok && cellbind.AllMembers(f.x, set, func(m uint32) bool { return f.x.Objects.Kind[m] == model.ObjRead })
}

// boundName is the name of parameter i of f where a library hands it the value of that name (a route's id, an argument of a GraphQL field):
// "" for the request itself, an object of the library's.
func (gr *Graph) boundName(f *fnInfo, i uint32) string {
	if key, ok := gr.boundKeys[f.value(i)]; ok {
		return key // the name that the program states where it declares the parameter: @Query("project_id") id
	}
	t := &f.b.Types
	p := f.b.Ops.Type[i]
	for p != model.NoType && int(p) < len(t.Kind) && t.Kind[p] == model.TypePointer && t.Elem[p] != model.NoType {
		p = t.Elem[p]
	}
	if p != model.NoType && int(p) < len(t.Kind) && (t.Kind[p] == model.TypeNamed || t.Kind[p] == model.TypeInstance) {
		if s := t.Sym[p]; int(s) < len(f.b.Syms.Pkg) && f.b.Syms.Pkg[s] != model.NoStr && !textTypes[f.b.Strings.At(f.b.Syms.Name[s])] {
			return ""
		}
	}
	name := ""
	gr.Fwd.Edges(f.value(i), FamParamDecl, func(k uint32) {
		if p, ok := gr.params[gr.Fwd.To[k]]; ok {
			name = p.name
		}
	})
	if requestNames[name] {
		return ""
	}
	return name
}

// textTypes are the classes of texts and numbers that a language's library declares; requestNames what a program calls the request where
// nothing says its class.
var (
	textTypes    = map[string]bool{"String": true, "Integer": true, "Long": true, "UUID": true, "Boolean": true, "str": true, "int": true}
	requestNames = map[string]bool{"request": true, "req": true, "r": true, "ctx": true, "context": true, "c": true, "self": true, "w": true}
)

// constantKey is the text of key operand v of f: unknownKey where it is computed, "" for a number.
func (f *fnInfo) constantKey(v uint32, t model.TypeIx) string {
	o := &f.b.Ops
	for range len(o.Kind) {
		if int(v) >= len(o.Kind) || o.Kind[v] != model.OpConvert {
			break
		}
		v = uint32(o.A[v])
	}
	if l, ok := f.b.AsLiteral(model.OpIx(v)); ok {
		n, lits := l.Lit(), &f.b.Lits
		if int(n) < len(lits.Kind) && lits.Text[n] != model.NoStr && lits.Kind[n] == model.LitString {
			return strings.TrimPrefix(f.b.Strings.At(lits.Text[n]), ":")
		}
		return ""
	}
	if t != model.NoType && int(t) < len(f.b.Types.Kind) && f.b.Types.Kind[t] == model.TypeBasic && f.b.Types.Basic[t] != model.BasicString &&
		f.b.Types.Basic[t] != model.BasicAny && f.b.Types.Basic[t] != model.BasicUnknown {
		return "" // a number: a place in a list
	}
	return unknownKey
}
