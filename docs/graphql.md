# Asking questions

`scrinia recipes` has a tested document for each of the common questions: `scrinia recipes deadlock` prints the one about locks
taken under another, with how to read its answer. Begin there, and change the names.

`scrinia schema` prints the whole schema with a description and an example for each field. This page shows how
questions are built. Every example runs on [`examples/shop-api`](../examples/shop-api).

## Lists

```graphql
{ functions(calls: ["os.RemoveAll"]) { total complete rows { name place } } }
```

- `rows` is one page: 20 rows, or `first: 100`; `after: "20"` gives the next page. `total` counts all rows.
- `complete: true`: what the field describes was all read. `complete: false`: rows may be missing, and `gaps` says where.
- Ask `complete` first, and `gaps` when it is false. An empty list that is not complete does not mean "none".
- `onlyOtherModules`: the list is whole for this repository, and only another module, one that imports it, could add to it,
  with a type of its own for the interfaces that are named here. That may be a program that uses this repository, or a driver
  that this program loads. This is known for Go: an interface whose methods name a type of the repository cannot be
  implemented by a library that does not know that type. The value is null where anything else is missing too. The list is
  `complete: true` where no other module can bring a type in: a method of the interface names a type of package main, which
  nobody can import; or the repository uses only the standard library, and the interface is in package main, or nothing that
  another module can use leads to it. A `main.go` in the root of a module does not close its other packages.
  Of `callers` it names the exported function itself: all calls of the repository are listed, and whoever imports the
  package may call it too. It is null where a library may call the function as well, as it does with a handler.
  In JavaScript it names a function that a file exports and no file of the repository imports: a tool or a script may load
  the file. Only the lists of callers and `reached` name such an outsider. What is worked out from the callers, such as what
  stands in front of a route, takes those of the repository for all.

```graphql
{ function(name: "Orders.Status") { function { callers { total complete gaps { kind reason place read } } } } }
```

A name matches by its last parts (`Orders.Cancel`) or by a part of it, depending on the field; `match: Exact` narrows. A
place is `file:line` from the repository's root. Test code needs `tests: true`.

A misspelt question is told, so that an empty list is not taken for "none":

- `language: "Rust"` in a repository without Rust is refused, with the languages there are. Its case does not matter: `"go"`.
- `in: "internel/"` is refused, with the nearest directory. For lists of configuration, such as `programs(in: ".github/")`,
  the list is empty, and a `hint:` line says that no file is there.
- Where nothing has the name asked, the list is empty, and a `hint:` line gives the nearest names.

Of a library, the graph has the declarations that your code can name: types, fields, signatures. What its functions do is not
there. So a list asked of a library's files (`in: "@lib/…"`) or of the inside of its functions is not complete, and its gap
says so. To ask of that code too, index the library's checkout together with yours:
`scrinia index -as both my-project the-library`.

## Texts

Which one to use: `match` for a name of which you know a part (`functions(named: "upload", match: Contains)`); `literal` for a value
the program works with, when you want the operation that uses it and go on from there; `sourceLines` for anything else that stands in
a file: a comment, a part of a statement, a line of configuration, or when you don't know which of the three it is.

- `literal: "slack.com", match: Contains` finds the values that have it, in `ops`, `uses` and `conditions`; `fields(value:)` those
  of constants and variables. Without `match` the text is the whole value. `ignoreCase: true` takes upper and lower case as the same.
  `match` is for the names beside the literal too; to compare the two in different ways, ask by the name first and for the
  literal `within` that answer.
- `sourceLines` finds lines as `grep` does, and says what each is part of:

```graphql
{ sourceLines(text: "X-Token") { answer total searched rows { place source comment function { name } declares { name } } } }
```

Its `answer` leads on: `functions(within: "a1")` are the functions around the lines, `ops(within: "a1")` the operations on them, and
each takes what such a list takes, so who reaches them is the next question. A line that only declares a constant has no operation:
`declares { name readers { rows { place } } }` goes on from it. The files are read when you ask. One that changed since the index was
made is a gap, and so is a line that may hold a secret; `searched` says in one line how many those are.

## Start wide

```graphql
{ overview { functions languages { key count } entries { kind count } effects { effect count } } }
```

```graphql
{ routes { complete rows { method path handler { name place } } } }
```

## From a function

```graphql
{ function(name: "store.Remove") { function { place
    callers { complete rows { place owner { name } } }
    routes { complete rows { method path } }
    guards { complete rows { place when } }
    reachable { result witness } } } }
```

`guards` are the conditions that decide whether it runs, in the callers too. `reachable` is a verdict: `Holds`, `Refuted`
or `Unresolved`, with the way that shows it.

## From an operation

An operation is a call, a read, a write, a comparison: what a line does. `at` lists those of one line, `ops` finds them.

```graphql
{ ops(effect: [File]) { complete rows { place callee { name } owner { name } } } }
```

`origins` of a list, a map or a set lists what is put into it too, by a literal, a write or a call such as `list.add(x)`, and that of an
object of a library what it is made of: `new URL(text)` comes from `text`, and so does its `href`. A call in between that may put more
in, and that nothing describes, is a gap. What the members of an object of your own hold is asked of the member.

