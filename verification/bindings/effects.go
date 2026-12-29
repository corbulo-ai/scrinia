package bindings

import "github.com/corbulo-ai/scrinia/verification/model"

const outside = "The result is chosen outside the program: it may be any value of its type."

var effects = of(Effects,
	Binding{Entry: "Store", Means: "A database or another keyed store is read or changed here, if the call does not fail.", Unsaid: "what is read or changed, where the uses of the store do not say it", Form: model.Places},
	Binding{Entry: "Network", Means: "Something is sent to another machine or asked of one, if the call does not fail."},
	Binding{Entry: "File", Means: "The file system is read or changed here, if the call does not fail."},
	Binding{Entry: "EnvRead", Means: outside, Outside: true},
	Binding{Entry: "Log", Means: "Something is written for people or measuring tools to read; no value of the program depends on it."},
	Binding{Entry: "TimeRead", Means: outside},
	Binding{Entry: "RandomRead", Means: "The result may be any value that the call can give.", Unsaid: "whether it is the same in each run, for it can be made to start from a fixed number", Form: model.AValue},
	Binding{Entry: "ProcExec", Means: "Another program is started here, or code is run that was made while the program runs, if the call does not fail."},
	Binding{Entry: "Codec", Means: "A value is turned into bytes or text, or back, as the result or into what is passed for it.", Unsaid: "what it then holds, and whether a type has code of its own for it", Form: model.ACall},
	Binding{Entry: "Join", Waits: true, Means: asEvent, Unsaid: withoutEvent, Form: model.ACall},
	Binding{Entry: "LockAcquire", Waits: true, Means: asEvent, Unsaid: withoutEvent, Form: model.ACall},
	Binding{Entry: "LockRelease", Means: asEvent, Unsaid: withoutEvent, Form: model.ACall},
	Binding{Entry: "Atomic", Means: "No other actor reads or writes the value between the reading and the writing of this operation."},
	Binding{Entry: "Acquire", Means: taken, Unsaid: howItReports, Form: model.ACall},
	Binding{Entry: "Release", Means: "From here on what was taken is given back."},
	Binding{Entry: "Schedule", Acts: model.Start, Means: "Another actor runs the function some time after this, unless it is called off.", Unsaid: "whether it runs while others do", Form: model.Together},
	Binding{Entry: "Cancel", Means: "A deadline or a sign to stop is set or read here.", Unsaid: "when it comes: it may have come already, or never come", Form: model.AValue},
	Binding{Entry: "Transaction", Means: asEvent, Unsaid: withoutEvent, Form: model.ACall},
	Binding{Entry: "NoReturn", Means: "Nothing after this call runs in this function: the call does not come back.", Unsaid: "whether it comes back after all, where the program can replace the function that is called", Form: model.Callees},
	Binding{Entry: "Assert", Open: "whether the test ends or goes on where the claim does not hold", Form: model.ACall},
	Binding{Entry: "TestDouble", Means: "It runs only in tests."},
	Binding{Entry: "TestSetup", Means: "It runs only in tests, before them."},
	Binding{Entry: "TestTeardown", Means: "It runs only in tests, after them."},
	Binding{Entry: "Sleep", Means: "The actor does nothing for some time while others may run; then it continues."},
	Binding{Entry: "Spawn", Acts: model.Start, Means: asEvent, Unsaid: withoutEvent, Form: model.ACall},
	Binding{Entry: "Publish", Means: "A message is handed over that others may receive, if the call does not fail.", Unsaid: "whether and how often it arrives", Form: model.ACall},
	Binding{Entry: "Blocking", Waits: true, Means: "The actor may wait here while others run.", Unsaid: "for what it waits, where no event says it", Form: model.ACall},
	Binding{Entry: "RejectionHandler", Means: "From here on the function that is passed runs when work fails that nobody waits for."},
)
