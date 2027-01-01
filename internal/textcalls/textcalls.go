// Package textcalls is what calls of the languages' own libraries do with a text: how one compares a text with another, and
// what one changes of the text it is given. A reader of the graph asks it by the names a call's callees have there; nothing of it
// is stored in an index.
package textcalls

import (
	"maps"
	"slices"
	"strings"
)

// Match is how a call compares.
type Match string

// The ways to compare.
const (
	Equal    Match = "Equal"    // the whole text
	Prefix   Match = "Prefix"   // its beginning
	Suffix   Match = "Suffix"   // its end
	Contains Match = "Contains" // any part of it
	Pattern  Match = "Pattern"  // a pattern
	Member   Match = "Member"   // whether a set, a list or the keys of a map hold it
)

// Case is what a call makes of upper and lower case.
type Case uint8

// What it makes of it.
const (
	Exact     Case = iota // they differ
	Ignored               // they are the same
	OfPattern             // the pattern decides, by a flag of its own or of the call that makes it
)

// Receiver is the position of the object a method is called on; arguments count from 0. In Ruby argument 0 is the call's block.
const Receiver = -1

// None is no position.
const None = -2

// Comparison is a call that compares the text at Text with what is at With.
type Comparison struct {
	How        Match
	Text, With int
	Case       Case
	Flags      int // for a pattern: the argument that holds more flags, None for none
	// Any: it takes values of every type (Objects.equals, a map's keys), and compares a text only where one of the two is one
	Any bool
}

// Kind is what a call makes of a text.
type Kind string

// What it makes of it.
const (
	LowerCase     Kind = "LowerCase"
	UpperCase     Kind = "UpperCase"
	Decoded       Kind = "Decoded"       // %2F is /
	Encoded       Kind = "Encoded"       // / is %2F
	Trimmed       Kind = "Trimmed"       // spaces, or the characters at Part, are gone from its ends
	PrefixRemoved Kind = "PrefixRemoved" // the text at Part is gone from its beginning
	SuffixRemoved Kind = "SuffixRemoved"
	PrefixAdded   Kind = "PrefixAdded"
	SuffixAdded   Kind = "SuffixAdded"
	Cut           Kind = "Cut"        // a part of it, by a position or a separator
	Replaced      Kind = "Replaced"   // what is at Part is another text
	Normalized    Kind = "Normalized" // ., .. and doubled separators are gone, or it is read as an address
)

// Change is a call whose result is the text at Text, changed by what is at Part.
type Change struct {
	Kind       Kind
	Text, Part int
}

// Call is what is known of a call.
type Call struct {
	Compares *Comparison
	Changes  *Change
	// ByName: only the method's name is known, not whose method it is
	ByName bool
}

// Of is what is known of a call whose callee goes by one of names, as the graph names it ("globalThis.String.startsWith"). ok is
// false where nothing is. Parameter types behind a name (Java's overloads) are not looked at.
func Of(names []string) (c Call, ok bool) {
	for _, n := range names {
		n, _, _ = strings.Cut(n, "(")
		if c, ok = calls[n]; ok {
			return c, true
		}
	}
	return Call{}, false
}

// OfMethod is what a method of that name does in the language where its receiver's type is not known. Only methods whose name
// says it in every library are here: a get or a replace may be anything's. One that compares with its receiver (match, test) says
// it of a pattern only: whether the receiver is one is the caller's to see.
func OfMethod(language, method string) (c Call, ok bool) {
	c, ok = methods[language][method]
	c.ByName = true
	return c, ok
}

// Maker is a call that makes a pattern: the arguments that hold its text and its flags (None for none).
type Maker struct{ Text, Flags int }

// MakesPattern is the maker of one of names.
func MakesPattern(names []string) (Maker, bool) {
	for _, n := range names {
		n, _, _ = strings.Cut(n, "(")
		if m, ok := makers[n]; ok {
			return m, true
		}
	}
	return Maker{}, false
}

// IgnoresCase reports whether a flag of a pattern says that case does not count: the letter i among letters (JavaScript, Ruby),
// Java's Pattern.CASE_INSENSITIVE (2) and Python's re.IGNORECASE (2) or Ruby's Regexp::IGNORECASE (1) in a number, or the
// constant's name.
func IgnoresCase(language, flags string) bool {
	if n, ok := number(flags); ok {
		if language == "Ruby" {
			return n&1 != 0
		}
		return n&2 != 0
	}
	switch name := flags[strings.LastIndexAny(flags, ".:")+1:]; name {
	case "I", "IGNORECASE", "CASE_INSENSITIVE":
		return true
	}
	return language != "Python" && language != "Java" && strings.Trim(flags, "dgimnosuvxye") == "" && strings.Contains(flags, "i")
}

func number(s string) (n int, ok bool) {
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, s != ""
}

// PatternIgnoresCase reports whether the text of a pattern says so itself: (?i) at its beginning, among other letters or not, or
// the i behind a literal's last slash (/^a/i).
func PatternIgnoresCase(text string, literal bool) bool {
	if literal {
		if i := strings.LastIndexByte(text, '/'); i > 0 {
			if strings.Contains(text[i+1:], "i") {
				return true
			}
			text = text[1:i]
		}
	}
	text = strings.TrimLeft(text, "^")
	rest, ok := strings.CutPrefix(text, "(?")
	if !ok {
		return false
	}
	on, _, ok := strings.Cut(rest, ")")
	on, _, _ = strings.Cut(on, ":")
	on, _, _ = strings.Cut(on, "-")
	return ok && strings.Trim(on, "aimsuxULd") == "" && strings.Contains(on, "i")
}

// Names are the names of the calls that compare a text (compare) or change one, sorted; those of methods known by their name alone
// among them, as the graph names a call whose callee it does not know.
func Names(compare bool) []string {
	set := map[string]bool{}
	for _, of := range []map[string]Call{calls, methods["Python"], methods["Ruby"]} { // JavaScript's stand beside them under their full names
		for name, c := range of {
			if compare && c.Compares != nil || !compare && c.Changes != nil {
				set[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}
