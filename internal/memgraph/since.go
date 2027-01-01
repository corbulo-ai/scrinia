package memgraph

// recordSince is, by the name of a stored record's table or of one column of it ("Table.Column"), the first model version whose
// generations hold it, for each one that came after recordsAtFirst (testdata/columns_260.txt). A generation made before has no row in it,
// which says nothing: whoever reads the table asks stores first, and an answer without it is not complete.
// TestRecordSince fails for a table or a column that is in neither.
var recordSince = map[string]int{
	// StartRecord: what steps use and publish, what commands do, and the tests they run
	"Uses": 261, "UseSecrets": 261, "HeldSecrets": 261,
	"Publishes": 261, "PublishCredentials": 261, "PublishGaps": 261,
	"ChainCalls": 261, "ChainGaps": 261,
	"ContainerCalls": 261, "ContainerFiles": 261, "ContainerSets": 261, "ContainerGaps": 261,
	"SettingChanges": 261, "SettingReads": 261, "SettingBranches": 261, "SettingGaps": 261,
	"StartUnfollowed": 261, "TestRuns": 261, "TestPackages": 261,
	"CommandRuns": 266, "CommandRunPlaces": 266,
	// Body: the interfaces whose values become another interface's. What reads it asks each file whether it states them (UnitTurnsStated)
	"InterfaceTurns": 309,
	// Body: what its calls print, which each file states too (UnitPrintsStated)
	"Prints": 318,
	// StartRecord and the manifest: the programs the modules make, the features they are built with, and the addresses they declare
	"StartBuilds": 261, "StartBuildGaps": 261, "FeatureSets": 261,
	"Programs": 261, "FeatureLinks": 261, "DeclaredAddresses": 261,
	// LibraryCallRecord: the library functions code outside can call, and when a library function returns
	"LibraryEntries": 261, "LibrarySummaryConditions": 261, "LibrarySummaryValues": 261,
	// LibraryCallRecord: what a library function writes
	"LibrarySummaryStores": 265, "LibrarySummaryConditions.Store": 265,
	// a body's call arguments: the base constructor and the parameter an argument is written for
	"CallArgs.Base": 265, "CallArgs.Param": 265,
	// a function's registrations: the path put together of parts
	"AcrossWiring.PathParts": 268,
	// WiringRecord: what runs in front of a route and whether it refuses
	"WiringRecord.Front": 277, "WiringRecord.FrontFn": 277, "WiringRecord.FrontName": 277,
	// the language table: whether a value can be the address of a variable
	"Profile.VariableAddress": 306,
	"WiringRecord.FrontAt":    277, "WiringRecord.FrontRefuse": 277, "WiringRecord.FrontHow": 277,
	// what a table's checks say: the condition and the line of a constraint
	"PersistRecord.ConsCondition": 326, "PersistRecord.ConsPath": 326, "PersistRecord.ConsLine": 326,
	"SchemaConstraints.Condition": 326, "SchemaConstraints.Line": 326, "SchemaConstraintSpec.Condition": 326, "SchemaConstraintSpec.Line": 326,
	// and how a type comes to stand for another
	"Profile.Subtypes": 327,
}

// stores reports whether the generation was made by a version that stores each of the tables. Of one it does not store nothing is known.
func (gr *Graph) stores(tables ...string) bool {
	for _, t := range tables {
		since, ok := recordSince[t]
		if !ok {
			panic("memgraph: no version is stated for the table " + t)
		}
		if gr.g.Pointer.Model < since {
			return false
		}
	}
	return true
}
