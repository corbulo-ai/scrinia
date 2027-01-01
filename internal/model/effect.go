package model

// EffectRole is what an operand of an effect call is to the effect (primitive W22): the catalogue rule's.
type EffectRole uint8

// Effect roles.
const (
	EffectRoleInvalid  EffectRole = iota // zero value; never stored
	EffectPath                           // a filesystem path
	EffectData                           // the bytes or body written or sent
	EffectMode                           // a permission or mode
	EffectQuery                          // a query's text
	EffectQueryParam                     // a parameter bound into a query
	EffectCommand                        // the program a subprocess runs
	EffectCommandArg                     // an argument of that program
	EffectURL                            // a URL
	EffectHost                           // a host or address
	EffectKey                            // a key of keyed state
	EffectValue                          // the value stored under a key
	EffectPattern                        // a pattern (a glob, a regular expression)
	EffectFormat                         // a format string
	EffectTemplateText                   // a template's source text
	EffectTemplateData                   // the data a template is executed with
	EffectTable                          // a table or collection name
	EffectTopic                          // a topic, queue or task name: what a publication or an invocation by name names, and the name a subscription or registration receives under
	EffectUnstated                       // the rule labels the call and does not say its roles are complete: no operand's role is read from silence
	EffectMethod                         // the request method of a network request (http.NewRequest's argument 0); with no operand, the method the rule states (http.Get: GET)
	EffectTextPart                       // a value the call writes into the text it produces, in operand order (fmt.Sprint's operands)
	EffectPathElement                    // an element of a path the call joins with single slashes and cleans (path.Join, url.JoinPath's elements)
	EffectSeparator                      // the text the call puts between the elements it joins (strings.Join's separator)
	EffectBase                           // the URL a reference is resolved against or joined onto (new URL(path, base)'s base, url.JoinPath's base)
	EffectRequest                        // a request object whose method and URL are those of the call that made it (http.Client.Do's request)
	// EffectHandlerName is the function a registration serves under its declared name where no EffectTopic operand
	// of the call gives one (Temporal's default activity and workflow names: the function's or method's own name)
	EffectHandlerName
	// EffectHandlerPath is the function a registration serves under its name as its unit declares it, module
	// included, where no EffectTopic operand of the call gives one (Celery's default task name, module.function)
	EffectHandlerPath
	// EffectFormatBraces is a format string in std::fmt's syntax (Rust's format!: {} {0} {name} {:?}, "{{" and "}}"
	// the braces), where EffectFormat is one in Go's fmt verbs: FormatPieces reads each by its role
	EffectFormatBraces
	// EffectCallablePath is an invocation's name that is a function's import path, module included (RQ's
	// enqueue("app.tasks.add")): it invokes the function of the program declared under that name, which no
	// registration names (the worker imports it by the path)
	EffectCallablePath
	// EffectTopicPrefix is a prefix of the names a registration receives (asynq's ServeMux pattern: a task type the
	// pattern is a prefix of is handled by it)
	EffectTopicPrefix
	EffectStatementRows // the object whose last statement's rows the call returns (a DB-API cursor's fetchone: its receiver)
	EffectTransaction   // the transaction the call's statement runs in (a transaction object's own exec: its receiver)
	// A statement built by a chain of calls (a query builder: diesel's `folders::table.filter(folders::uuid.eq(id)).first(conn)`,
	// SeaORM's `Entity::find().filter(Column::X.eq(v)).all(db)`): the calls are the statement's parts, the persisted-data run
	// reads the chain from the call running it back to the collection it starts from.
	EffectBuildInsert    // the call starts building an insert into the collection the operand is the handle of (diesel's insert_into(t))
	EffectBuildUpdate    // … an update of the collection (diesel's update(t))
	EffectBuildDelete    // … a delete from the collection (diesel's delete(t))
	EffectBuildFrom      // the call's result is the statement the operand builds, extended (filter, select, order, limit, set, values)
	EffectBuildCondition // a condition the statement's rows meet (diesel's filter predicate): comparisons of fields (EffectKey*)
	EffectBuildWrite     // what the statement writes: a record whose fields are the collection's (an Insertable model), or assignments (EffectKeyEqual of a field and its value)
	EffectBuildSelect    // the fields the statement reads (a select's tuple of field handles)
	EffectBuildJoin      // a collection the statement joins: its handle, or a call joining it on a condition (receiver: the handle; EffectBuildCondition: the condition)
	EffectBuildRun       // the call runs the statement the operand builds (diesel's execute, load, first, get_result)
	EffectKeyEqual       // the operand is a field's handle compared equal to (or, in a write, assigned) the call's first argument; the result is the comparison
	EffectKeyIn          // the operand is a field's handle compared with the members of the call's first argument (eq_any)
	EffectKeyCompare     // the operand is a field's handle compared otherwise (ne, gt, lt, like, is_null): the field filters the rows
	// EffectStore is the key-value store the call reads or writes (with EffectKey, EffectValue: Get(key), Set(key,
	// value)), or, beside EffectTable, the store a call derives a key space from (cosmos's prefix.NewStore(parent,
	// prefix), collections.NewMap(sb, prefix, name, …)): its receiver or argument
	EffectStore
	// EffectFields is the fields a bulk write writes, a list of their names (pgx's CopyFrom(ctx, table, columns, rows):
	// its columns), beside EffectTable (the table) and EffectData (the rows)
	EffectFields
	// EffectLabelOpen is the operand whose literal text decides whether the call carries the row's label (a
	// catalog.TextLabel: the event name of a listener registration), not written as one literal at the call: the
	// label is not decided there, and the row's Label is the label in question, never one the call carries
	EffectLabelOpen
	// EffectColumn is a pointer a row's output column is written through, the n-th such operand the n-th column (pgx's
	// Row.Scan(&id, &status)): its destinations
	EffectColumn

	// What an assertion claims (Claim): the role of the operand the claim is of says what is claimed, and
	// EffectExpected is the operand stating the value it is compared with. A claim is the callee's own: made through a
	// negated receiver (expect(x).not) the test claims its opposite. It is evidence of what is meant, never a proof.
	EffectExpected
	EffectClaimEqual      // it equals the expected value
	EffectClaimDiffers    // it does not equal the expected value
	EffectClaimAbsent     // it is absent (nil, None, null)
	EffectClaimPresent    // it is not absent
	EffectClaimTrue       // it is true, or counts as true in the language
	EffectClaimFalse      // it is false, or counts as false in the language
	EffectClaimEmpty      // it is empty (testify: or its type's zero value)
	EffectClaimNotEmpty   // it is not empty
	EffectClaimContains   // it contains the expected value: a member, a key, a part of a text
	EffectClaimLacks      // it does not contain the expected value
	EffectClaimLength     // its length is the expected value
	EffectClaimAbove      // it is greater than the expected value
	EffectClaimAtLeast    // it is greater than the expected value or equal to it
	EffectClaimBelow      // it is less than the expected value
	EffectClaimAtMost     // it is less than the expected value or equal to it
	EffectClaimFails      // it is an error: the operation it comes from failed
	EffectClaimSucceeds   // it is no error: the operation it comes from did not fail
	EffectClaimFailsWith  // it is the expected error, or one made from it
	EffectClaimFailsText  // it is an error whose text contains the expected text
	EffectClaimRaises     // the function it is raises when it is run
	EffectClaimNotRaises  // the function it is does not raise when it is run
	EffectClaimRaisesKind // the kind of error the code run under the call raises (a context manager's argument)

	// How many may be held, run or wait at once. EffectSize is the operand that is the number: of a
	// call on a receiver, the size set on it; of any other call, the size what it makes keeps, which no call sets again.
	// The next says, of the same operand, what a number below zero means to the callee; the last three, with no operand,
	// what the object the call makes, its first result, has: the first two until a size is set on it, the last always.
	EffectSize
	EffectSizeNegativeUnlimited // a number below zero sets no limit
	EffectSizeUnlimited         // no limit
	EffectSizeAutomatic         // a number the library chooses (its environment variable, the machine's cores)
	EffectSizeNeverLimited      // no limit, and none can be set (an unbounded channel)

	// How long a call waits. EffectWait is the operand that is the longest the call waits altogether;
	// EffectWaitConnect and EffectWaitSilence limit a part of it, and with no operand their constant (Field) is the
	// number of seconds the library sets itself.
	EffectWait
	EffectWaitConnect       // the longest it waits for the connection
	EffectWaitSilence       // the longest it waits for the next piece of data: never the whole call
	EffectWaitSeconds       // the same operand is a number of seconds (without this role its type says the unit)
	EffectWaitNoneUnlimited // the same operand being absent (Python's None, JavaScript's undefined) sets no limit
	EffectWaitZeroUnlimited // the same operand being zero sets no limit
	EffectWaitWithin        // the operand (a context, a request made with one) whose limits end the call too
	// EffectWaitOwner is an object whose own members may limit the call (an http.Client's Timeout, a net.Dialer's); the
	// rule's roles on cells below it say which do, and a rule with none says nothing of them. With
	// no operand, its constant (Field) names the library's package variable that is the object (net/http.DefaultClient).
	EffectWaitOwner
	// EffectWaitCandidate, with no operand: the call goes through an interface of the program, and a library function known
	// to wait or to leave the process is among those it may run; whether it runs is not decided there.
	EffectWaitCandidate
	EffectWaitUnlimited // no operand: the call states no limit on the whole of it, beside what its other roles name
	// What the object a call makes, its first result, does to the calls it is given to (EffectWaitWithin).
	EffectLimitMade // the operand is the longest they wait: a duration from now, or the time it ends at
	EffectLimitKept // the operand's limits are the object's too (a child context's parent)
	EffectLimitNone // no operand: the object has no limit
	// EffectWaitNegativeUnlimited: the operand that limits the wait being below zero sets no limit.
	EffectWaitNegativeUnlimited
	// EffectWaitBy is what makes the call in the library's place (an http.Client's Transport): where it is absent the
	// library's own does, whose limits the rule's roles with no operand state.
	EffectWaitBy
	// EffectWaitNothing, with no operand: the call comes back without waiting for anything outside the program, though its
	// label says it reaches there (os/exec's Command builds a command, its Start leaves it running).
	EffectWaitNothing
	// EffectWaitCopied is what the program reads from or writes to (an exec.Cmd's Stdout); none: the library's own buffer.
	// But for a file or nothing, the library copies it through a pipe, which a child of the program may keep open after it,
	// so the limits of the call's EffectWaitWithin end the program and not the call.
	EffectWaitCopied
	// EffectWaitAfter is the longest the call goes on once the program has ended or was told to (an exec.Cmd's WaitDelay).
	EffectWaitAfter
	// EffectWaitSignal is the signal the program the call waits for is sent at the limit EffectWait names. Any but SIGKILL,
	// which is what is sent where there is none, may be ignored by the program, and the call goes on until it ends.
	EffectWaitSignal
	// EffectWaitMilliseconds: the operand that is the limit is a number of milliseconds.
	EffectWaitMilliseconds
	// EffectMadeUnset states a field (its text) that what the call makes has at the zero value of its type.
	EffectMadeUnset
	// EffectMadeOwn states a field (its text) in which what the call makes has a value of the library's own.
	EffectMadeOwn

	// A claim of near equality, at the end of the list because a role's number is stored.
	EffectClaimApproximately // it differs from the expected value by no more than the tolerance, the operand of one of the next roles
	EffectTolerance          // the largest difference the claim allows, in the unit of the two values
	EffectToleranceShareE18  // the largest difference it allows as a share of the expected value, 1e18 being the whole of it

	// What a library states of when a write is on the disk.

	// EffectSyncOption is the operand that, true, has the call sync what it writes before it returns.
	EffectSyncOption
	// EffectNilOptionsSync, with no operand: options that are nil count as EffectSyncOption true.
	EffectNilOptionsSync
	// EffectWritesThrough is what was opened, a file or a store, that the call writes through.
	EffectWritesThrough
	// EffectFillsBatch, with no operand: the call only collects what another call writes (a batch, a transaction).
	EffectFillsBatch
	// EffectSyncs is the file whose contents, written before by any call, are on the disk when the call returns; with no
	// operand, every file's.
	EffectSyncs
	// EffectSyncVariable names, by its text, a package variable of the library that is options with EffectSyncOption true
	// (pebble.Sync).
	EffectSyncVariable
	EffectNoSyncVariable // the same of one in which it is false (pebble.NoSync)
	// EffectFillsBuffer is the buffer the call writes to: what it writes is in the program's memory until the buffer is flushed.
	EffectFillsBuffer
	EffectFlushes // the buffer whose contents the call writes to what is beneath it
	// EffectNoSyncOption is a setting of the store the call opens under which no write of that store is synced, where the operand is true.
	EffectNoSyncOption

	// EffectDocuments says, by its text and with no operand, what the call does to documents of a store it reaches through the
	// store's client: Insert, Update (written whether or not there is one), Delete or Read; InBody where the request says so in its
	// body. Beside it, or in a rule of its own for a call that makes one part of the request, EffectTable is the index, EffectKey the
	// document's id and EffectValue the document.
	EffectDocuments

	// EffectCommandLine is a text that a shell reads: the shell splits it into a program and its arguments, and does what else the text says
	// (os.system, exec, a call with shell=True). EffectCommand is a program that is started without one.
	EffectCommandLine
	// EffectCode is a text that is compiled or run as a program of some language (eval, new Function, a script given to an
	// interpreter): what is in it is done.
	EffectCode
	// EffectModule names what a loader loads, by a name or a path: the code of what it names is run.
	EffectModule
	// EffectQueryPart is a piece of a query's text that a builder puts into it as it is written (a condition, an order, a join, a filter of a
	// search): no statement of its own, so nothing reads it as one.
	EffectQueryPart
)

