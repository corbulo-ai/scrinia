package memgraph

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// A predicate on a call's callee is undecided at every call whose callees are not all stored (calleeOpen), whatever is
// asked: a call through a func(int) is one of the calls that may run os.RemoveAll. A question of a callee's name may
// say, in the predicate's "open", which functions it asks and what the languages of the code decide by (openCallees):
// then it is undecided only at the calls that may run one of those by what is stored of the call and of the function.
// A predicate that says no "open" (every stored query, every detector) reads calleeOpen as it is.
//
// Every rule reads stored facts and holds only for the languages the question lists it for. A fact that is not stored
// decides nothing: the call stays undecided.
//   - dispatch by name (Method): the call's dispatch node is of one method, and what runs is a function of that name;
//     with Receiver one that has a receiver. A closed candidate set decides alone. In every language a function of the
//     repository among the stored candidates is no open question: the call runs it, and is a row of the answer.
//   - a function value (Signature): the type of the value called, against the function's own, as a reference to the
//     function states it, else its declared parameters. A type parameter is any type.
//   - a function value (Count): the arguments passed, against the function's declared parameters.
//     Under both a method may be called with its receiver as the first argument (a method expression, a path).
//   - closed callers (Callers): every caller of the function is stored and its value is never taken, so no open call
//     runs it. Only a function of the repository can have that.
//   - bases (Bases): a call of code of the same instance, plain or through super, runs a function of a type only where
//     some type has both it and the calling function's type above it or is it. A type with a base that is not held may
//     have more above it than is told.
//   - the language: code of one runs a function of another only where one of the two is Foreign.
//
// The functions asked are those the graph holds under the name. Where it holds none, a dispatch is decided by the name
// asked (Own), and a function value, where the language decides by the method's name too (it looks no function up by a
// string), holds a function only where some code names it: with no unresolved call or value of its last part (Last) either,
// it is none of the name. A library that hands the function out in code that is not read is not told of.

// openCallees is the "open" of a callee's name predicate, bound to the graph the question reads (bindOpen).
type openCallees struct {
	asked []*askedCallee
	rules map[string]openRules // by the language of the call
	code  Code                 // whose dispatch candidates the question reads
	gr    *Graph
	// mu guards what is made on first use: a find tests its nodes side by side
	mu     sync.Mutex
	may    map[string]bool // what each kind of open call may run, by what the rules read of it
	keys   *model.TypeKeys // of keysOf, the function whose calls were read last
	keysOf *fnInfo
	above  map[uint32]typesAbove
}

// typesAbove are a type declaration and the types it has as bases, and whether those are all it has.
type typesAbove struct {
	has   map[uint32]bool
	known bool
}

// openRules are what decides in one language.
type openRules struct {
	Method    bool   `json:"method"`
	Receiver  bool   `json:"receiver"`
	AnyMethod string `json:"anyMethod"` // functions whose own name this matches run under the name of any method
	Signature bool   `json:"signature"`
	Count     bool   `json:"count"`
	Callers   bool   `json:"callers"`
	Foreign   bool   `json:"foreign"`
	Bases     bool   `json:"bases"`
	anyMethod *regexp.Regexp
}

// askedCallee is one name asked and the functions the graph holds under it.
type askedCallee struct {
	name NamePred
	own  *regexp.Regexp // the method name of a function of this name; nil: the name does not say
	fns  []*askedFunction
	// unresolved, where fns is empty: code that did not resolve names the last part of it
	last       NamePred
	unresolved bool
}

// askedFunction is what the rules read of one function asked.
type askedFunction struct {
	n      uint32
	own    string
	method bool     // it has a receiver, or is not known to have none
	closed bool     // no open call runs it (Callers)
	langs  []string // of its code, or of the code that refers to it; nil: not known
	// read once, when a call through a value first asks: the declared parameters, and the types
	read   bool
	params uint32
	count  bool // params is known
	sig    funcSig
	typed  bool // sig is known
}

// funcSig is a function type: a key per parameter and result, "" for one that names a type parameter.
type funcSig struct {
	params, results []string
	variadic        bool
	receiver        bool // the first parameter may be a method's receiver: its type is one that can have methods
	paramsOnly      bool // only the parameters are known
}

