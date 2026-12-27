package model

// Visibility is who may name a declaration by its language's access rules. It is stated beside DeclExported
// (visible outside its build unit) and DeclOutside (nameable from outside the repository), which stay the facts
// shared readers decide on; a declaration whose language states no visibility has no row. The owner of a member is
// its type; of a declaration outside every type, the module, file or translation unit declaring it.
type Visibility uint8

// Visibilities.
const (
	VisibilityInvalid  Visibility = iota // zero value; never stored
	VisibilityPublic                     // anyone who can name its owner, from inside and outside the owner's code
	VisibilityExternal                   // only from outside its owner's code, through the owner's external interface (a message call)
	VisibilityInternal                   // its owner and the types derived from it
	VisibilityPrivate                    // its owner only (an owner that is a module: the modules inside it too)
	VisibilityPackage                    // the declaring package, crate or assembly
	VisibilityModule                     // the module its row names (Visibilities.Scope), an enclosing one of the declaration's, and the modules inside it
)

// Visibilities is a file fragment's table of stated visibilities: one row per declaration that states one.
type Visibilities struct {
	Decl  []DeclIx     // the declaration
	Vis   []Visibility // its visibility
	Scope []StrIx      // VisibilityModule: the module's path as the unit names its modules; NoStr for any other visibility
}

// DeclaredAccess is what a file's fragment states of its declarations' visibility (FileHeader.Access).
type DeclaredAccess uint8

// Declared access.
const (
	DeclaredAccessInvalid DeclaredAccess = iota // zero value; never stored: a fragment that holds it was written before the model stated it, and which visibility its declarations have is not recorded
	DeclaredAccessStated                        // every declaration its language gives a visibility (written, or the language's default) has its Visibilities row; a declaration with none is one the language gives none (a local, a closure)
	DeclaredAccessNone                          // the file's language declares no visibility: any code that reaches a declaration may name it (no row is stated)
)
