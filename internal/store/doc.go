// Package store is the stored form of the index: typed columnar sections read in place from
// mapped blobs, content-addressed and immutable, published per generation through a manifest written last. A
// section is a model table set (a struct of slices of fixed-size, pointer-free elements) laid out exactly as it is
// in memory, so a view of a mapped section is the model value itself, with no decode. Blobs live behind one
// source interface; the local directory implementation is the durable copy and the node-local cache at once.
package store
