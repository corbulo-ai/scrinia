package memgraph

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"sync"
)

// The written queries: every question is a JSON file under queries/, decoded strictly into the Desc
// types. Enum values are the names the model's generated String() methods print; a file may define named values
// ("defs") and reuse them ("@name", "@file/name"), reuse a rule, end or break list ("use", with "except" and "set"),
// and take a whole query ("extends", "rules+", "lanes+", "set" by label). There are no parameters, templates or expressions.
// Every file is decoded and checked (CheckQueries) once, before the first question or load; a file that fails is
// the error of every Query and Load, never an empty answer.

//go:embed queries/*.json
var queryFiles embed.FS

// commonFile holds the defs and sub-queries every query file can name.
const commonFile = "common"

var (
	queriesOnce sync.Once
	queriesSet  *QuerySet
	queriesErr  error
)

// Query is the written query of the given name (its file queries/<name>.json).
func Query(name string) (*Desc, error) {
	qs, err := Queries()
	if err != nil {
		return nil, err
	}
	d, ok := qs.Descs[name]
	if !ok {
		return nil, fmt.Errorf("memgraph: no written query %q", name)
	}
	return d, nil
}

// Queries are every written query of the tree, decoded and checked against the schema.
func Queries() (*QuerySet, error) {
	queriesOnce.Do(func() {
		files, err := embeddedQueryFiles()
		if err != nil {
			queriesErr = err
			return
		}
		qs, err := DecodeQueries(files)
		if err != nil {
			queriesErr = err
			return
		}
		if err := qs.Check(); err != nil {
			queriesErr = err
			return
		}
		queriesSet = qs
	})
	return queriesSet, queriesErr
}

func embeddedQueryFiles() (map[string][]byte, error) {
	ents, err := fs.ReadDir(queryFiles, "queries")
	if err != nil {
		return nil, fmt.Errorf("memgraph: reading the written queries: %w", err)
	}
	files := map[string][]byte{}
	for _, e := range ents {
		b, err := queryFiles.ReadFile("queries/" + e.Name())
		if err != nil {
			return nil, fmt.Errorf("memgraph: reading query file %s: %w", e.Name(), err)
		}
		files[strings.TrimSuffix(e.Name(), ".json")] = b
	}
	return files, nil
}

// QuerySet is a decoded set of query files.
type QuerySet struct {
	Descs map[string]*Desc
	// Subs are the named sub-queries (common.json's subQueries), one value each so a question tabulates each once.
	Subs map[string]*SubQuery
	// Lanes are each query's declared lanes, in order (lane i is the name at i).
	Lanes map[string][]string
	files map[string]*qFile
}

