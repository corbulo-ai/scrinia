// Package treesitter is the index's one walker over tree-sitter syntax trees and its only importer of the
// tree-sitter runtime. A language package builds a Grammar from its binding's language constructor, resolves the
// node kinds and fields its rows switch on once per grammar, proves its table names every kind the grammar has
// (Grammar.CheckTable), and parses each file with Parse inside the unit that owns it.
//
// Decisions:
//   - A parser per Parse call, created and deleted inside one C call: no pool, no shared mutable state, and the
//     measured window then retains exactly the tree.
//   - The grammar/runtime ABI check is made when the Grammar is built (and again by every parse); its error is
//     returned, never dropped.
//   - A UTF-8 byte-order mark is blanked to spaces of the same width, so every byte offset is the file's own.
//   - Trees live in C memory. Each Tree reports the C heap its parse held at its peak and retains (Memory), counted
//     per OS thread inside the parse call, so concurrent parses never see each other's bytes; Close frees it and
//     fails if it did not free exactly what the parse retained. There are no finalizers.
//   - Parsing runs in-process: a C crash ends the process and the run ledger attributes it, not a child process.
//   - ctx is honoured during the parse through the parser's cancellation flag: a cancelled parse returns ctx's
//     error and holds no memory.
package treesitter
