# Running the program

The program is called `regulus`. It reads one indexed version of a repository, finds the locations of the rules, runs their models, and prints a result for each location.

## What you need

| Needed | For | How the program finds it |
|---|---|---|
| An index of the repository | everything but `rules` and `rule` | the current folder, or `-in` |
| Z3 (the tests run with 5.5.0) | `prove`, except `prove 5.4` | `-z3`, an absolute path |
| Java (21) and TLC's `tla2tools.jar` (2.19) | `prove 5.4`, and the built-in rules about waiting for a lock | `-tlc-java` and `-tlc-jar`, absolute paths |

The **index** is the code graph of one checkout. `scrinia index` makes it ([manual.md](../manual.md)), and `regulus` finds it by the folder it is run in:

```sh
cd your/repository
scrinia index
regulus map
```

From another folder, name the checkout with `-in`: a path in it, or the name that `scrinia list` shows. Each indexing run publishes a **generation**, a numbered version of the index. The latest is read unless `-generation` says otherwise.

The solvers are named by flags only. No environment variable and no search path is used, and there is no default.

To build the program:

```sh
go build -o regulus ./cmd/regulus
```

## The commands

| Command | Does | Needs an index | Needs a solver |
|---|---|---|---|
| `rules` | lists all rules; with `-ready` those that run as they are | no | no |
| `rule <number>` | prints one rule file, with `-name` with your names in it | no | no |
| `prove rule <number>` | runs one rule | yes | yes |
| `prove rules` | runs every rule file that runs as it is, and prints a line for each | yes | yes |
| `prove '<document>'` | runs a rule that you write on the command line | yes | yes |
| `prove <target>` | runs the built-in rules for everything of one target | yes | yes |
| `prove 1.3`, `prove 5.4` | decides one of two numbered statements | yes | yes |
| `model <target or document>`, `model rule <number>` | prints the models and runs none | yes | no |
| `map` | lists what there is to verify in the repository | yes | no |

Flags come before the command. The examples below use this group of flags instead of the full text:

```sh
SOLVER="-z3 /path/to/z3 -z3-time 10s -z3-memory 1073741824 -place-time 2m"
```

In `bash`, `$SOLVER` is split into words as the examples expect. In `zsh`, write `${=SOLVER}`.

### List the rules

```sh
regulus rules
regulus rule 135
```

`rules` prints a line for each rule: the number, how it is answered (`proof` for a solver, `graph` for the graph only, `built in` for one without a file, with the command that runs it), its category in brackets, and the text.

```text
59 built in (prove function) [The rest of the code]: Nothing is divided by zero.
135 proof [State]: All statements meant for a transaction run inside it, none beside it.
136 proof, needs names [State]: A cached value, or one computed from others, is renewed or dropped whenever its source changes.
```

