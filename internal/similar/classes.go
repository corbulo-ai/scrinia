package similar

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// cand is one candidate membership: a node (and op) under a class key.
type cand struct {
	basis model.ClassBasis
	key   string
	node  uint32
	op    uint32 // NoIndex for a callable
	owner string // an implementation or factory member's receiver type
	unit  uint32
	lang  model.LanguageID // an op member's language (a callable member's is its sig's)
	sig   *sig             // the member's signature facts (a callable member's); nil for an op
	uniq  bool             // its key holds unique: the population rule read a named type's uses over the present units
}

// class is one class before it is stored: its members and what scope its breaks are found in.
type class struct {
	basis   model.ClassBasis
	key     string
	uniq    bool // its key holds unique, so any absence may hide a use that keeps the name (every absence is in scope)
	members []cand
	breaks  []brk
	list    int // its break list's number: classes whose lists are equal share one (breaks)
}

type brk struct {
	kind   model.SimilarityBreak
	node   uint32
	unit   uint32
	reason model.Reason
}

// render is a slot with the population rule applied: a named type that exactly one member's parameter lists use
// reads unique, keeping the constructors around it (§1.4); uniq reports whether one did.
func render(sl slot, uses map[string]int) (s string, uniq bool) {
	var b strings.Builder
	for _, t := range sl {
		if t.name && uses[t.s] == 1 {
			b.WriteString("unique")
			uniq = true
			continue
		}
		b.WriteString(t.s)
	}
	return b.String(), uniq
}

// shapeKey and arityKey are a callable's signature shape key and its arity form (§1.4: language, visibility,
// parameter slots, result kinds; the arity form keeps each slot's marker and drops its type); uniq reports whether
// the key holds unique.
func shapeKey(s *sig, uses map[string]int) (key string, uniq bool) {
	ps := make([]string, len(s.params))
	for i, p := range s.params {
		var u bool
		ps[i], u = render(p, uses)
		uniq = uniq || u
	}
	return fmt.Sprintf("l%d|%s|(%s)|(%s)", s.lang, visibility(s), strings.Join(ps, ","), strings.Join(s.results, ",")), uniq
}

func arityKey(s *sig) string {
	ps := make([]string, len(s.params))
	for i, p := range s.params {
		ps[i] = "_"
		if len(p) > 0 && p[0].s == "..." {
			ps[i] = "..._"
		}
		if len(p) > 0 && p[len(p)-1].s == "?" {
			ps[i] += "?"
		}
	}
	rs := make([]string, len(s.results))
	for i := range rs {
		rs[i] = "_"
	}
	return fmt.Sprintf("l%d|%s|(%s)|(%s)", s.lang, visibility(s), strings.Join(ps, ","), strings.Join(rs, ","))
}

func visibility(s *sig) string {
	if s.exported {
		return "exported"
	}
	return "unexported"
}

// receiverScoped and dirScoped report whether a class basis's scope is one receiver type or one directory; every
// other basis (implementation, factory, the expression shapes) spans the generation.
func receiverScoped(b model.ClassBasis) bool {
	return b == model.ClassReceiverSignature || b == model.ClassReceiverArity
}

func dirScoped(b model.ClassBasis) bool {
	return b == model.ClassDirSignature || b == model.ClassDirArity
}

func named(b model.ClassBasis) bool { return b == model.ClassImplementation || b == model.ClassFactory }

