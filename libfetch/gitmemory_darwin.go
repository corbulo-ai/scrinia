package libfetch

import "strconv"

// bounded is the command that runs git with args within g.memory. A process on macOS starts with an address space of
// many GB, most of it the system's shared libraries, and the kernel refuses a limit below that, so git holds the bound
// itself: GIT_ALLOC_LIMIT is the largest piece of memory it asks for, here the largest object that is read in memory,
// and the pack's size beside it for the tables of its objects. gitMemory counts how many objects are held at once.
func (g gitStore) bounded(args []string) (program string, argv, env []string) {
	packBytes := g.memory - gitMemory(0)
	return g.program, args, []string{"GIT_ALLOC_LIMIT=" + strconv.FormatInt(packBytes+gitObjectBytes, 10)}
}
