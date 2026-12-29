# Formal verification of code

This layer tests statements about code, such as "Nothing is divided by zero" or "All statements meant for a transaction run inside it". It finds every location in a repository where a statement applies, turns the code there into a mathematical model, and lets a solver decide whether the statement can be broken. You get one result for each location.

## What "formally verified" means here

The words have a narrow meaning, and each part of it can be inspected:

1. **A stated rule.** The statement is written down in a file, with its limits.
2. **A real run.** A solver, or for simple cases the code graph's own analysis of every path, decides each location. The result says when no solver was needed.
3. **A result for each location.** Nothing is summed up as "the repository is verified". A result names the file and line, and what was taken for granted to reach it.

A result is the solver's answer about a model of the code. It is not a statement about the running program. [results.md](results.md) says exactly what each result covers.

## The words

| Word | Meaning |
|---|---|
| **rule** | One statement about code that should be true. There are 273 |
| **category** | A group of rules about one area, such as "At the same time" for locks, tasks and channels. There are 9 |
| **target** | A class of things that a rule is about, such as a route, a table or a lock. There are 39 |
| **location** | One spot in a repository where a rule applies |
| **model** | What the solver gets for one location: the code there, and the rule |
| **result** | What comes out for one location: Safe, Safe if, Broken or Not finished |

The **code graph**, also called the index, is a database of what a repository's code does: its functions, calls, reads, writes, and the paths control can take. It is built before this layer runs. The **solver** is a program that searches for values that satisfy a set of conditions, or shows that there are none. This layer uses Z3, and TLC for locks that wait for each other.

## How it works

**1. The rule asks the graph for its locations.** A rule is a GraphQL query. Its lists find the locations, for example every call that begins a transaction.

**2. The rule says what must hold there.** Beside each location stands a condition on the paths that follow it: something must happen on every path, or must happen on none.

**3. Each location becomes a model.** The graph gives the steps of the function, the branches with the tests that decide them, and the values. Called functions and callers are added when the answer depends on them. Whatever the code does not say stays open in the model, with the reason.

**4. The solver looks for a way to break the rule.** The question is always "is there a path, with values that fit together, on which the rule does not hold?"

**5. The answer becomes a result.**

| Result | Short meaning |
|---|---|
| Safe | There is no such path in the model |
| Safe if | There is one only if something is so that the code does not say. That is printed |
| Broken | There is one. The path and its values are printed |
| Not finished | The question was not answered, and the reason is printed |

## An example in five minutes

Rule 135 is about database transactions. This is its file, [`135.graphql`](../../verification/rules/135.graphql):

```graphql
# rule 135: All statements meant for a transaction run inside it, none beside it.
# kind: proof
# names: none of a repository; the begins and the statements are named as database/sql, sqlx and pgx name them (DB, Conn, Pool). An ORM or another language needs its own added.
# limits: it follows the ways from the begin to its commit or rollback; every statement on the pool in between counts as beside it, also one that is meant to be outside. A type of the repository that is itself called DB or Pool counts too.
# limits: it does not tell which statements outside any transaction should have been in one; the list of those is the recipe `transactions`.
{ begins: ops(callee: ["DB.Begin", "DB.BeginTx", "DB.Beginx", "DB.BeginTxx", "DB.MustBegin", "Conn.BeginTx", "Conn.Begin", "Pool.Begin", "Pool.BeginTx"], match: EndsWith, op: [Call]) { total complete rows(first: 200) { id place callee { name }
    never_beside: then(callee: ["DB.Exec", "DB.ExecContext", "DB.Query", "DB.QueryContext", "DB.QueryRow", "DB.QueryRowContext", "DB.Get", "DB.GetContext", "DB.Select", "DB.SelectContext", "DB.NamedExec", "DB.NamedExecContext", "DB.Queryx", "DB.QueryxContext", "Pool.Exec", "Pool.Query", "Pool.QueryRow"], match: EndsWith, claim: SomePath, before: {callee: ["Tx.Commit", "Tx.Rollback"], match: EndsWith}) { result witness gaps { reason place } } } } }
```

`begins` lists the locations: calls that begin a transaction. `never_beside` is the condition: on no path after the begin may a statement run on the database itself (`DB.Exec` and others) before the transaction ends with a commit or rollback.

Take this Go file, `f.go`. It is the example of the program's own tests (`TestRunRules`), shortened to its two functions, with line numbers:

```go
 5  func beside(db *sql.DB) error {
 6      tx, err := db.Begin()
 7      if err != nil {
 8          return err
 9      }
10      if _, err := db.Exec("DELETE FROM a"); err != nil {
11          return err
12      }
13      return tx.Commit()
14  }
15
16  func within(db *sql.DB) error {
17      tx, err := db.Begin()
18      if err != nil {
19          return err
20      }
21      if _, err := tx.Exec("DELETE FROM a"); err != nil {
22          return err
23      }
24      return tx.Commit()
25  }
```

Once `scrinia index` has indexed the checkout, one command runs the rule. The flags, and where the project is found, are explained in [running.md](running.md):

```sh
regulus -store ~/.local/share/scrinia/store -project my-project-0123456789ab -repository main \
  -claim 8589934592 -width 4 \
  -z3 /path/to/z3 -z3-time 10s -z3-memory 1073741824 -place-time 2m \
  prove rule 135
```

The results for the two locations begin like this:

```text
f.go:6  Broken  m.beside (never_beside)
    with Extract = nothing (f.go:6)
    way: f.go:6 f.go:10
f.go:17  Safe  m.within (never_beside)
```

- `beside` breaks the rule. When `Begin` reports no error, control goes from line 6 to line 10, and the statement there runs on `db` and not on `tx`.
- `within` is Safe. Its statement runs on `tx`.

The same run also reports that both functions can return after a failed statement without a rollback. That comes from a rule that is built into the program and is added wherever it applies. [results.md](results.md#read-a-result-line-by-line) goes through the full output.

## What it covers today

There are 273 rules. 207 have a rule file whose models a solver decides, 10 are built into the program, and 56 are answered by the graph only: they list facts for a reader and give no result.

**Not all of them run here.** 15 rule files choose their locations by what a library call is to security, and Scrinia has no table of that. The graph refuses them: 14 solver rules and one graph rule. The built-in rule 63 is not asked for the same reason. That leaves 202 rules that a solver decides and 55 that the graph answers. [running.md](running.md#what-needs-the-table-of-call-roles) lists them.

Results need reading. A Broken is a location to look at, not yet a confirmed bug, and a Safe if can hide a real problem. [How far to trust it today](results.md#how-far-to-trust-it-today) has the numbers.

## The other pages

| Page | Read it to |
|---|---|
| [catalog.md](catalog.md) | find a rule: all 273, by category |
| [running.md](running.md) | run the program: commands, flags, solvers, exit status |
| [results.md](results.md) | understand a result, and how far to trust it |
| [rules.md](rules.md) | read, adapt or write a rule file |
| [architecture.md](architecture.md) | change the layer itself |
