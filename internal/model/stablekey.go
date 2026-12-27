package model

import (
	"crypto/sha256"
	"encoding/binary"
	"strings"
)

// KeyHash is the cross-generation identity of a declaration: a truncated SHA-256 of its StableKey. It contains no
// byte offsets, so a declaration keeps its key when code around it moves.
type KeyHash [16]byte

// Hash is a SHA-256 content hash.
type Hash [32]byte

// PackageID is the identity of the package a build unit declares, as stable keys and symbol references name it: its
// import path when one checkout directory declares that path (shared false), otherwise the import path, a NUL, and
// the build unit's checkout-relative directory. Two directories declaring one import path (two modules of one
// module path, two vendor trees of one dependency) are two packages; a NUL cannot occur in an import path, so the
// two forms never meet. A package outside the checkout is never shared: its identity is its import path.
func PackageID(importPath, dir string, shared bool) string {
	if !shared {
		return importPath
	}
	return importPath + "\x00" + dir
}

// PackageImportPath is the import path of the package id identifies (PackageID).
func PackageImportPath(id string) string {
	path, _, _ := strings.Cut(id, "\x00")
	return path
}

// StableKey is the input of a KeyHash: what identifies a declaration across generations.
type StableKey struct {
	Package  string // identity of the declaring build unit's package (PackageID)
	Name     string // declared name ("" for a closure)
	Receiver string // receiver type name for a method, the parent callable's key text for a closure, else ""
	Ordinal  uint32 // disambiguates what the names cannot: the n-th init function, the n-th closure, a blank name
	Cond     []byte // canonical encoding of the declaration's presence condition (CanonicalCond); nil if none
}

// Hash returns the KeyHash of k. The encoding is length-prefixed so no two distinct keys share an input.
func (k StableKey) Hash() KeyHash {
	h := sha256.New()
	var n [4]byte
	field := func(b []byte) {
		binary.LittleEndian.PutUint32(n[:], uint32(len(b)))
		h.Write(n[:])
		h.Write(b)
	}
	field([]byte(k.Package))
	field([]byte(k.Name))
	field([]byte(k.Receiver))
	binary.LittleEndian.PutUint32(n[:], k.Ordinal)
	h.Write(n[:])
	field(k.Cond)
	var out KeyHash
	copy(out[:], h.Sum(nil))
	return out
}
