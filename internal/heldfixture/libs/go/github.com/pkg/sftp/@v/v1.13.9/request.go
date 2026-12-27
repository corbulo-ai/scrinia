// Declarations of github.com/pkg/sftp at v1.13.9 (declarations only, no body): the request server's
// Request and its handler interfaces (request.go, request-interfaces.go), the subset the fixtures read, written
// by hand from the module's source at that version.

package sftp

import (
	p0 "io"
	p1 "os"
)

// Request contains the data and state for the incoming service request.
type Request struct {
	Method   string
	Filepath string
	Flags    uint32
	Attrs    []byte
	Target   string
}

type FileStat struct {
	Size  uint64
	Mode  uint32
	Mtime uint32
	Atime uint32
	UID   uint32
	GID   uint32
}

func (r *Request) Attributes() *FileStat

type FileReader interface {
	Fileread(*Request) (p0.ReaderAt, error)
}

type FileWriter interface {
	Filewrite(*Request) (p0.WriterAt, error)
}

type FileCmder interface {
	Filecmd(*Request) error
}

type ListerAt interface {
	ListAt([]p1.FileInfo, int64) (int, error)
}

type FileLister interface {
	Filelist(*Request) (ListerAt, error)
}

type Handlers struct {
	FileGet  FileReader
	FilePut  FileWriter
	FileCmd  FileCmder
	FileList FileLister
}
