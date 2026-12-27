package model

// Callables lists the callables of a file fragment that have a body, with what identifies their body across
// generations.
type Callables struct {
	Decl      []DeclIx       // the DeclCallable row
	BodyStart []uint32       // the origin of its Body's sites: the file offset of the callable's source, or earlier when the body runs code written before it (a constructor's field initialisers)
	Source    []Hash         // SHA-256 of the callable's source bytes ("did it change")
	CacheKey  []Hash         // body cache key: callable content plus the hash of the declarations it depends on (no code version: its translate unit's key adds the language's)
	Role      []CallableRole // the callable's role for the language's runner, decided by the language package
	Nesting   []uint32       // nesting depth: the deepest stack of control structures written in its body, by the language's syntax
}

// CallableRole is what the language's tool chain or runtime calls a callable as: a fact the language package
// emits, so shared code never tests a language's names.
type CallableRole uint8

// Callable roles.
const (
	RoleInvalid   CallableRole = iota // zero value; never stored
	RoleNone                          // no role: an ordinary callable
	RoleTestEntry                     // a test the test runner calls
	RoleBenchmark                     // a benchmark the test runner calls
	RoleFuzz                          // a fuzz target the test runner calls
	RoleExample                       // an example the test runner calls
	RoleMain                          // the program's entry point
	RoleInit                          // a package initialiser the runtime calls before the entry point
	RoleSynthetic                     // a closure the compiler makes for a statement: a builtin called by go or defer
)
