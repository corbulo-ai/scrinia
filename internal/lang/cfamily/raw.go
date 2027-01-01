package cfamily

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The emitter's output (internal/lang/cfamily/clangemit/src/okemit.cpp), decoded strictly: a field the emitter writes that this
// package does not know is a decode error, never ignored. Node, Ref, Type and Var are what a dialect's rows read.

type unitDoc struct {
	Emitter  string    `json:"emitter"`
	Decls    []*Decl   `json:"decls"`
	Skipped  []Skipped `json:"skipped"`
	Errors   []Error   `json:"errors"`
	Includes []Include `json:"includes"`
	Absent   []Absent  `json:"absent"`
	// Swallowed is text of a file that is in no declaration and holds a body: a function whose head clang did not read
	Swallowed []Swallowed `json:"swallowed"`
	Fatal     bool        `json:"fatal"`
	Files     []string    `json:"files"`
}

// Swallowed is a run of a checkout file's text (unitDoc.Swallowed), as a node of class Lost.
type Swallowed struct {
	File string `json:"file"`
	Text *Node  `json:"text"`
}

// Error is where clang reported an error in a checkout file (it recovered: the unit's tree was written).
type Error struct {
	File string `json:"file"`
	S    uint32 `json:"s"`
}

// Include is an include directive of a checkout file the preprocessor ran: its range, the name as written, and the
// checkout file it entered (To "": a file outside the checkout, or an absent one).
type Include struct {
	File string `json:"file"`
	S    uint32 `json:"s"`
	E    uint32 `json:"e"`
	Name string `json:"name"`
	To   string `json:"to"`
}

// Absent is an include directive of a checkout file naming a file no include directory of the unit holds (File ""
// when a file outside the checkout wrote it): the unit was read as if the file were empty.
type Absent struct {
	File string `json:"file"`
	S    uint32 `json:"s"`
	E    uint32 `json:"e"`
	Name string `json:"name"`
}

// Skipped is a conditional arm the preprocessor skipped in a checkout file: its range (from the directive) and the
// directive's text.
type Skipped struct {
	File string `json:"file"`
	S    uint32 `json:"s"`
	E    uint32 `json:"e"`
	Cond string `json:"cond"`
}

// Constant is an enumerator: its name and the value clang computed.
type Constant struct {
	Name string `json:"name"`
	V    string `json:"v"`
	// Unknown: clang could not read the value the source gives it (an undefined macro in its initialiser, or a
	// preceding one's): V is clang's stand-in
	Unknown bool   `json:"unknown"`
	S       uint32 `json:"s"`
	E       uint32 `json:"e"`
}

// Decl is a declaration the emitter wrote: a function or a record.
type Decl struct {
	Decl       string     `json:"decl"`
	Constants  []Constant `json:"constants"` // an Enum's constants
	Aliased    *Type      `json:"aliased"`   // a Typedef's type
	File       string     `json:"file"`
	At         uint32     `json:"at"`
	Self       *Ref       `json:"self"`
	S          uint32     `json:"s"`
	E          uint32     `json:"e"`
	Result     *Type      `json:"result"`
	Main       bool       `json:"main"`
	Variadic   bool       `json:"variadic"` // a function with a C-style ... after its named parameters
	Doc        string     `json:"doc"`      // its doc comment as written (clang's attached comment); "" for none
	Pure       bool       `json:"pure"`
	Instance   bool       `json:"instance"`
	Access     Access     `json:"access"` // a member's
	Ctor       bool       `json:"ctor"`
	Dtor       bool       `json:"dtor"`
	Special    string     `json:"special"`
	Macro      string     `json:"macro"`
	Invalid    bool       `json:"invalid"` // the declaration's types are not the source's (clang found it invalid, or it names such a declaration)
	BadRef     bool       `json:"badref"`  // the body or initialiser names a declaration that is invalid
	Parts      bool       `json:"parts"`   // it was read as C: a body whose unread parts are written in their places (Node.Lost, Node.Unknown), the rest of it the source's
	Unread     int        `json:"unread"`  // how much of it is not known: a C declaration's Unknown, Lost and Guess; a C++ body given up counts as more than any
	Varied     bool       `json:"-"`       // set by the language on a record: units read different members of it
	ArmsDiffer bool       `json:"-"`       // set by the language: units select different arms of an #if inside it, or read different definitions of it
	// TypeName is set by the language on a record: the name it is declared under (records.name)
	TypeName    string       `json:"-"`
	Open        model.Reason `json:"-"` // set by the language: why the body is not translated (0: it is)
	MacroFile   string       `json:"macrofile"`
	Inits       []Init       `json:"inits"`
	T           *Type        `json:"t"`
	Init        *Node        `json:"init"`
	StaticLocal bool         `json:"staticlocal"`
	Params      []Param      `json:"params"`
	Body        *Node        `json:"body"`
	Final       bool         `json:"final"`
	Polymorphic bool         `json:"polymorphic"`
	Friends     bool         `json:"friends"` // a record that declares a friend function or class: code outside it may access its private members
	Union       bool         `json:"union"`
	Bases       []Base       `json:"bases"`
	Fields      []Field      `json:"fields"`
	Methods     []*Decl      `json:"methods"`
}

