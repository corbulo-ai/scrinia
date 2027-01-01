// Package query is the one way into a held generation: a written query (a find or a follow) is
// run by a Reader and answered as a Section, a scoped piece of the held graph with the node or nodes that answer
// it, the places a trajectory breaks (each with its typed reason), and a frontier of handles a next query
// continues from. A large answer is paged, never cut. The held-graph engine (memgraph) implements Reader; this
// package does not import it.
package query

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Section is one answer: the query and its filters, the nodes and edges it holds, the node(s) answering it, its
// breaks and its frontier. Complete is true only with no break, no frontier and no node left out undecided.
type Section struct {
	Query    Query      `json:"query"`
	Nodes    []Node     `json:"nodes"`
	Edges    []Edge     `json:"edges"`
	Result   []string   `json:"result"`
	Breaks   []Break    `json:"breaks"`
	Frontier []Frontier `json:"frontier"`
	Complete bool       `json:"complete"`
	// TestCodeLeftOut is how many hops from production code into test code the question left out: a question about production code does not follow them unless it asks for test code
	// (Filters.TestCode). A hop left out is the question's choice, like its scope: no break, no frontier.
	TestCodeLeftOut int `json:"test_code_left_out"`
	// UndecidedLeftOut is, for a find asked for its matches only (its query states matchesOnly: the asker reads its
	// result, not where it is open), how many nodes it left out where its start predicate is undecided. Each is no
	// match and carries no break; an answer that left out any is not complete (an undecided node is never a no).
	UndecidedLeftOut int `json:"undecided_left_out,omitempty"`
	// BreaksLeftOut is, for a follow asked for its first breaks only (firstBreaks: the asker reads where the first stands
	// and how many there are), how many breaks it has beside those listed. It is not complete, as with all of them listed.
	BreaksLeftOut int `json:"breaks_left_out,omitempty"`
	// Verdict is a path question's verdict on its claim (path.go): set only on the answer of a follow that states a
	// claim, run on the held graph or on an earlier answer (a continuation is a part of an answer and states none).
	Verdict *Verdict `json:"verdict,omitempty"`
	// Trails are the answer's trajectory groups whose member edges it does not hold (trails.go): they are
	// listed when a consumer reads them (TrailMembers, Materialize); an answer encoded or named lists them first.
	Trails []Trail `json:"-"`
	// Routes are the routes of its results, when the question was asked for them (Written.Routes); nil: it was not.
	Routes *Routes `json:"-"`
}

// Ask is the kind of question.
type Ask string

// The asks.
const (
	AskOrigins Ask = "origins" // where the start's value comes from (backward)
	AskReach   Ask = "reach"   // where the start's value goes (forward)
	AskRoutes  Ask = "routes"  // every route the program registers, with its handlers and middleware
	AskGuards  Ask = "guards"  // what guards a function: the conditions its calls run under and the middleware in front of it
	// AskFind selects every node of the start's kinds its start predicate holds on, with no start node: its matches are the Section's result.
	AskFind Ask = "find"
	// AskFollow traverses the query's rules from its starts: a user's follow.
	AskFollow Ask = "follow"
	// AskNeighbours is the stored primitive neighbours: one hop of named edge families.
	AskNeighbours Ask = "neighbours"
	// AskAt is the stored primitive at(file:line): the innermost callable whose span holds the line and the ops
	// whose site starts on it are its result.
	AskAt Ask = "at"
	// AskInside is the stored primitive inside(callable): neighbours over owns, forward; each value and block it
	// owns carries its position (line, col) and its index in the callable (ix).
	AskInside Ask = "inside"
	// AskGroup groups an earlier answer's nodes by a key (Reader.Group): its result are the group nodes, each with
	// its key and count and member edges to the nodes it groups.
	AskGroup Ask = "group"
	// AskMinus is the set difference of answers (Minus): the first answer's results no other holds.
	AskMinus Ask = "minus"
	// AskIntersect is the set intersection of answers (Intersect): the results every answer holds.
	AskIntersect Ask = "intersect"
	// AskUnion is the set union of answers (Union): the results any answer holds.
	AskUnion Ask = "union"
	// AskMembers is the members of one group of a group answer (Members).
	AskMembers Ask = "members"
	// AskAggregate is the stored primitive aggregate(unit summaries) (Reader.Aggregate): one stored per-unit table,
	// each row a group node, and with fold the generation groups over them.
	AskAggregate Ask = "aggregate"
)

