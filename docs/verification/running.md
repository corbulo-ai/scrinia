# Running the program

The program is called `regulus`. It reads one indexed version of a repository, finds the locations of the rules, runs their models, and prints a result for each location.

## What you need

| Needed | For | How the program finds it |
|---|---|---|
| An index of the repository | everything but `rules` and `rule` | `-store`, `-project`, `-repository`, `-generation` |
| Z3 (the tests run with 5.5.0) | `prove`, except `prove 5.4` | `-z3`, an absolute path |
| Java (21) and TLC's `tla2tools.jar` (2.19) | `prove 5.4`, and the built-in rules about waiting for a lock | `-tlc-java` and `-tlc-jar`, absolute paths |

The **index** is the code graph of one checkout in a local folder, the store. `scrinia index` makes it ([manual.md](../manual.md)). Each indexing run publishes a **generation**, a numbered version of the index. What Scrinia calls an index is named here by three flags:

| Flag | Value |
|---|---|
| `-store` | The folder `store` in Scrinia's data folder: `$SCRINIA_HOME/store`, and without that variable `$XDG_DATA_HOME/scrinia/store`, else `~/.local/share/scrinia/store` |
| `-project` | The `id` in the checkout's file in the folder `indexes` beside `store`, which is also the name of that file: `indexes/my-project-0123456789ab.json` |
| `-repository` | `main` |

The solvers are named by flags only. No environment variable and no search path is used, and there is no default.

To build the program:

```sh
go build -o regulus ./cmd/regulus
```

## The commands

| Command | Does | Needs an index | Needs a solver |
|---|---|---|---|
| `rules` | lists all rules | no | no |
| `rule <number>` | prints one rule file | no | no |
| `prove rule <number>` | runs one rule | yes | yes |
| `prove rules` | runs every rule file and prints a line for each | yes | yes |
| `prove '<document>'` | runs a rule that you write on the command line | yes | yes |
| `prove <target>` | runs the built-in rules for everything of one target | yes | yes |
| `prove 1.3`, `prove 5.4` | decides one of two numbered statements | yes | yes |
| `model <target or document>` | prints the models and runs none | yes | no |
| `map` | lists what there is to verify in the repository | yes | no |

Flags come before the command. The examples below use these two groups of flags instead of the full text:

```sh
INDEX="-store $HOME/.local/share/scrinia/store -project my-project-0123456789ab -repository main -claim 8589934592 -width 4"
SOLVER="-z3 /path/to/z3 -z3-time 10s -z3-memory 1073741824 -place-time 2m"
```

In `bash`, `$INDEX` is split into words as the examples expect. In `zsh`, write `${=INDEX}`.

### List the rules

```sh
regulus rules
regulus rule 135
```

`rules` prints a line for each rule: the number, how it is answered (`proof` for a solver, `graph` for the graph only, `built in` for one without a file, with the command that runs it), its category in brackets, and the text.

```text
59 built in (prove function) [The rest of the code]: Nothing is divided by zero.
135 proof [State]: All statements meant for a transaction run inside it, none beside it.
```

There are 273 such lines, ten of them of built-in rules. `rule` prints the file as it is, and refuses a built-in rule, which has none. With `-json`, `rule` gives an object with `rule`, `text`, `kind` and `document`.

### Prove one rule

```sh
regulus $INDEX $SOLVER prove rule 135
```

