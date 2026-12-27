// Declarations of github.com/jackc/pgx/v5/pgproto3 at v5.8.0 (declarations only, no body).

package pgproto3

import (
	p2 "bytes"
	p0 "io"
	p1 "sync"
)

const AuthTypeCleartextPassword = 3
const AuthTypeGSS = 7
const AuthTypeGSSCont = 8
const AuthTypeMD5Password = 5
const AuthTypeOk = 0
const AuthTypeSASL = 10
const AuthTypeSASLContinue = 11
const AuthTypeSASLFinal = 12
const AuthTypeSCMCreds = 6
const AuthTypeSSPI = 9

type AuthenticationCleartextPassword struct{}

func (*AuthenticationCleartextPassword) Backend()
func (*AuthenticationCleartextPassword) AuthenticationResponse()
func (*AuthenticationCleartextPassword) Decode(src []byte) error
func (*AuthenticationCleartextPassword) Encode(dst []byte) ([]byte, error)
func (AuthenticationCleartextPassword) MarshalJSON() ([]byte, error)

type AuthenticationGSS struct{}

func (*AuthenticationGSS) Backend()
func (*AuthenticationGSS) AuthenticationResponse()
func (*AuthenticationGSS) Decode(src []byte) error
func (*AuthenticationGSS) Encode(dst []byte) ([]byte, error)
func (*AuthenticationGSS) MarshalJSON() ([]byte, error)
func (*AuthenticationGSS) UnmarshalJSON(data []byte) error

type AuthenticationGSSContinue struct{ Data []byte }

func (*AuthenticationGSSContinue) Backend()
func (*AuthenticationGSSContinue) AuthenticationResponse()
func (*AuthenticationGSSContinue) Decode(src []byte) error
func (*AuthenticationGSSContinue) Encode(dst []byte) ([]byte, error)
func (*AuthenticationGSSContinue) MarshalJSON() ([]byte, error)
func (*AuthenticationGSSContinue) UnmarshalJSON(data []byte) error

type AuthenticationMD5Password struct{ Salt [4]byte }

func (*AuthenticationMD5Password) Backend()
func (*AuthenticationMD5Password) AuthenticationResponse()
func (*AuthenticationMD5Password) Decode(src []byte) error
func (*AuthenticationMD5Password) Encode(dst []byte) ([]byte, error)
func (AuthenticationMD5Password) MarshalJSON() ([]byte, error)
func (*AuthenticationMD5Password) UnmarshalJSON(data []byte) error

type AuthenticationOk struct{}

func (*AuthenticationOk) Backend()
func (*AuthenticationOk) AuthenticationResponse()
func (*AuthenticationOk) Decode(src []byte) error
func (*AuthenticationOk) Encode(dst []byte) ([]byte, error)
func (AuthenticationOk) MarshalJSON() ([]byte, error)

type AuthenticationResponseMessage interface {
	AuthenticationResponse()
	BackendMessage
}
type AuthenticationSASL struct{ AuthMechanisms []string }

func (*AuthenticationSASL) Backend()
func (*AuthenticationSASL) AuthenticationResponse()
func (*AuthenticationSASL) Decode(src []byte) error
func (*AuthenticationSASL) Encode(dst []byte) ([]byte, error)
func (AuthenticationSASL) MarshalJSON() ([]byte, error)

type AuthenticationSASLContinue struct{ Data []byte }

func (*AuthenticationSASLContinue) Backend()
func (*AuthenticationSASLContinue) AuthenticationResponse()
func (*AuthenticationSASLContinue) Decode(src []byte) error
func (*AuthenticationSASLContinue) Encode(dst []byte) ([]byte, error)
func (AuthenticationSASLContinue) MarshalJSON() ([]byte, error)
func (*AuthenticationSASLContinue) UnmarshalJSON(data []byte) error

type AuthenticationSASLFinal struct{ Data []byte }