// Direction is the way a question walks the edges.
type Direction string

// The directions.
const (
	Backward Direction = "backward"
	Forward  Direction = "forward"
)

// Query is the question a Section answers: its ask, the written query that produced it (its name, or UserQuery for
// a user's query that names none, and the SHA-256 of its text), the starts it was given, the generation it reads
// and its filters. Starts are every node the query ran from, given or found by its start predicate; a find lists
// none here: its matches are its Result.
type Query struct {
	Ask        Ask      `json:"ask"`
	Name       string   `json:"name"`
	Hash       string   `json:"hash"` // hex SHA-256 of the query file's text (with the In answers' hashes when it names any)
	Starts     []string `json:"starts"`
	Generation string   `json:"generation"` // the generation's manifest address
	Filters    Filters  `json:"filters"`
	// Of are the answers this one was computed from, each by its AnswerHash: a group's earlier answer, a set
	// operation's operands in order. Empty for a question asked of the held graph.
	Of []string `json:"of,omitempty"`
	// In are the answers a written query's in predicates name (Written.In), each name with the answer's AnswerHash;
	// Hash covers them too, so a frontier handle continues only with the same answers.
	In map[string]string `json:"in,omitempty"`
	// Sinks are the nodes an origins or reach question was asked to arrive at (Written.Flow), by node ID.
	Sinks []string `json:"sinks,omitempty"`
	// Group is a group answer's spec, its defaults filled (AskGroup only).
	Group *GroupSpec `json:"group,omitempty"`
	// Aggregate is an aggregate answer's spec (AskAggregate only).
	Aggregate *AggregateSpec `json:"aggregate,omitempty"`
	// Each is, in the answer of a question to be asked start by start (Written.EachStart), that question. It is no part of
	// the answer's text: an answer read back from its text cannot be asked
	Each *Written `json:"-"`
}

// UserQuery is the name of a user's written query that states none.
const UserQuery = "user"

// Filters narrow a query: its scope, node kinds, edge kinds and attribute predicate. A node a filter excludes is
// a frontier of the answer. No filter is a number: a question carries no size.
type Filters struct {
	Scope     string     `json:"scope"`
	NodeKinds []NodeKind `json:"node_kinds"`
	EdgeKinds []string   `json:"edge_kinds"`
	Direction Direction  `json:"direction"`
	TestCode  bool       `json:"test_code"` // the question reads test code too (else it leaves hops into test code out)
	// Where is the attribute predicate the question is narrowed to, in the written notation ("": none). A node
	// it does not hold on, like one outside the scope or of a kind not listed, is a frontier, not a cut.
	Where string `json:"where,omitempty"`
	// Barrier is the predicate of the nodes the question's flow does not enter, in the written notation ("": none).
	// A barrier node reached is named and is a frontier; a start is gone on from all the same.
	Barrier string `json:"barrier,omitempty"`
}

// NodeKind is what a node stands for.
type NodeKind string

// The node kinds.
const (
	NodeValue  NodeKind = "value"  // a value of a repository callable: an op, or a merge of its derived facts
	NodeField  NodeKind = "field"  // a field declaration: every write and read of the field
	NodeGlobal NodeKind = "global" // a package variable declaration
	// NodeConstant is a package-level constant declaration: its uses are the literals folded from it.
	NodeConstant NodeKind = "constant"
	// NodeTypeDecl is a type declaration of the repository: its declared fields, bases and uses are its edges.
	NodeTypeDecl NodeKind = "type-declaration"
	// NodeCallable is a repository callable (a call-layer node): a break's stored callee, candidate or caller.
	NodeCallable NodeKind = "callable"
	// NodeExternal is a declaration outside the repository (a library callee) at the call layer.
	NodeExternal NodeKind = "external"
	// NodeRoute is a route registration: its method and full paths are attributes.
	NodeRoute NodeKind = "route"
	// NodeGroup is a group of an answer (AskGroup): a node of that answer only, never of the held graph. Its
	// attributes are its key, its count and its rank; its member edges reach the nodes it groups.
	NodeGroup NodeKind = "group"
	// NodeBlock is a block of a callable's control flow; NodePred one row of a branch's predicate tree.
	NodeBlock NodeKind = "block"
	NodePred  NodeKind = "pred"
)

