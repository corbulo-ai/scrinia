package typescript

import (
	"fmt"
	"reflect"

	"github.com/corbulo-ai/scrinia/internal/lang/artifact"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// secStubDecls is a stubDeclsRecord: where a stub record's declarations are, by published identity.
const secStubDecls = secSurface + 1

// stubDeclsRecord locates every declaration of a stub record by the identity consumers name it by: the fragment
// (its ordinal among the record's SecFile sections) and the declaration row.
type stubDeclsRecord struct {
	Decls struct {
		Kind            []model.SymKind
		Pkg, Recv, Name []model.StrIx
		Ord             []uint32
		Frag, Decl      []uint32
	}
	Strings model.Strings
}

// stubRecord is the translation of one package (or of the Standard types): the export surfaces of its entries
// (each named by its module identity), its declaration fragments and its type surfaces, every symbol published.
type stubRecord struct {
	surfaces []*surface
	frags    []*model.FileFragment
	types    []*model.TypeSurface
	decls    []stubDecl
}

// stubDecl is one declaration of a stub record: its published identity and where it is.
type stubDecl struct {
	sym        translate.SymSpec
	frag, decl uint32
}

// indexDecls lists fragment fi's declarations (of the checkout, before publishing) by their published identity:
// parameters, results, type parameters, imports and a type's bases are no declarations a consumer names.
func indexDecls(fi int, f *model.FileFragment, path string, h *stubHome) []stubDecl {
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	var out []stubDecl
	d := &f.Decls
	for i := range d.Kind {
		switch d.Kind[i] {
		case model.DeclParam, model.DeclResult, model.DeclTypeParam, model.DeclImport, model.DeclBase, model.DeclInvalid:
			continue
		case model.DeclTypeDecl, model.DeclField, model.DeclCallable, model.DeclVariable, model.DeclNamespace, model.DeclVariant:
		}
		s := translate.SymSpec{Kind: symKind(d.Kind[i], d.Sub[i]), Pkg: path, Name: at(d.Name[i]), Recv: at(d.Recv[i]), Ord: d.Ord[i]}
		out = append(out, stubDecl{sym: h.sym(s), frag: uint32(fi), decl: uint32(i)})
	}
	return out
}

// stubStamps are the stamps of a stub record: the language version is left zero, the artifact header records the
// translator's version instead (an edit of the language must not make every embedded record unreadable).
func stubStamps() store.Stamps { return store.NewStamps(uint16(ID)) }

// encode writes the record as a store blob.
func (r *stubRecord) encode() ([]byte, error) {
	b := store.NewBuilder(store.KindTypes, stubStamps())
	if err := addSurfaces(b, r.surfaces); err != nil {
		return nil, fmt.Errorf("adding surfaces: %w", err)
	}
	var idx stubDeclsRecord
	in := model.NewInterner(&idx.Strings)
	for fi, f := range r.frags {
		if err := b.Add(store.SecFile, uint32(fi), 0, f); err != nil {
			return nil, fmt.Errorf("adding fragment %d: %w", fi, err)
		}
	}
	for _, d := range r.decls {
		x := &idx.Decls
		x.Kind = append(x.Kind, d.sym.Kind)
		x.Pkg, x.Recv, x.Name = append(x.Pkg, in.Intern(d.sym.Pkg)), append(x.Recv, in.Intern(d.sym.Recv)), append(x.Name, in.Intern(d.sym.Name))
		x.Ord, x.Frag, x.Decl = append(x.Ord, d.sym.Ord), append(x.Frag, d.frag), append(x.Decl, d.decl)
	}
	for ti, t := range r.types {
		if err := b.Add(store.SecLink, uint32(ti), 0, t); err != nil {
			return nil, fmt.Errorf("adding type surface %d: %w", ti, err)
		}
	}
	if err := b.Add(secStubDecls, 0, 0, &idx); err != nil {
		return nil, fmt.Errorf("adding the declaration index: %w", err)
	}
	return b.Bytes()
}

// decodeStubSurfaces reads the entry surfaces of a stub record, by the names its artifact records (RecordNames).
func decodeStubSurfaces(data, names []byte) (map[string]*surface, error) {
	sfs, err := viewSurfacesNamed(data, names)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*surface, len(sfs))
	for _, sf := range sfs {
		out[sf.path] = sf
	}
	return out, nil
}

// RecordLayout identifies the layout of the language's own record sections a stub record holds (the export
// surfaces and the declaration index); the artifacts record it, and their staleness tests compare it.
func RecordLayout() string {
	return artifact.Layout(reflect.TypeOf(surfaceRecord{}), reflect.TypeOf(stubDeclsRecord{}))
}

// RecordNames is the names text of every table set a stub or Standard types record holds (the store's and the
// language's surface and declaration-index records): the artifacts record it (Header.Names), and their records are
// read by it whatever layout this build has (store.ParseNamed).
func RecordNames() ([]byte, error) {
	return store.NamesWith(reflect.TypeOf(surfaceRecord{}), reflect.TypeOf(stubDeclsRecord{}))
}

// stubFragments reads the declaration fragments of a stub record, in order, by the names its artifact records.
func stubFragments(data, names []byte) ([]*model.FileFragment, error) {
	b, err := store.ParseNamed(data, names)
	if err != nil {
		return nil, err
	}
	var out []*model.FileFragment
	for i, e := range b.Entries() {
		if e.Kind != store.SecFile {
			continue
		}
		var f model.FileFragment
		if err := b.View(i, store.SecFile, &f); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, nil
}

// viewStubDecls reads a stub record's declaration index: each published identity with its fragment and row.
func viewStubDecls(data, names []byte) (map[translate.SymSpec][2]uint32, error) {
	b, err := store.ParseNamed(data, names)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secStubDecls)
	if !ok {
		return nil, fmt.Errorf("%w: no declaration index", store.ErrCorrupt)
	}
	var r stubDeclsRecord
	if err := b.View(i, secStubDecls, &r); err != nil {
		return nil, err
	}
	x := &r.Decls
	out := make(map[translate.SymSpec][2]uint32, len(x.Kind))
	for k := range x.Kind {
		s := translate.SymSpec{Kind: x.Kind[k], Pkg: r.Strings.At(x.Pkg[k]), Recv: r.Strings.At(x.Recv[k]), Name: r.Strings.At(x.Name[k]), Ord: x.Ord[k]}
		out[s] = [2]uint32{x.Frag[k], x.Decl[k]}
	}
	return out, nil
}
