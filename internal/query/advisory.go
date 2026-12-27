package query

// AdvisoryFact is one advisory on a node of an answer, as the held attribute advisoryFact writes it
// (JSON, decoded strictly): the advisory's ids, aliases, fixed versions and severities as the OSV report states
// them, the dependency version it is against as the library units name it, and the package and symbol it names
// (none: the module or package as a whole). On a repository callable, Reach and Via say how a call of it reaches the
// advisory through the call's library summary. On the generation node, Absent is why the generation holds no place
// for it (a model.Reason name: MissingDependency, the version is not held; LibraryBodyNotImported, no repository code
// imports its package; Configuration, no unit of its package declares the symbol; NotBuilt, no library units of its
// ecosystem are built).
type AdvisoryFact struct {
	Ecosystem        string   `json:"ecosystem"`
	Module           string   `json:"module"`
	Version          string   `json:"version"`
	IDs              []string `json:"ids"`
	Aliases          []string `json:"aliases"`
	Fixed            []string `json:"fixed"`
	Severity         string   `json:"severity"`         // the highest CVSS base score; "" when none scores it
	DatabaseSeverity string   `json:"databaseSeverity"` // a GitHub advisory severity; "" when none
	Package          string   `json:"package"`
	Symbol           string   `json:"symbol"`
	Absent           string   `json:"absent"`
	Reach            string   `json:"reach"` // on a repository callable: "reached" by a call of it, or "open" (possibly reached)
	Via              string   `json:"via"`   // the affected callable or package the call's library summary meets
}
