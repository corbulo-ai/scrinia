package across

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// privateBody builds func F() int over type S struct{ n int }: objects made with new(S), writes and reads of n, and
// calls of g, as body says (it gets the builder, an op head of *S, one of int, one with no value, the field and g).
func privateBody(t *testing.T, body func(b *model.BodyBuilder, ptr, num, eff model.OpHead, n, g model.SymIx) model.ValIx) *model.Body {
	t.Helper()
	b := model.NewBodyBuilder()
	prov := model.Prov(model.BasisTyped, model.CompletenessExact)
	pkg := b.String("m")
	ti := b.AddType(model.TypeSpec{Kind: model.TypeBasic, Basic: model.BasicInt, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
	st := b.AddType(model.TypeSpec{Kind: model.TypeStruct, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1,
		Members: []model.MemberSpec{{Kind: model.MemberField, Name: b.String("n"), Type: ti, Tag: model.NoStr}}})
	pt := b.AddType(model.TypeSpec{Kind: model.TypePointer, Elem: st, Key: model.NoType, Sym: model.NoSym, Len: -1})
	n := b.AddSym(model.SymField, pkg, b.String("n"), b.String("S"), 0, model.NoStr, model.NoStr, model.NoStr, 0)
	g := b.AddSym(model.SymFunction, pkg, b.String("g"), model.NoStr, 0, model.NoStr, model.NoStr, model.NoStr, 0)
	b.StartBlock(b.NewBlock())
	num := model.OpHead{Type: ti, Prov: prov}
	ptr, eff := num, num
	ptr.Type, eff.Type = pt, model.NoType
	r := body(b, ptr, num, eff, n, g)
	b.Return(model.Site{}, prov, r)
	out, err := b.Finish()
	require.NoError(t, err)
	return out
}

// Privacy is decided from the round in which every access uses the other-code variable; the round with private
// variables never grows an origin set: every member of every value's set in round 2 is a member (by kind and op) in
// round 1. A private object written and read with a call between is private; one passed to the call is not; two
// objects of one type are both private.
func TestPrivateRoundNeverGrowsASet(t *testing.T) {
	lit := func(b *model.BodyBuilder, num model.OpHead, v uint64) model.ValIx {
		return b.Literal(num, b.AddLit(model.LitInt, v, model.NoStr), model.NoSym)
	}
	call := func(b *model.BodyBuilder, num model.OpHead, g model.SymIx, args ...model.ValIx) {
		f := b.FuncRef(num, model.FuncRefFunction, g, model.NoOp)
		b.Call(num, model.CallPlain, f, model.NoOp, args...)
	}
	bodies := []struct {
		name    string
		body    *model.Body
		private int
	}{
		{"across", privateBody(t, func(b *model.BodyBuilder, ptr, num, eff model.OpHead, n, g model.SymIx) model.ValIx {
			p := b.ConstructObject(ptr, model.ObjectNew)
			b.FieldWrite(eff, model.AssignCopy, p, n, lit(b, num, 1))
			call(b, num, g)
			return b.FieldRead(num, p, n)
		}), 1},
		{"passed", privateBody(t, func(b *model.BodyBuilder, ptr, num, eff model.OpHead, n, g model.SymIx) model.ValIx {
			p := b.ConstructObject(ptr, model.ObjectNew)
			b.FieldWrite(eff, model.AssignCopy, p, n, lit(b, num, 1))
			call(b, num, g, p)
			return b.FieldRead(num, p, n)
		}), 0},
		{"two", privateBody(t, func(b *model.BodyBuilder, ptr, num, eff model.OpHead, n, g model.SymIx) model.ValIx {
			p, q := b.ConstructObject(ptr, model.ObjectNew), b.ConstructObject(ptr, model.ObjectNew)
			b.FieldWrite(eff, model.AssignCopy, p, n, lit(b, num, 1))
			b.FieldWrite(eff, model.AssignCopy, q, n, lit(b, num, 2))
			return b.FieldRead(num, p, n)
		}), 2},
	}
	for _, c := range bodies {
		ds, err := derive.Group([]derive.Input{{Body: c.body}}, 1<<40, 0)
		require.NoError(t, err)
		d := ds[0]
		require.Equal(t, model.DeriveComplete, d.Head.Status, c.name)
		w := &work{max: 1 << 40}
		a := newFn(c.body, d, w)
		a.storageLocals()
		a.m = a.planMemory()
		a.solve()
		members := func() []map[objKey]bool {
			out := make([]map[objKey]bool, len(a.org.val))
			for v, s := range a.org.val {
				out[v] = map[objKey]bool{}
				for _, r := range a.closedSetMembers(s) {
					ob := a.org.os.rows[r]
					out[v][objKey{kind: ob.kind, op: ob.op}] = true
				}
			}
			return out
		}
		round1 := members()
		a.exposure()
		require.Len(t, a.exp.priv, c.private, c.name)
		a.pt = newPartitions(w)
		a.m = a.planMemory()
		a.solve()
		for v, m := range members() {
			for k := range m {
				require.True(t, round1[v][k], "%s: value %d's round-2 member %v is no round-1 member", c.name, v, k)
			}
		}
	}
}

// closedSetMembers is set s's members; none for an Open set.
func (a *fn) closedSetMembers(s setID) []uint32 {
	if _, open := a.org.ss.isOpen(s); open {
		return nil
	}
	return a.org.ss.at(s)
}
