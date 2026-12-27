package model

// Export flags.
const (
	ExportExported        uint32 = 1 << iota // visible outside its package
	ExportInterface                          // an interface method (no body)
	ExportOutside                            // code outside the repository can name it (DeclOutside)
	ExportReflectWritable                    // a field reflection can set through a pointer to its owner (DeclReflectWritable)
	ExportNoBody                             // a callable declared without a body (implemented elsewhere: assembly, a linked symbol)
	ExportRest                               // a callable whose last parameter is a rest parameter (ParamRest)
	ExportNominal                            // a type whose subtypes are declared (DeclNominal): a call of its overridable members dispatches over them
	ExportVirtual                            // a member a derived type may override (DeclVirtual)
	ExportBodyNotImported                    // a library callable whose body the library slice does not import (DeclBodyNotImported)
	ExportLibrary                            // a callable of a library slice's unit: a catalogue rule of it applies at its calls
	ExportHoldsInPlace                       // a defined type whose underlying type holds a named type in place (an array element, an anonymous struct field): its whole values move that type's members
	ExportUnlinked                           // a callable with a body the link names no callable for (its key is another callable's of the unit too): a call of it is open
	ExportGeneratedAccess                    // a field code the index does not have may read and write (DeclGeneratedAccess)
	ExportNominalMembers                     // a class whose fields (or a field which) are reached only by declaration, never by a value's shape (DeclNominalMembers)
	ExportNamedUnseen                        // a field code the index does not resolve may name (DeclNamedUnseen)
	ExportStoresTypeParam                    // a callable whose body may store a whole value of one of its type parameters: every field of what the parameter is bound to is written
	ExportNotSetOutside                      // a field no code outside the repository sets in an object it is handed: the language forbids writing it once the object is made (DeclReadOnly), or neither a name nor reflection reaches it from another package (UnitSettableStated, no DeclReflectWritable)
)
