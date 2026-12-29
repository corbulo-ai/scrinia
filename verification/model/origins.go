package model

// Origins is what a value may come from, anywhere in the program: all of it where nothing is open.
type Origins struct {
	Of   []Origin `json:"of,omitempty"`
	Open []Open   `json:"open,omitempty"` // what else it may come from is not known
}

// Origin is one of them.
type Origin struct {
	Of      Subject `json:"of"`
	Is      string  `json:"is"`      // what is true of it, as a sentence
	Outside bool    `json:"outside"` // whoever is outside the program chooses it
	// Elsewhere says that somebody else had it there, such as who wrote what is stored.
	Elsewhere bool `json:"elsewhere,omitempty"`
	// Open is what is not known: whether it is chosen outside, or whether what is chosen there comes to the value as it was.
	Open []Open `json:"open,omitempty"`
	// ReachNotKnown says that no entry of the application is known to lead to a function on the way.
	ReachNotKnown bool `json:"reachNotKnown,omitempty"`
	// Way are the operations that it goes through, from the origin to the value; of an origin that is chosen outside.
	Way []Passed `json:"way,omitempty"`
}

// Passed is an operation that a value goes through, and the function that it is in.
type Passed struct {
	Of Subject `json:"of"`
	In Subject `json:"in"`
}
