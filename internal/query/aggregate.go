package query

import (
	"fmt"
	"slices"
)

// AggregateSpec is aggregate(unit summaries) ("Stored aggregate exposure"):
// one stored per-unit table of the units' aggregate portions read as a Section. Each stored row is a group node
// (KindGroup, as Reader.Group makes them) carrying its columns as attributes, with member edges to the sites the row
// stores and a keyed-by edge to its unit; with Fold, one generation group per row key besides, whose member edges
// are the unit groups of that key and whose columns are theirs summed. Nothing is counted again: the rows are read
// as stored.
type AggregateSpec struct {
	// Table is one of AggregateTables.
	Table string `json:"table"`
	// Unit narrows the read to the units of the package with this import path ("": every unit).
	Unit string `json:"unit,omitempty"`
	// UnitNode narrows the read to the one unit its handle names (a package built twice, for production and for its
	// tests, is two units of one import path); never given with Unit.
	UnitNode string `json:"unitNode,omitempty"`
	// Fold adds the generation groups.
	Fold bool `json:"fold,omitempty"`
	// Totals, with Fold, makes the generation groups the answer's result (the unit groups stay its nodes, each a
	// member of its generation group).
	Totals bool `json:"totals,omitempty"`
}

// The stored per-unit tables an aggregate reads (model.AggregatePortion).
const (
	AggFiles        = "files"        // AggregateFiles: per (language, file class) the files and their lines
	AggCalls        = "calls"        // CallCensus: per (language, file class, census kind) the call rows and sites
	AggMetrics      = "metrics"      // FunctionMetrics: per callable with a body its kind, parameters and fan-out
	AggEdges        = "edges"        // UnitEdges with EdgeSites: per (file class, target) the call sites reaching it
	AggEffects      = "effects"      // EffectRows with EffectSites: per (file class, label, library) the labelled call ops
	AggUnclassified = "unclassified" // UnclassifiedLibraries: per (file class, library) the unlabelled library call ops
	AggKeyReads     = "keyreads"     // KeyReads: per call op reading an environment variable by key, the key
	AggTagKeys      = "tagkeys"      // TagKeys: per struct field a configuration tag binds, the variable name
	AggTests        = "tests"        // TestShapes: per callable the test runner calls, its role and labelled ops
	AggCounts       = "counts"       // AggregateCounts: the unit's fixed counts
)

// AggregateTables are the tables an aggregate may name.
var AggregateTables = []string{AggFiles, AggCalls, AggMetrics, AggEdges, AggEffects, AggUnclassified, AggKeyReads, AggTagKeys,
	AggTests, AggCounts}

// Check refuses an aggregate naming no table of AggregateTables.
func (a AggregateSpec) Check() error {
	if !slices.Contains(AggregateTables, a.Table) {
		return Refuse(InvalidArguments, fmt.Errorf("aggregate: %q is no table: %v", a.Table, AggregateTables))
	}
	if a.Totals && !a.Fold {
		return Refuse(InvalidArguments, fmt.Errorf("aggregate: totals are the fold's groups: give fold"))
	}
	if a.Unit != "" && a.UnitNode != "" {
		return Refuse(InvalidArguments, fmt.Errorf("aggregate: a read names a package (unit) or one unit (unitNode), not both"))
	}
	return nil
}