// assemble applies the population rule, keys every member callable, groups the candidates into classes (a sorted
// merge: classes in (basis, key) order, members in (node, op) order), gives each class its breaks, and lays the
// record out.
func assemble(nodes int, sigs []sig, exprs []nodeExprs, abs []Absence) (_ *model.SimilarityRecord, work int64, err error) {
	uses := map[string]int{}
	for i := range sigs {
		for _, n := range sigs[i].names {
			uses[n]++
		}
	}
	r := &model.SimilarityRecord{Head: model.SimilarityHead{Nodes: uint32(nodes)}, SignatureBasis: make([]model.SignatureBasis, nodes),
		ShapeKey: make([]model.StrIx, nodes), ShapeWhy: make([]model.Reason, nodes)}
	in := model.NewInterner(&r.Strings)
	for i := range r.SignatureBasis {
		r.SignatureBasis[i], r.ShapeKey[i] = model.SignatureNone, model.NoStr
	}
	var cands []cand
	var unknown []*sig
	for i := range sigs {
		s := &sigs[i]
		if int(s.node) >= nodes {
			return nil, 0, fmt.Errorf("similar: member node %d of %d", s.node, nodes)
		}
		if s.why != model.ReasonInvalid {
			r.SignatureBasis[s.node], r.ShapeWhy[s.node] = model.SignatureUnknown, s.why
			unknown = append(unknown, s)
			continue
		}
		key, uniq := shapeKey(s, uses)
		r.SignatureBasis[s.node], r.ShapeKey[s.node] = model.SignatureTyped, in.Intern(key)
		c := cand{node: s.node, op: model.NoIndex, unit: s.unit, sig: s, uniq: uniq}
		add := func(b model.ClassBasis, k string) {
			c.basis, c.key = b, k
			cands = append(cands, c)
		}
		if s.untyped {
			r.SignatureBasis[s.node] = model.SignatureArity
			if s.method && s.recv != "" {
				add(model.ClassReceiverArity, s.recv+" "+arityKey(s))
			} else {
				add(model.ClassDirArity, s.dir+" "+arityKey(s))
			}
			continue
		}
		if !s.method || s.recv == "" {
			add(model.ClassDirSignature, s.dir+" "+key)
			continue
		}
		add(model.ClassReceiverSignature, s.recv+" "+key)
		c.owner = s.recv
		add(model.ClassImplementation, s.name+" "+key)
		if s.factory {
			p0, u := render(s.params[0], uses)
			c.uniq = u
			add(model.ClassFactory, fmt.Sprintf("l%d %s %s", s.lang, s.name, p0))
		}
	}
	var unknownExprs []unknownExpr
	for _, ne := range exprs {
		for _, e := range ne.exprs {
			if e.why != model.ReasonInvalid {
				unknownExprs = append(unknownExprs, unknownExpr{basis: e.basis, lang: e.lang, node: ne.node, why: e.why})
				continue
			}
			cands = append(cands, cand{basis: e.basis, key: e.key, node: ne.node, op: e.op, unit: ne.unit, lang: e.lang})
		}
	}
	work = int64(len(sigs) + len(cands))
	classes := group(cands)
	work += breaks(classes, unknown, unknownExprs, abs)
	work += lay(r, in, classes)
	return r, work, nil
}

// group sorts the candidates and makes a class of each run of one (basis, key) with at least two members (an
// implementation or factory class: at least two owners, its definition).
func group(cands []cand) []*class {
	slices.SortFunc(cands, func(a, b cand) int {
		return cmp.Or(cmp.Compare(a.basis, b.basis), strings.Compare(a.key, b.key), cmp.Compare(a.node, b.node), cmp.Compare(a.op, b.op))
	})
	var out []*class
	for i := 0; i < len(cands); {
		j := i
		for j < len(cands) && cands[j].basis == cands[i].basis && cands[j].key == cands[i].key {
			j++
		}
		run := slices.CompactFunc(slices.Clone(cands[i:j]), func(a, b cand) bool { return a.node == b.node && a.op == b.op })
		owners, uniq := map[string]bool{}, false
		for _, m := range run {
			owners[m.owner] = true
			uniq = uniq || m.uniq
		}
		if len(run) >= 2 && (!named(cands[i].basis) || len(owners) >= 2) {
			out = append(out, &class{basis: cands[i].basis, key: cands[i].key, uniq: uniq, members: run})
		}
		i = j
	}
	return out
}

