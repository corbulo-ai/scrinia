// Declarations of cosmossdk.io/core/header at v0.11.3 (declarations only, no body).

package header

import (
	p1 "context"
	p0 "time"
)

type Info struct {
	Height  int64
	Hash    []byte
	Time    p0.Time
	ChainID string
	AppHash []byte
}
type Service interface{ GetHeaderInfo(p1.Context) Info }