func (*AuthenticationSASLFinal) Backend()
func (*AuthenticationSASLFinal) AuthenticationResponse()
func (*AuthenticationSASLFinal) Decode(src []byte) error
func (*AuthenticationSASLFinal) Encode(dst []byte) ([]byte, error)
func (AuthenticationSASLFinal) MarshalJSON() ([]byte, error)
func (*AuthenticationSASLFinal) UnmarshalJSON(data []byte) error

type Backend struct {
	cr             *chunkReader
	w              p0.Writer
	tracer         *tracer
	wbuf           []byte
	encodeError    error
	bind           Bind
	cancelRequest  CancelRequest
	_close         Close
	copyFail       CopyFail
	copyData       CopyData
	copyDone       CopyDone
	describe       Describe
	execute        Execute
	flush          Flush
	functionCall   FunctionCall
	gssEncRequest  GSSEncRequest
	parse          Parse
	query          Query
	sslRequest     SSLRequest
	startupMessage StartupMessage
	sync           Sync
	terminate      Terminate
	bodyLen        int
	maxBodyLen     int
	msgType        byte
	partialMsg     bool
	authType       uint32
}

func (*Backend) Send(msg BackendMessage)
func (*Backend) Flush() error
func (*Backend) Trace(w p0.Writer, options TracerOptions)
func (*Backend) Untrace()
func (*Backend) ReceiveStartupMessage() (FrontendMessage, error)
func (*Backend) Receive() (FrontendMessage, error)
func (*Backend) SetAuthType(authType uint32) error
func (*Backend) SetMaxBodyLen(maxBodyLen int)

type BackendKeyData struct {
	ProcessID uint32
	SecretKey uint32
}

func (*BackendKeyData) Backend()
func (*BackendKeyData) Decode(src []byte) error
func (*BackendKeyData) Encode(dst []byte) ([]byte, error)
func (BackendKeyData) MarshalJSON() ([]byte, error)

type BackendMessage interface {
	Backend()
	Message
}
type BigEndianBuf [8]byte

func (BigEndianBuf) Int16(n int16) []byte
func (BigEndianBuf) Uint16(n uint16) []byte
func (BigEndianBuf) Int32(n int32) []byte
func (BigEndianBuf) Uint32(n uint32) []byte
func (BigEndianBuf) Int64(n int64) []byte

const BinaryFormat = 1

type Bind struct {
	DestinationPortal    string
	PreparedStatement    string
	ParameterFormatCodes []int16
	Parameters           [][]byte
	ResultFormatCodes    []int16
}

func (*Bind) Frontend()
func (*Bind) Decode(src []byte) error
func (*Bind) Encode(dst []byte) ([]byte, error)
func (Bind) MarshalJSON() ([]byte, error)
func (*Bind) UnmarshalJSON(data []byte) error

type BindComplete struct{}

func (*BindComplete) Backend()
func (*BindComplete) Decode(src []byte) error
func (*BindComplete) Encode(dst []byte) ([]byte, error)
func (BindComplete) MarshalJSON() ([]byte, error)

type CancelRequest struct {
	ProcessID uint32
	SecretKey uint32
}

func (*CancelRequest) Frontend()
func (*CancelRequest) Decode(src []byte) error
func (*CancelRequest) Encode(dst []byte) ([]byte, error)
func (CancelRequest) MarshalJSON() ([]byte, error)

type Close struct {
	ObjectType byte
	Name       string
}

func (*Close) Frontend()
func (*Close) Decode(src []byte) error
func (*Close) Encode(dst []byte) ([]byte, error)
func (Close) MarshalJSON() ([]byte, error)
func (*Close) UnmarshalJSON(data []byte) error

type CloseComplete struct{}

func (*CloseComplete) Backend()
func (*CloseComplete) Decode(src []byte) error
func (*CloseComplete) Encode(dst []byte) ([]byte, error)
func (CloseComplete) MarshalJSON() ([]byte, error)

type CommandComplete struct{ CommandTag []byte }

func (*CommandComplete) Backend()
func (*CommandComplete) Decode(src []byte) error
func (*CommandComplete) Encode(dst []byte) ([]byte, error)
func (CommandComplete) MarshalJSON() ([]byte, error)
func (*CommandComplete) UnmarshalJSON(data []byte) error