// The file form. Fields that may hold a "@def" reference are kept raw and decoded where their type is known.
type qFile struct {
	name       string
	hash       string // hex SHA-256 of the file's text
	Name       string `json:"name"`
	Ask        string `json:"ask"`
	Direction  string `json:"direction"`
	MatchSites bool   `json:"matchSites"`
	Content    bool   `json:"content"`
	// StartsApart has each node's starts told apart where their trails share a node (desc.go).
	StartsApart bool `json:"startsApart"`
	// StartsAsOne has no node state the starts that reach it (desc.go).
	StartsAsOne bool `json:"startsAsOne"`
	// Kept names the lane whose facts the held graph keeps for later questions (desc.go KeptLane).
	Kept string `json:"kept"`
	// Last names the lanes followed after all others, for a bounded work (desc.go Last).
	Last       []string                   `json:"last"`
	Extends    string                     `json:"extends"`
	Lanes      []string                   `json:"lanes"`
	Defs       map[string]json.RawMessage `json:"defs"`
	SubQueries map[string]qSubQuery       `json:"subQueries"`
	NodeKinds  json.RawMessage            `json:"nodeKinds"`
	Start      *qStart                    `json:"start"`
	Scope      *Scope                     `json:"scope"`
	Rules      []json.RawMessage          `json:"rules"`
	RulesPlus  []json.RawMessage          `json:"rules+"`
	LanesPlus  []string                   `json:"lanes+"`
	EndsPlus   []json.RawMessage          `json:"ends+"`
	// BreaksPlus are breaks beside the extended query's: what this query's own answer leaves open and the other's does not.
	BreaksPlus []json.RawMessage `json:"breaks+"`
	Set        []qSet            `json:"set"`
	// Settled are edge shapes (as has): a value with one of them has none of the extended query's rules, ends and
	// breaks, only this query's own. For a value whose place in the answer this query's rules state whole.
	Settled   json.RawMessage   `json:"settled"`
	Ends      []json.RawMessage `json:"ends"`
	Breaks    []json.RawMessage `json:"breaks"`
	Otherwise *qOtherwise       `json:"otherwise"`
	Narrow    *qNarrow          `json:"narrow"`
	// Trajectories and Claim make a follow a path question (paths.go): its answer grouped by trajectory, its verdict.
	Trajectories string `json:"trajectories"`
	Claim        string `json:"claim"`
	// Assume are the assumptions a path question's verdict may rest on (query.Assumption): each stated on the verdict
	// with the breaks it was taken at.
	Assume []string `json:"assume"`
	// IfReturns: an unresolved verdict also says what it is if the calls on its paths return (query.Verdict IfReturns)
	IfReturns bool `json:"ifReturns"`
	// Here: the starts grouped by verdict (trajectories verdict) have those decided for this repository alone in groups of their own (query.HereGroup)
	Here bool `json:"here"`
	// StartArgument starts the query at argument n of each start, a call, instead of the call (desc.go).
	StartArgument *int `json:"startArgument"`
	// StartOperand starts the query at the value each start, an operation, uses at operand slot n (desc.go).
	StartOperand *int `json:"startOperand"`
	// StartFailing starts the query at the value that decides whether each start, an operation, fails (desc.go).
	StartFailing bool `json:"startFailing"`
	// StartSubject starts the query at the object each start, an operation, acts on (desc.go).
	StartSubject bool `json:"startSubject"`
	// StartEntry starts the query at the entry of each start, a callable: its entry block's start (desc.go).
	StartEntry bool `json:"startEntry"`
	// KeepEnds keeps as results only the end nodes carrying one of these end names (desc.go).
	KeepEnds []string `json:"keepEnds"`
	// StopUnlessEnds stops the traversal at the first node it names with none of these end names (desc.go).
	StopUnlessEnds []string `json:"stopUnlessEnds"`
	// StopPastStarts stops the traversal at the first node other than a start it reaches (desc.go).
	StopPastStarts bool `json:"stopPastStarts"`
	// StopAtBreak stops the traversal once a break is recorded (desc.go).
	StopAtBreak bool `json:"stopAtBreak"`
	// Contents asks for what the objects at the ends hold too (desc.go).
	Contents bool `json:"contents"`
	// ResultsOnly answers with the starts, results, breaks and frontier, not the paths (desc.go).
	ResultsOnly bool `json:"resultsOnly"`
	// FirstBreaks lists the breaks at the first place and counts the others (desc.go).
	FirstBreaks bool `json:"firstBreaks"`
	// MatchesOnly asks a find for its matches only: no break where its start predicate is undecided (desc.go).
	MatchesOnly bool `json:"matchesOnly"`
	// Group groups a find's matches: by, countDistinct and having (find_group.go).
	Group json.RawMessage `json:"group"`
	// Barrier is the node predicate of an origins or reach question's barrier: the nodes its flow does not enter
	// (desc.go).
	Barrier json.RawMessage `json:"barrier"`
	// All states that an origins or reach question is asked for its whole answer, and why (desc.go).
	All string `json:"all"`
}

// qNarrow narrows a query (ticket 1.12): a node outside the scope, of a kind not listed, or where the
// predicate does not hold, and a node reached over an edge kind not listed, is not gone on from: the question
// stops there and leaves a frontier handle (a stop by its own condition, never a break or a silent cut).
type qNarrow struct {
	Scope     *Scope          `json:"scope"`
	NodeKinds json.RawMessage `json:"nodeKinds"`
	EdgeKinds []string        `json:"edgeKinds"`
	Where     json.RawMessage `json:"where"`
}

