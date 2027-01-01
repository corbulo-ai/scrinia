package bindings

import "github.com/corbulo-ai/scrinia/verification/model"

// Chooser is who chooses a value.
type Chooser string

// The choosers. A line of the lists below that has a meaning says one of them, for the code never takes one for granted.
const (
	Outsider Chooser = "whoever is outside the program"
	Program  Chooser = "the program itself"
)

// Of a value that a function gets as an object of its library, only a part may come from outside.
const whichPart = "which part of what the function is given comes from outside, and which part is of the application"

// originKinds are where the graph's search for what a value comes from ends. Where that names a source or an entry too, those
// lines say who chooses the value.
var originKinds = of(OriginKinds,
	Binding{Entry: "Literal", Means: "The value is a constant that is written in the code.", Chosen: Program},
	Binding{Entry: "Zero", Means: "The value is the one that a variable or a missing element has that was given none.", Chosen: Program},
	Binding{Entry: "EntryInput", Open: "what the function is given where it begins", Form: model.AValue},
	Binding{Entry: "ExternalSource", Elsewhere: true, Open: "what is read here from outside the program, and who chose it", Form: model.AValue},
	Binding{Entry: "Configuration", Means: "The value is a setting: whoever runs the program chooses it.", Chosen: Outsider},
	Binding{Entry: "LibraryResult", Elsewhere: true, Open: "what the library gives, and who chose it", Form: model.ACall},
	Binding{Entry: "AbsentArgument", Means: "The call leaves the argument out, and the library takes a value of its own for it.", Chosen: Program},
	Binding{Entry: "GlobalOutside", Open: "what the variable of the library holds, and who chose it", Form: model.AValue},
	Binding{Entry: "Allocation", Means: "The value is an object that the program makes; what is put into it has origins of its own.", Chosen: Program},
	Binding{Entry: "Function", Means: "The value is a function of the program.", Chosen: Program},
	Binding{Entry: "RuntimePanic", Means: "The value is the failure that the language raises.", Chosen: Program},
	Binding{Entry: "NoCaller", Open: "who else calls the function: nobody is known to", Form: model.Callees},
	Binding{Entry: "UnboundMethod", Means: "The value is the nothing that a method has for its object where it is called without one.", Chosen: Program},
	Binding{Entry: "Address", Open: "what is stored where this refers to", Form: model.AValue},
	Binding{Entry: "Unreached", Means: "The value is never computed: control does not come there.", Chosen: Program},
)

var inputSources = of(InputSources,
	Binding{Entry: "Path", Means: "The value is of the address that a request asks for.", Chosen: Outsider},
	Binding{Entry: "Query", Means: "The value is of the parameters in the address of a request.", Chosen: Outsider},
	Binding{Entry: "Body", Means: "The value is of the content of a request.", Chosen: Outsider},
	Binding{Entry: "Header", Means: "The value is of the headers of a request.", Chosen: Outsider},
	Binding{Entry: "Cookie", Means: "The value is of the cookies of a request.", Chosen: Outsider},
	Binding{Entry: "Form", Means: "The value is of a form that a request sends.", Chosen: Outsider},
	Binding{Entry: "Principal", Open: "which name whoever uses the program has here, and whether that is a free choice", Form: model.AValue},
	Binding{Entry: "Signer", Open: "whether the account that signed can be any text", Form: model.AValue},
	Binding{Entry: "Message", Means: "The value is of a message that the program receives.", Chosen: Outsider},
	Binding{Entry: "Args", Means: "The value is of the arguments that the program is started with.", Chosen: Outsider},
	Binding{Entry: "Env", Means: "The value is of the environment that the program is started in.", Chosen: Outsider},
	Binding{Entry: "Stdin", Means: "The value is read from the standard input of the program.", Chosen: Outsider},
	Binding{Entry: "Request", Means: "The value is of a request.", Chosen: Outsider},
	Binding{Entry: "File", Open: "who writes the file", Form: model.AValue},
	Binding{Entry: "Clock", Means: "The value is a time that the clock of the machine gives.", Chosen: Program},
	Binding{Entry: "Host", Open: "who sets this fact of the machine", Form: model.AValue},
	Binding{Entry: "Random", Means: "The value is made at random; nobody chooses it.", Chosen: Program},
	Binding{Entry: "Chain", Open: "who wrote what the chain holds here", Form: model.AValue},
)

var entryKinds = of(EntryKinds,
	Binding{Entry: "Main", Means: "The function begins with the program and is given the arguments that this is started with.", Chosen: Outsider},
	Binding{Entry: "Init", Means: "The function runs when its package is loaded, and is given nothing.", Chosen: Program},
	Binding{Entry: "Exported", Open: "who else calls the function: code outside the repository may", Form: model.Callees},
	Binding{Entry: "Test", Means: "Only a test begins the function, and gives it what it is given.", Chosen: Program},
	Binding{Entry: "HTTPRoute", Means: "The function begins for a request and is given it.", Unsaid: whichPart, Form: model.AValue, Chosen: Outsider},
	Binding{Entry: "Registered", Open: "what the library that calls the function gives it", Form: model.AValue},
	Binding{Entry: "Benchmark", Means: "Only a measurement begins the function, and gives it what it is given.", Chosen: Program},
	Binding{Entry: "Fuzz", Means: "Only a test with made up values begins the function.", Chosen: Program},
	Binding{Entry: "Example", Means: "Only an example of the documentation begins the function.", Chosen: Program},
	Binding{Entry: "RPC", Means: "Another program calls the function and chooses what it is given.", Unsaid: whichPart, Form: model.AValue, Chosen: Outsider},
	Binding{Entry: "Message", Means: "The function begins for a transaction, and whoever sends that chooses what it is given.", Unsaid: whichPart, Form: model.AValue, Chosen: Outsider},
	Binding{Entry: "Query", Means: "The function begins for a question to the chain, and whoever asks chooses what it is given.", Unsaid: whichPart, Form: model.AValue, Chosen: Outsider},
	Binding{Entry: "BlockHook", Open: "what the chain gives the function for each block", Form: model.AValue},
	Binding{Entry: "Genesis", Open: "what the first state of the chain gives the function", Form: model.AValue},
	Binding{Entry: "Consumer", Means: "The function begins for a message from a queue, and whoever sends that chooses what it is given.", Unsaid: whichPart, Form: model.AValue, Chosen: Outsider},
	Binding{Entry: "Scheduled", Means: "A clock begins the function, and nobody outside gives it anything.", Chosen: Program},
	Binding{Entry: "Command", Means: "The function begins for a command line and is given its arguments.", Unsaid: whichPart, Form: model.AValue, Chosen: Outsider},
	Binding{Entry: "Module", Open: "what the framework gives the function", Form: model.AValue},
	Binding{Entry: "Upgrade", Open: "what the chain gives the function when it changes its version", Form: model.AValue},
	Binding{Entry: "GovProposal", Open: "what the proposal gives the function, and who chose it", Form: model.AValue},
	Binding{Entry: "Proposer", Open: "what the validator gives the function for its block", Form: model.AValue},
)

// textAfter is what is not known of a text that goes through code that is not followed.
const textAfter = "whether a text that goes in can still do harm where it comes out"
