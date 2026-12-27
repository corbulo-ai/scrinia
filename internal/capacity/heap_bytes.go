package capacity

import (
	"reflect"
	"slices"
)

// The heap a table holds, from its shape: what a run's tables (memgraph's charges of what a run holds) and an index's
// memos (cellbind) state they hold, as the go1.25 runtime lays them out on amd64. TestHeapBytes_isTheLiveHeap
// (memgraph) holds them against the live heap.

// MapBytes is the heap a map of n entries whose key and value take slot bytes holds, as a swiss table lays it out
// (internal/runtime/maps, go1.25): its header, and its groups of eight slots, each group a control word and eight
// slots of key and value. A map of up to eight entries is one group; a larger one holds the power of two of slots at
// or above n·8/7 (a table doubles once 7/8 of it is full), in tables of at most 1,024 slots (a full one splits in
// two; its keys spread evenly, so every table splits about together) under a directory. Each table's groups are one
// allocation, at its size class (AllocBytes: a table of 1,024 slots of 32 bytes takes 40,960 bytes for its 33,792).
// TestHeapBytes_isTheLiveHeap holds what it states against the live heap.
func MapBytes(n int, slot int64) int64 {
	group := 8 + 8*slot
	switch {
	case n == 0:
		return MapHeadBytes
	case n <= 8:
		return MapHeadBytes + AllocBytes(group)
	}
	slots := int64(16)
	for slots*7 < int64(n)*8 {
		slots *= 2
	}
	if slots <= maxTableSlots {
		return MapHeadBytes + mapTableBytes + AllocBytes(slots/8*group)
	}
	tables := slots / maxTableSlots
	return MapHeadBytes + AllocBytes(8*tables) + tables*(mapTableBytes+AllocBytes(maxTableSlots/8*group))
}

// maxTableSlots are the most slots of one table of a map; mapTableBytes a table's header.
const (
	maxTableSlots = 1024
	mapTableBytes = 32
)

// MapHeadBytes is a map's header (internal/runtime/maps.Map) as allocated: measured 56 bytes over maps of one entry.
const MapHeadBytes = 56

// SlotOf is the bytes a map slot of key K and value V takes: the pair as a struct lays it out.
func SlotOf[K comparable, V any]() int64 {
	return int64(reflect.TypeFor[struct {
		k K
		v V
	}]().Size())
}

// SizeOf is the bytes a value of T takes, without what it points to.
func SizeOf[T any]() int64 { return int64(reflect.TypeFor[T]().Size()) }

// HeapBytes is what value v holds on the heap past its own record: every slice's backing array by its capacity,
// every string's bytes, every map by MapBytes, and every pointer's target once, each counted with what it holds in
// turn, every allocation at the size class the allocator gives it (AllocBytes). A pointer of a type notHeld names
// is not followed: what a value shares with others (a question's description, a held graph) is the caller's to
// leave out.
func HeapBytes(v any, notHeld map[reflect.Type]bool) int64 {
	seen := map[uintptr]bool{}
	return sizeHeld(reflect.ValueOf(v), seen, notHeld)
}

func sizeHeld(v reflect.Value, seen map[uintptr]bool, notHeld map[reflect.Type]bool) int64 {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] || notHeld[v.Type()] {
			return 0
		}
		seen[v.Pointer()] = true
		e := v.Elem()
		return AllocBytes(int64(e.Type().Size())) + sizeHeld(e, seen, notHeld)
	case reflect.String:
		return AllocBytes(int64(v.Len()))
	case reflect.Slice:
		if v.IsNil() {
			return 0
		}
		n := AllocBytes(int64(v.Cap()) * int64(v.Type().Elem().Size()))
		for i := range v.Len() {
			n += sizeHeld(v.Index(i), seen, notHeld)
		}
		return n
	case reflect.Array:
		var n int64
		for i := range v.Len() {
			n += sizeHeld(v.Index(i), seen, notHeld)
		}
		return n
	case reflect.Struct:
		var n int64
		for i := range v.NumField() {
			n += sizeHeld(v.Field(i), seen, notHeld)
		}
		return n
	case reflect.Map:
		if v.IsNil() {
			return 0
		}
		n := MapBytes(v.Len(), mapSlot(v.Type()))
		it := v.MapRange()
		for it.Next() {
			n += sizeHeld(it.Key(), seen, notHeld) + sizeHeld(it.Value(), seen, notHeld)
		}
		return n
	case reflect.Interface:
		if v.IsNil() {
			return 0
		}
		e := v.Elem()
		return AllocBytes(int64(e.Type().Size())) + sizeHeld(e, seen, notHeld)
	}
	return 0
}

// mapSlot is a slot of map type t: its key and value as a struct lays them out (aligned, as SlotOf).
func mapSlot(t reflect.Type) int64 {
	return int64(reflect.StructOf([]reflect.StructField{{Name: "K", Type: t.Key()}, {Name: "V", Type: t.Elem()}}).Size())
}

// sizeClasses are the allocator's small object sizes (runtime/sizeclasses.go, go1.25): an allocation of n bytes takes
// the least class at or above n; one above the largest takes whole 8 KiB pages. Measured, a map of small slices
// sized by their capacities alone was 0.88 of its live heap; by their classes, its whole.
var sizeClasses = []int64{8, 16, 24, 32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208, 224, 240, 256, 288, 320,
	352, 384, 416, 448, 480, 512, 576, 640, 704, 768, 896, 1024, 1152, 1280, 1408, 1536, 1792, 2048, 2304, 2688, 3072,
	3200, 3456, 4096, 4864, 5376, 6144, 6528, 6784, 6912, 8192, 9472, 9728, 10240, 10880, 12288, 13568, 14336, 16384,
	18432, 19072, 20480, 21760, 24576, 27264, 28672, 32768}

// AllocBytes is the heap an allocation of n bytes takes (sizeClasses); none for n = 0.
func AllocBytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	if n > sizeClasses[len(sizeClasses)-1] {
		return (n + 8191) &^ 8191
	}
	i, _ := slices.BinarySearch(sizeClasses, n)
	return sizeClasses[i]
}
