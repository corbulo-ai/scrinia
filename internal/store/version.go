package store

import (
	"encoding/hex"
	"fmt"
	"reflect"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// FormatVersion is the blob format this code writes. It is tied to LayoutHash by TestFormatVersionMatchesLayout:
// changing a stored layout fails the test until the version is raised, so the stamp a consumer checks a
// generation against names the layout it was written in. Nothing in the indexer compares it. A reader and a writer open a
// generation of any format from NamedFormat on by the names its manifest states (ReadGeneration, OpenGeneration);
// a blob of any format from NamedFormat on is parsed (Parse).
const FormatVersion = 248

// storedSets are the table sets whose layout the store defines: the model's fragments and the store's records.
// A language's own sections are covered by the language version in each blob's header.
var storedSets = []reflect.Type{reflect.TypeOf(model.Body{}), reflect.TypeOf(model.FileFragment{}),
	reflect.TypeOf(model.UnitFragment{}), reflect.TypeOf(UnitRecord{}), reflect.TypeOf(ManifestRecord{}),
	reflect.TypeOf(FileTable{}),
	reflect.TypeOf(SizeRecord{}), reflect.TypeOf(model.Derived{}), reflect.TypeOf(DerivedRecord{}), reflect.TypeOf(DerivedOf{}), reflect.TypeOf(model.TypeSurface{}), reflect.TypeOf(model.LinkTable{}),
	reflect.TypeOf(model.LinkScan{}), reflect.TypeOf(LinkOutput{}), reflect.TypeOf(UnitDirectory{}),
	reflect.TypeOf(model.CallPortion{}), reflect.TypeOf(model.GenIndex{}), reflect.TypeOf(model.FieldAccessorSets{}),
	reflect.TypeOf(NoReturnScan{}), reflect.TypeOf(model.NoReturnExport{}), reflect.TypeOf(model.NoReturnPartFacts{}),
	reflect.TypeOf(model.MethodPostings{}), reflect.TypeOf(model.ValuePostings{}), reflect.TypeOf(model.ConstPostings{}), reflect.TypeOf(model.HierarchyPostings{}), reflect.TypeOf(model.NodeRequests{}),
	reflect.TypeOf(model.NodePortion{}), reflect.TypeOf(model.TypeEscapes{}), reflect.TypeOf(AccessorOutput{}),
	reflect.TypeOf(model.IndexKeys{}), reflect.TypeOf(model.ValuesTaken{}), reflect.TypeOf(CallsOutput{}), reflect.TypeOf(NodesOutput{}), reflect.TypeOf(model.PortionDigests{}), reflect.TypeOf(model.LayoutPostings{}), reflect.TypeOf(ScanOutput{}), reflect.TypeOf(model.LinkOutputTables{}), reflect.TypeOf(IncomingList{}),
	reflect.TypeOf(model.AcrossFacts{}), reflect.TypeOf(AcrossOf{}), reflect.TypeOf(AcrossOutput{}),
	reflect.TypeOf(model.AggregatePortion{}),
	reflect.TypeOf(model.CallLayer{}), reflect.TypeOf(model.ReachRecord{}), reflect.TypeOf(model.WiringRecord{}), reflect.TypeOf(model.SimilarityRecord{}), reflect.TypeOf(model.BelowRecord{}), reflect.TypeOf(model.NetworkRecord{}), reflect.TypeOf(ProjectManifestRecord{}), reflect.TypeOf(ExportRecord{}), reflect.TypeOf(model.LibraryCallRecord{}), reflect.TypeOf(model.AdvisoryRecord{}), reflect.TypeOf(model.CloserRecord{}), reflect.TypeOf(model.SyncRecord{}), reflect.TypeOf(model.PersistRecord{}), reflect.TypeOf(model.ValueFlowRecord{}), reflect.TypeOf(model.StartRecord{})}

// storedSet is storedSets by type: the sets whose layout the store defines (Names.bind).
var storedSet = func() map[reflect.Type]bool {
	out := make(map[reflect.Type]bool, len(storedSets))
	for _, t := range storedSets {
		out[t] = true
	}
	return out
}()

// LayoutHash is the hash of every stored layout (plans of storedSets, header and directory widths, and the names text
// they are stated by, enum and bit names included: layoutOf); computed from the code at init, so it cannot be stale.
var LayoutHash = mustLayout()

func mustLayout() string {
	h, err := layoutOf(ownNames, storedSets...)
	if err != nil {
		panic(fmt.Sprintf("store: a stored type has no valid layout: %v", err))
	}
	return h
}

// layout is LayoutHash as a blob's layout stamp holds it.
var layout = mustHex(LayoutHash)

func mustHex(s string) [32]byte {
	var out [32]byte
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(out) {
		panic("store: LayoutHash is not a SHA-256 hex digest")
	}
	copy(out[:], b)
	return out
}

// NewStamps returns the stamps of a blob written now by language lang (0 for a language-neutral blob).
func NewStamps(lang uint16) Stamps { return Stamps{Layout: layout, Lang: lang} }
