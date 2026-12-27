package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// WaitsRecorded reports a generation that records how long its calls wait (query.Reader WaitsRecorded): one whose names
// hold the roles that say so.
func (r *reader) WaitsRecorded() bool { return r.gr.g.StatesName(model.EffectWaitUnlimited) }

// SyncsRecorded reports a generation that records which calls sync a file, and flush a buffer (query.Reader SyncsRecorded): one
// whose names hold the roles that say so.
func (r *reader) SyncsRecorded() bool { return r.gr.g.StatesName(model.EffectSyncs) }