func (s scope) openCallees(raw json.RawMessage) (*openCallees, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if s.d.user == "" || s.defs.name != s.d.user {
		return nil, s.errf("name.open: only a user's query says what an open call may run")
	}
	var q struct {
		Asked []struct {
			Name string `json:"name"`
			Own  string `json:"own"`
			Last string `json:"last"`
		} `json:"asked"`
		Tests     bool                 `json:"tests"`
		Languages map[string]openRules `json:"languages"`
	}
	if err := strict(raw, &q); err != nil {
		return nil, s.errf("name.open: {asked, tests, languages} expected: %v", err)
	}
	if len(q.Asked) == 0 {
		return nil, s.errf("name.open: no function is asked")
	}
	o := &openCallees{rules: map[string]openRules{}, may: map[string]bool{}, above: map[uint32]typesAbove{}, code: ProductionCode}
	if q.Tests {
		o.code = WithTestCode
	}
	for _, a := range q.Asked {
		c := &askedCallee{}
		var err error
		if c.name, err = s.askedPred("name", a.Name); err != nil {
			return nil, err
		}
		if c.last, err = s.askedPred("last", a.Last); err != nil {
			return nil, err
		}
		if a.Own != "" {
			if c.own, err = regexp.Compile(a.Own); err != nil {
				return nil, s.errf("name.open: own %q is no RE2 regular expression: %v", a.Own, err)
			}
		}
		o.asked = append(o.asked, c)
	}
	for lang, r := range q.Languages {
		if r.AnyMethod != "" {
			re, err := regexp.Compile(r.AnyMethod)
			if err != nil {
				return nil, s.errf("name.open: anyMethod %q is no RE2 regular expression: %v", r.AnyMethod, err)
			}
			r.anyMethod = re
		}
		o.rules[lang] = r
	}
	return o, nil
}

// askedPred is the predicate of the callables whose full name text, an asked function's field, matches.
func (s scope) askedPred(field, text string) (NamePred, error) {
	if text == "" {
		return NamePred{}, s.errf("name.open: asked: %s is empty: each function asked states its name and its last part", field)
	}
	if _, err := regexp.Compile(text); err != nil {
		return NamePred{}, s.errf("name.open: asked: %s %q is no RE2 regular expression: %v", field, text, err)
	}
	raw, err := json.Marshal(qNamePred{Of: "callable", Match: "regex", Text: text})
	if err != nil {
		return NamePred{}, err
	}
	return s.namePred(raw)
}

// bindOpen reads the functions the "open" of d's name predicates ask of gr, before the question runs.
func (gr *Graph) bindOpen(d *Desc) {
	eachPred(d, func(p *NodePred) {
		for i := range p.Names {
			o := p.Names[i].open
			if o == nil || o.gr != nil {
				continue
			}
			o.gr = gr
			for _, a := range o.asked {
				cands, placed := gr.ownNameCands(&a.name, kinds(KindCallable), false)
				if !placed {
					cands = nil
					for n, k := range gr.Kinds {
						if k == KindCallable {
							cands = append(cands, uint32(n))
						}
					}
				}
				for _, n := range cands {
					if gr.Kinds[n] == KindCallable && gr.holdsName(&a.name, n) {
						a.fns = append(a.fns, o.function(n))
					}
				}
				a.unresolved = len(a.fns) == 0 && slices.ContainsFunc(gr.unresolvedNames(), a.last.re.MatchString)
			}
		}
	})
}

// unresolvedNames are the names the repository's code gives to what did not resolve: a callee, a member, a value.
func (gr *Graph) unresolvedNames() []string {
	gr.unresolvedOnce.Do(func() {
		seen := map[string]bool{}
		for _, f := range gr.fns {
			if f == nil || f.b == nil {
				continue
			}
			for _, of := range [][]model.SymIx{f.b.Opaques.Sym, f.b.Unresolveds.Sym} {
				for _, s := range of {
					if name, ok := statedName(f.b, s); ok && !seen[name] {
						seen[name] = true
						gr.unresolvedList = append(gr.unresolvedList, name)
					}
				}
			}
		}
	})
	return gr.unresolvedList
}