Which argument is the path, and which the program or the text a shell reads?

```graphql
{ ops(effect: [File, ProcExec], op: [Call]) { complete rows { place effect arguments { position role op { place } } } } }
```

`Command` is a program that is started, `CommandLine` a text that a shell reads and that may start any program. In Ruby
argument 0 is the block of the call, given or not, and the first written argument is 1.

Where does each argument of a call come from?

```graphql
{ ops(callee: ["os.RemoveAll"]) { complete rows { place arguments { position op { origins { complete rows { kind at { place op } } } } } } } }
```

Which texts are put into a line of a protocol, a header or a table file, and where do they come from? One with a line end
in it makes two lines of one.

```graphql
{ lineTexts { total rows { kind tested at { place source } field { name } lines { text { place source } } } } }
```

A call of a library interface's method runs the library's code, or that of a type of the program which stands behind the interface, such as
a request context that wraps the library's. `callee` lists both. `standsBehind` says which types these are, and where a value of each is first
made one of an interface:

```graphql
{ ops(callee: ["echo/v4.Context.Param"], match: EndsWith) { complete rows { place calleeComplete calleeGaps { read }
    callee { name } standsBehind { type method { name place } turnedAt { place } } } } }
```

A call that prints or encodes a value runs methods of the value: `Error` of an error, `MarshalJSON` of a field. In Go those of the program are in
`callee` too. Where an interface is printed, or a type that is not known, the gap's reason is `PrintedValue`, and not that of a call of unknown code:

```graphql
{ ops(callee: ["fmt.Errorf", "log.Printf"]) { complete rows { place calleeComplete callee { name } calleeGaps { reason read } } } }
```

| Package | Functions | Methods they call |
|---|---|---|
| `fmt` | `Print`, `Sprint`, `Fprint`, `Append` and their `f` and `ln` forms, `Errorf` | `Format`, `Error`, `String`, `GoString` |
| `log` | `Print`, `Fatal`, `Panic` and their forms, also of a `Logger` | as `fmt` |
| `log/slog` | `Debug`, `Info`, `Warn`, `Error`, their `Context` forms, `Log`, `LogAttrs`, `With`, also of a `Logger` | `LogValue`, then as `fmt` and `encoding/json` |
| `encoding/json` | `Marshal`, `MarshalIndent`, `Encoder.Encode` | `MarshalJSON`, `MarshalText` |
| `text/template`, `html/template` | `Execute`, `ExecuteTemplate` | those the template names, then as `fmt` |

Other loggers and encoders are not covered: a call of them is not said to run such a method.

## A check and its action

A request often names an object, such as a project, and the program looks it up twice: once to ask whether the user may see it, and once
to work on it. If the two lookups take the object's number from different parts of the request, the check may pass for one project while
the action changes another. `lookedUpTwice` lists such pairs: for one route, two lookups of the same kind of object by different names.

```graphql
{ lookedUpTwice { total rows { of first { at { place source } keys { name } either } others { at { place source } keys { name } } routes routesInFront } } }
```

The first rows are those where one name stands in two parts of the request: the check reads `id` from the address, the action from the
body (`keys { input name }` tells). Then those where `either` is true: the check takes one name or, without it, another (`params[:project_id] || params[:id]`),
and the action only the second. Then those where the first lookup runs in front of the handler. Many rows are meant that way: a copy has a
source and a target.

The name that a single value was read by is in `origins { rows { keys } }`.

## Stored data

```graphql
{ storeFields(named: ["orders.status"]) { complete rows { type default allowed
    writers { complete rows { place owner { name } } }
    readers { complete rows { place owner { name } } } } } }
```

Where code changes an object of which nobody says what it is, as a parameter in Ruby or Python, no writer can be named. The field
then has such lines by themselves:

```graphql
{ storeFields(named: ["identities.external_id"]) { rows { writers { complete rows { place } }
    possibleWriterCount namesakes possibleWriters(first: 20) { place source } } } }
```

`possibleWriters` set the field's name on such an object: `identity.update(external_id: x)`. `namesakes` is how many tables have a field of the
name: with one or two a line says much, with a hundred next to nothing.

What the rows of a table must meet, from its `CHECK`s, `NOT NULL`s, unique constraints and indexes:

```graphql
{ collections(named: ["milestones"]) { complete gaps { place read } rows { name checks { kind fields condition place } } } }
```

`ExactlyOne` with the fields `group_id` and `project_id` says that a milestone belongs to a group or to a project, never to
both, however the check is written: `num_nonnulls(group_id, project_id) = 1`, or `(group_id IS NULL) <> (project_id IS NULL)`.
`Filled` is a field that is always filled, `Allowed` one that only holds certain values. A check that says something else is
there as `Check`, with its text. A statement of the schema that couldn't be read is a gap with its line: what it makes may
be missing in the list.

**Pointers that somebody changes.** A domain names a project, and the project's `group_id` a group: what the domain is good for hangs on
the group. Who gives the project another one may never have seen the domain:

