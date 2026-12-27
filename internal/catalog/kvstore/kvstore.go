// Package kvstore is the catalogue of the Cosmos SDK's key-value store boundary: the calls that read, write
// or delete a key of a store, and the calls that derive a key space from a store. Only that boundary is stated: the
// persisted-data run reads the key space a call's store is along the store's origins (memgraph persist_kv.go).
//
//   - cosmossdk.io/store/prefix: NewStore(parent, prefix) derives the key space prefix names from parent; a Store's
//     Get, Has (read), Set (write), Delete (delete), Iterator and ReverseIterator (a read of the key space)
//     (store/prefix/store.go).
//   - cosmossdk.io/store/types: the KVStore and BasicKVStore interfaces' methods, as contracts (every store has
//     them: a call through the interface) (store/types/store.go).
//   - cosmossdk.io/core/store: its KVStore interface's methods (core/store/store.go).
//   - cosmossdk.io/collections: NewMap, NewItem, NewKeySet(sb, prefix, name, …) derive the key space name names;
//     a Map's Get, Has, Set, Remove, Iterate and Walk, an Item's (keyless), a KeySet's (a key whose presence is its
//     value) (collections/map.go, item.go, keyset.go).
//
// Read at cosmossdk.io/store v1.1.2, cosmossdk.io/core v0.11.3 and cosmossdk.io/collections v1.3.1 (babylon's go.mod).
//
// Go's other key-value stores, the boundary of each (the most used ones):
//   - go-redis (github.com/redis/go-redis/v9, github.com/go-redis/redis/v8): the client's key commands on cmdable
//     (commands.go; every client embeds it) and the Cmdable interface (a contract): the context is argument 0, the
//     key 1, the value 2 — GET, EXISTS, HGET, HGETALL, LRANGE, SMEMBERS read; SET, SETNX, SETEX, HSET, LPUSH, RPUSH,
//     SADD write; DEL deletes. The key space is its key text's constant start (user:*).
//   - bbolt (go.etcd.io/bbolt v1.5.0 bucket.go, tx.go): a transaction's or bucket's Bucket, CreateBucket and
//     CreateBucketIfNotExists derive the key space the bucket's name names; a bucket's Get reads, Put writes, Delete
//     deletes, ForEach reads every key.
//   - badger (github.com/dgraph-io/badger v2, v3, v4 txn.go): a transaction's Get, Set, Delete.
//   - pebble (github.com/cockroachdb/pebble v1.1.5 and its v2, v2.1.4: db.go, batch.go): a DB's or batch's Get, Set, Merge
//     and deletes; a DB's Apply and a batch's Commit write what a batch collected. A write is on the disk when it returns
//     where its options are nil or have Sync (options.go:366-380); else it is still in the process (options.go:355-364).
//   - goleveldb (github.com/syndtr/goleveldb/leveldb db.go, db_write.go, batch.go): a DB's Get, Put, Delete; a batch's Put,
//     Delete; a DB's Write writes a batch. A write is on the disk when it returns where its options have Sync (none: not)
//     and the store's options no NoSync (db_write.go:284, 326); else the operating system has it (opt/options.go:680-698).
package kvstore

import (
	"sort"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	prefixPkg = "cosmossdk.io/store/prefix"
	typesPkg  = "cosmossdk.io/store/types"
	corePkg   = "cosmossdk.io/core/store"
	collPkg   = "cosmossdk.io/collections"
)

