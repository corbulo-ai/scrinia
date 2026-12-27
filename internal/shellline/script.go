package shellline

// A script is read in two steps: its words with what each is made of (word.go), and its commands with what decides whether
// each runs (parse.go). Both follow the POSIX shell (XCU 2) and what bash adds to it. The grammar takes both for any script:
// where another shell reads a construct of bash as something else, whoever runs the script has to say that it differs.

// Complete is one complete command of a script: what the shell reads before it runs any of it. It is the bytes I to J of the
// text. Asides are the comments and the lines of here-documents in it, in order.
type Complete struct {
	I, J   int
	List   List
	Asides []Aside
}

// Aside is a comment, or with Here the lines of a here-document: the bytes I to J of the text. Runs says that such lines hold a
// command, Commands where those stand that have a place there, and Open that the text ends before the line that ends them. Apart says that it
// stands in a command written `…` with backslashes, which has no such place in the text: I and J are that whole part.
type Aside struct {
	I, J                    int
	Here, Runs, Open, Apart bool
	Commands                [][2]int
}

// List are statements that run one after another.
type List []Statement

// Statement is an and-or list: pipelines joined by && and || (Ops, one fewer than Pipes), run beside what follows with
// Background.
type Statement struct {
	Pipes      []Pipeline
	Ops        []string
	Background bool
}

// Pipeline are commands each reading what the one before writes. Not turns its status round.
type Pipeline struct {
	Not      bool
	Commands []*Node
}

// NodeKind is what a command is.
type NodeKind uint8

// The commands of a shell.
const (
	Simple   NodeKind = iota + 1 // assignments (Sets), words and redirections
	If                           // Arms: each a condition and a body; of the last, an else, the condition is nil
	Case                         // Words: the text looked at. Arms: each its Patterns and its body
	For                          // Name takes each of Words; without In, each argument
	ForArith                     // for ((…)): Words are the text between the brackets
	While                        // Cond and Body
	Until                        // Cond and Body
	Group                        // { … }: Body
	Subshell                     // ( … ): Body
	Function                     // Name (written as Words) is defined as the one command of Body
	Test                         // [[ … ]]: Test
	Arith                        // ((…)): Words are the text between the brackets
	Select                       // select: as For
)

// Node is one command. I and J are its bytes of the text.
type Node struct {
	Kind       NodeKind
	I, J       int
	Name       string
	In         bool
	Sets       []Word
	Words      []Word
	Redirects  []Redirect
	Arms       []Arm
	Cond, Body List
	Test       *Condition
}

// Arm is one side of an if or a case. Falls says how a case goes on after its body: "" (it ends), & (into the next body), or
// ;& (with the next patterns).
type Arm struct {
	Cond     List
	Else     bool
	Patterns []Word
	Body     List
	Falls    string
}

// Condition is a test of [[ … ]]: And, Or and Not of others (X, Y), or an operator with its words: one for -n and the like
// (a word alone is -n), two for a comparison.
type Condition struct {
	Op    string
	At    Word // Op where it is written, none for a word alone
	X, Y  *Condition
	Words []Word
}

// Redirect is a redirection: Op with the stream before it ("" for the one it is of by itself). Here is the text of a
// here-document.
type Redirect struct {
	Stream, Op string
	Target     Word
	Here       *Here
}

// Here is a here-document: what its lines hold, as one word that is not split. Missing says that the text ends before it.
type Here struct {
	Parts   []Part
	Missing bool
	I, J    int // its lines, without the one that ends it

	ends   string
	quoted bool // nothing in it is replaced
	tabs   bool // the tabs before a line are left out
}

// PartKind is what a part of a word is.
type PartKind uint8

// The parts of a word.
const (
	PartText    PartKind = iota + 1 // Text as it is; with Quoted no character of it is one of a pattern
	PartParam                       // a parameter: Name, with Op and its arguments
	PartCommand                     // $(…): Run, whose output takes its place
	PartArith                       // $((…)): Arg
	PartProcess                     // <(…) or >(…): Run, beside the command; Op is < or >
	PartExt                         // a pattern of bash as written: @(a|b)
)

// Part is a part of a word. Quoted says that it stands within quotes: the shell makes no words of what it gives.
type Part struct {
	Kind     PartKind
	Quoted   bool
	Bash     bool // written as only bash reads it ($'…')
	Text     string
	Name     string
	Op       string // of a parameter: :- - := = :? ? :+ + # ## % %% / // /# /% ^ ^^ , ,, : @…; "" for its value
	Length   bool   // ${#X}
	Indirect bool   // ${!X}
	Index    []Part // X[…]
	Indexed  bool
	Arg      []Part // what follows Op
	Arg2     []Part // what follows a second / or :
	Two      bool   // there is a second one
	Run      []Complete
	Apart    bool // Run is written with backslashes that are taken off: its words have no places of their own in the text
	Unread   bool // it cannot be read, and may run something (Commands alone passes over that)
	I, J     int
}

// Assign is what a word NAME=value sets: value is Value, or with List the words of an array.
type Assign struct {
	Name   string
	Index  string // NAME[Index]=…, as written
	Append bool
	Value  []Part
	List   bool
	Words  []Word
}
