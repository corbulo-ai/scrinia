package golang

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// translated is what translating a checkout produced (langtest.Translated, with Go's resolve record).
type translated struct {
	bodies map[string]*model.Body         // by callable name (f, T.M, f.func1, init:p.go)
	origin map[string]langtest.BodyOrigin // by callable name: where its body's sites count from
	files  map[string]*model.FileFragment // by path
	units  []*model.UnitFragment
	parts  [][]byte // the part blobs settled
	recs   []*resolveRecord
	errs   []string
	hits   []langtest.LimitHit
}

var (
	harnessOnce sync.Once
	harnessLang *Language
	harnessErr  error
)

// sharedLanguage is one Language per test binary (its version hashes this package's source; its artifact loads
// once).
func sharedLanguage(t *testing.T) *Language {
	t.Helper()
	harnessOnce.Do(func() { harnessLang, harnessErr = New() })
	require.NoError(t, harnessErr)
	return harnessLang
}

// translateAll runs parse and resolve (with translation) over files, every unit in dependency order
// (langtest.Translate).
func translateAll(t *testing.T, files map[string]string) *translated {
	t.Helper()
	var l lang.Language = sharedLanguage(t)
	if libs := heldLibraries(t, files); libs != nil {
		l = sharedLanguage(t).WithLibraries(libs)
	}
	r := langtest.Translate(t, l, files, decodeRecord)
	return &translated{bodies: r.Bodies, origin: r.Origin, files: r.Files, units: r.Units, parts: r.Parts, recs: r.Recs,
		errs: r.Errs, hits: r.Hits}
}

// heldLibraries takes a fixture's held directory out of its files: a file "held/<path>" is written to a temporary held
// directory at <path> (lang.HeldDir's layout, VERIFIED included). nil when the fixture holds no library.
func heldLibraries(t *testing.T, files map[string]string) *lang.Libraries {
	t.Helper()
	var held string
	libs := &lang.Libraries{}
	for name, body := range files {
		rest, ok := strings.CutPrefix(name, "held/")
		if !ok {
			continue
		}
		delete(files, name)
		if held == "" {
			held = t.TempDir()
		}
		p := filepath.Join(held, filepath.FromSlash(rest))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	if held == "" {
		return nil
	}
	libs.Held = held
	return libs
}
