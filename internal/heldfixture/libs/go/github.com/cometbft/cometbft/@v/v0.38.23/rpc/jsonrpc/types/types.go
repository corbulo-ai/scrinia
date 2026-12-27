// Declarations of github.com/cometbft/cometbft/rpc/jsonrpc/types at v0.38.23 (declarations only, no body).

package types

import (
	p1 "context"
	p2 "encoding/json"
	p0 "net/http"
)

func ArrayToRequest(id jsonrpcid, method string, params []interface{}) (RPCRequest, error)

type Context struct {
	JSONReq *RPCRequest
	WSConn  WSRPCConnection
	HTTPReq *p0.Request
}

func (*Context) RemoteAddr() string
func (*Context) Context() p1.Context

type JSONRPCIntID int

func (JSONRPCIntID) isJSONRPCID()
func (JSONRPCIntID) String() string

type JSONRPCStringID string

func (JSONRPCStringID) isJSONRPCID()
func (JSONRPCStringID) String() string
func MapToRequest(id jsonrpcid, method string, params map[string]interface{}) (RPCRequest, error)
func NewRPCErrorResponse(id jsonrpcid, code int, msg string, data string) RPCResponse
func NewRPCRequest(id jsonrpcid, method string, params p2.RawMessage) RPCRequest
func NewRPCSuccessResponse(id jsonrpcid, res interface{}) RPCResponse

type RPCError struct {
	Code    int    "json:\"code\""
	Message string "json:\"message\""
	Data    string "json:\"data,omitempty\""
}

func (RPCError) Error() string
func RPCInternalError(id jsonrpcid, err error) RPCResponse
func RPCInvalidParamsError(id jsonrpcid, err error) RPCResponse
func RPCInvalidRequestError(id jsonrpcid, err error) RPCResponse
func RPCMethodNotFoundError(id jsonrpcid) RPCResponse
func RPCParseError(err error) RPCResponse

type RPCRequest struct {
	JSONRPC string        "json:\"jsonrpc\""
	ID      jsonrpcid     "json:\"id,omitempty\""
	Method  string        "json:\"method\""
	Params  p2.RawMessage "json:\"params\""
}

func (*RPCRequest) UnmarshalJSON(data []byte) error
func (RPCRequest) String() string

type RPCResponse struct {
	JSONRPC string        "json:\"jsonrpc\""
	ID      jsonrpcid     "json:\"id,omitempty\""
	Result  p2.RawMessage "json:\"result,omitempty\""
	Error   *RPCError     "json:\"error,omitempty\""
}

func (*RPCResponse) UnmarshalJSON(data []byte) error
func (RPCResponse) String() string
func RPCServerError(id jsonrpcid, err error) RPCResponse
func SocketType(listenAddr string) string

type WSRPCConnection interface {
	Context() p1.Context
	GetRemoteAddr() string
	TryWriteRPCResponse(RPCResponse) bool
	WriteRPCResponse(p1.Context, RPCResponse) error
}
type jsonrpcid interface{ isJSONRPCID() }
