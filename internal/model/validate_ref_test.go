package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// refCallBody builds the body of
//
//	func f() { g() }   // the reference to g has provenance refProv
//
// in a body built as the Go translation builds its bodies (Open ops may omit their reason).
func refCallBody(refProv Provenance, closure bool) (*Body, error) {
	b := NewBodyBuilder()
	b.AllowOpenWithoutReason()
	anyT := b.AddType(TypeSpec{Kind: TypeBasic, Basic: BasicAny, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1, Lit: NoLit})
	sigT := b.AddType(TypeSpec{Kind: TypeFunc, Elem: NoType, Key: NoType, Sym: NoSym, Len: -1, Lit: NoLit})
	g := b.AddSym(SymFunction, b.String("p"), b.String("g"), NoStr, 0, NoStr, NoStr, NoStr, 0)
	entry := b.NewBlock()
	b.StartBlock(entry)
	h := OpHead{Site: Site{Start: 11, End: 12}, Prov: refProv, Type: sigT}
	var ref ValIx
	if closure {
		ref = b.Closure(h, g)
	} else {
		ref = b.FuncRef(h, FuncRefFunction, g, NoOp)
	}
	b.Call(OpHead{Site: Site{Start: 11, End: 14}, Prov: syntaxExact, Type: anyT}, CallPlain, ref, NoOp)
	b.Return(Site{Start: 15, End: 16}, syntaxExact)
	return b.Finish()
}

// A call through an Open reference is Open for the reason the reference states (link takes it); a reference that
// is Open without saying why would give the call row no reason, so it is refused in every body, the Go
// translation's included. The controls: a reference that states its reason, an Exact reference, and a derived one.
func TestValidate_openReferenceStatesReason(t *testing.T) {
	stated := Provenance{Basis: BasisTyped, Compl: CompletenessOpen, Why: ReasonMissingType}
	unstated := Prov(BasisTyped, CompletenessOpen)
	tests := []struct {
		name    string
		prov    Provenance
		closure bool
		wantErr string
	}{
		{name: "open function reference without a reason", prov: unstated, wantErr: "op 0 (FuncRef): an Open callee reference states its reason"},
		{name: "open closure without a reason", prov: unstated, closure: true, wantErr: "op 0 (Closure): an Open callee reference states its reason"},
		{name: "open function reference with its reason", prov: stated},
		{name: "exact function reference", prov: typedExactProv},
		{name: "derived open function reference", prov: DerivedProv(BasisTyped, CompletenessOpen)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := refCallBody(tt.prov, tt.closure)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.prov, body.Ops.Prov[0])
		})
	}
}

var typedExactProv = Prov(BasisTyped, CompletenessExact)
