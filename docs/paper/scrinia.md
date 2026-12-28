# Scrinia

**Nothing lies hidden.**

*A white paper by Corbulo, December 2026*

## Summary

A code graph usually tells you how code is connected: this function calls that one, this file imports that one. Scrinia
also tells you what the code does. You can ask it:

- Is this lock released on every path, even after an error?
- What has to be true before this file is deleted, and is there a way around it?
- Which web request ends up changing this database column?
- Which network calls can wait forever?

It follows each question through functions, SQL, settings and deployment files, and answers with the exact lines. If a
rule is broken, it shows the path that breaks it. If it can't know, it says where to look.

What we measured on open source projects:

- **Speed.** A project of 130,000 lines is ready in 16 seconds, and one of 3.8 million lines in ten minutes, not
  counting the libraries they use. After that, a typical question about the whole codebase takes 141 milliseconds.
- **Better work from coding agents.** We gave Claude Code questions such as "which functions does this change affect?",
  where the answer is a list and it's easy to overlook some. With Scrinia it overlooked 5 functions. Without it, 41. The
  answers also cost 44% less.
- **Checks you can automate.** The same question on the same code gives the same answer every time, so it can run in
  CI.

## 1. The problem

Most ways of finding something in code begin with a name. You search for it, open the files that match, and follow the
trail from there. Coding agents work the same way.

That goes well until the answer isn't in one place. These are ordinary questions, and none of them can be answered by
finding a piece of text:

| You want to know | Why searching isn't enough |
|---|---|
| What will break if I change this function? | Some callers reach it through an interface, or through five other functions |
| Can anyone delete files without being an admin? | The admin check is in another function, wrapped around the first |
| Is this lock always released, even after an error? | You have to follow every way out of the code, one by one |
| Which requests can change this column? | The request, the function and the SQL are in three different places |
| Where does this setting end up? | It is read once and passed on, under a new name each time |

To answer them, a person or an agent has to open file after file, and there is no sign when something was overlooked.

## 2. What Scrinia does

Scrinia does that reading in advance, for the whole codebase, and keeps what it learns.

Here is a small example. A shop has a server with two addresses that delete files:

```text
DELETE /files/{name}    →  is this an admin?  →  deleteFile  →  Remove  →  the file is gone
POST   /cleanup/{name}  →                        cleanup     →  Remove  →  the file is gone
```

The first one asks for an admin. The second one was forgotten. Nothing in `cleanup` looks wrong when you read it, and
a search for "admin" finds only the address that is safe.

In Scrinia this is one question: *which ways lead to `Remove`, and what is checked on each?* The answer:

| Reached by | Checked before |
|---|---|
| `DELETE /files/{name}` | the `X-Token` header must match the admin token (`main.go:60`) |
| `POST /cleanup/{name}` | nothing |

The check on the first line is in a different function from the one that deletes. Scrinia knows it applies, because it
has followed how the two are connected.

That is the difference from other code graphs. Most of them record how the code is connected. Scrinia also records what the
code does:

| A typical code graph tells you | Scrinia also tells you |
|---|---|
| `cleanup` calls `Remove` | which web address leads there, and that nothing is checked on the way |
| This function takes a lock | whether every path releases it, and the path that doesn't |
| This function calls another server | whether the call has a time limit, and where that limit is set |
| This function uses the database library | which columns it changes, and which requests lead to it |
| This function reads a setting | which network calls and files that setting decides |

## 3. What it covers

| Scrinia reads | It knows | So you can ask |
|---|---|---|
| **Code** | Who calls what, including calls through interfaces and callbacks | What does this change affect? What is never used? |
| **Values** | Where a value comes from and where it goes, from function to function | Can user input reach this command? |
| **Conditions** | What must be true for a line to run | What is checked before this deletion? |
| **Behavior** | Locks, background tasks, network calls, file writes, possible crashes | What can hang? What is never released? |
| **Entry points** | Web routes, scheduled jobs, message consumers, commands | Which requests end up here? |
| **Databases** | Tables and columns, and the code that reads and writes them | Who can change this column? |
| **Configuration** | Environment settings, Docker, Kubernetes, CI workflows | Where does this setting end up? Which CI steps can see a secret? |
| **Smart contracts** | Stored state, calls to other contracts, who may call what | Who can call this function? |

