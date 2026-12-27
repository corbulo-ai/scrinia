package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTypePredicateResults: a type predicate or assertion result names the guarded parameter of its callable
// (function isStr(x: unknown): x is string); one naming nothing, or not under a callable, is rejected.
func TestTypePredicateResults(t *testing.T) {
	tests := []struct {
		name     string
		sub      ResultKind
		param    string
		callable bool
		wantErr  bool
	}{
		{name: "type guard on a parameter", sub: ResultTypeGuard, param: "x", callable: true},
		{name: "assertion on the receiver", sub: ResultAssertion, param: "this", callable: true},
		{name: "guard naming no parameter", sub: ResultTypeGuard, param: "", callable: true, wantErr: true},
		{name: "guard under no callable", sub: ResultAssertion, param: "x", callable: false, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := NewFileBuilder(FileHeader{Class: CodeClassSource, Cond: NoCond, Access: DeclaredAccessStated}, []uint32{0})
			p := Prov(BasisSyntax, CompletenessExact)
			str := func(s string) StrIx {
				if s == "" {
					return NoStr
				}
				return b.String(s)
			}
			parent := NoDecl
			if tt.callable {
				parent = b.AddDecl(DeclSpec{Kind: DeclCallable, Sub: uint8(CallableFunction), Parent: NoDecl, Name: b.String("isStr"),
					Recv: NoStr, Type: NoType, Cond: NoCond, Value: NoLit, Target: NoSym, Prov: p})
			}
			b.AddDecl(DeclSpec{Kind: DeclResult, Sub: uint8(tt.sub), Parent: parent, Name: str(tt.param), Recv: NoStr, Type: NoType,
				Cond: NoCond, Value: NoLit, Target: NoSym, Prov: p})
			_, err := b.Finish()
			if tt.wantErr {
				require.ErrorContains(t, err, "type predicate")
				return
			}
			require.NoError(t, err)
		})
	}
}
