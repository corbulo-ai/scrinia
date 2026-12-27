package run

// The fcntl commands of open-file-description locks: take or release one, and test for one another holds. macOS has
// them with Linux's meaning (fcntl(2)); golang.org/x/sys does not name them there, so these are the numbers of
// <sys/fcntl.h>: F_OFD_SETLK and F_OFD_GETLK.
const (
	setLease  = 90
	testLease = 92
)