// Waits reports whether role r says how long the call it is stated of waits, or what limits the calls of what it makes.
func (r EffectRole) Waits() bool {
	return r >= EffectWait && r <= EffectWaitUnlimited || r >= EffectWaitNegativeUnlimited && r <= EffectMadeOwn
}

// OfSync reports whether role r says when a write is on the disk.
func (r EffectRole) OfSync() bool { return r >= EffectSyncOption && r <= EffectNoSyncOption }

// LeavesProcess reports whether a call labelled k waits for something outside the program: a network peer, a store, a
// program it runs, a queue.
func LeavesProcess(k LabelKind) bool {
	return k == LabelNetwork || k == LabelStore || k == LabelProcExec || k == LabelPublish
}

// EffectOperands are, per library call whose rule labels it or names roles, the role of each operand the rule
// names (primitive W22): one row per label of the rule and role operand (a variadic parameter: one per argument),
// and, when the rule labels the call and does not say its roles are complete, one EffectUnstated row per label.
type EffectOperands struct {
	Call      []OpIx        // the call
	Label     []LabelKind   // the rule's label the role belongs to; LabelInvalid when the rule labels nothing (a formatting call)
	Role      []EffectRole  // the operand's role
	Operand   []uint32      `none:"index"` // the operand's slot (1 the receiver, 3+i argument i, a packed argument by PackedSlot); NoIndex for EffectUnstated
	Framework []FrameworkID // the catalogue package of the rule naming the role (of a labelling rule for EffectUnstated)
	Rule      []uint32      // its number in it
	// Field is the member of the operand the role names (fetch's init object's method, an axios config's url);
	// NoStr: the operand itself. On a row with no operand (NoIndex), the constant the rule states the role is (an
	// element's click(): the event type "click"); NoStr when it states none.
	Field []StrIx
	// Method, on an EffectMethod row, is the method the rule states: for a row with no operand (NoIndex) the request's
	// method (http.Get: MethodGet); for a row with an operand, the method when the operand or its Field is not given
	// (fetch's GET); MethodInvalid when the rule states none. MethodInvalid on every other row.
	Method []RequestMethod
}
