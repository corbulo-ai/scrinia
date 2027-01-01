package cfamily

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// records are the program's record declarations by qualified name, with the translation units that read each. One
// name may have several: a C type has no linkage, so two translation units may each define their own struct of one
// name (a vendored copy of a header, a file keeping an older layout), and so may two functions of one file.
type records struct {
	byName map[string][]*Decl
	readBy map[*Decl][]int32 // per record, the translation units that read it (unitNo), in the order read
	unitNo map[string]int32
}

func newRecords() *records {
	return &records{byName: map[string][]*Decl{}, readBy: map[*Decl][]int32{}, unitNo: map[string]int32{}}
}

// read notes that translation unit unit read record declaration d (any other declaration is ignored).
func (r *records) read(unit string, d *Decl) {
	if d.Decl != "Record" {
		return
	}
	no, ok := r.unitNo[unit]
	if !ok {
		no = int32(len(r.unitNo))
		r.unitNo[unit] = no
	}
	if _, known := r.readBy[d]; !known {
		r.byName[d.Self.Q] = append(r.byName[d.Self.Q], d)
	}
	r.readBy[d] = append(r.readBy[d], no)
}

// replace puts d, another reading of record declaration was, in its place: it is read by the units that read was.
func (r *records) replace(was, d *Decl) {
	units, ok := r.readBy[was]
	if !ok {
		return
	}
	delete(r.readBy, was)
	r.readBy[d] = units
	ds := r.byName[was.Self.Q]
	ds[slices.Index(ds, was)] = d
}

// of is the record named q as translation unit unit read it: the one declaration of that name, or, where several
// declare it, the one that unit read. It is nil for a name the repository does not declare, and for one the unit
// read several declarations of or none: which record the name means there is not known.
func (r *records) of(q, unit string) *Decl {
	ds := r.byName[q]
	if len(ds) < 2 {
		if len(ds) == 0 {
			return nil
		}
		return ds[0]
	}
	no, ok := r.unitNo[unit]
	if !ok {
		return nil
	}
	var found *Decl
	for _, d := range ds {
		if slices.Contains(r.readBy[d], no) {
			if found != nil {
				return nil
			}
			found = d
		}
	}
	return found
}

// name names every record: its qualified name, or, where declarations in several files share that name, the name
// with its file (DefinedIn). Each such declaration is a type of its own: a C type has no linkage, and a repository
// holding several programs may give each its own class of one name. Under one name their members shared one
// declaration key, and the links of one member's body were read against the other's.
func (r *records) name() {
	for q, ds := range r.byName {
		shared := false
		for _, d := range ds[1:] {
			shared = shared || d.File != ds[0].File
		}
		for _, d := range ds {
			if d.TypeName = q; shared {
				d.TypeName = DefinedIn(q, d.File)
			}
		}
	}
}

// RecordName is the name record q is declared under as the declaration being translated reads it (records.name);
// q itself for a record the repository does not declare, or one the unit read several declarations of or none.
func (c *Ctx) RecordName(q string) string {
	if d := c.record(q); d != nil {
		return d.TypeName
	}
	return q
}

// record is the record declaration named q where the declaration being translated was read (records.of).
func (c *Ctx) record(q string) *Decl { return c.records.of(q, c.unit) }

// Fresh is a new object of record type t with no initialiser (ctree.ExprRecord of no field): a local's storage
// before its constructor runs, or that a C declaration leaves unset. The records and arrays it holds are inside it.
func (c *Ctx) Fresh(t *Type, at ctree.Site) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprRecord, Site: at, Type: c.Type(t)}
}

// InitList is an initialiser list: an aggregate's (RecordInit), an array's (its elements in order), or one clang
// did not check, which has no type (inside a template, a list whose type or values depend on the template's
// parameters: what it initialises is fixed only by an instantiation). The last is a value of a type not established,
// its values still evaluated.
func (c *Ctx) InitList(n *Node) *ctree.Expr {
	switch {
	case IsRecord(n.T):
		return c.RecordInit(n)
	case n.T != nil && n.T.Builtin == "void":
		return c.NotModeled(n, 0, model.ReasonMissingType)
	}
	return &ctree.Expr{Kind: ctree.ExprCollection, Site: Site(n), Type: c.Type(n.T), Args: c.Exprs(n.N)}
}