type CopyBothResponse struct {
	OverallFormat     byte
	ColumnFormatCodes []uint16
}

func (*CopyBothResponse) Backend()
func (*CopyBothResponse) Decode(src []byte) error
func (*CopyBothResponse) Encode(dst []byte) ([]byte, error)
func (CopyBothResponse) MarshalJSON() ([]byte, error)
func (*CopyBothResponse) UnmarshalJSON(data []byte) error

type CopyData struct{ Data []byte }

func (*CopyData) Backend()
func (*CopyData) Frontend()
func (*CopyData) Decode(src []byte) error
func (*CopyData) Encode(dst []byte) ([]byte, error)
func (CopyData) MarshalJSON() ([]byte, error)
func (*CopyData) UnmarshalJSON(data []byte) error

type CopyDone struct{}

func (*CopyDone) Backend()
func (*CopyDone) Frontend()
func (*CopyDone) Decode(src []byte) error
func (*CopyDone) Encode(dst []byte) ([]byte, error)
func (CopyDone) MarshalJSON() ([]byte, error)

type CopyFail struct{ Message string }

func (*CopyFail) Frontend()
func (*CopyFail) Decode(src []byte) error
func (*CopyFail) Encode(dst []byte) ([]byte, error)
func (CopyFail) MarshalJSON() ([]byte, error)

type CopyInResponse struct {
	OverallFormat     byte
	ColumnFormatCodes []uint16
}

func (*CopyInResponse) Backend()
func (*CopyInResponse) Decode(src []byte) error
func (*CopyInResponse) Encode(dst []byte) ([]byte, error)
func (CopyInResponse) MarshalJSON() ([]byte, error)
func (*CopyInResponse) UnmarshalJSON(data []byte) error

type CopyOutResponse struct {
	OverallFormat     byte
	ColumnFormatCodes []uint16
}

func (*CopyOutResponse) Backend()
func (*CopyOutResponse) Decode(src []byte) error
func (*CopyOutResponse) Encode(dst []byte) ([]byte, error)
func (CopyOutResponse) MarshalJSON() ([]byte, error)
func (*CopyOutResponse) UnmarshalJSON(data []byte) error

type DataRow struct{ Values [][]byte }

func (*DataRow) Backend()
func (*DataRow) Decode(src []byte) error
func (*DataRow) Encode(dst []byte) ([]byte, error)
func (DataRow) MarshalJSON() ([]byte, error)
func (*DataRow) UnmarshalJSON(data []byte) error

type Describe struct {
	ObjectType byte
	Name       string
}

func (*Describe) Frontend()
func (*Describe) Decode(src []byte) error
func (*Describe) Encode(dst []byte) ([]byte, error)
func (Describe) MarshalJSON() ([]byte, error)
func (*Describe) UnmarshalJSON(data []byte) error

type EmptyQueryResponse struct{}

func (*EmptyQueryResponse) Backend()
func (*EmptyQueryResponse) Decode(src []byte) error
func (*EmptyQueryResponse) Encode(dst []byte) ([]byte, error)
func (EmptyQueryResponse) MarshalJSON() ([]byte, error)

type ErrorResponse struct {
	Severity            string
	SeverityUnlocalized string
	Code                string
	Message             string
	Detail              string
	Hint                string
	Position            int32
	InternalPosition    int32
	InternalQuery       string
	Where               string
	SchemaName          string
	TableName           string
	ColumnName          string
	DataTypeName        string
	ConstraintName      string
	File                string
	Line                int32
	Routine             string
	UnknownFields       map[byte]string
}

func (*ErrorResponse) Backend()
func (*ErrorResponse) Decode(src []byte) error
func (*ErrorResponse) Encode(dst []byte) ([]byte, error)
func (*ErrorResponse) appendFields(dst []byte) []byte
func (ErrorResponse) MarshalJSON() ([]byte, error)
func (*ErrorResponse) UnmarshalJSON(data []byte) error