type qSubQuery struct {
	Query         string            `json:"query"`
	Hop           []json.RawMessage `json:"hop"`
	StoredCallers bool              `json:"storedCallers"`
	// Record names the publication record that answers the sub-query instead of a query ("value-flow": the
	// callee query, flow_held.go flowAnswer); it takes no query and no hop
	Record string `json:"record"`
}

type qStart struct {
	Kinds json.RawMessage `json:"kinds"`
	When  json.RawMessage `json:"when"`
}

type qSet struct {
	Where struct {
		Via string `json:"via"`
	} `json:"where"`
	Stop *bool `json:"stop"`
	// Drop leaves the matched rules out of the extending query.
	Drop bool `json:"drop"`
	// Context sets the call context the matched rules apply in ("entered": a Pop rule taken only under a site a Push
	// entered, so the question stays inside the activation it started in).
	Context *string `json:"context"`
}

type qOtherwise struct {
	Endless bool            `json:"endless"` // Desc.Endless
	Kind    string          `json:"kind"`
	When    json.RawMessage `json:"when"`
	Unless  json.RawMessage `json:"unless"`
	InLanes []string        `json:"inLanes"`
}

type qRule struct {
	Via     string          `json:"via"`
	Family  string          `json:"family"`
	Adj     string          `json:"adj"`
	From    json.RawMessage `json:"from"`
	Edge    json.RawMessage `json:"edge"`
	To      json.RawMessage `json:"to"`
	Label   string          `json:"label"`
	Stop    bool            `json:"stop"`
	Break   *qArrivalBreak  `json:"break"`
	Carry   bool            `json:"carry"`
	Aside   bool            `json:"aside"`
	Object  string          `json:"object"`
	Member  string          `json:"member"`
	Pathed  bool            `json:"pathed"`
	InLanes []string        `json:"inLanes"`
	Lane    string          `json:"lane"`
	Context string          `json:"context"`
	Through *qHop           `json:"through"`
}

// qArrivalBreak is the break a rule's step records where it arrives (Rule.Break).
type qArrivalBreak struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Detail string `json:"detail"`
}

// qHop is a rule's second hop through a hub (Rule.Through).
type qHop struct {
	Family string          `json:"family"`
	Adj    string          `json:"adj"`
	Edge   json.RawMessage `json:"edge"`
	As     string          `json:"as"`
}

type qUse struct {
	Use    string `json:"use"`
	Except *struct {
		Families []string `json:"families"`
	} `json:"except"`
	Set   map[string]json.RawMessage `json:"set"`
	Lanes map[string]string          `json:"lanes"`
}

type qEnd struct {
	Name   string            `json:"name"`
	States map[string]string `json:"states"`
	Carry  map[string]string `json:"carry"`
	When   json.RawMessage   `json:"when"`
	Alone  bool              `json:"alone"`
	// Past: see EndRule.Past
	Past bool `json:"past"`
	// EntryMade: see EndRule.EntryMade
	EntryMade bool `json:"entryMade"`
	// EntryLibrary: see EndRule.EntryLibrary
	EntryLibrary bool `json:"entryLibrary"`
	// LibraryInput: see EndRule.LibraryInput
	LibraryInput bool `json:"libraryInput"`
	// Whole: see EndRule.Whole
	Whole bool `json:"whole"`
	// UnlessBuilt: see EndRule.UnlessBuilt
	UnlessBuilt bool `json:"unlessBuilt"`
	// MemberZero: see EndRule.MemberZero
	MemberZero bool `json:"memberZero"`
	// Reference: see EndRule.Reference
	Reference bool     `json:"reference"`
	InLanes   []string `json:"inLanes"`
	Context   string   `json:"context"`
}

