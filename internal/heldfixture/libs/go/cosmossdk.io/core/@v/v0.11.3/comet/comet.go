// Declarations of cosmossdk.io/core/comet at v0.11.3 (declarations only, no body).

package comet

import (
	p0 "context"
	p1 "time"
)

type BlockIDFlag int32

const BlockIDFlagAbsent BlockIDFlag = 1
const BlockIDFlagCommit BlockIDFlag = 2
const BlockIDFlagNil BlockIDFlag = 3
const BlockIDFlagUnknown BlockIDFlag = 0

type BlockInfo interface {
	GetEvidence() EvidenceList
	GetLastCommit() CommitInfo
	GetProposerAddress() []byte
	GetValidatorsHash() []byte
}
type BlockInfoService interface{ GetCometBlockInfo(p0.Context) BlockInfo }
type CommitInfo interface {
	Round() int32
	Votes() VoteInfos
}

const DuplicateVote MisbehaviorType = 1

type Evidence interface {
	Height() int64
	Time() p1.Time
	TotalVotingPower() int64
	Type() MisbehaviorType
	Validator() Validator
}
type EvidenceList interface {
	Get(int) Evidence
	Len() int
}

const LightClientAttack MisbehaviorType = 2

type MisbehaviorType int32

const Unknown MisbehaviorType = 0

type Validator interface {
	Address() []byte
	Power() int64
}
type VoteInfo interface {
	GetBlockIDFlag() BlockIDFlag
	Validator() Validator
}
type VoteInfos interface {
	Get(int) VoteInfo
	Len() int
}