// function reads callable n for the rules.
func (o *openCallees) function(n uint32) *askedFunction {
	gr := o.gr
	f := &askedFunction{n: n, own: ownName(gr.keys[n]), method: true}
	nodes := &gr.cl.Nodes
	repo := gr.Fn(n)
	switch {
	case repo:
		if x := gr.fns[n]; x != nil && !x.absent {
			f.method = x.recv != model.NoIndex
		}
	case nodes.Kind[n] == model.LinkUnitLibrary && nodes.Recv[n] != model.NoStr:
		f.method = gr.cl.Strings.At(nodes.Recv[n]) != ""
	}
	if repo {
		if name, ok := gr.languageName(n); ok {
			f.langs = []string{name}
			f.closed = o.rules[name].Callers && nodes.Kind[n] == model.LinkUnitRepo && nodes.Compl[n] == model.CompletenessExact
		}
		return f
	}
	known := true
	seen := map[model.LanguageID]bool{}
	gr.Rev.Edges(n, graphaccess.FamLink, func(e uint32) {
		l, ok := gr.languageOf(gr.Rev.To[e])
		known = known && ok
		if ok && !seen[l] {
			seen[l] = true
			f.langs = append(f.langs, gr.langNames[l])
		}
	})
	if !known {
		f.langs = nil
	}
	return f
}

// languageName is the name of the language of node n's code.
func (gr *Graph) languageName(n uint32) (string, bool) {
	l, ok := gr.languageOf(n)
	if !ok {
		return "", false
	}
	name, ok := gr.langNames[l]
	return name, ok
}

// decide is open, why the callees of n are not known, where n may run a function asked: with what the call is. nil
// where what is stored of n lets it run none.
func (o *openCallees) decide(n uint32, open *undecided) *undecided {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.mayRun(n) {
		return nil
	}
	told := *open
	if o.gr.Op[n] == model.OpOpaqueCall {
		told.kind = "open_dispatch" // which function it runs is what is asked, not what a library's does
	}
	told.detail += o.gr.openCallText(n)
	return &told
}

// mayRun reports whether open call n may run a function asked.
func (o *openCallees) mayRun(n uint32) bool {
	gr := o.gr
	lang, _ := gr.languageName(n)
	fl := gr.Flags[n]
	switch op := gr.Op[n]; {
	case op == model.OpExtract:
		return false // one result of a call: the call is asked on its own
	case op == model.OpOpaqueCall:
		return o.any(lang, false)
	case op == model.OpFuncRef && gr.refersToDecl(n):
		return false // the value of a class: it is no function
	case fl&FlagIndirect != 0:
		return o.value(n, lang)
	}
	seen, openName, may := false, false, false
	from := noType // the type the calling function is of, for a call of code of the same instance
	if o.rules[lang].Bases && gr.ownInstanceCall(n) {
		from = gr.typeOf(gr.ownerOf(n))
	}
	unheld := fl&(FlagBodilessCandidate|FlagAbsentCandidate) != 0
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Kinds[x] != KindCallable || gr.Fn(x) || gr.cl.Nodes.Kind[x] != model.LinkUnitDispatch {
			return
		}
		seen = true
		closed := !unheld && !gr.openDispatch(x)
		openName = openName || !closed
		may = may || o.dispatch(x, lang, closed, from)
	})
	if gr.directFallback(n) {
		gr.Fwd.Edges(n, FamFallbackOf, func(e uint32) {
			if name := gr.fallbacks[gr.Fwd.To[e]].name; name != "" {
				seen, openName = true, true
				may = may || o.method(ownName(name), nil, lang, false)
			}
		})
	}
	// a value made in the function itself: some of what it can be is not known, or is a dispatched method
	valueOpen := fl&FlagOpenDispatch != 0 && !openName
	gr.valueCallees(n, func(_ uint32, _ model.FuncRefForm, c model.Completeness) {
		valueOpen = valueOpen || c == model.CompletenessOpen
	})
	if valueOpen {
		return may || o.value(n, lang)
	}
	if !seen {
		return o.any(lang, false)
	}
	return may
}

