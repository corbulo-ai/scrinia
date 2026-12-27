package store

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

type pairW struct {
	Row  uint32
	Why  model.Completeness
	Pad  uint8
	Line uint16
}

type pairR struct {
	Line uint16
	Why  model.Completeness
	New  uint8
	Row  uint32
}

type nestW struct {
	Unit []uint32
	Gone []uint16 // the reader does not know it
	Key  []uint64
}

type nestR struct {
	Key   []uint64
	Added []uint8 // the writer does not store it: zero rows of the table
	Unit  []uint32
}

// writtenSet is a table set as an older writer stored it.
type writtenSet struct {
	Head  uint32
	Old   uint16 // the reader does not know it
	Nodes nestW
	Pairs []pairW
	Compl []model.Completeness
	Flags []model.LocalFlags
	Mode  model.Completeness
	Off   []uint32
}

// readSet is the same table set as the reader holds it now: leaves reordered, removed and added.
type readSet struct {
	Mode  model.Completeness
	Nodes nestR
	Fresh uint64 // the writer does not store it
	Flags []model.LocalFlags
	Compl []model.Completeness
	Pairs []pairR
	Lone  []uint32 // the writer does not store it; its struct is no table (Off and Compl differ in rows)
	Off   []uint32
	Head  uint32
}

// writtenNames is the names an older writer states for writtenSet under the reader's type name, with its enum lines
// edited by edit.
func writtenNames(t *testing.T, edit func(string) string) *Names {
	text, err := namesText(reflect.TypeOf(writtenSet{}))
	require.NoError(t, err)
	s := strings.ReplaceAll(string(text), "writtenSet", "readSet")
	if edit != nil {
		s = edit(s)
	}
	n, err := parseNames([]byte(s))
	require.NoError(t, err)
	require.NotNil(t, n)
	return n
}

func writtenSection(t *testing.T) (*writtenSet, []byte) {
	w := &writtenSet{Head: 7, Old: 9, Mode: model.CompletenessOpen,
		Nodes: nestW{Unit: []uint32{1, 2, 3}, Gone: []uint16{4, 5, 6}, Key: []uint64{10, 20, 30}},
		Pairs: []pairW{{Row: 11, Why: model.CompletenessExact, Line: 3}, {Row: 12, Why: model.CompletenessOpen, Line: 4}},
		Compl: []model.Completeness{model.CompletenessExact, model.CompletenessClosedSet, model.CompletenessOpen},
		Flags: []model.LocalFlags{model.LocalAddressTaken | model.LocalCapturedWritten, model.LocalCaptured},
		Off:   []uint32{0, 1, 2, 3, 4}}
	b, err := EncodeSection(nil, w)
	require.NoError(t, err)
	return w, b
}

// TestViewByName: a section an older layout wrote is read by column name. A reordered column is found, a column the
// reader does not know is skipped, a column the section lacks is absent (zero rows of its table, or no rows and
// named by the binding), element fields are bound by name, and an unchanged column still shares the section's memory.
func TestViewByName(t *testing.T) {
	w, sec := writtenSection(t)
	bd, err := writtenNames(t, nil).bind(reflect.TypeOf(readSet{}))
	require.NoError(t, err)
	require.NotNil(t, bd)
	var r readSet
	require.NoError(t, bd.view(sec, reflect.ValueOf(&r).Elem()))

	require.Equal(t, uint32(7), r.Head)
	require.Equal(t, model.CompletenessOpen, r.Mode)
	require.Zero(t, r.Fresh)
	require.Equal(t, w.Nodes.Unit, r.Nodes.Unit)
	require.Equal(t, w.Nodes.Key, r.Nodes.Key)
	require.Equal(t, w.Compl, r.Compl)
	require.Equal(t, w.Flags, r.Flags)
	require.Equal(t, w.Off, r.Off)
	require.Equal(t, []pairR{{Row: 11, Why: model.CompletenessExact, Line: 3}, {Row: 12, Why: model.CompletenessOpen, Line: 4}}, r.Pairs)

	// absent: a table's column is its rows, zero; a column of a struct that is no table has no rows
	require.Equal(t, []uint8{0, 0, 0}, r.Nodes.Added)
	require.Empty(t, r.Lone)
	require.ElementsMatch(t, []string{"readSet.Fresh", "readSet.Nodes.Added", "readSet.Lone", "readSet.Pairs/New"}, bd.lacks)

	// zero copy where the stored bytes are the reader's
	inSection := func(p unsafe.Pointer) bool {
		return uintptr(p) >= uintptr(unsafe.Pointer(&sec[0])) && uintptr(p) < uintptr(unsafe.Pointer(&sec[0]))+uintptr(len(sec))
	}
	require.True(t, inSection(unsafe.Pointer(&r.Nodes.Key[0])))
	require.True(t, inSection(unsafe.Pointer(&r.Compl[0])))
	require.False(t, inSection(unsafe.Pointer(&r.Pairs[0])), "an element laid out otherwise is copied")
}

