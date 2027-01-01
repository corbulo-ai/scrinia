package memgraph

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// FamConstantOf is a literal value → the declaration node of the package-level constant of the repository it is
// folded from (its op's stored constant symbol, the key the held attribute constant shows). A load join of the
// stored declaration rows (the published files' Decls: a DeclVariable of sub-kind VariableConstant outside every
// callable) with the bodies' literal ops; a constant declared in a function, or outside the repository, has no node.
const FamConstantOf graphaccess.Family = 92

func init() {
	Families = append(Families, FamConstantOf)
	familyNames[FamConstantOf] = "constant-of"
	familyDecls[FamConstantOf] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindValue, KindDecl}}}
}

// constantRows interns a declaration node for every package-level constant of the published files, in file table
// order (FlagConstant; FlagConstOutside when its declaration states that code outside the repository may name it,
// set by nodeColumns from gr.constants), and appends the FamConstantOf row of every literal folded from one. Only the
// files their units' directories hold declarations of are read: a file whose translation failed publishes none, and
// a unit whose link failed has its declarations' absence recorded by the generation.
//
// The same pass reads the files' type declarations, declared fields and type uses (typedecls.go), their declared
// visibilities (visibility.go) and their imports (imports.go).
func (gr *Graph) constantRows(ctx context.Context, rows *[]row) error {
	gr.constants = map[uint32]bool{}
	gr.globals, gr.declValues, gr.valuesUnknown, gr.readOnly = map[uint32]bool{}, map[uint32]string{}, map[uint32]model.Reason{}, map[uint32]bool{}
	gr.aliasOf, gr.underlyingOf = map[uint32]string{}, map[uint32]string{}
	gr.typeKinds, gr.typeByKey, gr.fileImports = map[uint32]model.TypeDeclKind{}, map[string]uint32{}, map[uint32][]string{}
	gr.importsUnrecorded, gr.importTargets, gr.expansionsStated = map[uint32]bool{}, nil, map[uint32]bool{}
	gr.discardsStated = map[uint32]bool{}
	gr.printsUnstated = map[uint32]bool{}
	gr.stateEffects, gr.effectOf, gr.abstractType = map[uint32]model.StateEffect{}, map[model.KeyHash]model.StateEffect{}, map[uint32]bool{}
	gr.effectLangs, gr.constructorOf = map[model.LanguageID]bool{}, map[uint32]uint32{}
	gr.unseen, gr.basesOf = nil, map[string]basedType{}
	gr.buildConds, gr.declConds, gr.buildWhen = map[uint32]string{}, map[uint32]string{}, map[uint32]*catalog.BuildCondition{}
	gr.visibility, gr.visScope, gr.visUnknown = map[uint32]model.Visibility{}, map[uint32]string{}, map[uint32]model.Reason{}
	gr.signatureFacts = signatureFacts{params: map[uint32]*paramFact{}, docs: map[uint32]string{}, docsUnrecorded: map[uint32]bool{},
		sigCallables: map[uint32]bool{}, sigDeclared: map[uint32]bool{}, sigRows: map[uint32]bool{}, sigClosures: map[uint32]bool{}, sigModifiers: map[uint32]bool{}, exportNames: map[uint32][]string{}, argCounts: map[uint32]uint32{}, argForms: map[uint32][]string{}}
	var uses []typeUse
	under := map[uint32]underlying{}
	byKey := map[string]uint32{}
	ft := &gr.g.Manifest.Files
	declared := map[[2]uint32]bool{} // (unit, file ordinal) of every file its unit's directories hold declarations of
	for r := range ft.Path {
		u := ft.Unit[r]
		if u == model.NoIndex {
			continue
		}
		if _, ok := declared[[2]uint32{u, model.NoIndex}]; ok {
			continue
		}
		declared[[2]uint32{u, model.NoIndex}] = true
		if gr.g.LinkAbsent(u) != model.ReasonInvalid {
			continue // its link failed alone: the generation records its declarations' absence (store.LinkAbsent)
		}
		ds, err := gr.g.Directories(ctx, u)
		if err != nil {
			return fmt.Errorf("memgraph: the directories of unit %d: %w", u, err)
		}
		for _, d := range ds {
			for _, f := range d.Decls.File {
				declared[[2]uint32{u, f}] = true
			}
		}
	}
	for r := range ft.Path {
		u := ft.Unit[r]
		if u == model.NoIndex || !declared[[2]uint32{u, ft.File[r]}] {
			if err := gr.noteUndeclared(ctx, r); err != nil {
				return err
			}
			continue // no declaration of it is published (a file whose translation failed, or one declaring nothing)
		}
		f, err := gr.g.Fragment(ctx, store.FileRow{Path: ft.Strings.At(ft.Path[r]), Unit: u, Part: ft.Part[r], Key: ft.File[r]})
		if err != nil {
			return fmt.Errorf("memgraph: the declarations of file row %d: %w", r, err)
		}
		pkg, _, err := gr.g.UnitName(u)
		if err != nil {
			return err
		}
		gr.typeDecls(u, pkg, f, rows, &uses, under)
		if o := gr.g.Manifest.Units.Origin; int(u) >= len(o) || o[u] != model.CodeOriginLibrary {
			if gr.ownGoFile(r) {
				gr.ownIfaces.noteInterfaces(pkg, f)
			}
			if ft.Class[r] != model.CodeClassVendored {
				gr.ownTypes.noteTypes(ft.Lang[r], pkg, f)
			}
			gr.declVisibility(u, f) // a repository unit's: a library's declarations are named by its own rules
			gr.declEffects(u, f)
			gr.holdConstructors(u, f)
			gr.signatureRows(u, f, rows)
			gr.holdNameReach(u, f)
			gr.holdUnseen(u, uint32(r), pkg, f)
		}
		gr.fileImportRows(uint32(r), f)
		gr.holdBuildCond(uint32(r), f)
		if f.Header.Expansions == model.DeclaredExpansionsStated {
			gr.expansionsStated[uint32(r)] = true // expansions.go
		}
		if f.Header.Semantics&model.UnitPrintsStated == 0 {
			gr.printsUnstated[uint32(r)] = true // printed.go
		}
		if f.Header.Discards == model.DeclaredDiscardsStated {
			gr.discardsStated[uint32(r)] = true // discards.go
		}
		d := &f.Decls
		for x, k := range d.Kind {
			if k != model.DeclVariable || d.Name[x] == model.NoStr {
				continue
			}
			if p := d.Parent[x]; p != model.NoDecl && int(p) < len(d.Kind) && d.Kind[p] == model.DeclCallable {
				continue // declared in a function: no symbol outside it names it
			}
			gr.variableRow(u, f, x)
			if model.VariableKind(d.Sub[x]) != model.VariableConstant {
				continue
			}
			key := pkg + "." + f.Strings.At(d.Name[x])
			if p := d.Parent[x]; p != model.NoDecl && int(p) < len(d.Kind) && d.Name[p] != model.NoStr {
				key = pkg + "." + f.Strings.At(d.Name[p]) + "." + f.Strings.At(d.Name[x]) // a member constant: "T.c", as symKey
			}
			n := gr.intern(DeclKey{Unit: u, Key: d.Key[x], Plane: KindDecl})
			gr.constants[n] = gr.constants[n] || d.Flags[x]&model.DeclOutside != 0
			byKey[key] = n
		}
	}
	gr.holdOwnBases()
	gr.typeUseRows(uses, rows)
	gr.typeUnderlyings(under)
	gr.localParamRows(rows) // signatures.go
	for _, f := range gr.fns {
		if f == nil {
			continue
		}
		for i := range f.b.Ops.Kind {
			gr.argumentFacts(f, uint32(i)) // signatures.go
		}
	}
	if len(byKey) == 0 {
		return nil
	}
	for _, f := range gr.fns {
		if f == nil {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpLiteral {
				continue
			}
			s := uint32(f.b.Ops.B[i])
			if s >= uint32(len(f.b.Syms.Name)) {
				continue
			}
			if key, ok := symKey(f.b, model.SymIx(s)); ok {
				if n, ok := byKey[key]; ok {
					*rows = append(*rows, row{from: f.value(uint32(i)), to: n, fam: FamConstantOf})
				}
			}
		}
	}
	return nil
}