// refersToDecl reports whether function reference n is stored as one to a declaration that is no function.
func (gr *Graph) refersToDecl(n uint32) bool {
	decls, others := 0, 0
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		switch {
		case !callKinds[gr.Fwd.Kind[e]]:
		case gr.Kinds[gr.Fwd.To[e]] == KindDecl && gr.Fwd.Compl[e] == model.CompletenessExact && !gr.libraryCallableDecl(gr.Fwd.To[e]):
			decls++
		default:
			others++
		}
	})
	return decls > 0 && others == 0
}

// once is whether may holds for the kind of call key names, asked once for each kind.
func (o *openCallees) once(key string, may func() bool) bool {
	got, ok := o.may[key]
	if !ok {
		got = may()
		o.may[key] = got
	}
	return got
}

// reaches reports whether code of lang may run f at an open call at all.
func (o *openCallees) reaches(lang string, f *askedFunction) bool {
	if f.closed {
		return false
	}
	call, known := o.rules[lang]
	if !known || call.Foreign || len(f.langs) == 0 {
		return true
	}
	return slices.ContainsFunc(f.langs, func(l string) bool {
		r, known := o.rules[l]
		return l == lang || !known || r.Foreign
	})
}

// holds reports whether some function asked that code of lang reaches passes test; one asked under a name the graph
// holds nothing of passes where unheld says so.
func (o *openCallees) holds(lang string, unheld func(a *askedCallee) bool, test func(f *askedFunction) bool) bool {
	for _, a := range o.asked {
		if len(a.fns) == 0 && unheld(a) {
			return true
		}
		for _, f := range a.fns {
			if o.reaches(lang, f) && test(f) {
				return true
			}
		}
	}
	return false
}

func always[T any](T) bool { return true }

// any is a call of which only the language decides; value: it is made through a function value.
func (o *openCallees) any(lang string, value bool) bool {
	return o.once(fmt.Sprintf("any\x00%s\x00%t", lang, value), func() bool {
		unheld := always[*askedCallee]
		if value {
			unheld = o.valueUnheld(lang)
		}
		return o.holds(lang, unheld, always[*askedFunction])
	})
}

// valueUnheld is whether a function value in code of lang may be a function asked that the graph does not hold.
func (o *openCallees) valueUnheld(lang string) func(a *askedCallee) bool {
	return func(a *askedCallee) bool { return !o.rules[lang].Method || a.unresolved }
}

// dispatch is a call through dispatch node x; closed: its stored candidates are all it can run.
// from: the type of the calling function, whose own code it is (noType: another object's, or not known).
func (o *openCallees) dispatch(x uint32, lang string, closed bool, from uint32) bool {
	return o.once(fmt.Sprintf("dispatch\x00%s\x00%d\x00%t\x00%d", lang, x, closed, from), func() bool {
		// the candidates test code alone makes too: a call outside the tests runs none of those
		stored := map[uint32]bool{x: true}
		o.gr.callRows(&o.gr.Fwd, x, WithTestCode, func(r uint32) { stored[o.gr.Fwd.To[r]] = true })
		// a call that runs a function asked is a row of the answer, and no gap for what else it may run; a library's
		// function is none by its candidate's row: the call may run it
		runs, library := map[uint32]bool{x: true}, false
		o.gr.callRows(&o.gr.Fwd, x, o.code, func(r uint32) { runs[o.gr.Fwd.To[r]] = true })
		for _, a := range o.asked {
			for _, f := range a.fns {
				switch {
				case !runs[f.n]:
				case f.n == x || o.gr.Fn(f.n):
					return false
				default:
					library = true
				}
			}
		}
		if library {
			return true
		}
		name := ""
		if s := o.gr.cl.Nodes.Name[x]; s != model.NoStr {
			name = ownName(o.gr.cl.Strings.At(s))
		}
		if from != noType {
			for _, a := range o.asked {
				for _, f := range a.fns {
					if of := o.gr.typeOf(f.n); of != noType && !o.inOneType(from, of) {
						stored[f.n] = true
					}
				}
			}
		}
		return o.method(name, stored, lang, closed)
	})
}

