# Tree-sitter, changed

Copies of the Tree-sitter Go binding and of seven grammars. Each was changed because the released version could not parse code that real
repositories hold. They are ordinary packages of this module, so a build needs no `replace` line. Each folder keeps its licence, and
`UPSTREAM` where the parser was generated again.

| Folder | Upstream | What was changed |
|---|---|---|
| go-tree-sitter | github.com/tree-sitter/go-tree-sitter v0.25.0 | `PATCHES.md` |
| tree-sitter-go | github.com/tree-sitter/tree-sitter-go v0.25.0 | Go 1.26 `new(expr)` |
| tree-sitter-java | github.com/tree-sitter/tree-sitter-java v0.23.5 | annotations on a varargs type |
| tree-sitter-javascript | github.com/tree-sitter/tree-sitter-javascript v0.25.0 | a bare `&` in JSX text |
| tree-sitter-ruby | github.com/tree-sitter/tree-sitter-ruby v0.23.1 | Ruby 3 syntax; a lambda with a brace body |
| tree-sitter-rust | github.com/tree-sitter/tree-sitter-rust v0.24.2 | a trait object that begins with a lifetime; generic arguments after `::` in a type |
| tree-sitter-solidity | github.com/JoranHonig/tree-sitter-solidity v1.2.13 | member access, index access and slices bind tighter than every operator; the Go binding is ours |
| tree-sitter-typescript | github.com/tree-sitter/tree-sitter-typescript v0.23.2 | `using` and `await using`; `export type *`; a type member before a call signature on the next line; an import type as the element of an array; `(typeof type)[]` |

After a change to a `grammar.js`, generate `src/parser.c` with the tree-sitter CLI version in `UPSTREAM`. The fingerprints beside each
binding change with it, and everything parsed with the grammar is parsed again.
