package model

// RegionKind is the kind of a structured control region. Regions keep the shape the source wrote, which the block
// graph alone loses (a switch is a chain of branches; a loop is a back edge).
type RegionKind uint8

// Region kinds.
const (
	RegionInvalid      RegionKind = iota // zero value; never stored
	RegionForLoop                        // C5 a loop with a condition
	RegionInfiniteLoop                   // C5 a loop without a condition
	RegionRangeLoop                      // C5/C6 a loop over the elements of a source
	RegionSwitch                         // C3 a value switch
	RegionTypeSwitch                     // C3 a switch on the dynamic type of a value
	RegionSelect                         // C16 a select over communication operations
	RegionLabeled                        // a labeled statement that a jump can name
	RegionTry                            // C10 a protected region: what its blocks raise goes to its Handler or its Finally (see Regions)
	RegionAssembly                       // inline assembly of another language translated in place (Solidity's Yul): its blocks
)

// RegionFlags are properties of a region.
type RegionFlags uint8

// Region flags.
const (
	RegionHasDefault  RegionFlags = 1 << iota // the switch or select has a default arm
	RegionFallthrough                         // some case falls through to the next
	RegionImplicit                            // a RegionTry the language adds, written by no protected statement (an async callable's body, whose handler rejects its promise)
	RegionMemorySafe                          // a RegionAssembly its author marks as respecting the language's memory model (Solidity's memory-safe assembly)
)

// Regions is a Body's region table.
//
// A RegionTry protects the blocks whose Blocks.Try column names it (or names a region nested in it): an exception
// raised in such a block, by an exit, an implicit failure or a call, goes to the region's Handler or, when the
// region has none, to its Finally. Exactly one of the two is set. The Handler is one catch-all block that starts
// with OpCatch (type filters are ordinary code inside it, re-raising what they do not handle); control reaching
// its end continues normally. The Finally is the cleanup run when an exception leaves the region: it starts with
// OpCatch and ends by raising that value again unless its own exit replaces the pending one. On normal exits
// (fall-through, return, break) the cleanup is translated inline before the exit, so it runs on every exit of the
// region. A statement with both a handler and a cleanup (try/catch/finally) is two rows: the handler's region,
// whose Parent is the cleanup's region, and the handler's blocks are protected by the cleanup's region. Handler and
// Finally blocks are protected by the region's Parent, never by the region itself. A resource scope (a using
// declaration, a with statement, try-with-resources) is a finaliser region whose cleanup holds the release calls. A
// raise and its route are one kind in every language (ExitPanic; EdgeCPanic To the catcher). Every other kind has NoBlock
// in Handler and Finally and NoRegion in Parent.
type Regions struct {
	Kind    []RegionKind  // kind
	Head    []BlockIx     // the block that enters the region (loop header, switch head, the first protected block)
	After   []BlockIx     // the block control reaches when leaving the region normally; NoBlock if none
	Label   []StrIx       // label naming the region; NoStr if none
	Flags   []RegionFlags // flags
	Site    []Site        // anchor
	Handler []BlockIx     // RegionTry: the catch-all handler block; NoBlock if none
	Finally []BlockIx     // RegionTry: the cleanup block run when an exception leaves the region; NoBlock if none
	Parent  []RegionIx    // RegionTry: the innermost RegionTry enclosing this one, where what escapes it goes next; NoRegion if none
}