// typeOf is the repository type declaration callable n is declared in, noType where there is none, or not one.
func (gr *Graph) typeOf(n uint32) uint32 {
	name := query.WithoutParams(gr.keys[n])
	if t, ok := gr.typeByKey[strings.TrimSuffix(name[:strings.LastIndexAny(name, "./:")+1], ".")]; ok && gr.Fn(n) {
		return t
	}
	return noType
}

// ownInstanceCall reports whether call n runs code of the instance the calling function runs on (callForm).
func (gr *Graph) ownInstanceCall(n uint32) bool {
	form, _ := gr.callForm(n)
	parts := strings.Split(form, "\t")
	return len(parts) > 1 && parts[1] == formOwn
}

// inOneType reports whether some type of the repository is or has as bases both a and b, or may: it has one of them, and
// a base that is not held.
func (o *openCallees) inOneType(a, b uint32) bool {
	for _, t := range o.gr.typeByKey {
		if t == noType {
			continue
		}
		up, ok := o.above[t]
		if !ok {
			up = o.gr.typesAbove(t)
			o.above[t] = up
		}
		if up.has[a] && up.has[b] || !up.known && (up.has[a] || up.has[b]) {
			return true
		}
	}
	return false
}

func (gr *Graph) typesAbove(t uint32) typesAbove {
	up := typesAbove{has: map[uint32]bool{t: true}, known: true}
	for queue := []uint32{t}; len(queue) > 0; queue = queue[1:] {
		if _, repo := gr.typeKinds[queue[0]]; !repo {
			up.known = false // its own bases are not held
		}
		gr.Fwd.Edges(queue[0], graphaccess.FamLink, func(e uint32) {
			if gr.Fwd.Kind[e] != model.EdgeTInherits {
				return
			}
			up.known = up.known && gr.Fwd.Compl[e] != model.CompletenessOpen
			if base := gr.Fwd.To[e]; !up.has[base] {
				up.has[base] = true
				queue = append(queue, base)
			}
		})
	}
	return up
}

// method is a call of the method named own ("": not known) that runs none of stored but by its candidates' rows.
func (o *openCallees) method(own string, stored map[uint32]bool, lang string, closed bool) bool {
	r := o.rules[lang]
	return o.holds(lang, func(a *askedCallee) bool {
		return !r.Method || !closed && (own == "" || a.own == nil || a.own.MatchString(own))
	}, func(f *askedFunction) bool {
		switch {
		case stored[f.n]:
			return false
		case !r.Method:
			return true
		case closed, r.Receiver && !f.method:
			return false
		}
		return own == "" || f.own == own || r.anyMethod != nil && r.anyMethod.MatchString(f.own)
	})
}

// value is call n through a function value.
func (o *openCallees) value(n uint32, lang string) bool {
	f, i, ok := o.gr.opOf(n)
	r := o.rules[lang]
	if !ok || f.b.Ops.Kind[i] != model.OpCall || !r.Signature && !r.Count {
		return o.any(lang, true)
	}
	if r.Count {
		if f.b.Ops.Flags[i]&model.OpSpread != 0 {
			return o.any(lang, true)
		}
		args := f.b.Ops.Extra[i].N
		return o.once(fmt.Sprintf("count\x00%s\x00%d", lang, args), func() bool {
			return o.holds(lang, o.valueUnheld(lang), func(f *askedFunction) bool {
				o.readTypes(f)
				return !f.count || args == f.params || f.method && args == f.params+1
			})
		})
	}
	callee := uint32(f.b.Ops.A[i])
	if callee >= uint32(len(f.b.Ops.Kind)) {
		return o.any(lang, true)
	}
	sig, ok := o.signature(f, f.b.Ops.Type[callee])
	if !ok {
		return o.any(lang, true)
	}
	return o.once(fmt.Sprintf("value\x00%s\x00%q\x00%q\x00%t\x00%t", lang, sig.params, sig.results, sig.variadic, sig.receiver), func() bool {
		return o.holds(lang, o.valueUnheld(lang), func(f *askedFunction) bool {
			o.readTypes(f)
			return !f.typed || sig.is(f.sig) || f.method && sig.receiver && sig.withoutFirst().is(f.sig)
		})
	})
}

