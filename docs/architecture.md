# How it works

An index run goes through steps. Each step works on units (a file, a package, a function), and a unit's output is stored
under a key made of its input and of the code that made it. A unit whose key is already stored is not worked out again.

1. **Discover**: which files there are, their language and class (source, test, generated, a library's copy).
2. **Parse and resolve**: each language is read with its own front end into one model. Names and types are resolved with the
   language's compiler where there is one.
3. **Derive**: for each function its control flow, the conditions on its lines, its effects, locks and possible panics.
4. **Link**: calls are bound to what they can run, through interfaces, callbacks and registrations.
5. **Across**: values, conditions and entry points are followed between functions. Requests, routes, stored data and settings
   are joined here.
6. **Publish**: the graph is written as a generation. A reader sees a whole generation or none.

## Reading

A question is a GraphQL document. The engine turns each field into a search over nodes or a path along stored edges, and
runs it on the graph held in memory. Every fact was stored by the run: a reader follows edges, it does not analyse code. An
answer keeps the places where a path ended without a stated fact, and shows them as gaps.

## Order of the packages

| Package | Holds |
|---|---|
| `cmd/scrinia` | the command |
| `cmd/regulus`, `verification` | testing rules about code with a solver, over GraphQL documents ([docs/verification](verification/README.md)) |
| `internal/local` | what both commands know of this machine: where the graphs are, which checkout is meant, how much memory is free |
| `indexer` | one index run |
| `held` | opening a store and holding a graph in memory |
| `gql` | the schema, the engine, both forms of an answer |
| `gql/codepack` | answers shown as code |
| `scope` | which files belong to the repository, and which to its libraries |
| `libfetch` | verified fetching of dependency sources; not used by the command |
| `fanout` | running work concurrently |
| `internal/lang` | the front ends |
| `internal/catalog` | the rules for libraries |
| `internal/derive`, `link`, `memgraph` | the steps above and the graph in memory |

`cmd`, `indexer`, `held`, `gql`, `scope`, `libfetch` and `fanout` can be imported. Their Go interface may change before
version 1.
