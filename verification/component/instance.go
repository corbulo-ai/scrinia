package component

import (
	"slices"
	"strings"
)

// The names of instances: one is the lock of a program that has one, self the receiver of the function, unclear one that
// has no name here. One that begins with value is what an operation of the function gives. An instance in a field has the name of what it is a field of, field, and the name of that field.
const (
	one     = "one"
	self    = "self"
	unclear = "?"

	field = ">"
	// inside stands before the name of a field where the instance is a part of what it is a field of, and not what it refers to.
	inside = "&"
	value  = "value "

	// here is the receiver of the function whose names are used: they stay as they are.
	here = ""
)

// sameInstance says whether the two are known to be the same.
func sameInstance(a, b string) bool { return a == b && !strings.HasPrefix(a, unclear) }

// ofCaller says whether the caller of a function can know the instance by its name there.
func ofCaller(instance string) bool { return instance == one || strings.HasPrefix(instance, self) }

// outside gives the name that the caller has for what the function called names so.
func (s *site) outside(instance string) string { return s.rename(instance, here) }

// rename gives the name an instance of the function called has where the receiver of the caller is named receiver.
func (s *site) rename(instance, receiver string) string {
	if instance == one {
		return one
	}
	return onReceiver(instance, s.called(receiver))
}

// called is the receiver of the function that the site calls, where that of the caller is named receiver.
func (s *site) called(receiver string) string {
	switch {
	case !s.own:
		return onReceiver(s.receiver, receiver)
	case receiver == here:
		return self
	}
	return receiver
}

// onReceiver names an instance of a function by the name of its receiver. A name that a field is in twice is given up: a
// function that calls itself on a field of its receiver would make names without end.
func onReceiver(instance, receiver string) string {
	if instance == one || receiver == here {
		return instance
	}
	rest, isOf := strings.CutPrefix(instance, self)
	if !isOf || strings.HasPrefix(receiver, unclear) {
		return unclear
	}
	name := receiver + rest
	fields := strings.Split(name, field)
	slices.Sort(fields)
	if len(slices.Compact(slices.Clone(fields))) < len(fields) {
		return unclear
	}
	return name
}

// names names the values of a function as instances.
type names struct {
	in       string                // the function
	by       map[string]*operation // the operations that give a value, by their identity in the graph
	reads    map[string]*operation // those that go to a field or a variable, by the identity of the value
	values   map[string]bool       // the names given so far to values of the function
	settling *settling
}

func namesOf(f *function, s *settling) names {
	n := names{in: f.Name, values: map[string]bool{}, by: map[string]*operation{}, reads: map[string]*operation{}, settling: s}
	if f.Flow == nil {
		return n
	}
	for _, b := range f.Flow.Blocks.Rows {
		for i := range b.Ops {
			o := &b.Ops[i]
			n.by[o.ID] = o
			if identity := text(o.ValueIdentity); identity != "" && goes[o.Op] && n.reads[identity] == nil {
				n.reads[identity] = o
			}
		}
	}
	return n
}

const (
	readsField    = "FieldRead"
	addressField  = "AddrField"
	readsVariable = "GlobalRead"
	addressOf     = "AddrGlobal"
)

var goes = map[string]bool{readsField: true, addressField: true, readsVariable: true, addressOf: true}

// of names the value of an operation. The address of a field is the same as long as the object is; what a field or a
// variable refers to is so only where nothing gives it another value, and else each read has a name of its own. rests are those
// of which the name takes this. variable is the lock the operation names, if it is one of a
// variable of the program.
func (n names) of(id string, variable *syncObject) (name string, rests []declaration) {
	path := ""
	for seen := map[string]bool{}; id != "" && !seen[id]; {
		seen[id] = true
		o := n.by[id]
		if o == nil {
			break
		}
		if holds(o.OwnInstance) {
			return self + path, rests
		}
		identity := text(o.ValueIdentity)
		if !goes[o.Op] && n.reads[identity] != nil {
			o = n.reads[identity]
		}
		given := unclear
		if identity != "" {
			given = value + identity + path
			n.values[value+identity] = true
		}
		switch o.Op {
		case addressOf, readsVariable:
			if variable == nil || path != "" {
				return given, rests
			}
			if o.Op == readsVariable {
				d := declaration{name: variable.Name}
				if !n.settling.is(d, n.in) {
					return given, rests
				}
				rests = append(rests, d)
			}
			return one, rests
		case addressField, readsField:
			if o.Field == nil || len(o.Operands) == 0 {
				return given, rests
			}
			if o.Op == readsField {
				d := declaration{name: o.Field.Name, place: text(o.Field.Place)}
				if !n.settling.is(d, n.in) {
					return given, rests
				}
				rests = append(rests, d)
			}
			if o.Op == addressField {
				path = field + inside + o.Field.Name + path
			} else {
				path = field + o.Field.Name + path
			}
			id = o.Operands[0].Op.ID
		default:
			return given, rests
		}
	}
	return unclear, rests
}
