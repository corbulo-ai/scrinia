// Declarations of github.com/gofiber/fiber/v2/internal/schema at v2.52.16 (declarations only, no body).

package schema

import (
	p2 "encoding"
	p0 "reflect"
	p1 "sync"
)

type ConversionError struct {
	Key   string
	Type  p0.Type
	Index int
	Err   error
}

func (ConversionError) Error() string

type Converter func(string) p0.Value
type Decoder struct {
	cache             *cache
	zeroEmpty         bool
	ignoreUnknownKeys bool
}

func (*Decoder) SetAliasTag(tag string)
func (*Decoder) ZeroEmpty(z bool)
func (*Decoder) IgnoreUnknownKeys(i bool)
func (*Decoder) RegisterConverter(value interface{}, converterFunc Converter)
func (*Decoder) Decode(dst interface{}, src map[string][]string) (err error)
func (*Decoder) checkRequired(t p0.Type, src map[string][]string) MultiError
func (*Decoder) findRequiredFields(t p0.Type, canonicalPrefix string, searchPrefix string) (map[string][]fieldWithPrefix, MultiError)
func (*Decoder) decode(v p0.Value, path string, parts []pathPart, values []string) error

type EmptyFieldError struct{ Key string }

func (EmptyFieldError) Error() string

type Encoder struct {
	cache  *cache
	regenc map[p0.Type]encoderFunc
}

func (*Encoder) Encode(src interface{}, dst map[string][]string) error
func (*Encoder) RegisterEncoder(value interface{}, encoder func(p0.Value) string)
func (*Encoder) SetAliasTag(tag string)
func (*Encoder) encode(v p0.Value, dst map[string][]string) error

type MultiError map[string]error

func (MultiError) Error() string
func (MultiError) merge(errors MultiError)
func NewDecoder() *Decoder
func NewEncoder() *Encoder

type UnknownKeyError struct{ Key string }

func (UnknownKeyError) Error() string

type cache struct {
	l       p1.RWMutex
	m       map[p0.Type]*structInfo
	regconv map[p0.Type]Converter
	tag     string
}

func (*cache) registerConverter(value interface{}, converterFunc Converter)
func (*cache) parsePath(p string, t p0.Type) ([]pathPart, error)
func (*cache) get(t p0.Type) *structInfo
func (*cache) create(t p0.Type, parentAlias string) *structInfo
func (*cache) createField(field p0.StructField, parentAlias string) *fieldInfo
func (*cache) converter(t p0.Type) Converter

type encoderFunc func(p0.Value) string
type fieldInfo struct {
	typ              p0.Type
	name             string
	alias            string
	canonicalAlias   string
	unmarshalerInfo  unmarshaler
	isSliceOfStructs bool
	isAnonymous      bool
	isRequired       bool
}

func (*fieldInfo) paths(prefix string) []string

type fieldWithPrefix struct {
	*fieldInfo
	prefix string
}
type pathPart struct {
	field *fieldInfo
	path  []string
	index int
}
type structInfo struct{ fields []*fieldInfo }

func (*structInfo) get(alias string) *fieldInfo

type unmarshaler struct {
	Unmarshaler       p2.TextUnmarshaler
	IsValid           bool
	IsPtr             bool
	IsSliceElement    bool
	IsSliceElementPtr bool
}