// TestViewEnumsByName: stored enum numbers and bits are mapped to the reader's by name. A name the reader does not
// know is the zero value, never another value; names in the reader's own order need no mapping.
func TestViewEnumsByName(t *testing.T) {
	_, sec := writtenSection(t)
	// the writer's Completeness was Invalid, ClosedSet, Vanished, Exact, Open: other numbers, and one name the
	// reader does not know (the stored 1, 2, 3 then mean ClosedSet, Vanished, Exact)
	n := writtenNames(t, func(s string) string {
		s = strings.Replace(s, "enum Completeness Invalid Exact ClosedSet Open\n", "enum Completeness Invalid ClosedSet Vanished Exact Open\n", 1)
		require.Contains(t, s, "Vanished")
		// the writer's LocalFlags bits were Captured, Gone, AddressTaken (the stored 1|4 and 2)
		s2 := strings.Replace(s, "bits LocalFlags AddressTaken Captured CapturedWritten Confined\n", "bits LocalFlags Captured Gone AddressTaken\n", 1)
		require.NotEqual(t, s, s2)
		return s2
	})
	bd, err := n.bind(reflect.TypeOf(readSet{}))
	require.NoError(t, err)
	var r readSet
	require.NoError(t, bd.view(sec, reflect.ValueOf(&r).Elem()))
	require.Equal(t, []model.Completeness{model.CompletenessClosedSet, model.CompletenessInvalid, model.CompletenessExact}, r.Compl)
	require.Equal(t, model.CompletenessExact, r.Mode, "a scalar's enum is mapped too")
	require.Equal(t, []model.LocalFlags{model.LocalCaptured | model.LocalAddressTaken, 0}, r.Flags)
	require.Equal(t, model.CompletenessClosedSet, r.Pairs[0].Why, "an element field's enum is mapped too")
	require.Equal(t, model.CompletenessExact, r.Pairs[1].Why)

	// an enum the writer only had fewer values of: the numbers are the reader's, nothing is mapped or copied
	n = writtenNames(t, func(s string) string {
		return strings.Replace(s, "enum Completeness Invalid Exact ClosedSet Open\n", "enum Completeness Invalid Exact ClosedSet\n", 1)
	})
	bd, err = n.bind(reflect.TypeOf(readSet{}))
	require.NoError(t, err)
	r = readSet{}
	require.NoError(t, bd.view(sec, reflect.ValueOf(&r).Elem()))
	require.Equal(t, uintptr(unsafe.Pointer(&r.Compl[0]))%8, uintptr(0))
	for _, s := range bd.stored {
		if s.to >= 0 && bd.p.leaves[s.to].name == "readSet.Compl" {
			require.True(t, s.same)
		}
	}
}

// TestOwnNamesBindNothing: a generation whose names are this code's own is read as written, with no binding.
func TestOwnNamesBindNothing(t *testing.T) {
	n, err := parseNames(ownNames)
	require.NoError(t, err)
	require.Nil(t, n)

	// names equal in content for one set (another set differs): that set binds to nothing
	text, err := namesText(reflect.TypeOf(readSet{}))
	require.NoError(t, err)
	other, err := parseNames(text)
	require.NoError(t, err)
	bd, err := other.bind(reflect.TypeOf(readSet{}))
	require.NoError(t, err)
	require.Nil(t, bd)
	// a set in no store layout (a language's own) the names do not hold is read as this code writes it; one of the
	// store's own layout is corrupt (TestLanguageSetOfAnotherStoreLayoutIsReadAsWritten)
	bd, err = other.bind(reflect.TypeOf(writtenSet{}))
	require.NoError(t, err)
	require.Nil(t, bd)
	_, err = other.bind(storedSets[0])
	require.ErrorIs(t, err, ErrCorrupt, "a store table set the generation's names do not hold")
}