`needs names`: the file has names of an example, and yours go in with `-name`. `needs call roles`: see [below](#what-needs-the-table-of-call-roles). `regulus -ready rules` lists the others.

There are 274 such lines, ten of them of built-in rules. `rule` prints the file as it is, and refuses a built-in rule, which has none. With `-json`, `rule` gives an object with `rule`, `text`, `kind` and `document`.

### Prove one rule

```sh
regulus $SOLVER prove rule 135
```

It prints the rule, the number of locations, each result as soon as it is decided, and the counts at the end. [results.md](results.md#read-a-result-line-by-line) explains the output.

If the rule is answered by the graph only, the second line says `this rule is answered by the graph, and no model is run`, and the rows of the query follow. The solver flags are required all the same.

A rule whose names are of an example says so in its second line, with the names that you can replace by `-name 'OLD=NEW'` ([rules.md](rules.md#adapting-a-rule-to-a-repository)). As it is, it finds nothing in your repository.

### Prove all rules

```sh
regulus $SOLVER prove rules
```

The rules run one after the other, and each line ends with the time that its rule took. Rules that need names of the repository or the table of call roles are not run: the sum counts them. A line is printed when its rule is done. This is the form of the output, from the program's tests:

```text
1 proof: 1 Safe, 2 Safe if, 0 Broken, 0 Not finished, 1 not checked, there may be more of calls and ways
2 proof: failed: no such name
3 proof: no locations
4 graph: 7 rows
5 graph: no rows
6 proof: 0 Safe, 0 Safe if, 0 Broken, 0 Not finished, 1 not checked
6 rules: 2 gave at least one result, 2 had no locations, 1 failed, 1 had locations of which none was checked
```

| Part of a line | Meaning |
|---|---|
| `there may be more of …` | These lists of the rule may have more locations than were looked at |
| `not checked` | Locations whose condition could not be asked |
| `failed: …` | The rule could not run. The others go on |
| `7 rows` | For a graph rule, how many rows there are to read |

The lines have no locations in them. To see those, run the rule alone. Results of the built-in rules are not counted here.

### Prove a document

```sh
regulus $SOLVER prove '{ takes: ops(effect: [LockAcquire]) {
  total complete rows(first: 100) { id place
    must_release: then(effect: [LockRelease], claim: EveryPath, same: Subject) { result witness } } } }'
```

The document is what a rule file holds below its header. This is how to try a new rule, or one with your repository's names. A document that is not valid, a language or directory the repository does not have, or a condition that names only functions the repository does not have, ends the run with exit status 1 and the message of the graph.

### Prove a target

```sh
regulus $SOLVER prove function
regulus $SOLVER prove function m.within
```

A **target** is a class of things that rules are about; the [catalog](catalog.md#targets) lists the names. This runs the built-in rules on everything of that target, or on one thing by its name or location. It is the way to run a built-in rule, such as "Nothing is divided by zero", without a rule file.

### Prove one of the two numbered statements

```sh
regulus -z3 /path/to/z3 -z3-time 10s -z3-memory 1073741824 prove 1.3
regulus -tlc-java /path/to/java -tlc-jar /path/to/tla2tools.jar \
  -tlc-time 2m -tlc-memory 1073741824 -tlc-states 1000000 prove 5.4
```

`1.3` is "No division by zero." `5.4` is "Locks are taken in one order everywhere." Each prints a table of counts and then a line for each location: Safe, Broken, or `Gap`, which stands for "not decided". `1.3` takes no `-place-time`, and `5.4` takes no `-z3` flags.

### Print models

```sh
regulus model function m.within
```

It prints what the solver would get: the condition, the states, each function with its steps and branches, and what is not known. Use it to find out why a result is what it is. For a condition in a document, the locations that the graph settles by itself have no model.

Each model is printed when it is made, so the order may be another one in the next run; `-json` prints all of them at the end, in the order of their rows. A lock that much of a program waits for has a model of thousands of functions, which takes minutes. With `-place-time 5m` a row that needs more time is left out, and the others go on. Each row left out is named at the end as `not finished`, also when you stop the run with Ctrl-C.

### List what there is to verify

```sh
regulus map
regulus map lock
```

`map` lists, for each target, what is asked of it and what the repository has of it. It gives no result. `map <target>` shows one target, and `map <target> <name or location>` one thing with what the graph knows about it.

**What to read first.** The whole map ends with ten places over all targets. Each has a line that says why it is there, the rules to ask of it, and the next command to type:

```text
1. shop/orders.Service.Refund  orders/refund.go:46
   What a chain runs: message, query, block hook, start, upgrade
   why: a message or transaction comes in here; it touches money (Bank.SendCoins, 1 call further), changes what is stored (KVStore.Set, 2 calls further)
   ask: Users reach only what belongs to them (their account, tenant, company or room). (rule 3)
   next: regulus map chain-entry orders/refund.go:46
```

The places of each target stand in an order of its own, which is said above them, such as those first that have the most ways through them. `why here` says of each what speaks for reading it early. For the ten first places three things count:

| Counts | More | Less |
|---|---|---|
| Who can reach it | a request from outside, a remote call, a transaction, a peer on a connection, every block | a command, a vote, the start of the program |
| How little stands between | the entry is the place itself, no tests on the way | many calls and tests |
| What falls with it, at most three calls further | it touches money or rights, has a written panic that nobody catches, starts another program | it gives out or changes what is stored; least, it changes what is kept in memory |

`-order reach` puts the places of each target in this order too, and `-order reach-ways` adds a point for a function that is of the tenth with the most ways through it. They are there to compare the orders: on bugs that were known, the order of the target itself had more of them at its top.

The order says what to read first. It does not say that something is wrong, nor how bad a mistake there would be. Who comes in, calls, tests, panics and writes are facts of the graph. Money, rights and secrets are recognised by words in the names of what is called or written, so a name can mislead: `MemoryLimiter.Refund` counts as money and is none, and a payment in a function called `finish` is one and does not count. A word with a second meaning, such as `refund` or `owner`, counts less.

"Tests" are all conditions above the call, `if err != nil` too, which in Go is most of them. They are counted and not judged. What a framework asks before the function runs (a middleware, a decorator, a modifier) is not counted, so "no tests above" does not mean that nobody asks. A panic by a wrong index or a missing object is not counted either, for it can come up nearly everywhere. What stands in a folder of tests or examples comes last.

There can be fewer than ten places. Where the graph finds nobody who comes in from outside, the map says so at the top: the order cannot tell then what outsiders reach. The points and the words are in `verification/kinds/reach.json`.

**While it runs.** Each target is printed as soon as it and those before it are read, so a run that is stopped has shown what was ready. A question for a target may take two minutes. One that needs more is named, with the command that asks this target alone; `-kind-time` gives another limit. With `-json` there is one object at the end, in which `first` has the ten places, `first` of each candidate the reason, and `notFinished` what took too long.

## The flags

**The index and the run**

| Flag | Meaning | Example |
|---|---|---|
| `-in` | The indexed checkout: a path in it, or its name. Without it, the one that the current folder is in | `-in ~/src/shop` |
| `-generation` | Which generation to read. Without it, the latest | `-generation 12` |
| `-memory` | How much memory the run may take, with the index and the solvers. Without it, half of what is free | `-memory 8G` |
| `-cpus` | How many processors it may use. Without it, all | `-cpus 4` |
| `-verbose` | Also says how the run gets on, on standard error | `-verbose` |
| `-kind-time` | With `map`: the most time for one question about a target. Two minutes if not given | `-kind-time 20m` |
| `-layer` | A file that says which calls of the project are a layer over its store ([an example](../graphql.md#stored-data)). The target `table` and the rules about tables then know its tables | `-layer layer.json` |
| `-order` | With `map`: another order of the places of a target, `reach` or `reach-ways` | `-order reach` |
| `-json` | Prints JSON, one object after another | `-json` |
| `-cpuprofile` | Writes a CPU profile to this file | `-cpuprofile cpu.out` |
| `-memprofile` | Writes memory profiles to files that begin with this name | `-memprofile mem.out` |
| `-memprofile-every` | How often it does. 30 seconds if not given | `-memprofile-every 1m` |

A graph in another store is named by three flags instead of `-in`: `-store` (an absolute path), `-project` and `-repository`. `-claim` and `-width` are `-memory` in bytes and `-cpus` under their older names.

**Rules**

| Flag | Meaning | Example |
|---|---|---|
| `-name` | With one rule: puts your names in the place of one of its names. May be given more than once | `-name 'LocationCache.Set=Cache.Set,Cache.Add'` |
| `-ready` | With `rules`: lists only those that run as they are | `-ready` |

**Z3**, all required with `prove`, except with `prove 5.4`

| Flag | Meaning | Example |
|---|---|---|
| `-z3` | The program, an absolute path | `-z3 /path/to/z3` |
| `-z3-time` | The most time for one question | `-z3-time 10s` |
| `-z3-memory` | The most memory for one question, in bytes, out of `-memory` | `-z3-memory 1073741824` |
| `-place-time` | The most time for one location, with reading its code from the graph. Required with everything but `1.3` and `5.4` | `-place-time 2m` |

**TLC**, all or none. Required with `prove 5.4`. With the other forms of `prove`, except `1.3`, they add the question whether waiting for a lock ends

| Flag | Meaning | Example |
|---|---|---|
| `-tlc-java` | The Java program, an absolute path | `-tlc-java /path/to/java` |
| `-tlc-jar` | TLC, an absolute path | `-tlc-jar /path/to/tla2tools.jar` |
| `-tlc-time` | The most processor time for one group of locks. By the clock it is five times as much, for a busy machine, and a run that the clock ends is made once more | `-tlc-time 2m` |
| `-tlc-memory` | The most memory for one TLC process, in bytes, out of `-memory`. More than 512 MiB | `-tlc-memory 1073741824` |
| `-tlc-states` | The most states it looks at for one case | `-tlc-states 1000000` |

Without the TLC flags, the output says how many of these questions were left out: `not run: 1 checks that say "waits"`.

A flag that does not fit the command is refused before anything is loaded.

## Exit status

| Status | Meaning |
|---|---|
| 0 | The command was answered |
| 1 | A fault: the program, the graph or a solver failed. Also an invalid document, a location whose model could not be made because of an error, and `prove rules` when at least one rule failed |
| 2 | Refused: a wrong command or flag, or a rule number that has no file |
| 3 | The index cannot be read as asked. It is stale or was written in another format, and has to be made again |

**A Broken does not change the status.** A run that finds Broken locations ends with 0. To act on results in a script, read the output of `-json`.

Results go to standard output. With `-verbose`, progress goes to standard error, in lines that begin with `event`: what was read, how long each location took, and how much of that was the solver.

## Time and memory

**Time.** A rule on a small project takes about 5 seconds. This is an estimate from one partial run, not a measurement. The time grows with the number of locations and with how much code each one leads to. Some rule files record slow cases in `# limits:`, such as modules of blockchain frameworks where most locations did not finish within 20 seconds.

`-place-time` bounds the slow locations. When it is over, the location is Not finished and the run goes on. In the worst case a run takes the number of locations times `-place-time`, divided by how many run at once.

**Memory.** `-memory` has to hold the loaded index and the solvers beside it. The program works on as many locations at once as `-cpus` and the remaining memory allow, and says how many that is and why with `-verbose`. If not even one question fits, it refuses with exit status 2 and names both numbers. Then raise `-memory` or lower `-z3-memory`.

A location that needs more than its share is asked again at the end, alone, with the full `-z3-memory`.

## What needs the table of call roles

A graph can be read with a table that says what the calls of libraries are to security: which take a request apart, which run a text as a command, which compare a signature. Scrinia has no such table, so the graph refuses a query that uses it (`this reader has no table of call roles`). Nothing is left out silently:

| Part | What happens |
|---|---|
| Rules 9, 16, 24, 28, 40, 61, 62, 65, 67, 74, 82, 88, 94 and 228 | They are refused. `prove rule` of one of them ends with exit status 1. `prove rules` does not run them and says how many they are |
| The built-in rule 63, and that text from outside does not become a command or a query | It is not asked |
| The targets `check`, `signature`, `secret`, `built-text` and `text-test` | `map` shows of them only what is found without the table, and says that candidates may be missing |

To run such a rule, replace `callRole:` in its document with `callee:` and the names of the functions, and [run the document](#prove-a-document).

## Environment variables

The program finds the indexes as `scrinia` does: in `$SCRINIA_HOME`, without that variable in `$XDG_DATA_HOME/scrinia`, else in `~/.local/share/scrinia`. Its tests find the solvers by variables of their own, and are skipped without them: `CORBULO_Z3` for Z3, `CORBULO_TLC_JAVA` and `CORBULO_TLC_JAR` for TLC.
