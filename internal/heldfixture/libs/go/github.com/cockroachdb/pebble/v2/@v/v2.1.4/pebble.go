// Declarations of github.com/cockroachdb/pebble/v2 at v2.1.4 (declaration-only, no body: a DB's and a Batch's keys, of db.go,
// batch.go and options.go).

package pebble

import "io"

type Options struct{ DisableWAL bool }

func Open(dirname string, opts *Options) (db *DB, err error)

type WriteOptions struct{ Sync bool }

var Sync = &WriteOptions{Sync: true}

var NoSync = &WriteOptions{Sync: false}

type DB struct{}

func (d *DB) Get(key []byte) ([]byte, io.Closer, error)
func (d *DB) Set(key, value []byte, opts *WriteOptions) error
func (d *DB) Delete(key []byte, opts *WriteOptions) error
func (d *DB) Apply(batch *Batch, opts *WriteOptions) error
func (d *DB) NewBatch(opts ...BatchOption) *Batch

type BatchOption func(*batchOptions)

type batchOptions struct{ initialSizeBytes int }

type Batch struct{}

func (b *Batch) Get(key []byte) ([]byte, io.Closer, error)
func (b *Batch) Set(key, value []byte, _ *WriteOptions) error
func (b *Batch) Delete(key []byte, _ *WriteOptions) error
func (b *Batch) Commit(o *WriteOptions) error
