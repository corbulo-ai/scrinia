// Declarations of github.com/jackc/pgx/v5/pgconn/internal/bgreader at v5.8.0 (declarations only, no body).

package bgreader

import (
	p0 "io"
	p1 "sync"
)

type BGReader struct {
	r           p0.Reader
	cond        *p1.Cond
	status      int32
	readResults []readResult
}

func (*BGReader) Start()
func (*BGReader) Stop()
func (*BGReader) Status() int32
func (*BGReader) bgRead()
func (*BGReader) Read(p []byte) (int, error)
func (*BGReader) readFromReadResults(p []byte) (int, error)
func New(r p0.Reader) *BGReader

const StatusRunning = 1
const StatusStopped = 0
const StatusStopping = 2

type readResult struct {
	buf *[]byte
	err error
}
