package local

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FreeMemory is the memory a new program can take: the system's, or what is left of the limit of the container it runs in.
func FreeMemory() (int64, error) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	free := int64(-1)
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if v, ok := strings.CutPrefix(sc.Text(), "MemAvailable:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "kB")), 10, 64)
			if err != nil {
				return 0, errors.Join(fmt.Errorf("reading /proc/meminfo: %w", err), f.Close())
			}
			free = kb << 10
		}
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	if free < 0 {
		return 0, errors.New("/proc/meminfo does not say")
	}
	left, limited, err := containerMemory("/sys/fs/cgroup")
	if err != nil {
		return 0, err
	}
	if limited && left < free {
		free = left
	}
	return free, nil
}

// containerMemory is what is left of the memory limit of the control group at root, which in a container is the container's.
func containerMemory(root string) (left int64, limited bool, err error) {
	limit, ok, err := number(filepath.Join(root, "memory.max"))
	if err != nil || !ok {
		return 0, false, err
	}
	used, ok, err := number(filepath.Join(root, "memory.current"))
	if err != nil || !ok {
		return 0, false, err
	}
	return max(limit-used, 0), true, nil
}

// number is the number the file holds; ok is false where there is no such file or it says "max".
func number(path string) (n int64, ok bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("reading the container's limit: %w", err)
	}
	s := strings.TrimSpace(string(b))
	if s == "max" {
		return 0, false, nil
	}
	if n, err = strconv.ParseInt(s, 10, 64); err != nil {
		return 0, false, fmt.Errorf("reading %s: %w", path, err)
	}
	return n, true, nil
}
