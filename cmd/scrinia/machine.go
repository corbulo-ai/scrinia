package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// byteSize is a flag's number of bytes: 8G, 512M, or plain bytes. Units are powers of 1024.
type byteSize int64

func (b *byteSize) String() string {
	if b == nil || *b == 0 {
		return ""
	}
	return sized(int64(*b))
}

func (b *byteSize) Set(s string) error {
	digits, unit := strings.TrimRight(strings.ToUpper(s), "IB"), int64(1)
	for suffix, u := range map[string]int64{"K": 1 << 10, "M": 1 << 20, "G": 1 << 30, "T": 1 << 40} {
		if n, ok := strings.CutSuffix(digits, suffix); ok {
			digits, unit = n, u
			break
		}
	}
	n, err := strconv.ParseFloat(digits, 64)
	if err != nil || n <= 0 || n*float64(unit) >= 1<<62 {
		return errors.New("want a size like 8G or 512M")
	}
	*b = byteSize(n * float64(unit))
	return nil
}

// sized is n bytes for a reader.
func sized(n int64) string {
	for _, u := range []struct {
		size int64
		name string
	}{{1 << 40, "TB"}, {1 << 30, "GB"}, {1 << 20, "MB"}, {1 << 10, "KB"}} {
		if n >= u.size {
			return fmt.Sprintf("%.1f %s", float64(n)/float64(u.size), u.name)
		}
	}
	return fmt.Sprintf("%d B", n)
}

// memory is what a run may use: what -memory says, else half of what is free now, so that the machine stays usable. It changes how
// much is worked on at once and never an answer.
func memory(given byteSize) (int64, error) {
	least := capacity.MinClaimBytes()
	if given != 0 {
		if int64(given) < least {
			return 0, usage("-memory %s is less than the least Scrinia runs in, %s", sized(int64(given)), sized(least))
		}
		return int64(given), nil
	}
	free, err := freeMemory()
	if err != nil {
		return 0, usage("how much memory is free is not known (%w): give -memory, such as -memory 8G", err)
	}
	if free/2 >= least {
		return free / 2, nil
	}
	if free >= least {
		return least, nil
	}
	return 0, usage("%s of memory is free and Scrinia needs %s at least: free some, or give -memory to run anyway", sized(free), sized(least))
}

// freeMemory is the memory a new program can take: the system's, or what is left of the limit of the container it runs in.
func freeMemory() (int64, error) {
	if runtime.GOOS != "linux" {
		return 0, fmt.Errorf("not read on %s", runtime.GOOS)
	}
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

// diskShare is the most a run's cache, and its scratch files, may take: a quarter each of what is free, so a run never fills the disk.
func diskShare(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, fmt.Errorf("reading the free space of %s: %w", dir, err)
	}
	share := int64(st.Bavail) * st.Bsize / 4
	if share < 1 {
		return 0, fmt.Errorf("the disk of %s is full", dir)
	}
	return share, nil
}
