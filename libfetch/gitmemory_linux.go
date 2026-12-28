package libfetch

import "strconv"

// limited starts its arguments after the first with the address space the first states, in KiB (POSIX sh's ulimit
// has the option -v in dash, bash and busybox alike). The arguments are the program's own: none is read as text.
const limited = `ulimit -v "$0" && exec "$@"`

// bounded is the command that runs git with args in g.memory of address space, which the kernel holds it to.
func (g gitStore) bounded(args []string) (program string, argv, env []string) {
	return "/bin/sh", append([]string{"-c", limited, strconv.FormatInt(g.memory>>10, 10), g.program}, args...), nil
}