// Package is the key-value store boundary's catalogue package.
var Package = &c.Package{ID: 319, Name: "kvstore", Entries: entries(), Cells: syncCells()}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	at := func(r model.EffectRole, e c.Endpoint) c.OperandRole { return c.OperandRole{Role: r, At: e} }
	dir := func(d model.EffectAccess) []c.Access {
		return []c.Access{{Label: model.LabelStore, Form: c.AccessStated, Dir: d}}
	}
	// a call of a key-value store's method: on the receiver, key at argument k, value at v (-1: none)
	call := func(contract bool, k, v int, d model.EffectAccess) c.Entry {
		rs := []c.OperandRole{at(model.EffectStore, c.Recv())}
		if k >= 0 {
			rs = append(rs, at(model.EffectKey, c.Arg(uint8(k))))
		}
		if v >= 0 {
			rs = append(rs, at(model.EffectValue, c.Arg(uint8(v))))
		}
		return c.Entry{Labels: store, Roles: rs, Access: dir(d), Contract: contract}
	}
	// local is a call of a database the program keeps in files of its own: it waits for the disk, for nothing outside
	local := func(k, v int, d model.EffectAccess) c.Entry {
		e := call(false, k, v, d)
		e.Roles = append(e.Roles, c.OperandRole{Role: model.EffectWaitNothing})
		return e
	}
	var out []c.Entry
	// key, value at arguments 0, 1 (the store packages: Get(key), Set(key, value))
	for _, s := range []struct {
		pkg, typ string
		contract bool
	}{{prefixPkg, "Store", false}, {typesPkg, "KVStore", true}, {typesPkg, "BasicKVStore", true}, {corePkg, "KVStore", true}} {
		out = append(out,
			c.Rule(c.M(s.pkg, s.typ, "Get"), call(s.contract, 0, -1, model.AccessRead)),
			c.Rule(c.M(s.pkg, s.typ, "Has"), call(s.contract, 0, -1, model.AccessRead)),
			c.Rule(c.M(s.pkg, s.typ, "Set"), call(s.contract, 0, 1, model.AccessWrite)),
			c.Rule(c.M(s.pkg, s.typ, "Delete"), call(s.contract, 0, -1, model.AccessWrite)),
			c.Rule(c.M(s.pkg, s.typ, "Iterator"), call(s.contract, -1, -1, model.AccessRead)),
			c.Rule(c.M(s.pkg, s.typ, "ReverseIterator"), call(s.contract, -1, -1, model.AccessRead)))
	}
	out = append(out, c.Rule(c.Fn(prefixPkg, "NewStore"), c.Entry{Labels: store,
		Roles: []c.OperandRole{at(model.EffectStore, c.Arg(0)), at(model.EffectTable, c.Arg(1))}}))
	// collections: the context is argument 0; key at 1, value at 2
	for _, n := range []string{"NewMap", "NewItem", "NewKeySet", "NewIndexedMap"} {
		out = append(out, c.Rule(c.Fn(collPkg, n), c.Entry{Labels: store,
			Roles: []c.OperandRole{at(model.EffectStore, c.Arg(0)), at(model.EffectTable, c.Arg(2))}}))
	}
	out = append(out,
		c.Rule(c.M(collPkg, "Map", "Get"), call(false, 1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "Map", "Has"), call(false, 1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "Map", "Set"), call(false, 1, 2, model.AccessWrite)),
		c.Rule(c.M(collPkg, "Map", "Remove"), call(false, 1, -1, model.AccessWrite)),
		c.Rule(c.M(collPkg, "Map", "Iterate"), call(false, -1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "Map", "Walk"), call(false, -1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "Item", "Get"), call(false, -1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "Item", "Has"), call(false, -1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "Item", "Set"), call(false, -1, 1, model.AccessWrite)),
		c.Rule(c.M(collPkg, "Item", "Remove"), call(false, -1, -1, model.AccessWrite)),
		c.Rule(c.M(collPkg, "KeySet", "Has"), call(false, 1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "KeySet", "Set"), call(false, 1, 1, model.AccessWrite)),
		c.Rule(c.M(collPkg, "KeySet", "Remove"), call(false, 1, -1, model.AccessWrite)),
		c.Rule(c.M(collPkg, "KeySet", "Iterate"), call(false, -1, -1, model.AccessRead)),
		c.Rule(c.M(collPkg, "KeySet", "Walk"), call(false, -1, -1, model.AccessRead)))
	// go-redis: context at 0, key at 1, value at 2. The commands are cmdable's methods; through the client interface
	// a call is of the interface declaring the command (v9 splits Cmdable into StringCmdable, HashCmdable, …; v8's
	// Cmdable declares them all), each a contract.
	reads := map[string]string{"Get": "StringCmdable", "Exists": "GenericCmdable", "TTL": "GenericCmdable", "HGet": "HashCmdable",
		"HGetAll": "HashCmdable", "HExists": "HashCmdable", "LRange": "ListCmdable", "SMembers": "SetCmdable", "SIsMember": "SetCmdable"}
	writes := map[string]string{"Set": "StringCmdable", "SetNX": "StringCmdable", "SetEx": "StringCmdable", "HSet": "HashCmdable",
		"HSetNX": "HashCmdable", "LPush": "ListCmdable", "RPush": "ListCmdable", "SAdd": "SetCmdable"}
	for _, rp := range []string{"github.com/redis/go-redis/v9", "github.com/go-redis/redis/v8"} {
		iface := func(split string) string {
			if rp == "github.com/go-redis/redis/v8" {
				return "Cmdable"
			}
			return split
		}
		for _, m := range sortedKeys(reads) {
			out = append(out, c.Rule(c.M(rp, "cmdable", m), call(false, 1, -1, model.AccessRead)),
				c.Rule(c.M(rp, iface(reads[m]), m), call(true, 1, -1, model.AccessRead)))
		}
		for _, m := range sortedKeys(writes) {
			out = append(out, c.Rule(c.M(rp, "cmdable", m), call(false, 1, 2, model.AccessWrite)),
				c.Rule(c.M(rp, iface(writes[m]), m), call(true, 1, 2, model.AccessWrite)))
		}
		// DEL's keys are variadic: each is a key the call deletes
		del, delIface := call(false, 1, -1, model.AccessWrite), call(true, 1, -1, model.AccessWrite)
		del.RolesVariadic, delIface.RolesVariadic = true, true
		out = append(out, c.Rule(c.M(rp, "cmdable", "Del"), del), c.Rule(c.M(rp, iface("GenericCmdable"), "Del"), delIface))
	}
	// bbolt: buckets are key spaces named by the bucket's name
	const bolt = "go.etcd.io/bbolt"
	for _, recv := range []string{"Tx", "Bucket"} {
		for _, m := range []string{"Bucket", "CreateBucket", "CreateBucketIfNotExists"} {
			out = append(out, c.Rule(c.M(bolt, recv, m), c.Entry{Labels: store,
				Roles: []c.OperandRole{at(model.EffectStore, c.Recv()), at(model.EffectTable, c.Arg(0))}}))
		}
	}
	out = append(out,
		c.Rule(c.M(bolt, "Bucket", "Get"), call(false, 0, -1, model.AccessRead)),
		c.Rule(c.M(bolt, "Bucket", "Put"), call(false, 0, 1, model.AccessWrite)),
		c.Rule(c.M(bolt, "Bucket", "Delete"), call(false, 0, -1, model.AccessWrite)),
		c.Rule(c.M(bolt, "Bucket", "ForEach"), call(false, -1, -1, model.AccessRead)))
	// badger, pebble, goleveldb: key at 0, value at 1
	for _, bp := range []string{"github.com/dgraph-io/badger/v4", "github.com/dgraph-io/badger/v3", "github.com/dgraph-io/badger/v2"} {
		out = append(out,
			c.Rule(c.M(bp, "Txn", "Get"), call(false, 0, -1, model.AccessRead)),
			c.Rule(c.M(bp, "Txn", "Set"), call(false, 0, 1, model.AccessWrite)),
			c.Rule(c.M(bp, "Txn", "Delete"), call(false, 0, -1, model.AccessWrite)))
	}
	// synced is a write whose options, at argument o, have Sync: none (nil) counts as false but where more says so; how the store it
	// writes through was opened may say otherwise.
	synced := func(e c.Entry, o uint8, cell string, more ...c.OperandRole) c.Entry {
		e.Roles = append(append(e.Roles, at(model.EffectSyncOption, c.CellOf(c.Arg(o), cell))), more...)
		return e
	}
	is := func(r model.EffectRole, text string) c.OperandRole { return c.OperandRole{Role: r, Text: text} }
	fills := is(model.EffectFillsBatch, "")
	for _, p := range pebbles {
		sync := func(e c.Entry, o uint8) c.Entry {
			return synced(e, o, p+syncCell, is(model.EffectNilOptionsSync, ""),
				is(model.EffectSyncVariable, p+".Sync"), is(model.EffectNoSyncVariable, p+".NoSync"))
		}
		out = append(out,
			c.Rule(c.M(p, "DB", "Get"), local(0, -1, model.AccessRead)), c.Rule(c.M(p, "Batch", "Get"), local(0, -1, model.AccessRead)),
			c.Rule(c.M(p, "DB", "Apply"), sync(local(-1, -1, model.AccessWrite), 1)),
			c.Rule(c.M(p, "Batch", "Commit"), sync(local(-1, -1, model.AccessWrite), 0)))
		for _, m := range []struct {
			name    string
			value   int
			options uint8
		}{{"Set", 1, 2}, {"Merge", 1, 2}, {"Delete", -1, 1}, {"SingleDelete", -1, 1}, {"DeleteSized", -1, 2}, {"DeleteRange", -1, 2}} {
			fill := local(0, m.value, model.AccessWrite)
			fill.Roles = append(fill.Roles, fills)
			out = append(out, c.Rule(c.M(p, "DB", m.name), sync(local(0, m.value, model.AccessWrite), m.options)), c.Rule(c.M(p, "Batch", m.name), fill))
		}
	}
	owned := at(model.EffectWritesThrough, c.Recv())
	put, del := local(0, 1, model.AccessWrite), local(0, -1, model.AccessWrite)
	put.Roles, del.Roles = append(put.Roles, fills), append(del.Roles, fills)
	// opens is a call that opens a store with the options at argument 1: none (nil) state NoSync false (opt/options.go:577-582);
	// the store is one it makes (db.go:93-115, 177-290), or nil with an error
	opens := func(name string) c.Entry {
		return c.Rule(c.Fn(leveldb, name), c.Entry{RolesComplete: true, Summary: &c.Summary{Params: 2, NResults: 2,
			Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilMaybe}, {Slot: 1, Nil: c.NilMaybe}}}, Roles: []c.OperandRole{
			at(model.EffectNoSyncOption, c.CellOf(c.Arg(1), levelOptions+noSyncCell))}})
	}
	return append(out,
		c.Rule(c.M(leveldb, "DB", "Get"), local(0, -1, model.AccessRead)),
		c.Rule(c.M(leveldb, "DB", "Has"), local(0, -1, model.AccessRead)),
		c.Rule(c.M(leveldb, "DB", "Put"), synced(local(0, 1, model.AccessWrite), 2, levelOptions+syncCell, owned)),
		c.Rule(c.M(leveldb, "DB", "Delete"), synced(local(0, -1, model.AccessWrite), 1, levelOptions+syncCell, owned)),
		c.Rule(c.M(leveldb, "DB", "Write"), synced(local(-1, -1, model.AccessWrite), 1, levelOptions+syncCell, owned)),
		c.Rule(c.M(leveldb, "Batch", "Put"), put), c.Rule(c.M(leveldb, "Batch", "Delete"), del),
		opens("Open"), opens("OpenFile"), opens("Recover"), opens("RecoverFile"))
}

