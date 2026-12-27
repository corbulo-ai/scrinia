package model

// Stage is a step of indexing.
type Stage uint8

// Stages.
const (
	StageInvalid   Stage = iota // zero value; never stored
	StageDiscover               // walking the checkout and classifying files
	StageParse                  // parsing a file
	StageResolve                // name and type resolution of a build unit
	StageTranslate              // translating a file's declarations or a callable's body
	StageDerive                 // computing derived facts of one function (before link, which reads them)
	StageLink                   // joining fragments
	StageAcross                 // derive across functions: per-function facts through memory
	StagePublish                // writing the generation
)
