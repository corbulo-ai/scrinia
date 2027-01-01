package java

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// The emitter's output (javaemit/src/JavaEmit.java), decoded strictly: a key the emitter writes that this package
// does not know is a decode error, never ignored. Types and References are tables each file's nodes name by index
// (1-based; 0 is none).

type doc struct {
	Path     string `json:"path"`
	Emitter  string `json:"emitter"`
	Rejected bool   `json:"rejected"`
	Crash    string `json:"crash"` // the emitter failed on the file's tree: the failure and where it was thrown
	Types    []*Type
	Refs     []*Ref
	File     *fileNode `json:"file"`
}

// rawDoc is doc as written: the tables' rows are decoded after the document (a row names rows after it).
type rawDoc struct {
	Path     string            `json:"path"`
	Emitter  string            `json:"emitter"`
	Rejected bool              `json:"rejected"`
	Crash    string            `json:"crash"`
	Types    []json.RawMessage `json:"types"`
	Refs     []json.RawMessage `json:"refs"`
	File     *fileNode         `json:"file"`
}

type fileNode struct {
	Pkg     string   `json:"pkg"`
	Module  string   `json:"module"`
	Imports []Import `json:"imports"`
	Classes []*Class `json:"classes"`
	Errors  []Diag   `json:"errors"`
	Unknown string   `json:"unknown"` // a tree kind the construct table lacks: the file fails, named
}

// Import is an import declaration: its qualified name as written (with .* for an on-demand import), whether it is
// static, and the declaration it names when javac resolved one.
type Import struct {
	S      uint32 `json:"s"`
	E      uint32 `json:"e"`
	Static bool   `json:"static"`
	Name   string `json:"name"`
	Ref    int    `json:"ref"`
}

// Diag is an error javac reported in the file: where, its code, its message, and whether the parser reported it.
type Diag struct {
	S      uint32 `json:"s"`
	Code   string `json:"code"`
	Msg    string `json:"msg"`
	Syntax bool   `json:"syntax"`
}

// Type is one row of the type table, as javac attributed it.
type Type struct {
	P     string `json:"p"`     // a primitive, void or null
	Arr   int    `json:"arr"`   // an array of the type of this row
	C     int    `json:"c"`     // a class, interface, enum or record: its reference row
	Args  []int  `json:"args"`  // the class's type arguments
	Outer int    `json:"outer"` // the class's enclosing type, for an inner class's
	And   []int  `json:"and"`   // an intersection's types
	Or    []int  `json:"or"`    // a union's types (a multi-catch parameter's)
	Var   string `json:"var"`   // a type variable's name
	Bound int    `json:"bound"` // a type variable's erased bound; a wildcard's bound
	Wild  string `json:"wild"`  // a wildcard's kind (UNBOUND, EXTENDS, SUPER)
	Err   string `json:"err"`   // a type javac could not find: the name as written
	Other string `json:"other"` // a type of a kind the emitter does not write further
}

// Ref is one row of the reference table: a declaration javac resolved a name to.
type Ref struct {
	Kind      string          `json:"kind"` // javax.lang.model ElementKind
	Name      string          `json:"name"`
	Static    bool            `json:"static"`
	Final     bool            `json:"final"`
	Abstract  bool            `json:"abstract"`
	Access    string          `json:"access"`
	Default   bool            `json:"default"`
	Varargs   bool            `json:"varargs"`
	Synthetic bool            `json:"synthetic"`
	Bin       string          `json:"bin"` // a class's binary name (p.Outer$Inner)
	Q         string          `json:"q"`   // a class's canonical name; a package's
	Pkg       string          `json:"pkg"` // a class's package
	Origin    string          `json:"origin"`
	Module    string          `json:"module"` // a platform class's module
	Sealed    bool            `json:"sealed"`
	Iface     bool            `json:"iface"`
	Owner     int             `json:"owner"`    // a member's class, a nested class's enclosing class
	Operator  bool            `json:"operator"` // a built-in operator javac resolved
	Sig       string          `json:"sig"`      // a method's erased parameter types
	Match     string          `json:"match"`    // an instance method's override slots (name and erased parameters), one per line
	Result    int             `json:"result"`   // a method's erased result type
	Params    []int           `json:"params"`   // a method's erased parameter types
	T         int             `json:"t"`        // a variable's type
	CV        json.RawMessage `json:"cv"`       // a constant variable's value
}

// Class is a class, interface, enum, record or annotation type declared in the file.
type Class struct {
	Kind    string   `json:"kind"`
	S       uint32   `json:"s"`
	E       uint32   `json:"e"`
	Name    string   `json:"name"`
	Self    int      `json:"self"`
	Bin     string   `json:"bin"`
	Local   bool     `json:"local"`
	Anon    bool     `json:"anon"`
	Inner   bool     `json:"inner"`
	Doc     string   `json:"doc"`
	Mods    []string `json:"mods"`
	Implied bool     `json:"implicit"`
	Depr    bool     `json:"deprecated"`
	Anns    []Ann    `json:"anns"`
	TParams []TParam `json:"tparams"`
	Super   int      `json:"super"`
	Ifaces  []int    `json:"ifaces"`
	Missing []string `json:"missing"` // the supertypes that are not there, as the source names them
	// MissingOf is, for each of Missing, the type row of its first type argument (0: none).
	MissingOf []int     `json:"missingOf"`
	Permits   []int     `json:"permits"`
	Sealed    bool      `json:"sealed"`
	Members   []*Member `json:"members"`
}

