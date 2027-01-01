package local

import (
	"fmt"
	"syscall"
)

// FreeMemory is the memory a new program can take without another being swapped out: the free pages and those that hold
// file contents, which are read again when needed. It is what Linux calls available.
func FreeMemory() (int64, error) {
	page, err := syscall.SysctlUint32("vm.pagesize")
	if err != nil {
		return 0, fmt.Errorf("reading vm.pagesize: %w", err)
	}
	pages := int64(0)
	for _, name := range []string{"vm.page_free_count", "vm.page_pageable_external_count"} {
		n, err := syscall.SysctlUint32(name)
		if err != nil {
			return 0, fmt.Errorf("reading %s: %w", name, err)
		}
		pages += int64(n)
	}
	return pages * int64(page), nil
}
