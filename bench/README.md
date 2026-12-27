# Benchmarks

What Scrinia does on real code, measured. The repositories are public and pinned in [`repositories.tsv`](repositories.tsv).
The questions and pass lines below were written before the measured runs. Results are in [`results/`](results).

```console
$ make
$ bench/fetch.sh ~/scrinia-bench                       # clone the pinned commits
$ python3 bench/speed.py ~/scrinia-bench ./scrinia     # speed.tsv and questions.tsv
$ python3 bench/calls.py ...                           # accuracy against running programs
```

The [paper](../docs/paper/scrinia.md) explains the results; the raw tables are in [`results/`](results). The index times are of
commit `9da6158`, the times of the lock questions and the possible panics of commit `8451a15`.

## Audits

[`audits/`](audits) has the documents behind section 6 of the paper. `health`, `ci` and `settings-to-effects` were asked of
grafana, `durability` of prometheus, `nested-locks` of coredns, `external-calls` of openzeppelin-contracts, all at the commits of
`repositories.tsv`. `drivers` and `request-to-tables` are about `usememos/memos` at commit
`d45e355dfd0b7c292b8e25dfdbf005816b562613`. `waits` was asked of prometheus.

```console
$ scrinia ask -in ~/scrinia-bench/repos/grafana -limit 60s -f bench/audits/health.graphql
```

## 1. Speed

For each repository, without the sources of its libraries (`-offline`), from an empty cache: the time and peak memory to index it; to index it again unchanged; and again after
one source file changed. Then the time to load the graph and to answer each document of [`questions/`](questions), which
between them use code, values, conditions, concurrency, stored data, configuration and whole-program audits. Each question is
asked three times; the median counts. A question has 30 seconds: one that reaches them counts as 30 seconds and is marked in
the column `errors`. Question 06 times what it asks, but its answer is no finding: `heldLocks` is stated for reads and writes
of shared data and not for files or the network. [`audit.graphql`](audit.graphql) asks it the right way.

Pass: every repository gives a graph with 64 GB of memory; a change of one file takes less than half of the first run on
repositories over 100,000 lines; the median answer over all repositories and questions takes under one second.

Result: all 21 gave a graph, n8n with 70 GB at its peak; the median answer took 141 ms; one changed file took less than half of
the first run on 2 of the 14 larger repositories.

## 2. Accuracy

The judge is the program itself. Test suites run under a tracer that records which function called which, and from which
line. Each recorded call between two functions of the repository is looked up in the graph. It is found, or the graph says
at that line that it does not know every callee, or it is missing without a word.

Pass: at least 80% found, and at most 5% missing without a word.

Result: 67.7% found, 4.7% missing without a word, 27.6% said to be open.

## 3. Agents

Does a coding agent do better with the graph beside the code than with the code alone? Both sides are Claude Code in a fresh
session with the same tools, the same checkout and the same question; one side also has `scrinia` and the prompt of
[`docs/agents.md`](../docs/agents.md). The graph is meant to be used together with the code, so that is how it is measured. A
run has 20 minutes and 4 dollars. For grafana the graph was kept in memory by `scrinia serve`; the runs without it are in the
table as `graph-unserved`.

The questions are about a whole program, the kind the graph is for. They say what it adds there, not how often such a question
comes up:

- **What does a change affect?** ([`impact.txt`](agents/impact.txt)) Every function that reaches a given one by calls, at any
  distance and through interfaces. Asked of coredns, prometheus, memos and grafana, of one function each. [`pick.py`](agents/pick.py)
  draws it by a fixed seed.
- **What do only tests call?** ([`only-tests-call.txt`](agents/only-tests-call.txt)) Asked of coredns.
- **Which locks are not given back?** ([`lock-leaks.txt`](agents/lock-leaks.txt)) Asked of a copy of coredns from which
  [`plant.py`](agents/plant.py) removed ten releases, drawn by a seed. One run for each model.

The answers are known before the runs and without Scrinia. For the first question [`impactkey`](agents/impactkey) works them out
with the call graphs of `golang.org/x/tools`, for the second Go's type checker does, for the third they are what was removed.
A key has two lists: places that must be found, and places that may be named and count neither way, where a broader analysis
sees a call and a narrower one does not. A place on neither list counts as extra. For the first question an extra is not always
wrong: the key stops at the code of libraries, and a function that a library calls back is a caller all the same. [`agents/keys/`](agents/keys) has the keys.

```console
$ (cd bench/agents/impactkey && go build -o ~/scrinia-bench/impactkey .)
$ ~/scrinia-bench/impactkey ~/scrinia-bench/repos/coredns targets.json
$ python3 bench/agents/pick.py targets.json question.txt key.json
$ bench/agents/run.sh question.txt ~/scrinia-bench/repos/coredns graph opus out 1
$ python3 bench/agents/table.py key.json out/*.jsonl
```

What was changed after runs had been seen, each time for all runs of both sides (the runs of the first two are in
[`agents-set-aside.tsv`](results/agents-set-aside.tsv)):

- The first function drawn for grafana was reached through a generated gRPC handler, and the key then held the handlers of every
  service in the program. No side named them, and they are not callers. The function was drawn again with `no-grpc`.
- `riverqueue/river` was a fifth repository. Its key lacks callers that go through generic code which only its users
  instantiate. Opus with and without the graph gave the same 68 places, so it would have been a tie; it is left out.
- In the key of the second question four places are no longer required and seven no longer count as wrong: a fuzz build calls
  one, and the others satisfy an interface of a library, or only look as if they did.
- For the first question a wider "may" list was tried, with callers that are ones only through the code of libraries. It held up to
  21,442 functions, so that hardly any answer could be wrong, and was dropped. The list used is the narrow one.

Before this, a first round asked four other audit questions ([`locks`](agents/locks.txt), [`slow-under-lock`](agents/slow-under-lock.txt),
[`writes-after-call`](agents/writes-after-call.txt), [`tables-by-driver`](agents/tables-by-driver.txt)). It was stopped partway,
because the agents put the questions to the graph in ways its documentation advises against; the recipes, the hints after an
answer and the search of the schema came out of it. Its answers were not judged against a key, so it says nothing about who
found more. Of the two questions that Opus finished on both sides, one cost more with the graph (1.90 against 1.74 dollars) and
one less (1.46 against 2.02). A question asked before it, which `DELETE` statements one API method of memos can run, is one that a text
search answers: both sides named 15 places for the 15 expected, and the graph cost more (0.78 against 0.57 dollars, 75 against
27 seconds).

## 4. A rule

A graph is also for checks that must say the same thing each time. [`audits/lock-release.graphql`](audits/lock-release.graphql)
asks of every lock whether it is released on every path. It is asked of coredns, then of the copy with ten releases removed, and
the verdicts are compared.
