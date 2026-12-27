package main

import (
	"sort"
	"time"
)

// sortPanics: less panics inside sort.Slice, which runs it before returning; nothing recovers it.
func sortPanics(xs []int) {
	sort.Slice(xs, func(i, j int) bool {
		panic("compare")
	})
}

// sortSafe: the same panic under sortSafe's deferred recover, which covers sort.Slice's call.
func sortSafe(xs []int) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	sort.Slice(xs, func(i, j int) bool {
		panic("compare")
	})
	return true
}

// laterSafe: time.AfterFunc runs its function on a goroutine of its own once the duration has elapsed: laterSafe's
// deferred recover has returned by then.
func laterSafe() {
	defer func() {
		_ = recover()
	}()
	time.AfterFunc(time.Second, func() {
		panic("later")
	})
}

func main() {
	sortPanics([]int{2, 1})
	sortSafe([]int{2, 1})
	laterSafe()
}

// neverCalled: no code calls it and it is no entry of the program.
func neverCalled() {
	panic("dead")
}

// sortReported: the deferred recover returns what less panics with inside sort.Slice's call.
func sortReported(xs []int) (r any) {
	defer func() {
		r = recover()
	}()
	sort.Slice(xs, func(i, j int) bool {
		panic("reported")
	})
	return nil
}

// laterReported: the recover returns what less panics with inside sort.Slice's call ("now"), never what the
// function time.AfterFunc runs on its own goroutine after laterReported has returned panics with ("after").
func laterReported(xs []int) (r any) {
	defer func() {
		r = recover()
	}()
	time.AfterFunc(time.Second, func() {
		panic("after")
	})
	sort.Slice(xs, func(i, j int) bool {
		panic("now")
	})
	return nil
}
