# Reading and writing rules

A **rule** is one statement about code that should be true. A **rule file** turns it into something that can be run: a GraphQL query that finds the locations of the rule in the code graph, with the condition that has to hold at each one.

The files are in `verification/rules/`, one for each rule, named by its number: `135.graphql`. The [catalog](catalog.md) lists them. Ten rules have no file, because the program adds them by itself ([architecture.md](architecture.md#built-in-rules-and-rule-files)).

## The header

A rule file begins with comment lines. The program reads the first two and refuses a file without them. The others are for people.

| Line | What it says |
|---|---|
| `# rule 135: <text>` | The number and the rule. The number must be the file name |
| `# kind: proof` or `# kind: graph` | What answers it. A reason may follow the word |
| `# names:` | The names in the query that belong to one repository or library, and have to be replaced for others |
| `# limits:` | What the rule does not cover, and what comes out wrong. There can be several lines |
| `# checked:` | How many repositories a reader ran the rule on, how many results were compared with the source, and how many of them were real. Only on rules where that was done |

**A proof rule** has conditions, makes models, and gives a result for each location. **A graph rule** has none: the graph answers its query, and a reader judges the rows. Rules are graph rules where a condition on paths cannot express them, for example when two files are compared.

## The query

The query is an ordinary query of the code graph. [Asking questions](../graphql.md) shows how to write one, and `scrinia schema` prints every field. A rule mostly uses two lists for its locations:

| List | One location is |
|---|---|
| `ops(…)` | An operation: a call, a read, a write, a comparison |
| `functions(…)` | A function. The condition then counts from its start |

Ask each list for `total`, `complete`, `rows(first: …)`, and in the rows `id place`. Without `total`, or with fewer rows than there are, the output says that there may be more locations.

### Choosing operations

These arguments choose operations, both for the locations and in the condition:

| Argument | Chooses | Example |
|---|---|---|
| `callee:` | Calls of a function, by name | `callee: ["Tx.Commit"]` |
| `effect:` | Operations by what they do, whatever the library | `effect: [LockRelease]` |
| `op:` | Operations by their form | `op: [Await]` |

`callRole:` chooses calls by what they are to security. Scrinia has no table for it, so a query with it is refused ([running.md](running.md#what-needs-the-table-of-call-roles)).

`match:` says how names are compared: `Contains`, `StartsWith`, `EndsWith` or `Exact`. **The default differs.** It is `EndsWith` in a condition and `Contains` in a list. State it whenever the difference matters. Case counts, and `*` stands for any text without a `/`.

Prefer `effect:` where one exists: it needs no names. It covers what the graph knows of libraries. For a library it does not know, name the functions with `callee:`.

## The condition

A condition is the field `then`, with a name in front that starts with one of two words:

| Written | Holds at a location when |
|---|---|
| `must: then(…, claim: EveryPath)` | every path from there comes to one of the chosen operations before control leaves the function |
| `never: then(…, claim: SomePath)` | no path from there does |

`must` always goes with `EveryPath` and `never` with `SomePath`. The other two combinations say nothing useful, so such a row is printed as `not checked`, with the condition that was probably meant.

For several conditions, or for a clearer output, add an underscore and a name: `must_release:`, `never_beside:`. The output repeats it. A `then` without one of the words is not a condition, and the output says so.

What counts as a path:

- It starts behind the location. What a call at the location does itself is over by then.
- It goes into functions that are called on the way.
- For `must`, it ends where the function returns or a failure leaves it. A call that never returns and the end of the program are no such ends.
- If the location is a call that reports its own failure, nothing was begun on the path where it failed.

### More arguments of `then`

| Argument | Effect |
|---|---|
| `same: Result` | Counts only operations on what the location returned, such as closing the file that this call opened |
| `same: Subject` | Counts only operations on what the location acts on: its receiver, channel or base. `same: Lock` is for questions to the graph alone: no model is made of it |
| `before: {…}` | Ends each path at the first operation chosen here. For `never`, what comes later is allowed. For `must`, a path that gets here first breaks the condition. An operation that fits both counts as the `before` |
| `assume: [OutsideReturns]` | Lets the graph go past calls of code outside the repository by taking them to return. It does not make the solver do the same: see [the limits](#limits-of-a-condition) |

`same` needs an operation as the location; a function has no result or subject.

Ask `{ result witness }` of each condition. A graph query shows them; a run finds what it needs by itself.

## Three rules, read closely

### Rule 163: an effect that must follow

```graphql
# rule 163: Work started in the background (task, thread, process) is waited for or told to stop, and it ends when told.
# kind: proof
# names: none of a repository; the task and thread starters are those of the Python and Rust libraries, add those of other libraries
# limits: asks only that the function that starts the work waits for it on every path; work that lives on by design, or is stopped by a cancel or waited for elsewhere, comes out as Broken.
# limits: a wait for any group counts, not only for this work. That the work ends when told is not asked, and started processes are only covered where the library call counts as a start.
# checked: on two repositories, 5 Broken read: 2 real, 3 false, 0 unclear.
{ goroutines: ops(effect: [Spawn], language: "Go") { total complete rows(first: 100) { id place
    must_joined: then(effect: [Join], claim: EveryPath) { result } } }
  tasks: ops(callee: ["asyncio.create_task", "asyncio.ensure_future", "asyncio.to_thread", "ThreadPoolExecutor.submit", "tokio.task::spawn::spawn", "std.thread::spawn"], match: EndsWith, op: [Call, OpaqueCall]) { total complete rows(first: 100) { id place
    must_awaited: then(op: [Await], same: Result, claim: EveryPath) { result } } }
  threads: ops(callee: ["threading.Thread.start"], match: EndsWith, op: [Call, OpaqueCall]) { total complete rows(first: 100) { id place
    must_joined: then(effect: [Join], claim: EveryPath) { result } } } }
```

- `goroutines` finds its locations by what they do, `effect: [Spawn]`, and only in Go. No name is needed.
- `must_joined` requires a wait (`effect: [Join]`) on every path. It has no `same`, so a wait for other work counts too. The second `# limits:` line says that.
- `must_awaited` is narrower: `same: Result` counts only an `Await` of the very task that was started here.
- The first `# limits:` line tells you what a Broken may be: work that lives on by design. The `# checked:` line shows how often that happened on real code.

### Rule 26: functions of one repository

```graphql
# rule 26: A one-time proof (code, token, nonce, signed permission) is accepted once, only before it expires, only for what and from whom it was meant, and testing and marking it are a single step.
# kind: proof
# names: all are oauth2-proxy's (OAuthCallback, ClearCSRFCookie, SaveSession, checkNonce); put in where the proof is accepted, what marks it used and what is granted for it.
# limits: Shows that the proof is marked before access is given. Not covered: that testing and marking are a single step (two requests at the same time), the expiry, and for whom the proof was meant.
# checked: on one repository, no Broken; 1 Safe if read.
{ callback: functions(named: "OAuthProxy.OAuthCallback") { total complete rows(first: 20) { name place
    must_mark_used: then(callee: ["OAuthProxy.ClearCSRFCookie"], claim: EveryPath) { result witness }
    never_accepted_unmarked: then(callee: ["OAuthProxy.SaveSession"], claim: SomePath, before: {callee: ["OAuthProxy.ClearCSRFCookie"]}) { result witness } } }
  proofs: ops(callee: ["providers.checkNonce"], op: [Call]) { total complete rows(first: 50) { id place
    must_decide: then(op: [Operator, Extract], same: Result, claim: EveryPath) { result witness } } } }
```

- The location of `callback` is a function, so its two conditions count from the start of that function.
- `must_mark_used` requires the call that marks the proof as used. `never_accepted_unmarked` is about order: no path may save a session before that call.
- `must_decide` requires that the result of `checkNonce` goes into a comparison or is taken apart. It cannot say that the result must be "yes".
- Every name is from one project, as `# names:` says. On another repository the lists are empty until you put in its own names.

### Rule 225: answered by the graph

```graphql
# rule 225: First and last are treated right: nothing left out, nothing twice, nothing beyond the end.
# kind: graph
# (which element is the first or the last that should be handled is not in the code's facts; the graph gives start, step, end and comparison of every counting loop)
# names: none
# limits: A reader compares them: start 0 with < length is the whole list, start 1 or <= is the row to look at. Loops over a list without a counter always go from first to last and are no rows.
# limits: Whether an index goes beyond the end is asked by the tool itself at the places under indexed; the batches of a list that is cut in pieces are not asked.
{ counting: loops(counter: true) { total complete rows(first: 500) { region counted header { owner { name place } } counter { direction local start { literal source } step { sub source } bound { source } } test { place operator literal source } } }
  indexed: ops(mayPanic: [IndexRange, SliceRange]) { total complete rows(first: 300) { id place mayPanic owner { name } } } }
```

- There is no `must` and no `never`. Which element should be the first is not in the code, so nothing can be decided.
- The query prepares the reading: each counting loop with its start, step, end and test. The first `# limits:` line says which rows to look at.

## Adapting a rule to a repository

The files of 73 rules have names of another project, which stand for what you have to put in. `regulus rules` marks them with
`needs names`, and `regulus -ready rules` leaves them out.

1. Print the file: `regulus rule 136`. Its line `# names:` says what each name stands for.
2. Find the repository's own names for that, with `functions(named: …)` in a graph query.
3. Put them in with `-name 'OLD=NEW'`, once for each name. `OLD=NEW,NEW` puts several in its place:

   ```sh
   regulus -name 'LocationCache.Set=Cache.Set' -name 'LocationCache.Delete=Cache.Delete,Cache.Clear' rule 136
   ```

   This prints the file with your names, to look at. Replaced are the names of functions, fields, types and folders in the document, each only as a whole, and nothing else.
4. Run it: the same flags before `prove rule 136`, or before `model rule 136` to see the models without a solver.
5. Read some results of each sort in the source before you rely on the rule there. "no locations", or a list that may have more, can also mean that a name is spelt wrong.

## Limits of a condition

Each row is a fact about conditions as they work today.

| Limit | What to do instead |
|---|---|
| `must` and `never` work only on `then`. On any other field the row is `not checked` | List the other facts beside the condition, for a reader |
| The location must be an operation or a function. Routes, programs, columns, settings and workflow steps cannot carry a condition | Go from them to a function or operation, such as the handler of a route, or write a graph rule |
| A condition cannot look at a value: not "above zero", not "the result is yes", not "both amounts are equal" | Require that some comparison follows (`op: [Operator], same: Result`), and list the comparisons for a reader |
| A condition cannot say which field is read or written, nor which text is passed. `then` has no such argument, and a query with one is refused | Name a function with `callee:`, or list the writes for a reader |
| `then` on a whole list gives no result: the row is `not checked` | Put the condition into `rows` |
| Without `same`, objects are not compared. A test of one file and the use of another count as one | Add `same:` where the location returns or acts on the object. Otherwise say it in `# limits:` |
| `same` on the condition and another or none on its `before` is not followed: the row is Not finished | Give both the same `same:`, or neither |
| `assume` together with `before` is `not checked`, because it could hide a path | Leave `assume` out |
| `assume` changes only the graph's own answer. Rows that rest on it go to the solver, and there a call of a library can still fail | Expect such paths under Broken, and read them |
| The path ends with the function. Work finished by a caller is not seen by a `must` | Start at the function that is responsible for both halves |
| A location that is a deferred call gives Not finished | Choose plain calls only: `mode: [Plain]` |
| In a loop, the next round comes after this one, so a `never` can meet the next element's work | Add a `before:` that ends the round, or say it in `# limits:` |
| An early return with an error is a path like any other, and so is a revert in a contract | Read a Broken for how its path ends. Say in `# limits:` that such paths count |
| A name that nothing in the repository has is no silent miss. If a condition names only such functions, the query is refused, or the result is Safe if with "nothing in the application is called by this name". If only some are missing, the result lists them | Replace the names. Read the Safe if as "never called", not as safe |
| `rows(first: 200)` looks at 200 locations. The output says when there are more | Raise the number, or narrow with `in:`, the path of a folder or file |
| Files of tests are left out of the lists | Add `tests: true` to a list to include them |

Limits of a single rule, such as a library it does not know, are in its own `# limits:` lines.

## Writing a rule file

1. Take the number and the text from `verification/kinds/sentences.txt`. The line number is the rule number.
2. State what part of the rule the condition covers. Most rules are wider than one condition. Write the rest in `# limits:`.
3. Begin with the list of locations alone, and see on a real repository that it finds what you mean.
4. Add the condition, and run it on code where you know the answer: once kept, once broken.
5. Fill in `# names:` and `# limits:`. After reading results in source, add `# checked:`.
6. Save it as `<number>.graphql`. The program includes every file of the folder when it is built. The tests in `verification/rulefile_test.go` test the header, and those in `cmd/regulus/rule_documents_test.go` that it is a query of the schema.
