package bindings

import "github.com/corbulo-ai/scrinia/verification/model"

const (
	again = "whether an actor that holds the lock may take it again; whether readers wait behind a writer that waits; whether " +
		"the call waits or fails while another holds it, or ends without the lock after a time or at a signal; and whether a wait for a " +
		"condition gives the lock back for a while"
	stillHeld    = "whether the actor still holds it, for it may have taken it more than once"
	triedFor     = "how the call reports it, whether it waits for some time, and whether the actor may take the lock again"
	taken        = "From here on something is taken that has to be given back; a call whose failure the graph states has taken nothing on the way where it failed. When the program ends it is given back by that."
	howItReports = "whether the call failed: how it says so is not known here"
	timeLimit    = "whether it stops waiting before that: after a time or at a signal"
	asEvent      = "It does what the event says that stands at the same operation."
	withoutEvent = "what it does where no event stands there"
)

var events = of(Events,
	Binding{Entry: "LockAcquire", Means: "The actor gets the lock only when nobody else holds it; from here on it holds it alone, until it is given back or the program ends.", Unsaid: again, Form: model.ALock, Acts: model.Take, Checks: []model.CheckForm{model.CheckEnded, model.CheckWaits}, Harmless: []model.CheckForm{model.CheckEnded}},
	Binding{Entry: "LockRelease", Means: "One taking of the lock is given back.", Unsaid: stillHeld, Form: model.ALock, Acts: model.Give},
	Binding{Entry: "RLockAcquire", Means: "The actor gets the lock only when nobody else holds it alone; from here on it holds it, and others may hold it with it in the same way, until it is given back or the program ends.", Unsaid: again, Form: model.ALock, Acts: model.Share, Checks: []model.CheckForm{model.CheckEnded, model.CheckWaits}, Harmless: []model.CheckForm{model.CheckEnded}},
	Binding{Entry: "RLockRelease", Means: "One shared taking of the lock is given back.", Unsaid: stillHeld, Form: model.ALock, Acts: model.Give},
	Binding{Entry: "GroupAdd", Means: "The count of the group is greater by the number passed.", Acts: model.Count},
	Binding{Entry: "GroupDone", Adds: "-1", Means: "The count of the group is less by one.", Acts: model.Count},
	Binding{Entry: "Join", Means: "The actor waits here until what it waits for has come: the end of other work, a signal, or for a group a count of 0.", Unsaid: timeLimit, Form: model.AValue, Acts: model.Wait, Checks: []model.CheckForm{model.CheckWaits}},
	Binding{Entry: "Spawn", Means: "Another actor runs the function at some time from here on; this one does not wait for its end.", Unsaid: "whether this one first waits for room, where only so many may run at once", Form: model.AValue, Acts: model.Start},
	Binding{Entry: "Once", Means: "The function runs only the first time that control comes here for this object; an actor that comes while it runs waits until it has ended.", Unsaid: "whether it runs again where it failed the first time", Form: model.ACall},
	Binding{Entry: "Schedule", Means: "Another actor runs the function some time after this, unless it is called off.", Unsaid: "whether it runs while others do", Form: model.Together, Acts: model.Start},
	Binding{Entry: "Acquire", Means: taken, Unsaid: howItReports, Form: model.ACall, Acts: model.Opens, Checks: []model.CheckForm{model.CheckEnded}},
	Binding{Entry: "Release", Means: "From here on what was taken is given back.", Acts: model.End},
	Binding{Entry: "TxBegin", Means: "From here on a transaction is open, which has to be ended; a call whose failure the graph states has opened none on the way where it failed. When the program ends, one that is open is undone.", Unsaid: howItReports, Form: model.ACall, Acts: model.Opens, Checks: []model.CheckForm{model.CheckEnded}},
	Binding{Entry: "TxEnd", Means: "If the transaction was open, it is ended here.", Unsaid: "whether its changes stay or are undone, and whether it is still open if the call fails", Form: model.AValue, Acts: model.End},
	Binding{Entry: "TxCommit", Means: "If the transaction was open and the call does not fail, it is ended here and all its changes stay.", Unsaid: "whether it is still open if the call fails, and whether its changes stay then", Form: model.AValue, Acts: model.Keep},
	Binding{Entry: "TxRollback", Means: "If the transaction was open and the call does not fail, it is ended here and none of its changes stay; if it had ended before, nothing changes.", Unsaid: "whether it is still open if the call fails", Form: model.AValue, Acts: model.Undo},
	Binding{Entry: "Send", Means: "If the call does not fail, the value is in the channel or queue, or another has taken it; where there is no room for it, the actor waits, and for ever if the channel is nothing.", Unsaid: "whether the call gives up after a time or without waiting, and whether the channel is closed or nothing", Form: model.AValue, Acts: model.Forget},
	Binding{Entry: "Receive", Means: "If the call does not fail and a value is there, the oldest or the first in the order of the queue is taken out; where there is none, the actor waits while the channel is open, and gets a value that nobody sent once it is closed. If the channel is nothing, it waits for ever.", Unsaid: "whether the call gives up after a time or without waiting, and whether the channel is closed or nothing", Form: model.AValue, Acts: model.Forget},
	Binding{Entry: "RangeReceive", Means: "Values are taken from the channel one after the other until it is closed and has none; the actor waits for each, and for ever if the channel is nothing.", Unsaid: "whether the channel is closed at some time, and whether it is nothing", Form: model.AValue, Acts: model.Forget},
	Binding{Entry: "Close", Means: "From here on the channel is closed: what is in it can still be received, and nobody waits to receive from it any more.", Acts: model.Forget},
	Binding{Entry: "SpawnStmt", Means: "Another actor runs the function at some time from here on; this one continues at once."},
	Binding{Entry: "LockTryAcquire", Means: "The actor holds the lock alone from here on exactly when the call reports that it has it.", Unsaid: triedFor, Form: model.ALock, Acts: model.Try, Checks: []model.CheckForm{model.CheckEnded}, Harmless: []model.CheckForm{model.CheckEnded}},
	Binding{Entry: "RLockTryAcquire", Means: "The actor shares the lock from here on exactly when the call reports that it has it.", Unsaid: triedFor, Form: model.ALock, Acts: model.Try, Checks: []model.CheckForm{model.CheckEnded}, Harmless: []model.CheckForm{model.CheckEnded}},
	Binding{Entry: "NotModelled", Open: "what the call does to the object", Form: model.ACall},
)

