// Declarations of github.com/syndtr/goleveldb/leveldb/opt (declaration-only, no body).

package opt

type Options struct{ NoSync, ReadOnly bool }

type ReadOptions struct{ DontFillCache bool }

type WriteOptions struct{ NoWriteMerge, Sync bool }
