package component

import (
	"maps"
	"slices"
)

// The names of the graph that say what a call does to a lock and how control leaves a block.
const (
	lockAcquire  = "LockAcquire"
	readAcquire  = "RLockAcquire"
	lockTry      = "LockTryAcquire"
	readTry      = "RLockTryAcquire"
	lockRelease  = "LockRelease"
	readRelease  = "RLockRelease"
	instanceOpen = "InstanceNotDecided" // it is this lock, of an object that is not told
	modeSpawn    = "Spawn"
	modeDefer    = "Defer"
	onTrue       = "CTrue"
	onFalse      = "CFalse"
	runsCleanup  = "CCleanup"
	recovers     = "CRecover"
	spawns       = "Spawn"
	schedules    = "Schedule"
	neverReturns = "CExit"
	mayRaise     = "MayRaise"
	panics       = "CPanic"
	exitBlock    = "exit"
)

// fun is a function of the model.
type fun struct {
	name     string
	place    string
	sites    []*site
	unknown  string         // why some of its calls may be missing, or how control goes through it; "" where neither
	blocks   []*run         // the first is the entry; none where only its calls were asked for
	gives    map[taken]bool // of its callers', what it may give back
	sum      summary
	before   map[*site]holding // what may be held before the site runs
	callable bool              // by callers that are not known
	here     []string          // the functions that are taken to be called by no other module, so that it is not callable
}

// site is a call that takes or gives back a lock, runs functions of the application, or runs what is not known.
type site struct {
	id       string
	in       *fun
	place    string
	read     bool
	tries    bool
	deferred bool
	takes    []taken
	frees    []taken
	mayFree  []int    // locks, of which it may give back an instance that is not told; noLock: any lock
	runs     []callee // before it returns, on the thread that calls
	handed   int      // the first of runs were handed to what is called: on which object they run is not known
	starts   []callee // beside, or later
	// beside says that the call has a Spawn or Schedule event of the graph, or its mode is Spawn: starts run on another thread. The
	// graph says the same of a library's interface, behind which may be what runs them before it returns: then what the library
	// does is not known, and unknown says so.
	beside   bool
	lent     bool          // starts were handed to what is called: on which object they run is not known
	hidden   bool          // it may take a lock that the graph does not name
	own      bool          // the function called has the receiver of its caller, or neither has one
	receiver string        // the instance the function is called on, by the names of the caller
	rests    []declaration // that these names rest on: each keeps its value
	others   []string      // the interfaces for which another module may have a type that it runs too
	unknown  string        // why it may run more than runs
}

// noLock is the place of a lock that the graph does not name.
const noLock = -1

// run is a run of operations that control goes through in order.
type run struct {
	ops      []step
	cleanups []cleanup
	out      []way
	reads    map[int]bool // the flags whose truth at its start decides a way from it on
}

// step is a site, an operation that may fail, one that computes a value, or one that gives a flag its truth.
type step struct {
	site   *site
	fails  bool
	renews string // the name of the value
	flag   int
	truth  bool
}

// cleanup is a deferred call that runs at the end of a block.
type cleanup struct {
	site   *site
	always bool // it is registered on every way there
}

// way leaves a block.
type way struct {
	to      int      // a block; -1: it leaves the function
	raises  bool     // it leaves the function by a failure
	middle  bool     // it leaves from the middle of the block
	unwinds bool     // the deferred calls registered so far run on it
	refused []string // the calls whose value is false on it
	needs   []need
}

// need is the truth a flag has to have. A flag is a variable that nothing but the literals true and false is assigned to, or, with
// a number below 0, whether a call that tries to take a lock took it.
type need struct {
	flag  int
	truth bool
}

// outcome is the flag of a call that tries to take a lock.
func (s *site) outcome() int { return -1 - slices.Index(s.in.sites, s) }

// within says whether the site takes a lock, runs what it is given, and gives the lock back.
func (s *site) within() bool { return len(s.takes) > 0 && len(s.frees) > 0 }

func (s *site) acquisition() Acquisition {
	return Acquisition{Function: s.in.name, Place: s.place, Read: s.read, Tries: s.tries}
}

// truths are the operations whose truth follows from the outcome of the condition.
func (c *condition) truths(outcome bool) map[string]bool {
	out := map[string]bool{}
	if c == nil {
		return out
	}
	switch text(c.Kind) {
	case "Truth", "Truthy":
		for _, o := range c.Operands {
			out[o.ID] = outcome
		}
	case "Not":
		for i := range c.Children {
			maps.Copy(out, c.Children[i].truths(!outcome))
		}
	case "And", "Or":
		if outcome == (text(c.Kind) == "And") {
			for i := range c.Children {
				maps.Copy(out, c.Children[i].truths(outcome))
			}
		}
	}
	return out
}
