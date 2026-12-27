// Declarations of google.golang.org/grpc/tap at v1.78.0 (declarations only, no body).

package tap

import (
	p1 "context"
	p0 "google.golang.org/grpc/metadata"
)

type Info struct {
	FullMethodName string
	Header         p0.MD
}
type ServerInHandle func(ctx p1.Context, info *Info) (p1.Context, error)
