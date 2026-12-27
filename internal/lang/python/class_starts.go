package python

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Starts. What the attributes of a new object hold before its __init__ runs (class_values.go) is the same for every object
// of a class, so it is stated once, by a callable of the class (valuesName) that a call making an object runs on it: never
// again at each such call, which would make a program's operations grow with its objects made times their attributes. It
// calls its base's for what the two have in common, so that a hierarchy does not repeat its root's attributes either. What
// a default_factory of a dataclass returns is another value for each object: it is stated where the object is made.

// valuesName is that callable, which no source declares. No name of a program can be it.
const valuesName = "<values>"

// start is what attribute name (a field of class owner) of a new object holds: the value class from's body gives it, or
// (from nil) one no translation knows. open: it may also be another.
type start struct {
	name, owner string
	from        *class
	open        bool
}

// startsOf are the starts of a new object of class qn, in the order of its MRO and each class's fields. An attribute the
// __init__ sets before anything can read it (initSets) has none.
func (u *unit) startsOf(qn string) []start {
	if out, ok := u.starts[qn]; ok {
		return out
	}
	var out []start
	if !u.libraryClass(qn) { // a library module's class bodies are not read as statements
		out = u.readStarts(qn)
	}
	if u.starts == nil {
		u.starts = map[string][]start{}
	}
	u.starts[qn] = out
	return out
}

func (u *unit) readStarts(qn string) []start {
	var out []start
	data := map[string]dataField{}
	if c := u.dataInit(qn); c != nil {
		fields, _ := u.dataFields(c)
		for _, f := range fields {
			data[f.name] = f
		}
	}
	init := ""
	if owner, exact := u.method(qn, "__init__"); exact {
		init = owner
	}
	settled, members := u.settled(qn), u.enumeration(qn)
	seen := map[string]bool{}
	lin, _ := u.mro(qn)
	for _, k := range lin {
		for _, name := range k.fields {
			if seen[name] {
				continue
			}
			seen[name] = true
			f, isData := data[name]
			owner := u.fieldOwner(qn, name)
			if owner == "" || u.initSets(init, name) || f.initVar || f.factory != nil {
				continue
			}
			from, others := u.classValue(qn, name)
			switch {
			case others || from != nil && members:
				out = append(out, start{name: name, owner: owner, open: true})
			case from == nil, isData && f.value == nil: // field() with no default leaves the object without the attribute
			case isData: // the __init__ dataclass writes stores the default itself
				out = append(out, start{name: name, owner: owner, from: from, open: f.value != nil && f.value.C == "Call" && u.mayDescribe(from, name)})
			default:
				out = append(out, start{name: name, owner: owner, from: from, open: !settled || u.mayDescribe(from, name) || u.storedUnseen(qn, name, from, true)})
			}
		}
	}
	return out
}

// startBase is the base of class c whose starts c's own repeat most, with nothing c's have not got: c's then run it first
// and write the others. "" where there is none.
func (u *unit) startBase(c *class) string {
	own := map[string]start{}
	for _, s := range u.startsOf(c.qn) {
		own[s.name] = s
	}
	best, most := "", 0
	for _, b := range c.bases {
		if u.classes[b] == nil || b == c.qn {
			continue
		}
		same, fits := 0, true
		for _, s := range u.startsOf(b) {
			mine, ok := own[s.name]
			fits = fits && ok && mine.owner == s.owner
			if mine == s {
				same++
			}
		}
		if fits && same > most {
			best, most = b, same
		}
	}
	return best
}

// startsBy is the class whose callable gives a new object of class qn its starts: its own, or the base's where qn's are
// all that base's.
func (u *unit) startsBy(qn string) string {
	seen := map[string]bool{} // classes that name each other as bases, which no program can run
	for {
		c := u.classes[qn]
		if c == nil || seen[qn] {
			return qn
		}
		seen[qn] = true
		b := u.startBase(c)
		if b == "" || !slices.Equal(sortedStarts(u.startsOf(qn)), sortedStarts(u.startsOf(b))) {
			return qn
		}
		qn = b
	}
}

func sortedStarts(s []start) []start {
	return slices.SortedFunc(slices.Values(s), func(a, b start) int { return strings.Compare(a.name, b.name) })
}

