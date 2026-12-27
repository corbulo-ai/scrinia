package store

import "github.com/corbulo-ai/scrinia/internal/model"

// CallsOutput is one calls unit's output (section SecCalls): its unit's forward and reverse call-layer portions
// (KindCallLayer) and its counters.
type CallsOutput struct {
	Forward Addr
	Reverse []Addr // the reverse portion's shards, in callable order
	Counts  CounterRows
	Strings model.Strings
}

// NodesOutput is one nodes unit's output (section SecNodesOutput): its node portion (KindPortion, SecNodePortion) and
// its counters (the called nodes it built and their candidates).
type NodesOutput struct {
	Portion Addr
	Counts  CounterRows
	Strings model.Strings
}
