package golang

import (
	"crypto/sha256"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

func exported(name string) model.DeclFlags {
	if token.IsExported(name) {
		return model.DeclExported
	}
	return 0
}

// genDecl records the specs of a const, var or type declaration and returns the package-level var specs (their
// initialisers run in the file init scope).
func (d *declTrans) genDecl(g *ast.GenDecl) []*ast.ValueSpec {
	var vars []*ast.ValueSpec
	for _, sp := range g.Specs {
		doc := func(own *ast.CommentGroup) *ast.CommentGroup {
			if own != nil {
				return own
			}
			if len(g.Specs) == 1 {
				return g.Doc
			}
			return nil
		}
		switch s := sp.(type) {
		case *ast.ValueSpec:
			if g.Tok == token.VAR {
				vars = append(vars, s)
			}
			first := true
			for i, n := range s.Names {
				if n.Name == "_" {
					continue
				}
				obj := d.t.info.Defs[n]
				if obj == nil {
					d.dropped(n, rD07)
					continue
				}
				ds := spec(model.DeclVariable, uint8(model.VariableGlobal))
				ds.Site, ds.Flags, ds.Type = d.site(n), exported(n.Name), d.t.typeOf(d.fb, obj.Type())
				row := rD07
				if c, ok := obj.(*types.Const); ok {
					ds.Sub, ds.Value, row = uint8(model.VariableConstant), constLit(d.fb, c.Val(), c.Type()), rD08
				} else {
					ds.Value = d.varValue(s, i, obj.Type())
				}
				d.st.Rows[row]++
				if g.Tok == token.VAR && d.linkedFromOutside(n.Name, true) {
					ds.Flags |= model.DeclOutside // another package writes it under a name of its own
				}
				di := d.decl(ds, n.Name, "", 0)
				if first {
					d.doc(di, doc(s.Doc))
					first = false
				}
			}
		case *ast.TypeSpec:
			d.typeSpec(s, doc(s.Doc), model.NoDecl)
		}
	}
	return vars
}

// typeSpec records a type declaration with its type parameters, fields or methods.
func (d *declTrans) typeSpec(s *ast.TypeSpec, doc *ast.CommentGroup, parent model.DeclIx) {
	tn, ok := d.t.info.Defs[s.Name].(*types.TypeName)
	if !ok {
		d.dropped(s, rD11)
		return
	}
	ds := spec(model.DeclTypeDecl, uint8(model.TypeDeclDefined))
	ds.Site, ds.Flags, ds.Parent = d.site(s), exported(s.Name.Name), parent
	under := tn.Type().Underlying()
	switch {
	case tn.IsAlias():
		ds.Sub = uint8(model.TypeDeclAlias)
		if a, ok := tn.Type().(*types.Alias); ok {
			ds.Type = d.t.typeOf(d.fb, a.Rhs())
		} else {
			ds.Type = d.t.typeOf(d.fb, tn.Type())
		}
	default:
		switch under.(type) {
		case *types.Struct:
			ds.Sub = uint8(model.TypeDeclStruct)
		case *types.Interface:
			ds.Sub = uint8(model.TypeDeclInterface)
		}
		ds.Type = d.t.typeOf(d.fb, under)
	}
	if s.TypeParams != nil {
		ds.Flags |= model.DeclGeneric
	}
	row := rD11
	switch model.TypeDeclKind(ds.Sub) {
	case model.TypeDeclStruct:
		row = rD09
	case model.TypeDeclInterface:
		row = rD10
	case model.TypeDeclInvalid, model.TypeDeclDefined, model.TypeDeclAlias:
	case model.TypeDeclClass, model.TypeDeclEnum, model.TypeDeclEvent, model.TypeDeclError: // never set above: Go declares neither
	}
	d.st.Rows[row]++
	di := d.declKeyed(ds, s.Name.Name, "", d.t.localOwner[tn], d.t.typeOrd[tn])
	d.doc(di, doc)
	d.typeParams(di, s.TypeParams)
	owner := d.t.memberOwner(tn)
	switch x := s.Type.(type) {
	case *ast.StructType:
		d.fields(di, owner, x, d.outside && d.t.twins[tn])
	case *ast.InterfaceType:
		for _, m := range x.Methods.List {
			for _, n := range m.Names {
				fn, ok := d.t.info.Defs[n].(*types.Func)
				if !ok {
					continue
				}
				ms := spec(model.DeclCallable, uint8(model.CallableInterfaceMethod))
				ms.Site, ms.Flags, ms.Parent, ms.Type = d.site(n), exported(n.Name), di, d.t.typeOf(d.fb, fn.Type())
				d.doc(d.declKeyed(ms, n.Name, s.Name.Name, owner, 0), m.Doc)
			}
		}
	}
}

func (d *declTrans) typeParams(parent model.DeclIx, fl *ast.FieldList) {
	if fl == nil {
		return
	}
	i := 0
	for _, f := range fl.List {
		for _, n := range f.Names {
			if tn, ok := d.t.info.Defs[n].(*types.TypeName); ok {
				tp := spec(model.DeclTypeParam, 0)
				tp.Site, tp.Parent, tp.Order = d.site(n), parent, uint32(i)
				if p, ok := tn.Type().(*types.TypeParam); ok {
					tp.Type = d.t.typeOf(d.fb, p.Constraint())
				}
				d.decl(tp, n.Name, "", uint32(i))
			}
			i++
		}
	}
}

// fields records a struct type's fields. A field keys with its owner's key text (owner), so same-named fields of
// two types are two declarations; a blank field keys with its place among the fields. written: code outside the
// repository writes the fields it cannot name (findTwins), so a hidden one is DeclOutside too.
func (d *declTrans) fields(parent model.DeclIx, owner string, st *ast.StructType, written bool) {
	order := 0
	for _, f := range st.Fields.List {
		names := f.Names
		embedded := len(names) == 0
		if embedded {
			names = []*ast.Ident{embeddedIdent(f.Type)}
		}
		for _, n := range names {
			obj, _ := d.t.info.Defs[n].(*types.Var) // an embedded field's type name defines the field
			fs := spec(model.DeclField, uint8(model.FieldNamed))
			if embedded {
				fs.Sub = uint8(model.FieldEmbedded)
			}
			fs.Site, fs.Parent, fs.Order, fs.Flags = d.site(f), parent, uint32(order), exported(n.Name)
			if written {
				fs.Flags |= model.DeclOutside
			}
			if token.IsExported(n.Name) {
				// reflect.Value.CanSet: an exported field of an addressable struct (through a pointer).
				fs.Flags |= model.DeclReflectWritable
			}
			if obj != nil {
				fs.Type = d.t.typeOf(d.fb, obj.Type())
			} else {
				fs.Type = d.t.typeOf(d.fb, d.t.info.TypeOf(f.Type))
			}
			if embedded && (obj == nil || isInvalid(obj.Type())) {
				if pkg, name := d.spelledType(f.Type); name != "" {
					fs.Type = unresolvedType(d.fb, pkg, name) // the embedded type nothing declares, named as spelled
				}
			}
			ord := uint32(0)
			if n.Name == "_" {
				ord = uint32(order)
			}
			fi := d.declKeyed(fs, n.Name, "", owner, ord)
			d.doc(fi, f.Doc)
			if f.Tag != nil {
				if tag, err := strconv.Unquote(f.Tag.Value); err == nil {
					for _, kv := range parseTag(tag) {
						d.fb.AddAttribute(fi, model.AttributeStructTag, d.fb.String(kv[0]), d.fb.String(kv[1]), d.site(f.Tag))
					}
				}
			}
			order++
		}
	}
}

func embeddedIdent(e ast.Expr) *ast.Ident {
	switch x := e.(type) {
	case *ast.Ident:
		return x
	case *ast.StarExpr:
		return embeddedIdent(x.X)
	case *ast.SelectorExpr:
		return x.Sel
	case *ast.IndexExpr:
		return embeddedIdent(x.X)
	case *ast.IndexListExpr:
		return embeddedIdent(x.X)
	}
	return &ast.Ident{Name: "_"}
}

// parseTag splits a struct tag into its key:"value" pairs, in order (the reflect package's conventional format);
// it stops at the first malformed pair.
func parseTag(tag string) [][2]string {
	var out [][2]string
	for {
		tag = strings.TrimLeft(tag, " ")
		name, rest, ok := strings.Cut(tag, ":")
		if !ok || name == "" || strings.ContainsAny(name, " \"") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return out
		}
		q, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return out
		}
		value, err := strconv.Unquote(q)
		if err != nil {
			return out
		}
		out = append(out, [2]string{name, value})
		tag = rest[len(q):]
	}
}

