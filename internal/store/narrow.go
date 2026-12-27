package store

import (
	"reflect"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// This file holds every narrowing integer conversion of the store (conformance): each is checked or is a
// byte extraction by construction.

// u32 narrows n with a check (model.U32): a count past the stored width fails the write.
func u32(n int, what string) (uint32, error) { return model.U32(n, what) }

// u16 narrows n with a check (model.U16).
func u16(n int, what string) (uint16, error) { return model.U16(n, what) }

func appendScalar(dst []byte, v reflect.Value) []byte {
	switch v.Kind() {
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return appendUint(dst, v.Uint(), v.Type().Size())
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return appendUint(dst, uint64(v.Int()), v.Type().Size())
	}
	for i := 0; i < v.Len(); i++ {
		dst = append(dst, byte(v.Index(i).Uint()))
	}
	return dst
}

func appendUint(dst []byte, x uint64, size uintptr) []byte {
	for i := uintptr(0); i < size; i++ {
		dst = append(dst, byte(x>>(8*i)))
	}
	return dst
}

// putUint stores x in the len(b) bytes of b, little-endian (byte extraction).
func putUint(b []byte, x uint64) {
	for i := range b {
		b[i] = byte(x >> (8 * i))
	}
}