It reads Go, TypeScript, JavaScript, Python, Java, Ruby, Rust, C, C++ and Solidity. It also knows what more than 130
popular libraries do. A call to a database driver, for example, is understood as a read or a write of a certain table.

Several repositories can share one graph. A request in your web client is then connected to the server code that handles
it, even when they live in different repositories.

## 4. How it works

**1. It reads the code.** Each language is read with a parser made for it, and for some languages with the compiler's
own tools. All of them are translated into one common form, so a question works the same way in every language.

**2. It connects the pieces.** Every call is linked to the functions it can run. Values, conditions and requests are
followed from one function to the next. SQL is matched to the tables, and settings to the code that reads them.

**3. It stores the result.** Everything found is saved on your disk. When you change a file, Scrinia reuses what the
change can't affect, so the next run is shorter than the first. If nothing has changed, a codebase the size of CoreDNS
(130,000 lines) is ready again in 3 seconds.

**4. The reader answers your questions.** The reader is the part you and your agent talk to. It loads the finished graph
into memory and takes questions in GraphQL, a widely used language for asking for exactly the data you want.

Everything in the graph is described in one GraphQL schema, with 191 types and 1,010 fields. That has three advantages:

- **One question can cross the whole system.** It can start at a web route, go through the conditions on the way and end
  at a database column. You don't need one tool for code, another for SQL and a third for configuration.
- **You can ask things we never thought of.** There is no fixed list of commands. You combine the fields you need, and an
  agent can look up in the schema what there is to ask.
- **You get back only what you asked for.** That keeps answers short, which matters for an agent that pays for every word
  it reads.

The reader doesn't analyse your code again. It turns each part of the question into a search or a path through
connections that are already stored, which is why most answers take a fraction of a second. For a question about every
path, such as whether a lock is always released, it follows the paths and gives a verdict for each lock.

### It tells you where its knowledge ends

Some things can't be known from code alone. A program may choose what to run from user input, or call a library whose
source isn't there. Many tools leave those out without a word, so a short list looks like a full one.

Scrinia marks every list as complete or not. If it isn't, it names the place where the trail stops and the reason.
"Nothing calls this" and "I can't see everything that might call this" are different answers, and you get the right
one. You or your agent can read on from exactly that place.

## 5. How you ask

Here is the question about the shop, in GraphQL:

```graphql
{
  functions(calls: ["store.Remove"]) {
    rows { name routes { rows { method path } } guards { rows { place kind } } }
  }
}
```

In words: find the functions that call `store.Remove`, and for each one show the routes that lead to it and the
conditions that guard it.

You rarely need to write one yourself:

- **With a coding agent**, you ask in plain language. The agent writes the question, reads the answer and opens the
  files it points to. Setup is one short prompt.
- **With recipes**, you start from a tested question. `scrinia recipes lock released` finds the one that checks whether
  locks are always released, and you fill in your own names. There are 30, from "what calls this" to "what can wait
  forever".

You can also ask about every possible path through the code. "After this lock is taken, is it released on *every*
path?" has three possible answers: yes; no, with the path that skips it; or can't tell, with the place to look.

## 6. What you can use it for

These are real questions about well-known open source projects. Where we say that we checked an answer, we compared it
with the source code or with a separate count.

### See what a change will affect

CoreDNS is the DNS server that Kubernetes uses by default. Its function `Cache.ServeDNS` can lead to 1,144 other
functions, and 430 tests reach it. That tells you how far a change can spread, and which tests to run after it.

### Follow a request to the database

In memos, a note-taking server, what happens to your data when you delete a note? The code goes through a storage
layer with separate versions for MySQL, PostgreSQL and SQLite.

