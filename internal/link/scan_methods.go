package link

import (
	"fmt"
	"sort"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// scanMethodSets writes the method sets of the named types unit u's surface lists into sc and returns the digest of its rows, and the inherited methods its methods replace (package, owner, name:
// SurfaceMethods.Overrides, which link resolves). A type under one of own (the module paths u declares under) is
// u's: its declaration is the surface's key. bases are the extends bases of the unit's classes (classBases), which a
// class's row names. A unit without a surface has none.
func scanMethodSets(u *store.Unit, own map[string]bool, bases map[[2]string][2]string, sc *model.LinkScan, in *model.Interner) (model.KeyHash, [][3]string, error) {
	s, ok, err := u.Surface()
	if err != nil || !ok {
		return digest(), nil, err
	}
	st := surfaceTables(s)
	n := &s.Named
	if len(n.Flags) != len(n.Sym) || len(n.Type) != len(n.Sym) || len(n.Value) != len(n.Sym) || len(n.Pointer) != len(n.Sym) {
		return model.KeyHash{}, nil, fmt.Errorf("%w: %s: surface columns differ", store.ErrCorrupt, u.Name)
	}
	ms := &sc.Methods
	var text [][]byte
	seen := map[[2]string]bool{}
	read := func(sp model.Span, iface bool) (first, count uint32, err error) {
		m := &s.Methods
		if int(sp.Off+sp.N) > len(m.Name) {
			return 0, 0, fmt.Errorf("%w: %s: surface method span past its table", store.ErrCorrupt, u.Name)
		}
		first = uint32(len(ms.Match))
		keys := map[string]bool{}
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			match, sig, decl := st.str(m.Match[j]), st.Key(m.Sig[j]), st.sym(m.Decl[j])
			if mk := methodKey(match, sig); !keys[mk] {
				keys[mk] = true
				ms.Match, ms.Sig = append(ms.Match, in.Intern(match)), append(ms.Sig, sig)
				shape := methodShape(s, m.Sig[j])
				ms.Shape = append(ms.Shape, shape)
				var tree []byte
				if iface || shape&model.ShapeTypeParams != 0 {
					if tree, err = sigTree(st, m.Sig[j], !iface); err != nil {
						return 0, 0, fmt.Errorf("%s: %w", u.Name, err)
					}
				}
				tr := model.NoStr
				if tree != nil {
					tr = in.Intern(string(tree))
				}
				ms.Tree = append(ms.Tree, tr)
				ms.DeclPkg, ms.DeclRecv, ms.DeclName = append(ms.DeclPkg, in.Intern(decl.pkg)), append(ms.DeclRecv, in.Intern(decl.recv)),
					append(ms.DeclName, in.Intern(decl.name))
				text = append(text, []byte(match), sig[:], []byte(decl.pkg+"\x00"+decl.recv+"\x00"+decl.name), tree)
			}
		}
		return first, uint32(len(ms.Match)) - first, nil
	}
	rowOf := map[[2]string]uint32{} // (package, name) → the type's ScanMethodSets row
	typeKey := func(x model.SymIx) [2]string {
		ts := st.sym(x)
		if ts.recv != "" {
			return [2]string{ts.pkg, ts.recv + "." + ts.name}
		}
		return [2]string{ts.pkg, ts.name}
	}
	for r := range n.Sym {
		ts := st.sym(n.Sym[r])
		k := typeKey(n.Sym[r])
		name := k[1]
		if seen[k] {
			continue
		}
		seen[k] = true
		rowOf[k] = uint32(len(ms.Pkg))
		iface := n.Flags[r]&model.SurfaceInterface != 0
		vf, vc, err := read(n.Value[r], iface)
		if err != nil {
			return model.KeyHash{}, nil, err
		}
		pf, pc, err := read(n.Pointer[r], iface)
		if err != nil {
			return model.KeyHash{}, nil, err
		}
		tk := st.Key(n.Type[r])
		decl := externalKey(ts.pkg, ts.recv, ts.name)
		if own[ts.pkg] {
			if r >= len(n.Key) || n.Key[r] == (model.KeyHash{}) {
				return model.KeyHash{}, nil, fmt.Errorf("%w: %s: its surface states no declaration of its type %s", store.ErrCorrupt, u.Name, name)
			}
			decl = n.Key[r] // the language's: a local type's symbol owner need not be a column of its declaration
		}
		ms.Pkg, ms.Name, ms.Flags = append(ms.Pkg, in.Intern(ts.pkg)), append(ms.Name, in.Intern(name)), append(ms.Flags, n.Flags[r])
		ms.TypeKey, ms.Decl = append(ms.TypeKey, tk), append(ms.Decl, decl)
		ms.ValueFirst, ms.ValueCount, ms.PtrFirst, ms.PtrCount = append(ms.ValueFirst, vf), append(ms.ValueCount, vc),
			append(ms.PtrFirst, pf), append(ms.PtrCount, pc)
		bp, bn := model.NoStr, model.NoStr
		base, hasBase := bases[k]
		if hasBase && n.Flags[r]&model.SurfaceClass != 0 {
			bp, bn = in.Intern(base[0]), in.Intern(base[1])
		} else {
			base = [2]string{}
		}
		ms.BasePkg, ms.BaseName = append(ms.BasePkg, bp), append(ms.BaseName, bn)
		text = append(text, []byte(fmt.Sprintf("type %s\x00%s\x00%d\x00%d\x00%d\x00%x\x00%x\x00%s\x00%s", ts.pkg, name, n.Flags[r], vc, pc, tk[:], decl[:],
			base[0], base[1])))
	}
	ms.ByType = methodSetOrder(sc)
	ptext, err := scanProtocols(s, st, sc, in, typeKey, rowOf)
	if err != nil {
		return model.KeyHash{}, nil, fmt.Errorf("%s: %w", u.Name, err)
	}
	text = append(text, ptext...)
	var over [][3]string
	for _, o := range s.Methods.Overrides {
		if o != model.NoSym {
			y := st.sym(o)
			over = append(over, [3]string{y.pkg, y.recv, y.name})
		}
	}
	return digest(text...), over, nil
}

