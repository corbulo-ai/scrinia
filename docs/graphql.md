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

```graphql
{ function(name: "Orders.Status") { function { callers { total complete gaps { kind reason place read } } } } }
```

A name matches by its last parts (`Orders.Cancel`) or by a part of it, depending on the field; `match: Exact` narrows. A
place is `file:line` from the repository's root. Test code needs `tests: true`.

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

Where does each argument of a call come from?

```graphql
{ ops(callee: ["os.RemoveAll"]) { complete rows { place arguments { position op { origins { complete rows { kind at { place op } } } } } } } }
```

## Stored data

```graphql
{ storeFields(named: ["orders.status"]) { complete rows { type default allowed
    writers { complete rows { place owner { name } } }
    readers { complete rows { place owner { name } } } } } }
```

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
{ ops(callee: ["store.Remove"]) { complete groups(by: owner) { key count }
    cohorts(along: Guards, target: {callee: "os.Getenv"}) { key count rows { place } } } }
```

Does something happen on every path after a point?

```graphql
{ function(name: "server.deleteFile") { function { then(callee: ["http.Error"], claim: EveryPath) { result witness } } } }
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
out, err := gql.Run(ctx, gql.Config{Pin: pin, Session: session}, document, gql.JSON)
```

`cmd/scrinia/ask.go` is a complete use: it opens the store, pins a graph and answers. A server can answer with
introspection, variables and operation names through the same package.