type qBreak struct {
	Kind       string          `json:"kind"`
	Detail     string          `json:"detail"`
	Reason     string          `json:"reason"`
	FromNode   bool            `json:"fromNode"`
	FromEdge   bool            `json:"fromEdge"`
	FromEntry  bool            `json:"fromEntry"`
	When       json.RawMessage `json:"when"`
	Alone      bool            `json:"alone"`
	FarKey     json.RawMessage `json:"farKey"`
	Far        string          `json:"far"`
	FromFar    bool            `json:"fromFar"`
	FromAbsent bool            `json:"fromAbsent"`
	FromAttr   string          `json:"fromAttr"`
	Below      bool            `json:"below"`
	NoRead     bool            `json:"noRead"`
	CellEntry  string          `json:"cellEntry"`
	Candidates json.RawMessage `json:"candidates"`
	InLanes    []string        `json:"inLanes"`
	Context    string          `json:"context"`
	// CleanupOpen: BreakRule's
	CleanupOpen bool `json:"cleanupOpen"`
	// UnlessStoredCallers: BreakRule's
	UnlessStoredCallers bool `json:"unlessStoredCallers"`
	// UnlessHeldCell: BreakRule's
	UnlessHeldCell bool `json:"unlessHeldCell"`
}

type qStep struct {
	Via    string          `json:"via"`
	Family string          `json:"family"`
	Adj    string          `json:"adj"`
	Edge   json.RawMessage `json:"edge"`
	To     json.RawMessage `json:"to"`
}

type qHas struct {
	Family  string          `json:"family"`
	Adj     string          `json:"adj"`
	Edge    json.RawMessage `json:"edge"`
	To      json.RawMessage `json:"to"`
	ToOwner bool            `json:"toOwner"`
	Eq      json.RawMessage `json:"eq"`
}

type qNodePred struct {
	Kinds         json.RawMessage `json:"kinds"`
	Ops           json.RawMessage `json:"ops"`
	NotOps        json.RawMessage `json:"notOps"`
	Sources       json.RawMessage `json:"sources"`
	Origin        string          `json:"origin"`
	Origins       json.RawMessage `json:"origins"`
	Merge         string          `json:"merge"`
	All           json.RawMessage `json:"all"`
	None          json.RawMessage `json:"none"`
	Mem           json.RawMessage `json:"mem"`
	Parts         json.RawMessage `json:"parts"`
	Private       string          `json:"private"`
	Carried       string          `json:"carried"`
	Exits         json.RawMessage `json:"exits"`
	OwnerEntry    string          `json:"ownerEntry"`
	OwnerOpen     string          `json:"ownerOpen"`
	OwnerLoop     string          `json:"ownerLoop"`
	YieldCall     string          `json:"yieldCall"`
	Repo          string          `json:"repo"`
	DefOps        json.RawMessage `json:"defOps"`
	DefNone       json.RawMessage `json:"defNone"`
	DefHasNot     json.RawMessage `json:"defHasNot"`
	DefHas        json.RawMessage `json:"defHas"`
	IterSources   json.RawMessage `json:"iterSources"`
	WiringEntry   string          `json:"wiringEntry"`
	WiringEntries json.RawMessage `json:"wiringEntries"`
	WiringKinds   json.RawMessage `json:"wiringKinds"`
	Has           json.RawMessage `json:"has"`
	HasNot        json.RawMessage `json:"hasNot"`
	Sub           *qSubPred       `json:"sub"`
	Not           json.RawMessage `json:"not"`
	Name          json.RawMessage `json:"name"`
	In            json.RawMessage `json:"in"`
}

type qSubPred struct {
	Query   string   `json:"query"`
	Ends    []string `json:"ends"`
	Only    []string `json:"only"`
	Closed  string   `json:"closed"`
	Created string   `json:"created"`
}

type qEdgePred struct {
	Kinds    json.RawMessage `json:"kinds"`
	NotKinds json.RawMessage `json:"notKinds"`
	Aux      []string        `json:"aux"`
	AuxAll   []string        `json:"auxAll"`
	AuxNone  []string        `json:"auxNone"`
	AuxEnd   []string        `json:"auxEnd"`
	Flag     string          `json:"flag"`
	Slot     []uint32        `json:"slot"`
	Exact    string          `json:"exact"`
	// SlotIsLast: EdgePred's (an operand row only)
	SlotIsLast string `json:"slotIsLast"`
	Narrow     string `json:"narrow"`
}