// TParam is a type parameter.
type TParam struct {
	Name string `json:"name"`
	T    int    `json:"t"`
}

// Ann is an annotation as written: its type, its name as written, and its elements.
type Ann struct {
	S       uint32   `json:"s"`
	E       uint32   `json:"e"`
	T       int      `json:"t"`
	Written string   `json:"written"`
	Args    []AnnArg `json:"args"`
}

// AnnArg is an annotation element: its name (value for the single unnamed one) and its value.
type AnnArg struct {
	Name string `json:"name"`
	V    *Node  `json:"v"`
}

// Member is a member of a class: a nested class, a method or constructor, a field or enum constant, or an
// initialiser block.
type Member struct {
	M        string          `json:"m"`
	S        uint32          `json:"s"`
	E        uint32          `json:"e"`
	Class    *Class          `json:"class"`
	Name     string          `json:"name"`
	Doc      string          `json:"doc"`
	Mods     []string        `json:"mods"`
	Implied  bool            `json:"implicit"`
	Depr     bool            `json:"deprecated"`
	Varargs  bool            `json:"varargs"`
	Anns     []Ann           `json:"anns"`
	TParams  []TParam        `json:"tparams"`
	Self     int             `json:"self"`
	Ctor     bool            `json:"ctor"`
	Compact  bool            `json:"compact"`
	Record   bool            `json:"record"`
	Result   int             `json:"result"`
	Throws   []int           `json:"throws"`
	Params   []*Var          `json:"params"`
	RecvParm bool            `json:"recvparam"`
	Default  *Node           `json:"default"`
	Body     *Node           `json:"body"`
	T        int             `json:"t"`
	CV       json.RawMessage `json:"cv"` // a constant as the emitter writes it: a JSON string, number or boolean
	Init     *Node           `json:"init"`
	Kind     string          `json:"kind"` // an "other" member's tree kind
}

// Var is a variable declaration: a parameter, a local, a catch or resource variable, a pattern binding.
type Var struct {
	S        uint32 `json:"s"`
	E        uint32 `json:"e"`
	Name     string `json:"name"`
	L        int    `json:"l"`
	T        int    `json:"t"`
	Final    bool   `json:"final"`
	EFinal   bool   `json:"efinal"`
	Varargs  bool   `json:"varargs"`
	Inferred bool   `json:"inferred"`
	Anns     []Ann  `json:"anns"`
	Init     *Node  `json:"init"`
}

// Node is one node of javac's attributed tree: its kind, range, type and the declaration it names, with its kind's
// fields.
type Node struct {
	K          string          `json:"k"`
	S          uint32          `json:"s"`
	E          uint32          `json:"e"`
	T          int             `json:"t"`
	CV         json.RawMessage `json:"cv"` // a constant as the emitter writes it: a JSON string, number or boolean
	Name       string          `json:"name"`
	Ref        int             `json:"ref"`
	L          int             `json:"l"`
	Unresolved bool            `json:"unresolved"`
	V          json.RawMessage `json:"v"`
	Static     bool            `json:"static"`
	Stmts      []*Node         `json:"stmts"`
	Var        *Var            `json:"var"`
	Class      *Class          `json:"class"`
	X          *Node           `json:"x"`
	Y          *Node           `json:"y"`
	Cond       *Node           `json:"cond"`
	Then       *Node           `json:"then"`
	Else       *Node           `json:"else"`
	Body       *Node           `json:"body"`
	Init       []*Node         `json:"init"`
	Step       []*Node         `json:"step"`
	Array      bool            `json:"array"`
	Label      string          `json:"label"`
	Cases      []*Node         `json:"cases"`
	Total      bool            `json:"total"`
	Patterns   bool            `json:"patterns"`
	Lock       *Node           `json:"lock"`
	Resources  []*Node         `json:"resources"`
	Catches    []*Catch        `json:"catches"`
	Finally    *Node           `json:"finally"`
	Detail     *Node           `json:"detail"`
	Arrow      bool            `json:"arrow"`
	Labels     []*Node         `json:"labels"`
	Guard      *Node           `json:"guard"`
	Rule       *Node           `json:"rule"`
	Completes  bool            `json:"completes"`
	Pat        *Node           `json:"pat"`
	Record     int             `json:"record"`
	Nested     []*Node         `json:"nested"`
	LHS        *Node           `json:"lhs"`
	RHS        *Node           `json:"rhs"`
	Op         int             `json:"op"`
	Recv       *Node           `json:"recv"`
	PTypes     []int           `json:"ptypes"`
	VarargsT   int             `json:"varargs"`
	Args       []*Node         `json:"args"`
	Outer      *Node           `json:"outer"`
	Elem       int             `json:"elem"`
	Dims       []*Node         `json:"dims"`
	Elems      []*Node         `json:"elems"`
	Index      *Node           `json:"index"`
	To         int             `json:"to"`
	Narrow     bool            `json:"narrow"`
	Test       int             `json:"test"`
	Params     []*Var          `json:"params"`
	Expr       bool            `json:"expr"`
	Target     int             `json:"target"`
	SAM        int             `json:"sam"`
	Mode       string          `json:"mode"`
	RefKind    string          `json:"refkind"`
	Ann        *Ann            `json:"ann"`
}

