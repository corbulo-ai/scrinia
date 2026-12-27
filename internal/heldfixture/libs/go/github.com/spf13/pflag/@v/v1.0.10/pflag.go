// Declarations of github.com/spf13/pflag at v1.0.10 (declarations only, no body).

package pflag

import (
	p4 "encoding"
	p2 "flag"
	p1 "io"
	p3 "net"
	p0 "time"
)

func Arg(i int) string
func Args() []string
func Bool(name string, value bool, usage string) *bool
func BoolFunc(name string, usage string, fn func(string) error)
func BoolFuncP(name string, shorthand string, usage string, fn func(string) error)
func BoolP(name string, shorthand string, value bool, usage string) *bool
func BoolSlice(name string, value []bool, usage string) *[]bool
func BoolSliceP(name string, shorthand string, value []bool, usage string) *[]bool
func BoolSliceVar(p *[]bool, name string, value []bool, usage string)
func BoolSliceVarP(p *[]bool, name string, shorthand string, value []bool, usage string)
func BoolVar(p *bool, name string, value bool, usage string)
func BoolVarP(p *bool, name string, shorthand string, value bool, usage string)
func BytesBase64(name string, value []byte, usage string) *[]byte
func BytesBase64P(name string, shorthand string, value []byte, usage string) *[]byte
func BytesBase64Var(p *[]byte, name string, value []byte, usage string)
func BytesBase64VarP(p *[]byte, name string, shorthand string, value []byte, usage string)
func BytesHex(name string, value []byte, usage string) *[]byte
func BytesHexP(name string, shorthand string, value []byte, usage string) *[]byte
func BytesHexVar(p *[]byte, name string, value []byte, usage string)
func BytesHexVarP(p *[]byte, name string, shorthand string, value []byte, usage string)

var CommandLine *FlagSet

const ContinueOnError ErrorHandling = 0

func Count(name string, usage string) *int
func CountP(name string, shorthand string, usage string) *int
func CountVar(p *int, name string, usage string)
func CountVarP(p *int, name string, shorthand string, usage string)
func Duration(name string, value p0.Duration, usage string) *p0.Duration
func DurationP(name string, shorthand string, value p0.Duration, usage string) *p0.Duration
func DurationSlice(name string, value []p0.Duration, usage string) *[]p0.Duration
func DurationSliceP(name string, shorthand string, value []p0.Duration, usage string) *[]p0.Duration
func DurationSliceVar(p *[]p0.Duration, name string, value []p0.Duration, usage string)
func DurationSliceVarP(p *[]p0.Duration, name string, shorthand string, value []p0.Duration, usage string)
func DurationVar(p *p0.Duration, name string, value p0.Duration, usage string)
func DurationVarP(p *p0.Duration, name string, shorthand string, value p0.Duration, usage string)

var ErrHelp error

type ErrorHandling int

const ExitOnError ErrorHandling = 1

type Flag struct {
	Name                string
	Shorthand           string
	Usage               string
	Value               Value
	DefValue            string
	Changed             bool
	NoOptDefVal         string
	Deprecated          string
	Hidden              bool
	ShorthandDeprecated string
	Annotations         map[string][]string
}

func (*Flag) defaultIsZeroValue() bool

type FlagSet struct {
	Usage                func()
	SortFlags            bool
	ParseErrorsAllowlist ParseErrorsAllowlist
	ParseErrorsWhitelist ParseErrorsAllowlist
	name                 string
	parsed               bool
	actual               map[NormalizedName]*Flag
	orderedActual        []*Flag
	sortedActual         []*Flag
	formal               map[NormalizedName]*Flag
	orderedFormal        []*Flag
	sortedFormal         []*Flag
	shorthands           map[byte]*Flag
	args                 []string
	argsLenAtDash        int
	errorHandling        ErrorHandling
	output               p1.Writer
	interspersed         bool
	normalizeNameFunc    func(f *FlagSet, name string) NormalizedName
	addedGoFlagSets      []*p2.FlagSet
}

