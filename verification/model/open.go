package model

// Open is something that is not known. Whatever runs the model takes it for any value: what holds then holds whatever it
// is, and a failure that rests on it is none until it is known.
type Open struct {
	Form   OpenForm  `json:"form"`
	About  []Subject `json:"about"`            // what it is asked of, so that one answer can serve every place that is about the same
	Offers []Subject `json:"offers,omitempty"` // what the graph knows it may be
	Said   string    `json:"said,omitempty"`   // About[0] as somebody who knows the program and not the graph calls it
	Reason Reason    `json:"reason"`
	Why    string    `json:"why"`            // the reason in words, for this place
	Read   string    `json:"read,omitempty"` // what to read to find it, where the graph says it
	More   string    `json:"more,omitempty"` // where the graph may still say it: the name under which the model grows by it
}

// OpenForm is what an answer to an open part looks like.
type OpenForm string

// The forms of open parts.
const (
	AValue     OpenForm = "value"       // a range, a set, or how it stands to another value
	Callees    OpenForm = "callees"     // which functions, and whether these are all
	ACall      OpenForm = "call"        // what unknown code gives, writes and calls back, and whether it can fail
	Together   OpenForm = "together"    // whether two run at the same time on one object, and how many at most
	SameObject OpenForm = "same object" // yes or no
	ALock      OpenForm = "lock"        // whether its holder may take it again, and whether a writer that waits stops readers
	ATable     OpenForm = "table"       // pairs: old to new, begun to ended, copy to source
	Places     OpenForm = "operations"  // which operations or fields have a role
)
