package model

// StateEffect is what a callable declares about the state it touches (its language checks the body against it). A
// callable whose language states nothing has no row.
type StateEffect uint8

// State effects.
const (
	StateEffectInvalid  StateEffect = iota // zero value; never stored
	StateEffectPure                        // reads and writes no state of its owner or the environment
	StateEffectView                        // reads state, writes none
	StateEffectMutating                    // may write state
	StateEffectPayable                     // may write state and accepts a value transferred with the call
)

// StateEffects is a file fragment's table of declared state effects: one row per callable that states one.
type StateEffects struct {
	Decl   []DeclIx      // the callable
	Effect []StateEffect // its declared effect
}