In 2.1 seconds Scrinia lists 15 delete statements, five for each database, over five tables, each with the way that
leads to it. It also shows that deleting a note removes its shared links through a rule in the database itself, which
no line of the Go code mentions. We read all three versions: these are all the delete statements, with none missing
and none extra.

You can also ask whether the three versions agree. Of the 46 operations that change data, 43 change the same tables in
all three. The other three build their PostgreSQL statement while running, so those are the ones to read.

### Find locks that are never released

A lock lets one part of a program work while the others wait. If the code leaves without releasing it, everything
behind it waits forever.

CoreDNS takes a lock in 164 places. In 0.9 seconds, Scrinia shows that 136 of them release it on every path, and lists
the other 28. Those aren't 28 bugs: in 20 of them the next line is a deferred unlock, and Scrinia couldn't follow every way
the function can end. The same question about Grafana, with 3.8 million lines and 820 such places, takes 8 seconds.

### Find what can hang

A network call without a time limit waits as long as the other side likes. The limit is often set far away from the
call.

Scrinia follows it there. In Prometheus, 490,000 lines, it takes 1.3 seconds to find five network calls that
can wait forever for an answer. We read all five, and none sets a limit. Three are `http.Get`, which limits only the
connecting; one of those is in Prometheus's own command line tool (`cmd/promtool/debug.go:38`). Two are DNS lookups.

### Find what can crash

Reading past the end of a list is one of the most common crashes. Most code checks the length first, sometimes in
another function. Scrinia lists the places where it finds no such check:

| Project | Places that read or cut a list | No check found | Time |
|---|---|---|---|
| jackson-core | 1,827 | 40 | 1.0 s |
| CoreDNS | 1,151 | 132 | 1.6 s |
| ripgrep | 410 | 192 | 2.0 s |
| Flask | 250 | 72 | 0.2 s |

Not all of these are bugs. Some lists always have the same size, and some of the code is in tests. The list
shows where to look.

### See what your CI runs

A CI workflow that uses someone else's action by its version tag runs whatever that tag points to today. Pinning
the action to an exact commit prevents that.

| Project | Outside actions used | Pinned |
|---|---|---|
| CoreDNS | 47 | 45 |
| Prometheus | 67 | 64 |
| Grafana | 463 | 234 |
| OpenZeppelin Contracts | 56 | 1 |
| Tokio | 186 | 0 |

A text search can count those. Scrinia also shows what each step is given. Nine of Grafana's unpinned actions get the
repository's own token directly. When an earlier step fetches a key, from a vault for example, Scrinia shows the value
being passed on but doesn't mark it as a secret. So nine is not the whole list.

### Check who can call a smart contract

OpenZeppelin Contracts is a widely used library of smart contract code. For all 492 of its functions that can change
something, tests included, Scrinia lists what it knows about who is allowed to call them, in 6.5 seconds:

| Function | Who may call it |
|---|---|
| `ProxyAdmin.upgradeAndCall` | only the owner |
| `Account.validateUserOp` | only the entry point contract |
| `AccessControl.renounceRole` | only the account giving up its own role |

The rule is often in another contract that this one inherits from, and Scrinia follows it there.

### Get an overview

One question gives the size of a project, its most complex functions, files that depend on each other in circles,
near-copies, settings and dependencies. For Grafana's 97,000 functions this takes 33 seconds. It finds 814 complex Go
functions and 69 groups of files that import each other in a circle, the largest with 1,178 files.

## 7. Experiments with coding agents

We gave Claude Code the same questions with and without Scrinia, to see whether an agent does better work with it.

### How we tested

There were five questions about four open source Go projects, of two kinds:

- **What does a change affect?** "The behaviour of this function is going to change. Find every function that the change can
  affect, directly or through other functions." We asked this of CoreDNS, Prometheus, memos and Grafana.
- **What do only tests use?** "Find every exported function that tests call and the program itself doesn't." We asked this
  of CoreDNS.

Both sides had the same code, the same tools and the same question. One side also had Scrinia and a short prompt on how to
use it. Every run was a new session with a limit of 20 minutes and $4. We worked out the correct answers beforehand with
other tools: the call graph library of the Go project for the first kind, and Go's type checker for the second.