// startMethod is the callable of class c, declared by statement s of module m, that sets what its new objects hold; nil when
// there is nothing to set, or a base's does it all.
func (u *unit) startMethod(m *module, c *class, s *Node) *ctree.Func {
	starts := u.startsOf(c.qn)
	if len(starts) == 0 || u.startsBy(c.qn) != c.qn {
		return nil
	}
	at := site(s)
	f := &ctree.Func{Name: valuesName, Owner: c.qn, Kind: model.CallableMethod, Instance: true, Exported: true, Synthetic: true, Result: ctree.Void(), Site: at,
		Body: &ctree.Stmt{Kind: ctree.StmtBlock, Site: at}}
	x := &fn{u: u, m: m, cls: c, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}, caughtNames: map[string]int{},
		local: map[string]binding{}, fnc: f}
	this := &ctree.Expr{Kind: ctree.ExprThis, Site: at, Type: ctree.PointerTo(ctree.Named(c.qn))}
	common := map[string]start{}
	if b := u.startBase(c); b != "" {
		f.Body.List = append(f.Body.List, startCall(at, u.startsBy(b), this))
		for _, s := range u.startsOf(b) {
			common[s.name] = s
		}
	}
	for _, s := range starts {
		if common[s.name] != s {
			f.Body.List = append(f.Body.List, setField(at, this, s.name, s.owner, x.startValue(at, s)))
		}
	}
	return f
}

// startValue is what start s gives, at at.
func (x *fn) startValue(at ctree.Site, s start) *ctree.Expr {
	open := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowUntypedAttr, Reason: model.ReasonMissingType, Type: unknownType()}
	if s.from == nil {
		return open
	}
	v := x.valueRef(at, s.from, s.name)
	if s.open {
		return x.either(at, v, open)
	}
	return v
}

// startsAt are the statements at at that give the object obj, new and of class qn, its starts: the call of the class's
// callable, and again the attributes this function also stores on a class. Such an attribute is read as the class has it
// then, not when the object is made.
func (x *fn) startsAt(at ctree.Site, qn string, obj func() *ctree.Expr) []*ctree.Stmt {
	starts := x.u.startsOf(qn)
	if len(starts) == 0 {
		return nil
	}
	out := []*ctree.Stmt{startCall(at, x.u.startsBy(qn), obj())}
	for _, s := range starts {
		if !s.open && x.storesOnClass(s.name) {
			s.open = true
			out = append(out, setField(at, obj(), s.name, s.owner, x.startValue(at, s)))
		}
	}
	return out
}

// startCall runs the callable of class qn that sets what new objects hold on obj.
func startCall(at ctree.Site, qn string, obj *ctree.Expr) *ctree.Stmt {
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: ctree.Void(),
		Sym: ctree.Sym{Kind: ctree.SymMethod, Name: valuesName, Owner: qn}, Recv: obj}}
}

// setField stores v in field name, declared by class owner, of obj.
func setField(at ctree.Site, obj *ctree.Expr, name, owner string, v *ctree.Expr) *ctree.Stmt {
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Y: v,
		Target: &ctree.Expr{Kind: ctree.ExprField, Site: at, X: obj, Sym: ctree.Sym{Kind: ctree.SymField, Name: name, Owner: owner}}}}
}

// started is construction e of an object of class qn, at n, with its starts: the object is made, given them, then the
// __init__ called on it.
func (x *fn) started(n *Node, qn string, e *ctree.Expr) *ctree.Expr {
	if len(x.u.startsOf(qn)) == 0 {
		return e
	}
	at := site(n)
	made := x.madeLocal(n, &ctree.Expr{Kind: ctree.ExprConstruct, Site: at, Type: e.Type, Heap: true})
	list := append([]*ctree.Stmt{made}, x.startsAt(at, qn, func() *ctree.Expr { return x.useTemp(made) })...)
	if e.Sym.Kind != ctree.SymInvalid {
		init := *e
		init.Heap, init.Target = false, x.useTemp(made)
		list = append(list, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &init})
	}
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: e.Type, X: x.useTemp(made), Stmt: &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, List: list}}
}
