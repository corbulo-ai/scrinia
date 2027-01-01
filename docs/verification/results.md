# What the results mean

A run gives one **result** for each **location**, a spot in the repository where a rule applies. This page says what each result covers, how to read a printed one, and how far to trust the results today.

Every result is about the **model**: the code at the location, as the code graph describes it, together with the rule. The graph is the database of the repository's code that the run reads. If a rule file covers only part of its rule, so does the result; the `# limits:` lines of the file say which part.

## The four results

| Result | What it means | What it does not mean |
|---|---|---|
| **Safe** | In the model, no path with values that fit together breaks the rule here. What the answer rests on is printed as `rests on` | That the rule holds in the whole repository, that the full rule is covered, or that the running program is free of the problem |
| **Safe if** | Each path that would break the rule needs something that the code does not say. The result takes these things not to be so, and prints them as `taken for granted` | That the location is safe. Somebody has to check what was taken for granted |
| **Broken** | The solver found a path, with values, on which the rule does not hold. Whatever the path needs is given by the code, comes from outside the program, or is a library call that fails or succeeds | That it is a bug. The rule may not fit this location, or the path may be one that nobody minds |
| **Not finished** | The question was not answered. The reason is printed | Anything about the code, good or bad |

A location can also be printed as `not checked`, with the reason. It then has no result. This happens when a condition is written in a way that says nothing, for example ([rules.md](rules.md#limits-of-a-condition)).

Two statements have a number of their own, `prove 1.3` for divisions and `prove 5.4` for the order of locks ([running.md](running.md#prove-one-of-the-two-numbered-statements)). There an undecided location is printed as `Gap`, with what is missing. It stands for "not decided".

### Safe without the solver

Some conditions need no values. If the graph has every path and the rule holds on each, that settles it. The line then ends with this reason:

```text
the graph has every way, and that holds on each: no values were needed
```

It leaves out the same failures as every other rule: a crash caused by a value alone, such as a missing object or an index out of range. A `rests on` line says so. A lock that is given back on every path can therefore be Safe here and still stay held after such a crash, if somebody recovers it.

Rules about where a text comes from, such as "Text from outside never becomes program code", are also decided by following the value through the graph, without a solver. They need the [table of call roles](running.md#what-needs-the-table-of-call-roles), so this program does not ask them.

## Taken for granted: how Safe if arises

A model often contains something open: what a library does with an object, which function a stored callback is, what a caller passes. The solver tries every possibility. If the rule breaks only for some of them, it is asked again without those, until the rule breaks for no such reason or not at all.

Two things are never taken for granted, because they are to be expected in every run: input from outside the program can have any value, and a call of a library can fail. If a path needs nothing more than these, the result is Broken.

Everything else that a breaking path needs is listed under the result as its opposite. Here is a function that takes a lock:

```go
45  func (b *box) add(k int) int {
46      b.mu.Lock()
47      if k == 0 {
48          return 0
49      }
50      b.n += 100 / k
51      b.mu.Unlock()
52      return b.n
53  }
```

It is called from a loop:

```go
61      for i := 0; i < 3; i++ {
62          println(b.add(i))
63      }
```

The condition is "every path from the lock comes to a release":

```text
f.go:46  Safe if  m.box.add (must_release)
    taken for granted, the code does not say it:
        i does not give 0 (f.go:61)
```

Read it as "the lock is always given back, provided that `i` is never 0". The path at line 48 leaves without a release, and it is taken only when `k` is 0. The model does not settle which values the loop variable has when it is passed. A person sees at once that `i` starts at 0, so **this Safe if is a real problem**.

When several things stand under one `taken for granted`, the line ends with `one of these`. The breaking path needs all of them, so it is enough if one does not happen. Each further `taken for granted` is about another path, and has to be right as well.

## Why a result is Not finished

| Reason | How it is printed | What helps |
|---|---|---|
| The time for one location was over (`-place-time`) | `it was still being asked`, or `this was still being opened:` with what was being read | A longer `-place-time`, or a narrower rule |
| One question to the solver took too long or too much memory (`-z3-time`, `-z3-memory`) | `no answer in 10s`, `no answer in 1024 MiB` | More of either |
| The model grew beyond the memory of the run | `the calls in … take more` | A larger `-memory`. Such a location was already asked again with nothing beside it |
| No model could be made | `no model could be made:` or the reason itself, such as `its steps are not known here, or it runs at more than one place` | Another location for the rule, such as the function |
| The run at this location stopped with an error | `the check of it stopped:` with the error | It is a fault of the program. The other locations are not affected |

A reason that lies with the program and not with the code is printed as `lacks, for us to finish:`. This location had one millisecond:

```text
f.go:10  Not finished  m.beside (never_beside)
    lacks, for us to finish: it was still being asked
```

`taken for granted` can stand under a Not finished too. Those are the paths that were found before it stopped.

## Read a result line by line

This is the output for rule 135, "All statements meant for a transaction run inside it, none beside it", on the example of the [introduction](README.md#an-example-in-five-minutes). Long lines are cut with `…`.

```text
rule 135: All statements meant for a transaction run inside it, none beside it.
2 rows
not checked: List begins : the graph knows that the list may lack some
f.go:6  Broken  m.beside (TxBegin)
    with Extract = nothing (f.go:6)
    with Extract = a failure (f.go:10)
    way: f.go:6 f.go:10 f.go:5
    whoever calls the function: that was not looked at
f.go:17  Broken  m.within (TxBegin)
    with Extract = nothing (f.go:17)
    with Extract = a failure (f.go:21)
    way: f.go:17 f.go:21 f.go:16
    whoever calls the function: that was not looked at
f.go:17  Safe  m.within (never_beside)
    rests on: what the graph could not read of the application has no operation that the rule names
    rests on: nothing in the application is called DB.ExecContext, DB.Query, …, which the rule names too
    rests on: nothing in the application is called Tx.Rollback, which the rule names too
    rests on: what fails by its values alone, by an index or for want of an object, is asked by checks of its own and is no way out here
    rests on: a library runs no function of the application but those that it is handed: database/sql.DB.Begin, …
f.go:6  Broken  m.beside (never_beside)
    with Extract = nothing (f.go:6)
    way: f.go:6 f.go:10
rule never_beside: then(callee: ["DB.Exec", …], match: EndsWith, claim: SomePath, before: {…})
  1 Broken 1 Safe

what the table asks of the same rows, and no rule of the document:
Broken: f.go:6 (m.beside) TxBegin
Broken: f.go:17 (m.within) TxBegin
```

**The top**

| Line | Meaning |
|---|---|
| `rule 135: …` | The rule that runs |
| `2 rows` | Two locations were found |
| `not checked: List begins : …` | The list of locations may be incomplete. The results are about the two that were found |

**One result, here `f.go:6  Broken  m.beside (never_beside)`**

| Part | Meaning |
|---|---|
| `f.go:6` | The location |
| `Broken` | The result |
| `m.beside` | The function that the location is in |
| `(never_beside)` | The condition of the rule file. Another name, such as `(TxBegin)`, is a [built-in rule](architecture.md#built-in-rules-and-rule-files) |
| `with Extract = nothing (f.go:6)` | A value on the breaking path. `Extract` is one of several results of a call, here the error of `Begin`. `nothing` is `nil`, so `Begin` succeeded |
| `way: f.go:6 f.go:10` | The path: from the begin at line 6 to the statement at line 10 that breaks the rule |

**Lines that can stand below a result**

| Line | Meaning |
|---|---|
| `rests on: …` | Something the answer takes to be true. For Safe, these are the assumptions to know. A name that nothing is called by may be a name you have to replace |
| `rests on: no other module brings a type of its own for store.Driver` | A call goes through this interface. All its implementations in the repository were followed. Another module that imports this one could add its own, and that one was not checked |
| `rests on: no other module calls store.Open` | The function is exported, and whoever imports its package may call it. All its callers in the repository were followed. Of many such functions three are named, with how many more there are |
| `taken for granted, the code does not say it: …` | Under Safe if: the facts to verify |
| `through g at f:7` | The path leads through a call: the function, and where in it the path goes on |
| `lacks …` | Under Not finished: what is missing |
| `whoever calls the function: that was not looked at` | The function alone decided the result |
| `holds, but where one of these fails: …` | Behind the function, instead of the usual end of the line: without a failure of these calls the graph finds no break. It helps to judge the result |
| `asked again with nothing beside it: …` | The location needed more memory, and got it in a second try |

**The end**

- `rule never_beside: …` counts the results of each condition.
- `what the table asks of the same rows, …` lists the results of the built-in rules at the same locations. Here `TxBegin` asks that a transaction is ended on every path. Both functions return at a failed statement without a rollback, so both are Broken.

Results are printed as soon as they are decided, so their order changes from run to run. The list at the end follows the order of the locations.

With `-json`, the fields are `status`, `way`, `through`, `input` (the `with` lines), `restsOn`, `granted` (taken for granted) and `missing`. For a condition of a rule, `rule`, `row`, `function` and `notChecked` say which one it is and where.

## How far to trust it today

These numbers were taken on 2026-12-27, before the program came into this repository, with a graph that had the table of call roles. Rule 89 was a solver rule then; the graph answers it now. They have not been taken again here, where [15 of the rules](running.md#what-needs-the-table-of-call-roles) are not asked.

| | Rules |
|---|---|
| All rules | 273 |
| Decided by a solver run | 217 (207 rule files, 10 built in) |
| Answered by the graph only | 56 |
| Of the 217, results compared with source code by a reader, most on one project each | 132 |

The 132 rules that were read gave this:

| Outcome on the project that was read | Rules |
|---|---|
| No Broken location | 87 |
| At least one Broken that is a real breach of the rule | 12 |
| Broken locations, none of them confirmed as real | 33 |

Counted by location, of the Broken that were read **18 were real, 73 were false, and 5 stayed unclear**. So a Broken is a location to read in the source, with the path as a guide. The other 85 solver rules run, and nobody has compared their results with source yet.

The [catalog](catalog.md) has the outcome of each rule, and the `# checked:` line of a rule file says on how many repositories it was read and how many were real or false.

### Two known causes of a false Broken

**A path that ends in an error counts.** A condition that something must happen on every path includes the path that returns an error early, and in a contract the path that ends in a revert. Often nothing had to happen there: the transaction is rolled back, or the contract's state is undone.

**A plain library call can fail.** Each call of a library is taken as able to fail, also one that prints a line or reads the clock. A path can then leave the function at a call that never fails in practice.

To recognise both, read the `way:` line backwards: look at where the path ends and what happened there.

### Real problems outside Broken

Do not read only the Broken locations. Real breaches also sit under the two undecided results:

- **Under Safe if.** The lock above is one. Another case is a missing step that nothing in the repository ever does: if no code syncs a file, the result is Safe if with "nothing in the application is called by this name", although the rule is broken. It was seen when rules [80](../../verification/rules/80.graphql) and [214](../../verification/rules/214.graphql) were read.
- **Under Not finished.** These locations are unanswered. A long or complicated function ends up here more easily than a simple one.

A Safe if whose condition is plainly true can be put aside. The others deserve the same reading as a Broken.

### What a set of results does not say

- It covers the locations that were found. A location that the rule's query misses, or in a file the graph could not read, has no result.
- It covers the rules that were run. "No Broken" for one rule says nothing about another.
- It is about one indexed version of the code.
