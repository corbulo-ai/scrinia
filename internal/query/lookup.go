package query

// The stored-table lookups' rows (file, scan, coverage): no traversal, so no edge, break or frontier.

// Unit names one build unit exactly: its import path, configuration and variant (a package and its test variant
// share the import path; the variant tells them apart).
type Unit struct {
	Path    string `json:"path"`
	Config  string `json:"config"`
	Variant string `json:"variant"`
}

// FileRow is one row of a generation's file table: a file, the build unit owning it, its class and its lines.
type FileRow struct {
	Path     string `json:"path"`
	Unit     *Unit  `json:"unit,omitempty"` // nil: a census row no unit claims (a skipped or data-only file)
	Class    string `json:"class"`          // the file's code class (Source, Test, Generated, …)
	Lines    uint32 `json:"lines"`
	NonBlank uint32 `json:"non_blank"` // lines holding anything but white space
}

// CoverageRow is one row of a generation's coverage table: a stage, a label and its count.
type CoverageRow struct {
	Stage string `json:"stage"`
	Label string `json:"label"`
	N     int64  `json:"n"`
}