func (*FlagSet) GetBool(name string) (bool, error)
func (*FlagSet) BoolVar(p *bool, name string, value bool, usage string)
func (*FlagSet) BoolVarP(p *bool, name string, shorthand string, value bool, usage string)
func (*FlagSet) Bool(name string, value bool, usage string) *bool
func (*FlagSet) BoolP(name string, shorthand string, value bool, usage string) *bool
func (*FlagSet) BoolFunc(name string, usage string, fn func(string) error)
func (*FlagSet) BoolFuncP(name string, shorthand string, usage string, fn func(string) error)
func (*FlagSet) GetBoolSlice(name string) ([]bool, error)
func (*FlagSet) BoolSliceVar(p *[]bool, name string, value []bool, usage string)
func (*FlagSet) BoolSliceVarP(p *[]bool, name string, shorthand string, value []bool, usage string)
func (*FlagSet) BoolSlice(name string, value []bool, usage string) *[]bool
func (*FlagSet) BoolSliceP(name string, shorthand string, value []bool, usage string) *[]bool
func (*FlagSet) GetBytesHex(name string) ([]byte, error)
func (*FlagSet) BytesHexVar(p *[]byte, name string, value []byte, usage string)
func (*FlagSet) BytesHexVarP(p *[]byte, name string, shorthand string, value []byte, usage string)
func (*FlagSet) BytesHex(name string, value []byte, usage string) *[]byte
func (*FlagSet) BytesHexP(name string, shorthand string, value []byte, usage string) *[]byte
func (*FlagSet) GetBytesBase64(name string) ([]byte, error)
func (*FlagSet) BytesBase64Var(p *[]byte, name string, value []byte, usage string)
func (*FlagSet) BytesBase64VarP(p *[]byte, name string, shorthand string, value []byte, usage string)
func (*FlagSet) BytesBase64(name string, value []byte, usage string) *[]byte
func (*FlagSet) BytesBase64P(name string, shorthand string, value []byte, usage string) *[]byte
func (*FlagSet) GetCount(name string) (int, error)
func (*FlagSet) CountVar(p *int, name string, usage string)
func (*FlagSet) CountVarP(p *int, name string, shorthand string, usage string)
func (*FlagSet) Count(name string, usage string) *int
func (*FlagSet) CountP(name string, shorthand string, usage string) *int
func (*FlagSet) GetDuration(name string) (p0.Duration, error)
func (*FlagSet) DurationVar(p *p0.Duration, name string, value p0.Duration, usage string)
func (*FlagSet) DurationVarP(p *p0.Duration, name string, shorthand string, value p0.Duration, usage string)
func (*FlagSet) Duration(name string, value p0.Duration, usage string) *p0.Duration
func (*FlagSet) DurationP(name string, shorthand string, value p0.Duration, usage string) *p0.Duration
func (*FlagSet) GetDurationSlice(name string) ([]p0.Duration, error)
func (*FlagSet) DurationSliceVar(p *[]p0.Duration, name string, value []p0.Duration, usage string)
func (*FlagSet) DurationSliceVarP(p *[]p0.Duration, name string, shorthand string, value []p0.Duration, usage string)
func (*FlagSet) DurationSlice(name string, value []p0.Duration, usage string) *[]p0.Duration
func (*FlagSet) DurationSliceP(name string, shorthand string, value []p0.Duration, usage string) *[]p0.Duration
func (*FlagSet) SetNormalizeFunc(n func(f *FlagSet, name string) NormalizedName)
func (*FlagSet) GetNormalizeFunc() func(f *FlagSet, name string) NormalizedName
func (*FlagSet) normalizeFlagName(name string) NormalizedName
func (*FlagSet) Output() p1.Writer
func (*FlagSet) Name() string
func (*FlagSet) SetOutput(output p1.Writer)
func (*FlagSet) VisitAll(fn func(*Flag))
func (*FlagSet) HasFlags() bool
func (*FlagSet) HasAvailableFlags() bool
func (*FlagSet) Visit(fn func(*Flag))
func (*FlagSet) Lookup(name string) *Flag
func (*FlagSet) ShorthandLookup(name string) *Flag
func (*FlagSet) lookup(name NormalizedName) *Flag
func (*FlagSet) getFlagType(name string, ftype string, convFunc func(sval string) (interface{}, error)) (interface{}, error)
func (*FlagSet) ArgsLenAtDash() int
func (*FlagSet) MarkDeprecated(name string, usageMessage string) error
func (*FlagSet) MarkShorthandDeprecated(name string, usageMessage string) error
func (*FlagSet) MarkHidden(name string) error
func (*FlagSet) Set(name string, value string) error
func (*FlagSet) SetAnnotation(name string, key string, values []string) error
func (*FlagSet) Changed(name string) bool
func (*FlagSet) PrintDefaults()
func (*FlagSet) FlagUsagesWrapped(cols int) string
func (*FlagSet) FlagUsages() string
func (*FlagSet) NFlag() int
func (*FlagSet) Arg(i int) string
func (*FlagSet) NArg() int
func (*FlagSet) Args() []string
func (*FlagSet) Var(value Value, name string, usage string)
func (*FlagSet) VarPF(value Value, name string, shorthand string, usage string) *Flag
func (*FlagSet) VarP(value Value, name string, shorthand string, usage string)
func (*FlagSet) AddFlag(flag *Flag)
func (*FlagSet) AddFlagSet(newSet *FlagSet)
func (*FlagSet) fail(err error) error
func (*FlagSet) usage()
func (*FlagSet) parseLongArg(s string, args []string, fn parseFunc) (a []string, err error)
func (*FlagSet) parseSingleShortArg(shorthands string, args []string, fn parseFunc) (outShorts string, outArgs []string, err error)
func (*FlagSet) parseShortArg(s string, args []string, fn parseFunc) (a []string, err error)
func (*FlagSet) parseArgs(args []string, fn parseFunc) (err error)
func (*FlagSet) Parse(arguments []string) error
func (*FlagSet) ParseAll(arguments []string, fn func(flag *Flag, value string) error) error
func (*FlagSet) Parsed() bool
func (*FlagSet) SetInterspersed(interspersed bool)
func (*FlagSet) Init(name string, errorHandling ErrorHandling)
func (*FlagSet) GetFloat32(name string) (float32, error)
func (*FlagSet) Float32Var(p *float32, name string, value float32, usage string)
func (*FlagSet) Float32VarP(p *float32, name string, shorthand string, value float32, usage string)
func (*FlagSet) Float32(name string, value float32, usage string) *float32
func (*FlagSet) Float32P(name string, shorthand string, value float32, usage string) *float32
func (*FlagSet) GetFloat32Slice(name string) ([]float32, error)
func (*FlagSet) Float32SliceVar(p *[]float32, name string, value []float32, usage string)
func (*FlagSet) Float32SliceVarP(p *[]float32, name string, shorthand string, value []float32, usage string)
func (*FlagSet) Float32Slice(name string, value []float32, usage string) *[]float32
func (*FlagSet) Float32SliceP(name string, shorthand string, value []float32, usage string) *[]float32
func (*FlagSet) GetFloat64(name string) (float64, error)
func (*FlagSet) Float64Var(p *float64, name string, value float64, usage string)
func (*FlagSet) Float64VarP(p *float64, name string, shorthand string, value float64, usage string)
func (*FlagSet) Float64(name string, value float64, usage string) *float64
func (*FlagSet) Float64P(name string, shorthand string, value float64, usage string) *float64
func (*FlagSet) GetFloat64Slice(name string) ([]float64, error)
func (*FlagSet) Float64SliceVar(p *[]float64, name string, value []float64, usage string)
func (*FlagSet) Float64SliceVarP(p *[]float64, name string, shorthand string, value []float64, usage string)
func (*FlagSet) Float64Slice(name string, value []float64, usage string) *[]float64
func (*FlagSet) Float64SliceP(name string, shorthand string, value []float64, usage string) *[]float64
func (*FlagSet) Func(name string, usage string, fn func(string) error)
func (*FlagSet) FuncP(name string, shorthand string, usage string, fn func(string) error)
func (*FlagSet) AddGoFlag(goflag *p2.Flag)
func (*FlagSet) AddGoFlagSet(newSet *p2.FlagSet)
func (*FlagSet) CopyToGoFlagSet(newSet *p2.FlagSet)
func (*FlagSet) GetInt(name string) (int, error)
func (*FlagSet) IntVar(p *int, name string, value int, usage string)
func (*FlagSet) IntVarP(p *int, name string, shorthand string, value int, usage string)
func (*FlagSet) Int(name string, value int, usage string) *int
func (*FlagSet) IntP(name string, shorthand string, value int, usage string) *int
func (*FlagSet) GetInt16(name string) (int16, error)
func (*FlagSet) Int16Var(p *int16, name string, value int16, usage string)
func (*FlagSet) Int16VarP(p *int16, name string, shorthand string, value int16, usage string)
func (*FlagSet) Int16(name string, value int16, usage string) *int16
func (*FlagSet) Int16P(name string, shorthand string, value int16, usage string) *int16
func (*FlagSet) GetInt32(name string) (int32, error)
func (*FlagSet) Int32Var(p *int32, name string, value int32, usage string)
func (*FlagSet) Int32VarP(p *int32, name string, shorthand string, value int32, usage string)
func (*FlagSet) Int32(name string, value int32, usage string) *int32
func (*FlagSet) Int32P(name string, shorthand string, value int32, usage string) *int32
func (*FlagSet) GetInt32Slice(name string) ([]int32, error)
func (*FlagSet) Int32SliceVar(p *[]int32, name string, value []int32, usage string)
func (*FlagSet) Int32SliceVarP(p *[]int32, name string, shorthand string, value []int32, usage string)
func (*FlagSet) Int32Slice(name string, value []int32, usage string) *[]int32
func (*FlagSet) Int32SliceP(name string, shorthand string, value []int32, usage string) *[]int32
func (*FlagSet) GetInt64(name string) (int64, error)
func (*FlagSet) Int64Var(p *int64, name string, value int64, usage string)
func (*FlagSet) Int64VarP(p *int64, name string, shorthand string, value int64, usage string)
func (*FlagSet) Int64(name string, value int64, usage string) *int64
func (*FlagSet) Int64P(name string, shorthand string, value int64, usage string) *int64
func (*FlagSet) GetInt64Slice(name string) ([]int64, error)
func (*FlagSet) Int64SliceVar(p *[]int64, name string, value []int64, usage string)
func (*FlagSet) Int64SliceVarP(p *[]int64, name string, shorthand string, value []int64, usage string)
func (*FlagSet) Int64Slice(name string, value []int64, usage string) *[]int64
func (*FlagSet) Int64SliceP(name string, shorthand string, value []int64, usage string) *[]int64
func (*FlagSet) GetInt8(name string) (int8, error)
func (*FlagSet) Int8Var(p *int8, name string, value int8, usage string)
func (*FlagSet) Int8VarP(p *int8, name string, shorthand string, value int8, usage string)
func (*FlagSet) Int8(name string, value int8, usage string) *int8
func (*FlagSet) Int8P(name string, shorthand string, value int8, usage string) *int8
func (*FlagSet) GetIntSlice(name string) ([]int, error)
func (*FlagSet) IntSliceVar(p *[]int, name string, value []int, usage string)
func (*FlagSet) IntSliceVarP(p *[]int, name string, shorthand string, value []int, usage string)
func (*FlagSet) IntSlice(name string, value []int, usage string) *[]int
func (*FlagSet) IntSliceP(name string, shorthand string, value []int, usage string) *[]int
func (*FlagSet) GetIP(name string) (p3.IP, error)
func (*FlagSet) IPVar(p *p3.IP, name string, value p3.IP, usage string)
func (*FlagSet) IPVarP(p *p3.IP, name string, shorthand string, value p3.IP, usage string)
func (*FlagSet) IP(name string, value p3.IP, usage string) *p3.IP
func (*FlagSet) IPP(name string, shorthand string, value p3.IP, usage string) *p3.IP
func (*FlagSet) GetIPSlice(name string) ([]p3.IP, error)
func (*FlagSet) IPSliceVar(p *[]p3.IP, name string, value []p3.IP, usage string)
func (*FlagSet) IPSliceVarP(p *[]p3.IP, name string, shorthand string, value []p3.IP, usage string)
func (*FlagSet) IPSlice(name string, value []p3.IP, usage string) *[]p3.IP
func (*FlagSet) IPSliceP(name string, shorthand string, value []p3.IP, usage string) *[]p3.IP
func (*FlagSet) GetIPv4Mask(name string) (p3.IPMask, error)
func (*FlagSet) IPMaskVar(p *p3.IPMask, name string, value p3.IPMask, usage string)
func (*FlagSet) IPMaskVarP(p *p3.IPMask, name string, shorthand string, value p3.IPMask, usage string)
func (*FlagSet) IPMask(name string, value p3.IPMask, usage string) *p3.IPMask
func (*FlagSet) IPMaskP(name string, shorthand string, value p3.IPMask, usage string) *p3.IPMask
func (*FlagSet) GetIPNet(name string) (p3.IPNet, error)
func (*FlagSet) IPNetVar(p *p3.IPNet, name string, value p3.IPNet, usage string)
func (*FlagSet) IPNetVarP(p *p3.IPNet, name string, shorthand string, value p3.IPNet, usage string)
func (*FlagSet) IPNet(name string, value p3.IPNet, usage string) *p3.IPNet
func (*FlagSet) IPNetP(name string, shorthand string, value p3.IPNet, usage string) *p3.IPNet
func (*FlagSet) GetIPNetSlice(name string) ([]p3.IPNet, error)
func (*FlagSet) IPNetSliceVar(p *[]p3.IPNet, name string, value []p3.IPNet, usage string)
func (*FlagSet) IPNetSliceVarP(p *[]p3.IPNet, name string, shorthand string, value []p3.IPNet, usage string)
func (*FlagSet) IPNetSlice(name string, value []p3.IPNet, usage string) *[]p3.IPNet
func (*FlagSet) IPNetSliceP(name string, shorthand string, value []p3.IPNet, usage string) *[]p3.IPNet
func (*FlagSet) GetString(name string) (string, error)
func (*FlagSet) StringVar(p *string, name string, value string, usage string)
func (*FlagSet) StringVarP(p *string, name string, shorthand string, value string, usage string)
func (*FlagSet) String(name string, value string, usage string) *string
func (*FlagSet) StringP(name string, shorthand string, value string, usage string) *string
func (*FlagSet) GetStringArray(name string) ([]string, error)
func (*FlagSet) StringArrayVar(p *[]string, name string, value []string, usage string)
func (*FlagSet) StringArrayVarP(p *[]string, name string, shorthand string, value []string, usage string)
func (*FlagSet) StringArray(name string, value []string, usage string) *[]string
func (*FlagSet) StringArrayP(name string, shorthand string, value []string, usage string) *[]string
func (*FlagSet) GetStringSlice(name string) ([]string, error)
func (*FlagSet) StringSliceVar(p *[]string, name string, value []string, usage string)
func (*FlagSet) StringSliceVarP(p *[]string, name string, shorthand string, value []string, usage string)
func (*FlagSet) StringSlice(name string, value []string, usage string) *[]string
func (*FlagSet) StringSliceP(name string, shorthand string, value []string, usage string) *[]string
func (*FlagSet) GetStringToInt(name string) (map[string]int, error)
func (*FlagSet) StringToIntVar(p *map[string]int, name string, value map[string]int, usage string)
func (*FlagSet) StringToIntVarP(p *map[string]int, name string, shorthand string, value map[string]int, usage string)
func (*FlagSet) StringToInt(name string, value map[string]int, usage string) *map[string]int
func (*FlagSet) StringToIntP(name string, shorthand string, value map[string]int, usage string) *map[string]int
func (*FlagSet) GetStringToInt64(name string) (map[string]int64, error)
func (*FlagSet) StringToInt64Var(p *map[string]int64, name string, value map[string]int64, usage string)
func (*FlagSet) StringToInt64VarP(p *map[string]int64, name string, shorthand string, value map[string]int64, usage string)
func (*FlagSet) StringToInt64(name string, value map[string]int64, usage string) *map[string]int64
func (*FlagSet) StringToInt64P(name string, shorthand string, value map[string]int64, usage string) *map[string]int64
func (*FlagSet) GetStringToString(name string) (map[string]string, error)
func (*FlagSet) StringToStringVar(p *map[string]string, name string, value map[string]string, usage string)
func (*FlagSet) StringToStringVarP(p *map[string]string, name string, shorthand string, value map[string]string, usage string)
func (*FlagSet) StringToString(name string, value map[string]string, usage string) *map[string]string
func (*FlagSet) StringToStringP(name string, shorthand string, value map[string]string, usage string) *map[string]string
func (*FlagSet) GetText(name string, out p4.TextUnmarshaler) error
func (*FlagSet) TextVar(p p4.TextUnmarshaler, name string, value p4.TextMarshaler, usage string)
func (*FlagSet) TextVarP(p p4.TextUnmarshaler, name string, shorthand string, value p4.TextMarshaler, usage string)
func (*FlagSet) GetTime(name string) (p0.Time, error)
func (*FlagSet) TimeVar(p *p0.Time, name string, value p0.Time, formats []string, usage string)
func (*FlagSet) TimeVarP(p *p0.Time, name string, shorthand string, value p0.Time, formats []string, usage string)
func (*FlagSet) Time(name string, value p0.Time, formats []string, usage string) *p0.Time
func (*FlagSet) TimeP(name string, shorthand string, value p0.Time, formats []string, usage string) *p0.Time
func (*FlagSet) GetUint(name string) (uint, error)
func (*FlagSet) UintVar(p *uint, name string, value uint, usage string)
func (*FlagSet) UintVarP(p *uint, name string, shorthand string, value uint, usage string)
func (*FlagSet) Uint(name string, value uint, usage string) *uint
func (*FlagSet) UintP(name string, shorthand string, value uint, usage string) *uint
func (*FlagSet) GetUint16(name string) (uint16, error)
func (*FlagSet) Uint16Var(p *uint16, name string, value uint16, usage string)
func (*FlagSet) Uint16VarP(p *uint16, name string, shorthand string, value uint16, usage string)
func (*FlagSet) Uint16(name string, value uint16, usage string) *uint16
func (*FlagSet) Uint16P(name string, shorthand string, value uint16, usage string) *uint16
func (*FlagSet) GetUint32(name string) (uint32, error)
func (*FlagSet) Uint32Var(p *uint32, name string, value uint32, usage string)
func (*FlagSet) Uint32VarP(p *uint32, name string, shorthand string, value uint32, usage string)
func (*FlagSet) Uint32(name string, value uint32, usage string) *uint32
func (*FlagSet) Uint32P(name string, shorthand string, value uint32, usage string) *uint32
func (*FlagSet) GetUint64(name string) (uint64, error)
func (*FlagSet) Uint64Var(p *uint64, name string, value uint64, usage string)
func (*FlagSet) Uint64VarP(p *uint64, name string, shorthand string, value uint64, usage string)
func (*FlagSet) Uint64(name string, value uint64, usage string) *uint64
func (*FlagSet) Uint64P(name string, shorthand string, value uint64, usage string) *uint64
func (*FlagSet) GetUint8(name string) (uint8, error)
func (*FlagSet) Uint8Var(p *uint8, name string, value uint8, usage string)
func (*FlagSet) Uint8VarP(p *uint8, name string, shorthand string, value uint8, usage string)
func (*FlagSet) Uint8(name string, value uint8, usage string) *uint8
func (*FlagSet) Uint8P(name string, shorthand string, value uint8, usage string) *uint8
func (*FlagSet) GetUintSlice(name string) ([]uint, error)
func (*FlagSet) UintSliceVar(p *[]uint, name string, value []uint, usage string)
func (*FlagSet) UintSliceVarP(p *[]uint, name string, shorthand string, value []uint, usage string)
func (*FlagSet) UintSlice(name string, value []uint, usage string) *[]uint
func (*FlagSet) UintSliceP(name string, shorthand string, value []uint, usage string) *[]uint
func Float32(name string, value float32, usage string) *float32
func Float32P(name string, shorthand string, value float32, usage string) *float32
func Float32Slice(name string, value []float32, usage string) *[]float32
func Float32SliceP(name string, shorthand string, value []float32, usage string) *[]float32
func Float32SliceVar(p *[]float32, name string, value []float32, usage string)
func Float32SliceVarP(p *[]float32, name string, shorthand string, value []float32, usage string)
func Float32Var(p *float32, name string, value float32, usage string)
func Float32VarP(p *float32, name string, shorthand string, value float32, usage string)
func Float64(name string, value float64, usage string) *float64
func Float64P(name string, shorthand string, value float64, usage string) *float64
func Float64Slice(name string, value []float64, usage string) *[]float64
func Float64SliceP(name string, shorthand string, value []float64, usage string) *[]float64
func Float64SliceVar(p *[]float64, name string, value []float64, usage string)
func Float64SliceVarP(p *[]float64, name string, shorthand string, value []float64, usage string)
func Float64Var(p *float64, name string, value float64, usage string)
func Float64VarP(p *float64, name string, shorthand string, value float64, usage string)
func Func(name string, usage string, fn func(string) error)
func FuncP(name string, shorthand string, usage string, fn func(string) error)
func IP(name string, value p3.IP, usage string) *p3.IP
func IPMask(name string, value p3.IPMask, usage string) *p3.IPMask
func IPMaskP(name string, shorthand string, value p3.IPMask, usage string) *p3.IPMask
func IPMaskVar(p *p3.IPMask, name string, value p3.IPMask, usage string)
func IPMaskVarP(p *p3.IPMask, name string, shorthand string, value p3.IPMask, usage string)
func IPNet(name string, value p3.IPNet, usage string) *p3.IPNet
func IPNetP(name string, shorthand string, value p3.IPNet, usage string) *p3.IPNet
func IPNetSlice(name string, value []p3.IPNet, usage string) *[]p3.IPNet
func IPNetSliceP(name string, shorthand string, value []p3.IPNet, usage string) *[]p3.IPNet
func IPNetSliceVar(p *[]p3.IPNet, name string, value []p3.IPNet, usage string)
func IPNetSliceVarP(p *[]p3.IPNet, name string, shorthand string, value []p3.IPNet, usage string)
func IPNetVar(p *p3.IPNet, name string, value p3.IPNet, usage string)
func IPNetVarP(p *p3.IPNet, name string, shorthand string, value p3.IPNet, usage string)
func IPP(name string, shorthand string, value p3.IP, usage string) *p3.IP
func IPSlice(name string, value []p3.IP, usage string) *[]p3.IP
func IPSliceP(name string, shorthand string, value []p3.IP, usage string) *[]p3.IP
func IPSliceVar(p *[]p3.IP, name string, value []p3.IP, usage string)
func IPSliceVarP(p *[]p3.IP, name string, shorthand string, value []p3.IP, usage string)
func IPVar(p *p3.IP, name string, value p3.IP, usage string)
func IPVarP(p *p3.IP, name string, shorthand string, value p3.IP, usage string)
func Int(name string, value int, usage string) *int
func Int16(name string, value int16, usage string) *int16
func Int16P(name string, shorthand string, value int16, usage string) *int16
func Int16Var(p *int16, name string, value int16, usage string)
func Int16VarP(p *int16, name string, shorthand string, value int16, usage string)
func Int32(name string, value int32, usage string) *int32
func Int32P(name string, shorthand string, value int32, usage string) *int32
func Int32Slice(name string, value []int32, usage string) *[]int32
func Int32SliceP(name string, shorthand string, value []int32, usage string) *[]int32
func Int32SliceVar(p *[]int32, name string, value []int32, usage string)
func Int32SliceVarP(p *[]int32, name string, shorthand string, value []int32, usage string)
func Int32Var(p *int32, name string, value int32, usage string)
func Int32VarP(p *int32, name string, shorthand string, value int32, usage string)
func Int64(name string, value int64, usage string) *int64
func Int64P(name string, shorthand string, value int64, usage string) *int64
func Int64Slice(name string, value []int64, usage string) *[]int64
func Int64SliceP(name string, shorthand string, value []int64, usage string) *[]int64
func Int64SliceVar(p *[]int64, name string, value []int64, usage string)
func Int64SliceVarP(p *[]int64, name string, shorthand string, value []int64, usage string)
func Int64Var(p *int64, name string, value int64, usage string)
func Int64VarP(p *int64, name string, shorthand string, value int64, usage string)
func Int8(name string, value int8, usage string) *int8
func Int8P(name string, shorthand string, value int8, usage string) *int8
func Int8Var(p *int8, name string, value int8, usage string)
func Int8VarP(p *int8, name string, shorthand string, value int8, usage string)
func IntP(name string, shorthand string, value int, usage string) *int
func IntSlice(name string, value []int, usage string) *[]int
func IntSliceP(name string, shorthand string, value []int, usage string) *[]int
func IntSliceVar(p *[]int, name string, value []int, usage string)
func IntSliceVarP(p *[]int, name string, shorthand string, value []int, usage string)
func IntVar(p *int, name string, value int, usage string)
func IntVarP(p *int, name string, shorthand string, value int, usage string)

