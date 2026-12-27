// Package conformance holds the mechanical checks of the index build rules: the import rules (R1), language and
// framework names outside their packages (R2), the shape of stored records (R3), exhaustive switches over model
// enums, primitive coverage, the capability ledger, and the docs rule (every doc generated, tested or a dated
// slice note, with CHANGING.md the one hand-kept exception, reviewed each slice under TR6), and the readers' no-walk
// gate (no walking and no depth, hop or step limit; nowalk_test.go). It contains tests only.
package conformance
