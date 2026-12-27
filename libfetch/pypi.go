package libfetch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// A pypi version a lock states the hash of but no archive URL (poetry.lock, Pipfile.lock, a hashed requirements.txt)
// is fetched from the index's file whose sha256 the lock lists. The index (PEP 503's simple repository API, asked
// for its JSON form, PEP 691) lists each file of a project with its sha256: the lock's hash selects the file, and the
// archive is then verified against the lock's hash as any other (verify). The index's stated hash only finds the
// file; it never stands for the lock's.

// simpleJSON is the PEP 691 media type of a project page.
const simpleJSON = "application/vnd.pypi.simple.v1+json"

// simplePage is what a PEP 691 project page states of its files.
type simplePage struct {
	Files []struct {
		Filename string            `json:"filename"`
		URL      string            `json:"url"`
		Hashes   map[string]string `json:"hashes"`
	} `json:"files"`
}

// archiveKind ranks the archives a version may be fetched as: a wheel of pure Python code for any platform, the
// sdist (the project's tree), then a wheel of a platform (its Python files are the version's; its compiled modules
// are not read).
func archiveKind(filename string) (rank int, ok bool) {
	switch {
	case strings.HasSuffix(filename, "-none-any.whl"):
		return 0, true
	case strings.HasSuffix(filename, ".tar.gz"):
		return 1, true
	case strings.HasSuffix(filename, ".whl"):
		return 2, true
	}
	return 0, false
}

// pypiArchive is the URL of it's archive on the index: of the files the index lists whose sha256 is one of the
// hashes it's lock entry lists, the first by archiveKind, then by file name. An index listing no wheel or .tar.gz
// sdist of a listed hash is an error.
func (r registries) pypiArchive(ctx context.Context, c *http.Client, it item) (string, error) {
	if r.pypiIndex == "" {
		return "", fmt.Errorf("%w: %s %s@%s names no archive and -pypi-index is not given (no registry URL has a default)",
			ErrUsage, it.eco, it.module, it.version)
	}
	listed := map[string]bool{}
	for _, h := range strings.Split(it.hash, lang.HashListSep) {
		hex, ok := strings.CutPrefix(h, "sha256:")
		if !ok {
			return "", fmt.Errorf("hash %q is not sha256:<hex>", h)
		}
		listed[strings.ToLower(hex)] = true
	}
	page := strings.TrimSuffix(r.pypiIndex, "/") + "/" + lang.PyPIName(it.module) + "/"
	p, err := r.simplePage(ctx, c, page)
	if err != nil {
		return "", err
	}
	type candidate struct {
		rank int
		name string
		url  string
	}
	var found []candidate
	for _, f := range p.Files {
		rank, ok := archiveKind(f.Filename)
		if !ok || !listed[strings.ToLower(f.Hashes["sha256"])] {
			continue
		}
		u, err := neturl.Parse(page)
		if err != nil {
			return "", err
		}
		ref, err := neturl.Parse(f.URL)
		if err != nil {
			return "", fmt.Errorf("index %s: file %s: %w", page, f.Filename, err)
		}
		at := u.ResolveReference(ref)
		at.Fragment = "" // PEP 503 lets a URL carry its hash as a fragment: the lock's hash is the one checked
		found = append(found, candidate{rank: rank, name: f.Filename, url: at.String()})
	}
	if len(found) == 0 {
		return "", fmt.Errorf("index %s lists no archive of a hash the lock states (a wheel or a .tar.gz sdist)", page)
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].rank != found[j].rank {
			return found[i].rank < found[j].rank
		}
		return found[i].name < found[j].name
	})
	return found[0].url, nil
}

// simplePage reads the PEP 691 project page at url; any status but 200, or a body that is not the JSON form, is an
// error.
func (r registries) simplePage(ctx context.Context, c *http.Client, url string) (_ *simplePage, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", simpleJSON)
	if auth := r.authorization(url); auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, simpleJSON) {
		return nil, fmt.Errorf("GET %s: content type %q, not the index's JSON form (%s)", url, ct, simpleJSON)
	}
	var p simplePage
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	return &p, nil
}
