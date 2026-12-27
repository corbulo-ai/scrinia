package memgraph

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"syscall"
	"unsafe"
)

// This file is memgraph's only use of unsafe and syscall (conformance): a spilled graph's arrays are views of a
// memory-mapped scratch file (a generation that does not fit lives in a scratch file that is
// memory-mapped instead of held on the heap). The bytes are the arrays' own, so every answer is identical.

// spillFile is a graph's mapped scratch file; the file is unlinked as soon as it is mapped, so it lives exactly
// as long as the mapping.
type spillFile struct {
	data []byte
}

// spillColumns are the graph's fixed-width arrays, in a fixed order.
func (gr *Graph) spillColumns() []reflect.Value {
	out := []reflect.Value{reflect.ValueOf(&gr.Kinds), reflect.ValueOf(&gr.Owner), reflect.ValueOf(&gr.Op),
		reflect.ValueOf(&gr.Flags), reflect.ValueOf(&gr.Why), reflect.ValueOf(&gr.Exit)}
	for _, a := range []*Adj{&gr.Fwd, &gr.Rev} {
		out = append(out, reflect.ValueOf(&a.Off), reflect.ValueOf(&a.To), reflect.ValueOf(&a.Fam), reflect.ValueOf(&a.Kind),
			reflect.ValueOf(&a.Compl), reflect.ValueOf(&a.Reason), reflect.ValueOf(&a.Flag), reflect.ValueOf(&a.Slot),
			reflect.ValueOf(&a.Aux))
	}
	return out
}

// spill moves the graph's arrays into a scratch file in dir, memory-mapped; the heap copies become garbage.
func (gr *Graph) spill(dir string) error {
	if gr.spilled != nil {
		return errors.New("memgraph: the graph is spilled already")
	}
	cols := gr.spillColumns()
	offs := make([]int, len(cols))
	size := 0
	for i, c := range cols {
		s := c.Elem()
		size = (size + 7) &^ 7
		offs[i] = size
		size += s.Len() * int(s.Type().Elem().Size())
	}
	if size == 0 {
		return errors.New("memgraph: a graph with no arrays to spill")
	}
	f, err := os.CreateTemp(dir, "memgraph-spill-*")
	if err != nil {
		return fmt.Errorf("memgraph: creating the spill file: %w", err)
	}
	data, err := mapSpill(f, size)
	if err != nil {
		return err
	}
	for i, c := range cols {
		s := c.Elem()
		if s.Len() == 0 {
			continue
		}
		n := s.Len() * int(s.Type().Elem().Size())
		copy(data[offs[i]:offs[i]+n], unsafe.Slice((*byte)(s.UnsafePointer()), n))
		s.Set(reflect.SliceAt(s.Type().Elem(), unsafe.Pointer(&data[offs[i]]), s.Len()))
	}
	gr.spilled = &spillFile{data: data}
	return nil
}

// mapSpill sizes f, maps it shared read-write, and unlinks and closes it (the mapping keeps its pages).
func mapSpill(f *os.File, size int) ([]byte, error) {
	err := f.Truncate(int64(size))
	var data []byte
	if err == nil {
		data, err = syscall.Mmap(int(f.Fd()), 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	}
	err = errors.Join(err, os.Remove(f.Name()), f.Close())
	if err != nil {
		if data != nil {
			err = errors.Join(err, syscall.Munmap(data))
		}
		return nil, fmt.Errorf("memgraph: mapping the spill file: %w", err)
	}
	return data, nil
}

// unspill unmaps a spilled graph's file; the graph's arrays are invalid after it.
func (gr *Graph) unspill() error {
	if gr.spilled == nil {
		return nil
	}
	err := syscall.Munmap(gr.spilled.data)
	gr.spilled = nil
	if err != nil {
		return fmt.Errorf("memgraph: unmapping the spill file: %w", err)
	}
	return nil
}

// SpillBytes is the bytes of the graph's arrays held in its mapped scratch file (0: on the heap).
func (gr *Graph) SpillBytes() int64 {
	if gr.spilled == nil {
		return 0
	}
	return int64(len(gr.spilled.data))
}
