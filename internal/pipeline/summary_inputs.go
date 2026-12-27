package pipeline

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ManifestRules are the library manifest rules of the run's languages (indexer.LibraryManifests): the ecosystems
// whose library plan reads the checkout file at path p (none: it is no manifest), and the digest of what that plan reads of its bytes.
type ManifestRules interface {
	Of(p string) []string
	PlanDigest(p string, raw []byte) string
}

// heldVersionsDir is the directory of a held library's versions (lang.HeldDir: <held>/<ecosystem>/<module>/@v/<version>).
const heldVersionsDir = "@v"

// summaryInputs is the key of what every library summary of the run may read besides its own callable: the held
// versions and how the checkout's manifests select among them. A held version is the directory lang.HeldDir names,
// written once by a verified fetch and never changed, so its name stands for its bytes; a summary following a call
// into another library reads the version the manifests select (a go.mod's requirements and replace directives, a
// lockfile), so each library manifest of the checkout enters as what its plan reads of it (Libraries.Manifests). A
// manifest edit no plan reads (a tool's own section of a pyproject.toml) leaves the key, and so every summary, as it
// was.
func summaryInputs(rows []discover.Row, src discover.FileSource, libs *Libraries) (run.Key, error) {
	parts := [][]byte{[]byte("library summary inputs")}
	if libs != nil && libs.Manifests != nil {
		var manifests []string
		for _, r := range rows {
			if len(libs.Manifests.Of(r.Path)) == 0 {
				continue
			}
			switch r.Skip {
			case model.SkipSymlink, model.SkipNotRegular, model.SkipVCSMetadata, model.SkipMissing, model.SkipUnreadable:
				// no bytes the census read: the entry enters as what the census found there
				manifests = append(manifests, r.Path+"\x00"+r.Skip.String())
				continue
			case model.SkipIndexed, model.SkipNoLanguage, model.SkipIgnoredByTool, model.SkipNotLanguageContent,
				model.SkipScopeThirdParty, model.SkipScopeBuildOutput, model.SkipScopeNotCode, model.SkipMinified:
				// a regular file the census read, indexed or not: its bytes are what the plan reads
			}
			raw, err := src.Read(r.Path)
			if err != nil {
				return run.Key{}, fmt.Errorf("library summary inputs: reading %s: %w", r.Path, err)
			}
			manifests = append(manifests, r.Path+"\x00"+libs.Manifests.PlanDigest(r.Path, raw))
		}
		sort.Strings(manifests)
		for _, m := range manifests {
			parts = append(parts, []byte(m))
		}
	}
	parts = append(parts, []byte("held"))
	if libs != nil && libs.Held != "" {
		held, err := heldVersions(libs.Held)
		if err != nil {
			return run.Key{}, err
		}
		for _, h := range held {
			parts = append(parts, []byte(h))
		}
	}
	return run.KeyOf(parts...), nil
}

// heldVersions are the held directory's versions, each as its path relative to it (<ecosystem>/<module>/@v/<version>),
// sorted: the walk descends to each versions directory and lists it, never into a version.
func heldVersions(held string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(held, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() || d.Name() != heldVersionsDir {
			return nil
		}
		vs, err := os.ReadDir(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(held, p)
		if err != nil {
			return err
		}
		for _, v := range vs {
			if v.IsDir() {
				out = append(out, filepath.ToSlash(filepath.Join(rel, v.Name())))
			}
		}
		return filepath.SkipDir
	})
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil // a run whose held directory was never written holds no version
		}
		return nil, fmt.Errorf("library summary inputs: listing the held versions of %s: %w", held, err)
	}
	sort.Strings(out)
	return out, nil
}
