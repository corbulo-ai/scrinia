package indexer

import (
	"fmt"
	"path/filepath"

	"github.com/corbulo-ai/scrinia/internal/run"
)

// CacheEviction is what evicting a project's cache removed: its bytes before and after, and the entries removed.
type CacheEviction struct {
	BytesBefore int64
	BytesAfter  int64
	Evicted     int
}

// EvictProjectCache evicts the cache of project under cacheRoot (the Cache a run is given) down to bound bytes,
// least recently used entries first: the eviction runs apply to their own project (Config.CacheBound), for a caller
// that frees a node's disk across projects. The caller does not evict a project a run is indexing (its store writer
// lease is live: held.Store.InUse); a run of this process writing the cache keeps its entries, and an entry a run of
// another process reads meanwhile is recomputed.
func EvictProjectCache(cacheRoot, project string, bound int64) (CacheEviction, error) {
	if project == "" || filepath.Base(project) != project || project == "." || project == ".." {
		return CacheEviction{}, fmt.Errorf("indexer: evicting the cache of %q: not a project name", project)
	}
	ev, err := run.EvictCache(filepath.Join(cacheRoot, project), bound)
	if err != nil {
		return CacheEviction{}, fmt.Errorf("indexer: %w", err)
	}
	return CacheEviction{BytesBefore: ev.BytesBefore, BytesAfter: ev.BytesAfter, Evicted: ev.Evicted}, nil
}
