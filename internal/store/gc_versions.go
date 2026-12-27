package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// A collection marks the blobs of every retained generation, and a store holds generations other versions wrote:
// every format, layout and model bump leaves the projects not indexed since with generations of the version before.
// Those stay readable (generation_read.go), so a collection lists their blobs by the names their manifests state, as a
// reader reads them: a manifest of any format from NamedFormat on, whose stored manifest columns are all ones this code
// reads (Names.unread), is enumerable. One that predates named columns, or stores a manifest column this code does not
// read (an address list a later version dropped), is not: its blobs are not known here (*NotEnumerableError).

// NotEnumerableError is a retained generation or project manifest of another version whose blobs this collection
// cannot list. While it is retained, no blob of its project is swept (what it references is unknown); under node disk
// pressure one that a newer generation of this version replaced, and no reader holds, is dropped instead (Dir.GC).
type NotEnumerableError struct {
	Repository string // "" for a project manifest
	Generation int    // the generation number, or the project manifest number
	Format     int
	Model      int
	Reason     error
}

func (e *NotEnumerableError) Error() string {
	what := fmt.Sprintf("generation %d of %s", e.Generation, e.Repository)
	if e.Repository == "" {
		what = fmt.Sprintf("project manifest %d", e.Generation)
	}
	return fmt.Sprintf("%s (format %d, model %d) is retained and its blobs cannot be listed by this version: %v",
		what, e.Format, e.Model, e.Reason)
}

func (e *NotEnumerableError) Unwrap() error { return e.Reason }

// openForMark opens retained generation p to list its blobs by the names its manifest states (ReadGeneration), when
// this code reads every manifest column it stores; otherwise *NotEnumerableError.
func (d Dir) openForMark(ctx context.Context, p Pointer) (*Generation, error) {
	notEnumerable := func(reason error) error {
		return &NotEnumerableError{Repository: p.Repository, Generation: p.Generation, Format: p.Format, Model: p.Model, Reason: reason}
	}
	if err := p.Readable(); err != nil {
		return nil, notEnumerable(err)
	}
	g, err := ReadGeneration(ctx, d, p)
	if err != nil {
		return nil, fmt.Errorf("retained generation %d of %s (format %d): %w", p.Generation, p.Repository, p.Format, err)
	}
	if g.names == nil {
		return g, nil // its manifest states this code's own names
	}
	unread, err := g.names.unread(reflect.TypeFor[ManifestRecord]())
	if err == nil && len(unread) > 0 {
		err = fmt.Errorf("its manifest stores %s, which this version does not read", strings.Join(unread, ", "))
	}
	if err != nil {
		return nil, errors.Join(notEnumerable(err), g.Close())
	}
	return g, nil
}

// openProjectForMark opens retained project manifest p to list the generations it names, by the names it states
// (openProjectManifest), when this code reads every column it stores; otherwise *NotEnumerableError.
func (d Dir) openProjectForMark(ctx context.Context, p ProjectPointer) (*Project, error) {
	notEnumerable := func(reason error) error {
		return &NotEnumerableError{Generation: p.Number, Format: p.Format, Model: p.Model, Reason: reason}
	}
	if err := p.Readable(); err != nil {
		return nil, notEnumerable(err)
	}
	pr, err := openProjectManifest(ctx, d, p)
	if err != nil {
		return nil, err
	}
	if pr.mapped.names == nil {
		return pr, nil // it states this code's own names
	}
	unread, err := pr.mapped.names.unread(reflect.TypeFor[ProjectManifestRecord]())
	if err == nil && len(unread) > 0 {
		err = fmt.Errorf("it stores %s, which this version does not read", strings.Join(unread, ", "))
	}
	if err != nil {
		return nil, errors.Join(notEnumerable(err), pr.Close())
	}
	return pr, nil
}

// replacedByReadable reports whether a pointer after index i of ps (a repository's generations, oldest first) is one
// a reader opens (it states its names, whatever version wrote it): generation i is then not the one its repository
// is served from.
func replacedByReadable(ps []Pointer, i int) bool {
	for _, p := range ps[i+1:] {
		if p.Readable() == nil {
			return true
		}
	}
	return false
}

// projectReplacedByReadable is replacedByReadable for project manifests.
func projectReplacedByReadable(pps []ProjectPointer, i int) bool {
	for _, p := range pps[i+1:] {
		if p.Readable() == nil {
			return true
		}
	}
	return false
}
