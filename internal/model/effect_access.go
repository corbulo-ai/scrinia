package model

import "strings"

// EffectAccess is which way a call's effect of a directional label (LabelStore, LabelFile) moves data: it reads the
// store or file, or writes it (creates, updates, deletes). A call no row states it for is not known, never "neither".
type EffectAccess uint8

// Effect accesses.
const (
	AccessInvalid EffectAccess = iota // zero value; never stored
	AccessRead                        // the call reads the store or the file
	AccessWrite                       // the call writes it: creates, updates or deletes
	// AccessUnknown: the rule decides the direction from an operand (AccessBasis) and the call's operand does not
	// decide it (a statement text, a flag or a mode not written as a literal at the call).
	AccessUnknown
)

// AccessBasis is how a row's direction is decided.
type AccessBasis uint8

// Access bases.
const (
	AccessBasisInvalid AccessBasis = iota // zero value; never stored
	AccessByRule                          // the catalogue rule states it (os.WriteFile writes, sql.DB.Exec writes)
	// AccessByStatement: the verb class of the SQL statement the call is given, read from the text its operand is
	// written with at the call (StatementAccess)
	AccessByStatement
	// AccessByOpenMode: the open flags or mode the call is given, a literal at the call (OpenFlagsAccess,
	// OpenModeAccess): os.OpenFile's flag, fs.open's flags
	AccessByOpenMode
)

// DirectionalLabel reports whether label k has a direction a rule may state (EffectAccesses).
func DirectionalLabel(k LabelKind) bool { return k == LabelStore || k == LabelFile }

// EffectAccesses are, per labelled library call of the function whose rules state how the direction of a
// directional label is decided, the call's direction for that label (derive across, from the catalogue's
// catalog.Access forms): one row per (call, label), in (Call, Label) order. A labelled call with no row has a
// direction no rule states: not known.
type EffectAccesses struct {
	Call   []OpIx         // the call
	Label  []LabelKind    // the directional label
	Access []EffectAccess // read, write, or AccessUnknown when the operand the rule reads does not decide it
	By     []AccessBasis  // how it is decided
}

// StatementAccess is the direction of a SQL statement from the text it starts with: the verb class of its first
// keyword after whitespace, comments and opening parentheses. A query (SELECT, VALUES, SHOW, a WITH whose every
// common table expression and main statement is one, an EXPLAIN of a query or of a statement it does not run) is
// AccessRead; INSERT, UPDATE, DELETE, REPLACE, UPSERT, MERGE, CREATE, ALTER, DROP, TRUNCATE (and a WITH or EXPLAIN
// ANALYZE that runs one) are AccessWrite. ok is false for any other statement (PRAGMA, SET, CALL, COPY, BEGIN), a
// SELECT naming INTO (SELECT INTO makes a table or writes a variable or file), and a text that ends before the class
// is read (the rest is written at run time). A query is read by its verb only: a function it calls may still write
// (nextval, a user function); that is not decided here.
func StatementAccess(text string) (EffectAccess, bool) {
	return statementTokens(sqlTokens(text))
}

// sqlToken is one token of a statement: an upper-cased word, or one punctuation byte.
type sqlToken struct {
	word  string
	punct byte
}

// sqlWordStart are the bytes a keyword or name starts with, sqlWordByte those it continues with.
const (
	sqlWordStart = "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	sqlWordByte  = sqlWordStart + "0123456789"
)

// sqlTokens splits SQL text into words and punctuation, skipping whitespace, comments and quoted strings and
// identifiers (a quoted identifier is a word that is never a keyword; a string is dropped).
func sqlTokens(s string) []sqlToken {
	var out []sqlToken
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			i++
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return out // an unterminated comment: the text ends inside it
			}
			i += end + 4
		case c == '\'' || c == '"' || c == '`':
			end := strings.IndexByte(s[i+1:], c)
			if end < 0 {
				return append(out, sqlToken{punct: '?'}) // unterminated: what follows is not known
			}
			if c != '\'' {
				out = append(out, sqlToken{word: "\x00"}) // a quoted identifier: a name, never a keyword
			}
			i += end + 2
		case strings.IndexByte(sqlWordStart, c) >= 0:
			j := i
			for j < len(s) && strings.IndexByte(sqlWordByte, s[j]) >= 0 {
				j++
			}
			out = append(out, sqlToken{word: strings.ToUpper(s[i:j])})
			i = j
		default:
			out = append(out, sqlToken{punct: c})
			i++
		}
	}
	return out
}

