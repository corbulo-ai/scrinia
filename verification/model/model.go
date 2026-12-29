// Package model is the one form of a model of code: what is remembered, the steps of each function,
// what should hold, and what is not known. The bindings make it from the answers of the graph; whoever runs it reads it from
// here, so it says nothing of how it is run. It is the graph of steps, with its loops, and never a list of ways through it.
//
// A model is of a chain, not of a function: it holds every procedure from where a value, a lock or an opened thing comes from
// to the place where it matters. What crosses a call crosses it in both directions: what is passed goes in (Run.Passes, to
// Procedure.Takes), a result comes back (Way.Gives, to Run.Gives), and so does a failure (a way of the kind Raise that leaves
// the callee, to the way of that kind that leaves the caller's block at the step). What is written needs no crossing: the
// states are the model's, and which object a step writes is a value, which is passed or given as any other.
package model

import (
	"encoding/json"
	"fmt"
)

// Model is made from one row of one query, or from several whose checks stand on one chain. Every item of it names the
// object of the graph it came from.
type Model struct {
	From       []From       `json:"from"`
	State      []State      `json:"state,omitempty"`
	Procedures []*Procedure `json:"procedures,omitempty"`
	Checks     []Check      `json:"checks,omitempty"`
	Open       []Open       `json:"open,omitempty"`
	// Lacks is, in Open, what of the row is not known and so has no check here: what holds of the checks is not all of it.
	Lacks []int `json:"lacks,omitempty"`
}

// From is a row that a model came from.
type From struct {
	Query      string          `json:"query"`
	Variables  json.RawMessage `json:"variables,omitempty"`
	Generation int             `json:"generation"`
	Row        []Subject       `json:"row"` // the objects of the row
}

// Subject is an object of the graph. An answer that is given for it is found by it again, so it says what the graph calls
// the object by: its ID within the generation, and across generations the Key of its function.
type Subject struct {
	Type  string `json:"type"`
	ID    string `json:"id,omitempty"`
	Key   string `json:"key,omitempty"`
	Name  string `json:"name,omitempty"`
	Place string `json:"place,omitempty"`
}

// None is no value, no state, no block, no open part: an index that is not there.
const None = -1

// State is what is remembered between steps: the value of a field, who holds a lock, whether something is open, how many
// there are, or whether something has happened.
type State struct {
	Of    Subject `json:"of"`
	Is    Domain  `json:"is"`
	First string  `json:"first,omitempty"` // a constant of the domain; "" where it is not known
	// One says that there is one of it in the application; else each object has its own, and Step.Object says whose.
	One bool `json:"one,omitempty"`
	// Run says of a variable that each run of the function that declares it has one of its own, which functions made in that run
	// share. No step says whose it is.
	Run bool `json:"run,omitempty"`
	// Several says that it stands for more than one, as the elements of a collection: two steps on it may be on two of them.
	Several bool `json:"several,omitempty"`
	// Once says that it is set while its object is made, by what makes it, and never after: from then on it holds the same whatever is called
	// or runs meanwhile. Others are then those that make such an object.
	Once bool `json:"once,omitempty"`
	// Others is, in Model.Open, who may change it besides the procedures of the model; None where these are all that do. Where it is
	// open, a call that is not followed may change it.
	Others int `json:"others"`
	// Mark is, of a rule, whether something was done since: nil of any other state.
	Mark *Mark `json:"mark,omitempty"`
}

// Mark says of a state that it is a truth, not a number: begun twice it is begun, and one end takes it away whole. It is of one run of
// the function that its check stands in, and gone when that is left. Ends and Refuses say whether anything in the application is
// asked for that ends it, or that refuses it: a call that is not followed may do no more than these.
type Mark struct {
	Ends    bool `json:"ends,omitempty"`
	Refuses bool `json:"refuses,omitempty"`
	// Stays says, of a mark that is of one object, that it is known where that goes: a call into a library that gets it does not keep it
	// for somebody else, and does not end it.
	Stays bool `json:"stays,omitempty"`
	// Dropped says, of one that is of what a call gives, that nothing takes that: no other operation works on it.
	Dropped bool `json:"dropped,omitempty"`
}

// Procedure is one function: its steps in blocks, and the ways between these.
type Procedure struct {
	Of       Subject `json:"of"`
	Language string  `json:"language"`
	Values   []Value `json:"values,omitempty"`
	Takes    []int   `json:"takes,omitempty"` // in Values: its parameters, by position
	Blocks   []Block `json:"blocks"`          // the first is the entry
	Begins   []Begin `json:"begins,omitempty"`
	// Callers is, in Model.Open, that others may call it than the runs of the model and Begins, where a check depends on
	// what they pass or did before; None where it depends on no other.
	Callers int `json:"callers"`
	// Reached says that the graph knows of a way from an entry of the application to it, if not of which values come by it.
	Reached bool `json:"reached,omitempty"`
	// Before are, in Model.State, those of which the graph may still say whether who calls it changes them before (Before).
	Before []int `json:"before,omitempty"`
	// Message says that where it is begun by Callers or Begins it runs as a message of its own, as in Run.
	Message bool `json:"message,omitempty"`
}