type ExceededMaxBodyLenErr struct {
	MaxExpectedBodyLen int
	ActualBodyLen      int
}

func (*ExceededMaxBodyLenErr) Error() string

type Execute struct {
	Portal  string
	MaxRows uint32
}

func (*Execute) Frontend()
func (*Execute) Decode(src []byte) error
func (*Execute) Encode(dst []byte) ([]byte, error)
func (Execute) MarshalJSON() ([]byte, error)

type FieldDescription struct {
	Name                 []byte
	TableOID             uint32
	TableAttributeNumber uint16
	DataTypeOID          uint32
	DataTypeSize         int16
	TypeModifier         int32
	Format               int16
}

func (FieldDescription) MarshalJSON() ([]byte, error)

type Flush struct{}

func (*Flush) Frontend()
func (*Flush) Decode(src []byte) error
func (*Flush) Encode(dst []byte) ([]byte, error)
func (Flush) MarshalJSON() ([]byte, error)

type Frontend struct {
	cr                              *chunkReader
	w                               p0.Writer
	tracer                          *tracer
	wbuf                            []byte
	encodeError                     error
	authenticationOk                AuthenticationOk
	authenticationCleartextPassword AuthenticationCleartextPassword
	authenticationMD5Password       AuthenticationMD5Password
	authenticationGSS               AuthenticationGSS
	authenticationGSSContinue       AuthenticationGSSContinue
	authenticationSASL              AuthenticationSASL
	authenticationSASLContinue      AuthenticationSASLContinue
	authenticationSASLFinal         AuthenticationSASLFinal
	backendKeyData                  BackendKeyData
	bindComplete                    BindComplete
	closeComplete                   CloseComplete
	commandComplete                 CommandComplete
	copyBothResponse                CopyBothResponse
	copyData                        CopyData
	copyInResponse                  CopyInResponse
	copyOutResponse                 CopyOutResponse
	copyDone                        CopyDone
	dataRow                         DataRow
	emptyQueryResponse              EmptyQueryResponse
	errorResponse                   ErrorResponse
	functionCallResponse            FunctionCallResponse
	noData                          NoData
	noticeResponse                  NoticeResponse
	notificationResponse            NotificationResponse
	parameterDescription            ParameterDescription
	parameterStatus                 ParameterStatus
	parseComplete                   ParseComplete
	readyForQuery                   ReadyForQuery
	rowDescription                  RowDescription
	portalSuspended                 PortalSuspended
	bodyLen                         int
	maxBodyLen                      int
	msgType                         byte
	partialMsg                      bool
	authType                        uint32
}

func (*Frontend) Send(msg FrontendMessage)
func (*Frontend) Flush() error
func (*Frontend) Trace(w p0.Writer, options TracerOptions)
func (*Frontend) Untrace()
func (*Frontend) SendBind(msg *Bind)
func (*Frontend) SendParse(msg *Parse)
func (*Frontend) SendClose(msg *Close)
func (*Frontend) SendDescribe(msg *Describe)
func (*Frontend) SendExecute(msg *Execute)
func (*Frontend) SendSync(msg *Sync)
func (*Frontend) SendQuery(msg *Query)
func (*Frontend) SendUnbufferedEncodedCopyData(msg []byte) error
func (*Frontend) Receive() (BackendMessage, error)
func (*Frontend) findAuthenticationMessageType(src []byte) (BackendMessage, error)
func (*Frontend) GetAuthType() uint32
func (*Frontend) ReadBufferLen() int
func (*Frontend) SetMaxBodyLen(maxBodyLen int)

type FrontendMessage interface {
	Frontend()
	Message
}
type FunctionCall struct {
	Function         uint32
	ArgFormatCodes   []uint16
	Arguments        [][]byte
	ResultFormatCode uint16
}

func (*FunctionCall) Frontend()
func (*FunctionCall) Decode(src []byte) error
func (*FunctionCall) Encode(dst []byte) ([]byte, error)

type FunctionCallResponse struct{ Result []byte }

