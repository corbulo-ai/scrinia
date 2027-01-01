package libc

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// programs are the functions that start a program, or load code: which argument is the program, and which are what it is given. A shell runs
// the text that system and popen are given.
func programs() []c.Entry {
	starts := has(model.LabelProcExec)
	program := func(at uint8) says { return operand(model.EffectCommand, at) }
	given := func(at uint8) says { return operand(model.EffectCommandArg, at) }
	var all []c.Entry
	for _, es := range [][]c.Entry{
		of("system", 1, "ISO C11 7.22.4.8", starts, program(0), status),
		of("popen", 2, posix, starts, program(0), made),
		of("execl execlp execle", 2, posix, starts, program(0), given(1), more, status),
		of("execv execvp", 2, posix, starts, program(0), given(1), status),
		of("execve execvpe", 3, posix, starts, program(0), given(1), status),
		of("fexecve", 3, posix, starts, given(1), status), // the program is a descriptor
		of("posix_spawn posix_spawnp", 6, posix, starts, program(1), given(4), fills(0), status),
		of("fork vfork", 0, posix, starts, status),
		of("daemon", 2, linux, starts, status),
		// the code of a shared library: what it runs when it is loaded, and what is then called of it
		of("dlopen", 2, posix, starts, read(file), operand(model.EffectPath, 0), operand(model.EffectModule, 0), made),
	} {
		all = append(all, es...)
	}
	return all
}

// network are the functions that reach or answer another machine or process by a socket. What comes in by one was sent by somebody else: a
// message, as InputMessage says.
func network() []c.Entry {
	net := has(model.LabelNetwork)
	waits := has(model.LabelNetwork, model.LabelBlocking)
	host := func(at uint8) says { return operand(model.EffectHost, at) }
	data := func(at uint8) says { return operand(model.EffectData, at) }
	var all []c.Entry
	for _, es := range [][]c.Entry{
		of("connect", 3, posix, waits, host(1), status),
		of("bind", 3, posix, net, host(1), status),
		of("listen", 2, posix, net, status),
		of("accept", 3, posix, waits, fills(1, 2), status),
		of("accept4", 4, linux, waits, fills(1, 2), status),
		of("send", 4, posix, waits, data(1), status),
		of("sendto", 6, posix, waits, data(1), host(4), status),
		of("sendmsg", 3, posix, waits, data(1), status),
		of("sendmmsg", 4, linux, waits, data(1), status),
		of("recv", 4, posix, waits, brings(model.InputMessage, 1), answers(model.InputMessage)),
		of("recvfrom", 6, posix, waits, brings(model.InputMessage, 1), fills(4, 5), answers(model.InputMessage)),
		of("recvmsg", 3, posix, waits, answers(model.InputMessage), partial), // what comes is behind the buffers the message names
		of("recvmmsg", 5, linux, waits, partial),
		of("getaddrinfo", 4, posix, waits, host(0), fills(3), status),
		of("getnameinfo", 7, posix, waits, host(0), fills(2, 4), status),
		of("gethostbyname", 1, posix, waits, host(0), made),
		of("gethostbyname2", 2, linux, waits, host(0), made),
		of("gethostbyaddr", 3, posix, waits, host(0), made),
		of("gethostbyname_r", 6, linux, waits, host(0), partial),
	} {
		all = append(all, es...)
	}
	return all
}

// descriptors are the reads and writes of a descriptor, which is of a file, a pipe, a terminal or a socket: which, the call does not say.
// They have no effect here, and may have two (stdlib.Reaches).
func descriptors() []c.Entry {
	var all []c.Entry
	for _, source := range [][]model.InputSource{{model.InputMessage, model.InputFile, model.InputStdin}} {
		for _, e := range of("read", 3, posix) {
			for _, s := range source {
				brings(s, 1)(&e)
				answers(s)(&e)
			}
			all = append(all, e)
		}
		for _, e := range of("readv", 3, posix, partial) { // what comes is behind the buffers its second argument names
			for _, s := range source {
				answers(s)(&e)
			}
			all = append(all, e)
		}
	}
	return append(append(all, of("write writev", 3, posix, operand(model.EffectData, 1), status)...),
		of("sendfile sendfile64", 4, linux, fills(2), status)...)
}

// surroundings are the reads of what the machine, the clock and chance say, and the waits for time to pass.
func surroundings() []c.Entry {
	env, clock, random := has(model.LabelEnvRead), has(model.LabelTimeRead), has(model.LabelRandomRead)
	sleeps := has(model.LabelSleep, model.LabelBlocking)
	var all []c.Entry
	for _, es := range [][]c.Entry{
		of("getcwd", 2, posix, env, brings(model.InputHost, 0), answers(model.InputHost)),
		of("gethostname getdomainname", 2, posix, env, brings(model.InputHost, 0), status),
		of("uname getloadavg sysinfo", 1, posix, env, brings(model.InputHost, 0), more, status),
		of("getrlimit getrlimit64 getrusage", 2, posix, env, brings(model.InputHost, 1), status),
		of("sysconf getauxval", 1, posix, env, answers(model.InputHost)),
		of("getpagesize getpid getppid getuid geteuid getgid getegid getlogin", 0, posix, env, answers(model.InputHost)),
		of("getpwnam getpwuid getgrnam getgrgid", 1, posix, env, answers(model.InputHost)),
		of("getifaddrs", 1, linux, env, partial),
		of("if_nametoindex", 1, posix, env, answers(model.InputHost)),

		of("time", 1, "ISO C11 7.27.2.4", clock, brings(model.InputClock, 0), answers(model.InputClock)),
		of("gettimeofday", 2, posix, clock, brings(model.InputClock, 0), status),
		of("clock_gettime clock_getres timespec_get", 2, posix, clock, brings(model.InputClock, 1), status),
		of("clock", 0, "ISO C11 7.27.2.1", clock, answers(model.InputClock)),
		of("times", 1, posix, clock, brings(model.InputClock, 0), answers(model.InputClock)),

		of("rand random lrand48 mrand48 drand48 arc4random", 0, posix, random, answers(model.InputRandom)),
		of("rand_r", 1, posix, random, answers(model.InputRandom), fills(0)),
		of("arc4random_uniform", 1, linux, random, answers(model.InputRandom)),
		of("getrandom", 3, linux, random, brings(model.InputRandom, 0), status),
		of("getentropy", 2, linux, random, brings(model.InputRandom, 0), status),
		of("arc4random_buf", 2, linux, random, brings(model.InputRandom, 0), nothing),

		of("sleep usleep", 1, posix, sleeps, status),
		of("nanosleep", 2, posix, sleeps, fills(1), status),
		of("clock_nanosleep", 4, posix, sleeps, fills(3), status),
	} {
		all = append(all, es...)
	}
	return all
}
