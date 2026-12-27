package store

import "github.com/corbulo-ai/scrinia/internal/model"

// AcrossOf is the first section of an across blob (SecAcrossOf): the body part whose bodies' across facts it holds.
// Two parts with identical bodies have distinct across blobs, each owned by one unit.
type AcrossOf struct {
	Part Addr
}

// AcrossOutput is one derive across part unit's output (section SecAcrossOutput): the part's across blob (settled
// in the run cache as a Publish sub-unit until published) with its run-cache key, the catalogue lookups its groups
// keyed on, and its counters.
type AcrossOutput struct {
	Head       BlobRef
	Lookups    AcrossLookups
	Counts     CounterRows
	Strings    model.Strings
	Entries    EntryPortion // the part's entries: its registered handlers with their routes
	Makers     MakerPortion // the part's router makers: per callable handed a router, the item that made it
	Nodes      AcrossNodeReads
	Unresolved AcrossUnresolved
}

// AcrossUnresolved are the groups of a derive across part recorded unresolved at their work budget (their bodies
// Absent, reason Budget), in group order: per group its label (Strings) and the work it charged when it stopped. The
// unit holds only while each group's budget is below that charge, where it would stop again.
type AcrossUnresolved struct {
	Group []model.StrIx
	Work  []uint64
}

// AcrossNodeReads are the node portions a derive across part read for its entries by implementation,
// sorted by package and type: per interface the digest of the portions holding its nodes (their addresses, or why
// one is absent). The unit holds while every digest is what the source gives now.
type AcrossNodeReads struct {
	Pkg    []model.StrIx // the interface's package (Strings)
	Type   []model.StrIx // its name
	Digest []model.KeyHash
}

// AcrossLookups are the catalogue lookups of a derive across part's groups, sorted by key: per library callee
// looked up (catalog.Key of the callee) the rule digest it read, the zero hash for a miss. The unit holds while
// every digest is what the catalogue gives now.
type AcrossLookups struct {
	Key    []model.KeyHash
	Digest []model.KeyHash
}

// BlobRef names a blob settled in the run cache as a Publish sub-unit: its address and its run-cache key.
type BlobRef struct {
	Addr Addr
	Key  Addr
}

// ReadAcrossOutput views a derive across part unit's output.
func ReadAcrossOutput(out []byte) (*AcrossOutput, error) {
	b, err := Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(SecAcrossOutput)
	if !ok {
		return nil, corrupt("no across output section")
	}
	var r AcrossOutput
	if err := b.View(i, SecAcrossOutput, &r); err != nil {
		return nil, err
	}
	if len(r.Lookups.Key) != len(r.Lookups.Digest) {
		return nil, corrupt("across output: %d lookups but %d digests", len(r.Lookups.Key), len(r.Lookups.Digest))
	}
	if len(r.Unresolved.Group) != len(r.Unresolved.Work) {
		return nil, corrupt("across output: %d unresolved groups but %d charges", len(r.Unresolved.Group), len(r.Unresolved.Work))
	}
	for _, s := range r.Unresolved.Group {
		if int(s) >= r.Strings.Len() {
			return nil, corrupt("across output: unresolved group label %d of %d strings", s, r.Strings.Len())
		}
	}
	return &r, nil
}