var syncObjects = of(SyncObjects,
	Binding{Entry: "Made", Means: "There is a new object each time control comes to the operation that makes it."},
	Binding{Entry: "PackageVariable", Means: "There is one such object in the running program at a time.", Unsaid: "whether the variable is given another one later, and whether each actor has a variable of its own", Form: model.SameObject},
	Binding{Entry: "Field", Means: "Each object that has the field has such an object in it.", Unsaid: "whether several have the same one, where the field only refers to it, and whether the field is given another one later", Form: model.SameObject},
)

var anchors = of(Anchors,
	Binding{Entry: "Global", Means: "Every actor that takes the lock here takes the same one.", Unsaid: "whether the variable is given another one later, and whether each actor has a variable of its own", Form: model.SameObject},
	Binding{Entry: "Param", Means: "The lock is that of the object that was passed; two calls with one object take the same lock.", Unsaid: "whether the object is given another lock in between", Form: model.SameObject},
	Binding{Entry: "Object", Means: "The lock is that of an object that the function made or found.", Unsaid: "which object it is", Form: model.SameObject},
)

var sameInstances = of(SameInstances,
	Binding{Entry: "Yes", Means: "The lock that is held is the one of the object that is read or written."},
	Binding{Entry: "No", Means: "The lock that is held is the one of another object than that which is read or written."},
	Binding{Entry: "NotDecided", Open: "whether the lock and what is read or written are of one object", Form: model.SameObject},
	Binding{Entry: "Owned", Means: "What is read or written is part of the object that has the lock."},
)

