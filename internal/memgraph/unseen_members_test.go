package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// baseRow is a base as a type's declaration names it: its package and its name.
type baseRow struct{ pkg, name string }

// declaredType is a type of one file, named as its file is.
type declaredType struct {
	pkg   string
	kind  model.TypeDeclKind
	flags model.DeclFlags
	class model.CodeClass
	bases []baseRow
}

// TestHoldUnseen_notStated: a file stored before the index stated what its types have from bases that are no code of the
// repository's own has no row saying so, which is not "none". Its base rows still name every base, so the types that
// reach one outside the repository's own code are known, with the base: not the ones whose bases are all its own.
func TestHoldUnseen_notStated(t *testing.T) {
	t.Parallel()
	class, source := model.TypeDeclClass, model.CodeClassSource
	files := []declaredType{
		{"Direct", class, 0, source, []baseRow{{"oz/Ownable", "Ownable"}}},
		{"Behind", class, 0, source, []baseRow{{"Mid", "Mid"}}},
		{"Mid", class, model.DeclAbstract, source, []baseRow{{"oz/Ownable", "Ownable"}, {"Face", "Face"}}},
		{"Copied", class, 0, source, []baseRow{{"lib/Owned", "Owned"}, {"lib/IOwned", "IOwned"}}},
		{"lib/Owned", class, model.DeclAbstract, model.CodeClassVendored, []baseRow{{"lib/Deep", "Deep"}}},
		{"lib/Deep", class, 0, model.CodeClassVendored, nil},
		{"lib/OfItsOwn", class, 0, model.CodeClassVendored, []baseRow{{"lib/Deep", "Deep"}}},
		{"lib/IOwned", model.TypeDeclInterface, 0, model.CodeClassVendored, nil},
		{"Face", model.TypeDeclInterface, 0, source, nil},
		{"Whole", class, 0, source, []baseRow{{"Own", "Own"}, {"Face", "Face"}}},
		{"Own", class, model.DeclAbstract, source, nil},
		{"Circle", class, 0, source, []baseRow{{"Circle", "Circle"}}},
		{"Alone", class, 0, source, nil},
	}
	ownable := query.UnseenMember{Base: "Ownable", Package: "oz/Ownable", Reason: "NotBuilt"}
	for _, c := range []struct {
		name string
		sem  model.UnitSemantics
		want map[string][]query.UnseenMember
	}{
		{"before it was stated", model.UnitStorageInPlace, map[string][]query.UnseenMember{
			"Direct": {ownable}, "Behind": {ownable}, "Copied": {{Base: "Owned", Package: "lib/Owned", Reason: "NotBuilt", Held: true}}}},
		{"stated, and none", model.UnitStorageInPlace | model.UnitInheritedStated, map[string][]query.UnseenMember{}},
		{"a language without it", 0, map[string][]query.UnseenMember{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			gr := &Graph{Decls: map[DeclKey]uint32{}, basesOf: map[string]basedType{}}
			for i, d := range files {
				b := model.NewFileBuilder(model.FileHeader{Semantics: c.sem, Class: d.class}, []uint32{0})
				name := d.pkg
				if len(name) > len("lib/") && name[:len("lib/")] == "lib/" {
					name = name[len("lib/"):]
				}
				key := model.KeyHash{byte(i + 1)}
				at := b.AddDecl(model.DeclSpec{Kind: model.DeclTypeDecl, Sub: uint8(d.kind), Parent: model.NoDecl, Name: b.String(name),
					Recv: model.NoStr, Key: key, Flags: d.flags, Type: model.NoType, Site: model.Site{End: 1}})
				for _, x := range d.bases {
					s := b.AddSym(model.SymType, b.String(x.pkg), b.String(x.name), model.NoStr, 0, model.NoStr, model.NoStr, model.NoStr, 0)
					ty := b.AddType(model.TypeSpec{Kind: model.TypeNamed, Elem: model.NoType, Key: model.NoType, Sym: s, Len: -1})
					b.AddDecl(model.DeclSpec{Kind: model.DeclBase, Sub: uint8(model.BaseExtends), Parent: at, Name: model.NoStr, Recv: model.NoStr, Type: ty})
				}
				gr.Decls[DeclKey{Unit: uint32(i), Key: key, Plane: KindDecl}] = uint32(i)
				gr.holdUnseen(uint32(i), uint32(i), d.pkg, b.Fragment())
			}
			got := map[string][]query.UnseenMember{}
			for _, u := range gr.unseen {
				require.True(t, u.is.NotRecorded)
				if bs := gr.outsideBases(u.key); len(bs) > 0 {
					got[u.is.Name] = bs
				}
			}
			require.Equal(t, c.want, got)
		})
	}
}