func (*FunctionCallResponse) Backend()
func (*FunctionCallResponse) Decode(src []byte) error
func (*FunctionCallResponse) Encode(dst []byte) ([]byte, error)
func (FunctionCallResponse) MarshalJSON() ([]byte, error)
func (*FunctionCallResponse) UnmarshalJSON(data []byte) error

type GSSEncRequest struct{}

func (*GSSEncRequest) Frontend()
func (*GSSEncRequest) Decode(src []byte) error
func (*GSSEncRequest) Encode(dst []byte) ([]byte, error)
func (GSSEncRequest) MarshalJSON() ([]byte, error)

type GSSResponse struct{ Data []byte }

func (*GSSResponse) Frontend()
func (*GSSResponse) Decode(data []byte) error
func (*GSSResponse) Encode(dst []byte) ([]byte, error)
func (*GSSResponse) MarshalJSON() ([]byte, error)
func (*GSSResponse) UnmarshalJSON(data []byte) error

type Message interface {
	Decode(data []byte) error
	Encode(dst []byte) ([]byte, error)
}

func NewBackend(r p0.Reader, w p0.Writer) *Backend
func NewFrontend(r p0.Reader, w p0.Writer) *Frontend

type NoData struct{}

func (*NoData) Backend()
func (*NoData) Decode(src []byte) error
func (*NoData) Encode(dst []byte) ([]byte, error)
func (NoData) MarshalJSON() ([]byte, error)

type NoticeResponse struct {
	Severity            string
	SeverityUnlocalized string
	Code                string
	Message             string
	Detail              string
	Hint                string
	Position            int32
	InternalPosition    int32
	InternalQuery       string
	Where               string
	SchemaName          string
	TableName           string
	ColumnName          string
	DataTypeName        string
	ConstraintName      string
	File                string
	Line                int32
	Routine             string
	UnknownFields       map[byte]string
}

func (*NoticeResponse) Backend()
func (*NoticeResponse) Decode(src []byte) error
func (*NoticeResponse) Encode(dst []byte) ([]byte, error)

type NotificationResponse struct {
	PID     uint32
	Channel string
	Payload string
}

func (*NotificationResponse) Backend()
func (*NotificationResponse) Decode(src []byte) error
func (*NotificationResponse) Encode(dst []byte) ([]byte, error)
func (NotificationResponse) MarshalJSON() ([]byte, error)

type ParameterDescription struct{ ParameterOIDs []uint32 }

func (*ParameterDescription) Backend()
func (*ParameterDescription) Decode(src []byte) error
func (*ParameterDescription) Encode(dst []byte) ([]byte, error)
func (ParameterDescription) MarshalJSON() ([]byte, error)

type ParameterStatus struct {
	Name  string
	Value string
}

func (*ParameterStatus) Backend()
func (*ParameterStatus) Decode(src []byte) error
func (*ParameterStatus) Encode(dst []byte) ([]byte, error)
func (ParameterStatus) MarshalJSON() ([]byte, error)

type Parse struct {
	Name          string
	Query         string
	ParameterOIDs []uint32
}

func (*Parse) Frontend()
func (*Parse) Decode(src []byte) error
func (*Parse) Encode(dst []byte) ([]byte, error)
func (Parse) MarshalJSON() ([]byte, error)

type ParseComplete struct{}

func (*ParseComplete) Backend()
func (*ParseComplete) Decode(src []byte) error
func (*ParseComplete) Encode(dst []byte) ([]byte, error)
func (ParseComplete) MarshalJSON() ([]byte, error)

type PasswordMessage struct{ Password string }

func (*PasswordMessage) Frontend()
func (*PasswordMessage) InitialResponse()
func (*PasswordMessage) Decode(src []byte) error
func (*PasswordMessage) Encode(dst []byte) ([]byte, error)
func (PasswordMessage) MarshalJSON() ([]byte, error)

type PortalSuspended struct{}

func (*PortalSuspended) Backend()
func (*PortalSuspended) Decode(src []byte) error
func (*PortalSuspended) Encode(dst []byte) ([]byte, error)
func (PortalSuspended) MarshalJSON() ([]byte, error)