// Before is the name under which a model grows by those that call the procedure and change the state before they do.
func Before(procedure, state int) string {
	return fmt.Sprintf("who calls %d and changes %d before", procedure, state)
}

// Begin is a place from which the application begins a procedure: an entry, a step that starts another actor, a call in a
// function that is not in the model since it writes no state that a check asks for, or the procedure itself where its calls were
// not asked for. The states then hold what they may ever hold. Each procedure has one, or others that call it, or a step that runs it.
type Begin struct {
	Of Subject `json:"of"`
	// Again says that it may begin while an earlier run of it goes on.
	Again bool `json:"again,omitempty"`
	// Open is, in Model.Open, what is not known of how it begins; None where all is.
	Open int `json:"open"`
	// At is, where it is known, the step that hands the procedure over to be run by others from then on, and Passes, in the Values
	// of the procedure with that step and by the position in Takes, what it hands over with it.
	At     *Position `json:"at,omitempty"`
	Passes []int     `json:"passes,omitempty"`
}

// Block is a run of steps that control goes through in order.
type Block struct {
	ID    string `json:"id"`
	Steps []Step `json:"steps,omitempty"`
	Ways  []Way  `json:"ways,omitempty"`
	// Ends is what happens at the end of the block to a run that takes none of the ways; "" where every run takes one.
	Ends EndKind `json:"ends,omitempty"`
}

// EndKind is how a run stops short of a way out.
type EndKind string

// The kinds of ends.
const (
	EndProgram EndKind = "ends the program, or the message it runs in" // no actor of it does anything more, and nothing is held any more (Run.Message)
	EndWait    EndKind = "waits for ever"                              // the actor does nothing more, and holds what it holds
	EndUnknown EndKind = "goes on, and where is not known"
)

// Step is one operation that does more than compute a value from others.
type Step struct {
	Of     Subject `json:"of"`
	Does   Action  `json:"does"`
	On     int     `json:"on"`     // in Model.State, None for none
	Object int     `json:"object"` // in Procedure.Values: whose state it is; None where there is one, or it is not known
	Value  int     `json:"value"`  // in Procedure.Values: what it writes or finds, or by how much it counts; None for none
	// Open is, in Model.Open, what is not known of what it is done to; None where it is known. A step that changes what is
	// not known may change any state.
	Open    int      `json:"open"`
	Runs    []Run    `json:"runs,omitempty"`
	Happens []string `json:"happens,omitempty"` // what has happened after it
	// Again is, of a Take or a Share, whether the actor comes past it where it holds the lock already, and Behind, of a Share,
	// whether it waits behind a Take that waits.
	Again  Fact `json:"again,omitempty"`
	Behind Fact `json:"behind,omitempty"`
	// Waits says that the actor may wait here for what another one does, and Does does not say for what.
	Waits bool `json:"waits,omitempty"`
}

// Fact is whether something is so: "" where that is not known.
type Fact string

// The facts.
const (
	Yes Fact = "yes"
	No  Fact = "no"
)

// Run is a procedure that a step may run: one of several where the graph names several.
type Run struct {
	Procedure int   `json:"procedure"`       // in Model.Procedures, None where the call is not followed
	Passes    []int `json:"passes"`          // in the caller's Values, by the position in Takes; None where nothing is known
	Own       bool  `json:"own,omitempty"`   // of a call that is not followed: the first of Passes is the object that it works on
	Gives     []int `json:"gives,omitempty"` // in the caller's Values, by the position in Way.Gives: what comes back
	Raises    int   `json:"raises"`          // in the caller's Values: what it fails with; None where that is not asked
	// Message says that the procedure runs as a message of its own. Where it ends, what sent it goes on, and what it then has
	// for a result is not known; where it is left by a failure, every state is again as it was when the message began.
	Message bool `json:"message,omitempty"`
	// Changes are, in Model.State, the states that it may change where the call is not followed.
	Changes []int `json:"changes,omitempty"`
	// Open is, in Model.Open, why the call is not followed, or that it may run others than the runs of the step; None where
	// they are all.
	Open int `json:"open"`
	// Fails is, in Model.Open, of a started actor what a failure that leaves the procedure does to the others: it does not
	// come back to the step. None where none leaves it, and of a call.
	Fails int `json:"fails"`
}

