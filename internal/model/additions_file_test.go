package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The declaration rows of additionsFile, by name.
const (
	dNamespace = iota
	dEnum
	dVariant
	dClass
	dCtor
	dAccessor
	dGetter
	dParam
	dImport
	dInit
)

// additionsFile builds, by hand, the declarations of
//
//	@decorate                                  // evaluated by a call in the file's init scope
//	namespace N { enum E { A } }               // an enum member
//	class C { constructor(p?) {}; get v() {} } // an accessor field with its getter
//	import { m as alias } from "lib"           // a member import
//
// in dialect 2 of its language, with the init scope an async generator (the flags only, for the flag column).
func additionsFile(t *testing.T) *FileFragment {
	t.Helper()
	b := NewFileBuilder(FileHeader{Class: CodeClassSource, Cond: NoCond, Dialect: 2, Access: DeclaredAccessStated}, []uint32{0})
	p := Prov(BasisSyntax, CompletenessExact)
	decl := func(k DeclKind, sub uint8, parent DeclIx, name string, flags DeclFlags) DeclIx {
		return b.AddDecl(DeclSpec{Kind: k, Sub: sub, Parent: parent, Name: b.String(name), Recv: NoStr, Type: NoType,
			Cond: NoCond, Flags: flags, Value: NoLit, Target: NoSym, Prov: p})
	}
	ns := decl(DeclNamespace, 0, NoDecl, "N", DeclExported)
	enum := decl(DeclTypeDecl, uint8(TypeDeclEnum), ns, "E", 0)
	decl(DeclVariant, 0, enum, "A", DeclReadOnly)
	class := decl(DeclTypeDecl, uint8(TypeDeclClass), NoDecl, "C", 0)
	ctor := decl(DeclCallable, uint8(CallableConstructor), class, "constructor", DeclHasBody)
	acc := decl(DeclField, uint8(FieldAccessor), class, "v", DeclReadOnly)
	decl(DeclCallable, uint8(CallableGetter), acc, "v", DeclHasBody)
	decl(DeclParam, uint8(ParamOptional), ctor, "p", 0)
	member := b.AddSym(SymFunction, b.String("lib"), b.String("m"), NoStr, 0, NoStr, NoStr, NoStr, 0)
	b.AddDecl(DeclSpec{Kind: DeclImport, Sub: uint8(ImportMember), Parent: NoDecl, Name: b.String("alias"), Recv: NoStr,
		Type: NoType, Cond: NoCond, Value: NoLit, Target: member, Prov: p})
	init := decl(DeclCallable, uint8(CallablePackageInit), NoDecl, "", DeclHasBody|DeclAsync|DeclGenerator)
	b.AddCallable(init, 0, Hash{}, Hash{}, RoleInit, 0)
	b.AddCallable(ctor, 0, Hash{}, Hash{}, RoleNone, 0)
	b.AddAttributeRef(class, AttributeDecorator, b.String("decorate"), NoStr, Site{}, AttributeRef{Scope: init, Call: 3, Ref: member})
	b.AddAttribute(class, AttributeDoc, NoStr, b.String("doc"), Site{})
	f, err := b.Finish()
	require.NoError(t, err)
	return f
}

func TestAdditionsFile_valid(t *testing.T) {
	f := additionsFile(t)
	require.Equal(t, DialectID(2), f.Header.Dialect)
	require.Equal(t, []DeclIx{dInit, NoDecl}, f.Attributes.Scope)
	require.Equal(t, []OpIx{3, NoOp}, f.Attributes.Call)
	require.Equal(t, []SymIx{0, NoSym}, f.Attributes.Ref)
	require.Equal(t, DeclHasBody|DeclAsync|DeclGenerator, f.Decls.Flags[dInit])
	require.Equal(t, "HasBody|Async|Generator", f.Decls.Flags[dInit].String())
	require.Equal(t, DeclSubEnum(DeclVariant), SubNone)
	require.Equal(t, DeclSubEnum(DeclNamespace), SubNone)
}

func TestAdditionsFile_rejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(f *FileFragment)
		want   string
	}{
		{"variant outside an enum", func(f *FileFragment) { f.Decls.Parent[dVariant] = dClass }, "a variant's parent is not an enum type"},
		{"getter outside an accessor field", func(f *FileFragment) { f.Decls.Parent[dGetter] = dClass }, "an accessor callable's parent is not an accessor field"},
		{"undefined declaration flag", func(f *FileFragment) { f.Decls.Flags[dParam] = 1 << 28 }, "is not a defined model.DeclFlags"},
		{"decorator without its call", func(f *FileFragment) { f.Attributes.Call[0] = NoOp }, "needs both its callable and its op"},
		{"decorator evaluated outside a body", func(f *FileFragment) { f.Attributes.Scope[0] = dEnum }, "scope 1 is not a callable with a body"},
		{"doc comment naming a declaration", func(f *FileFragment) { f.Attributes.Ref[1] = 0 }, "attribute kind Doc cannot name an evaluating call or a declaration"},
		{"doc comment naming a call", func(f *FileFragment) { f.Attributes.Scope[1], f.Attributes.Call[1] = dInit, 3 }, "attribute kind Doc cannot name"},
		{"reference outside the symbols", func(f *FileFragment) { f.Attributes.Ref[0] = 5 }, "ref: 5 outside 1 rows"},
		{"ragged attribute column", func(f *FileFragment) { f.Attributes.Ref = f.Attributes.Ref[:1] }, "column Ref has 1 rows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := additionsFile(t)
			tt.mutate(f)
			require.ErrorContains(t, ValidateFile(f), tt.want)
		})
	}
}
