# Architecture

This page is for somebody who will change the verification layer. It says what each package owns, how a rule becomes a result, and what the layer needs from the code graph. [README.md](README.md) introduces the words: rule, category, target, location, model, result.

The layer is in `verification/`. The command line program is in `cmd/regulus/`.

## From a document to a result

A rule file holds a **document**: a GraphQL query with conditions, the fields named `must` or `never`.

| Step | What happens | Where |
|---|---|---|
| 1 | The rule file is read from the program itself, and its header is parsed | `RuleFiles` in `rulefile.go` |
| 2 | The query is run on the graph. Its rows are the locations, and each condition has an answer of the graph | `RowsOf` in `bindings/answerrows.go` |
| 3 | If the graph has every path and that settles the condition, its answer becomes the result | `Judge` in `function/rules.go` |
| 4 | Otherwise a model is made for the condition at that location | `Code.OfRules` in `bindings/mark.go` |
| 5 | The built-in rules that apply at the same rows get models too | `Code.Models` in `bindings/row.go` |
| 6 | Each model is turned into runs of one function, and each run into questions | `Prover.Checks` in `function/models.go`, `function/run.go`, `function/examine.go` |
| 7 | The solver answers each question | `smt/` for Z3, `tlc/` for TLC |
| 8 | If the answer rests on a call or a caller that is not in the model, the model grows and is asked again | `function/check.go`, `Made.Grow` in `bindings/row.go` |
| 9 | What was found becomes one result | `Conclude` in `result.go` |

### How a condition is modelled

The operation at the location starts a mark, a small state that belongs to the function's run. The operations that the condition names end the mark or break the rule:

- `must`: the mark has to be ended by the time control leaves the function.
- `never`: an operation of the condition must not run while the mark is there.
- An operation chosen by `before:` ends the mark under `never`, and breaks the rule under `must`.