// Catch is a catch clause: its variable, the types it catches, and its body.
type Catch struct {
	S     uint32 `json:"s"`
	E     uint32 `json:"e"`
	Var   *Var   `json:"var"`
	Types []int  `json:"types"`
	Body  *Node  `json:"body"`
}

// decode reads one file's document strictly.
func decode(b []byte) (*doc, error) {
	var r rawDoc
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("decoding the emitter output: %w", err)
	}
	if r.Crash != "" {
		return nil, fmt.Errorf("the emitter failed on the file: %s", r.Crash)
	}
	if r.File == nil {
		return nil, fmt.Errorf("decoding the emitter output: no file")
	}
	d := &doc{Path: r.Path, Emitter: r.Emitter, Rejected: r.Rejected, File: r.File}
	for i, raw := range r.Types {
		var t Type
		if err := strict(raw, &t); err != nil {
			return nil, fmt.Errorf("type row %d: %w", i+1, err)
		}
		d.Types = append(d.Types, &t)
	}
	for i, raw := range r.Refs {
		var x Ref
		if err := strict(raw, &x); err != nil {
			return nil, fmt.Errorf("reference row %d: %w", i+1, err)
		}
		d.Refs = append(d.Refs, &x)
	}
	if err := d.check(); err != nil {
		return nil, err
	}
	return d, nil
}

func strict(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// check proves every row a table row names is a row of its table: a reader never indexes past one; and that the
// rows a type row's term is made of (its element, bound, intersection and union types) come before it, as the
// emitter writes a type after its parts: following them ends.
func (d *doc) check() error {
	nt, nr := len(d.Types), len(d.Refs)
	in := func(what string, i, n int) error {
		if i < 0 || i > n {
			return fmt.Errorf("%s row %d of %d", what, i, n)
		}
		return nil
	}
	for i, t := range d.Types {
		for _, x := range append(append(append([]int{t.Arr, t.Outer, t.Bound}, t.Args...), t.And...), t.Or...) {
			if err := in("type", x, nt); err != nil {
				return fmt.Errorf("type row %d: %w", i+1, err)
			}
		}
		if err := in("reference", t.C, nr); err != nil {
			return fmt.Errorf("type row %d: %w", i+1, err)
		}
		for _, x := range append(append([]int{t.Arr, t.Bound}, t.And...), t.Or...) {
			if x > i {
				return fmt.Errorf("type row %d is made of row %d, not an earlier one", i+1, x)
			}
		}
	}
	for i, r := range d.Refs {
		if err := in("reference", r.Owner, nr); err != nil {
			return fmt.Errorf("reference row %d: %w", i+1, err)
		}
		for _, x := range append([]int{r.Result, r.T}, r.Params...) {
			if err := in("type", x, nt); err != nil {
				return fmt.Errorf("reference row %d: %w", i+1, err)
			}
		}
	}
	return nil
}

// typ is type row i (nil for 0).
func (d *doc) typ(i int) *Type {
	if i <= 0 || i > len(d.Types) {
		return nil
	}
	return d.Types[i-1]
}

// ref is reference row i (nil for 0).
func (d *doc) ref(i int) *Ref {
	if i <= 0 || i > len(d.Refs) {
		return nil
	}
	return d.Refs[i-1]
}

// rejected reports a document whose file javac's parser rejected: the "rejected" key the emitter writes after the
// path and the emitter's name, read from the document's head without decoding the rest.
func rejected(b []byte) (bool, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	switch t, err := dec.Token(); {
	case err != nil:
		return false, fmt.Errorf("the emitter output is no object: %w", err)
	case t != json.Delim('{'):
		return false, fmt.Errorf("the emitter output is no object: it starts with %v", t)
	}
	for i := 0; i < 3 && dec.More(); i++ {
		k, err := dec.Token()
		if err != nil {
			return false, fmt.Errorf("reading the emitter output's head: %w", err)
		}
		switch k {
		case "path", "emitter":
			if _, err := dec.Token(); err != nil {
				return false, fmt.Errorf("reading the emitter output's head: %w", err)
			}
		case "rejected":
			var v bool
			if err := dec.Decode(&v); err != nil {
				return false, fmt.Errorf("reading the emitter output's head: %w", err)
			}
			return v, nil
		default:
			return false, nil
		}
	}
	return false, nil
}