### Results with Claude Opus

Each question was asked three times on each side. "Found" lists the three runs.

| Question | To find | Found, code only | Found, with Scrinia | Cost, code only | Cost, with Scrinia |
|---|---|---|---|---|---|
| Change in CoreDNS | 98 | 93, 96, 98 | 98, 98, 98 | $1.65 | $0.95 |
| Change in Prometheus | 29 | 19, 29, 19 | 28, 28, 28 | $0.60 | $0.40 |
| Change in memos | 52 | 51, 50, 51 | 52, 51, 51 | $1.66 | $0.64 |
| Change in Grafana | 25 | 25, 25, 25 | 25, 25, 25 | $0.82 | $0.87 |
| Used only by tests, CoreDNS | 54 | 53, 45, 54 | 54, 54, 54 | $2.56 | $1.24 |

Costs are the average of one run. Loading Grafana's graph takes about a minute, and it was already in memory for these
runs. All 15 runs of each side together:

| | Code only | With Scrinia |
|---|---|---|
| Functions found, of 774 | 733 (95%) | 769 (99%) |
| Functions overlooked | 41 | 5 |
| Total cost | $21.85 | $12.30 |
| Total time | 24 min | 20 min |
| Average number of steps in a run | 34 | 21 |

What stands out:

- **The answers are steadier.** With Scrinia, the three runs gave exactly the same list in four of the five questions.
  Without it, that happened once. In Prometheus, Claude alone found all 29 functions in one run and only 19 in the other two.
  One of those two answers was only the list. The other said that it had not followed functions passed as values, and named
  two of the ten that were missing.
- **It takes fewer steps.** Without Scrinia, an agent has to search again for every caller it finds. With it, the
  agent asks for the callers at any distance in one question, then reads
  the code it needs to check.
- **It isn't always faster or cheaper.** In Grafana, the functions to find were almost all in and around one directory.
  Searching found them just as well, at about the same cost. How far an answer is spread out matters more than the size of
  the project.

### Smaller models

We asked the smaller Claude models the same questions, with Scrinia. We didn't run them without it.

| Functions found | To find | Opus, code only | Sonnet, with Scrinia | Haiku, with Scrinia |
|---|---|---|---|---|
| Change in CoreDNS | 98 | 93, 96, 98 | 98 | 95, 98, 98 |
| Change in Prometheus | 29 | 19, 29, 19 | 28 | 28, 21, 21 |
| Change in memos | 52 | 51, 50, 51 | 52 | 52, 52, 51 |
| Change in Grafana | 25 | 25, 25, 25 | 24 | 25, 25, 25 |
| Used only by tests, CoreDNS | 54 | 53, 45, 54 | not asked | 53, 9, 29 |

**Sonnet with Scrinia did better than Opus without it.** Over the four questions about a change, Sonnet found 202 of 204
functions for $1.17 in all. Opus with only the code found 194 on average, for $4.73. Sonnet was asked once, so this is a
first result.

**Haiku is very cheap, and uneven.** A run cost between 1 and 16 cents. On three of the questions about a change it kept up
with the bigger models. On the question about tests, two of its three answers held about half of the functions or fewer. In
Grafana it also listed more than 50 functions that aren't in the correct answer.

### Finding planted bugs

We took a copy of CoreDNS and removed ten lock releases at random, which leaves ten places where the program can get stuck.
Then we asked for every place where a lock may never be released. Each model was asked once.

| | Bugs found, of 10 | Wrong reports | Cost |
|---|---|---|---|
| Opus, code only | 10 | 1 | $0.92 |
| Opus, with Scrinia | 10 | 0 | $0.74 |
| Sonnet, with Scrinia | 10 | 0 | $0.34 |
| Haiku, with Scrinia | 10 | 0 | $0.03 |

Opus finds these bugs on its own. With Scrinia, the smallest model finds them too, for 3 cents.

### When a search is enough