// Ref is the declaration a node names, as clang resolved it.
type Ref struct {
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	Q        string  `json:"q"`
	USR      string  `json:"usr"`
	Local    *uint32 `json:"local"`
	Internal bool    `json:"internal"`
	Owner    string  `json:"owner"`
	Virtual  bool    `json:"virtual"`
	Implicit bool    `json:"implicit"`
	Lambda   bool    `json:"lambda"`
	ExternC  bool    `json:"externc"`
	Builtin  bool    `json:"builtin"`
	RefType  bool    `json:"reftype"`
	Foreign  bool    `json:"foreign"` // a local of a function beyond the one being written (a local class's enclosing function)
	Storage  string  `json:"storage"` // a union member: the member that names the union's one storage (its first)
	Sig      string  `json:"sig"`
	File     string  `json:"file"`
}

// Type is a type as clang classifies its canonical form.
type Type struct {
	Class    string  `json:"class"`
	Spell    string  `json:"spell"`
	Elem     *Type   `json:"elem"`
	Len      *int64  `json:"len"`
	Result   *Type   `json:"result"`
	Params   []*Type `json:"params"`
	Variadic bool    `json:"variadic"`
	Lambda   bool    `json:"lambda"`
	System   bool    `json:"system"`
	Record   string  `json:"record"`
	Enum     string  `json:"enum"`
	Builtin  string  `json:"builtin"`
	Const    bool    `json:"const"`
	Dtor     bool    `json:"dtor"`
	// Guess: it is made on the emitter's stand-in for a type nothing the unit read declares, or on clang's own
	Guess bool `json:"guess"`
}

// Param is a function parameter.
type Param struct {
	Name    string `json:"name"`
	Local   uint32 `json:"local"`
	S       uint32 `json:"s"`
	E       uint32 `json:"e"`
	T       *Type  `json:"t"`
	Invalid bool   `json:"invalid"`
	// HasDefault: the caller may omit it (a default argument); Default the default when it is a literal
	HasDefault bool  `json:"hasdefault"`
	Default    *Node `json:"default"`
}

// Init is a constructor's member or base initialiser as written.
type Init struct {
	S     uint32 `json:"s"`
	E     uint32 `json:"e"`
	Field *Ref   `json:"field"`
	Base  bool   `json:"base"`
	Init  *Node  `json:"init"`
	T     *Type  `json:"t"`
}

// Base is a record's base.
type Base struct {
	S       uint32 `json:"s"`
	E       uint32 `json:"e"`
	T       *Type  `json:"t"`
	Dtor    *Ref   `json:"dtor"`
	DCtor   *Ref   `json:"dctor"`
	Virtual bool   `json:"virtual"`
}

// Field is a record's data member.
type Field struct {
	Name  string `json:"name"`
	S     uint32 `json:"s"`
	E     uint32 `json:"e"`
	T     *Type  `json:"t"`
	Dtor  *Ref   `json:"dtor"`
	DCtor *Ref   `json:"dctor"`
	Init  *Node  `json:"init"` // the default member initialiser (int x = 5;)
	// Invalid: the member's type is not the source's (Decl.Invalid)
	Invalid bool   `json:"invalid"`
	Access  Access `json:"access"`
}

// Access is a class member's access specifier as clang read it (written, or its class key's default); "" for a
// declaration no access rule governs (a function or variable outside every class; clang gives a C struct's field
// public).
type Access string

// Accesses.
const (
	AccessNone      Access = ""
	AccessPublic    Access = "public"
	AccessProtected Access = "protected"
	AccessPrivate   Access = "private"
)