const (
	leveldb      = "github.com/syndtr/goleveldb/leveldb"
	levelOptions = leveldb + "/opt"
	syncCell     = ".WriteOptions.Sync"
	noSyncCell   = ".Options.NoSync"
)

// pebbles are pebble's import paths, one per major version.
var pebbles = []string{"github.com/cockroachdb/pebble", "github.com/cockroachdb/pebble/v2"}

// syncCells are the field Sync of the options each of the two libraries' writes take, and NoSync of those a store is opened with.
func syncCells() []c.Cell {
	of := func(pkg, source string) c.Cell {
		return c.Cell{Name: pkg + syncCell, Field: &c.FieldRef{Pkg: pkg, Type: "WriteOptions", Name: "Sync"}, Source: source}
	}
	return []c.Cell{
		of(pebbles[0], "github.com/cockroachdb/pebble@v1.1.5 options.go:377-380, db.go:819: applyInternal reads opts.GetSync()"),
		of(pebbles[1], "github.com/cockroachdb/pebble/v2@v2.1.4 options.go:376-379, db.go:850: applyInternal reads opts.GetSync()"),
		of(levelOptions, "github.com/syndtr/goleveldb@v1.0.1-0.20210819022825-2ae1ddf74ef7 leveldb/opt/options.go:706-711, db_write.go:284, 326: wo.GetSync()"),
		{Name: levelOptions + noSyncCell, Field: &c.FieldRef{Pkg: levelOptions, Type: "Options", Name: "NoSync"},
			Source: "github.com/syndtr/goleveldb@v1.0.1-0.20210819022825-2ae1ddf74ef7 leveldb/opt/options.go:577-582, db_write.go:284, 326: s.o.GetNoSync()"},
	}
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