// readTypes reads what f takes: its type as the first reference to it states it, else its declared parameters. All
// references state one type, but those of a generic function, which state none, and those of a method of a generic type,
// which state its type for one instance (ofGenericType): their declared parameters have the type parameters.
func (o *openCallees) readTypes(f *askedFunction) {
	if f.read {
		return
	}
	f.read = true
	gr := o.gr
	found := false
	gr.Rev.Edges(f.n, graphaccess.FamLink, func(e uint32) {
		if found || !callKinds[gr.Rev.Kind[e]] || gr.Rev.Kind[e] == model.EdgeKCallback {
			return
		}
		by, i, ok := gr.opOf(gr.Rev.To[e])
		if !ok {
			return
		}
		receiver := by.b.Ops.B[i]
		if by.b.Ops.Kind[i] == model.OpCall {
			i = uint32(by.b.Ops.A[i]) // the reference it calls
		}
		if i >= uint32(len(by.b.Ops.Kind)) || by.b.Ops.Kind[i] != model.OpFuncRef {
			return
		}
		found = true
		if model.FuncRefForm(by.b.Ops.Sub[i]) == model.FuncRefFunction || !ofGenericType(by.b, uint32(receiver)) {
			f.sig, f.typed = o.signature(by, by.b.Ops.Type[i])
		}
	})
	if !gr.Fn(f.n) {
		f.params, f.count = uint32(len(f.sig.params)), f.typed && !f.sig.variadic
		return
	}
	x := gr.fns[f.n]
	if x == nil || x.absent || !gr.sigCallables[f.n] {
		return
	}
	f.count = true
	gr.Fwd.Edges(f.n, FamParam, func(e uint32) {
		switch p := gr.params[gr.Fwd.To[e]]; {
		case p == nil, p.kind == model.ParamRest:
			f.count = false
		case p.kind != model.ParamReceiver:
			f.params++
		}
	})
	if f.typed || !f.count || int(f.params) != len(x.positions) {
		return // or a parameter without a name, whose type the body does not have
	}
	f.sig, f.typed = funcSig{paramsOnly: true}, true
	for _, pos := range x.positions {
		f.sig.params = append(f.sig.params, o.typeKey(x, x.b.Ops.Type[x.params[pos]]))
	}
}

// ofGenericType reports whether receiver, the op a method is called on or bound to, is of a generic type, or is not
// known: a method expression has none.
func ofGenericType(b *model.Body, receiver uint32) bool {
	if receiver >= uint32(len(b.Ops.Type)) {
		return true
	}
	t := b.Ops.Type[receiver]
	for range b.Types.Kind {
		if typeKind(&b.Types, t) != model.TypePointer {
			break
		}
		t = b.Types.Elem[t]
	}
	return typeKind(&b.Types, t) != model.TypeNamed
}

// signature is function type t of f's body, a named one by what it is a name of; false for any other type.
func (o *openCallees) signature(f *fnInfo, t model.TypeIx) (funcSig, bool) {
	ts := &f.b.Types
	for range ts.Kind { // a type that names itself names no signature
		if t == model.NoType || int(t) >= len(ts.Kind) || ts.Kind[t] != model.TypeNamed {
			break
		}
		t = ts.Elem[t]
	}
	if t == model.NoType || int(t) >= len(ts.Kind) || ts.Kind[t] != model.TypeFunc {
		return funcSig{}, false
	}
	s := funcSig{variadic: ts.Flags[t]&model.TypeVariadic != 0}
	for m := ts.Members[t].Off; m < ts.Members[t].Off+ts.Members[t].N; m++ {
		key := o.typeKey(f, f.b.TypeMembers.Type[m])
		if f.b.TypeMembers.Kind[m] == model.MemberResult {
			s.results = append(s.results, key)
			continue
		}
		if len(s.params) == 0 {
			s.receiver = !slices.Contains(withoutMethods, typeKind(ts, f.b.TypeMembers.Type[m]))
		}
		s.params = append(s.params, key)
	}
	return s, true
}

