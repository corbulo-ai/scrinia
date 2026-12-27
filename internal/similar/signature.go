package similar

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// token is one piece of a normalised type: fixed text, or a named type's identity, which the population rule
// (unique) rewrites once every callable's parameter lists are counted.
type token struct {
	s    string
	name bool
}

// slot is one normalised parameter or nested type, as tokens.
type slot []token

// sig is one callable's signature facts before the population rule.
type sig struct {
	node     uint32
	unit     uint32
	lang     model.LanguageID
	exported bool
	method   bool   // a method: its receiver is part of its cohort key, not of its shape
	name     string // its declared name
	recv     string // its receiver type's identity (package and name); "" when none is established
	dir      string // its file's directory
	params   []slot // per parameter in order (the receiver excluded), its type and marker
	results  []string
	untyped  bool         // a parameter or result states no type: the key has basis arity
	why      model.Reason // the key is unknown: a slot's type could not be established
	factory  bool         // a method whose first result is its own receiver type and which takes a parameter
	names    []string     // the named types its parameter lists use, each once
}

// Resolver is what the layer asks of the graph about a named type of a declaration's tables: whether it is an alias
// and, if so, its target — the fragment declaring the alias and the target's row of its type table. ok is false when
// the name is no alias the generation declares; why is set when it is an alias whose target the stored facts do not
// state (the shape is then unknown, never keyed by the alias's name); err is a failure to read.
type Resolver interface {
	Alias(f *model.FileFragment, sym model.SymIx) (target *model.FileFragment, row model.TypeIx, ok bool, why model.Reason, err error)
}

// normState is what normalising one callable's types found, shared by the normers of the tables an alias leads to.
type normState struct {
	why     model.Reason // a type could not be established: TypeUnresolved, or an alias with no stated target
	untyped bool         // a slot states no type
	err     error        // reading an alias's declaration failed
	seen    map[aliasAt]bool
}

type aliasAt struct {
	f   *model.FileFragment
	row model.TypeIx
}

// normer normalises the types of one table set (a file fragment's): the callable's declaration rows, or an alias's
// target in the fragment declaring it.
type normer struct {
	f     *model.FileFragment
	keys  *model.TypeKeys
	own   map[string]int // the callable's own type parameters by name: T<i>
	owner map[string]int // its owner type's type parameters by name: R<i>
	res   Resolver
	st    *normState
}

func (n *normer) miss(why model.Reason) {
	if n.st.why == model.ReasonInvalid {
		n.st.why = why
	}
}

// alias is the normer and row of named type t's alias target, ok false when t is no alias (or its target is not
// stated: then the shape is unknown, n.st says why).
func (n *normer) alias(t model.TypeIx) (*normer, model.TypeIx, bool) {
	if n.res == nil || n.st.err != nil {
		return nil, 0, false
	}
	tf, row, ok, why, err := n.res.Alias(n.f, n.f.Types.Sym[t])
	switch {
	case err != nil:
		n.st.err = err
		return nil, 0, false
	case why != model.ReasonInvalid:
		n.miss(why)
		return nil, 0, false
	case !ok:
		return nil, 0, false
	}
	at := aliasAt{tf, row}
	if n.st.seen[at] {
		n.miss(model.ReasonMissingType) // an alias whose target leads back to itself names no type
		return nil, 0, false
	}
	n.st.seen[at] = true
	return &normer{f: tf, own: n.own, owner: n.owner, res: n.res, st: n.st}, row, true
}

func (n *normer) str(i model.StrIx) string {
	if i == model.NoStr || int(i) >= n.f.Strings.Len() {
		return ""
	}
	return n.f.Strings.At(i)
}

// symName is a symbol's identity as a key shows it: its package, its owner, its name, and its ordinal when it has
// one (a local type).
func symName(pkg, recv, name string, ord uint32) string {
	s := name
	if recv != "" {
		s = recv + "." + s
	}
	if pkg != "" {
		s = pkg + "." + s
	}
	if ord != 0 {
		s += fmt.Sprintf("#%d", ord)
	}
	return s
}

func (n *normer) sym(s model.SymIx) string {
	sy := &n.f.Syms
	if s == model.NoSym || int(s) >= len(sy.Kind) {
		return ""
	}
	return symName(n.str(sy.Pkg[s]), n.str(sy.Recv[s]), n.str(sy.Name[s]), sy.Ord[s])
}

// symOnly is a symbol's bare name ("" for no symbol).
func (n *normer) symOnly(s model.SymIx) string {
	if s == model.NoSym || int(s) >= len(n.f.Syms.Name) {
		return ""
	}
	return n.str(n.f.Syms.Name[s])
}