// scanProtocols writes the protocol rows of surface s into sc, each under its type's method-set row,
// and returns their digest text. A row whose type is no named type of the surface is corrupt.
func scanProtocols(s *model.TypeSurface, st *tables, sc *model.LinkScan, in *model.Interner, typeKey func(model.SymIx) [2]string,
	rowOf map[[2]string]uint32) ([][]byte, error) {
	p := &s.Protocols
	if len(p.Op) != len(p.Type) || len(p.Sub) != len(p.Type) || len(p.Member) != len(p.Type) || len(p.To) != len(p.Type) || len(p.Method) != len(p.Type) {
		return nil, fmt.Errorf("%w: surface protocol columns differ", store.ErrCorrupt)
	}
	sp := &sc.Protocols
	var text [][]byte
	for j := range p.Type {
		row, ok := rowOf[typeKey(p.Type[j])]
		if !ok {
			return nil, fmt.Errorf("%w: a protocol row of %v names no named type of the surface", store.ErrCorrupt, p.Op[j])
		}
		member := ""
		if p.Member[j] != model.NoSym {
			member = st.sym(p.Member[j]).name
		}
		var to model.KeyHash
		if p.To[j] != model.NoType {
			to = st.Key(p.To[j])
		}
		m := st.sym(p.Method[j])
		sp.Type, sp.Op, sp.Sub = append(sp.Type, row), append(sp.Op, p.Op[j]), append(sp.Sub, p.Sub[j])
		sp.Member, sp.To = append(sp.Member, in.Intern(member)), append(sp.To, to)
		sp.DeclPkg, sp.DeclRecv, sp.DeclName = append(sp.DeclPkg, in.Intern(m.pkg)), append(sp.DeclRecv, in.Intern(m.recv)), append(sp.DeclName, in.Intern(m.name))
		sp.DeclOrd = append(sp.DeclOrd, m.ord)
		text = append(text, []byte(fmt.Sprintf("protocol %d\x00%d\x00%d\x00%s\x00%x\x00%s\x00%s\x00%s\x00%d", row, p.Op[j], p.Sub[j], member, to[:],
			m.pkg, m.recv, m.name, m.ord)))
	}
	return text, nil
}