`bindings/rules.go` has the table that joins the words, the claims of the graph (`EveryPath`, `SomePath`) and the form of the question. `naming` in `bindings/mark.go` decides which arguments of `then` reach the model: `callee`, `match`, `effect` and `op`. The arguments `same`, `before`, `claim` and `assume` are handled beside it. A rule with any other argument that the schema accepts is not checked, and its line names the argument (`notFollowed` in `bindings/rules.go`). [rules.md](rules.md#limits-of-a-condition) says what that means for a rule.

### How a model becomes solver input

A model is a graph of steps with loops, not a list of paths. `function` turns it into conditions over values: which blocks can be reached, which test decides each branch, and what each operation computes.

`smt/print.go` writes these as SMT-LIB. Whole numbers with a fixed width become bit vectors, so they wrap as in the program. Whole numbers without a limit become integers. Other numbers become reals, with a separate mark for "not a number".

`smt/z3.go` runs Z3 as a process and gives it one question after another. A question that stays undecided is asked a second time with more of Z3's methods. `smt/compute.go` computes values where no solver is needed.

For locks, `component` builds a table of who takes which lock while holding which, and `tlc/print.go` writes it as a TLA+ module. The module that is checked, `tlc/locks.tla`, is the same for every repository. Each question runs in a process of its own.

### Where a result is concluded

`Conclude` in `verification/result.go` is the one function that does it for the runs of models. It takes everything that was found at a location:

1. A breaking path that needs nothing unsaid gives Broken.
2. A question without an answer gives Not finished.
3. Breaking paths that need something unsaid give Safe if, with these things as `Granted`.
4. Otherwise the result is Safe.

What is "always to be expected", so that it does not count as unsaid, is decided by `always` in `function/models.go`: values from outside the program, and the failure of a call that runs no code of the repository. The second is why a plain library call can give a false Broken.

The numbered statements use `Decide` in the same file, which keeps `Gap` for an undecided location.

## The packages

**`verification`** (the root) owns what all the others share: the rule files, the targets and their lists, the statuses and results with their text, and the count of what a repository has to verify. It starts no process and names no language, library or repository.

**`verification/model`** owns the one form of a model: states, procedures, blocks, steps, values, the question, and the open parts with their reasons. It imports nothing else of the index. `Model.Sound` tests that a model is well formed, and `Model.Text` prints it for `regulus model`.

**`verification/bindings`** owns the meaning of the graph's vocabulary. The graph describes code with closed lists: operations, operators, effects, events, ways to fail. `Table` has one line for each entry, which says what the entry means in a model, or why it has no meaning yet. The package reads the code around a location and builds the model. It names no language: differences between languages are entries of a list too.

**`verification/function`** owns the reasoning about one function and what it calls or is called by. It turns a model into questions, decides when to look into calls and callers, combines the answers, and bounds the time and memory of a location. It defines the interface `Engine` and knows no solver.

**`verification/component`** owns the reasoning about locks across a repository: which lock is taken while which is held, and whether a wait can go on for ever. It defines its own `Engine`.

**`verification/smt`** owns Z3: printing questions as SMT-LIB, running the process, and reading its answers.

**`verification/tlc`** owns TLC: the module `locks.tla`, the table it reads, the Java process, and reading the trace.

### Which package may import which

| Package | May import, of this layer | May start a process |
|---|---|---|
| `model` | nothing | no |
| `verification` | nothing | no |
| `bindings` | `verification`, `model` | no |
| `function`, `component` | `verification`, `model`, `bindings` | no |
| `smt`, `tlc` | `verification`, `model`, `function`, `component` | yes |

No test enforces this table yet. A new solver is a new package beside `smt` and `tlc` that implements an `Engine`.

## The data files

These files are part of the program: they are embedded when it is built, so a change needs a new build and no path at run time.

| Files | What they hold | Read by |
|---|---|---|
| `rules/<number>.graphql` | A rule file | `rulefile.go` |
| `kinds/sentences.txt` | The text of the 274 rules. The line number is the rule number | `kind.go` |
| `kinds/groups.json` | The 9 categories and their targets | `kind.go` |
| `kinds/<name>.json` | A target: its title, and the first words of its rules (`asked`) | `kind.go` |
| `kinds/<name>.graphql` | The query that lists what a repository has of the target | `candidate.go` |
| `kinds/reach.json` | What says which places to read first: who comes in, what falls, their points and the words they are known by | `reach.go`, by the questions in `reach.graphql` |
| `kinds/searched.json` | The rules without a target, with what to look for | `kind.go` |
| `proofs/<number>.graphql`, `.json` | The numbered statements. `1.3` and `5.4` can be proved; `2.1` has a list of locations and no prover | `map.go` |

`RuleFiles` refuses a file whose name is not its number, or whose first two lines are not the header. `TestRuleFiles_areWhole` in `rulefile_test.go` runs it over the folder.

## Built-in rules and rule files

Ten of the 274 rules have no file. The table in `bindings` carries them: an entry that can go wrong also says what to ask. They are asked at every row where the entry comes up, whatever document is run, and `prove <target>` runs them alone.

| Rule | Text | Entry that carries it |
|---|---|---|
| 56 | The result of adding, multiplying, shifting or converting a number fits its type, or wraps on purpose, in the shipped build as in the tested one. | a failure by overflow (`Overflow`, `OverflowChecked`) |
| 59 | Nothing is divided by zero. | a failure by division by zero (`DivideByZero`) |
| 63 | Text from outside never becomes program code or a template. | an argument that is run as code or as a template (`code_eval`, `template_source`) |
| 122 | What is begun, taken or opened (lock, transaction, file, connection, timer, memory) is ended on every way out, also after a failure. | an event that begins something (`LockAcquire`, `Acquire`, `TxBegin`) |
| 157 | Locks are always taken in the same order, and none is taken again by the task that already holds it. | the order in which locks are taken |
| 158 | No task waits, while it holds a lock, for something that may never come (an answer, a receiver, a program, foreign code). | a wait under a lock |
| 166 | Nothing is sent after the close, and only one side closes, once. | a failure of a channel (`SendOnClosed`, `CloseInvalid`) |
| 206 | Reading or cutting a list, or taking its last element, stays inside its length, also when the list is empty. | a failure by an index or a range, or by taking from an empty collection (`SliceRange`, `PopEmpty`) |
| 209 | A value is there when it is used (not nil, null, None or undefined), and a map is made before it is written. | a failure by using nothing (`NilDeref`) |
| 218 | A computed size is right, not negative, and does not overflow before memory is taken by it. | a failure by the size of what is made (`MakeSize`) |

Three facts about them:

- Rule 63 needs no solver, and is not asked without a table of call roles (`bindings.WithRoles`). The graph follows the value back to where it comes from (`bindings/from.go`, `function/from.go`). The same is done for text that becomes a database query or a shell command.
- Rules 157 and 158 need TLC. Without its flags they are counted as not run.
- For rule 166, and for ranges and empty collections in rule 206, the table says in `Lacks` that the condition is not followed yet, such as whether a channel is closed by then. The model holds that condition open.

**Choosing between the two.** A rule that is true of an operation in every program, whatever the library, belongs in the table. A rule that names functions, or that not every program wants, belongs in a file.

## What the layer needs from the graph

The layer reads the graph in one way: it sends GraphQL documents through a function that it is given.

```go
type Ask func(ctx context.Context, document, operation string, variables []byte) ([]byte, error)
```

It opens no store and does not import the packages that read one. Of the rest of Scrinia it imports only `internal/capacity`, for limits on memory and concurrency.

The program supplies the function. `asker` in `cmd/regulus/map.go` makes one for each location from these parts:

| Part | Package | Used for |
|---|---|---|
| `Holder.Pin` | `held` | Loads one generation of the index and keeps it for the run |
| `gql.Run` | `gql` | Answers a document on it |
| `gql.Identified`, `gql.Rules`, `gql.Claims` | `gql` | Adds the identity of each row to a document, finds its `must` and `never`, and lists its claims |
| `keycalls.Table` | `gql/keycalls` | Which library arguments are keys, so that no answer shows one. It is not the [table of call roles](running.md#what-needs-the-table-of-call-roles) |

The layer's own documents are beside the code that reads them: `bindings/code.graphql`, `bindings/from.graphql`, `function/function.graphql`, `component/component.graphql`, `files.graphql`, `kinds.graphql`, `reach.graphql` and `named.graphql`. With the documents under `rules/`, `kinds/` and `proofs/`, they are the full list of what it asks of the schema.

### Moving the layer to a project of its own

The dependency goes one way, so the layer can become a project that depends on the graph's package. That project needs:

1. The GraphQL schema, with the closed lists that `bindings` gives a meaning to. A new entry in a list needs a line in the table.
2. The public packages in the table above: `held`, `gql` and `gql/keycalls`.
3. A replacement for `internal/capacity`, which Go does not let another module import. It gives the limits, runs work side by side, and reports a crash of one location as an error.
4. A replacement for what `cmd/regulus` takes from `internal/`: `internal/readcmd` (shared flags, opening the index, exit status), `internal/query` (refusals) and `internal/memgraph`.

## Tests

| Tests | What they cover |
|---|---|
| `verification/**/*_test.go` | Each package on models and answers written by hand |
| `verification/smt/smt_test.go`, `verification/tlc/tlc_test.go` | The solvers, where the environment names them |
| `cmd/regulus/*_test.go` | The commands on small programs that are indexed for the test |
| `cmd/regulus/verification_*_test.go` | The layer on an index: the functions, the locks, the targets |
| `gql/verification_vocabulary_test.go` | Every entry of the graph's closed lists has a line in the table of `bindings` |

Tests that need a solver are skipped when `CORBULO_Z3`, or `CORBULO_TLC_JAVA` with `CORBULO_TLC_JAR`, is not set. A run without them has not tested the solver side. [CONTRIBUTING.md](../../CONTRIBUTING.md) says how to build and test the module.

## Common changes

| You want to | Change |
|---|---|
| Add or correct a rule | A file in `rules/`. No Go code |
| Let a condition use another argument of `then` | `naming` in `bindings/mark.go`, with a case that is broken and one that is kept |
| Say what an entry of the graph means | Its line in the table of `bindings` |
| Change what counts as "always to be expected" | `always` in `function/models.go` |
| Change the text of a result | `Proved.Text` in `proof.go`, `Judged.Text` in `function/rules.go` |
| Let the map put other places first | `kinds/reach.json`. No Go code, unless it needs a fact that `reach.graphql` does not ask |
| Add a solver | A package that implements `function.Engine` or `component.Engine` |
