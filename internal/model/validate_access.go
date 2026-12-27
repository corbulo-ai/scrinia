package model

import "fmt"

// access checks the declaration-keyed tables: visibilities name declarations, effects callables, overrides callables
// or fields with an optional base symbol, storage slots and bases type declarations (a known place inside a slot, or
// a reason and a zero place),
// using-for rows a type declaration or the file, a symbol, an operator and an optional type.
func (c *checker) access(f *FileFragment) {
	nd, nsym, nt := len(f.Decls.Kind), len(f.Syms.Kind), len(f.Types.Kind)
	isKind := func(d DeclIx, ks ...DeclKind) bool {
		if int(d) >= nd {
			return false
		}
		for _, k := range ks {
			if f.Decls.Kind[d] == k {
				return true
			}
		}
		return false
	}
	if v := &f.Visibility; c.table("Visibilities", v) {
		for i, d := range v.Decl {
			c.index(fmt.Sprintf("visibility %d decl", i), uint32(d), nd)
			c.enum(fmt.Sprintf("visibility %d", i), v.Vis[i])
			if module := v.Vis[i] == VisibilityModule; module != (v.Scope[i] != NoStr) {
				c.failf("visibility %d: %v with scope %d (a module visibility names its module, no other one does)", i, v.Vis[i], v.Scope[i])
			}
			c.str(fmt.Sprintf("visibility %d scope", i), v.Scope[i], f.Strings.Len(), true)
		}
	}
	if e := &f.Effects; c.table("StateEffects", e) {
		for i, d := range e.Decl {
			if !isKind(d, DeclCallable) {
				c.failf("state effect %d: decl %d is not a callable", i, d)
			}
			c.enum(fmt.Sprintf("state effect %d", i), e.Effect[i])
		}
	}
	if o := &f.Overrides; c.table("Overrides", o) {
		for i, d := range o.Decl {
			if !isKind(d, DeclCallable, DeclField) {
				c.failf("override %d: decl %d is not a member", i, d)
			}
			c.optIndex(fmt.Sprintf("override %d base", i), uint32(o.Base[i]), nsym)
		}
	}
	if s := &f.Slots; c.table("StorageSlots", s) {
		for i, h := range s.Holder {
			w := fmt.Sprintf("storage slot %d", i)
			if !isKind(h, DeclTypeDecl) {
				c.failf("%s: holder %d is not a type declaration", w, h)
			}
			c.optIndex(w+" var", uint32(s.Var[i]), nsym)
			c.enum(w, s.Space[i])
			switch {
			case s.Why[i] == ReasonInvalid && (s.Var[i] == NoSym || int(s.Offset[i]) >= len(Word{})):
				c.failf("%s: a known place names its variable and an offset inside a slot of %d bytes", w, len(Word{}))
			case s.Why[i] != ReasonInvalid && (s.Var[i] != NoSym || s.Slot[i] != Word{} || s.Offset[i] != 0):
				c.failf("%s: an unknown layout states a variable or a place", w)
			}
		}
	}
	if s := &f.Bases; c.table("StorageBases", s) {
		for i, h := range s.Holder {
			if !isKind(h, DeclTypeDecl) {
				c.failf("storage base %d: holder %d is not a type declaration", i, h)
			}
			if s.Why[i] != ReasonInvalid && s.Slot[i] != (Word{}) {
				c.failf("storage base %d: an unknown base states a slot", i)
			}
		}
	}
	if u := &f.UsingFor; c.table("UsingFor", u) {
		for i := range u.Scope {
			w := fmt.Sprintf("using-for %d", i)
			if u.Scope[i] != NoDecl && !isKind(u.Scope[i], DeclTypeDecl) && !isKind(u.Scope[i], DeclNamespace) {
				c.failf("%s: scope %d is not a type declaration or a namespace", w, u.Scope[i])
			}
			c.index(w+" attached", uint32(u.Attached[i]), nsym)
			if u.Op[i] != OperatorInvalid {
				c.enum(w, u.Op[i])
			}
			c.optIndex(w+" target", uint32(u.Target[i]), nt)
			c.enum(w, u.Flags[i])
		}
	}
}
