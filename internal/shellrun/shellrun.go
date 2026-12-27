// Package shellrun follows a shell script for one way of calling it: which programs it runs, in what order, with which words and
// variables, and what decides each. It runs nothing. What it does not read is a gap at its place, and what the
// call does not state stays open under its name. What a command that may fail decides stands under that condition.
package shellrun

import "github.com/corbulo-ai/scrinia/internal/shellline"

// Shell is the shell a script is run by.
type Shell uint8

// Shells. Any is sh where nothing says which it is: only what the other three do alike is read.
const (
	Any Shell = iota + 1
	Dash
	Bash
	Busybox
)

// Call is how a script is run, and what is known around it.
type Call struct {
	Shell    Shell
	Name     string  // $0
	Script   bool    // Name is the file the script stands in, and not that of a shell given a text
	Args     []Value // its arguments
	ArgsOpen bool    // any others, as many as whoever runs it gives
	Env      map[string]Value
	EnvOpen  bool // a variable that is not in Env may be set all the same
	Dir      Value
	// Read is a script another reads into itself, by its path, after the first runs runs; ok is false where it is not known.
	Read func(path string, runs int) (script []shellline.Complete, ok bool)
	// Status says of a command whether it succeeds; known is false where nothing says it. nil: of none.
	Status func(words []string) (succeeds, known bool)
	// File says whether a test on a path (-d, -f …) holds after the first runs runs, which may have made it or taken it away;
	// known is false where nothing says it. nil: of none.
	File func(test, path string, runs int) (holds, known bool)
}

// Value is what a word or a variable holds: pieces one after another, none for the empty text.
type Value []Piece

// PieceKind is what a piece of a value is.
type PieceKind uint8

// Pieces.
const (
	Text     PieceKind = iota + 1 // Text
	Outside                       // the variable Name, which the call does not state; empty where it is not set
	Argument                      // the argument Name of the call (1, 2 …; # for how many, @ for each of the rest, * for them as one text), which it does not state
	Output                        // what a command prints; Name is its program, "" where that is not known
	Unknown                       // Name says what made it so: what a file or a run may tell, OneOf, EachOf and Files say
	Choice                        // X where If holds, else Y
)

// Names of Unknown of which the script says where it comes from.
const (
	// OneOf is one word of those X makes as a Word with Many: a for takes them one by one. With a Text it is one line of what X prints,
	// each of which ends with that text, a line's end or a NUL: a loop reads them.
	OneOf = "one of"
	// EachOf is X once for each that the OneOf in it may be, each a word: what the rounds of a loop put in an array.
	EachOf = "each of"
	// Files are the files of a pattern a shell looks for: Text as it is written, from the directory X, read as Globs has it.
	Files = "files"
	// WithheldText is a text of which a part is not stored: X is what is, a NUL for each such part.
	WithheldText = "withheld"
)

// Globs is how a shell reads a pattern of files, where it was told to otherwise than sh does.
type Globs struct {
	Deep   bool // ** is any number of directories
	Dots   bool // * stands for a dot a name starts with too
	None   bool // a pattern of no file is no word
	Off    bool // a pattern is a text
	Unsure bool // it may be another way
}

// Piece is a part of a value. Of Output and Unknown N tells two of one Name apart: the same N is the same text. Of a Choice too: the
// same N is the same choice, wherever it stands, so that who goes through a value need not go through one twice.
type Piece struct {
	Kind  PieceKind
	Text  string // of an argument @ and #: how many of the open ones come before it
	Name  string
	N     int  // of an argument not 0: it is one of those left in that round of a loop, and none of the call's own
	Split bool // in a word: it stands in no quotes, so the shell splits it, and where it is empty it makes no word
	If    Lit
	X, Y  Value // of Unknown, X is what its Name says
	By    int   // of Output: 1 and the run (a row of Result.Runs) that alone prints it, 0 where another may
	Globs Globs // of Files
}

// Word is a word of a command, or with If two lists of words that exclude each other: X where If holds, else Y. Many says that
// the shell may make any number of words of Value, for a piece of it is not known and stands in no quotes (Split); Whole that they are the arguments
// each as it is ("$@"), where without it each is split again and an empty one is none.
type Word struct {
	Value Value
	Many  bool
	Whole bool
	Group bool
	If    Lit
	X, Y  []Word
}

// Lit is a condition (a row of Result.Conds), or with Not its contrary. The first condition always holds.
type Lit struct {
	Cond int
	Not  bool
}