It prints the rule, the number of locations, each result as soon as it is decided, and the counts at the end. [results.md](results.md#read-a-result-line-by-line) explains the output.

If the rule is answered by the graph only, the second line says `this rule is answered by the graph, and no model is run`, and the rows of the query follow. The solver flags are required all the same.

Rule files that name functions of one repository find nothing elsewhere. Print the file first and read its `# names:` line ([rules.md](rules.md#adapting-a-rule-to-a-repository)).

### Prove all rules

```sh
regulus $INDEX $SOLVER prove rules
```

The rules run one after the other. Each has one line, printed when it is done, and a sum follows. This is the form of the output, from the program's tests:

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
regulus $INDEX $SOLVER prove '{ takes: ops(effect: [LockAcquire]) {
  total complete rows(first: 100) { id place
    must_release: then(effect: [LockRelease], claim: EveryPath, same: Subject) { result witness } } } }'
```

The document is what a rule file holds below its header. This is how to try a new rule, or one with your repository's names. A document that is not valid, or a condition that names only functions the repository does not have, ends the run with exit status 1 and the message of the graph.

### Prove a target

```sh
regulus $INDEX $SOLVER prove function
regulus $INDEX $SOLVER prove function m.within
```

A **target** is a class of things that rules are about; the [catalog](catalog.md#targets) lists the names. This runs the built-in rules on everything of that target, or on one thing by its name or location. It is the way to run a built-in rule, such as "Nothing is divided by zero", without a rule file.

### Prove one of the two numbered statements

```sh
regulus $INDEX -z3 /path/to/z3 -z3-time 10s -z3-memory 1073741824 prove 1.3
regulus $INDEX -tlc-java /path/to/java -tlc-jar /path/to/tla2tools.jar \
  -tlc-time 2m -tlc-memory 1073741824 -tlc-states 1000000 prove 5.4
```

`1.3` is "No division by zero." `5.4` is "Locks are taken in one order everywhere." Each prints a table of counts and then a line for each location: Safe, Broken, or `Gap`, which stands for "not decided". `1.3` takes no `-place-time`, and `5.4` takes no `-z3` flags.

### Print models

```sh
regulus $INDEX model function m.within
```

It prints what the solver would get: the condition, the states, each function with its steps and branches, and what is not known. Use it to find out why a result is what it is. For a condition in a document, the locations that the graph settles by itself have no model.

### List what there is to verify

```sh
regulus $INDEX map
regulus $INDEX map lock
```

`map` lists, for each target, what is asked of it and what the repository has of it. It gives no result. `map <target>` shows one target, and `map <target> <name or location>` one thing with what the graph knows about it.

## The flags

**The index and the run**

| Flag | Meaning | Example |
|---|---|---|
| `-store` | The folder of the store, an absolute path. Required | `-store /path/to/store` |
| `-project` | The project in the store. Required | `-project my-project-0123456789ab` |
| `-repository` | The repository in the project. Required | `-repository main` |
| `-generation` | Which generation to read. Without it, the latest | `-generation 12` |
| `-claim` | How much memory the run may take, in bytes, with the index and the solvers. Required | `-claim 8589934592` |
| `-width` | How many processors it may use. Required | `-width 4` |
| `-json` | Prints JSON, one object after another | `-json` |
| `-cpuprofile` | Writes a CPU profile to this file | `-cpuprofile cpu.out` |
| `-memprofile` | Writes memory profiles to files that begin with this name | `-memprofile mem.out` |
| `-memprofile-every` | How often it does. 30 seconds if not given | `-memprofile-every 1m` |

**Z3**, all required with `prove`, except with `prove 5.4`

| Flag | Meaning | Example |
|---|---|---|
| `-z3` | The program, an absolute path | `-z3 /path/to/z3` |
| `-z3-time` | The most time for one question | `-z3-time 10s` |
| `-z3-memory` | The most memory for one question, in bytes, out of `-claim` | `-z3-memory 1073741824` |
| `-place-time` | The most time for one location, with reading its code from the graph. Required with everything but `1.3` and `5.4` | `-place-time 2m` |

**TLC**, all or none. Required with `prove 5.4`. With the other forms of `prove`, except `1.3`, they add the question whether waiting for a lock ends

| Flag | Meaning | Example |
|---|---|---|
| `-tlc-java` | The Java program, an absolute path | `-tlc-java /path/to/java` |
| `-tlc-jar` | TLC, an absolute path | `-tlc-jar /path/to/tla2tools.jar` |
| `-tlc-time` | The most time for one group of locks | `-tlc-time 2m` |
| `-tlc-memory` | The most memory for one TLC process, in bytes, out of `-claim`. More than 512 MiB | `-tlc-memory 1073741824` |
| `-tlc-states` | The most states it looks at for one case | `-tlc-states 1000000` |

Without the TLC flags, the output says how many of these questions were left out: `not run: 1 checks that say "waits"`.

A flag that does not fit the command is refused before anything is loaded.

## Exit status

| Status | Meaning |
|---|---|
| 0 | The command was answered |
| 1 | A fault: the program, the graph or a solver failed. Also an invalid document, a location whose model could not be made because of an error, and `prove rules` when at least one rule failed, which here is [always](#what-needs-the-table-of-call-roles) |
| 2 | Refused: a wrong command or flag, or a rule number that has no file |
| 3 | The index cannot be read as asked. It is stale or was written in another format, and has to be made again |

**A Broken does not change the status.** A run that finds Broken locations ends with 0. To act on results in a script, read the output of `-json`.

Results go to standard output. Progress goes to standard error, in lines that begin with `event`: what was read, how long each location took, and how much of that was the solver.

## Time and memory

**Time.** A rule on a small project takes about 5 seconds. This is an estimate from one partial run, not a measurement. The time grows with the number of locations and with how much code each one leads to. Some rule files record slow cases in `# limits:`, such as modules of blockchain frameworks where most locations did not finish within 20 seconds.

`-place-time` bounds the slow locations. When it is over, the location is Not finished and the run goes on. In the worst case a run takes the number of locations times `-place-time`, divided by how many run at once.

**Memory.** `-claim` has to hold the loaded index and the solvers beside it. The program works on as many locations at once as `-width` and the remaining memory allow, and says on standard error how many that is and why. If not even one question fits, it refuses with exit status 2 and names both numbers. Then raise `-claim` or lower `-z3-memory`.

A location that needs more than its share is asked again at the end, alone, with the full `-z3-memory`.

## What needs the table of call roles

A graph can be read with a table that says what the calls of libraries are to security: which take a request apart, which run a text as a command, which compare a signature. Scrinia has no such table, so the graph refuses a query that uses it (`this reader has no table of call roles`). Nothing is left out silently:

| Part | What happens |
|---|---|
| Rules 9, 16, 24, 28, 40, 61, 62, 65, 67, 74, 82, 88, 89, 94 and 228 | They are refused. `prove rule` of one of them ends with exit status 1, and `prove rules` counts them as failed, so **`prove rules` always ends with exit status 1** |
| The built-in rule 63, and that text from outside does not become a command or a query | It is not asked |
| The targets `check`, `signature`, `secret`, `built-text` and `text-test` | `map` shows of them only what is found without the table, and says that candidates may be missing |

To run such a rule, replace `callRole:` in its document with `callee:` and the names of the functions, and [run the document](#prove-a-document).

## Environment variables

The program reads none. Its tests find the solvers by variables of their own, and are skipped without them: `CORBULO_Z3` for Z3, `CORBULO_TLC_JAVA` and `CORBULO_TLC_JAR` for TLC.
