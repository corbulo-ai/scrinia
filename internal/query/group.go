package query

import (
	"errors"
	"fmt"
	"strings"
)

// GroupSpec is how a group answer groups an earlier answer (Reader.Group): the key (By), which nodes of the answer
// it groups (Over), and the stable order of the groups (Order, Direction). No field is a number: every group is
// delivered, a large answer paged.
type GroupSpec struct {
	// By is the key: GroupFile, GroupUnit, GroupOwner, GroupCallee, GroupCallFiles, GroupKind, a held attribute ("attr:<name>") or
	// held name ("name:<of>") of the grouped nodes, a trajectory key (GroupEnd, GroupStartEnd: path.go) or
	// GroupCohort (path.go), which group over the answer's nodes only.
	By string `json:"by"`
	// Over is GroupOverResult (the earlier answer's result) or GroupOverNodes (every node of it).
	Over string `json:"over"`
	// Order is GroupOrderCount (by member count) or GroupOrderKey (by the key's text, numerically for a numeric
	// attribute); ties are broken by the key's id (a held node's id, else its text), always ascending.
	Order string `json:"order"`
	// Direction is GroupAsc or GroupDesc.
	Direction string `json:"direction"`
}

// The keys a group may name besides a held attribute or name.
const (
	GroupFile   = "file"   // the file a callable is declared in, a value's or block's callable's file, a file itself
	GroupUnit   = "unit"   // the build unit of a repository callable, of a local node's callable, of a file row, a unit itself
	GroupOwner  = "owner"  // the callable that owns a value, a block or another local node
	GroupCallee = "callee" // each callable or external declaration a call value's call rows reach
	GroupKind   = "kind"   // the node's Section kind
	// GroupCallFiles is a call value's pair of files: its own callable's file and the file of each repository
	// callable its call rows reach, through a dispatch node to each of its candidates (keyed-by the first, a target
	// edge to the second); a callee with no file (a
	// library's) gives no pair, and a call whose callees are open is a break. A pair a dispatch candidate makes is a
	// group of its own, its key ending in CallFilesDispatch; a candidate in test code makes no pair of production
	// code's call.
	GroupCallFiles = "call-files"
	// CallFilesDispatch ends the key of a GroupCallFiles group whose calls may dispatch to the second file's code
	// (a candidate of a dispatch node), not name it.
	CallFilesDispatch = "~dispatch"
	// GroupAttrPrefix and GroupNamePrefix name a held attribute and a held name (the name predicate's of).
	GroupAttrPrefix = "attr:"
	GroupNamePrefix = "name:"
)

// The other fields' values.
const (
	GroupOverResult = "result"
	GroupOverNodes  = "nodes"
	GroupOrderCount = "count"
	GroupOrderKey   = "key"
	GroupAsc        = "asc"
	GroupDesc       = "desc"
)

// The answer-local families of a group answer: group → each node it groups, group → its key's held node.
const (
	FamilyMember  = "member"
	FamilyKeyedBy = "keyed-by"
	// FamilyTarget is an aggregate's unit edge row → the repository unit the row's calls and imports reach.
	FamilyTarget = "target"
)

// The attributes of a group node.
const (
	GroupAttrBy         = "by"         // the spec's key, as written
	GroupAttrKey        = "key"        // the key's value: a held node's Section name, an attribute's value, or GroupNoKey
	GroupAttrCount      = "count"      // the nodes it groups
	GroupAttrRank       = "rank"       // its place in the answer's order, from 1
	GroupAttrCountExact = "countExact" // yes when the answer is complete, no when count is a lower bound
	// GroupAttrCountDistinct is, on a find's group that states countDistinct, how many distinct values of that key
	// its members hold
	GroupAttrCountDistinct = "countDistinct"
)

// GroupNoKey is the key of the group of nodes that carry no value of the key (a value has no callee, an external
// declaration no file): stated, never dropped. It is ordered after every other group.
const GroupNoKey = "(none)"

// Normal is g with its defaults filled (Over result; Order count; Direction descending by count, ascending by key),
// or a refusal naming what is wrong. Whether By names a key the held graph has is the reader's to check.
func (g GroupSpec) Normal() (GroupSpec, error) {
	bad := func(format string, args ...any) (GroupSpec, error) {
		return g, Refuse(InvalidArguments, fmt.Errorf("group: "+format, args...))
	}
	switch {
	case g.By == "":
		return bad("no key: by names one")
	case strings.ContainsFunc(g.By, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }):
		return bad("key %q holds white space", g.By)
	}
	switch {
	case pathKey(g.By) && g.Over == "":
		g.Over = GroupOverNodes // a trajectory groups the nodes on its paths
	case pathKey(g.By) && g.Over != GroupOverNodes:
		return bad("key %s groups the nodes on a trajectory's paths: over %s, not %q", g.By, GroupOverNodes, g.Over)
	case g.Over == "":
		g.Over = GroupOverResult
	case g.Over == GroupOverResult, g.Over == GroupOverNodes:
	default:
		return bad("over %q: result or nodes", g.Over)
	}
	switch g.Order {
	case "":
		g.Order = GroupOrderCount
	case GroupOrderCount, GroupOrderKey:
	default:
		return bad("order %q: count or key", g.Order)
	}
	switch g.Direction {
	case "":
		g.Direction = GroupDesc
		if _, cohort := CohortKey(g.By); g.Order == GroupOrderKey || cohort {
			g.Direction = GroupAsc // a cohort answer leads with its smallest groups: the outliers
		}
	case GroupAsc, GroupDesc:
	default:
		return bad("direction %q: asc or desc", g.Direction)
	}
	return g, nil
}

// ErrAnswerLocal marks a refusal of an answer-local node (a group) where a node of the held graph is needed.
var ErrAnswerLocal = errors.New("a group is a node of the answer that made it, not of the held graph")
