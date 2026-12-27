package store

import (
	"reflect"
	"unsafe"
)

// This file is the only use of unsafe in the index (conformance): a column's bytes are its elements' memory.

// columnBytes returns the memory of slice s (a column) as bytes: len(s) × element size.
func columnBytes(s reflect.Value) []byte {
	n := s.Len()
	if n == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(s.UnsafePointer()), uintptr(n)*s.Type().Elem().Size())
}

// setColumn points slice field dst at n elements stored in b (len(b) == n × element size, b 8-aligned). The view
// shares b's memory: the mapping must outlive it.
func setColumn(dst reflect.Value, b []byte, n int) {
	if n == 0 {
		dst.Set(reflect.Zero(dst.Type()))
		return
	}
	dst.Set(reflect.SliceAt(dst.Type().Elem(), unsafe.Pointer(&b[0]), n))
}

// aligned reports whether b starts at a multiple of 8 in memory.
func aligned(b []byte) bool { return len(b) == 0 || uintptr(unsafe.Pointer(&b[0]))%8 == 0 }

// littleEndian reports the host's byte order.
func littleEndian() bool {
	x := uint16(1)
	return *(*byte)(unsafe.Pointer(&x)) == 1
}
