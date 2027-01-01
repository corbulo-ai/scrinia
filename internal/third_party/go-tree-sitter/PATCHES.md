# Local binding patch

This directory is `github.com/tree-sitter/go-tree-sitter` v0.25.0. The upstream code changes are `Parser.Parse` in
`parser.go` and the matching `ts_parser_parse_string_encoding` lifetime fix in
`src/parser.c`, and the additions in the sections after this one.

Upstream `Parse` passes every remaining source suffix to `ParseWithOptions`.
Its UTF-8 callback allocates a C string for every read and retains all those
strings until parsing ends. The local method instead calls Tree-sitter's
synchronous `ts_parser_parse_string` with the original pinned byte slice and
an explicit length. The C parser clears its lexer input/chunk on every return,
including cancellation, before the Go call releases its source pin. This
preserves embedded NULs and removes cumulative input copies; it
does not bound the syntax tree or the source buffer owned by the caller.


## Measured parse (`measured.go`, `allocator.c`, `allocator.h`, `allocator.go`)

`ParseMeasured(language, text, cancel)` creates a parser, binds the language,
parses with the patched `ts_parser_parse_string` and deletes the parser, all
inside one C call (`ts_go_parse_measured`), and returns the tree with the C
heap that call used: `Retained` (net usable bytes still held at return, which
is exactly the tree, since the parser is created and deleted in the window) and
`Peak` (the high-water mark). `Tree.CloseMeasured` deletes a tree the same way
and returns the bytes the deletion freed. The counter is `_Thread_local` in the
`c_*_fn` allocator wrappers: every allocation of a measured call happens on the
calling OS thread inside that call, so concurrent parses on other threads never
enter another's count. Sizes are `malloc_usable_size` (`malloc_size` on macOS,
`_msize` on Windows), read on allocation and on free, so a block counts the same
both ways; they are only known for the C library allocator, so `SetAllocator`
with custom functions makes the measured calls return `ErrCustomAllocator`.
Allocations a grammar's external scanner makes with plain `malloc` (a grammar
built without `TREE_SITTER_REUSE_ALLOCATOR`) are not counted; the tree itself is
entirely runtime memory. `cancel` is installed as the parser's cancellation
flag. `ParseMeasuredFrom(language, text, from, cancel)` is the same parse
reading text from byte `from` on (one included range `[from, len(text))`): a
part of a text parsed alone at its own offsets, blank before it, costs the
part's length instead of the text's, and gives the same nodes at the same byte
offsets. `LanguageFunc` names a binding's `func() unsafe.Pointer` so code that
does not import `unsafe` can pass one. Uses outside a measured call are
unchanged apart from one thread-local test per allocation. macOS's
`malloc/malloc.h` needs types its headers leave out under `_POSIX_C_SOURCE`:
`measured.go` adds `-D_DARWIN_C_SOURCE` there.

While the C library's allocator is installed (`SetAllocator` with no functions,
the default) the `c_*_fn` wrappers call it directly. Upstream calls the Go
functions that call it, so that each allocation enters Go and leaves it again:
more than half the time of a parse and nearly all of a tree's deletion.
`internal/translate/treesitter`'s `TestParseStaysInC` counts the calls.

## Public node kinds (`public_symbol.go`)

`Language.PublicNodeKindId` exposes `ts_language_public_symbol`: the id that
nodes of an aliased or duplicated kind report, which is not always the lowest
id of that name.

## Runtime fingerprint (`runtime_fingerprint.go`)

`RuntimeFingerprint()` is the SHA-256 of this module's sources (definition in
the file). `internal/translate/treesitter`'s `TestRuntimeFingerprint`
recomputes it from the files and fails with the new value when any of them
changes; write that value into the file.

## Node values (`values.go`)

`TreeCursor.CurrentNode`, `Node.ChildValue`, `Node.NamedChildValue` and
`Node.ChildByFieldIdValue` return nodes by value. The upstream accessors return
`*Node`, which escapes to the heap on every call: one allocation per node
visited (measured: 1,152 allocations walking 1,151 nodes).

## Tree columns (`columns.go`, `columns.c`, `columns.h`)

`Node.Columns` copies a subtree into one column for each fact (symbol, field,
bytes, flags, parent, first child, next sibling) in one call into C. A cursor
asked from Go takes about twelve calls for each node, which was most of the
time of reading a large file.
`Node.Select` gives the nodes of chosen kinds, each with the innermost of the
kinds that are scopes, the same way.
`Node.ChildValues` gives all children of a node the same way: `Child` and
`NamedChild` count from the first child each time, so a loop over them took the
square of their number where a node holds many comments.