// funcDecl records a function or method, its type parameters, receiver, parameters and results, then the
// closures and local types inside its body in source order.
func (d *declTrans) funcDecl(fd *ast.FuncDecl, bodyInputs map[string][32]byte, shape *bodyShape) {
	sig := d.t.signatureOf(fd)
	ds := spec(model.DeclCallable, uint8(model.CallableFunction))
	ds.Site, ds.Type = d.site(fd), d.t.typeOf(d.fb, sig)
	name, recv, ord := fd.Name.Name, "", uint32(0)
	switch {
	case fd.Recv != nil:
		ds.Sub, recv = uint8(model.CallableMethod), recvTypeName(fd.Recv.List[0].Type)
		ds.Flags |= exported(name)
	case name == "init":
		ds.Sub, recv = uint8(model.CallableInitFunc), d.base
	default:
		ds.Flags |= exported(name)
	}
	ord = d.t.ords[fd]
	imported := !d.t.stripped[fd]
	ds.Flags |= bodyFlags(fd, imported)
	if fd.Type.TypeParams != nil {
		ds.Flags |= model.DeclGeneric
	}
	if fd.Recv == nil && d.linkedFromOutside(name, fd.Body != nil || !imported) {
		ds.Flags |= model.DeclOutside
	}
	d.st.Rows[rD12]++
	di := d.decl(ds, name, recv, ord)
	d.doc(di, fd.Doc)
	if fd.Body == nil && fd.Recv == nil && imported {
		d.boundElsewhere(di, name, fd)
	}
	d.typeParams(di, fd.Type.TypeParams)
	if r := sig.Recv(); r != nil {
		ps := spec(model.DeclParam, uint8(model.ParamReceiver))
		ps.Parent, ps.Type, ps.Site = di, d.t.typeOf(d.fb, r.Type()), d.site(fd.Recv)
		d.decl(ps, r.Name(), "", 0)
	}
	for i := 0; i < sig.Params().Len(); i++ {
		v := sig.Params().At(i)
		ps := spec(model.DeclParam, uint8(model.ParamPositional))
		if sig.Variadic() && i == sig.Params().Len()-1 {
			ps.Sub = uint8(model.ParamVariadic)
		}
		ps.Parent, ps.Type, ps.Order, ps.Site = di, d.t.typeOf(d.fb, v.Type()), uint32(i), model.Site{Start: uint32(d.t.offset(v.Pos()))}
		d.decl(ps, v.Name(), "", uint32(i))
	}
	for i := 0; i < sig.Results().Len(); i++ {
		v := sig.Results().At(i)
		rs := spec(model.DeclResult, uint8(model.ResultUnnamed))
		if v.Name() != "" {
			rs.Sub = uint8(model.ResultNamed)
		}
		rs.Parent, rs.Type, rs.Order, rs.Site = di, d.t.typeOf(d.fb, v.Type()), uint32(i), model.Site{Start: uint32(d.t.offset(v.Pos()))}
		d.decl(rs, v.Name(), "", uint32(i))
	}
	if !imported {
		return // a held library's function: declared, its body never translated (stripBodies)
	}
	if fd.Body == nil {
		d.fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueRegion, Reason: model.ReasonDeclarationWithoutBody,
			Construct: model.ConstructID{Lang: ID, Row: rD13}, Site: d.site(fd), Sym: model.NoSym})
		d.st.Rows[rD13]++
		d.st.NotModeled[rowByNo(rD13).Name]++
		return
	}
	top := d.t.names[fd]
	content := d.t.content[d.path]
	d.fb.AddCallable(di, uint32(d.t.offset(fd.Pos())), sha256.Sum256(content[d.t.offset(fd.Pos()):d.t.offset(d.t.end(fd))]), bodyInputs[top],
		d.role(fd, model.CallableKind(ds.Sub)), shape.depth[fd])
	d.bodyDecls(di, top, bodyInputs[top], shape, fd.Body)
}