var yes, no = Lit{}, Lit{Not: true}

func (l Lit) not() Lit    { return Lit{Cond: l.Cond, Not: !l.Not} }
func (l Lit) known() bool { return l.Cond == 0 }

func litOf(b bool) Lit { return Lit{Not: !b} }

// CondKind is what a condition asks.
type CondKind uint8

// Conditions.
const (
	Always   CondKind = iota + 1
	IsSet             // the variable X[0] is set, or there is the argument
	NonEmpty          // X is not empty
	Same              // X is Y
	Matches           // X is of the pattern Pattern
	Compares          // X and Y as numbers: Test
	File              // Test (-d, -f …) of the path X
	Asked             // a test of Words that is not taken apart
	Succeeds          // the run Run succeeds
	Reached           // the end of way Run is reached
	Round             // a round of a loop: those under it run any number of times
	Once              // A held in some round of a loop
	Both              // A and B
	Either            // A or B
	Holds             // Test, of a form that is not read, holds
)

// Cond is a condition no file decides.
type Cond struct {
	Kind    CondKind
	Test    string
	X, Y    Value
	Pattern []Pattern
	Words   []Word
	A, B    Lit
	Run     int
	At      int // where in the script it stands
}

// Way is what holds where the script has got to: what held at Up, and If; or with Unless, that the end of the way If.Cond was not
// reached, where the script is left. The first is the start of the script.
type Way struct {
	Up     int
	If     Lit
	Unless bool
}

// How a command is run.
type How uint8

// How.
const (
	Waited  How = iota + 1 // the script goes on when it ends
	InPlace                // in the place of the shell: nothing after it runs
	Beside                 // the script goes on at once, or it is a side of a pipe that is not the last
	Read                   // its output is read by the script
)

// Env is a variable the script exports, or gives to one command: on top of those of Up. Unset where it takes one away;
// Any is no one variable: each that Up gives may be another from here, or none, for one of a name that is not known was set.
type Env struct {
	Up    int
	Name  string
	Value Value
	If    Lit // where it does not hold, what Up says of the variable
	Unset bool
	Any   bool
}

// Run is a command that is no part of the shell. At is where it stands in the text it was read from: script File of Result.Files.
type Run struct {
	Words    []Word
	Env      int // a row of Result.Envs
	Dir      Value
	How      How
	Way      int
	Fed      bool  // it reads what the script gives it: a here-document, or what another command prints
	Reads    Value // the Output it reads, where it is of one
	File, At int
}

// Write is a file a redirection writes, from the directory Dir, once the first Runs runs have been started.
type Write struct {
	Runs      int
	Path, Dir Value
	Way       int
	File, At  int
	By        int  // 1 and the run (a row of Result.Runs) whose output alone it takes, 0 where that is not so
	Adds      bool // what the file holds stays before it
}

// Kill is a call of kill, which may end what runs beside the script, once the first Runs runs have been started.
type Kill struct{ Runs, File, At int }

// Gap is what was not read, and where. All says that every variable is open after it, Ends that the script may have ended there,
// Shown that it is no more than a value, which stands as an unknown piece wherever it counts.
type Gap struct {
	What             string
	Reads            string // the path of the file the line reads as a script, "" where it is not known, or none
	All, Ends, Shown bool
	Way              int
	File, At         int
}

// Result is what a script does.
type Result struct {
	Runs   []Run
	Writes []Write
	Kills  []Kill
	Conds  []Cond
	Ways   []Way
	Envs   []Env
	Gaps   []Gap
	Files  []string // the scripts read: the first is the one called
}

// text is the exact text of v; ok is false where it is not known.
func (v Value) text() (string, bool) {
	switch len(v) {
	case 0:
		return "", true
	case 1:
		return v[0].Text, v[0].Kind == Text
	}
	return "", false
}

func textValue(s string) Value {
	if s == "" {
		return nil
	}
	return Value{{Kind: Text, Text: s}}
}

// join is v with w after it; texts that meet are one.
func join(v, w Value) Value {
	if len(v) == 0 {
		return w
	}
	if len(w) == 0 {
		return v
	}
	out := append(make(Value, 0, len(v)+len(w)), v...)
	if last := &out[len(out)-1]; last.Kind == Text && w[0].Kind == Text {
		last.Text += w[0].Text
		w = w[1:]
	}
	return append(out, w...)
}