// visibility is the model visibility of a member's access; ok false for none, or for a value the emitter does not
// write (a decode defect the caller fails on).
func (a Access) visibility() (model.Visibility, bool) {
	switch a {
	case AccessPublic:
		return model.VisibilityPublic, true
	case AccessProtected:
		return model.VisibilityInternal, true
	case AccessPrivate:
		return model.VisibilityPrivate, true
	case AccessNone:
	}
	return model.VisibilityInvalid, false
}

// Var is a variable a declaration statement declares.
type Var struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Local  uint32 `json:"local"`
	S      uint32 `json:"s"`
	E      uint32 `json:"e"`
	Static bool   `json:"static"`
	T      *Type  `json:"t"`
	Dtor   *Ref   `json:"dtor"`
	Ref    *Ref   `json:"ref"`
	Init   *Node  `json:"init"`
	// Lengths are, of an array whose length is computed as the declaration runs (C's int a[n]), the lengths, outermost first
	// (nil: a constant, which the type has)
	Lengths []*Node `json:"lengths"`
}

// Node is one node of clang's tree: its class, range, type, the declaration it names and its children.
type Node struct {
	C         string `json:"c"`
	S         uint32 `json:"s"`
	E         uint32 `json:"e"`
	T         *Type  `json:"t"`
	Ref       *Ref   `json:"ref"`
	Callee    *Ref   `json:"callee"`
	Dtor      *Ref   `json:"dtor"`
	Arrow     bool   `json:"arrow"`
	Post      bool   `json:"post"` // a postfix increment or decrement
	LV        bool   `json:"lv"`
	Qualified bool   `json:"qualified"`
	Op        string `json:"op"`
	Cast      string `json:"cast"`
	V         string `json:"v"`       // a literal's or constant's value; a dependent name's identifier (t.v, T::v; '.'-joined for a designated initialiser's unresolved fields)
	Invalid   bool   `json:"invalid"` // a sizeof or offsetof of a record clang found invalid: no value is written
	Bases     int    `json:"bases"`   // an InitListExpr of a record with bases: how many of its first values initialise them
	Vars      []Var  `json:"vars"`
	// Array: a new of an array (C++), whose N are the length (nil: none is written), the initialiser where Filled, and what the allocator
	// is given. Fixed: the length is known as it is compiled. Nullable: a length too large gives a null pointer, as the allocator throws nothing
	Array    bool    `json:"array"`
	Filled   bool    `json:"filled"`
	Fixed    bool    `json:"fixed"`
	Nullable bool    `json:"nullable"`
	N        []*Node `json:"n"`
	// Unknown: a name nothing the unit read declares, or whose declaration is invalid: nothing is known of it
	Unknown bool `json:"unknown"`
	// Lost: the node has text clang did not read (class Lost: it is nothing else). They are the functions and the
	// variables that the text names, Sets on a variable it may set, and Members the members'. Calls: it holds a call;
	// Through: one of a member, which no name of a function tells
	Lost    []*Node  `json:"lost"`
	Sets    bool     `json:"sets"`
	Members []string `json:"members"`
	Calls   bool     `json:"calls"`
	Through bool     `json:"through"`
	Init    *Node    `json:"init"`
	CondVar *Node    `json:"condvar"`
	// Consteval is an if consteval's kind (C++23: "plain" for if consteval, "negated" for if !consteval; "" for an
	// if of a condition): it has no Cond, and a run of the program takes the branch outside constant evaluation
	Consteval string    `json:"consteval"`
	Cond      *Node     `json:"cond"`
	Then      *Node     `json:"then"`
	Else      *Node     `json:"else"`
	Inc       *Node     `json:"inc"`
	Body      *Node     `json:"body"`
	Value     *Node     `json:"value"`
	RHS       *Node     `json:"rhs"`
	Label     string    `json:"label"`
	CatchVar  *Var      `json:"catchvar"`
	Lambda    *Decl     `json:"lambda"`
	LoopVar   *Var      `json:"loopvar"`
	Captures  []Capture `json:"captures"`
	// Mx is the macro whose definition spells the node's own token (nil: the token is written in the file, or is an
	// argument a macro invocation written there passes)
	Mx *Expansion `json:"mx"`
}

// Capture is a variable (or this) a lambda captures.
type Capture struct {
	S     uint32  `json:"s"`
	E     uint32  `json:"e"`
	This  bool    `json:"this"`
	ByRef bool    `json:"byref"`
	Name  string  `json:"name"`
	Local *uint32 `json:"local"`
	T     *Type   `json:"t"`
	Init  *Node   `json:"init"` // an init-capture's initialiser
}