type declsW struct {
	Kind []model.DeclKind
	Sub  []uint8
}

// TestViewSubByName: a Sub column holds the number of the enum its row's kind names, with no type of its own; it
// is mapped by that enum's names all the same. A name the reader does not know is 0.
func TestViewSubByName(t *testing.T) {
	w := &declsW{Kind: []model.DeclKind{model.DeclCallable, model.DeclCallable, model.DeclNamespace, model.DeclCallable},
		Sub: []uint8{1, 2, 0, 3}}
	sec, err := EncodeSection(nil, w)
	require.NoError(t, err)
	text, err := namesText(reflect.TypeOf(declsW{}))
	require.NoError(t, err)
	own := "enum CallableKind " + strings.Join(ownEnums["CallableKind"].names, " ") + "\n"
	require.Contains(t, string(text), own)
	// the writer's CallableKind was Invalid, Method, Gone, Function, …
	names := append([]string{"Invalid", "Method", "Gone", "Function"}, ownEnums["CallableKind"].names[3:]...)
	n, err := parseNames([]byte(strings.Replace(string(text), own, "enum CallableKind "+strings.Join(names, " ")+"\n", 1)))
	require.NoError(t, err)
	bd, err := n.bind(reflect.TypeOf(declsW{}))
	require.NoError(t, err)
	require.NotNil(t, bd)
	var r declsW
	require.NoError(t, bd.view(sec, reflect.ValueOf(&r).Elem()))
	require.Equal(t, w.Kind, r.Kind)
	require.Equal(t, []uint8{uint8(model.CallableMethod), 0, 0, uint8(model.CallableFunction)}, r.Sub)
}

// oldLibrary is model.AcrossLibrary's call, end and flags columns as format 146 and earlier stored them: flags in 8
// bits.
type oldLibrary struct {
	Call  []model.OpIx
	End   []model.LibraryEnd
	Flags []uint8
}

// TestViewWidensANarrowerBitSet: a generation that stored AcrossLibrary.Flags in 8 bits (format 146 and earlier)
// reads into the 16-bit column with every flag it stored, by name; the bits it did not have read zero. Any other
// width change stays a field the reader lacks.
func TestViewWidensANarrowerBitSet(t *testing.T) {
	text, err := namesText(reflect.TypeOf(oldLibrary{}))
	require.NoError(t, err)
	s := strings.ReplaceAll(string(text), "set store.oldLibrary oldLibrary", "set model.AcrossLibrary AcrossLibrary")
	plain := "c Flags 1\n"
	require.Contains(t, s, plain)
	s = strings.Replace(s, plain, "c Flags 1 :0:1:LibraryFlags\n", 1) +
		"bits LibraryFlags Deep FieldPath Later ToMemory Fresh VersionAssumed BelowResult BoundResult\n"
	n, err := parseNames([]byte(s))
	require.NoError(t, err)
	w := &oldLibrary{Call: []model.OpIx{4, 9}, End: []model.LibraryEnd{model.EndCallbackResult, model.EndMemory},
		Flags: []uint8{uint8(model.LibLater | model.LibBelowResult), uint8(model.LibBoundResult | model.LibDeep)}}
	sec, err := EncodeSection(nil, w)
	require.NoError(t, err)
	bd, err := n.bind(reflect.TypeOf(model.AcrossLibrary{}))
	require.NoError(t, err)
	var r model.AcrossLibrary
	require.NoError(t, bd.view(sec, reflect.ValueOf(&r).Elem()))
	require.Equal(t, []model.LibraryFlags{model.LibLater | model.LibBelowResult, model.LibBoundResult | model.LibDeep}, r.Flags)
	require.Equal(t, w.Call, r.Call)
	require.NotContains(t, bd.lacks, "AcrossLibrary.Flags", "the narrower bit set is read, not lacked")

	// a plain integer stored in another width is no enum: the reader lacks it (its values would be guesses)
	n, err = parseNames([]byte(strings.Replace(string(text), "set store.oldLibrary oldLibrary", "set model.AcrossLibrary AcrossLibrary", 1)))
	require.NoError(t, err)
	bd, err = n.bind(reflect.TypeOf(model.AcrossLibrary{}))
	require.NoError(t, err)
	require.Contains(t, bd.lacks, "AcrossLibrary.Flags")
}
