package rust

import (
	"fmt"
	"strconv"
)

// Derives (R15). The std derives expand as rustc's builtin derives write them (rustc 1.99.1 -Zunpretty=expanded):
// an impl of the trait per derive, each type parameter bounded by the trait, with the bodies the compiler writes
// (clone each field, debug each field through the Formatter, compare and hash field by field, the discriminant
// first for an enum). A third-party derive cannot run: for the catalogue's derive macros the impls
// they produce are stated as declarations (derive_table.go); an unknown derive stays hidden.

// derived is a struct, enum or union read from its tokens for a derive.
type derived struct {
	kind     string // struct, enum, union
	name     string
	params   []genParam
	where    string
	shape    fieldShape // a struct's or union's fields
	variants []variant
	discr    string // an enum's discriminant type
}

// genParam is one generic parameter: its kind (lifetime, type, const), name, written bounds and, for a const, type.
type genParam struct {
	kind, name, bounds, ty string
}

// fieldShape is how a struct or variant holds its fields.
type fieldShape struct {
	form   string // named, tuple, unit
	fields []field
}

// field is one field: its name (a tuple field's index), type and outer attributes (each the token trees inside its
// #[…], in source order: a third-party derive reads its own helper attributes there).
type field struct {
	name, ty string
	attrs    [][]tt
}

// outerAttrs are the outer attributes leading ts: the token trees inside each #[…].
func outerAttrs(ts []tt) [][]tt {
	var out [][]tt
	for len(ts) >= 2 && ts[0].text == "#" && ts[1].kind == tkGroup {
		out, ts = append(out, ts[1].kids), ts[2:]
	}
	return out
}

type variant struct {
	name  string
	shape fieldShape
	dflt  bool // #[default]
}

// readDerived reads a struct, enum or union item from its token trees (outer attributes not included).
func readDerived(ts []tt) (*derived, error) {
	i := 0
	if i < len(ts) && ts[i].text == "pub" {
		i++
		if i < len(ts) && ts[i].kind == tkGroup && ts[i].text == "(" {
			i++
		}
	}
	if i+1 >= len(ts) {
		return nil, fmt.Errorf("an item too short to derive for")
	}
	d := &derived{kind: ts[i].text, name: ts[i+1].text}
	i += 2
	if i < len(ts) && ts[i].text == "<" {
		end, ps := genericParams(ts, i)
		d.params, i = ps, end
	}
	readWhere := func() {
		if i < len(ts) && ts[i].text == "where" {
			j := i + 1
			for j < len(ts) && (ts[j].kind != tkGroup || ts[j].text != "{") && ts[j].text != ";" {
				j++
			}
			d.where = render(ts[i+1 : j])
			i = j
		}
	}
	readWhere()
	switch {
	case d.kind == "enum":
		if i >= len(ts) || ts[i].kind != tkGroup {
			return nil, fmt.Errorf("an enum without its variants")
		}
		for _, part := range splitAngles(ts[i].kids) {
			if v := readVariant(part); v != nil {
				d.variants = append(d.variants, *v)
			}
		}
	case i < len(ts) && ts[i].kind == tkGroup:
		d.shape = shapeOf(ts[i])
		i++
		readWhere()
	default:
		d.shape = fieldShape{form: "unit"}
	}
	return d, nil
}

// genericParams reads `< … >` from ts[i] (the `<`): the params and the index after the closing `>`.
func genericParams(ts []tt, i int) (int, []genParam) {
	depth, j := 0, i
	for ; j < len(ts); j++ {
		switch ts[j].text {
		case "<":
			depth++
		case ">":
			depth--
		case ">>":
			depth -= 2
		}
		if depth <= 0 {
			break
		}
	}
	var out []genParam
	for _, part := range splitAngles(ts[i+1 : j]) {
		part, _ = stripAttrs(part) // #[unstable(…)] A: Allocator
		if len(part) == 0 {
			continue
		}
		var p genParam
		switch {
		case part[0].kind == tkLifetime:
			p.kind, p.name = "lifetime", part[0].text
			if len(part) > 2 && part[1].text == ":" {
				p.bounds = render(part[2:])
			}
		case part[0].text == "const" && len(part) >= 4:
			p.kind, p.name = "const", part[1].text
			k := 3
			for k < len(part) && part[k].text != "=" {
				k++
			}
			p.ty = render(part[3:k])
		default:
			p.kind, p.name = "type", part[0].text
			k := 1
			if k < len(part) && part[k].text == ":" {
				e := k + 1
				for e < len(part) && part[e].text != "=" {
					e++
				}
				p.bounds = render(part[k+1 : e])
			}
		}
		out = append(out, p)
	}
	return j + 1, out
}

// splitAngles splits tokens at commas outside `<…>` (groups are single trees already).
func splitAngles(ts []tt) [][]tt {
	var out [][]tt
	depth, start := 0, 0
	for i, t := range ts {
		switch t.text {
		case "<":
			depth++
		case ">":
			depth--
		case ">>":
			depth -= 2
		case ",":
			if depth == 0 {
				out = append(out, ts[start:i])
				start = i + 1
			}
		}
	}
	return append(out, ts[start:])
}

// stripAttrs drops leading outer attributes and a visibility, reporting #[default].
func stripAttrs(ts []tt) ([]tt, bool) {
	dflt := false
	for len(ts) >= 2 && ts[0].text == "#" && ts[1].kind == tkGroup {
		if len(ts[1].kids) == 1 && ts[1].kids[0].text == "default" {
			dflt = true
		}
		ts = ts[2:]
	}
	if len(ts) > 0 && ts[0].text == "pub" {
		ts = ts[1:]
		if len(ts) > 0 && ts[0].kind == tkGroup && ts[0].text == "(" {
			ts = ts[1:]
		}
	}
	return ts, dflt
}

// shapeOf reads a field group: `{ a: T, … }` named, `( T, … )` tuple.
func shapeOf(g tt) fieldShape {
	s := fieldShape{form: "named"}
	if g.text == "(" {
		s.form = "tuple"
	}
	for k, part := range splitAngles(g.kids) {
		attrs := outerAttrs(part)
		part, _ = stripAttrs(part)
		if len(part) == 0 {
			continue
		}
		if s.form == "tuple" {
			s.fields = append(s.fields, field{name: strconv.Itoa(k), ty: render(part), attrs: attrs})
			continue
		}
		if len(part) > 2 && part[1].text == ":" {
			s.fields = append(s.fields, field{name: part[0].text, ty: render(part[2:]), attrs: attrs})
		}
	}
	return s
}

// readVariant reads one enum variant.
func readVariant(ts []tt) *variant {
	ts, dflt := stripAttrs(ts)
	if len(ts) == 0 {
		return nil
	}
	v := &variant{name: ts[0].text, dflt: dflt, shape: fieldShape{form: "unit"}}
	if len(ts) > 1 && ts[1].kind == tkGroup {
		v.shape = shapeOf(ts[1]) // a discriminant (`= expr`) after it is no field
	}
	return v
}
