# For agents

A coding agent needs a shell and an indexed checkout. Put this in its instructions:

> This repository is indexed with Scrinia. For questions about structure (who calls, what guards, where a value comes from,
> what writes a column, which routes exist) ask the graph before searching the text.
> 1. Find a tested document for your question: `scrinia recipes <words of the question>`. It prints the nearest one, with how
>    to read the answer and what goes wrong. `scrinia recipes` lists all of them, one line each.
> 2. Put your names in it and ask: `scrinia ask '<GraphQL document>'`. The `hint:` lines after an answer say what to change in
>    the document to be told more: follow them before you go on.
> 3. No recipe fits: `scrinia schema -search "<words>"` finds fields by what they tell; `scrinia schema Op` prints one type whole.
>    Do not guess field names, and do not print the whole schema: it is 150 KB.
> 4. Read `complete` on every list. When it is false, read the places its `gaps` name before saying that something is missing.
>    `Unresolved` and `incomplete` rows are open questions: read their code.
> 5. Read the code of what you are about to report: `scrinia code <file:line>`.
> 6. After changing code, run `scrinia index` again.

## The agent fills the gaps

The graph is a map with its blank spots marked. It is not a replacement for reading. An answer that is not complete is a list
of exactly what to read next: each gap has a place, a reason, and where there are any, `candidates` for what comes after it.
Reading three named places is the work left over; finding them was the expensive part.

```graphql
{ function(name: "Orders.Status") { function { callers { complete rows { place } gaps { reason read place candidates { rows { name place } } } } } } }
```

## What works well

**Questions about all of something.** "Which deletions have no check in front of them" takes one question and has an end. By
reading, an agent must first find every deletion and then follow every caller.

```graphql
{ ops(callee: ["store.Remove"]) { total complete rows { place guards { complete rows { place when } } owner { routes { rows { method path } } } } } }
```

**The one that differs.** Ask the same thing of every sibling and look at the smallest group.

```graphql
{ ops(callee: ["store.Remove"]) { complete cohorts(along: Guards, target: {callee: "os.Getenv"}) { key count rows { place } } } }
```

**Distance.** A setting that ends in a call five functions away, a browser call and the handler it reaches, the request that
writes a column.

## What to leave to reading

The graph says what the code does, not what it should do. Whether a missing check is a defect, what a name means, and whether
a comment is right are read from the source. A search by text is quicker for one word in one file.

## Mistakes to avoid

- Taking an empty list for "none" when `complete` is false.
- Asking `gaps` of a wide list. There may be thousands: narrow with `in` first.
- Asking one small question per command. The graph is loaded each time; one document can ask many.
- Writing a document from nothing when a recipe asks nearly the same.
- Guessing field names. A wrong name is refused, and the message lists the valid ones.