// breaks gives each class what may be missing from it: a callable of its scope whose shape is unknown (it may be a
// member: a shape_unknown break at it), and each absence whose scope it is in (an absent break at the unit). The scope
// of a receiver class is its receiver type (and, for an unknown method whose receiver is not established, its
// directory), of a directory class its directory, of an implementation or factory class its method name; an
// expression class spans the generation, as do every absence of a class that is not receiver- or directory-scoped,
// and its unknown shapes are the written expressions of its basis and language whose shape is unknown (unknownExprs:
// a shape_unknown break at each one's callable). A class whose key holds unique has every absence in scope (inScope).
//
// A list is made once per (scope, absences in scope) and shared by every class with that pair; equal lists of
// different pairs are one list too (the record stores each list once: lay). A class costs its members' absence
// checks, never its scope's list: a scope of u unknown shapes and c classes is u steps, not u × c.
func breaks(classes []*class, unknown []*sig, unknownExprs []unknownExpr, abs []Absence) (work int64) {
	type scope struct {
		lang model.LanguageID
		s    string
	}
	byRecv, byDir, byName := map[scope][]*sig{}, map[scope][]*sig{}, map[scope][]*sig{}
	for _, u := range unknown {
		switch {
		case u.method && u.recv != "":
			byRecv[scope{u.lang, u.recv}] = append(byRecv[scope{u.lang, u.recv}], u)
		case u.method:
			byRecv[scope{u.lang, "dir " + u.dir}] = append(byRecv[scope{u.lang, "dir " + u.dir}], u)
			byDir[scope{u.lang, u.dir}] = append(byDir[scope{u.lang, u.dir}], u)
		default:
			byDir[scope{u.lang, u.dir}] = append(byDir[scope{u.lang, u.dir}], u)
		}
		if u.method {
			byName[scope{u.lang, u.name}] = append(byName[scope{u.lang, u.name}], u)
		}
	}
	byExpr := map[exprScope][]unknownExpr{}
	for _, u := range unknownExprs {
		byExpr[exprScope{u.basis, u.lang}] = append(byExpr[exprScope{u.basis, u.lang}], u)
	}
	work = int64(len(unknown) + len(unknownExprs))
	// a list's inputs: the scope its unknown shapes come from, and the absences in the class's scope
	type listKey struct {
		shapes string
		abs    string
	}
	made := map[listKey]int{}     // → its list number
	byContent := map[string]int{} // a list's content → its number
	var lists [][]brk
	allAbs := make([]byte, 0, 4*len(abs))
	for i := range abs {
		allAbs = binary.LittleEndian.AppendUint32(allAbs, uint32(i))
	}
	for _, c := range classes {
		work++
		var shapes string // which unknown shapes the class's scope holds
		var hits []*sig
		var exprs []unknownExpr
		if first := c.members[0].sig; first != nil {
			switch {
			case receiverScoped(c.basis):
				shapes = fmt.Sprintf("r %d %s\x00%s", first.lang, first.recv, first.dir)
				hits = slices.Concat(byRecv[scope{first.lang, first.recv}], byRecv[scope{first.lang, "dir " + first.dir}])
			case dirScoped(c.basis):
				shapes = fmt.Sprintf("d %d %s", first.lang, first.dir)
				hits = byDir[scope{first.lang, first.dir}]
			case named(c.basis):
				shapes = fmt.Sprintf("n %d %s", first.lang, first.name)
				hits = byName[scope{first.lang, first.name}]
			}
		} else {
			first := c.members[0]
			shapes = fmt.Sprintf("e %d %d", c.basis, first.lang)
			exprs = byExpr[exprScope{c.basis, first.lang}]
		}
		absKey := allAbs
		if !c.uniq && (receiverScoped(c.basis) || dirScoped(c.basis)) {
			absKey = nil
			for i, a := range abs {
				work += int64(len(c.members))
				if c.inScope(a) {
					absKey = binary.LittleEndian.AppendUint32(absKey, uint32(i))
				}
			}
		}
		k := listKey{shapes, string(absKey)}
		if n, ok := made[k]; ok {
			c.list, c.breaks = n, lists[n]
			continue
		}
		var l []brk
		for _, u := range hits {
			l = append(l, brk{kind: model.SimilarityBreakShape, node: u.node, unit: model.NoIndex, reason: u.why})
		}
		for _, u := range exprs {
			l = append(l, brk{kind: model.SimilarityBreakShape, node: u.node, unit: model.NoIndex, reason: u.why})
		}
		for i := 0; i+4 <= len(absKey); i += 4 {
			a := abs[binary.LittleEndian.Uint32(absKey[i:])]
			l = append(l, brk{kind: model.SimilarityBreakAbsent, node: model.NoIndex, unit: a.Unit, reason: a.Reason})
		}
		slices.SortStableFunc(l, func(a, b brk) int {
			return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.node, b.node), cmp.Compare(a.unit, b.unit), cmp.Compare(a.reason, b.reason))
		})
		l = slices.CompactFunc(l, func(a, b brk) bool { return a == b })
		work += int64(len(l))
		content := breakListKey(l)
		n, ok := byContent[content]
		if !ok {
			n = len(lists)
			lists = append(lists, l)
			byContent[content] = n
		}
		made[k] = n
		c.list, c.breaks = n, lists[n]
	}
	return work
}