var closers = of(Closers,
	Binding{Entry: "Closed", Means: "Some code closes the channel.", Unsaid: "whether it does before this send", Form: model.Together},
	Binding{Entry: "NeverClosed", Means: "No code closes the channel."},
	Binding{Entry: "Unknown", Open: "whether some code closes the channel", Form: model.Places},
)

var callModes = of(CallModes,
	Binding{Entry: "Plain", Means: "The actor runs the function here and continues when that has ended.", Unsaid: "whether it has ended, where the function can wait or hands out one value after the other", Form: model.ACall},
	Binding{Entry: "Spawn", Acts: model.Start, Means: "Another actor runs the function at some time from here on; this one continues at once."},
	Binding{Entry: "Defer", Later: true, Means: "The function does not run here; it runs when the function around it is left, with what was passed here, unless the whole program ends first."},
	Binding{Entry: "Iterate", Means: "The function that is called runs the body of the loop, once for each element that it hands out, until the body leaves the loop."},
)

var callbacks = of(Callbacks,
	Binding{Entry: "Now", Means: "This actor runs the function that is passed once, before the call has ended."},
	Binding{Entry: "Each", Means: "This actor runs the function that is passed any number of times, or never, and only before the call has ended."},
	Binding{Entry: "Maybe", Means: "This actor runs the function that is passed once or never, and only before the call has ended."},
	Binding{Entry: "Later", Acts: model.Start, Means: "The function that is passed runs only after the call has returned, once or never."},
	Binding{Entry: "Repeated", Acts: model.Start, Means: "The function that is passed runs only after the call has returned, any number of times or never."},
)

var noReturns = of(NoReturns,
	Binding{Entry: "ProcessExit", Means: "The program ends here, and no actor of it does anything more; in a contract it is the message that ends, what it changed stays, and whoever sent it goes on.", Unsaid: "whether code that was registered for the end runs first", Form: model.ACall, Final: true},
	Binding{Entry: "GoroutineExit", Means: "This actor ends here, after the calls it has deferred or registered for that have run; nothing stops that, and the others continue.", Way: model.Quit},
	Binding{Entry: "Panic", Means: "The call always fails, and what is raised can be caught.", Unsaid: "whether the build ends the program instead", Form: model.AValue, Way: model.Raise},
	Binding{Entry: "Hook", Open: "whether it comes back: the program can replace the function that is called", Form: model.Callees},
	Binding{Entry: "Mixed", Open: "in which of several ways it does not come back", Form: model.ACall, Final: true},
)

var argumentForms = of(ArgumentForms,
	Binding{Entry: "Positional", Means: "The argument is passed to the parameter at its position, or to the one that collects the rest."},
	Binding{Entry: "Spread", Means: "The elements of the argument are passed one by one: to the parameters from its position on or, where they have names, to those of these names.", Unsaid: "how many there are", Form: model.AValue},
	Binding{Entry: "Keyword", Means: "The argument is passed to the parameter that has the name written with it, or to the one that collects such arguments."},
	Binding{Entry: "TransferValue", Means: "The argument is the amount that is paid to the contract that is called; it is passed to no parameter."},
	Binding{Entry: "GasLimit", Means: "The argument is how much the call may use before it fails; it is passed to no parameter."},
	Binding{Entry: "Salt", Means: "The argument decides the address of the contract that is made; it is passed to no parameter."},
	Binding{Entry: "BaseConstructor", Means: "The argument is passed to the constructor of the base type, not to the function it is written at."},
)

var callRuns = of(CallRuns,
	Binding{Entry: "Own", Means: "The function works on the state of this contract, and the sender stays the same."},
	Binding{Entry: "Call", Means: "The function works on the state of the contract that is called, and this contract is the sender; it may call back before it ends.", Message: true},
	Binding{Entry: "StaticCall", Means: "The function can change no state, neither its own nor that of another contract.", Message: true},
	Binding{Entry: "DelegateCall", Means: "The code of the other contract works on the state of this one, and the sender stays the same.", Message: true, Here: true},
	Binding{Entry: "CallCode", Means: "The code of the other contract works on the state of this one, and this contract is the sender.", Message: true, Here: true},
)