// methodShape is the set of shapes signature sig of surface s has (model.MethodShape). A shape is decided from the
// stated types only: a parameter or result whose type the surface does not state (unresolved) has none.
func methodShape(s *model.TypeSurface, sig model.TypeIx) model.MethodShape {
	t := &s.Types
	if sig == model.NoType || int(sig) >= len(t.Kind) || t.Kind[sig] != model.TypeFunc {
		return 0
	}
	var params, results []model.TypeIx
	sp := t.Members[sig]
	for k := sp.Off; k < sp.Off+sp.N && int(k) < len(s.TypeMembers.Kind); k++ {
		switch s.TypeMembers.Kind[k] {
		case model.MemberParam:
			params = append(params, s.TypeMembers.Type[k])
		case model.MemberResult:
			results = append(results, s.TypeMembers.Type[k])
		case model.MemberInvalid, model.MemberField, model.MemberEmbedded, model.MemberMethod, model.MemberTypeArg, model.MemberSlot,
			model.MemberTerm, model.MemberIndexSignature, model.MemberCallSignature, model.MemberConstructSignature:
			// not a parameter or a result of the signature
		}
	}
	kind := func(x model.TypeIx) model.TypeKind {
		if x == model.NoType || int(x) >= len(t.Kind) {
			return model.TypeInvalid
		}
		return t.Kind[x]
	}
	// exportedOrBuiltin is net/rpc's isExportedOrBuiltinType: through one pointer, a named type whose name is
	// exported or that has no package, or a type with no name at all (a literal, a basic type).
	exportedOrBuiltin := func(x model.TypeIx) bool {
		if kind(x) == model.TypePointer {
			x = t.Elem[x]
		}
		switch kind(x) {
		case model.TypeNamed, model.TypeInstance:
			sy := t.Sym[x]
			if sy == model.NoSym || int(sy) >= len(s.Syms.Kind) || s.Syms.Name[sy] == model.NoStr {
				return false // a symbol with no name (a module namespace in a type position) names no exported type
			}
			name := s.Strings.At(s.Syms.Name[sy])
			r, _ := utf8.DecodeRuneInString(name)
			return unicode.IsUpper(r) || s.Syms.Pkg[sy] == model.NoStr || s.Strings.At(s.Syms.Pkg[sy]) == ""
		case model.TypeBasic, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc, model.TypeStruct,
			model.TypeInterface:
			return true
		case model.TypeInvalid, model.TypeUnresolved, model.TypeParam, model.TypePointer, model.TypeIntersection, model.TypeLiteral,
			model.TypeMemberType, model.TypeMeta, model.TypeTuple, model.TypeUnion, model.TypeVariant:
			// a type the surface does not state, one reflection never sees (a type parameter), a pointer to a
			// pointer, or another language's form
		}
		return false
	}
	var out model.MethodShape
	if len(params) == 2 && len(results) == 1 && exportedOrBuiltin(params[0]) && kind(params[1]) == model.TypePointer &&
		exportedOrBuiltin(params[1]) && kind(results[0]) == model.TypeNamed && t.Flags[results[0]]&model.TypeError != 0 {
		out |= model.ShapeArgsReply
	}
	if namesTypeParam(s, sig) {
		out |= model.ShapeTypeParams
	}
	return out
}

// namesTypeParam reports whether type x of a surface's type table is or contains a type parameter (through its
// elements and members); each type row is visited once.
func namesTypeParam(s *model.TypeSurface, x model.TypeIx) bool {
	t, tm := &s.Types, &s.TypeMembers
	seen := map[model.TypeIx]bool{}
	var walk func(x model.TypeIx) bool
	walk = func(x model.TypeIx) bool {
		if x == model.NoType || int(x) >= len(t.Kind) || seen[x] {
			return false
		}
		seen[x] = true
		if t.Kind[x] == model.TypeParam {
			return true
		}
		if t.Kind[x] != model.TypeNamed && (walk(t.Elem[x]) || walk(t.Key[x])) { // a named type's underlying type is its own
			return true
		}
		sp := t.Members[x]
		for k := sp.Off; k < sp.Off+sp.N && int(k) < len(tm.Type); k++ {
			if walk(tm.Type[k]) {
				return true
			}
		}
		return false
	}
	return walk(x)
}

// methodSetOrder is sc's method-set type rows in (Pkg, Name) order (ScanMethodSets.ByType): the one pass over them
// that memberPackages' searches stand on.
func methodSetOrder(sc *model.LinkScan) []uint32 {
	ms := &sc.Methods
	order := make([]uint32, len(ms.Pkg))
	for i := range order {
		order[i] = uint32(i)
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if pa, pb := sc.Strings.At(ms.Pkg[a]), sc.Strings.At(ms.Pkg[b]); pa != pb {
			return pa < pb
		}
		return sc.Strings.At(ms.Name[a]) < sc.Strings.At(ms.Name[b])
	})
	return order
}

// methodSetRow is the method-set row of type typ of package pkg in sc, found by search of ScanMethodSets.ByType,
// and the rows it probed (its work); false when sc lists no such type. A scan's type rows are one per (package,
// name) (scanMethodSets keeps a type listed twice once).
func methodSetRow(sc *model.LinkScan, pkg, typ string) (row uint32, probes int, ok bool, err error) {
	ms := &sc.Methods
	if len(ms.ByType) != len(ms.Pkg) || len(ms.Name) != len(ms.Pkg) {
		return 0, 0, false, fmt.Errorf("%w: a link scan's method-set type columns differ", store.ErrCorrupt)
	}
	bad := false
	key := func(r uint32) (string, string) {
		if int(r) >= len(ms.Pkg) {
			bad = true
			return "", ""
		}
		return sc.Strings.At(ms.Pkg[r]), sc.Strings.At(ms.Name[r])
	}
	k := sort.Search(len(ms.ByType), func(i int) bool {
		probes++
		p, n := key(ms.ByType[i])
		return p > pkg || p == pkg && n >= typ
	})
	if bad {
		return 0, probes, false, fmt.Errorf("%w: a link scan's method-set order names a row past its %d types", store.ErrCorrupt, len(ms.Pkg))
	}
	if k == len(ms.ByType) {
		return 0, probes, false, nil
	}
	probes++
	if p, n := key(ms.ByType[k]); bad {
		return 0, probes, false, fmt.Errorf("%w: a link scan's method-set order names a row past its %d types", store.ErrCorrupt, len(ms.Pkg))
	} else if p != pkg || n != typ {
		return 0, probes, false, nil
	}
	return ms.ByType[k], probes, true, nil
}
