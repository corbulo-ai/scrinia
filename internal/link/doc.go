// Package link joins build units by resolved identity: it resolves every hop of every body to
// declarations of the repository, the standard library or an unresolved package; computes implementer sets and
// function-value candidate tables over the repository; and writes per-unit links blobs (outgoing and incoming,
// endpoints as stable link refs), per-unit directories, the call layer and the value index.
//
// It never reads a body payload beyond the mapped views of its body parts and derived blobs, and it never
// re-translates: its inputs are cached resolve outputs (L4).
package link
