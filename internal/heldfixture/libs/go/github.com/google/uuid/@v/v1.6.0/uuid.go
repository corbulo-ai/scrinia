// Declarations of github.com/google/uuid at v1.6.0 (declarations only, no body).

package uuid

import (
	p2 "database/sql/driver"
	p0 "hash"
	p1 "io"
)

func ClockSequence() int
func DisableRandPool()

type Domain byte

func (Domain) String() string
func EnableRandPool()
func FromBytes(b []byte) (uuid UUID, err error)

const Future Variant = 4

func GetTime() (Time, uint16, error)

const Group Domain = 1
const Invalid Variant = 0

func IsInvalidLengthError(err error) bool

var Max UUID

const Microsoft Variant = 3

func Must(uuid UUID, err error) UUID
func MustParse(s string) UUID

var NameSpaceDNS UUID
var NameSpaceOID UUID
var NameSpaceURL UUID
var NameSpaceX500 UUID

func New() UUID
func NewDCEGroup() (UUID, error)
func NewDCEPerson() (UUID, error)
func NewDCESecurity(domain Domain, id uint32) (UUID, error)
func NewHash(h p0.Hash, space UUID, data []byte, version int) UUID
func NewMD5(space UUID, data []byte) UUID
func NewRandom() (UUID, error)
func NewRandomFromReader(r p1.Reader) (UUID, error)
func NewSHA1(space UUID, data []byte) UUID
func NewString() string
func NewUUID() (UUID, error)
func NewV6() (UUID, error)
func NewV7() (UUID, error)
func NewV7FromReader(r p1.Reader) (UUID, error)

var Nil UUID

func NodeID() []byte
func NodeInterface() string

type NullUUID struct {
	UUID  UUID
	Valid bool
}

func (*NullUUID) Scan(value interface{}) error
func (NullUUID) Value() (p2.Value, error)
func (NullUUID) MarshalBinary() ([]byte, error)
func (*NullUUID) UnmarshalBinary(data []byte) error
func (NullUUID) MarshalText() ([]byte, error)
func (*NullUUID) UnmarshalText(data []byte) error
func (NullUUID) MarshalJSON() ([]byte, error)
func (*NullUUID) UnmarshalJSON(data []byte) error

const Org Domain = 2

func Parse(s string) (UUID, error)
func ParseBytes(b []byte) (UUID, error)

const Person Domain = 0
const RFC4122 Variant = 1
const Reserved Variant = 2

func SetClockSequence(seq int)
func SetNodeID(id []byte) bool
func SetNodeInterface(name string) bool
func SetRand(r p1.Reader)

type Time int64

func (Time) UnixTime() (sec int64, nsec int64)

type UUID [16]byte

func (UUID) Domain() Domain
func (UUID) ID() uint32
func (UUID) MarshalText() ([]byte, error)
func (*UUID) UnmarshalText(data []byte) error
func (UUID) MarshalBinary() ([]byte, error)
func (*UUID) UnmarshalBinary(data []byte) error
func (UUID) NodeID() []byte
func (*UUID) Scan(src interface{}) error
func (UUID) Value() (p2.Value, error)
func (UUID) Time() Time
func (UUID) ClockSequence() int
func (UUID) String() string
func (UUID) URN() string
func (UUID) Variant() Variant
func (UUID) Version() Version

type UUIDs []UUID

func (UUIDs) Strings() []string
func Validate(s string) error

type Variant byte

func (Variant) String() string

type Version byte

func (Version) String() string
