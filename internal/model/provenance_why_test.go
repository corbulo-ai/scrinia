package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// provOpen is the Provenance of an Open fact with its reason (the constructor lands with its first producer).
func provOpen(b Basis, why Reason) Provenance {
	return Provenance{Basis: b, Weakest: BasisInvalid, Compl: CompletenessOpen, Why: why}
}

func TestProvenanceValid_why(t *testing.T) {
	tests := []struct {
		name string
		p    Provenance
		want bool
	}{
		{"open with a reason", provOpen(BasisTyped, ReasonUncheckedType), true},
		{"open without a reason (legacy form)", Prov(BasisTyped, CompletenessOpen), true},
		{"exact with a reason", Provenance{Basis: BasisTyped, Compl: CompletenessExact, Why: ReasonMissingType}, false},
		{"closed set with a reason", Provenance{Basis: BasisTyped, Compl: CompletenessClosedSet, Why: ReasonOpenDispatch}, false},
		{"undefined reason", Provenance{Basis: BasisTyped, Compl: CompletenessOpen, Why: Reason(250)}, false},
		{"derived open with a reason", Provenance{Basis: BasisDerived, Weakest: BasisSyntax, Compl: CompletenessOpen, Why: ReasonMissingType}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.p.Valid())
		})
	}
}

func TestProvenanceExplained(t *testing.T) {
	require.True(t, Prov(BasisTyped, CompletenessExact).Explained())
	require.True(t, Prov(BasisTyped, CompletenessClosedSet).Explained())
	require.True(t, provOpen(BasisSyntax, ReasonMissingType).Explained())
	require.False(t, Prov(BasisSyntax, CompletenessOpen).Explained())
}

// openUseBody builds the body of
//
//	function f(x) { return x.m }   // the read of x.m stands for an op whose provenance is useProv
//
// as one Use of x (with useProv) returned through an exit with exitProv; with opaque, the use is instead an
// OpaqueValue whose not-modeled row records ReasonMissingType.
func openUseBody(useProv, exitProv Provenance, opaque, legacy bool) (*Body, error) {
	b := NewBodyBuilder()
	if legacy {
		b.AllowOpenWithoutReason()
	}
	anyT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicAny, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1, Lit: NoLit})
	lx := b.AddLocal(b.String("x"), anyT, LocalParam, 0, Site{Start: 11, End: 12})
	entry := b.NewBlock()
	b.StartBlock(entry)
	px := b.Param(OpHead{Site: Site{Start: 11, End: 12}, Prov: syntaxExact, Type: anyT}, ParamPositional, lx, 0)
	h := OpHead{Site: Site{Start: 23, End: 26}, Prov: useProv, Type: anyT}
	var v ValIx
	if opaque {
		rec := b.AddOpaque(OpaqueSpec{Kind: OpaqueValue, Reason: ReasonMissingType, Open: LayerValue,
			Site: h.Site, Sym: NoSym})
		v = b.OpaqueValue(h, rec, px)
	} else {
		v = b.Use(h, lx)
	}
	b.Return(Site{Start: 16, End: 26}, exitProv, v)
	return b.Finish()
}

func TestBodyBuilder_openNeedsReason(t *testing.T) {
	open, unchecked := Prov(BasisSyntax, CompletenessOpen), provOpen(BasisSyntax, ReasonUncheckedType)
	tests := []struct {
		name           string
		use, exit      Provenance
		opaque, legacy bool
		wantErr        string
	}{
		{name: "open op with a reason", use: unchecked, exit: syntaxExact},
		{name: "open op without a reason", use: open, exit: syntaxExact, wantErr: "op 1 (Use): Open without a reason"},
		{name: "opaque op: the reason is its not-modeled row's", use: open, exit: syntaxExact, opaque: true},
		{name: "open exit without a reason", use: syntaxExact, exit: open, wantErr: "block 0 exit: Open without a reason"},
		{name: "open exit with a reason", use: syntaxExact, exit: unchecked},
		{name: "legacy builder: open op without a reason", use: open, exit: open, legacy: true},
		{name: "derived open op", use: DerivedProv(BasisSyntax, CompletenessOpen), exit: syntaxExact},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := openUseBody(tt.use, tt.exit, tt.opaque, tt.legacy)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.use, body.Ops.Prov[1])
		})
	}
}

func TestFileBuilder_openDeclNeedsReason(t *testing.T) {
	build := func(p Provenance) (*FileFragment, error) {
		b := NewFileBuilder(FileHeader{Class: CodeClassSource, Cond: NoCond, Access: DeclaredAccessStated}, []uint32{0})
		b.AddDecl(DeclSpec{Kind: DeclTypeDecl, Sub: uint8(TypeDeclClass), Parent: NoDecl, Name: b.String("C"),
			Recv: NoStr, Type: NoType, Cond: NoCond, Value: NoLit, Target: NoSym, Prov: p})
		return b.Finish()
	}
	f, err := build(provOpen(BasisSyntax, ReasonDynamicCode))
	require.NoError(t, err)
	require.Equal(t, ReasonDynamicCode, f.Decls.Prov[0].Why)
	_, err = build(Prov(BasisSyntax, CompletenessOpen))
	require.ErrorContains(t, err, "decl 0 (TypeDecl): Open without a reason")
}
