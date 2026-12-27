package main

import (
	"fmt"
	"syscall"
)

// freeMemory is the memory a new program can take without another being swapped out: the free pages, those that hold
// file contents (read again when needed) and those their program marked as disposable. It is what Linux calls available.
func freeMemory() (int64, error) {
	page, err := syscall.SysctlUint32("vm.pagesize")
	if err != nil {
		return 0, fmt.Errorf("reading vm.pagesize: %w", err)
	}
	pages := int64(0)
	for _, name := range []string{"vm.page_free_count", "vm.page_pageable_external_count", "vm.page_purgeable_count"} {
		n, err := syscall.SysctlUint32(name)
		if err != nil {
			return 0, fmt.Errorf("reading %s: %w", name, err)
		}
		pages += int64(n)
	}
	return pages * int64(page), nil
}
