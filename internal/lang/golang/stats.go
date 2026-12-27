package golang

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// stats are the translation counters of one unit, kept with its outputs so a reused unit still reports them
// (the Translate section of the run report): every language's counters (lang.Counters) and Go's unresolved call
// sites by module path.
type stats struct {
	lang.Counters
	Modules map[string]int64 // unresolved call sites by module path
}

func newStats() *stats {
	return &stats{Counters: lang.NewCounters(), Modules: map[string]int64{}}
}

func (s *stats) add(o *stats) {
	s.Add(&o.Counters)
	lang.AddCounts(s.Modules, o.Modules)
}

// topModules returns module paths by call-site count, most first, ties by path.
func topModules(m map[string]int64, n int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) > n {
		keys = keys[:n]
	}
	return keys
}
