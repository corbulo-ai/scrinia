package bindings

import "github.com/corbulo-ai/scrinia/verification/model"

const (
	allowedHere = "which values may come here from outside"
)

var roles = of(Roles,
	Binding{Entry: "request_input", Means: "The result is chosen by whoever sends the request: it may be any value of its type.", Outside: true},
	Binding{Entry: "archive_entry_name", Means: "The result is chosen by whoever made the archive: it may be any text.", Outside: true},
	Binding{Entry: "weak_random", Means: "Whoever has seen earlier results can compute this one."},
	Binding{Entry: "sql_query", Means: "The argument is run as a command by a database: a text from outside in it can change what the command does.", Checks: []model.CheckForm{model.CheckNotFrom}},
	Binding{Entry: "shell_command", Means: "The argument is run as a command line: a text from outside in it can add commands.", Checks: []model.CheckForm{model.CheckNotFrom}},
	Binding{Entry: "process_exec", Means: "The argument decides which program is started.", Unsaid: allowedHere, Form: model.AValue},
	Binding{Entry: "code_eval", Means: "The argument is run as code of the program: a text from outside in it can do whatever the program can.", Checks: []model.CheckForm{model.CheckNotFrom}},
	Binding{Entry: "deserialize", Means: "Objects are made from the argument: bytes from outside can decide which types are made and run code of theirs.", Checks: []model.CheckForm{model.CheckNotFrom}},
	Binding{Entry: "file_path", Means: "The argument decides which file is opened, written or removed.", Unsaid: allowedHere, Form: model.AValue},
	Binding{Entry: "redirect_url", Means: "The argument decides which address the client is sent to.", Unsaid: allowedHere, Form: model.AValue},
	Binding{Entry: "outbound_url", Means: "The argument decides which address the server asks.", Unsaid: allowedHere, Form: model.AValue},
	Binding{Entry: "template_source", Means: "The argument is run as a template: a text from outside in it can read what the template can.", Checks: []model.CheckForm{model.CheckNotFrom}},
	Binding{Entry: "response_body", Means: "The argument is sent to the client.", Unsaid: "what the client may see", Form: model.AValue},
	Binding{Entry: "clear_store", Means: "The argument is written to storage that outlives the program, readable for whoever can read the storage."},
	Binding{Entry: "escape_html", Means: "Nothing in the result is read as markup in the text of a page."},
	Binding{Entry: "escape_shell", Means: "A command line of the kind the call is made for reads the result as one word, whatever is in it.", Unsaid: "whether the command line is of that kind", Form: model.AValue},
	Binding{Entry: "escape_url", Means: "The result is one part of an address: nothing in it separates parts."},
	Binding{Entry: "numeric_parse", NoText: true, Means: "The result is a number: no text from outside is left in it."},
	Binding{Entry: "containment", Means: "The result is one segment of a path: it has no separator in it.", Unsaid: "whether it can be the name of the folder above", Form: model.AValue},
	Binding{Entry: "canonicalize", Means: "The result is a path in its one standard form; where it leads is not limited.", Unsaid: "whether it leads to the same file, where links are not followed", Form: model.AValue},
	Binding{Entry: "password", Means: "The argument is a password as a person types it."},
	Binding{Entry: "secret_key", Means: "The argument is a key: whoever has it can sign or read what it protects."},
	Binding{Entry: "private_key", Means: "The argument is the key of an account, or the words it is made of: whoever has it can act for the account."},
	Binding{Entry: "connection_string", Means: "The argument says which database is used.", Unsaid: "whether a password is in it", Form: model.AValue},
	Binding{Entry: "verification", Means: "The call reports success only if the signature or digest belongs to the message and the key that are passed."},
	Binding{Entry: "authentication", Means: "The call reports success only if the credentials are those the server has.", Unsaid: "whose they are", Form: model.AValue},
	Binding{Entry: "rate_limit", Means: "The call reports success only while the allowed number of tries is not used up.", Unsaid: "how many are allowed, and for whom", Form: model.AValue},
	Binding{Entry: "authenticating_middleware", Means: "The handler runs only for a request whose credentials are those the server has.", Unsaid: "whose they are", Form: model.AValue},
	Binding{Entry: "rate_limiting_middleware", Means: "The handler runs only while the allowed number of requests of the client is not used up.", Unsaid: "how many are allowed", Form: model.AValue},
	Binding{Entry: "non_gating_middleware", Means: "The function never refuses a request for who sends it or for how many it has sent.", Unsaid: "whether it refuses one for another reason", Form: model.ACall},
)
