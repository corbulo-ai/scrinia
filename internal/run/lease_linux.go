package run

import "golang.org/x/sys/unix"

// The fcntl commands of open-file-description locks: take or release one, and test for one another holds.
const (
	setLease  = unix.F_OFD_SETLK
	testLease = unix.F_OFD_GETLK
)
