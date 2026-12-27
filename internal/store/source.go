package store

import (
	"context"
	"io"
)

// Source is the one seam to the physical home of blobs (ST2). Put takes the raw bytes and their address; a
// durable implementation may compress them in transit and at rest, but Open always returns the raw bytes mapped
// from a node-local file, and the address is always of the raw bytes.
type Source interface {
	// Has reports whether the blob is stored.
	Has(ctx context.Context, project string, a Addr) (bool, error)
	// Put stores the blob read from r, verifying that its raw bytes hash to a (ErrAddress otherwise).
	Put(ctx context.Context, project string, a Addr, r io.Reader) error
	// Open maps the blob read-only and parses its header and directory.
	Open(ctx context.Context, project string, a Addr) (*Mapped, error)
	// Publish makes a generation visible: the pointer is written last and atomically (O3). Publishing the
	// manifest the repository's latest pointer already names publishes nothing and returns that pointer.
	Publish(ctx context.Context, p Pointer) (Pointer, error)
	// Pointers lists a repository's generations, oldest first.
	Pointers(ctx context.Context, project, repository string) ([]Pointer, error)
	// Delete removes a blob (retention only).
	Delete(ctx context.Context, project string, a Addr) error
	// PutRecord stores a named record of the generation whose manifest is at manifest, replacing one of that name.
	// A record is not content-addressed and the manifest does not name it; retention deletes it with its
	// generation.
	PutRecord(ctx context.Context, project string, manifest Addr, name string, data []byte) error
	// Names reads the names text the store keeps for layout (ErrNotFound when it keeps none): what every blob
	// that layout wrote is read by.
	Names(layout [32]byte) ([]byte, error)
	// Record reads a named record of that generation; ok is false when there is none.
	Record(ctx context.Context, project string, manifest Addr, name string) (data []byte, ok bool, err error)
	// Records lists the names of that generation's named records, sorted.
	Records(ctx context.Context, project string, manifest Addr) ([]string, error)
}

// Pointer names a published generation and the versions that wrote it, so a scheduler can see that a
// repository needs re-indexing without mapping anything (ruling 4).
type Pointer struct {
	Project    string `json:"project"`
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	Generation int    `json:"generation"`
	Manifest   string `json:"manifest"` // address
	Format     int    `json:"format"`   // FormatVersion
	Layout     string `json:"layout"`   // LayoutHash
	Model      int    `json:"model"`    // model.ModelVersion
	Shape      string `json:"shape"`    // model.ShapeHash
}