// Way leads out of a block.
type Way struct {
	To   int     `json:"to"` // in Procedure.Blocks, None where it leaves the function
	Kind WayKind `json:"kind"`
	When int     `json:"when"` // in Procedure.Values: the truth that decides it, None where nothing does
	Is   bool    `json:"is,omitempty"`
	// At is, of a Raise or a Quit, the step that fails or in which the actor ends; the steps after it are not done. None: control leaves at the end of the block.
	At int `json:"at"`
	// Sure is false where control may come to its start with all that decides it and still not take it.
	Sure  bool  `json:"sure"`
	Gives []int `json:"gives,omitempty"` // in Procedure.Values, where it leaves the function: its results, or what it fails with
}

// WayKind is what a way is.
type WayKind string

// The kinds of ways.
const (
	Next    WayKind = "next"    // what follows
	Back    WayKind = "back"    // one more round of a loop
	Cleanup WayKind = "cleanup" // a deferred call runs before the function is left
	Raise   WayKind = "raise"   // a failure on its way to what handles it, in this function or in one that called it
	Quit    WayKind = "quit"    // the actor ends: what was deferred runs in each function it is in, and nothing stops it
	Leave   WayKind = "leave"   // the function ends and its caller goes on
)

// Action is what a step does to a state, or how it lets others run.
type Action string

// The closed list of actions.
const (
	Read   Action = "read"
	Write  Action = "write"
	Make   Action = "make"   // a new object, which its value is: no value that was there before is it
	Forget Action = "forget" // the state may be anything after it; with no state, every one may
	Take   Action = "take"   // alone
	Share  Action = "share"  // with others that share it
	Give   Action = "give"   // what was taken or shared
	Try    Action = "try"    // to take: it does not wait, and its value says whether it has it
	Count  Action = "count"  // up or down, by its value
	Opens  Action = "begin"  // from here on it has to be ended, unless the call failed: its value is then not nothing
	End    Action = "end"    // of what was begun
	Keep   Action = "keep"   // end, and what was changed since the begin stays
	Undo   Action = "undo"   // end, and what was changed since the begin is as before
	Refuse Action = "refuse" // control must not come here while it is begun and has not ended
	Wait   Action = "wait"   // until the state allows it
	Enter  Action = "enter"  // a procedure, and come back with its result or its failure
	Start  Action = "start"  // a procedure as another actor; Step.On counts one more from here until that has ended
	Use    Action = "use"    // what its value is: nothing is remembered of it
)

// Takes says whether the action is to take or to share a state, or to try to.
func (a Action) Takes() bool { return a == Take || a == Share || a == Try }

// Check is something that should hold.
type Check struct {
	Form   CheckForm  `json:"form"`
	At     []Position `json:"at"`
	If     int        `json:"if"` // in the Values of the procedure of At[0]: of CheckNever the truth; None for none
	On     int        `json:"on"` // in Model.State; None for none
	Source Source     `json:"source"`
	By     string     `json:"by,omitempty"` // of the vocabulary: the entry of the graph's lists that says it
	// Open are, in Model.Open, the parts that the check rests on and that no value and no step of the model names.
	Open []int `json:"open,omitempty"`
	// Arguments are, of CheckNotFrom, the positions of what the last step is passed that the check is of, from 0 and without the
	// object that it works on.
	Arguments []int `json:"arguments,omitempty"`
	// RestsOn is what is taken for true where the check holds, each a sentence.
	RestsOn []string `json:"restsOn,omitempty"`
}

// Position is a step of a procedure.
type Position struct {
	Procedure int `json:"procedure"`
	Block     int `json:"block"`
	Step      int `json:"step"`
}

// CheckForm is what a check says.
type CheckForm string

// The forms of checks.
const (
	CheckNever   CheckForm = "never"   // control does not come to the position with the truth holding there
	CheckEnded   CheckForm = "ended"   // what is begun at the position is ended on every way out, and before a step that refuses it; the end of the program ends it too
	CheckApart   CheckForm = "apart"   // what is begun at the position is ended before a step that refuses it; on a way out it may be there
	CheckWaits   CheckForm = "waits"   // the wait at the position ends
	CheckNotFrom CheckForm = "notFrom" // the value at the last position comes from none of those before it
	CheckSame    CheckForm = "same"    // the values at the positions are equal
	CheckAsked   CheckForm = "asked"   // what should hold here is not known: somebody has to say it
)

// Source is who says that a check should hold.
type Source string

// The sources.
const (
	Vocabulary Source = "vocabulary" // the meaning of an entry of the graph's lists
	OfQuery    Source = "query"      // a claim in the query
	Given      Source = "given"      // a person or an agent
)