// RecordInit is an initialiser list of record type t (ctree.ExprRecord), as clang's checked form lists it: one
// initialiser per base class in declaration order (n.Bases of them, [dcl.init.aggr]), then one per named field in
// declaration order (every field, an implicit value for the ones the source omits; inner braces the source leaves
// out are there). A union's one initialiser is its storage's. A base's initialiser is part of the same object
// (basePart).
func (c *Ctx) RecordInit(n *Node) *ctree.Expr {
	at := Site(n)
	d := c.record(n.T.Record)
	if d == nil {
		return c.NotModeled(n, 0, model.ReasonMissingType)
	}
	if c.unchecked > 0 {
		// inside a value clang recovered around (the record has a member or base it could not read): the list is as
		// written, never checked against the record, so which member each value sets is not known
		return c.Gap(n)
	}
	e := &ctree.Expr{Kind: ctree.ExprRecord, Site: at, Type: c.Type(n.T)}
	if d.Union {
		if len(n.N) == 1 && len(d.Fields) > 0 {
			e.Fields, e.Args = []ctree.Sym{c.fieldSym(d, d.Fields[0])}, []*ctree.Expr{c.Value(n.N[0])}
		}
		return e
	}
	var named []Field
	for _, f := range d.Fields {
		if f.Name != "" {
			named = append(named, f)
		}
	}
	if (d.Unread > 0 || d.Varied) && len(named) != len(n.N)-n.Bases {
		// this unit read other members of the record than the one that read most of it: which each value sets is not known
		return c.NotModeled(n, 0, model.ReasonMissingDependency)
	}
	if n.Bases < 0 || n.Bases > len(n.N) || len(named) != len(n.N)-n.Bases {
		c.Fail("initialiser list of %s at %d: %d values for %d bases and %d fields", n.T.Record, n.S, len(n.N), n.Bases, len(named))
		return c.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	var built []*ctree.Expr // the bases a constructor builds, and the ones no rule reads
	for _, b := range n.N[:n.Bases] {
		if part := c.basePart(e, b); part != nil {
			built = append(built, part)
		}
	}
	for i, f := range named {
		e.Fields = append(e.Fields, c.fieldSym(d, f))
		e.Args = append(e.Args, c.Value(n.N[n.Bases+i]))
	}
	// clang's checked list has a value for every named field; with no base and no unnamed member (an anonymous
	// struct or union, an unnamed bit-field) those are all the record's cells
	e.AllSet = n.Bases == 0 && len(named) == len(d.Fields)
	if len(built) == 0 {
		return e
	}
	return &ctree.Expr{Kind: ctree.ExprExt, Site: at, Type: e.Type, X: e, Args: built, Ext: withBases{}}
}

// basePart adds the initialiser b of one base-class subobject to the aggregate's object e. A base is part of the
// object, its members the object's own, so a base that is itself an aggregate has its fields set with e's (and
// only what its own bases leave is returned). A base built by a constructor the repository declares is that
// constructor run on the object: the call is returned, with no receiver yet (withBases gives it the object). Any
// other base (a library class, a closure type an aggregate of lambdas derives from) is returned as a not-modelled
// value over its initialiser: the initialiser is evaluated, the members it gives the object are not known.
func (c *Ctx) basePart(e *ctree.Expr, b *Node) *ctree.Expr {
	if b == nil {
		return nil
	}
	x := c.Expr(b)
	switch {
	case x.Kind == ctree.ExprRecord:
		e.Fields, e.Args = append(e.Fields, x.Fields...), append(e.Args, x.Args...)
		return nil
	case x.Kind == ctree.ExprExt && x.Ext == withBases{}:
		e.Fields, e.Args = append(e.Fields, x.X.Fields...), append(e.Args, x.X.Args...)
		return &ctree.Expr{Kind: ctree.ExprExt, Site: x.Site, Type: x.Type, Args: x.Args, Ext: withBases{}}
	case x.Kind == ctree.ExprConstruct && x.Sym.Kind == ctree.SymMethod && IsRecord(b.T):
		return &ctree.Expr{Kind: ctree.ExprCall, Site: x.Site, Row: x.Row, Type: ctree.Void(), Static: true, Sym: x.Sym, Args: x.Args}
	}
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: x.Site, Row: c.RowNo(b.C), Reason: model.ReasonUnsupportedConstruct, Type: x.Type,
		Args: []*ctree.Expr{x}}
}