// key is a type row's canonical key (model.TypeKeys), whole: the form of a type no constructor below names.
func (n *normer) key(t model.TypeIx) string {
	if n.keys == nil {
		n.keys = model.NewTypeKeys(&n.f.Syms, &n.f.Types, &n.f.TypeMembers, &n.f.Strings, &n.f.Lits)
	}
	k := n.keys.Key(t)
	return "k:" + hex.EncodeToString(k[:])
}

// sized are the basic classes whose width is part of the type.
var sized = map[model.BasicKind]bool{model.BasicInt: true, model.BasicUint: true, model.BasicFloat: true, model.BasicComplex: true}

// basic is a basic type's form: its class and width (a byte is uint8, a rune int32).
func basic(b model.BasicKind, bits uint16) string {
	s := strings.ToLower(b.String())
	if sized[b] && bits != 0 {
		s += fmt.Sprint(bits)
	}
	return s
}

// norm appends type t's normalised form to out (norm).
func (n *normer) norm(t model.TypeIx, out slot) slot {
	ty := &n.f.Types
	if t == model.NoType {
		n.st.untyped = true
		return append(out, token{s: "*"})
	}
	if int(t) >= len(ty.Kind) {
		n.miss(model.ReasonMissingType)
		return append(out, token{s: "?"})
	}
	elem := func(prefix string) slot { return n.norm(ty.Elem[t], append(out, token{s: prefix})) }
	switch ty.Kind[t] {
	case model.TypeBasic:
		return append(out, token{s: basic(ty.Basic[t], ty.Bits[t])})
	case model.TypeNamed, model.TypeInstance:
		if a, row, ok := n.alias(t); ok {
			out = a.norm(row, out)
			delete(n.st.seen, aliasAt{a.f, row})
			return out
		}
		return append(out, token{s: n.sym(ty.Sym[t]), name: true})
	case model.TypePointer:
		return elem("*")
	case model.TypeSlice:
		return elem("[]")
	case model.TypeArray:
		return elem("[_]")
	case model.TypeChan:
		return elem("chan ")
	case model.TypeMeta:
		out = n.norm(ty.Elem[t], append(out, token{s: "meta("}))
		return append(out, token{s: ")"})
	case model.TypeMap:
		out = n.norm(ty.Key[t], append(out, token{s: "map["}))
		return n.norm(ty.Elem[t], append(out, token{s: "]"}))
	case model.TypeFunc:
		return n.fn(t, out)
	case model.TypeParam:
		name := n.symOnly(ty.Sym[t])
		if i, ok := n.own[name]; ok {
			return append(out, token{s: fmt.Sprintf("T%d", i)})
		}
		if i, ok := n.owner[name]; ok {
			return append(out, token{s: fmt.Sprintf("R%d", i)})
		}
		return append(out, token{s: "T:" + name}) // a type parameter of no declaration the rows place: named, never merged
	case model.TypeUnresolved:
		n.miss(model.ReasonMissingType)
		return append(out, token{s: "?"})
	case model.TypeInterface:
		if ty.Members[t].N == 0 {
			return append(out, token{s: "any"})
		}
	case model.TypeInvalid, model.TypeStruct, model.TypeTuple, model.TypeUnion, model.TypeIntersection, model.TypeLiteral,
		model.TypeMemberType, model.TypeVariant:
	}
	if n.unresolvedIn(t, 0) {
		n.miss(model.ReasonMissingType)
	}
	return append(out, token{s: n.key(t)})
}

// fn is a function type's form: its parameters (the last variadic one marked) and its results, each normalised.
func (n *normer) fn(t model.TypeIx, out slot) slot {
	ty, m := &n.f.Types, &n.f.TypeMembers
	sp := ty.Members[t]
	var params, results []model.TypeIx
	for i := sp.Off; i < sp.Off+sp.N && int(i) < len(m.Kind); i++ {
		if m.Kind[i] == model.MemberParam {
			params = append(params, m.Type[i])
		}
		if m.Kind[i] == model.MemberResult {
			results = append(results, m.Type[i])
		}
	}
	out = append(out, token{s: "func("})
	for i, p := range params {
		if i > 0 {
			out = append(out, token{s: ","})
		}
		if i == len(params)-1 && ty.Flags[t]&model.TypeVariadic != 0 {
			out = append(out, token{s: "..."})
		}
		out = n.norm(p, out)
	}
	out = append(out, token{s: ")("})
	for i, r := range results {
		if i > 0 {
			out = append(out, token{s: ","})
		}
		out = n.norm(r, out)
	}
	return append(out, token{s: ")"})
}

