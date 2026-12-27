// Declarations of github.com/jackc/pgx/v5/internal/stmtcache at v5.8.0 (declarations only, no body).

package stmtcache

import (
	p1 "container/list"
	p0 "github.com/jackc/pgx/v5/pgconn"
)

type Cache interface {
	Cap() int
	Get(sql string) *p0.StatementDescription
	GetInvalidated() []*p0.StatementDescription
	Invalidate(sql string)
	InvalidateAll()
	Len() int
	Put(sd *p0.StatementDescription)
	RemoveInvalidated()
}
type LRUCache struct {
	cap          int
	m            map[string]*p1.Element
	l            *p1.List
	invalidStmts []*p0.StatementDescription
	invalidSet   map[string]struct{}
}

func (*LRUCache) Get(key string) *p0.StatementDescription
func (*LRUCache) Put(sd *p0.StatementDescription)
func (*LRUCache) Invalidate(sql string)
func (*LRUCache) InvalidateAll()
func (*LRUCache) GetInvalidated() []*p0.StatementDescription
func (*LRUCache) RemoveInvalidated()
func (*LRUCache) Len() int
func (*LRUCache) Cap() int
func (*LRUCache) invalidateOldest()
func NewLRUCache(cap int) *LRUCache
func StatementName(sql string) string