type InvalidSyntaxError struct{ specifiedFlag string }

func (*InvalidSyntaxError) Error() string
func (*InvalidSyntaxError) GetSpecifiedFlag() string

type InvalidValueError struct {
	flag  *Flag
	value string
	cause error
}

func (*InvalidValueError) Error() string
func (*InvalidValueError) Unwrap() error
func (*InvalidValueError) GetFlag() *Flag
func (*InvalidValueError) GetValue() string
func Lookup(name string) *Flag
func NArg() int
func NFlag() int
func NewFlagSet(name string, errorHandling ErrorHandling) *FlagSet

type NormalizedName string
type NotExistError struct {
	name                string
	specifiedShorthands string
	messageType         notExistErrorMessageType
}

func (*NotExistError) Error() string
func (*NotExistError) GetSpecifiedName() string
func (*NotExistError) GetSpecifiedShortnames() string
func PFlagFromGoFlag(goflag *p2.Flag) *Flag

const PanicOnError ErrorHandling = 2

func Parse()
func ParseAll(fn func(flag *Flag, value string) error)

type ParseErrorsAllowlist struct{ UnknownFlags bool }
type ParseErrorsWhitelist = ParseErrorsAllowlist

func ParseIPv4Mask(s string) p3.IPMask
func ParseSkippedFlags(osArgs []string, goFlagSet *p2.FlagSet) error
func Parsed() bool
func PrintDefaults()
func Set(name string, value string) error
func SetInterspersed(interspersed bool)
func ShorthandLookup(name string) *Flag

