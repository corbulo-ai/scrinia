package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// claimsSince is the first model version whose effect operands say what an assertion claims (model.EffectClaim…), in any
// language.
const claimsSince = 252

// ClaimsRecorded reports a generation that records what the assertions of code in language claim (query.Reader
// ClaimsRecorded). One whose names hold the last kind of claim was made by code that knew them all; an older one records
// those of the languages that had them then, which only the languages' packages say (NewReaderOf). The reader of a graph
// that was not told (NewReader) takes them for not recorded.
func (r *reader) ClaimsRecorded(language string) bool {
	return claimsRecorded(r.gr.g.Pointer.Model, r.gr.g.StatesName(model.EffectClaimApproximately), r.claimsSince, language)
}

// claimsRecorded is ClaimsRecorded of a generation of model version made, whose names hold the last kind of claim or not.
// A language since states nothing of has no assertion whose claim is known, in any index: no gap of its age says more.
func claimsRecorded(made int, last bool, since map[string]int, language string) bool {
	return made >= claimsSince && (last || since != nil && made >= since[language])
}

// loopsSince is the first model version whose derived facts say which blocks each loop holds (model.LoopMembers).
const loopsSince = 214

// LoopsRecorded reports a generation that records its loops' blocks (query.Reader LoopsRecorded).
func (r *reader) LoopsRecorded() bool { return r.gr.g.Pointer.Model >= loopsSince }

// checksSince is the first model version whose predicate rows name the field reads they test (model.PredTable.Read).
const checksSince = 216

// ChecksRecorded reports a generation that records the field reads its tests make (query.Reader ChecksRecorded).
func (r *reader) ChecksRecorded() bool { return r.gr.g.Pointer.Model >= checksSince }

// patternFlagsSince is the first model version whose literals of Ruby's patterns have the flags written behind them.
const patternFlagsSince = 281

// PatternFlagsRecorded reports a generation that has the flags of Ruby's patterns (query.Reader PatternFlagsRecorded).
func (r *reader) PatternFlagsRecorded() bool { return r.gr.g.Pointer.Model >= patternFlagsSince }
