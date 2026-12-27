// Declarations of github.com/jackc/pgx/v5/pgtype at v5.8.0 (declarations only, no body).

package pgtype

import (
	p3 "database/sql"
	p0 "database/sql/driver"
	p5 "math/big"
	p4 "net/netip"
	p2 "reflect"
	p1 "time"
)

const ACLItemArrayOID = 1034
const ACLItemOID = 1033

type Array[T any] struct {
	Elements []T
	Dims     []ArrayDimension
	Valid    bool
}

func (Array[T]) Dimensions() []ArrayDimension
func (Array[T]) Index(i int) any
func (Array[T]) IndexType() any
func (*Array[T]) SetDimensions(dimensions []ArrayDimension) error
func (Array[T]) ScanIndex(i int) any
func (Array[T]) ScanIndexType() any

type ArrayCodec struct{ ElementType *Type }

func (*ArrayCodec) FormatSupported(format int16) bool
func (*ArrayCodec) PreferredFormat() int16
func (*ArrayCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*ArrayCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*ArrayCodec) decodeBinary(m *Map, arrayOID uint32, src []byte, array ArraySetter) error
func (*ArrayCodec) decodeText(m *Map, arrayOID uint32, src []byte, array ArraySetter) error
func (*ArrayCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*ArrayCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type ArrayDimension struct {
	Length     int32
	LowerBound int32
}
type ArrayGetter interface {
	Dimensions() []ArrayDimension
	Index(i int) any
	IndexType() any
}
type ArraySetter interface {
	ScanIndex(i int) any
	ScanIndexType() any
	SetDimensions(dimensions []ArrayDimension) error
}

const BPCharArrayOID = 1014
const BPCharOID = 1042
const BinaryFormatCode = 1
const BitArrayOID = 1561
const BitOID = 1560

type Bits struct {
	Bytes []byte
	Len   int32
	Valid bool
}

func (*Bits) ScanBits(v Bits) error
func (Bits) BitsValue() (Bits, error)
func (*Bits) Scan(src any) error
func (Bits) Value() (p0.Value, error)

type BitsCodec struct{}

func (BitsCodec) FormatSupported(format int16) bool
func (BitsCodec) PreferredFormat() int16
func (BitsCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (BitsCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (BitsCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (BitsCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type BitsScanner interface{ ScanBits(v Bits) error }
type BitsValuer interface{ BitsValue() (Bits, error) }
type Bool struct {
	Bool  bool
	Valid bool
}

func (*Bool) ScanBool(v Bool) error
func (Bool) BoolValue() (Bool, error)
func (*Bool) Scan(src any) error
func (Bool) Value() (p0.Value, error)
func (Bool) MarshalJSON() ([]byte, error)
func (*Bool) UnmarshalJSON(b []byte) error

const BoolArrayOID = 1000

type BoolCodec struct{}

func (BoolCodec) FormatSupported(format int16) bool
func (BoolCodec) PreferredFormat() int16
func (BoolCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (BoolCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (BoolCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (BoolCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const BoolOID = 16

type BoolScanner interface{ ScanBool(v Bool) error }
type BoolValuer interface{ BoolValue() (Bool, error) }
type BoundType byte

func (BoundType) String() string

type Box struct {
	P     [2]Vec2
	Valid bool
}

func (*Box) ScanBox(v Box) error
func (Box) BoxValue() (Box, error)
func (*Box) Scan(src any) error
func (Box) Value() (p0.Value, error)

const BoxArrayOID = 1020

type BoxCodec struct{}

func (BoxCodec) FormatSupported(format int16) bool
func (BoxCodec) PreferredFormat() int16
func (BoxCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (BoxCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (BoxCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (BoxCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const BoxOID = 603

type BoxScanner interface{ ScanBox(v Box) error }
type BoxValuer interface{ BoxValue() (Box, error) }

const ByteaArrayOID = 1001

type ByteaCodec struct{}

func (ByteaCodec) FormatSupported(format int16) bool
func (ByteaCodec) PreferredFormat() int16
func (ByteaCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (ByteaCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (ByteaCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (ByteaCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const ByteaOID = 17

type BytesScanner interface{ ScanBytes(v []byte) error }
type BytesValuer interface{ BytesValue() ([]byte, error) }

const CIDArrayOID = 1012
const CIDOID = 29
const CIDRArrayOID = 651
const CIDROID = 650

type Circle struct {
	P     Vec2
	R     float64
	Valid bool
}

func (*Circle) ScanCircle(v Circle) error
func (Circle) CircleValue() (Circle, error)
func (*Circle) Scan(src any) error
func (Circle) Value() (p0.Value, error)

const CircleArrayOID = 719

type CircleCodec struct{}

func (CircleCodec) FormatSupported(format int16) bool
func (CircleCodec) PreferredFormat() int16
func (CircleCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (CircleCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (CircleCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (CircleCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const CircleOID = 718

type CircleScanner interface{ ScanCircle(v Circle) error }
type CircleValuer interface{ CircleValue() (Circle, error) }
type Codec interface {
	DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
	DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)
	FormatSupported(int16) bool
	PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
	PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
	PreferredFormat() int16
}
type CompositeBinaryBuilder struct {
	m          *Map
	buf        []byte
	startIdx   int
	fieldCount uint32
	err        error
}

func (*CompositeBinaryBuilder) AppendValue(oid uint32, field any)
func (*CompositeBinaryBuilder) Finish() ([]byte, error)

type CompositeBinaryScanner struct {
	m          *Map
	rp         int
	src        []byte
	fieldCount int32
	fieldBytes []byte
	fieldOID   uint32
	err        error
}

func (*CompositeBinaryScanner) Next() bool
func (*CompositeBinaryScanner) FieldCount() int
func (*CompositeBinaryScanner) Bytes() []byte
func (*CompositeBinaryScanner) OID() uint32
func (*CompositeBinaryScanner) Err() error

type CompositeCodec struct{ Fields []CompositeCodecField }

func (*CompositeCodec) FormatSupported(format int16) bool
func (*CompositeCodec) PreferredFormat() int16
func (*CompositeCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*CompositeCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*CompositeCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*CompositeCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type CompositeCodecField struct {
	Name string
	Type *Type
}
type CompositeFields []any

func (CompositeFields) SkipUnderlyingTypePlan()
func (CompositeFields) IsNull() bool
func (CompositeFields) Index(i int) any
func (CompositeFields) ScanNull() error
func (CompositeFields) ScanIndex(i int) any

type CompositeIndexGetter interface {
	Index(i int) any
	IsNull() bool
}
type CompositeIndexScanner interface {
	ScanIndex(i int) any
	ScanNull() error
}
type CompositeTextBuilder struct {
	m          *Map
	buf        []byte
	startIdx   int
	fieldCount uint32
	err        error
	fieldBuf   [32]byte
}

func (*CompositeTextBuilder) AppendValue(oid uint32, field any)
func (*CompositeTextBuilder) Finish() ([]byte, error)

type CompositeTextScanner struct {
	m          *Map
	rp         int
	src        []byte
	fieldBytes []byte
	err        error
}

func (*CompositeTextScanner) Next() bool
func (*CompositeTextScanner) Bytes() []byte
func (*CompositeTextScanner) Err() error

type Date struct {
	Time             p1.Time
	InfinityModifier InfinityModifier
	Valid            bool
}

func (*Date) ScanDate(v Date) error
func (Date) DateValue() (Date, error)
func (*Date) Scan(src any) error
func (Date) Value() (p0.Value, error)
func (Date) MarshalJSON() ([]byte, error)
func (*Date) UnmarshalJSON(b []byte) error

const DateArrayOID = 1182

type DateCodec struct{}

func (DateCodec) FormatSupported(format int16) bool
func (DateCodec) PreferredFormat() int16
func (DateCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (DateCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (DateCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (DateCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const DateOID = 1082

type DateScanner interface{ ScanDate(v Date) error }
type DateValuer interface{ DateValue() (Date, error) }

const DatemultirangeArrayOID = 6155
const DatemultirangeOID = 4535
const DaterangeArrayOID = 3913
const DaterangeOID = 3912

type DriverBytes []byte

func (*DriverBytes) ScanBytes(v []byte) error

const Empty BoundType = 69

type EncodePlan interface {
	Encode(value any, buf []byte) (newBuf []byte, err error)
}
type EnumCodec struct{ membersMap map[string]string }

func (EnumCodec) FormatSupported(format int16) bool
func (EnumCodec) PreferredFormat() int16
func (EnumCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*EnumCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*EnumCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*EnumCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)
func (*EnumCodec) lookupAndCacheString(src []byte) string

var ErrScanTargetTypeChanged error

const Exclusive BoundType = 101
const Finite InfinityModifier = 0

type FlatArray[T any] []T

func (FlatArray[T]) Dimensions() []ArrayDimension
func (FlatArray[T]) Index(i int) any
func (FlatArray[T]) IndexType() any
func (*FlatArray[T]) SetDimensions(dimensions []ArrayDimension) error
func (FlatArray[T]) ScanIndex(i int) any
func (FlatArray[T]) ScanIndexType() any

type Float4 struct {
	Float32 float32
	Valid   bool
}

func (*Float4) ScanFloat64(n Float8) error
func (Float4) Float64Value() (Float8, error)
func (*Float4) ScanInt64(n Int8) error
func (Float4) Int64Value() (Int8, error)
func (*Float4) Scan(src any) error
func (Float4) Value() (p0.Value, error)
func (Float4) MarshalJSON() ([]byte, error)
func (*Float4) UnmarshalJSON(b []byte) error

const Float4ArrayOID = 1021

type Float4Codec struct{}

func (Float4Codec) FormatSupported(format int16) bool
func (Float4Codec) PreferredFormat() int16
func (Float4Codec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (Float4Codec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (Float4Codec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (Float4Codec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const Float4OID = 700

type Float64Scanner interface{ ScanFloat64(Float8) error }
type Float64Valuer interface{ Float64Value() (Float8, error) }
type Float8 struct {
	Float64 float64
	Valid   bool
}

func (*Float8) ScanFloat64(n Float8) error
func (Float8) Float64Value() (Float8, error)
func (*Float8) ScanInt64(n Int8) error
func (Float8) Int64Value() (Int8, error)
func (*Float8) Scan(src any) error
func (Float8) Value() (p0.Value, error)
func (Float8) MarshalJSON() ([]byte, error)
func (*Float8) UnmarshalJSON(b []byte) error

const Float8ArrayOID = 1022

type Float8Codec struct{}

func (Float8Codec) FormatSupported(format int16) bool
func (Float8Codec) PreferredFormat() int16
func (Float8Codec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (Float8Codec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (Float8Codec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (Float8Codec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const Float8OID = 701

func GetAssignToDstType(dst any) (any, bool)

type Hstore map[string]*string

func (*Hstore) ScanHstore(v Hstore) error
func (Hstore) HstoreValue() (Hstore, error)
func (*Hstore) Scan(src any) error
func (Hstore) Value() (p0.Value, error)

type HstoreCodec struct{}

func (HstoreCodec) FormatSupported(format int16) bool
func (HstoreCodec) PreferredFormat() int16
func (HstoreCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (HstoreCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (HstoreCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (HstoreCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type HstoreScanner interface{ ScanHstore(v Hstore) error }
type HstoreValuer interface{ HstoreValue() (Hstore, error) }

const Inclusive BoundType = 105
const InetArrayOID = 1041

type InetCodec struct{}

func (InetCodec) FormatSupported(format int16) bool
func (InetCodec) PreferredFormat() int16
func (InetCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (InetCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (InetCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (InetCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const InetOID = 869
const Infinity InfinityModifier = 1

type InfinityModifier int8

func (InfinityModifier) String() string

type Int2 struct {
	Int16 int16
	Valid bool
}

func (*Int2) ScanInt64(n Int8) error
func (Int2) Int64Value() (Int8, error)
func (*Int2) Scan(src any) error
func (Int2) Value() (p0.Value, error)
func (Int2) MarshalJSON() ([]byte, error)
func (*Int2) UnmarshalJSON(b []byte) error

const Int2ArrayOID = 1005

type Int2Codec struct{}

func (Int2Codec) FormatSupported(format int16) bool
func (Int2Codec) PreferredFormat() int16
func (Int2Codec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (Int2Codec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (Int2Codec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (Int2Codec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const Int2OID = 21

type Int4 struct {
	Int32 int32
	Valid bool
}

func (*Int4) ScanInt64(n Int8) error
func (Int4) Int64Value() (Int8, error)
func (*Int4) Scan(src any) error
func (Int4) Value() (p0.Value, error)
func (Int4) MarshalJSON() ([]byte, error)
func (*Int4) UnmarshalJSON(b []byte) error

const Int4ArrayOID = 1007

type Int4Codec struct{}

func (Int4Codec) FormatSupported(format int16) bool
func (Int4Codec) PreferredFormat() int16
func (Int4Codec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (Int4Codec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (Int4Codec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (Int4Codec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const Int4OID = 23
const Int4multirangeArrayOID = 6150
const Int4multirangeOID = 4451
const Int4rangeArrayOID = 3905
const Int4rangeOID = 3904

type Int64Scanner interface{ ScanInt64(Int8) error }
type Int64Valuer interface{ Int64Value() (Int8, error) }
type Int8 struct {
	Int64 int64
	Valid bool
}

func (*Int8) ScanInt64(n Int8) error
func (Int8) Int64Value() (Int8, error)
func (*Int8) Scan(src any) error
func (Int8) Value() (p0.Value, error)
func (Int8) MarshalJSON() ([]byte, error)
func (*Int8) UnmarshalJSON(b []byte) error

const Int8ArrayOID = 1016

type Int8Codec struct{}

func (Int8Codec) FormatSupported(format int16) bool
func (Int8Codec) PreferredFormat() int16
func (Int8Codec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (Int8Codec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (Int8Codec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (Int8Codec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const Int8OID = 20
const Int8multirangeArrayOID = 6157
const Int8multirangeOID = 4536
const Int8rangeArrayOID = 3927
const Int8rangeOID = 3926

type Interval struct {
	Microseconds int64
	Days         int32
	Months       int32
	Valid        bool
}

func (*Interval) ScanInterval(v Interval) error
func (Interval) IntervalValue() (Interval, error)
func (*Interval) Scan(src any) error
func (Interval) Value() (p0.Value, error)

const IntervalArrayOID = 1187

type IntervalCodec struct{}

func (IntervalCodec) FormatSupported(format int16) bool
func (IntervalCodec) PreferredFormat() int16
func (IntervalCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (IntervalCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (IntervalCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (IntervalCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const IntervalOID = 1186

type IntervalScanner interface{ ScanInterval(v Interval) error }
type IntervalValuer interface{ IntervalValue() (Interval, error) }

const JSONArrayOID = 199
const JSONBArrayOID = 3807

type JSONBCodec struct {
	Marshal   func(v any) ([]byte, error)
	Unmarshal func(data []byte, v any) error
}

func (*JSONBCodec) FormatSupported(format int16) bool
func (*JSONBCodec) PreferredFormat() int16
func (*JSONBCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*JSONBCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*JSONBCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*JSONBCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const JSONBOID = 3802

type JSONCodec struct {
	Marshal   func(v any) ([]byte, error)
	Unmarshal func(data []byte, v any) error
}

func (*JSONCodec) FormatSupported(format int16) bool
func (*JSONCodec) PreferredFormat() int16
func (*JSONCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*JSONCodec) PlanScan(m *Map, oid uint32, formatCode int16, target any) ScanPlan
func (*JSONCodec) planScan(m *Map, oid uint32, formatCode int16, target any, depth int) ScanPlan
func (*JSONCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*JSONCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const JSONOID = 114
const JSONPathArrayOID = 4073
const JSONPathOID = 4072

type Line struct {
	A     float64
	B     float64
	C     float64
	Valid bool
}

func (*Line) ScanLine(v Line) error
func (Line) LineValue() (Line, error)
func (*Line) Set(src any) error
func (*Line) Scan(src any) error
func (Line) Value() (p0.Value, error)

const LineArrayOID = 629

type LineCodec struct{}

func (LineCodec) FormatSupported(format int16) bool
func (LineCodec) PreferredFormat() int16
func (LineCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (LineCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (LineCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (LineCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const LineOID = 628

type LineScanner interface{ ScanLine(v Line) error }
type LineValuer interface{ LineValue() (Line, error) }
type Lseg struct {
	P     [2]Vec2
	Valid bool
}

func (*Lseg) ScanLseg(v Lseg) error
func (Lseg) LsegValue() (Lseg, error)
func (*Lseg) Scan(src any) error
func (Lseg) Value() (p0.Value, error)

const LsegArrayOID = 1018

type LsegCodec struct{}

func (LsegCodec) FormatSupported(format int16) bool
func (LsegCodec) PreferredFormat() int16
func (LsegCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (LsegCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (LsegCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (LsegCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const LsegOID = 601

type LsegScanner interface{ ScanLseg(v Lseg) error }
type LsegValuer interface{ LsegValue() (Lseg, error) }
type LtreeCodec struct{}

func (LtreeCodec) FormatSupported(format int16) bool
func (LtreeCodec) PreferredFormat() int16
func (LtreeCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (LtreeCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (LtreeCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (LtreeCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const Macaddr8OID = 774
const MacaddrArrayOID = 1040

type MacaddrCodec struct{}

func (MacaddrCodec) FormatSupported(format int16) bool
func (MacaddrCodec) PreferredFormat() int16
func (MacaddrCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (MacaddrCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (MacaddrCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (MacaddrCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const MacaddrOID = 829

type Map struct {
	oidToType              map[uint32]*Type
	nameToType             map[string]*Type
	reflectTypeToName      map[p2.Type]string
	oidToFormatCode        map[uint32]int16
	reflectTypeToType      map[p2.Type]*Type
	memoizedEncodePlans    map[uint32]map[p2.Type][2]EncodePlan
	TryWrapEncodePlanFuncs []TryWrapEncodePlanFunc
	TryWrapScanPlanFuncs   []TryWrapScanPlanFunc
}

func (*Map) Copy() *Map
func (*Map) RegisterTypes(types []*Type)
func (*Map) RegisterType(t *Type)
func (*Map) RegisterDefaultPgType(value any, name string)
func (*Map) TypeForOID(oid uint32) (*Type, bool)
func (*Map) TypeForName(name string) (*Type, bool)
func (*Map) buildReflectTypeToType()
func (*Map) TypeForValue(v any) (*Type, bool)
func (*Map) FormatCodeForOID(oid uint32) int16
func (*Map) PlanScan(oid uint32, formatCode int16, target any) ScanPlan
func (*Map) planScan(oid uint32, formatCode int16, target any, depth int) ScanPlan
func (*Map) Scan(oid uint32, formatCode int16, src []byte, dst any) error
func (*Map) PlanEncode(oid uint32, format int16, value any) EncodePlan
func (*Map) planEncodeDepth(oid uint32, format int16, value any, depth int) EncodePlan
func (*Map) planEncode(oid uint32, format int16, value any, depth int) EncodePlan
func (*Map) Encode(oid uint32, formatCode int16, value any, buf []byte) (newBuf []byte, err error)
func (*Map) SQLScanner(v any) p3.Scanner

type Multirange[T RangeValuer] []T

func (Multirange[T]) IsNull() bool
func (Multirange[T]) Len() int
func (Multirange[T]) Index(i int) any
func (Multirange[T]) IndexType() any
func (*Multirange[T]) ScanNull() error
func (*Multirange[T]) SetLen(n int) error
func (Multirange[T]) ScanIndex(i int) any
func (Multirange[T]) ScanIndexType() any

type MultirangeCodec struct{ ElementType *Type }

func (*MultirangeCodec) FormatSupported(format int16) bool
func (*MultirangeCodec) PreferredFormat() int16
func (*MultirangeCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*MultirangeCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*MultirangeCodec) decodeBinary(m *Map, multirangeOID uint32, src []byte, multirange MultirangeSetter) error
func (*MultirangeCodec) decodeText(m *Map, multirangeOID uint32, src []byte, multirange MultirangeSetter) error
func (*MultirangeCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*MultirangeCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type MultirangeGetter interface {
	Index(i int) any
	IndexType() any
	IsNull() bool
	Len() int
}
type MultirangeSetter interface {
	ScanIndex(i int) any
	ScanIndexType() any
	ScanNull() error
	SetLen(n int) error
}

const NameArrayOID = 1003
const NameOID = 19
const NegativeInfinity InfinityModifier = -1

type NetipPrefixScanner interface{ ScanNetipPrefix(v p4.Prefix) error }
type NetipPrefixValuer interface{ NetipPrefixValue() (p4.Prefix, error) }

func NewCompositeBinaryBuilder(m *Map, buf []byte) *CompositeBinaryBuilder
func NewCompositeBinaryScanner(m *Map, src []byte) *CompositeBinaryScanner
func NewCompositeTextBuilder(m *Map, buf []byte) *CompositeTextBuilder
func NewCompositeTextScanner(m *Map, src []byte) *CompositeTextScanner
func NewMap() *Map
func NullAssignTo(dst any) error

type Numeric struct {
	Int              *p5.Int
	Exp              int32
	NaN              bool
	InfinityModifier InfinityModifier
	Valid            bool
}

func (*Numeric) ScanNumeric(v Numeric) error
func (Numeric) NumericValue() (Numeric, error)
func (Numeric) Float64Value() (Float8, error)
func (*Numeric) ScanInt64(v Int8) error
func (Numeric) Int64Value() (Int8, error)
func (*Numeric) ScanScientific(src string) error
func (*Numeric) toBigInt() (*p5.Int, error)
func (*Numeric) Scan(src any) error
func (Numeric) Value() (p0.Value, error)
func (Numeric) MarshalJSON() ([]byte, error)
func (*Numeric) UnmarshalJSON(src []byte) error
func (Numeric) numberTextBytes() []byte

const NumericArrayOID = 1231

type NumericCodec struct{}

func (NumericCodec) FormatSupported(format int16) bool
func (NumericCodec) PreferredFormat() int16
func (NumericCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (NumericCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (NumericCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (NumericCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const NumericOID = 1700

type NumericScanner interface{ ScanNumeric(v Numeric) error }
type NumericValuer interface{ NumericValue() (Numeric, error) }

const NummultirangeArrayOID = 6151
const NummultirangeOID = 4532
const NumrangeArrayOID = 3907
const NumrangeOID = 3906
const OIDArrayOID = 1028
const OIDOID = 26

type Path struct {
	P      []Vec2
	Closed bool
	Valid  bool
}

func (*Path) ScanPath(v Path) error
func (Path) PathValue() (Path, error)
func (*Path) Scan(src any) error
func (Path) Value() (p0.Value, error)

const PathArrayOID = 1019

type PathCodec struct{}

func (PathCodec) FormatSupported(format int16) bool
func (PathCodec) PreferredFormat() int16
func (PathCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (PathCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (PathCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (PathCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const PathOID = 602

type PathScanner interface{ ScanPath(v Path) error }
type PathValuer interface{ PathValue() (Path, error) }
type Point struct {
	P     Vec2
	Valid bool
}

func (*Point) ScanPoint(v Point) error
func (Point) PointValue() (Point, error)
func (*Point) Scan(src any) error
func (Point) Value() (p0.Value, error)
func (Point) MarshalJSON() ([]byte, error)
func (*Point) UnmarshalJSON(point []byte) error

const PointArrayOID = 1017

type PointCodec struct{}

func (PointCodec) FormatSupported(format int16) bool
func (PointCodec) PreferredFormat() int16
func (PointCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (PointCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (PointCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (PointCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const PointOID = 600

type PointScanner interface{ ScanPoint(v Point) error }
type PointValuer interface{ PointValue() (Point, error) }
type Polygon struct {
	P     []Vec2
	Valid bool
}

func (*Polygon) ScanPolygon(v Polygon) error
func (Polygon) PolygonValue() (Polygon, error)
func (*Polygon) Scan(src any) error
func (Polygon) Value() (p0.Value, error)

const PolygonArrayOID = 1027

type PolygonCodec struct{}

func (PolygonCodec) FormatSupported(format int16) bool
func (PolygonCodec) PreferredFormat() int16
func (PolygonCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (PolygonCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (PolygonCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (PolygonCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const PolygonOID = 604

type PolygonScanner interface{ ScanPolygon(v Polygon) error }
type PolygonValuer interface{ PolygonValue() (Polygon, error) }
type PreallocBytes []byte

func (*PreallocBytes) ScanBytes(v []byte) error

const QCharArrayOID = 1002

type QCharCodec struct{}

func (QCharCodec) FormatSupported(format int16) bool
func (QCharCodec) PreferredFormat() int16
func (QCharCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (QCharCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (QCharCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (QCharCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const QCharOID = 18

type Range[T any] struct {
	Lower     T
	Upper     T
	LowerType BoundType
	UpperType BoundType
	Valid     bool
}

func (Range[T]) IsNull() bool
func (Range[T]) BoundTypes() (lower BoundType, upper BoundType)
func (Range[T]) Bounds() (lower any, upper any)
func (*Range[T]) ScanNull() error
func (*Range[T]) ScanBounds() (lowerTarget any, upperTarget any)
func (*Range[T]) SetBoundTypes(lower BoundType, upper BoundType) error

type RangeCodec struct{ ElementType *Type }

func (*RangeCodec) FormatSupported(format int16) bool
func (*RangeCodec) PreferredFormat() int16
func (*RangeCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*RangeCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*RangeCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*RangeCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type RangeScanner interface {
	ScanBounds() (lowerTarget any, upperTarget any)
	ScanNull() error
	SetBoundTypes(lower BoundType, upper BoundType) error
}
type RangeValuer interface {
	BoundTypes() (lower BoundType, upper BoundType)
	Bounds() (lower any, upper any)
	IsNull() bool
}

const RecordArrayOID = 2287

type RecordCodec struct{}

func (RecordCodec) FormatSupported(format int16) bool
func (RecordCodec) PreferredFormat() int16
func (RecordCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (RecordCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (RecordCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (RecordCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const RecordOID = 2249

type ScanPlan interface {
	Scan(src []byte, target any) error
}
type SkipUnderlyingTypePlanner interface{ SkipUnderlyingTypePlan() }
type TID struct {
	BlockNumber  uint32
	OffsetNumber uint16
	Valid        bool
}

func (*TID) ScanTID(v TID) error
func (TID) TIDValue() (TID, error)
func (*TID) Scan(src any) error
func (TID) Value() (p0.Value, error)

const TIDArrayOID = 1010

type TIDCodec struct{}

func (TIDCodec) FormatSupported(format int16) bool
func (TIDCodec) PreferredFormat() int16
func (TIDCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (TIDCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (TIDCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (TIDCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const TIDOID = 27

type TIDScanner interface{ ScanTID(v TID) error }
type TIDValuer interface{ TIDValue() (TID, error) }
type Text struct {
	String string
	Valid  bool
}

func (*Text) ScanText(v Text) error
func (Text) TextValue() (Text, error)
func (*Text) Scan(src any) error
func (Text) Value() (p0.Value, error)
func (Text) MarshalJSON() ([]byte, error)
func (*Text) UnmarshalJSON(b []byte) error

const TextArrayOID = 1009

type TextCodec struct{}

func (TextCodec) FormatSupported(format int16) bool
func (TextCodec) PreferredFormat() int16
func (TextCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (TextCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (TextCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (TextCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const TextFormatCode = 0

type TextFormatOnlyCodec struct{ Codec }

func (*TextFormatOnlyCodec) FormatSupported(format int16) bool
func (TextFormatOnlyCodec) PreferredFormat() int16

const TextOID = 25

type TextScanner interface{ ScanText(v Text) error }
type TextValuer interface{ TextValue() (Text, error) }
type Time struct {
	Microseconds int64
	Valid        bool
}

func (*Time) ScanTime(v Time) error
func (Time) TimeValue() (Time, error)
func (*Time) Scan(src any) error
func (Time) Value() (p0.Value, error)

const TimeArrayOID = 1183

type TimeCodec struct{}

func (TimeCodec) FormatSupported(format int16) bool
func (TimeCodec) PreferredFormat() int16
func (TimeCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (TimeCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (TimeCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (TimeCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const TimeOID = 1083

type TimeScanner interface{ ScanTime(v Time) error }
type TimeValuer interface{ TimeValue() (Time, error) }
type Timestamp struct {
	Time             p1.Time
	InfinityModifier InfinityModifier
	Valid            bool
}

func (*Timestamp) ScanTimestamp(v Timestamp) error
func (Timestamp) TimestampValue() (Timestamp, error)
func (*Timestamp) Scan(src any) error
func (Timestamp) Value() (p0.Value, error)
func (Timestamp) MarshalJSON() ([]byte, error)
func (*Timestamp) UnmarshalJSON(b []byte) error

const TimestampArrayOID = 1115

type TimestampCodec struct{ ScanLocation *p1.Location }

func (*TimestampCodec) FormatSupported(format int16) bool
func (*TimestampCodec) PreferredFormat() int16
func (*TimestampCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*TimestampCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*TimestampCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*TimestampCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const TimestampOID = 1114

type TimestampScanner interface{ ScanTimestamp(v Timestamp) error }
type TimestampValuer interface{ TimestampValue() (Timestamp, error) }
type Timestamptz struct {
	Time             p1.Time
	InfinityModifier InfinityModifier
	Valid            bool
}

func (*Timestamptz) ScanTimestamptz(v Timestamptz) error
func (Timestamptz) TimestamptzValue() (Timestamptz, error)
func (*Timestamptz) Scan(src any) error
func (Timestamptz) Value() (p0.Value, error)
func (Timestamptz) MarshalJSON() ([]byte, error)
func (*Timestamptz) UnmarshalJSON(b []byte) error

const TimestamptzArrayOID = 1185

type TimestamptzCodec struct{ ScanLocation *p1.Location }

func (*TimestamptzCodec) FormatSupported(format int16) bool
func (*TimestamptzCodec) PreferredFormat() int16
func (*TimestamptzCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*TimestamptzCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*TimestamptzCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*TimestamptzCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const TimestamptzOID = 1184

type TimestamptzScanner interface{ ScanTimestamptz(v Timestamptz) error }
type TimestamptzValuer interface{ TimestamptzValue() (Timestamptz, error) }

const TimetzArrayOID = 1270
const TimetzOID = 1266

func TryFindUnderlyingTypeScanPlan(dst any) (plan WrappedScanPlanNextSetter, nextDst any, ok bool)
func TryPointerPointerScanPlan(target any) (plan WrappedScanPlanNextSetter, nextTarget any, ok bool)
func TryWrapArrayEncodePlan(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)
func TryWrapBuiltinTypeEncodePlan(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)
func TryWrapBuiltinTypeScanPlan(target any) (plan WrappedScanPlanNextSetter, nextDst any, ok bool)
func TryWrapDerefPointerEncodePlan(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)

type TryWrapEncodePlanFunc func(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)

func TryWrapFindUnderlyingTypeEncodePlan(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)
func TryWrapMultiDimSliceEncodePlan(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)
func TryWrapPtrArrayScanPlan(target any) (plan WrappedScanPlanNextSetter, nextValue any, ok bool)
func TryWrapPtrMultiDimSliceScanPlan(target any) (plan WrappedScanPlanNextSetter, nextValue any, ok bool)
func TryWrapPtrSliceScanPlan(target any) (plan WrappedScanPlanNextSetter, nextValue any, ok bool)

type TryWrapScanPlanFunc func(target any) (plan WrappedScanPlanNextSetter, nextTarget any, ok bool)

func TryWrapSliceEncodePlan(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)
func TryWrapStructEncodePlan(value any) (plan WrappedEncodePlanNextSetter, nextValue any, ok bool)
func TryWrapStructScanPlan(target any) (plan WrappedScanPlanNextSetter, nextValue any, ok bool)

const TsmultirangeArrayOID = 6152
const TsmultirangeOID = 4533
const TsrangeArrayOID = 3909
const TsrangeOID = 3908
const TstzmultirangeArrayOID = 6153
const TstzmultirangeOID = 4534
const TstzrangeArrayOID = 3911
const TstzrangeOID = 3910

type Type struct {
	Codec Codec
	Name  string
	OID   uint32
}
type UUID struct {
	Bytes [16]byte
	Valid bool
}

func (*UUID) ScanUUID(v UUID) error
func (UUID) UUIDValue() (UUID, error)
func (*UUID) Scan(src any) error
func (UUID) Value() (p0.Value, error)
func (UUID) String() string
func (UUID) MarshalJSON() ([]byte, error)
func (*UUID) UnmarshalJSON(src []byte) error

const UUIDArrayOID = 2951

type UUIDCodec struct{}

func (UUIDCodec) FormatSupported(format int16) bool
func (UUIDCodec) PreferredFormat() int16
func (UUIDCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (UUIDCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (UUIDCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (UUIDCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const UUIDOID = 2950

type UUIDScanner interface{ ScanUUID(v UUID) error }
type UUIDValuer interface{ UUIDValue() (UUID, error) }
type Uint32 struct {
	Uint32 uint32
	Valid  bool
}

func (*Uint32) ScanUint32(v Uint32) error
func (Uint32) Uint32Value() (Uint32, error)
func (*Uint32) Scan(src any) error
func (Uint32) Value() (p0.Value, error)
func (Uint32) MarshalJSON() ([]byte, error)
func (*Uint32) UnmarshalJSON(b []byte) error

type Uint32Codec struct{}

func (Uint32Codec) FormatSupported(format int16) bool
func (Uint32Codec) PreferredFormat() int16
func (Uint32Codec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (Uint32Codec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (Uint32Codec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (Uint32Codec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type Uint32Scanner interface{ ScanUint32(v Uint32) error }
type Uint32Valuer interface{ Uint32Value() (Uint32, error) }
type Uint64 struct {
	Uint64 uint64
	Valid  bool
}

func (*Uint64) ScanUint64(v Uint64) error
func (Uint64) Uint64Value() (Uint64, error)
func (*Uint64) Scan(src any) error
func (Uint64) Value() (p0.Value, error)

type Uint64Codec struct{}

func (Uint64Codec) FormatSupported(format int16) bool
func (Uint64Codec) PreferredFormat() int16
func (Uint64Codec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (Uint64Codec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (Uint64Codec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (Uint64Codec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

type Uint64Scanner interface{ ScanUint64(v Uint64) error }
type Uint64Valuer interface{ Uint64Value() (Uint64, error) }

const Unbounded BoundType = 85

type UndecodedBytes []byte

const UnknownOID = 705
const VarbitArrayOID = 1563
const VarbitOID = 1562
const VarcharArrayOID = 1015
const VarcharOID = 1043

type Vec2 struct {
	X float64
	Y float64
}
type WrappedEncodePlanNextSetter interface {
	SetNext(EncodePlan)
	EncodePlan
}
type WrappedScanPlanNextSetter interface {
	SetNext(ScanPlan)
	ScanPlan
}

const XID8ArrayOID = 271
const XID8OID = 5069
const XIDArrayOID = 1011
const XIDOID = 28
const XMLArrayOID = 143

type XMLCodec struct {
	Marshal   func(v any) ([]byte, error)
	Unmarshal func(data []byte, v any) error
}

func (*XMLCodec) FormatSupported(format int16) bool
func (*XMLCodec) PreferredFormat() int16
func (*XMLCodec) PlanEncode(m *Map, oid uint32, format int16, value any) EncodePlan
func (*XMLCodec) PlanScan(m *Map, oid uint32, format int16, target any) ScanPlan
func (*XMLCodec) DecodeDatabaseSQLValue(m *Map, oid uint32, format int16, src []byte) (p0.Value, error)
func (*XMLCodec) DecodeValue(m *Map, oid uint32, format int16, src []byte) (any, error)

const XMLOID = 142
