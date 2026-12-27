# Third-party notices

Scrinia contains or is built from the work of others. Their licences apply to their parts.

## Source code in this repository

| Where | What | Licence |
|---|---|---|
| `internal/third_party/go-tree-sitter` | [go-tree-sitter](https://github.com/tree-sitter/go-tree-sitter) and the Tree-sitter runtime, changed | MIT; `src/unicode` under the Unicode licence |
| `internal/third_party/tree-sitter-{go,java,javascript,ruby,rust,typescript}` | the [Tree-sitter](https://github.com/tree-sitter) grammars, changed | MIT |
| `internal/third_party/tree-sitter-solidity` | [tree-sitter-solidity](https://github.com/JoranHonig/tree-sitter-solidity), changed | MIT |
| `internal/heldfixture/libs` | declarations (names, types and signatures, no function bodies) of public Go modules and Rust crates, used by the tests alone | each module's own licence, named by its path and version |

Each folder under `internal/third_party` holds its licence text. `internal/third_party/README.md` says what was changed.

## Declarations built into the program

To type a call into a library whose source is not at hand, the program carries declarations made from published packages: names, types
and signatures, no function bodies. The packages, with versions and the hashes of the files read, are listed in:

- `internal/lang/typescript/stubs/stubs.list`: npm packages (MIT, Apache-2.0, or MPL-2.0 or Apache-2.0)
- `internal/lang/typescript/stdlib/std.list`: TypeScript's own library files (Apache-2.0) and `@types/node` (MIT)
- `internal/lang/rust/shapes/std.list` and `stubs.list`: Rust's standard library (MIT or Apache-2.0) and crates from crates.io
- `internal/lang/solidity/stubs/stubs.list`: Solidity packages (MIT, or Apache-2.0 or MIT)
- `internal/lang/golang/stdlib`: Go's standard library (BSD-3-Clause)

Solidity packages under the GPL, the AGPL or the BUSL are not among them.

## Go modules

`go.mod` lists the modules the program is built with; `go mod download` fetches each with its licence.