// typeKey is the key of type t of f's body, "" where t names a type parameter or is not known. The keys tell the
// aliases byte and rune from uint8 and int32 (model.TypeByte, TypeRune), which are the same types: here they do not.
func (o *openCallees) typeKey(f *fnInfo, t model.TypeIx) string {
	if t == model.NoType || int(t) >= len(f.b.Types.Kind) || namesParam(&f.b.Types, &f.b.TypeMembers, t, map[model.TypeIx]bool{}) {
		return ""
	}
	if o.keysOf != f {
		ts := f.b.Types
		ts.Flags = slices.Clone(ts.Flags)
		for i := range ts.Flags {
			ts.Flags[i] &^= model.TypeByte | model.TypeRune
		}
		o.keysOf, o.keys = f, model.NewTypeKeys(&f.b.Syms, &ts, &f.b.TypeMembers, &f.b.Strings, &f.b.Lits)
	}
	k := o.keys.Key(t)
	return hex.EncodeToString(k[:])
}

// namesParam reports whether type t is or holds a type parameter, or a type that is not known.
func namesParam(ts *model.Types, ms *model.TypeMembers, t model.TypeIx, seen map[model.TypeIx]bool) bool {
	if t == model.NoType || int(t) >= len(ts.Kind) || seen[t] {
		return false
	}
	seen[t] = true
	if k := ts.Kind[t]; k == model.TypeParam || k == model.TypeUnresolved {
		return true
	}
	if ts.Kind[t] == model.TypeNamed {
		return false // its name is its identity
	}
	if namesParam(ts, ms, ts.Elem[t], seen) || namesParam(ts, ms, ts.Key[t], seen) {
		return true
	}
	for m := ts.Members[t].Off; m < ts.Members[t].Off+ts.Members[t].N; m++ {
		if namesParam(ts, ms, ms.Type[m], seen) {
			return true
		}
	}
	return false
}

// withoutMethods are the types no method is declared on, where only a named type has methods.
var withoutMethods = []model.TypeKind{model.TypeBasic, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc}

func typeKind(ts *model.Types, t model.TypeIx) model.TypeKind {
	if t == model.NoType || int(t) >= len(ts.Kind) {
		return model.TypeUnresolved
	}
	return ts.Kind[t]
}

func (s funcSig) withoutFirst() funcSig {
	s.params = s.params[1:]
	return s
}

// is reports whether s and t can be one type.
func (s funcSig) is(t funcSig) bool {
	same := func(a, b []string) bool {
		return slices.EqualFunc(a, b, func(x, y string) bool { return x == y || x == "" || y == "" })
	}
	return same(s.params, t.params) && (s.paramsOnly || t.paramsOnly || s.variadic == t.variadic && same(s.results, t.results))
}

// ownName is a function's own name: name without its parameter types and what is in front of its last separator.
// Destructors are of one name, whichever class they are of.
func ownName(name string) string {
	name = query.WithoutParams(name)
	name = name[strings.LastIndexAny(name, "./:")+1:]
	if strings.HasPrefix(name, "~") {
		return "~"
	}
	return name
}

// openCallText is what open call n calls, in brackets: the method of its dispatch, or the type of its function value.
func (gr *Graph) openCallText(n uint32) string {
	var of []string
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if x := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && gr.Kinds[x] == KindCallable && !gr.Fn(x) && gr.cl.Nodes.Kind[x] == model.LinkUnitDispatch {
			of = append(of, gr.keys[x])
		}
	})
	if f, i, ok := gr.opOf(n); ok && len(of) == 0 && f.b.Ops.Kind[i] == model.OpCall {
		if c := uint32(f.b.Ops.A[i]); c < uint32(len(f.b.Ops.Type)) {
			if t := f.b.Ops.Type[c]; t != model.NoType && int(t) < len(f.b.Types.Kind) && f.b.Types.Kind[t] != model.TypeBasic {
				of = append(of, translate.BodyNames(f.b).Type(t))
			}
		}
	}
	if len(of) == 0 {
		return ""
	}
	slices.Sort(of)
	return " (" + strings.Join(slices.Compact(of), ", ") + ")"
}
