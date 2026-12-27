// Declarations of github.com/gofiber/fiber/v2/utils at v2.52.16 (declarations only, no body).

package utils

import (
	p1 "net"
	p0 "testing"
)

func AddTrailingSlash(s string) string
func AssertEqual(tb p0.TB, expected interface{}, actual interface{}, description ...string)
func ByteSize(bytes uint64) string
func ConvertToBytes(humanReadableString string) int
func CopyBytes(b []byte) []byte
func CopyString(s string) string
func EqualFold(b string, s string) bool
func EqualFoldBytes(b []byte, s []byte) bool
func FunctionName(fn interface{}) string
func GetArgument(arg string) bool
func GetBytes(s string) []byte
func GetMIME(extension string) string
func GetString(b []byte) string
func ImmutableString(s string) string
func IncrementIPRange(ip p1.IP)
func IsIPv4(s string) bool
func IsIPv6(s string) bool

type JSONMarshal func(v interface{}) ([]byte, error)
type JSONUnmarshal func(data []byte, v interface{}) error

const MIMEOctetStream = "application/octet-stream"

func ParseVendorSpecificContentType(cType string) string
func StartTimeStampUpdater()
func StatusMessage(status int) string

var Timestamp uint32

func ToLower(b string) string
func ToLowerBytes(b []byte) []byte
func ToString(arg interface{}, timeFormat ...string) string
func ToUpper(b string) string
func ToUpperBytes(b []byte) []byte
func Trim(s string, cutset byte) string
func TrimBytes(b []byte, cutset byte) []byte
func TrimLeft(s string, cutset byte) string
func TrimLeftBytes(b []byte, cutset byte) []byte
func TrimRight(s string, cutset byte) string
func TrimRightBytes(b []byte, cutset byte) []byte
func UUID() string
func UUIDv4() string
func UnsafeBytes(s string) []byte
func UnsafeString(b []byte) string

type XMLMarshal func(v interface{}) ([]byte, error)
