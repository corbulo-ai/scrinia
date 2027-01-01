# Manual

## Install

Scrinia runs on Linux and on Macs with Apple silicon. Windows is not supported.

Each [release](https://github.com/corbulo-ai/scrinia/releases) has the program ready to run: `scrinia-linux-amd64.tar.gz`,
`scrinia-linux-arm64.tar.gz` and `scrinia-macos-arm64.tar.gz`, with their SHA-256 in `checksums.txt`. Unpack it and put
`scrinia` on your `PATH`. On Linux it needs glibc 2.34 or later (Ubuntu 22.04, Debian 12, RHEL 9).

To build it, Go 1.25 or later and a C compiler are needed; on a Mac, `xcode-select --install` installs the compiler.

```console
$ go install github.com/corbulo-ai/scrinia/cmd/scrinia@latest
```

From a checkout, `make install` does the same and `make` builds `./scrinia`.

`scrinia doctor` lists the languages that can be read on this machine and what the others need
([languages.md](languages.md)).

## Index

```console
$ scrinia index                          # the current directory
$ scrinia index path/to/checkout
$ scrinia index -as shop api web         # several checkouts as one graph
```

The files git lists are read, untracked ones included and ignored ones not. Outside git, every file is. The checkout is
not changed, and its code is never run or built.

Nothing a checkout holds can name a program or an option for the ones Scrinia starts. That has a few effects:

- Of the repository's own git settings only those that say how its files are written are followed. Its filters, monitors
  and hooks are not run, nor are your filters. Of your own git settings, those that depend on the directory
  (`includeIf "gitdir:…"`) are not followed.
- An answer's commit ends in `-changed` where the checkout holds what no commit does. A file with a git filter, such as one
  of Git LFS, does not count when its content differs: only the filter could tell.
- The programs are started outside the checkout. With a version manager (asdf, pyenv, rbenv) that is the version set for
  you and not the one a file of the project sets; `-python`, `-java`, `-ruby` and `-clang` name another.
- A link that leads out of the checkout is not followed, and a C or C++ include of a file that is neither in the checkout
  nor in the compiler's directories is read as an empty file, which the answers say is absent.

The libraries the code imports are read too, so that what a call does inside a library is known: the sources of the versions
the lock files name are downloaded, checked against the hashes there, and read, never run ([Libraries](#libraries)).
`-offline` downloads nothing.

A second run does only the work whose input changed. The newest 3 graphs are kept (`-keep`).

| Flag | Meaning |
|---|---|
| `-memory 8G` | the most memory to use. Default: half of what is free |
| `-cpus 8` | processors to use. Default: all |
| `-name NAME` | the name to index under. Default: the directory's |
| `-as NAME` | index the checkouts given as one graph: calls between them are followed |
| `-keep N` | how many graphs to keep |
| `-python`, `-java`, `-ruby`, `-clang` | the program to read that language with. Default: found on `PATH` |
| `-offline` | send nothing to the network: only libraries fetched before are read |
| `-cpuprofile F` | write a CPU profile of the run to F, to see why it is slow (`go tool pprof`) |
| `-v` | print the whole report of the run |

A code file that can't be read is a gap in every list of functions, types and calls, with its name: a file that may not be
opened, a link that leads out of the checkout, a file in UTF-16, a Go file with bytes that are no text, a Rust file that no
target names, and the lines of a file that don't parse. What a rule leaves out is no gap, because it is no part of the
program: minified files, `node_modules`, Go's `testdata`, files in a language Scrinia doesn't read. Ask about such a place
(`functions(in: "testdata/")`) and the answer says that nothing there is read. `files { rows { path skip } }` gives the
reason for each file.

Files of a language whose program is missing are left out. The run says so and ends with status 3, and every later answer
repeats it.

## Libraries

Only versions a lock file states a hash for are fetched, and of those only the ones the code imports: Go modules, npm, Cargo,
Python and, from GitHub, GitLab and Bitbucket, git repositories. They are downloaded from the public package registries, as a package manager does:

| From | What is asked for |
|---|---|
| `proxy.golang.org`, or the first proxy of `GOPROXY` | the name and version of each Go module |
| `registry.npmjs.org`, `static.crates.io`, `pypi.org`, `files.pythonhosted.org`, the git hosts | the same for theirs |

Java libraries are not downloaded. Their class files are read from the folders in which Maven and Gradle keep what your builds
fetched, `~/.m2/repository` and `~/.gradle/caches/modules-2`, or from the folder that `-maven` names; nothing is written there. A
library that is in none of them is named in the run's `libraries.txt`: build the project once, and index again.

Your code never leaves the machine. A Go module `GONOPROXY` or `GOPRIVATE` names is asked of no one, and with `GOPROXY=off` or
`direct` no Go module is; nor is an npm package or crate whose lock file names another registry. Where a name must not leave the
machine and nothing says it is private, use `-offline`.

A library that could not be fetched leaves the calls into it open, as gaps
in the answers, and the run says how many there are and which file gives the reasons. The sources are kept in
`$SCRINIA_HOME/libraries`, may take a quarter of the free disk at most, and go when the checkout no longer uses them or
its index is removed.

The first run takes longer for it, mostly half as long again to four times; a library with very many functions that call each
other, such as a bundled editor, can take minutes. What was worked out is kept, and later runs do not repeat it.

## Ask

```console
$ scrinia ask '{ functions(calls: ["os.RemoveAll"]) { complete rows { name place } } }'
$ scrinia ask -f question.graphql
$ scrinia ask -in shop-api -json '{ overview { functions } }'
```

A question is a GraphQL document. Several may be given; the graph is loaded once for all of them. [graphql.md](graphql.md)
shows how to write one.

| Flag | Meaning |
|---|---|
| `-in NAME` | the checkout: its name or a path in it. Default: the current directory |
| `-graph N` | an older graph, by its number |
| `-json` | the answer as JSON. The default form is text, made to be read |
| `-code` | the answer as code: the lines it names, each with its facts |
| `-budget N` | with `-code`: the most bytes to print. What was cut is named |
| `-session DIR` | keep answer ids in a directory, so that a later command can use them in `within` |
| `-cpuprofile FILE` | `ask` only: writes a CPU profile of answering, for the question why it is slow |
| `-limit 30s` | the most time a document may take. A list then has the rows that were ready, is not complete, and its error says after which row the rest begins. Any other field not answered by then is null, with an error. Of several lists in a document none takes the time of all |
| `-layer FILE` | which calls of the project are a layer over its store, so that its tables are known ([an example](graphql.md#stored-data)) |
| `-memory`, `-cpus` | as for `index` |
| `-v` | say how long loading and answering took |

With `-json`, languages that were left out are listed under `extensions.unread`.

After an answer come hints: what to change in the document to be told more, such as a page that shows 20 of 164 rows, or a lock
question that takes the release of any lock for the release of this one. They are about the question, never about the code. In
text they are lines that begin with `hint:`, with `-json` they are under `extensions.hints`. `-no-hints` leaves them out.

### Keep a graph in memory

```console
$ scrinia serve shop-api
```

Loading a graph takes longer than asking it. While `scrinia serve` runs, `ask`, `code` and `overview` get their answers from the
graph it holds: the same answers, without the load. Without names it loads each graph when it is first asked about. After
`scrinia index`, the next question is answered from the new graph. `-memory` and `-cpus` are then the server's, and those of a
question are not used. It listens on a file in the home directory that only you can open, not on the network. Ctrl-C stops it,
and the commands load for themselves again.

## Code packages

`scrinia code` shows a line or a function as code, with what the graph knows beside each line: the conditions on the way to
it, its callers and what they pass, where its values come from, whether an entry point reaches it.

```console
$ scrinia code store/store.go:31
$ scrinia code store.Remove
```

A file that changed since it was indexed is named and not shown, because its lines may no longer be the ones the graph means.

## The other commands

| Command | Does |
|---|---|
| `scrinia serve [NAME…]` | keeps graphs in memory, so that questions are answered without loading them |
| `scrinia overview` | what is in the repository, at a glance |
| `scrinia recipes [words…]` | lists the questions there is a tested document for, or prints the one nearest to the words |
| `scrinia schema [type…]` | prints the GraphQL schema, or only the types named |
| `scrinia schema -search WORDS` | finds types, fields, arguments and values whose name or description has all of the words |
| `scrinia list` | lists what is indexed |
| `scrinia remove NAME` | deletes the index of a checkout |
| `scrinia doctor` | says which languages can be read here |
| `scrinia version` | prints the version |

## Where files are kept

In `$SCRINIA_HOME`; without it `$XDG_DATA_HOME/scrinia`, else `~/.local/share/scrinia`. The graphs hold names, literals
and positions from your code: protect the directory as you protect the source. Deleting it deletes every index.

A run's cache and its scratch files may each take a quarter of the free disk at most.

## Secrets

Values that settings files give to variables whose names say they are secret are withheld from answers: the key and its
place are shown, `withheld` is true. This covers settings files. A secret written into source code is a constant like any
other and is shown. `scrinia code` prints source lines as they are.

## Exit status

| Status | Meaning |
|---|---|
| 0 | done |
| 1 | a fault |
| 2 | the command line or a question is wrong; the message says how |
| 3 | `index`: a graph was made, but some files or functions could not be read |
| 5 | cancelled |

## Not in this version

- The sources of Java, Ruby, C and C++ libraries are not fetched. Calls into them are known by name and, for the libraries in
  [languages.md](languages.md), by rules about what they do; their other code is a gap.
- There is no server. `scrinia ask` answers on the command line; the Go package `gql` answers in a program.
