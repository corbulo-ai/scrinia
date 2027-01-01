package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The declaration rows of basesFile, by name.
const (
	bI = iota
	bJ
	bB
	bC
	bExtends
	bImplI
	bImplJ
	bAway
)

// basesFile builds, by hand, the declarations of
//
//	interface I {}; interface J {}; class B {}
//	class C extends B implements I, J {}      // one inherited base, two declared contracts in order
//	contract I implemented for T              // a base declared away from its type T, which Recv names
func basesFile(t *testing.T) *FileFragment {
	t.Helper()
	b := NewFileBuilder(FileHeader{Class: CodeClassSource, Cond: NoCond, Access: DeclaredAccessStated}, []uint32{0})
	p := Prov(BasisSyntax, CompletenessExact)
	named := func(name string) TypeIx {
		return b.AddType(TypeSpec{Kind: TypeNamed, Elem: NoType, Key: NoType, Sym: b.AddSym(SymType, b.String("p"), b.String(name), NoStr, 0, NoStr, NoStr, NoStr, 0), Len: -1, Lit: NoLit})
	}
	typeDecl := func(sub TypeDeclKind, name string) DeclIx {
		return b.AddDecl(DeclSpec{Kind: DeclTypeDecl, Sub: uint8(sub), Parent: NoDecl, Name: b.String(name), Recv: NoStr,
			Type: NoType, Cond: NoCond, Value: NoLit, Target: NoSym, Prov: p})
	}
	base := func(k BaseKind, parent DeclIx, recv StrIx, typ TypeIx, order uint32) {
		b.AddDecl(DeclSpec{Kind: DeclBase, Sub: uint8(k), Parent: parent, Name: NoStr, Recv: recv, Type: typ,
			Order: order, Cond: NoCond, Value: NoLit, Target: NoSym, Prov: p})
	}
	typeDecl(TypeDeclInterface, "I")
	typeDecl(TypeDeclInterface, "J")
	typeDecl(TypeDeclClass, "B")
	c := typeDecl(TypeDeclClass, "C")
	base(BaseExtends, c, NoStr, named("B"), 0)
	base(BaseImplements, c, NoStr, named("I"), 0)
	base(BaseImplements, c, NoStr, named("J"), 1)
	base(BaseImplements, NoDecl, b.String("T"), named("I"), 0)
	f, err := b.Finish()
	require.NoError(t, err)
	return f
}

func TestBases_valid(t *testing.T) {
	f := basesFile(t)
	d := &f.Decls
	require.Equal(t, SubBaseKind, DeclSubEnum(DeclBase))
	require.Equal(t, "Base", DeclBase.String())
	require.Equal(t, []string{"Extends", "Implements"}, []string{BaseExtends.String(), BaseImplements.String()})
	require.Equal(t, []DeclIx{bC, bC, bC, NoDecl}, d.Parent[bExtends:])
	require.Equal(t, []uint32{0, 0, 1, 0}, d.Order[bExtends:])
	require.Equal(t, "T", f.Strings.At(d.Recv[bAway]))
}

func TestBases_rejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(f *FileFragment)
		want   string
	}{
		{"base of a non-type", func(f *FileFragment) {
			f.Decls.Kind[bC], f.Decls.Sub[bC] = DeclVariable, uint8(VariableGlobal)
		}, "a base's parent is not a type declaration"},
		{"base naming no type", func(f *FileFragment) { f.Decls.Recv[bAway] = NoStr }, "a base names no type"},
		{"base naming its type twice", func(f *FileFragment) { f.Decls.Recv[bExtends] = f.Decls.Recv[bAway] }, "by both its parent and its receiver"},
		{"named base", func(f *FileFragment) { f.Decls.Name[bExtends] = f.Decls.Name[bB] }, "a base is anonymous"},
		{"base without a type", func(f *FileFragment) { f.Decls.Type[bImplI] = NoType }, "has a base type"},
		{"base with a flag", func(f *FileFragment) { f.Decls.Flags[bImplJ] = DeclExported }, "no flags, value or target"},
		{"bases out of order", func(f *FileFragment) { f.Decls.Order[bImplI], f.Decls.Order[bImplJ] = 1, 0 }, "base order 1, want 0"},
		{"base order skipping a position", func(f *FileFragment) { f.Decls.Order[bExtends] = 1 }, "base order 1, want 0"},
		{"undefined base kind", func(f *FileFragment) { f.Decls.Sub[bExtends] = uint8(BasePrepends) + 1 }, "sub-kind 6 is not a defined value"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := basesFile(t)
			tt.mutate(f)
			require.ErrorContains(t, ValidateFile(f), tt.want)
		})
	}
}