// Node is one node of a Section. File and Line are set for a value at an op; a merge and a declaration node carry
// none. Handle is the node's handle: any answer's node is a subject for the next question.
type Node struct {
	ID     string   `json:"id"`
	Handle string   `json:"handle"`
	Kind   NodeKind `json:"kind"`
	Name   string   `json:"name"`
	File   string   `json:"file,omitempty"`
	Line   uint32   `json:"line,omitempty"`
	Attrs  []Attr   `json:"attrs"`
	// Basis is set when the node's place in the answer rests on something other than a typed fact: BasisName, a
	// name predicate decided it (a find matched it by name, a rule or end tested a name there).
	Basis string `json:"basis,omitempty"`
	// Starts are, in an answer asked from two or more starts, the starts whose own answer holds the node: the
	// indexes in Query.Starts of the starts the answer's edges lead from to it (a start reaches itself). Empty in an
	// answer from one start, and on a group node.
	Starts []int `json:"starts,omitempty"`
}

// BasisName is the basis of a node a name predicate decided .
const BasisName = "name"

// Attr is one attribute of a node.
type Attr struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// The attributes that name a call's callees: each callee's own key, and the name a library publishes it under where that is
// another (a second copy of the library in the checkout, whose declarations are keyed by their file's path). AttrCalleeOverload is, of a
// callee that shares its name with others, either name with its overload key in the place of its last part (model.Syms.Overload), in the
// form its language writes one: pkg.Type.sign(uint256,bytes32), pkg.Type.put(int,java.lang.String).
const (
	AttrCallee          = "callee"
	AttrCalleePublished = "calleePublished"
	AttrCalleeOverload  = "calleeOverload"
	// AttrCalleeOtherVersion is a callee of a library read at another version than the program has, not the language's own.
	AttrCalleeOtherVersion = "calleeOtherVersion"
)

// CalleeNames are the names a call's callees go by, own keys first, each once: the one place that answers whether a call is a
// call of a function named so. What a call's callees are, listed, counted or compared, is AttrCallee alone.
func (n Node) CalleeNames() []string {
	var out []string
	for _, attr := range []string{AttrCallee, AttrCalleePublished} {
		for _, a := range n.Attrs {
			if a.Name == attr && !slices.Contains(out, a.Value) {
				out = append(out, a.Value)
			}
		}
	}
	return out
}

// RuleNames are the names a table of library functions may have call n's callees under: CalleeNames, and of one that shares its name with
// others that with its parameters' types.
func (n Node) RuleNames() []string {
	out := n.CalleeNames()
	for _, a := range n.Attrs {
		if a.Name == AttrCalleeOverload && !slices.Contains(out, a.Value) {
			out = append(out, a.Value)
		}
	}
	return out
}

// Evidence is how an edge is known.
type Evidence string

// The evidences.
const (
	Exact     Evidence = "exact"     // a stored edge the value takes
	Candidate Evidence = "candidate" // one of a stored candidate set, not proven taken
)

// FrontPart parts the fields of a route's "front" attribute.
const FrontPart = "\x1f"

// CheckPart parts the fields of a collection's "checks" attribute, and CheckItem the items of a field that is a list.
const (
	CheckPart = "\x1f"
	CheckItem = "\x1e"
)