// bodyDecls records the closures and the types declared inside a body, in source order, under their enclosing
// callable: the function literals, then the closures the compiler makes for a builtin a go or defer statement
// calls (role Synthetic, site the statement, parameters its operand types), in ordinal order (closureOrdinals).
func (d *declTrans) bodyDecls(parent model.DeclIx, top string, key [32]byte, shape *bodyShape, nodes ...ast.Node) {
	ords := shape.ords
	synth := map[ast.Node]model.DeclIx{} // a synthesized closure's statement → its enclosing callable
	content := d.t.content[d.path]
	var walk func(n ast.Node, parent model.DeclIx)
	walk = func(n ast.Node, parent model.DeclIx) {
		ast.Inspect(n, func(m ast.Node) bool {
			switch x := m.(type) {
			case *ast.FuncLit:
				cs := spec(model.DeclCallable, uint8(model.CallableClosure))
				cs.Parent, cs.Site, cs.Flags = parent, d.site(x), model.DeclHasBody
				cs.Type = d.t.typeOf(d.fb, d.t.info.TypeOf(x))
				ci := d.declKeyed(cs, "", "", top, ords[x])
				d.fb.AddCallable(ci, uint32(d.t.offset(x.Pos())), sha256.Sum256(content[d.t.offset(x.Pos()):d.t.offset(d.t.end(x))]), key,
					model.RoleNone, shape.depth[x])
				walk(x.Body, ci)
				return false
			case *ast.TypeSpec:
				d.typeSpec(x, x.Doc, parent)
				return false
			case *ast.ValueSpec:
				d.localConsts(x, parent, top)
			case *ast.GoStmt, *ast.DeferStmt:
				if _, ok := ords[x]; ok {
					synth[x] = parent
				}
			}
			return true
		})
	}
	for _, n := range nodes {
		walk(n, parent)
	}
	for _, n := range byOrdinal(ords) {
		in, ok := synth[n]
		if !ok {
			continue
		}
		cs := spec(model.DeclCallable, uint8(model.CallableClosure))
		cs.Parent, cs.Site, cs.Flags = in, d.site(n), model.DeclHasBody
		cs.Type = d.t.typeOf(d.fb, d.t.synthesizedSig(d.t.synthesizedBuiltin(n.(ast.Stmt))))
		ci := d.declKeyed(cs, "", "", top, ords[n])
		d.fb.AddCallable(ci, uint32(d.t.offset(n.Pos())), sha256.Sum256(content[d.t.offset(n.Pos()):d.t.offset(d.t.end(n))]), key,
			model.RoleSynthetic, 0)
	}
}

