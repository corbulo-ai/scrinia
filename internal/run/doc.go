// Package run executes an index run as steps of content-keyed units and keeps its account: the ledger, the typed
// events and the run report.
//
// The cache is the truth and the ledger is the account. A unit's output (or its deterministic or internal failure)
// is written to the content-addressed cache under its input key before the ledger records it, so running a plan
// again reuses every finished unit: resume, retry and cache are one mechanism (O1). Index packages never log; they
// see a Unit, charge its work budget and report limit hits, and every observation is an Event sent to the sinks.
// run reads no clock of its own: the caller supplies one.
package run