We also asked which delete statements one request in memos can run. The word `DELETE` is easy to search for, and both sides
found all 15. Claude alone took 27 seconds and $0.57. With Scrinia it took 75 seconds and $0.78.

### What we didn't test

All of these projects are written in Go. We chose questions about a whole program, because that is what Scrinia is for, so
the results don't say how it does on everyday tasks such as writing a feature. Apart from the planted bugs, we haven't
measured whether an agent finds more bugs with it.

The [benchmark folder](../../bench/README.md#3-agents) has every question, every run, and the changes we made to the
questions along the way.

## 8. Checks that give the same answer every time

An AI review can say something different each time you run it. That makes it hard to use as a rule that blocks a
merge.

A Scrinia question has no AI in it, so the same code always gives the same answer. We tested this with the rule "every
lock is released on every path". We took a copy of CoreDNS, removed ten lock releases at random, and asked again:

- Nine of the ten were reported as broken, each with the path that shows it.
- The tenth stayed marked as "can't tell", as it was before.
- None of the other 156 locks changed.

The check takes 6 seconds, plus 17 seconds to read the changed code. In CI you record today's answers and are told
when one changes. That also takes care of false alarms: three locks that are in fact released were marked as broken
from the start, and stayed that way.

## 9. How fast it is

We indexed 21 open source projects, 18.6 million lines in all, and asked each of them twelve questions about the whole
codebase.

| Project | Language | Lines of code | First index | Typical answer |
|---|---|---|---|---|
| Flask | Python | 18,000 | 6 s | 0.02 s |
| ripgrep | Rust | 59,000 | 16 s | 0.3 s |
| CoreDNS | Go | 131,000 | 16 s | 0.1 s |
| Redis | C | 442,000 | 87 s | 0.3 s |
| Prometheus | Go, TypeScript | 493,000 | 70 s | 0.4 s |
| Django | Python | 564,000 | 2.5 min | 0.6 s |
| Kafka | Java | 1.7 million | 12 min | 1.1 s |
| Grafana | Go, TypeScript | 3.8 million | 10 min | 3.2 s |
| n8n | TypeScript | 6.2 million | 19 min | 6.1 s |

Across all projects the middle answer took 141 milliseconds. The [full table](#appendix-all-21-projects) has every
project, with memory and the time after a change.

These times are for your own code. By default Scrinia also reads the source of the libraries you use, which gives
fuller answers and makes the first run longer. For CoreDNS that is 84 seconds instead of 21, measured on the same day.

## 10. How accurate it is

To check the graph, we compared it with what programs really do. We ran the test suites of four Python projects and
recorded every time one of their functions called another. That gave 4,065 different calls. Then we looked each of
them up in Scrinia.

| Scrinia's answer | Share of calls |
|---|---|
| It names the function that was called | 67.7% |
| It says that this call can reach functions it can't name | 27.6% |
| It misses the call and doesn't say so | 4.7% |

Python is one of the hardest languages for this, because a program often decides what to call only while it is
running. So the second line matters as much as the first: in those cases you are told that there is more to look for.
Most of the calls in the last line are special Python methods that run without being called by name, such as the one
behind a `for` loop. Ordinary calls missed this way are 0.7% of the total.

The projects were Flask, Werkzeug, Jinja and Click. We haven't measured other languages this way.

## 11. Where it stops

Scrinia gives facts, and leaves the judgment to you. It can tell you that nothing checks a list's length before it is
read. Whether that is a bug depends on what the program is meant to do. It works best together with a reader, whether
that is you or your agent.

What to know before you start:

- **Some frameworks aren't read yet.** Among them are routes in Rails and Spring, and tables that are defined in code,
  as in Django models. For tables, the empty answer doesn't warn you yet. The [list of languages and
  frameworks](../languages.md) is kept up to date.
- **React components** that are used only inside other components' markup can show up as unused.
- **Very large projects need memory.** The projects under a million lines took up to 6 GB while indexing. Grafana took
  34 GB and n8n 70 GB.
- **A few questions are slow.** Some checks over a whole large project take minutes, usually because of huge generated
  files. Asking about one directory at a time usually solves it.

## 12. Start using it

```console
$ go install github.com/corbulo-ai/scrinia/cmd/scrinia@latest
$ cd your/repository
$ scrinia index
$ scrinia overview
```

To use it with a coding agent, add [this short prompt](../agents.md) to its instructions.

Scrinia is free to use, also inside a company, and its source code is available. The one thing the licence doesn't
allow is offering it as a competing product or service. Each version becomes fully open source, under Apache 2.0, two
years after its release.

Scrinia comes from [Corbulo](https://corbulo.ai), which finds bugs and audits codebases for software teams. In ancient
Rome, the *scrinia* were the offices that kept the emperor's records.

## Appendix: all 21 projects

"Again" is a second run with nothing changed. "One change" is a run after one source file was edited. "Answer" is the
middle time of twelve questions, each asked three times. Libraries aren't included.

| Project | Language | Lines | First index | Again | One change | Memory | Answer |
|---|---|---|---|---|---|---|---|
| spring-petclinic | Java | 4,324 | 6.1 s | 1.9 s | 3.0 s | 0.5 GB | 0.004 s |
| flask | Python | 18,392 | 6.3 s | 1.9 s | 4.9 s | 0.6 GB | 0.016 s |
| sinatra | Ruby | 24,259 | 12 s | 2.1 s | 7.3 s | 0.8 GB | 0.029 s |
| gin | Go | 26,265 | 8.6 s | 1.8 s | 4.8 s | 0.7 GB | 0.028 s |
| leveldb | C++ | 28,971 | 35 s | 2.0 s | 6.2 s | 0.7 GB | 0.015 s |
| ripgrep | Rust | 58,553 | 16 s | 2.6 s | 8.3 s | 1.5 GB | 0.27 s |
| hono | TypeScript | 98,062 | 15 s | 3.4 s | 11 s | 1.6 GB | 0.099 s |
| openzeppelin-contracts | Solidity, JavaScript | 115,096 | 19 s | 4.7 s | 12 s | 1.6 GB | 0.13 s |
| jackson-core | Java | 130,372 | 28 s | 2.4 s | 15 s | 1.2 GB | 0.076 s |
| coredns | Go | 130,957 | 16 s | 3.2 s | 8.9 s | 1.3 GB | 0.12 s |
| v4-core | Solidity | 132,105 | 5.3 s | 2.4 s | 3.8 s | 0.8 GB | 0.016 s |
| tokio | Rust | 197,629 | 60 s | 5.4 s | 37 s | 3.1 GB | 0.34 s |
| excalidraw | TypeScript | 276,635 | 54 s | 6.8 s | 32 s | 2.9 GB | 0.21 s |
| mastodon | Ruby, TypeScript | 302,509 | 95 s | 8.6 s | 63 s | 3.8 GB | 0.36 s |
| redis | C | 441,796 | 87 s | 3.1 s | 44 s | 2.8 GB | 0.27 s |
| prometheus | Go, TypeScript | 492,787 | 70 s | 32 s | 32 s | 4.1 GB | 0.36 s |
| django | Python | 563,740 | 2.5 min | 5.2 s | 105 s | 6.2 GB | 0.59 s |
| kafka | Java | 1,708,055 | 11.6 min | 9.0 s | 7.8 min | 32.6 GB | 1.1 s |
| grafana | Go, TypeScript | 3,763,938 | 10.0 min | 89 s | 6.1 min | 33.6 GB | 3.2 s |
| sentry | Python, TypeScript | 3,823,466 | 13.7 min | 47 s | 4.2 min | 31.5 GB | 3.9 s |
| n8n | TypeScript | 6,217,411 | 18.6 min | 2.9 min | 10.1 min | 70.3 GB | 6.1 s |

All runs were made on one server with an AMD EPYC 7502 processor and 314 GB of memory, while it was doing other work.
Scrinia was given 32 threads. A question had a limit of 30 seconds, and 3 of the 252 reached it. The [benchmark
folder](../../bench) has the exact version of every project, the questions, the scripts and the raw results.
