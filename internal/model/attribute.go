package model

// AttributeKind is the kind of an attribute attached to a declaration or file (primitive D13).
type AttributeKind uint8

// Attribute kinds.
const (
	AttributeInvalid             AttributeKind = iota // zero value; never stored
	AttributeStructTag                                // one key of a field tag; Key and Value as written
	AttributeDirective                                // a compiler or tool directive comment; Key is its name
	AttributeGeneratedHeader                          // the file declares itself generated; Value is the header text
	AttributeBuildConstraint                          // the file's build constraint as written; parsed into FileHeader.Cond
	AttributeDoc                                      // the declaration's doc comment; Value is its text
	AttributeLinkedBody                               // a declaration without a body that a linker directive binds to another declaration: Key is that declaration's package, Value its name ("f", or "T m" for a method m of T)
	AttributeForeignBody                              // a declaration without a body that a foreign file of its unit defines (assembly): Key is the file's path
	AttributeDecorator                                // evaluated code applied to the declaration when it is defined: Key is its expression as written; Scope and Call name the call that evaluates it, Ref the decorator when resolved
	AttributeSelector                                 // the identifier a call or an abort names the declaration by in its runtime's call encoding (a contract function's or error's 4-byte selector): Key is the canonical signature it is hashed from, Value the identifier in lowercase hexadecimal
	AttributeEventTopic                               // the log topic naming an event record in every log entry it is emitted as (a non-anonymous event's topic 0): Key is the canonical signature it is hashed from, Value the topic in lowercase hexadecimal
	AttributeUpgradesFrom                             // the contract is declared an upgrade of another (OpenZeppelin's NatSpec tag @custom:oz-upgrades-from): Key is the reference as written (a contract name or a fully qualified source:Name), Ref the contract it resolves to in the file's scope; NoSym when it resolves to none (never a guess by name)
	AttributeUpgradesUnsafeAllow                      // an upgrade-safety check the declaration is exempt from (OpenZeppelin's NatSpec tag @custom:oz-upgrades-unsafe-allow, or -unsafe-allow-reachable): Key is one check's name as written (constructor, delegatecall, selfdestruct, state-variable-immutable, …); Value is "reachable" for the -reachable form (the exemption covers what the declaration reaches), empty otherwise
	AttributeStorageGap                               // a state variable reserving storage for later versions of its contract (a field named __gap of a fixed-size uint256 array): Key is the element type, Value the number of reserved slots in decimal
	AttributeMacro                                    // a macro the language applies to the declaration at compile time, rewriting it (a Rust attribute macro: #[get("/p")], #[tokio::main]): Key is its path as written, Value its argument tokens as written ("" without arguments), Ref the macro it resolves to (its crate and declaring path); NoSym when it resolves to none (never a guess by name)
	AttributeExport                                   // the file's module exports the declaration under a name (an ES module's export entry): Key is the export name ("default" for the default export); a declaration exported under two names has a row each; one that the file imports and exports again has it on its import
)

// Attributes is a file fragment's attribute table. What an attribute means is decided by the language table or
// a catalogue rule, never here.
type Attributes struct {
	Target []DeclIx        // declaration the attribute is attached to; NoDecl for a file-level attribute
	Kind   []AttributeKind // kind
	Key    []StrIx         // tag key or directive name
	Value  []StrIx         // value text; NoStr if none
	Site   []Site          // file-relative anchor
	Scope  []DeclIx        // AttributeDecorator: the callable whose body evaluates it (the file's init scope); NoDecl otherwise
	Call   []OpIx          // AttributeDecorator: the call op of Scope's body that applies it; NoOp otherwise
	Ref    []SymIx         // AttributeDecorator: the declaration it resolves to; NoSym otherwise
}
