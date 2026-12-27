package model

// LabelKind is an effect or resource role a catalogue rule attaches to an op (primitives A7 and the catalogue part
// of A5): the behaviour of a call or field write that its syntax does not show. Only objective effects and roles
// that change what a walk traverses are labels; judgement roles (source, sink, sanitizer, check, cryptographic
// operation) are the reader's and never stored.
type LabelKind uint8

// Label kinds.
const (
	LabelInvalid      LabelKind = iota // zero value; never stored
	LabelStore                         // E6 persistent or keyed state operation
	LabelNetwork                       // E7 outbound network operation
	LabelFile                          // E8 filesystem operation
	LabelEnvRead                       // E9 environment, flag or host read
	LabelLog                           // E10 log, metric, trace or standard-output write
	LabelTimeRead                      // E12 wall-clock read
	LabelRandomRead                    // E13 random source read
	LabelProcExec                      // E14 subprocess or dynamic code execution
	LabelCodec                         // E15 encode or decode between values and bytes
	LabelJoin                          // R2 wait for a concurrent unit or group
	LabelLockAcquire                   // R7 take a lock
	LabelLockRelease                   // R8 release a lock
	LabelAtomic                        // R9 atomic read, write or compare-and-swap
	LabelAcquire                       // R10 obtain a resource that must be released
	LabelRelease                       // R11 give a resource back
	LabelSchedule                      // R12 register a callable to run later
	LabelCancel                        // R13 cancellation or deadline signal or its observation
	LabelTransaction                   // R14 begin, commit or rollback of a state transaction
	LabelNoReturn                      // C18 the call never returns
	LabelAssert                        // a test assertion: the test fails when it does not hold
	LabelTestDouble                    // a test double: a mock or stub standing in for a real dependency
	LabelTestSetup                     // test setup: runs before a test or suite
	LabelTestTeardown                  // test teardown: runs after a test or suite (a cleanup registration)
	LabelSleep                         // the call blocks its caller for a duration (a sleep)
	LabelSpawn                         // R1 a library call that runs a callable concurrently with its caller
	LabelPublish                       // W10 a payload sent to a topic, event or log that subscribers receive
	LabelBlocking                      // the op may block its caller until another actor acts: a lock, a wait, a sleep, a network or store call, a channel operation that needs a partner
	// LabelRejectionHandler: the call registers a handler the runtime calls with a promise's rejection no handler on
	// the promise takes, for the whole process (Node's process "unhandledRejection" event, the DOM's global
	// "unhandledrejection"); a rule gives it where the event name is written as that literal at the call
	// (catalog.TextLabel)
	LabelRejectionHandler
)