type SliceValue interface {
	Append(string) error
	GetSlice() []string
	Replace([]string) error
}

func String(name string, value string, usage string) *string
func StringArray(name string, value []string, usage string) *[]string
func StringArrayP(name string, shorthand string, value []string, usage string) *[]string
func StringArrayVar(p *[]string, name string, value []string, usage string)
func StringArrayVarP(p *[]string, name string, shorthand string, value []string, usage string)
func StringP(name string, shorthand string, value string, usage string) *string
func StringSlice(name string, value []string, usage string) *[]string
func StringSliceP(name string, shorthand string, value []string, usage string) *[]string
func StringSliceVar(p *[]string, name string, value []string, usage string)
func StringSliceVarP(p *[]string, name string, shorthand string, value []string, usage string)
func StringToInt(name string, value map[string]int, usage string) *map[string]int
func StringToInt64(name string, value map[string]int64, usage string) *map[string]int64
func StringToInt64P(name string, shorthand string, value map[string]int64, usage string) *map[string]int64
func StringToInt64Var(p *map[string]int64, name string, value map[string]int64, usage string)
func StringToInt64VarP(p *map[string]int64, name string, shorthand string, value map[string]int64, usage string)
func StringToIntP(name string, shorthand string, value map[string]int, usage string) *map[string]int
func StringToIntVar(p *map[string]int, name string, value map[string]int, usage string)
func StringToIntVarP(p *map[string]int, name string, shorthand string, value map[string]int, usage string)
func StringToString(name string, value map[string]string, usage string) *map[string]string
func StringToStringP(name string, shorthand string, value map[string]string, usage string) *map[string]string
func StringToStringVar(p *map[string]string, name string, value map[string]string, usage string)
func StringToStringVarP(p *map[string]string, name string, shorthand string, value map[string]string, usage string)
func StringVar(p *string, name string, value string, usage string)
func StringVarP(p *string, name string, shorthand string, value string, usage string)
func TextVar(p p4.TextUnmarshaler, name string, value p4.TextMarshaler, usage string)
func TextVarP(p p4.TextUnmarshaler, name string, shorthand string, value p4.TextMarshaler, usage string)
func Time(name string, value p0.Time, formats []string, usage string) *p0.Time
func TimeP(name string, shorthand string, value p0.Time, formats []string, usage string) *p0.Time
func TimeVar(p *p0.Time, name string, value p0.Time, formats []string, usage string)
func TimeVarP(p *p0.Time, name string, shorthand string, value p0.Time, formats []string, usage string)
func Uint(name string, value uint, usage string) *uint
func Uint16(name string, value uint16, usage string) *uint16
func Uint16P(name string, shorthand string, value uint16, usage string) *uint16
func Uint16Var(p *uint16, name string, value uint16, usage string)
func Uint16VarP(p *uint16, name string, shorthand string, value uint16, usage string)
func Uint32(name string, value uint32, usage string) *uint32
func Uint32P(name string, shorthand string, value uint32, usage string) *uint32
func Uint32Var(p *uint32, name string, value uint32, usage string)
func Uint32VarP(p *uint32, name string, shorthand string, value uint32, usage string)
func Uint64(name string, value uint64, usage string) *uint64
func Uint64P(name string, shorthand string, value uint64, usage string) *uint64
func Uint64Var(p *uint64, name string, value uint64, usage string)
func Uint64VarP(p *uint64, name string, shorthand string, value uint64, usage string)
func Uint8(name string, value uint8, usage string) *uint8
func Uint8P(name string, shorthand string, value uint8, usage string) *uint8
func Uint8Var(p *uint8, name string, value uint8, usage string)
func Uint8VarP(p *uint8, name string, shorthand string, value uint8, usage string)
func UintP(name string, shorthand string, value uint, usage string) *uint
func UintSlice(name string, value []uint, usage string) *[]uint
func UintSliceP(name string, shorthand string, value []uint, usage string) *[]uint
func UintSliceVar(p *[]uint, name string, value []uint, usage string)
func UintSliceVarP(p *[]uint, name string, shorthand string, value []uint, usage string)
func UintVar(p *uint, name string, value uint, usage string)
func UintVarP(p *uint, name string, shorthand string, value uint, usage string)
func UnquoteUsage(flag *Flag) (name string, usage string)

var Usage func()

type Value interface {
	Set(string) error
	String() string
	Type() string
}
type ValueRequiredError struct {
	flag                *Flag
	specifiedName       string
	specifiedShorthands string
}

func (*ValueRequiredError) Error() string
func (*ValueRequiredError) GetFlag() *Flag
func (*ValueRequiredError) GetSpecifiedName() string
func (*ValueRequiredError) GetSpecifiedShortnames() string
func Var(value Value, name string, usage string)
func VarP(value Value, name string, shorthand string, usage string)
func Visit(fn func(*Flag))
func VisitAll(fn func(*Flag))

type notExistErrorMessageType int
type parseFunc func(flag *Flag, value string) error
