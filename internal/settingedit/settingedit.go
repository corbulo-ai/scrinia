// Package settingedit reads the text a tool is given to change a file of settings by: a script of sed, a filter of jq. It
// says which key gets which value, only where the text says so for certain, and never what the file holds.
package settingedit

import (
	"path"
	"strings"
)

// Form is how a file writes a key and its value on a line.
type Form uint8

// Forms.
const (
	FormInvalid  Form = iota // none of them
	FormSections             // key = value, in sections: toml, ini
	FormIndented             // key: value, below other keys: yaml
	FormQuoted               // "key": value, below other keys: json
	FormFlat                 // KEY=value, of one level: env, properties
)

// forms are the forms by the ending of a file's name.
var forms = map[string]Form{
	".toml": FormSections, ".ini": FormSections, ".cfg": FormSections, ".conf": FormSections,
	".yaml": FormIndented, ".yml": FormIndented, ".json": FormQuoted, ".env": FormFlat, ".properties": FormFlat,
}

// FormOf is the form of the file named name, FormInvalid for one of no form known.
func FormOf(name string) Form { return forms[strings.ToLower(path.Ext(name))] }

// Edit is what a text does to one key of a file.
type Edit struct {
	Key     string // members joined by a dot, [n] for an entry of a list
	Part    Part   // how much of the key Key is
	Asks    bool   // done only where the file holds Was
	Was     string // Any stands in it for a text the pattern does not state
	Value   string // the value given, without the quotes of the file
	Open    string // why the value is not known, "" where it is Value
	Removes bool   // the key is taken away
}

// Any is what a Was has for a text of the file its pattern leaves open.
const Any = ".*"

// Part is how much of a key a text states.
type Part uint8

// Parts.
const (
	Whole Part = iota // the path from the top of the file
	Name              // the last member: of what, the text does not say, and each is changed
	End               // the end of a line's key: each that ends so is changed
)
