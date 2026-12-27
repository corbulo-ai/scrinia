// Declarations of github.com/syndtr/goleveldb/leveldb at v1.0.1-0.20210819022825-2ae1ddf74ef7 (declaration-only, no body:
// a DB's and a Batch's keys, of db.go, db_write.go and batch.go).

package leveldb

import "github.com/syndtr/goleveldb/leveldb/opt"

type DB struct{}

func OpenFile(path string, o *opt.Options) (db *DB, err error)
func RecoverFile(path string, o *opt.Options) (db *DB, err error)

func (db *DB) Get(key []byte, ro *opt.ReadOptions) (value []byte, err error)
func (db *DB) Has(key []byte, ro *opt.ReadOptions) (ret bool, err error)
func (db *DB) Put(key, value []byte, wo *opt.WriteOptions) error
func (db *DB) Delete(key []byte, wo *opt.WriteOptions) error
func (db *DB) Write(batch *Batch, wo *opt.WriteOptions) error

type Batch struct{}

func (b *Batch) Put(key, value []byte)
func (b *Batch) Delete(key []byte)
