package graphaccess

// Family is an edge family (the mapping note's section 2).
type Family uint8

// Edge families. Each is read forward (the stored direction) and in reverse.
const (
	FamInvalid     Family = iota // zero value
	FamOperand                   // a value → the op or block exit using it (Derived.Uses)
	FamDefUse                    // a definition's derived value → the use reading it (Derived.DefUse)
	FamMerge                     // a merge input's value → the merge (Derived.Merges, In)
	FamLink                      // a link row: its source end → its destination end (every link edge kind)
	FamCall                      // a call-layer node → the node it calls (the stored call layer)
	FamOrigins                   // an op's operand → the origin set its value can be (Across.Origins; reverse BySet)
	FamMembers                   // an origin set → its objects (Across.Sets)
	FamHops                      // a read → the memory node reaching it (Across.Hops; reverse ByNode)
	FamPrev                      // a definition → the memory node before it (Across.Prev; reverse ByNode)
	FamMemMerge                  // a memory merge → its inputs (Across.MemMerges, MemIn)
	FamCallEffects               // an other-code op → the (variable, node) pairs written since the node before it (Across.Calls)
	FamExits                     // an exit join → every written variable's node there (Across.Exits)
	FamLibrary                   // a library call → the operand a rule row takes from (Across.Library)
	FamWiring                    // a wiring item or join → what precedes it in the registration order
	FamControl                   // a block → its successor (Body.Succs)
	FamLayout                    // a type → a type it holds in place (layout postings; reverse: the stored graph index)
	FamNarrow                    // a narrowed dispatch call → the type its receiver can be (Across.Narrow; reverse: scan)
)

var familyNames = [...]string{"invalid", "operand", "def-use", "merge", "link", "call", "origins", "members", "hops",
	"prev", "mem-merge", "call-effects", "exits", "library", "wiring", "control", "layout", "narrow"}

// String names the family.
func (f Family) String() string {
	if int(f) < len(familyNames) {
		return familyNames[f]
	}
	return "family?"
}

// Families are every edge family.
var Families = []Family{FamOperand, FamDefUse, FamMerge, FamLink, FamCall, FamOrigins, FamMembers, FamHops, FamPrev,
	FamMemMerge, FamCallEffects, FamExits, FamLibrary, FamWiring, FamControl, FamLayout, FamNarrow}