// withBases is an aggregate (X, an ExprRecord) with the base-class subobjects its fields do not state (Args, as
// basePart returns them): a constructor call runs on the aggregate's object, a not-modelled value is evaluated,
// and a node of this kind without X holds the parts of a base's own bases, run on the same object.
type withBases struct{}

// Lower builds the aggregate through a pointer, as C++ initialises it: in the place e.Target points to (its value
// that pointer), else allocated; the bases' parts run on it in order, then its fields are set. An allocated one's
// value is the object built (loaded).
func (w withBases) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	ops := l.Ops()
	if e.Target != nil {
		p := l.Expr(e.Target)
		w.run(l, e, p)
		l.SetFields(e.X, p)
		return p
	}
	p := ops.ConstructObject(l.Head(&ctree.Expr{Site: e.Site, Type: ctree.PointerTo(e.Type)}), model.ObjectNew)
	w.run(l, e, p)
	l.SetFields(e.X, p)
	return ops.Load(l.Head(e), p)
}

// Into builds e in the place target points to when e is an initialisation the language runs in place (a
// constructor the repository or a library declares, an aggregate's initialiser): e's Target is set and true is
// returned. Any other value (a call's result, a copy) is stored whole: false.
func Into(e, target *ctree.Expr) bool {
	switch {
	case e.Kind == ctree.ExprConstruct && !e.Heap && e.Sym.Kind != ctree.SymInvalid, e.Kind == ctree.ExprRecord,
		e.Kind == ctree.ExprExt && e.Ext == withBases{}:
		e.Target = target
		return true
	}
	return false
}

func (w withBases) run(l ctree.Lowerer, e *ctree.Expr, obj model.ValIx) {
	for _, a := range e.Args {
		switch {
		case a.Kind == ctree.ExprCall:
			args := make([]model.ValIx, 0, len(a.Args))
			for _, v := range a.Args {
				args = append(args, l.Expr(v))
			}
			l.CallMethod(a, a.Sym, obj, args...)
		case a.Kind == ctree.ExprExt && a.Ext == withBases{}:
			w.run(l, a, obj)
		default:
			l.Expr(a)
		}
	}
}

// fieldSym names field f of record d.
func (c *Ctx) fieldSym(d *Decl, f Field) ctree.Sym {
	return ctree.Sym{Kind: ctree.SymField, Name: f.Name, Owner: d.TypeName}
}

// namedType is an enumeration (its constants and their values) or a typedef (the type it names) as a declared type.
func (c *Ctx) namedType(d *Decl) (*ctree.Type, error) {
	name := d.Self.Q // an anonymous one is named by its position (the emitter's recordName)
	t := &ctree.Type{Name: name, Site: ctree.Site{Start: d.S, End: d.E}}
	if d.Decl == "Typedef" {
		t.Kind, t.Aliased = model.TypeDeclAlias, c.declared(d.Aliased, d.Invalid)
		if d.ArmsDiffer { // the file's arms name different types by it (program.alternatives)
			t.Aliased = ctree.Unknown(model.ReasonBuildModeDependent)
		}
		return t, nil
	}
	t.Kind = model.TypeDeclEnum
	for _, k := range d.Constants {
		if k.Unknown {
			// clang's stand-in is no value the source gives: the enumerator is left out and the declaration is
			// open there (a reader sees the enumeration's members incomplete, never a wrong value)
			c.opaque = append(c.opaque, ctree.FileOpaque{Site: ctree.Site{Start: k.S, End: k.E}, Row: RowEnumUnknown,
				Reason: model.ReasonTypeCheckError, Open: model.LayerDecl | model.LayerValue})
			continue
		}
		v, err := strconv.ParseInt(k.V, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: enumerator %s of %s: value %q: %w", d.File, k.Name, name, k.V, err)
		}
		t.Variants = append(t.Variants, ctree.Variant{Name: k.Name, Value: v, Site: ctree.Site{Start: k.S, End: k.E}})
	}
	return t, nil
}

// declareNamed declares enumeration or typedef d in file f (namedType).
func (c *Ctx) declareNamed(f *ctree.File, d *Decl) error {
	t, err := c.namedType(d)
	if err != nil {
		return err
	}
	f.Types = append(f.Types, t)
	return nil
}