```graphql
{ changeablePointers { total rows { column changed movers { place source } setters { place source }
    hanging { column from unseenByMovers reads { first { place source } second { place source } } } } } }
```

Each row is a column that says to whom a row belongs, with who changes it and every pointer by which code comes to it. First
come those that something is known to change, last those with `changed: No`. This is a reading list, not a list of faults: most of
what hangs on an owner is meant to move with it. The recipe `left-behind` asks the other half: what a move leaves tied to
the old owner.

**Tables of one kind, read by different rules.** The rights of groups and those of projects stand each in a table of its own,
with nearly the same columns, and each has code of its own that reads it. What one reader asks and the other doesn't is meant,
or was forgotten:

```graphql
{ sisterTables { total rows { shared tables { name reads asks { column ops { place source } } asksNot } } } }
```

Each row is a group of such tables, and each table is a line in it. `asks` has the conditions that another table of the row is
read without: `projects.root_id`, say, which keeps out a project that is in another group now. `asksNot` is what a table lacks itself. First come the rows with
a condition on another table.

It is a list to read, not a list of faults. In a large project with two known mistakes of this kind, both stood in the third row
of twenty, and the other rows had no new one. Two smaller projects had two rows and none, without a mistake. Checks that the
program makes in its own code, and what it asks of a parameter of unknown type, aren't seen.

**A layer of your own over the store.** Tables are found in SQL, and in the calls of the libraries that have a rule. Where a
project reaches its tables through an adapter of its own, or through an object mapper without a rule, say once which calls
those are:

```json
{"store": [
  {"call": "Adapter.deleteMany", "mode": "Delete", "table": "0.model", "keys": "0.where[].field"},
  {"call": "Adapter.create", "mode": "Insert", "table": "0.model", "fields": "0.data.*"}
]}
```

```console
$ scrinia ask -layer layer.json '{ collections { complete rows { name accesses { rows { place } } } } }'
$ regulus -layer layer.json map table
```

- `call` is the name of what is called, by its last parts. `*` is any text without a dot.
- `mode` is `Read`, `Insert`, `Update` or `Delete`.
- `table`, `keys` and `fields` say where a call has them. The first part is an argument: its number from 0, or its keyword.
  After it come the names of properties. `[]` is each element of a list, and `*` the names of all properties.

These calls are then store calls like any other: `collections`, `storeFields`, `storeTouches` and the rules about tables know
them. What a call names has to be written at the call. Where it is a variable, the call is a gap. Which transaction such a
call runs in is not known, and neither is how a field in `keys` is compared (`keyOp` is null): an operator may stand
beside it. A `call` that names nothing in the program is refused, with the names near it.
A running `scrinia serve` isn't asked: the graph is loaded with the file.

## Configuration

What the project runs, and with which settings:

```graphql
{ programs { complete rows { name place properties { property value } } } }
```

Which setting a value in the code comes from:

```graphql
{ ops(callee: ["store.Remove"]) { rows { place origins(argument: 0) { rows { config { key values { place value } } } } } } }
```

## All rows at once

`groups` counts rows by a key. `cohorts` sorts them by whether each reaches a target, the rarest answer first: the row
that differs from its siblings is often the one to look at.

```graphql
{ ops(callee: ["store.Remove"]) { complete groups(by: owner, first: 20) { key count }
    cohorts(along: Guards, target: {callee: "os.Getenv"}) { key count rows { place } } } }
```

Does something happen on every path after a point?

```graphql
{ function(name: "server.deleteFile") { function { then(callee: ["http.Error"], claim: EveryPath) { result witness } } } }
```

With `assume: [OutsideReturns]` calls into code outside the graph are taken to return. The answer then says in one line how
many such calls it rests on, and of which libraries (in JSON: `assumedTotal`). `assumed { place callee }` lists them.

A list answers it for all its rows at once: which reads does a check follow, and is the check about what was read
(`givenToIt`)? `intoPassed: false` goes past a call that runs one of several functions it was given, which would lead from
each user of shared code into what all others pass.

```graphql
{ ops(callee: ["Orders.Status"]) { then(callee: ["http.Error"], claim: SomePath, intoPassed: false, assume: [CallsReturn]) {
    key count rows { place reached givenToIt } } } }
```

## Going on from an answer

Each list has an id: `a1`, `a2`, in the order of the document. A later field asks within it:

```graphql
{ functions(calls: ["os.RemoveAll"]) { answer rows { name } }
  ops(within: "a1", op: [Call]) { complete rows { place callee { name } } } }
```

Between commands, keep the ids with `-session DIR`.

## From a program

```go
out, err := gql.Run(ctx, gql.Config{Pin: pin, Session: session, RefuseAbsent: true, Hints: true}, document, gql.JSON)
```

`RefuseAbsent` refuses a language or directory that the graph does not have, and `Hints` adds the hints, as `scrinia ask` does.

`cmd/scrinia/ask.go` is a complete use: it opens the store, pins a graph and answers. A server can answer with
introspection, variables and operation names through the same package.
