package store

import (
	"bytes"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// NamedFormat is the first format whose generations state their names (a SecNames section in the manifest): every
// table set's columns and scalars by name with their stored shape, and every enum's and bit set's value names. A
// reader binds what it reads by those names, so it reads a generation written by another layout or model.
const NamedFormat = 126

// storedField is one integer or byte-array field of a stored element or scalar.
type storedField struct {
	path      string // dotted field path inside an element struct; "" when the element is the field
	off, size uint64 // where it is in the element, and its bytes
	enum      string // the model enum or bit set it holds; "" for none
}

// storedLeaf is one column or scalar of a stored table set.
type storedLeaf struct {
	name   string // dotted field path from the table set
	col    bool
	size   uint64 // bytes of one element (a column) or of the field (a scalar)
	fields []storedField
}

// storedEnum is the value names of one enum (indexed by value) or bit set (indexed by bit position, "" for a bit
// the set does not define).
type storedEnum struct {
	bits  bool
	names []string
}

// Names is what a generation states about its stored layout: the leaves of every table set in stored order, and the
// value names of every enum.
type Names struct {
	sets  map[string][]storedLeaf
	enums map[string]storedEnum
	binds sync.Map // reflect.Type → *binding
}

// enumTypes names the model's enums and bit sets by their Go type.
var enumTypes = func() map[reflect.Type]string {
	out := map[reflect.Type]string{}
	for _, e := range model.Enums() {
		out[reflect.TypeOf(e.Zero)] = e.Name
	}
	return out
}()

// shapeOf lists the fields of element or scalar type t: itself when it is an integer or an array (an array is one
// field of opaque bytes), its fields flattened when it is a struct.
func shapeOf(t reflect.Type) []storedField {
	if t.Kind() != reflect.Struct {
		return []storedField{{size: uint64(t.Size()), enum: enumTypes[t]}}
	}
	var out []storedField
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		for _, s := range shapeOf(f.Type) {
			s.path = strings.TrimSuffix(f.Name+"."+s.path, ".")
			s.off += uint64(f.Offset)
			out = append(out, s)
		}
	}
	return out
}

// leavesOf describes plan p's leaves as they are stored.
func leavesOf(p *plan) []storedLeaf {
	out := make([]storedLeaf, len(p.leaves))
	for i, l := range p.leaves {
		out[i] = storedLeaf{name: l.name, col: l.col, size: uint64(l.typ.Size()), fields: shapeOf(l.typ)}
	}
	return out
}

// plain reports whether the leaf is one field of its whole size holding no enum: what its line leaves unsaid.
func (l *storedLeaf) plain() bool {
	return len(l.fields) == 1 && l.fields[0] == storedField{size: l.size}
}

// line is the leaf's line of a names section, its name written without the table set's name before it.
func (l *storedLeaf) line(set string) string {
	kind := "s"
	if l.col {
		kind = "c"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s %d", kind, strings.TrimPrefix(l.name, set+"."), l.size)
	if l.plain() {
		return sb.String()
	}
	for _, f := range l.fields {
		fmt.Fprintf(&sb, " %s:%d:%d:%s", f.path, f.off, f.size, f.enum)
	}
	return sb.String()
}

// namesText is the names of the given table-set types and of every enum their leaves hold or a Sub column may hold,
// as a SecNames section holds them: one line per set ("set <type> <its name, which starts every leaf's>"), leaf ("c|s <name> <bytes>", then for a leaf
// that is not one plain integer or byte array its fields "<path>:<offset>:<bytes>:<enum>"), enum ("enum <type>
// <names by value>") and bit set ("bits <type> <names by bit>", "-" for an undefined bit).
func namesText(types ...reflect.Type) ([]byte, error) {
	var sb strings.Builder
	sb.WriteString("names 1\n")
	held := map[string]bool{}
	for _, v := range model.SubEnumValues() {
		held[v.String()] = true
	}
	for _, t := range types {
		p, err := planOf(t)
		if err != nil {
			return nil, err
		}
		sb.WriteString("set " + t.String() + " " + t.Name() + "\n")
		for _, l := range leavesOf(p) {
			sb.WriteString(l.line(t.Name()) + "\n")
			for _, f := range l.fields {
				held[f.enum] = true
			}
		}
	}
	for _, e := range model.Enums() {
		if !held[e.Name] {
			continue
		}
		kind := "enum"
		if e.Bits {
			kind = "bits"
		}
		sb.WriteString(kind + " " + e.Name)
		for _, n := range e.Names {
			if n == "" {
				n = "-"
			}
			sb.WriteString(" " + n)
		}
		sb.WriteString("\n")
	}
	return []byte(sb.String()), nil
}

// ownNames is this code's names section: what it writes into every manifest, and what a stored section equal to it
// needs no binding for.
var ownNames = mustNames()

func mustNames() []byte {
	b, err := namesText(storedSets...)
	if err != nil {
		panic(fmt.Sprintf("store: a stored type has no valid layout: %v", err))
	}
	return b
}

// parseNames reads a names section. Names equal to this code's own are nil: nothing needs binding.
func parseNames(b []byte) (*Names, error) {
	if bytes.Equal(b, ownNames) {
		return nil, nil
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if lines[0] != "names 1" {
		return nil, corrupt("names section starts with %q", lines[0])
	}
	n := &Names{sets: map[string][]storedLeaf{}, enums: map[string]storedEnum{}}
	set, prefix := "", ""
	for _, line := range lines[1:] {
		f := strings.Split(line, " ")
		if len(f) < 2 {
			return nil, corrupt("names line %q", line)
		}
		switch f[0] {
		case "set":
			if len(f) != 3 {
				return nil, corrupt("names line %q", line)
			}
			set, prefix = f[1], f[2]
			n.sets[set] = nil
		case "enum", "bits":
			e := storedEnum{bits: f[0] == "bits", names: f[2:]}
			for i, x := range e.names {
				if x == "-" {
					e.names[i] = ""
				}
			}
			n.enums[f[1]] = e
		case "c", "s":
			l, err := parseLeaf(prefix, f)
			if err != nil || set == "" {
				return nil, corrupt("names line %q", line)
			}
			n.sets[set] = append(n.sets[set], l)
		default:
			return nil, corrupt("names line %q", line)
		}
	}
	return n, nil
}

func parseLeaf(prefix string, f []string) (storedLeaf, error) {
	l := storedLeaf{name: prefix + "." + f[1], col: f[0] == "c"}
	if len(f) < 3 {
		return l, corrupt("leaf without its bytes")
	}
	var err error
	if l.size, err = strconv.ParseUint(f[2], 10, 32); err != nil || l.size == 0 {
		return l, corrupt("leaf of %q bytes", f[2])
	}
	if len(f) == 3 {
		l.fields = []storedField{{size: l.size}}
	}
	for _, s := range f[3:] {
		p := strings.Split(s, ":")
		if len(p) != 4 {
			return l, corrupt("field %q", s)
		}
		sf := storedField{path: p[0], enum: p[3]}
		if sf.off, err = strconv.ParseUint(p[1], 10, 32); err != nil {
			return l, err
		}
		if sf.size, err = strconv.ParseUint(p[2], 10, 32); err != nil {
			return l, err
		}
		if sf.size == 0 || sf.off+sf.size > l.size {
			return l, corrupt("field %q runs past its %d bytes", s, l.size)
		}
		l.fields = append(l.fields, sf)
	}
	return l, nil
}