var (
	sqlReads  = map[string]bool{"SELECT": true, "VALUES": true, "SHOW": true}
	sqlWrites = map[string]bool{"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true, "UPSERT": true, "MERGE": true,
		"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true}
)

// statementTokens classifies one statement's tokens.
func statementTokens(t []sqlToken) (EffectAccess, bool) {
	for len(t) > 0 && t[0].punct == '(' {
		t = t[1:]
	}
	if len(t) == 0 || t[0].word == "" {
		return AccessInvalid, false
	}
	switch w := t[0].word; {
	case sqlWrites[w]:
		return AccessWrite, true
	case w == "SELECT":
		for _, x := range t[1:] {
			if x.word == "INTO" {
				return AccessInvalid, false
			}
		}
		return AccessRead, true
	case sqlReads[w]:
		return AccessRead, true
	case w == "WITH":
		return withAccess(t[1:])
	case w == "EXPLAIN":
		return explainAccess(t[1:])
	}
	return AccessInvalid, false
}

// withAccess classifies a WITH statement after its keyword: each common table expression's body, then the main
// statement; a write in any is a write, every one a read is a read.
func withAccess(t []sqlToken) (EffectAccess, bool) {
	if len(t) > 0 && t[0].word == "RECURSIVE" {
		t = t[1:]
	}
	acc := AccessRead
	for {
		// name [(columns)] AS [NOT] [MATERIALIZED] ( body )
		if len(t) == 0 || t[0].word == "" {
			return AccessInvalid, false
		}
		t = t[1:]
		if len(t) > 0 && t[0].punct == '(' {
			_, rest, ok := sqlGroup(t)
			if !ok {
				return AccessInvalid, false
			}
			t = rest
		}
		if len(t) == 0 || t[0].word != "AS" {
			return AccessInvalid, false
		}
		t = t[1:]
		for len(t) > 0 && (t[0].word == "NOT" || t[0].word == "MATERIALIZED") {
			t = t[1:]
		}
		body, rest, ok := sqlGroup(t)
		if !ok {
			return AccessInvalid, false
		}
		a, ok := statementTokens(body)
		if !ok {
			return AccessInvalid, false
		}
		if a == AccessWrite {
			acc = AccessWrite
		}
		t = rest
		if len(t) > 0 && t[0].punct == ',' {
			t = t[1:]
			continue
		}
		break
	}
	a, ok := statementTokens(t)
	if !ok {
		return AccessInvalid, false
	}
	if a == AccessWrite {
		acc = AccessWrite
	}
	return acc, true
}

// explainAccess classifies an EXPLAIN after its keyword: EXPLAIN shows a plan and runs nothing, EXPLAIN ANALYZE runs
// the statement; a parenthesized option list may hold ANALYZE with a value, so with one only a query is decided.
func explainAccess(t []sqlToken) (EffectAccess, bool) {
	analyze, options := false, false
	if len(t) > 0 && t[0].punct == '(' {
		opts, rest, ok := sqlGroup(t)
		if !ok {
			return AccessInvalid, false
		}
		for _, x := range opts {
			analyze = analyze || x.word == "ANALYZE"
		}
		options, t = true, rest
	}
	for len(t) > 0 && t[0].word != "" && !sqlReads[t[0].word] && !sqlWrites[t[0].word] && t[0].word != "WITH" {
		analyze = analyze || t[0].word == "ANALYZE" || t[0].word == "ANALYSE"
		t = t[1:] // ANALYZE, VERBOSE, QUERY PLAN, FORMAT x, …
	}
	a, ok := statementTokens(t)
	switch {
	case !ok:
		return AccessInvalid, false
	case a == AccessRead:
		return AccessRead, true
	case options:
		return AccessInvalid, false
	case analyze:
		return AccessWrite, true
	}
	return AccessRead, true
}

// sqlGroup splits t, which starts with "(", into the tokens inside the balanced group and those after it.
func sqlGroup(t []sqlToken) (in, rest []sqlToken, ok bool) {
	if len(t) == 0 || t[0].punct != '(' {
		return nil, nil, false
	}
	depth := 0
	for i, x := range t {
		switch x.punct {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return t[1:i], t[i+1:], true
			}
		case '?':
			return nil, nil, false
		}
	}
	return nil, nil, false
}

// OpenFlagsAccess is the direction of a POSIX open flag set (Go's os.OpenFile flag, Node's numeric fs flags): its
// access mode (the low two bits, O_RDONLY 0, O_WRONLY 1, O_RDWR 2 on every platform Go and libuv build for). A
// write-only or read-write open is AccessWrite; O_RDONLY with no other flag is AccessRead. O_RDONLY with another
// flag is not decided: which bit is O_CREATE, O_TRUNC or O_APPEND (a write) and which O_SYNC or O_CLOEXEC (none) is
// the platform's.
func OpenFlagsAccess(flags uint64) (EffectAccess, bool) {
	switch flags & 3 {
	case 1, 2:
		return AccessWrite, true
	case 0:
		if flags == 0 {
			return AccessRead, true
		}
	}
	return AccessInvalid, false
}

// OpenModeAccess is the direction of an fopen-style mode or flag string (Node's fs flags 'r', 'rs', 'w', 'a+',
// 'wx'; C's and Python's open modes): any of w, a, x or + opens for writing, a mode of r alone (with s, b or t)
// for reading. ok is false for a string with any other character.
func OpenModeAccess(mode string) (EffectAccess, bool) {
	if mode == "" {
		return AccessInvalid, false
	}
	write, read := false, false
	for i := 0; i < len(mode); i++ {
		switch mode[i] {
		case 'w', 'a', 'x', '+':
			write = true
		case 'r':
			read = true
		case 's', 'b', 't':
		default:
			return AccessInvalid, false
		}
	}
	switch {
	case write:
		return AccessWrite, true
	case read:
		return AccessRead, true
	}
	return AccessInvalid, false
}
