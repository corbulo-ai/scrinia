# Contributing

Bug reports are the most useful contribution. Give the smallest program that shows it, the question, the answer, and the
answer you expected. An answer that is wrong while it says `complete: true` is the most serious kind.

## Changing the code

```console
$ make          # build
$ make test
$ make check    # what CI runs
```

- A fix comes with a test that fails without it.
- A fixture states the true answer of a small program, worked out by reading it. It never records what the program printed.
- What the graph does not know is a gap. It is not left out and not guessed.
- Rules for a library go into `internal/catalog/<library>` with the source they were read from.
- The rules between packages are tests: `internal/conformance`.

Contributions are accepted under the licence of the project ([LICENSE.md](LICENSE.md)).