// Edge is one edge of a Section, in the question's direction: From is where the walk was, To where it went. Kind
// is the via of the rule that took it (display). Family, EdgeKind and Against name the held graph's own edge it
// is, independent of how the question walked it: its family, its edge kind (a call-layer, link, control or
// guard-of row), and whether it was walked against its stored direction (then the stored edge is To → From). A
// break's candidate is no held edge taken and names none of them.
type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Kind     string `json:"kind"`
	Family   string `json:"family,omitempty"`
	EdgeKind string `json:"edge_kind,omitempty"`
	Against  bool   `json:"against,omitempty"`
	// Made: the question made the edge — an indirect call's argument or result bound by the call's resolution, never a stored row.
	Made bool `json:"made,omitempty"`
	// Creation: the edge is a creation row — the function value is made at the source (its address taken, a
	// closure written, a function passed as a value), not called there.
	Creation bool     `json:"creation,omitempty"`
	Evidence Evidence `json:"evidence"`
	// Handle is set on a break's candidate only: the handle of the node it leads to, which the trajectory did not
	// reach and so is no node of the Section — a subject for `get` or a next question.
	Handle string `json:"handle,omitempty"`
	// Outside, on a break's candidate: it is a function of code outside the graph, of a library or of the language.
	Outside bool `json:"outside,omitempty"`
	// Slot is the operand position the stored row names, when HasSlot: on an edge of a family whose rows carry one
	// (SchemaFamily Slot: an operand, origins, library or effect-operand edge). The JSON form is "slot", present
	// exactly when HasSlot (Edge MarshalJSON).
	Slot    uint32 `json:"-"`
	HasSlot bool   `json:"-"`
	// Part is the place of the edge's value among the value parts of a text a call composes, when HasPart (a
	// library-flow edge from an argument whose place is stored, spec 7 S-7); Template: the edge's value is the text's
	// format, whose own text holds the constant fragments. The JSON form is "part", present exactly when HasPart.
	Part     uint32 `json:"-"`
	HasPart  bool   `json:"-"`
	Template bool   `json:"template,omitempty"`
	// Crossed are the decisions a contracted flow edge passes, in path order (Contract; family FlowContracted), as
	// CrossedText writes them (ParseCrossed reads them): text, so an edge stays a comparable value.
	Crossed string `json:"crossed,omitempty"`
	// Form names what the stored row states of the hop where its family says it (a network row's match form and host
	// basis: "Template, host Unknown").
	Form string `json:"form,omitempty"`
	// Exposure is, on a call's operand edge, how the objects of the operand stood before the call (the words of a memory
	// access's exposure attribute): "" where the operand may be no object, or the index does not say.
	Exposure string `json:"exposure,omitempty"`
}

// edgeFields is Edge without its methods: the fields its JSON form shares.
type edgeFields Edge

// edgeWire is Edge's JSON form: its fields, and its slot only where it has one.
type edgeWire struct {
	edgeFields
	Slot *uint32 `json:"slot,omitempty"`
	Part *uint32 `json:"part,omitempty"`
}

// MarshalJSON writes the edge with "slot" exactly when it has one.
func (e Edge) MarshalJSON() ([]byte, error) {
	n := len(edgeJSONFrame) + len(e.From) + len(e.To) + len(e.Kind) + len(e.Family) + len(e.EdgeKind) + len(e.Evidence) +
		len(e.Handle) + len(e.Crossed) + len(e.Form) + len(e.Exposure)
	if b, ok := e.appendPlain(make([]byte, 0, n)); ok {
		return b, nil
	}
	w := edgeWire{edgeFields: edgeFields(e)}
	if e.HasSlot {
		s := e.Slot
		w.Slot = &s
	}
	if e.HasPart {
		p := e.Part
		w.Part = &p
	}
	return json.Marshal(w)
}

// appendPlain appends the edge's JSON form, the bytes json.Marshal writes for its edgeWire, when every text field is
// plain (printable ASCII that encoding/json writes as is: no quote, backslash or HTML-escaped <, > or &); ok false
// otherwise, and the caller encodes it with encoding/json. Naming a path answer (AnswerHash) writes every member edge of
// every trajectory, and encoding/json's reflection over each was most of that.
func (e Edge) appendPlain(b []byte) ([]byte, bool) {
	for _, t := range []string{e.From, e.To, e.Kind, e.Family, e.EdgeKind, string(e.Evidence), e.Handle, e.Crossed, e.Form, e.Exposure} {
		if !plainJSON(t) {
			return b, false
		}
	}
	str := func(name, v string) {
		b = append(b, ',', '"')
		b = append(b, name...)
		b = append(b, '"', ':', '"')
		b = append(b, v...)
		b = append(b, '"')
	}
	flag := func(name string) {
		b = append(b, ',', '"')
		b = append(b, name...)
		b = append(b, `":true`...)
	}
	num := func(name string, v uint32) {
		b = append(b, ',', '"')
		b = append(b, name...)
		b = append(b, '"', ':')
		b = strconv.AppendUint(b, uint64(v), 10)
	}
	b = append(b, `{"from":"`...)
	b = append(b, e.From...)
	b = append(b, '"')
	str("to", e.To)
	str("kind", e.Kind)
	if e.Family != "" {
		str("family", e.Family)
	}
	if e.EdgeKind != "" {
		str("edge_kind", e.EdgeKind)
	}
	if e.Against {
		flag("against")
	}
	if e.Made {
		flag("made")
	}
	if e.Creation {
		flag("creation")
	}
	str("evidence", string(e.Evidence))
	if e.Handle != "" {
		str("handle", e.Handle)
	}
	if e.Template {
		flag("template")
	}
	if e.Crossed != "" {
		str("crossed", e.Crossed)
	}
	if e.Form != "" {
		str("form", e.Form)
	}
	if e.Exposure != "" {
		str("exposure", e.Exposure)
	}
	if e.HasSlot {
		num("slot", e.Slot)
	}
	if e.HasPart {
		num("part", e.Part)
	}
	return append(b, '}'), true
}