const ProtocolVersionNumber = 196608

type Query struct{ String string }

func (*Query) Frontend()
func (*Query) Decode(src []byte) error
func (*Query) Encode(dst []byte) ([]byte, error)
func (Query) MarshalJSON() ([]byte, error)

type ReadyForQuery struct{ TxStatus byte }

func (*ReadyForQuery) Backend()
func (*ReadyForQuery) Decode(src []byte) error
func (*ReadyForQuery) Encode(dst []byte) ([]byte, error)
func (ReadyForQuery) MarshalJSON() ([]byte, error)
func (*ReadyForQuery) UnmarshalJSON(data []byte) error

type RowDescription struct{ Fields []FieldDescription }

func (*RowDescription) Backend()
func (*RowDescription) Decode(src []byte) error
func (*RowDescription) Encode(dst []byte) ([]byte, error)
func (RowDescription) MarshalJSON() ([]byte, error)
func (*RowDescription) UnmarshalJSON(data []byte) error

type SASLInitialResponse struct {
	AuthMechanism string
	Data          []byte
}

func (*SASLInitialResponse) Frontend()
func (*SASLInitialResponse) Decode(src []byte) error
func (*SASLInitialResponse) Encode(dst []byte) ([]byte, error)
func (SASLInitialResponse) MarshalJSON() ([]byte, error)
func (*SASLInitialResponse) UnmarshalJSON(data []byte) error

type SASLResponse struct{ Data []byte }

func (*SASLResponse) Frontend()
func (*SASLResponse) Decode(src []byte) error
func (*SASLResponse) Encode(dst []byte) ([]byte, error)
func (SASLResponse) MarshalJSON() ([]byte, error)
func (*SASLResponse) UnmarshalJSON(data []byte) error

type SSLRequest struct{}

func (*SSLRequest) Frontend()
func (*SSLRequest) Decode(src []byte) error
func (*SSLRequest) Encode(dst []byte) ([]byte, error)
func (SSLRequest) MarshalJSON() ([]byte, error)

type StartupMessage struct {
	ProtocolVersion uint32
	Parameters      map[string]string
}

func (*StartupMessage) Frontend()
func (*StartupMessage) Decode(src []byte) error
func (*StartupMessage) Encode(dst []byte) ([]byte, error)
func (StartupMessage) MarshalJSON() ([]byte, error)

type Sync struct{}

func (*Sync) Frontend()
func (*Sync) Decode(src []byte) error
func (*Sync) Encode(dst []byte) ([]byte, error)
func (Sync) MarshalJSON() ([]byte, error)

type Terminate struct{}

func (*Terminate) Frontend()
func (*Terminate) Decode(src []byte) error
func (*Terminate) Encode(dst []byte) ([]byte, error)
func (Terminate) MarshalJSON() ([]byte, error)

const TextFormat = 0

type TracerOptions struct {
	SuppressTimestamps bool
	RegressMode        bool
}
type chunkReader struct {
	r          p0.Reader
	buf        *[]byte
	rp         int
	wp         int
	minBufSize int
}

func (*chunkReader) Next(n int) (buf []byte, err error)

type tracer struct {
	TracerOptions
	mux p1.Mutex
	w   p0.Writer
	buf *p2.Buffer
}