// constLit is the literal row of a constant value of type typ.
func constLit(t translate.Tables, v constantValue, typ types.Type) model.LitIx {
	k, bits, text := litOf(v, typ)
	return t.Lit(k, bits, text)
}

// spelledType is the package and name an embedded field's type expression spells (T, *T, pkg.T, *pkg.T, with or
// without type arguments) when the type checker could not establish it: link then names the missing declaration.
// The package of pkg.T is the import the file binds to pkg, resolved or not; "" when the syntax names none.
func (d *declTrans) spelledType(e ast.Expr) (pkg, name string) {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return d.spelledType(x.X)
	case *ast.StarExpr:
		return d.spelledType(x.X)
	case *ast.IndexExpr:
		return d.spelledType(x.X)
	case *ast.IndexListExpr:
		return d.spelledType(x.X)
	case *ast.Ident:
		return d.t.u.pkgID, x.Name
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		if !ok {
			return "", ""
		}
		if pn, ok := d.t.info.Uses[id].(*types.PkgName); ok {
			return d.t.u.packageID(pn.Imported().Path()), x.Sel.Name
		}
		if path, ok := d.t.unresolvedImport(d.f, id.Name); ok {
			return d.t.u.packageID(path), x.Sel.Name
		}
	}
	return "", ""
}
