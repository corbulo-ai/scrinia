package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/run"
)

// recordDir is where the named records of the generation whose manifest is at manifest live:
// <root>/<project>/record/<manifest address>/<name>.
func (d Dir) recordDir(project string, manifest Addr) string {
	return filepath.Join(d.Root, project, "record", manifest.String())
}

// recordChars are the characters of a record name.
const recordChars = "abcdefghijklmnopqrstuvwxyz0123456789_-."

// recordName accepts a record name: lower-case letters, digits, '_', '-' and '.', not starting with a dot.
func recordName(name string) error {
	if name == "" || name[0] == '.' {
		return fmt.Errorf("record name %q", name)
	}
	for _, c := range name {
		if !strings.ContainsRune(recordChars, c) {
			return fmt.Errorf("record name %q", name)
		}
	}
	return nil
}

// PutRecord stores a named record through a synced temporary file and a rename, replacing one of that name.
func (d Dir) PutRecord(_ context.Context, project string, manifest Addr, name string, data []byte) (err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	if err := recordName(name); err != nil {
		return err
	}
	tmp, err := d.writeTemp(project, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
	if err != nil {
		return fmt.Errorf("writing record %s: %w", name, err)
	}
	return d.rename(tmp, filepath.Join(d.recordDir(project, manifest), name))
}

// Record reads a named record; ok is false when there is none.
func (d Dir) Record(_ context.Context, project string, manifest Addr, name string) (data []byte, ok bool, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	if err := recordName(name); err != nil {
		return nil, false, err
	}
	data, err = os.ReadFile(filepath.Join(d.recordDir(project, manifest), name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading record %s: %w", name, err)
	}
	return data, true, nil
}

// Records lists the names of the generation's named records, sorted; none when it has no record.
func (d Dir) Records(_ context.Context, project string, manifest Addr) (_ []string, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	entries, err := os.ReadDir(d.recordDir(project, manifest))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing the records of %s: %w", manifest, err)
	}
	var out []string
	for _, e := range entries {
		if recordName(e.Name()) == nil {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// sweepRecords deletes the named records of every generation retention did not keep (kept: the manifest addresses
// of the generations kept or leased): a record goes with its generation. The pointers are listed again first, so
// the records of a generation published since the collection marked are kept, and so are the records of a manifest
// a live writer pins (live): a publication between its manifest and its pointer.
func (d Dir) sweepRecords(ctx context.Context, project string, kept map[string]bool, live map[Addr]bool) error {
	root := filepath.Join(d.Root, project, "record")
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("listing records: %w", err)
	}
	repos, err := os.ReadDir(filepath.Join(d.Root, project, "gen"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("listing repositories: %w", err)
	}
	named := map[string]bool{}
	for _, r := range repos {
		ps, err := d.Pointers(ctx, project, r.Name())
		if err != nil {
			return err
		}
		for _, p := range ps {
			named[p.Manifest] = true
		}
	}
	for _, e := range entries {
		if kept[e.Name()] || named[e.Name()] {
			continue
		}
		if a, err := ParseAddr(e.Name()); err != nil {
			return fmt.Errorf("%s in the record directory: %w", e.Name(), err)
		} else if live[a] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, e.Name())); err != nil {
			return fmt.Errorf("deleting the records of %s: %w", e.Name(), err)
		}
	}
	return nil
}