func (*tracer) traceMessage(sender byte, encodedLen int32, msg Message)
func (*tracer) traceAuthenticationCleartextPassword(sender byte, encodedLen int32, msg *AuthenticationCleartextPassword)
func (*tracer) traceAuthenticationGSS(sender byte, encodedLen int32, msg *AuthenticationGSS)
func (*tracer) traceAuthenticationGSSContinue(sender byte, encodedLen int32, msg *AuthenticationGSSContinue)
func (*tracer) traceAuthenticationMD5Password(sender byte, encodedLen int32, msg *AuthenticationMD5Password)
func (*tracer) traceAuthenticationOk(sender byte, encodedLen int32, msg *AuthenticationOk)
func (*tracer) traceAuthenticationSASL(sender byte, encodedLen int32, msg *AuthenticationSASL)
func (*tracer) traceAuthenticationSASLContinue(sender byte, encodedLen int32, msg *AuthenticationSASLContinue)
func (*tracer) traceAuthenticationSASLFinal(sender byte, encodedLen int32, msg *AuthenticationSASLFinal)
func (*tracer) traceBackendKeyData(sender byte, encodedLen int32, msg *BackendKeyData)
func (*tracer) traceBind(sender byte, encodedLen int32, msg *Bind)
func (*tracer) traceBindComplete(sender byte, encodedLen int32, msg *BindComplete)
func (*tracer) traceCancelRequest(sender byte, encodedLen int32, msg *CancelRequest)
func (*tracer) traceClose(sender byte, encodedLen int32, msg *Close)
func (*tracer) traceCloseComplete(sender byte, encodedLen int32, msg *CloseComplete)
func (*tracer) traceCommandComplete(sender byte, encodedLen int32, msg *CommandComplete)
func (*tracer) traceCopyBothResponse(sender byte, encodedLen int32, msg *CopyBothResponse)
func (*tracer) traceCopyData(sender byte, encodedLen int32, msg *CopyData)
func (*tracer) traceCopyDone(sender byte, encodedLen int32, msg *CopyDone)
func (*tracer) traceCopyFail(sender byte, encodedLen int32, msg *CopyFail)
func (*tracer) traceCopyInResponse(sender byte, encodedLen int32, msg *CopyInResponse)
func (*tracer) traceCopyOutResponse(sender byte, encodedLen int32, msg *CopyOutResponse)
func (*tracer) traceDataRow(sender byte, encodedLen int32, msg *DataRow)
func (*tracer) traceDescribe(sender byte, encodedLen int32, msg *Describe)
func (*tracer) traceEmptyQueryResponse(sender byte, encodedLen int32, msg *EmptyQueryResponse)
func (*tracer) traceErrorResponse(sender byte, encodedLen int32, msg *ErrorResponse)
func (*tracer) TraceQueryute(sender byte, encodedLen int32, msg *Execute)
func (*tracer) traceFlush(sender byte, encodedLen int32, msg *Flush)
func (*tracer) traceFunctionCall(sender byte, encodedLen int32, msg *FunctionCall)
func (*tracer) traceFunctionCallResponse(sender byte, encodedLen int32, msg *FunctionCallResponse)
func (*tracer) traceGSSEncRequest(sender byte, encodedLen int32, msg *GSSEncRequest)
func (*tracer) traceNoData(sender byte, encodedLen int32, msg *NoData)
func (*tracer) traceNoticeResponse(sender byte, encodedLen int32, msg *NoticeResponse)
func (*tracer) traceNotificationResponse(sender byte, encodedLen int32, msg *NotificationResponse)
func (*tracer) traceParameterDescription(sender byte, encodedLen int32, msg *ParameterDescription)
func (*tracer) traceParameterStatus(sender byte, encodedLen int32, msg *ParameterStatus)
func (*tracer) traceParse(sender byte, encodedLen int32, msg *Parse)
func (*tracer) traceParseComplete(sender byte, encodedLen int32, msg *ParseComplete)
func (*tracer) tracePortalSuspended(sender byte, encodedLen int32, msg *PortalSuspended)
func (*tracer) traceQuery(sender byte, encodedLen int32, msg *Query)
func (*tracer) traceReadyForQuery(sender byte, encodedLen int32, msg *ReadyForQuery)
func (*tracer) traceRowDescription(sender byte, encodedLen int32, msg *RowDescription)
func (*tracer) traceSSLRequest(sender byte, encodedLen int32, msg *SSLRequest)
func (*tracer) traceStartupMessage(sender byte, encodedLen int32, msg *StartupMessage)
func (*tracer) traceSync(sender byte, encodedLen int32, msg *Sync)
func (*tracer) traceTerminate(sender byte, encodedLen int32, msg *Terminate)
func (*tracer) writeTrace(sender byte, encodedLen int32, msgType string, writeDetails func())
