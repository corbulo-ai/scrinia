package model

// EntryKind is how the outside world invokes an entry callable (primitive W1).
type EntryKind uint8

// Entry kinds.
const (
	EntryInvalid     EntryKind = iota // zero value; never stored
	EntryMain                         // the program's main function
	EntryInit                         // a package initialisation function the runtime calls
	EntryTest                         // a test the test runner calls
	EntryBenchmark                    // a benchmark the test runner calls
	EntryFuzz                         // a fuzz target the test runner calls
	EntryExample                      // an example the test runner calls
	EntryExported                     // an exported callable another program may call
	EntryHTTPRoute                    // an HTTP route handler
	EntryRPC                          // a remote procedure handler
	EntryMessage                      // a transaction or message handler
	EntryQuery                        // a query handler
	EntryBlockHook                    // a block lifecycle hook
	EntryGenesis                      // a genesis or initial-state hook
	EntryConsumer                     // a queue or topic consumer
	EntryScheduled                    // a scheduled job
	EntryCommand                      // a command-line command
	EntryModule                       // a module callback a framework runs inside another entry's processing (an IBC packet callback, an ante or post decorator)
	EntryUpgrade                      // a chain upgrade handler
	EntryGovProposal                  // a governance proposal handler
	EntryProposer                     // run by one validator for its own contribution, not on input every validator checks (the proposer preparing its block proposal, a validator extending its own vote)
)

// EntryRuns is how many activations of an entry the outside world may run at once (the spawn fact of a caller the
// graph does not hold), stated by what makes the entry: the language package, or a catalogue rule.
type EntryRuns uint8

// Entry runs.
const (
	EntryRunsInvalid EntryRuns = iota // zero value: not an entry
	RunsOnce                          // run once per program (the program's entry point, a package initialiser)
	RunsInTurn                        // run again and again, never two at once (a test under the test runner)
	RunsConcurrent                    // several activations may run at once (a request handler: a goroutine per connection)
	RunsUnstated                      // nothing states it
)

// RequestMethod is the request method an HTTP route accepts.
type RequestMethod uint8

// Request methods.
const (
	MethodInvalid RequestMethod = iota // zero value; never stored
	MethodAny                          // every method
	MethodGet                          // GET
	MethodHead                         // HEAD
	MethodPost                         // POST
	MethodPut                          // PUT
	MethodPatch                        // PATCH
	MethodDelete                       // DELETE
	MethodOptions                      // OPTIONS
	MethodConnect                      // CONNECT
	MethodTrace                        // TRACE
	MethodNone                         // not an HTTP route
)

// InputSource is where an external value entering an entry parameter comes from (primitive W2).
type InputSource uint8

// Input sources.
const (
	InputInvalid   InputSource = iota // zero value; never stored
	InputPath                         // a path parameter
	InputQuery                        // a query parameter
	InputBody                         // the request body
	InputHeader                       // a request header
	InputCookie                       // a cookie
	InputForm                         // a form field
	InputPrincipal                    // the authenticated principal
	InputSigner                       // the signer of a transaction or message
	InputMessage                      // a message or transaction payload
	InputArgs                         // command-line arguments
	InputEnv                          // the environment
	InputStdin                        // standard input
	InputRequest                      // the whole request object
	InputFile                         // the file system: a file's content, a link's target
	InputClock                        // the clock
	InputHost                         // the machine and operating system the process runs on: its name, its working directory, its limits
	InputRandom                       // a source of random numbers
	InputChain                        // the ledger the program runs on: its blocks, its accounts' balances and code
)
