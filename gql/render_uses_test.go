package gql_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

const usesOfFields = `{ fields(named: "%s", match: EndsWith) { rows { name
	writers { rows(first: 50) { place op changesInside owner { name heldAtEntry { read objects { name } } } heldLocks { read objects { name } } } }
	readers { rows(first: 50) { place op changesInside owner { name heldAtEntry { read objects { name } } } heldLocks { read objects { name } } } } } } }`

// TestText_uses: a list that asks only where a field is used, by whom and under which locks has one line for each use.
func TestText_uses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		language, file, code, field string
		others                      map[string]string
		want                        []string // the lines of the uses, spaces run together
	}{
		"go": {"go", "m.go", `package m

import "sync"

type Pool struct {
	mu   sync.RWMutex
	jobs map[int]string
}

func NewPool() *Pool { return &Pool{jobs: map[int]string{}} }

func (p *Pool) Put(id int, job string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.jobs[id] = job
}

func (p *Pool) Get(id int) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.jobs[id]
}

func (p *Pool) Drop(id int) {
	p.mu.Lock()
	p.drop(id)
	p.mu.Unlock()
}

func (p *Pool) drop(id int) { delete(p.jobs, id) }

func (p *Pool) Size() int { return len(p.jobs) }
`, "Pool.jobs", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}, []string{
			"changes m.NewPool m.go:10 - | func NewPool() *Pool { return &Pool{jobs: map[int]string{}} }",
			"changes inside Pool.Put m.go:15 Pool.mu | p.jobs[id] = job",
			"reads Pool.Get m.go:21 Pool.mu R | return p.jobs[id]",
			"changes inside Pool.drop m.go:30 Pool.mu | func (p *Pool) drop(id int) { delete(p.jobs, id) }",
			"reads Pool.Size m.go:32 - | func (p *Pool) Size() int { return len(p.jobs) }",
		}},
		"python": {"python", "m.py", `import threading


class Pool:
    def __init__(self):
        self.mu = threading.Lock()
        self.jobs = {}

    def put(self, key, job):
        with self.mu:
            self.jobs[key] = job

    def get(self, key):
        return self.jobs[key]
`, "Pool.jobs", nil, []string{
			"changes m.Pool.__init__ m.py:7 - | self.jobs = {}",
			"changes inside m.Pool.put m.py:11 (open: MissingType) m.Pool.mu | self.jobs[key] = job",
			"reads m.Pool.get m.py:14 (open: MissingType) - | return self.jobs[key]",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{c.file: c.code}
			for f, code := range c.others {
				files[f] = code
			}
			checkout := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(checkout, c.file), []byte(c.code), 0o600))
			cfg := gql.Config{Reader: languageReader(t, c.language, files), Session: newSession(t), Checkout: checkout}
			doc := strings.Replace(usesOfFields, "%s", c.field, 1)
			out, err := gql.Run(t.Context(), cfg, doc, gql.Text)
			require.NoError(t, err)
			var got []string
			for l := range strings.Lines(out) {
				if strings.Contains(l, c.file+":") && strings.Contains(l, " | ") && !strings.Contains(l, "gap") {
					got = append(got, strings.Join(strings.Fields(l), " "))
				}
			}
			require.ElementsMatch(t, c.want, got, out)

			// what one line has no place for is written as before
			out, err = gql.Run(t.Context(), cfg, strings.ReplaceAll(doc, "place op changesInside", "place op changesInside resultUsed"), gql.Text)
			require.NoError(t, err)
			require.Contains(t, out, "resultUsed: ")
			require.Contains(t, out, "heldLocks: ")
		})
	}
}
