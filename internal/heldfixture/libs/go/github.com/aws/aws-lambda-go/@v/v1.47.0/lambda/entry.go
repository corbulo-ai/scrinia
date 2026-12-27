// Declarations of github.com/aws/aws-lambda-go/lambda at v1.47.0 (declaration-only, no body; the
// entry surface only).

package lambda

import "context"

type Option func(*handlerOptions)

type handlerOptions struct{}

type Handler interface {
	Invoke(ctx context.Context, payload []byte) ([]byte, error)
}

func Start(handler interface{})
func StartWithContext(ctx context.Context, handler interface{})
func StartWithOptions(handler interface{}, options ...Option)
func StartHandler(handler Handler)
