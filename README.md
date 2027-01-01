# Scrinia

**Nothing lies hidden.**

Most code graphs record how code is connected: this function calls that one. Scrinia also records what the code does. You, or
your coding agent, can ask it:

- Is this lock released on every path, even after an error?
- What has to be true before this file is deleted, and is there a way around it?
- Which web request ends up changing this database column?
- Which network calls can wait forever?

It follows each question through functions, SQL, settings and deployment files, and answers with the exact lines.

![Claude Code asks Scrinia whether a stranger can delete a small shop's files, and finds the route without a check](docs/media/first-answer.gif)

## Try it

Scrinia runs on Linux and on Macs with Apple silicon. Windows is not supported. Download it:

```console
$ curl -fL https://github.com/corbulo-ai/scrinia/releases/latest/download/scrinia-linux-amd64.tar.gz | tar -xz
$ sudo mv scrinia-linux-amd64/scrinia /usr/local/bin/
```

On a Mac the name is `scrinia-macos-arm64`, on Linux with an ARM processor `scrinia-linux-arm64`. If you have
[Go](https://go.dev/dl/) 1.25 or later and a C compiler, you can build it instead:
`go install github.com/corbulo-ai/scrinia/cmd/scrinia@latest`.

Then index a repository and look around:

```console
$ cd your/repository
$ scrinia index
$ scrinia overview
```

To use it with a coding agent, add [this short prompt](docs/agents.md) to its instructions. Then ask in plain language.

`scrinia index` also downloads the public source of the libraries your code uses, for fuller answers. `-offline` does without.

## What it does for a coding agent

We gave Claude Code questions about four open source projects, such as "which functions does this change affect?". The answer is
a list, and it's easy to overlook some of it. We knew the right answers beforehand.

| Claude Opus, 15 runs each | Code only | With Scrinia |
|---|---|---|
| Functions found | 95% | **99%** |
| Functions overlooked | 41 | **5** |
| Total cost | $21.85 | **$12.30** |
| Questions with the same list in all three runs | 1 of 5 | **4 of 5** |

Sonnet with Scrinia did better than Opus without it, for a quarter of the cost. When a simple text search is enough, Scrinia
doesn't help. The [white paper](docs/paper/scrinia.md#7-experiments-with-coding-agents) has the details, and
[every run](bench/results/agents.tsv) is in this repository.

## What you can ask about a whole codebase

| Question | Asked of | Answer | Time |
|---|---|---|---|
| Which network calls can wait forever for an answer? | Prometheus | it finds five, one of them in its own command line tool | 1.3 s |
| What does deleting a note do to the database? | memos | 15 delete statements over five tables, five for each of its three databases | 2.1 s |
| Who may call each function that changes something? | OpenZeppelin Contracts | what is checked, for all 492 | 6.5 s |
| Which locks are released on every path? | CoreDNS | 136 of 164, and the other 28 to look at | 0.9 s |

The same question on the same code gives the same answer every time, so it can also run in CI.

Across 21 open source projects with 18.6 million lines of code, a typical question about a whole codebase takes 0.14 seconds.
Grafana, with 3.8 million lines, is indexed in ten minutes. ([All measurements](docs/paper/scrinia.md#9-how-fast-it-is).)

## Examples

The examples are from [`examples/`](examples), a small Go service and its browser client. To try them, copy both out of this
repository and make each a git repository of its own, because Scrinia indexes the whole repository a folder is in:

```console
$ cp -R examples/shop-api examples/shop-web /tmp && cd /tmp
$ for shop in shop-api shop-web; do git -C $shop init -q && git -C $shop add . ; done
$ cd shop-api && scrinia index
```

**Which ways lead to a deletion, and what stands in front of each?**

```console
$ scrinia ask '{ functions(calls: ["store.Remove"]) { complete rows { name routes { rows { method path } } guards { complete rows { place kind } } } } }'
functions(calls: ["store.Remove"]) → a1 · 2 · complete
  a1.1  example.com/shop-api.server.deleteFile  main.go:46
    routes → a2 · 1 · complete
      a2.1  Delete /files/{name}  → example.com/shop-api.requireAdmin.func1 main.go:59  (registered at main.go:26)
    guards → a3 · 1 · complete
      and must be false: if r.Header.Get("X-Token") != os.Getenv("ADMIN_TOKEN") (main.go:60)
  a1.2  example.com/shop-api.server.cleanup  main.go:52
    routes → a4 · 1 · complete
      a4.1  Post /cleanup/{name}  → example.com/shop-api.server.cleanup main.go:52  (registered at main.go:27)
    guards → a5 · 0 · complete
```

One route is behind the admin check, the other is not. The check is in another function, wrapped around the handler.

**Which request changes this column, and what may it hold?**

```console
$ scrinia ask '{ storeFields(named: ["orders.status"]) { rows { type default allowed writers { complete rows { place owner { routes { rows { method path } } } } } } } }'
storeFields(named: ["orders.status"]) → a1 · 1 · complete
  a1.1
    type: text  default: new  allowed: cancelled, new, paid
    writers → a2 · 1 · complete
      a2.1  store/store.go:25  Call    | _, err := o.db.ExecContext(ctx, "UPDATE orders SET status = 'cancelled' WHERE id = $1", id)
        owner: example.com/shop-api/store.Orders.Cancel  store/store.go:24
          routes → a3 · 1 · complete
            a3.1  Post /orders/{id}/cancel  → example.com/shop-api.server.cancelOrder main.go:40  (registered at main.go:25)
```

**Which handler does this browser call reach?** Index both repositories as one graph, from the folder that holds them:

```console
$ scrinia index -as shop shop-api shop-web
$ scrinia ask -in shop '{ ops(callee: ["fetch"]) { complete rows { place invokes { complete rows { name place } } } } }'
ops(callee: ["fetch"]) → a1 · 2 · complete
  a1.1  shop-web/src/orders.ts:2  Call    | const response = await fetch(`http://localhost:8080/orders/${id}`);
    invokes → a2 · 1 · complete
      a2.1  example.com/shop-api.server.getOrder  shop-api/main.go:31
  a1.2  shop-web/src/orders.ts:7  Call    | const response = await fetch(`http://localhost:8080/orders/${id}/cancel`, { method: "POST" });
    invokes → a3 · 1 · complete
      a3.1  example.com/shop-api.server.cancelOrder  shop-api/main.go:40
```

## What is in the graph

- **Code**: functions, calls (through interfaces, callbacks and closures too), types, fields, constants, loops, tests.
- **Values**: where an argument comes from and where a result goes, across functions.
- **Conditions**: what must be true for a line to run, in its function and in its callers.
- **Entry points**: routes, jobs, consumers, commands, main functions.
- **Stored data**: tables and columns from migrations, and the calls that read and write them.
- **Behaviour**: locks and channels with their operations, effects (files, network, database), possible panics.
- **Configuration**: Dockerfiles, compose files, Kubernetes manifests, CI workflows, make targets, environment files,
  and the code each setting ends in.

Go, TypeScript, JavaScript, Python, Java, Ruby, Rust, C, C++ and Solidity are read. Some need a program on the machine
(a JDK for Java, for example): `scrinia doctor` says which.

## It tells you where its knowledge ends

Some things can't be known from code alone: a program may choose what to run from user input, or call a library whose source
isn't there. Every list in an answer has `complete`. When it is `false`, `gaps` names the place where the trail stops, the
reason, and what to read. So "nothing calls this" and "I can't see everything that might call this" are different answers. The
[known limits](docs/languages.md#known-limits) name the cases where this doesn't work yet.

Scrinia gives facts, and leaves the judgment to you or your agent.

## For agents

`scrinia recipes <words>` finds a tested question, for example `scrinia recipes lock released`. Put your own names in it and ask
it with `scrinia ask`. On a large repository, run `scrinia serve` beside the agent: it keeps the graph in memory, so that each
question starts at once. [docs/agents.md](docs/agents.md) has the prompt to paste and what works well.

## Regulus: what there is to verify

Regulus is a second program that works on Scrinia's graph. `regulus map` lists the places in a codebase where one of 274 rules
should be checked, such as "a total equals the sum of its parts". `regulus model` collects every operation on a piece of data,
each with its line, as the start of a formal proof. [How to run it](docs/verification/running.md).

```console
$ cd your/repository
$ scrinia index
$ regulus map
```

## Documentation

- [Manual](docs/manual.md): every command, where files are kept, memory, exit codes.
- [Asking questions](docs/graphql.md): how a question is built, with examples.
- [For agents](docs/agents.md)
- [Languages and frameworks](docs/languages.md): what is read, what it needs, known limits.
- [How it works](docs/architecture.md)
- [Regulus](docs/verification/README.md): rules, models and results.
- [Benchmarks](bench/README.md) and the [paper](docs/paper/scrinia.md)

## The name

*Scrinia* were the record offices of the Roman imperial chancery.

## Licence

Source available under the [Functional Source License](LICENSE.md) (FSL-1.1-ALv2). Use it for anything except offering a
competing product or service, inside a company and commercially included. Each version becomes Apache 2.0 two years after
its release. Bundled third-party code keeps its own licences: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
