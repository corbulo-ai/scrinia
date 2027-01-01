package ruby

import "slices"

// What a module's method calls on self is a method of the object it is mixed into: a helper module that calls params has it
// from the endpoint, and a concern from its controller. The module alone has no such method, but the classes of the
// program that include it do.

// includers are the classes that have module m among their ancestors, and the singleton classes of the classes and modules extended with it.
func (u *unit) includers(m *ns) []*ns {
	if u.mixed == nil {
		u.mixed = map[*ns][]*ns{}
		for _, c := range u.order {
			ks := []*ns{c, c.meta}
			if c.module { // it is no object's class, but an object itself
				ks = ks[1:]
			}
			for _, k := range ks {
				for _, a := range u.ancestors(k) {
					if a.ns != nil && a.ns.module {
						u.mixed[a.ns] = append(u.mixed[a.ns], k)
					}
				}
			}
		}
	}
	return u.mixed[m]
}

// byIncluders is method name called on self in module c, where every class of the program that includes c has the same: one
// method of the program, or one library class's. It is open where they differ, where one of them leaves it open, and
// where none includes c. A class of a Grape API that includes c is not asked: no code runs with an instance of it as self (Grape runs the
// blocks of its routes in an endpoint), so the module's methods never do. Code outside the program may include the module too, as it may derive from any class.
func (u *unit) byIncluders(c *ns, name string) found {
	if c == nil || !c.module {
		return found{}
	}
	k := includerKey{c, name}
	if fd, ok := u.byMixed[k]; ok {
		return fd
	}
	if u.byMixed == nil {
		u.byMixed = map[includerKey]found{}
	}
	var one found
	asked := false
	for _, in := range u.includers(c) {
		if u.isGrape(in) {
			continue
		}
		fd := u.lookup(in, name, 0, true)
		if fd == (found{}) || asked && fd != one {
			one = found{}
			break
		}
		one, asked = fd, true
	}
	u.byMixed[k] = one
	return one
}

// aboveModule is what super in method m of a module runs: the method of the name that comes after the module in every class of the
// program that has it. It is open where they differ, and where none has the module.
func (u *unit) aboveModule(m *method) found {
	var one found
	for i, c := range u.includers(m.owner) {
		at := slices.IndexFunc(u.ancestors(c), func(a anc) bool { return a.ns == m.owner })
		fd := u.lookup(c, m.name, at+1, false)
		if fd == (found{}) || i > 0 && fd != one {
			return found{}
		}
		one = fd
	}
	return one
}

type includerKey struct {
	c    *ns
	name string
}
