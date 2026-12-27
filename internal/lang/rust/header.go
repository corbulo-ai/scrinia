package rust

// Construct rows the header walk names (table.go numbers them; never renumber).
const (
	rSourceFile   uint16 = 1
	rMod          uint16 = 2
	rDeclList     uint16 = 3
	rExternCrate  uint16 = 5
	rUse          uint16 = 6
	rScopedUse    uint16 = 7
	rUseList      uint16 = 8
	rUseAs        uint16 = 9
	rUseWildcard  uint16 = 10
	rVisibility   uint16 = 11
	rAttrItem     uint16 = 12
	rInnerAttr    uint16 = 13
	rModOutOfLine uint16 = 308
	rAttrCfg      uint16 = 320
	rAttrTest     uint16 = 321
	rAttrDerive   uint16 = 322
	rAttrPath     uint16 = 323
	rAttrExport   uint16 = 324
	rAttrMacro    uint16 = 325
	rExternType   uint16 = 311 // the `;` of `[vis] type X;` in an extern block (the grammar's ERROR form)
	rExternAssoc  uint16 = 312 // `type X;` in an extern block (the grammar's associated_type form)
)

// vis is an item's visibility as written.
type vis uint8

const (
	visPrivate    vis = iota // no visibility modifier
	visPub                   // pub
	visRestricted            // pub(crate), pub(super), pub(self), pub(in path)
)

// modFact is one `mod` item: out-of-line (`mod m;`, its file is found by resolve) or inline (`mod m { … }`).
type modFact struct {
	Name   string
	Inline bool
	Parent int32 // the enclosing inline module (index into header.Mods); -1 at the file's top level
	Cfg    *cond // its own presence condition (cfg and cfg_attr, inner #![cfg] of an inline body); nil none
	Paths  []pathFact
	Vis    vis
	Start  uint32 // the item's byte range and 1-based line (outer attributes are not part of it)
	End    uint32
	Line   uint32
	// MacroUse: #[macro_use] — the module's textual macro scope extends past its end into the enclosing scope
	MacroUse bool
}

// pathFact is one #[path] of a module: the path written ("" when unreadable) and the condition selecting it (nil:
// always).
type pathFact struct {
	Path string
	When *cond
}

// useFact is one leaf of a use tree: the path it imports, the name it binds, and its form.
type useFact struct {
	Path   []string // segments; a leading "" is the global root (`::x`); "crate", "self", "super", "$crate" as written
	Alias  string   // `as` name ("_" binds none); "" for none
	Glob   bool     // `…::*`
	Vis    vis
	Cfg    *cond  // the use item's presence condition; nil none
	Parent int32  // the enclosing inline module; -1 at top level
	Start  uint32 // the leaf's byte range and line
	End    uint32
	Line   uint32
}

// externFact is one `extern crate name [as alias];`.
type externFact struct {
	Name, Alias string
	Vis         vis
	Cfg         *cond
	Parent      int32
	Start       uint32
	End         uint32
	Line        uint32
	MacroUse    bool // #[macro_use]: the crate's exported macros join the macro_use prelude
}

// macroDefFact is one macro_rules! definition (its whole item's span; the rules are read from its text).
type macroDefFact struct {
	Name             string
	Parent           int32
	Cfg              *cond
	Export           bool // #[macro_export]
	Start, End, Line uint32
}

// macroCallFact is one item-position macro invocation (a `name!(…);` statement form included): its path as
// written and its span (the invocation node: path, `!` and token tree).
type macroCallFact struct {
	Path             string
	Parent           int32
	Cfg              *cond
	Start, End, Line uint32
}

// deriveFact is one #[derive(…)] of a struct, enum or union: the derive paths as written, the item's span and the
// attribute's.
type deriveFact struct {
	Names              []string
	Repr               string // the integer type a repr attribute gives an enum's discriminant ("" none)
	Parent             int32
	Cfg                *cond
	Start, End, Line   uint32 // the item
	AttrStart, AttrEnd uint32 // the derive attribute
}

// itemKind is what a named item declares (the namespaces it fills: Reference, "Names", "Namespaces").
type itemKind uint8

const (
	itemStruct        itemKind = iota + 1 // a struct (type namespace; a tuple or unit struct also its constructor)
	itemEnum                              // an enum (type namespace); its variants are paths under it
	itemUnion                             // a union
	itemTrait                             // a trait
	itemAlias                             // a type alias
	itemFn                                // a function (value namespace)
	itemConst                             // a const
	itemStatic                            // a static
	itemMacro                             // a macro_rules! macro (macro namespace)
	itemForeignFn                         // a function of an extern block
	itemForeignStatic                     // a static of an extern block
	itemForeignType                       // a type of an extern block (`type X;`, an extern type: opaque, unsized)
)

// itemFact is one named item of a scope: what name resolution needs of it.
type itemFact struct {
	Name     string
	Kind     itemKind
	Vis      vis
	Parent   int32    // the enclosing inline module; -1 at the file's top level
	Cfg      *cond    // its own presence condition (with its extern block's)
	Variants []string // an enum's variants
	Export   bool     // a macro with #[macro_export] (named at the crate root)
	Start    uint32
	End      uint32
	Line     uint32
}

// crateAttr is one inner attribute at a file's top level (`#![no_std]`, `#![cfg(...)]`): its path and text.
type crateAttr struct{ Name, Text string }

// gap is a syntax gap (U5): an ERROR or MISSING node; the items it spans are not read.
type gap struct {
	Start, End, Line uint32
	Missing          string // the missing node's kind; "" for an ERROR node
}

// hidden is a place that may declare what the index does not see: its span and construct row.
type hidden struct {
	Start, End uint32
	Row        uint16
}

// header is what one file's syntax says that resolve and this stage's translation need.
type header struct {
	Mods    []modFact
	Items   []itemFact
	Uses    []useFact
	Externs []externFact
	Attrs   []crateAttr
	FileCfg *cond // the conjunction of the file's top-level #![cfg] attributes; nil none
	// MacroScopes are the scopes (an inline module's index; -1 the file) holding an item-position macro
	// invocation: a name missing there may be one the macro declares (ReasonUnexpandedMacro).
	MacroScopes []int32
	Defs        []macroDefFact
	Calls       []macroCallFact
	Derives     []deriveFact
	Gaps        []gap
	// Hidden are the places whose expansion may declare items the index does not see (an item or body macro
	// invocation other than std's, a proc-macro attribute, a derive other than std's, an item declared in a body):
	// each becomes a file-level not-modelled record leaving declarations open (model.LayerDecl).
	Hidden  []hidden
	Rows    map[uint16]int64 // rows this stage's code translated, by occurrence
	Pending map[uint16]int64 // rows whose code is of a later stage, by occurrence (counted, not translated)
	// Unread are cfg or path attributes of a module, use or extern crate item this stage could not decompose, with
	// their line and why: an unread cfg is kept whole as one atom, an unread path leaves the module's file unknown.
	Unread []string
}

func newHeader() *header { return &header{Rows: map[uint16]int64{}, Pending: map[uint16]int64{}} }
