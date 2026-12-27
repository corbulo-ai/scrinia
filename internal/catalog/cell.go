package catalog

import "strings"

// Cell is a cell of a library type whose content is not an exported field (a concurrent map's keys and values, a
// pool's items, an atomic box's value): the catalogue declares its key with the type's rules, and a rule names it as
// the Field of an endpoint below the receiver. A store rule and a load rule naming one cell are a write and a read
// of the same cell of the same object.
type Cell struct {
	Name    string // the key's text: "<package>.<Type>#<cell>"
	Element bool   // one of many under the object (a key, a value, an item): a store never replaces what a load may see
	Source  string // where the library keeps it (file:line)
	// Field, when set, says the cell is a real exported field of a library type (container/list.Element.Value): its
	// key is the field's declaration key, so the repository's own reads and writes of the field are the same cell.
	Field *FieldRef
	// Rejection says the cell holds the rejection reason of a value of its type (a promise's: PartRejected): every
	// rule's endpoint naming the rejection of a position, one level deep, names this cell below it
	// (RejectionsAsCell), and an await of a value of the type reads it and raises it where the await raises (derive
	// across's caught). At most one cell of the catalogue says so.
	Rejection bool `json:",omitempty"`
}

// Owner is the package and type a cell's name "<package>.<Type>#<cell>" names (ValidCellName).
func (c Cell) Owner() (pkg, typ string) {
	owner, _, _ := strings.Cut(c.Name, "#")
	i := strings.LastIndex(owner, ".")
	if i < 0 {
		return "", owner
	}
	return owner[:i], owner[i+1:]
}

// rejectionCell is endpoint e as the rejection cell named cell when e names the rejection reason of a position one
// level deep (Part PartRejected, no inner part, no field path, not below it); ok false otherwise.
func rejectionCell(e Endpoint, cell string) (Endpoint, bool) {
	if e.Part != PartRejected || e.Inner != PartWhole || e.Field != "" || e.Below {
		return e, false
	}
	e.Part = PartWhole
	return CellOf(e, cell), true
}

// RejectionsAsCell is summary s with every rejection reason of a position one level deep — a value relation's ends,
// a write's, an external value's target, a value a callback is passed (then passed as what lies below its input:
// PassBelow), where a callback's result or rejection goes — named as the rejection cell cell below that position
// (Cell.Rejection); s itself when it names none. A rejection below another part (the rejections of an iterable's
// promises) stays a part, which no row holds.
func RejectionsAsCell(s *Summary, cell string) *Summary {
	out := *s
	changed := false
	conv := func(e *Endpoint) {
		if x, ok := rejectionCell(*e, cell); ok {
			*e, changed = x, true
		}
	}
	out.Flows = append([]Flow(nil), s.Flows...)
	for i := range out.Flows {
		conv(&out.Flows[i].From)
		conv(&out.Flows[i].To)
	}
	out.Writes = append([]Endpoint(nil), s.Writes...)
	for i := range out.Writes {
		conv(&out.Writes[i])
	}
	out.Externals = append([]External(nil), s.Externals...)
	for i := range out.Externals {
		conv(&out.Externals[i].To)
	}
	pass := func(p *Passed) {
		if p.Into != nil {
			x := *p.Into
			conv(&x)
			p.Into = &x
		}
		if p.From == nil {
			return
		}
		if x, ok := rejectionCell(*p.From, cell); ok {
			p.From, p.Kind, changed = &x, PassBelow, true
		}
	}
	out.Callbacks = append([]Callback(nil), s.Callbacks...)
	for i := range out.Callbacks {
		cb := &out.Callbacks[i]
		cb.Params = append([]Passed(nil), cb.Params...)
		for j := range cb.Params {
			pass(&cb.Params[j])
		}
		if cb.This != nil {
			t := *cb.This
			pass(&t)
			cb.This = &t
		}
		cb.Results = append([]Returned(nil), cb.Results...)
		for j := range cb.Results {
			if r := cb.Results[j].To; r != nil {
				x := *r
				conv(&x)
				cb.Results[j].To = &x
			}
		}
		if cb.Rejects != nil {
			x := *cb.Rejects
			conv(&x)
			cb.Rejects = &x
		}
	}
	if !changed {
		return s
	}
	return &out
}

// FieldRef names a field of a library type.
type FieldRef struct{ Pkg, Type, Name string }

// CellOf is endpoint e's memory below it under the declared cell name.
func CellOf(e Endpoint, name string) Endpoint {
	e.Field, e.Below = name, true
	return e
}

// ValidCellName reports whether name has a cell's form, "<package>.<Type>#<cell>": one '#', a non-empty cell after
// it, and a package and type before it.
func ValidCellName(name string) bool {
	owner, cell, ok := strings.Cut(name, "#")
	if !ok || cell == "" || strings.Contains(cell, "#") {
		return false
	}
	i := strings.Index(owner, ".")
	return i > 0 && i < len(owner)-1
}

// Shared is a shared-object result contract (Result.Shared): tuple elements Elems of the result are each the
// result's interior object under the declared cell Cell.
type Shared struct {
	Elems []uint8
	Cell  string
}