// breakListKey is break list bs as a map key: equal lists, equal keys.
func breakListKey(bs []brk) string {
	b := make([]byte, 0, 10*len(bs))
	for _, k := range bs {
		b = append(b, byte(k.kind), byte(k.reason))
		b = binary.LittleEndian.AppendUint32(b, k.node)
		b = binary.LittleEndian.AppendUint32(b, k.unit)
	}
	return string(b)
}

// unknownExpr is a written expression of callable node whose shape is unknown (exprMember.why): an expression class of
// its basis and language may miss it, so each such class carries a shape_unknown break at node.
type unknownExpr struct {
	basis model.ClassBasis
	lang  model.LanguageID
	node  uint32
	why   model.Reason
}

type exprScope struct {
	basis model.ClassBasis
	lang  model.LanguageID
}

// inScope reports whether absence a may hide a member of c: an absence anywhere may when c's key holds unique (the
// population rule counted the present units' uses only; an absent unit may use the type too, and its name would
// then be the key).
func (c *class) inScope(a Absence) bool {
	if a.All || c.uniq || !receiverScoped(c.basis) && !dirScoped(c.basis) {
		return true
	}
	for _, m := range c.members {
		if m.unit == a.Unit || within(m.sig.dir, a.Dir) {
			return true
		}
	}
	return false
}

// lay writes the classes into r's columns, interning their keys after the shape keys. A break list several classes
// have (the classes of one scope) is written once, at the first of them, and every class's run is that one.
func lay(r *model.SimilarityRecord, in *model.Interner, classes []*class) (work int64) {
	runs := map[int]model.Span{}
	for _, c := range classes {
		work += int64(len(c.members)) + 1
		r.ClassBasis = append(r.ClassBasis, c.basis)
		r.ClassKey = append(r.ClassKey, in.Intern(c.key))
		r.ClassMember = append(r.ClassMember, model.Span{Off: uint32(len(r.MemberNode)), N: uint32(len(c.members))})
		for _, m := range c.members {
			r.MemberNode, r.MemberOp = append(r.MemberNode, m.node), append(r.MemberOp, m.op)
		}
		compl := model.CompletenessExact
		if len(c.breaks) > 0 {
			compl = model.CompletenessOpen
		}
		r.ClassCompl = append(r.ClassCompl, compl)
		run, written := runs[c.list]
		if !written {
			run = model.Span{Off: uint32(len(r.BreakKind)), N: uint32(len(c.breaks))}
			runs[c.list] = run
			work += int64(len(c.breaks))
			for _, b := range c.breaks {
				r.BreakKind, r.BreakNode = append(r.BreakKind, b.kind), append(r.BreakNode, b.node)
				r.BreakUnit, r.BreakReason = append(r.BreakUnit, b.unit), append(r.BreakReason, b.reason)
			}
		}
		r.ClassBreak = append(r.ClassBreak, run)
	}
	return work
}
