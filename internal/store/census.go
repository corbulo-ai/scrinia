package store

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// KindSize is how many blobs of one kind a project's store holds and their bytes.
type KindSize struct {
	Blobs int64
	Bytes int64
}

// Census is what project's store holds, by blob kind: its content-addressed blobs and its named records, each
// counted by the kind in its header (the header's first bytes are read, never the blob). A file that is no blob
// (shorter than a header's kind, or without the magic) is counted under KindInvalid. The store holds every
// retained generation of every repository of the project and the blobs a later run reuses, so the census is of the
// project, not of one generation.
func (d Dir) Census(ctx context.Context, project string) (map[Kind]KindSize, error) {
	out := map[Kind]KindSize{}
	for _, sub := range []string{"blob", "record"} {
		root := filepath.Join(d.Root, project, sub)
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil // no such directory yet, or a blob a concurrent sweep removed
				}
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if e.IsDir() {
				return nil
			}
			k, size, err := kindOf(p)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			s := out[k]
			out[k] = KindSize{Blobs: s.Blobs + 1, Bytes: s.Bytes + size}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// kindOf is the kind in the header of the blob file at path, and the file's size.
func kindOf(path string) (k Kind, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return KindInvalid, 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	st, err := f.Stat()
	if err != nil {
		return KindInvalid, 0, err
	}
	var head [11]byte // the magic, the format, the kind
	if _, err := io.ReadFull(f, head[:]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return KindInvalid, st.Size(), nil
		}
		return KindInvalid, 0, err
	}
	if [8]byte(head[:8]) != magic {
		return KindInvalid, st.Size(), nil
	}
	return Kind(head[10]), st.Size(), nil
}
