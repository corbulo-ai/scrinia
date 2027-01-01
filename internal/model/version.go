package model

// ModelVersion is the version of this ontology. Every stored blob stamps it; a change to any stored record's
// meaning or layout increments it. It decides nothing in the indexer (no unit key holds it,
// conformance.TestNoStoredVersionInKeys): a reader and a writer read a generation of any version by the names it
// states (store.NamedFormat); the version is what the generation was written by, which a consumer compares with what
// its question needs.
const ModelVersion uint32 = 363

// ExposureVersion is the first model version from which a stored ExposureNone or ExposureGiven (Origins.Before,
// Returns.Before) may be believed. A writer before it did not count what a library's result or a box holds as given
// away with it, and took a caller's object of a library type that was missing for the function's own. When a version
// is renumbered in a merge, this one moves with it (TestExposureVersionIsInTheNumbering).
const ExposureVersion uint32 = 245

// EnvironmentNamesVersion is the first model version whose fragments hold no value of an environment file (withheld.EnvironmentFile) and tell
// which files are examples (ScopeExample). When a version is renumbered in a merge, this one moves with it, and ModelVersion is no lower
// (TestEnvironmentNamesVersion).
const EnvironmentNamesVersion = 264

// LanguageID identifies a source language. Its values are declared by the language packages, never here, so that
// language-neutral code cannot name a language.
type LanguageID uint16

// FrameworkID identifies a catalogue package (a library or framework). Its values are declared by the catalogue
// packages, never here.
type FrameworkID uint16

// Stamp records which versions produced a blob.
type Stamp struct {
	Model       uint32     // ModelVersion of the producer
	Lang        LanguageID // language whose translator produced the blob
	LangVersion uint32     // that language package's version
}

// CatalogueStamps lists the catalogue package versions a blob's facts depend on, one row per package.
type CatalogueStamps struct {
	Framework []FrameworkID // catalogue package
	Version   []uint32      // its version at production time
}