// unresolvedIn reports whether type t holds a type that could not be established, anywhere below it.
func (n *normer) unresolvedIn(t model.TypeIx, depth int) bool {
	ty, m := &n.f.Types, &n.f.TypeMembers
	if t == model.NoType || int(t) >= len(ty.Kind) {
		return t != model.NoType
	}
	if ty.Kind[t] == model.TypeUnresolved {
		return true
	}
	if ty.Kind[t] == model.TypeNamed || depth > len(ty.Kind) {
		return false // a named type is its symbol; a cycle through rows of one table is no deeper than the table
	}
	for _, s := range []model.TypeIx{ty.Elem[t], ty.Key[t]} {
		if n.unresolvedIn(s, depth+1) {
			return true
		}
	}
	sp := ty.Members[t]
	for i := sp.Off; i < sp.Off+sp.N && int(i) < len(m.Kind); i++ {
		if n.unresolvedIn(m.Type[i], depth+1) {
			return true
		}
	}
	return false
}

// resultKind is a result slot's kind (§1.4): error, nilable (a pointer, slice, map, channel, function or interface;
// a named type whose values may be nil), value; "" for a void result, which is no slot.
func (n *normer) resultKind(t model.TypeIx) string {
	ty := &n.f.Types
	if t == model.NoType {
		n.st.untyped = true
		return "*"
	}
	if int(t) >= len(ty.Kind) || n.unresolvedIn(t, 0) {
		n.miss(model.ReasonMissingType)
		return "?"
	}
	if k := ty.Kind[t]; k == model.TypeNamed || k == model.TypeInstance {
		if a, row, ok := n.alias(t); ok {
			kind := a.resultKind(row)
			delete(n.st.seen, aliasAt{a.f, row})
			return kind
		}
	}
	switch {
	case ty.Flags[t]&model.TypeError != 0:
		return "error"
	case ty.Kind[t] == model.TypeBasic && ty.Basic[t] == model.BasicVoid:
		return ""
	}
	switch ty.Kind[t] {
	case model.TypePointer, model.TypeSlice, model.TypeMap, model.TypeChan, model.TypeFunc, model.TypeInterface:
		return "nilable"
	case model.TypeNamed, model.TypeInstance:
		if ty.Flags[t]&model.TypeNoNil == 0 {
			return "nilable"
		}
	case model.TypeInvalid, model.TypeBasic, model.TypeArray, model.TypeStruct, model.TypeTuple, model.TypeParam, model.TypeUnresolved,
		model.TypeUnion, model.TypeIntersection, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	}
	return "value"
}

// awaited is the type an async callable's declared result settles to: the first type argument of its instance (the
// language's computation type); the declared type itself when it is no instance.
func (n *normer) awaited(t model.TypeIx) model.TypeIx {
	ty, m := &n.f.Types, &n.f.TypeMembers
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeInstance {
		return t
	}
	sp := ty.Members[t]
	for i := sp.Off; i < sp.Off+sp.N && int(i) < len(m.Kind); i++ {
		if m.Kind[i] == model.MemberTypeArg {
			return m.Type[i]
		}
	}
	return t
}

// receiver is a receiver type's identity (through a pointer and a type's meta object) and its type arguments'
// parameter names in order (a generic receiver's), or ok false when it names no type.
func (n *normer) receiver(t model.TypeIx) (id string, params []string, ok bool) {
	ty, m := &n.f.Types, &n.f.TypeMembers
	for t != model.NoType && int(t) < len(ty.Kind) && (ty.Kind[t] == model.TypePointer || ty.Kind[t] == model.TypeMeta) {
		t = ty.Elem[t]
	}
	if t == model.NoType || int(t) >= len(ty.Kind) {
		return "", nil, false
	}
	if k := ty.Kind[t]; k != model.TypeNamed && k != model.TypeInstance {
		return "", nil, false
	}
	if ty.Kind[t] == model.TypeInstance {
		sp := ty.Members[t]
		for i := sp.Off; i < sp.Off+sp.N && int(i) < len(m.Kind); i++ {
			if a := m.Type[i]; m.Kind[i] == model.MemberTypeArg && int(a) < len(ty.Kind) && ty.Kind[a] == model.TypeParam {
				params = append(params, n.symOnly(ty.Sym[a]))
			} else {
				params = append(params, "")
			}
		}
	}
	id = n.sym(ty.Sym[t])
	return id, params, id != ""
}
