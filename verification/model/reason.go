package model

import "slices"

// Reason is why something is not known, one of a closed list. What is done with an open part is decided by it and never by the
// words of its Why, and it is what open parts are counted by: how often each fact is missing.
type Reason string

// What the graph does not say.
const (
	WhoCalls     Reason = "who calls a function"
	WhoChanges   Reason = "who changes a state"
	WhatStarts   Reason = "whether an entry reaches it"
	WhatRuns     Reason = "which function a call runs"
	OtherCode    Reason = "what code does that is not of the application"
	NotAllSteps  Reason = "all the steps of a function"
	WhichValue   Reason = "which value something has"
	WhichType    Reason = "of what type a value is"
	WhichObject  Reason = "which object something is done to"
	WhichWay     Reason = "which way control takes"
	WhetherFails Reason = "whether an operation fails"
	WhatEnds     Reason = "which operation gives back what was taken"
	SameLength   Reason = "whether a collection keeps its length"
	OfLanguage   Reason = "what the language does"
	GivenNothing Reason = "whether what begins a function ever gives it nothing here"
	OfEntry      Reason = "what an entry of the graph's lists leaves unsaid"
)

// What is no question to anybody: the graph says it, or a check does not need it.
const (
	NotNeeded   Reason = "not looked at: no check depends on it"
	NotStated   Reason = "not looked at: what should hold is not said"
	NotFollowed Reason = "known, and a model does not follow it yet"
	NotUsed     Reason = "known, and a model has no use for it yet"
)

// What a run of the model leaves out.
const (
	FirstHeld    Reason = "what it holds when the run begins"
	GivenFirst   Reason = "what the function is given"
	WrittenApart Reason = "what it holds here: a function that may run at any time meanwhile changes it"
	WrittenByAny Reason = "what it holds here: something before changed it, and of that it is not known what or whose it was"
	LeftByLoop   Reason = "what the rounds of the loop before leave in it"
	CalledAgain  Reason = "what the function is given where it comes to be called by itself"
	ReadAgain    Reason = "which of the times that it was read this is: it may have changed between them"
	NoneGiven    Reason = "what is given here"
	NotInRun     Reason = "what is computed here: a run does not compute it yet"
	WhichRuns    Reason = "which of the functions that it may be the call runs"
	NotOpened    Reason = "what the function that is called here gives and changes"
	ComesBack    Reason = "whether the function that is called here comes back"
)

// Blank says that the code does not say it: what a library does, what comes from outside, which of several runs, and in what order things
// happen that happen side by side. A run tries all that it may be, and what comes of it is said with it. What is no blank stands in the
// code, or in what is known of its language, and the model does not have it: that is not finished.
func (r Reason) Blank() bool {
	return slices.Contains([]Reason{WhoCalls, WhoChanges, WhatStarts, WhatRuns, OtherCode, WhichType, WhichObject, WhetherFails, WhatEnds, GivenNothing, OfEntry, SameLength,
		FirstHeld, GivenFirst, WrittenApart, ReadAgain, WhichRuns}, r)
}

// Held says of a blank that it is of a value that is held somewhere, and not of what a call gives or runs.
func (r Reason) Held() bool {
	return slices.Contains([]Reason{WhichType, GivenNothing, SameLength, FirstHeld, GivenFirst, WrittenApart, ReadAgain}, r)
}

// Everywhere says of a blank that it is no part of one way: code that nobody has seen may call or change something, or it may not, and that
// is the same wherever control goes. What holds rests on it.
func (r Reason) Everywhere() bool {
	return slices.Contains([]Reason{WhoCalls, WhoChanges, WhatStarts}, r)
}

// Own says that it is not the graph that does not say it. It is then no question to anybody.
func (r Reason) Own() bool {
	return slices.Contains([]Reason{NotNeeded, NotStated, NotFollowed, NotUsed}, r)
}