// edgeJSONFrame is an edge's JSON form with every field present and its texts empty: the most bytes appendPlain
// writes beside the texts.
const edgeJSONFrame = `{"from":"","to":"","kind":"","family":"","edge_kind":"","against":true,"made":true,"creation":true,` +
	`"evidence":"","handle":"","template":true,"crossed":"","form":"","exposure":"","slot":4294967295,"part":4294967295}`

// The printable ASCII range: encoding/json writes a byte of it as it is, but for the quote, the backslash and the
// HTML characters it escapes.
const (
	jsonPlainFirst = ' '
	jsonPlainLast  = '~'
)

// plainJSON reports whether encoding/json writes text t between its quotes as it is.
func plainJSON(t string) bool {
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c < jsonPlainFirst || c > jsonPlainLast || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return false
		}
	}
	return true
}

// LibrarySummariesAbsent is the library fact (attribute libSlice) of each call into a library in a generation whose
// library-call run failed at publication: what a summary would say of the call is not known. No summary says it.
const LibrarySummariesAbsent = "incomplete: the generation's library summaries are absent"

// LibraryOverridden is the library fact (attribute libSlice) of a call that names a library's function where one of the types making the
// call runs the repository's own in its place: what the summaries at the call say holds for the others alone.
var LibraryOverridden = "incomplete: " + model.ReasonOpenDispatch.String() + " (" + model.AboutOverridden + ")"

// Break is a node where a trajectory stops before an end: its typed kind and reason, and its
// far side: FarKey the one node the far side is about (the call, dispatch node, callable, declaration or op), Far
// its class — FarCandidates with the stored nodes there as Candidates (each an edge of evidence candidate, in id
// order; an empty list is "0 stored candidates"), or FarNoneStored when the generation stores nothing past FarKey.
type Break struct {
	At         string `json:"at"`
	Kind       string `json:"kind"`
	Reason     string `json:"reason"`
	Detail     string `json:"detail"`
	Paths      int    `json:"paths"`
	Far        string `json:"far"`
	FarKey     string `json:"far_key"`
	Candidates []Edge `json:"candidates"`
	// OtherModules are the interfaces of the repository at which alone it is open what runs, where nothing but a type of a module that
	// imports this one can be missing: no library the program uses can implement them. Of an open caller set it is the exported function that
	// only such a module can call too. Empty where anything else can be missing.
	OtherModules []string `json:"other_modules,omitempty"`
	// Followed: an open dispatch of which all that can run is known and among the candidates: every object it is called on is made in the
	// program. Which of them runs is not. RestOutside: one over a type that is not the repository's, where what the repository has for it
	// are the candidates, and whatever else runs is code outside. Both say what no path comes to, and nothing of a path that leads through
	// one of the candidates (query.Whole).
	Followed    bool `json:"followed,omitempty"`
	RestOutside bool `json:"rest_outside,omitempty"`
	// Said: the break says on what the answer rests and leaves nothing of it open: whoever reads the trajectories goes on past it.
	Said bool `json:"said,omitempty"`
	// LinesLost is how many lines of a file the parser did not understand, outside what it read as a function: an answer names the
	// longest loss first (800 lines of a router are not one gap among others). 0 for every other break.
	LinesLost int `json:"lines_lost,omitempty"`
}

// StartNotApart is the detail of a break at a start of a question that tells its starts apart (startsApart) where that
// was not done for it: nodes state it among their starts (Node.Starts) though its own run may not reach them.
const StartNotApart = "what this start reaches is not told apart from what the starts beside it reach"

// The far-side classes of a break.
const (
	FarCandidates = "candidates"
	FarNoneStored = "none_stored"
)

// Frontier is an edge the Section did not follow: the node it leads to and the handle a next query continues from.
// Exact: the handle carries the queued item whole (its call stack and part path), so the next Section holds what
// the uncut walk reaches from there; otherwise the next Section is a fresh question from the node.
type Frontier struct {
	At     string `json:"at"`
	Handle string `json:"handle"`
	Exact  bool   `json:"exact"`
}

// SchemaUnread is a statement of a schema source that was not read, and why.
type SchemaUnread struct{ Place, Why string }
