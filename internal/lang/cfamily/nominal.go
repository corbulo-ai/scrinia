package cfamily

import "strings"

// nominalRecords are the C++ classes whose fields are read and written only by declaration (ctree.Type.NominalMembers,
// model.DeclNominalMembers): every access to them the language allows is one the index states, naming the field.
// C++ resolves a member access by the object's static type to the field's declaration, so a class is reached by its
// shape nowhere; what can reach a field unseen is code the index does not resolve. A class qualifies when:
//
//   - every field is private: only the class's own code and its friends may name one (a public or protected field may
//     be named by a template anywhere, whose dependent member access the index does not resolve);
//   - it declares no friend (Decl.Friends): a friend's code is not the class's;
//   - no other record is declared inside it (a nested or local class's code may name its private fields);
//   - its own code (its members' bodies, initialisers and default arguments, those defined outside it included, and
//     its fields' default initialisers) is modelled throughout: a construct the dialect does not model (a dependent
//     member access in a member template or generic lambda) may name a field unseen; and
//   - it is the only record of its name in the program (an out-of-line member names its class by name), and no code
//     of the program forms or uses a member pointer: a pointer to a data member reaches the field wherever it is
//     applied, and an explicit instantiation may form one to a private member outside the class.
//
// An aggregate (a struct with no class behaviour) is no class: its fields are not reached by shape, and those code
// the index does not resolve may name are marked one by one (unseen; recordType).
func (p *program) nominalRecords(u unseen) map[*Decl]bool {
	out := map[*Decl]bool{}
	records := map[string][]*Decl{} // by qualified name
	owned := map[string][]*Decl{}   // per record name, its members defined outside it
	nested := map[string]bool{}     // the names some record is declared under
	for _, d := range p.decls {
		switch d.Decl {
		case "Record":
			records[d.Self.Q] = append(records[d.Self.Q], d)
			parts := strings.Split(d.Self.Q, "::")
			for i := 1; i < len(parts); i++ {
				nested[strings.Join(parts[:i], "::")] = true
			}
		case "Function":
			if d.Self.Owner != "" {
				owned[d.Self.Owner] = append(owned[d.Self.Owner], d)
			}
		}
	}
	if u.memberPointers {
		return out
	}
	for q, ds := range records {
		d := ds[0]
		if len(ds) > 1 || nested[q] || d.Friends || aggregate(d) || len(d.Fields) == 0 {
			continue
		}
		private := true
		for _, f := range d.Fields {
			private = private && f.Access == AccessPrivate
		}
		if !private {
			continue
		}
		code := append([]*Decl{d}, owned[q]...)
		modelled := true
		for _, x := range code {
			t := p.of[x].table
			eachDeclNode(x, func(n *Node) bool {
				if r, ok := t.Row(n.C); !ok || r.Expr == nil && r.Stmt == nil {
					modelled = false
				}
				return modelled
			})
		}
		out[d] = modelled
	}
	return out
}

// unseen is what code of the program the index does not resolve may name of a record's fields, by name. A dependent
// name in a template (t.v, T::v, a designated initialiser T{.v = 1}) is resolved only by an instantiation, which the
// index does not translate: it may name any field of its name, of any record a template argument may be. A pointer
// to a data member reaches its field wherever it is applied: a program that forms or applies one may reach any field.
type unseen struct {
	memberPointers bool
	names          map[string]bool
}

// named reports whether unresolved code may name a field of this name.
func (u unseen) named(field string) bool { return u.memberPointers || u.names[field] }

// unseenNames reads unseen from every declaration's code.
func (p *program) unseenNames() unseen {
	u := unseen{names: map[string]bool{}}
	for _, t := range p.gaps.unread {
		for _, name := range t.Text.Members {
			u.names[name] = true
		}
	}
	for _, d := range p.decls {
		eachDeclNode(d, func(n *Node) bool {
			for _, name := range n.Members { // of text clang did not read
				u.names[name] = true
			}
			switch {
			case n.T != nil && n.T.Class == "MemberPointer":
				u.memberPointers = true
			case n.C == "CXXDependentScopeMemberExpr" || n.C == "DependentScopeDeclRefExpr" || n.C == "DesignatedInitExpr":
				for _, name := range strings.Split(n.V, ".") {
					if name != "" {
						u.names[name] = true
					}
				}
			}
			return true
		})
	}
	return u
}

// eachDeclNode visits the nodes of declaration d's code (its body, initialisers, default arguments and variable
// initialiser; a record's fields' default initialisers and its members' code; a lambda's code where it is written)
// until visit returns false.
func eachDeclNode(d *Decl, visit func(*Node) bool) bool {
	var walk func(n *Node) bool
	walkDecl := func(x *Decl) bool {
		if x == nil {
			return true
		}
		ns := []*Node{x.Body, x.Init}
		for _, in := range x.Inits {
			ns = append(ns, in.Init)
		}
		for _, pa := range x.Params {
			ns = append(ns, pa.Default)
		}
		for _, f := range x.Fields {
			ns = append(ns, f.Init)
		}
		for _, n := range ns {
			if !walk(n) {
				return false
			}
		}
		for _, m := range x.Methods {
			if !eachDeclNode(m, visit) {
				return false
			}
		}
		return true
	}
	walk = func(n *Node) bool {
		if n == nil {
			return true
		}
		if !visit(n) {
			return false
		}
		kids := append([]*Node{n.Init, n.CondVar, n.Cond, n.Then, n.Else, n.Inc, n.Body, n.Value, n.RHS}, n.N...)
		for _, v := range n.Vars {
			kids = append(append(kids, v.Init), v.Lengths...)
		}
		if n.LoopVar != nil {
			kids = append(kids, n.LoopVar.Init)
		}
		for _, c := range n.Captures {
			kids = append(kids, c.Init)
		}
		for _, k := range kids {
			if !walk(k) {
				return false
			}
		}
		return walkDecl(n.Lambda)
	}
	return walkDecl(d)
}
