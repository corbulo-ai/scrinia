package ported

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// resultCorrection states a result (or a written memory) the old tables left unstated in a summary they marked
// complete: read again from the library source, or, where the source is not at hand or does not settle it, the
// summary is no longer said to be the whole boundary. source cites the library lines.
type resultCorrection struct {
	apply  func(s *c.Summary)
	source string
}

// external says results of the call hold a value from outside the program.
func external(src model.InputSource, results ...uint8) func(*c.Summary) {
	return func(s *c.Summary) {
		for _, r := range results {
			s.Externals = append(s.Externals, c.External{To: c.Res(r), Source: src})
		}
	}
}

// derived says inputs reach a result, computed.
func derived(result uint8, from ...c.Endpoint) func(*c.Summary) {
	return func(s *c.Summary) {
		for _, f := range from {
			s.Flows = append(s.Flows, c.Flow{From: f, To: c.Res(result), How: c.HowDerived})
		}
	}
}

// made says the library makes results from no input: a result contract states each (nil always, or as given).
func made(n c.Nil, results ...uint8) func(*c.Summary) {
	return func(s *c.Summary) {
		for _, r := range results {
			s.Results = append(s.Results, c.Result{Slot: r, Nil: n})
		}
	}
}

// incomplete says the summary is not the whole boundary: the unstated result is a gap at the call.
func incomplete(s *c.Summary) { s.Complete = false }

func all(fs ...func(*c.Summary)) func(*c.Summary) {
	return func(s *c.Summary) {
		for _, f := range fs {
			f(s)
		}
	}
}

const (
	std        = "std@go1.25.7 "
	notAtHand  = "the library source is not at hand: the unstated result is left a gap"
	notSettled = "the source does not settle the result from the call's inputs or one outside source: left a gap"
)

// complete says the record states the whole boundary: its reading stopped short of the body's end, and the body read
// to the end computes every result from the inputs the record states.
func complete(s *c.Summary) { s.Complete = true }

// readToEnd are re-read records whose reading stopped short ("the rest of the body is not read here", "… is not read
// here"), read to the end: each result is computed from the stated inputs and the package's constant tables alone —
// no package variable a program writes, no clock, no host — so the flows the record states are all its origins (the
// error result is nil or a fresh *NumError holding a copy of the string). Without it, an argument → result answer
// through a parse call stopped there open (Atoi(os.Getenv(…)) could only be undecided).
var readToEnd = map[c.Callee]resultCorrection{
	c.Fn("strconv", "Atoi"): {complete, std + "src/strconv/atoi.go:243-278 (the short-string loop over s's bytes, " +
		"else ParseInt(s, 10, 0)), 47-61 (syntaxError, rangeError, baseError, bitSizeError: &NumError{fn, Clone(str), err})"},
	c.Fn("strconv", "ParseInt"): {complete, std + "src/strconv/atoi.go:197-240 (the sign of s, ParseUint(s, base, " +
		"bitSize), the cutoff from bitSize), 73-170 (ParseUint)"},
	c.Fn("strconv", "ParseUint"): {complete, std + "src/strconv/atoi.go:73-170 (base and bitSize checked, the digits of " +
		"s accumulated below maxVal from bitSize), 283-328 (underscoreOK reads s), 16-18 (lower)"},
	c.Fn("strconv", "ParseFloat"): {complete, std + "src/strconv/atof.go:694-708 (parseFloatPrefix(s, bitSize)), " +
		"39-69 (special), 173-308 (readFloat), 412-692 (atof64exact, atof32exact, atof64, atof32 over the constant " +
		"pow10 tables; the package variable optimize only picks the path, never the value), eisel_lemire.go and " +
		"decimal.go (constant tables)"},
}

// resultCorrections are the rules the old tables marked complete while leaving a result unstated (testdata/
// result_oracles.txt has each one's line).
var resultCorrections = map[c.Callee]resultCorrection{
	c.M("bytes", "Buffer", "Write"):            {all(derived(0, c.Arg(0)), made(c.NilAlways, 1)), std + "src/bytes/buffer.go:181-188"},
	c.M("bytes", "Reader", "Seek"):             {derived(1, c.Arg(0), c.Arg(1), c.Recv()), std + "src/bytes/reader.go:116-134"},
	c.Fn("crypto/rand", "Read"):                {made(c.NilAlways, 1), std + "src/crypto/rand/rand.go:60-73"},
	c.Fn("encoding/hex", "Encode"):             {derived(0, c.Arg(1)), std + "src/encoding/hex/hex.go:45-53"},
	c.Fn("flag", "Arg"):                        {external(model.InputArgs, 0), std + "src/flag/flag.go:730-732"},
	c.Fn("io", "ReadFull"):                     {derived(0, c.Arg(0), c.Arg(1)), std + "src/io/io.go:327-355"},
	c.Fn("os", "Executable"):                   {external(model.InputHost, 0, 1), std + "src/os/executable.go:18-20"},
	c.Fn("os", "Getenv"):                       {external(model.InputEnv, 0), std + "src/os/env.go:101-105"},
	c.Fn("os", "Getwd"):                        {external(model.InputHost, 0, 1), std + "src/os/getwd.go:26-70"},
	c.Fn("os", "Hostname"):                     {external(model.InputHost, 0, 1), std + "src/os/sys.go:8-10"},
	c.Fn("os", "LookupEnv"):                    {external(model.InputEnv, 0, 1), std + "src/os/env.go:112-115"},
	c.Fn("os", "ReadFile"):                     {external(model.InputFile, 0), std + "src/os/file.go:867-905"},
	c.Fn("os", "Readlink"):                     {external(model.InputFile, 0), std + "src/os/file.go:449-451"},
	c.Fn("os", "UserHomeDir"):                  {external(model.InputEnv, 0, 1), std + "src/os/file.go:608-633"},
	c.Fn("path/filepath", "Abs"):               {external(model.InputHost, 1), std + "src/path/filepath/path.go:161-163, path_unix.go unixAbs"},
	c.Fn("runtime", "Caller"):                  {all(derived(0, c.Arg(0)), derived(1, c.Arg(0)), derived(2, c.Arg(0)), derived(3, c.Arg(0))), std + "src/runtime/extern.go:315-326"},
	c.Fn("runtime", "GOMAXPROCS"):              {incomplete, std + "src/runtime/debug.go:70-94: " + notSettled},
	c.Fn("runtime", "NumCPU"):                  {external(model.InputHost, 0), std + "src/runtime/debug.go:154-156"},
	c.Fn("runtime", "Version"):                 {made(c.NilUnknown, 0), std + "src/runtime/extern.go:379-381"},
	c.Fn("syscall", "Kill"):                    {all(derived(0, c.Arg(0), c.Arg(1)), external(model.InputHost, 0)), std + "src/syscall/zsyscall_linux_arm64.go:610-616"},
	c.Fn("time", "Now"):                        {external(model.InputClock, 0), std + "src/time/time.go:1343-1360"},
	c.Fn("cosmossdk.io/math", "LegacyOneDec"):  {made(c.NilUnknown, 0), "cosmossdk.io/math@v1.5.3 legacy_dec.go:71"},
	c.Fn("cosmossdk.io/math", "LegacyZeroDec"): {made(c.NilUnknown, 0), "cosmossdk.io/math@v1.5.3 legacy_dec.go:70"},
	c.Fn("cosmossdk.io/math", "ZeroInt"):       {made(c.NilUnknown, 0), "cosmossdk.io/math@v1.5.3 int.go:192"},
	c.Fn("github.com/cometbft/cometbft/types", "DefaultEvidenceParams"):  {made(c.NilUnknown, 0), "github.com/cometbft/cometbft@v0.38.23 types/params.go:105-111"},
	c.Fn("github.com/cometbft/cometbft/types", "DefaultValidatorParams"): {made(c.NilUnknown, 0), "github.com/cometbft/cometbft@v0.38.23 types/params.go:115-119"},
	c.Fn("github.com/cosmos/cosmos-sdk/x/auth/ante", "NewSetUpContextDecorator"): {made(c.NilUnknown, 0),
		"github.com/cosmos/cosmos-sdk@v0.53.8 x/auth/ante/setup.go:26-28"},
	c.M("github.com/cosmos/cosmos-sdk/baseapp", "BaseApp", "Info"):   {made(c.NilAlways, 1), "github.com/cosmos/cosmos-sdk@v0.53.8 baseapp/abci.go:137-147"},
	c.M("github.com/cosmos/cosmos-sdk/client", "Context", "GetNode"): {derived(1, c.Recv()), "github.com/cosmos/cosmos-sdk@v0.53.8 client/query.go:22-28"},
	c.Fn("github.com/cometbft/cometbft/crypto/ed25519", "GenPrivKey"): {external(model.InputRandom, 0),
		"github.com/cometbft/cometbft@v0.38.23 crypto/ed25519/ed25519.go:124-126"},
	c.Fn("golang.org/x/sys/unix", "Getpagesize"): {external(model.InputHost, 0), "golang.org/x/sys@v0.49.0 unix/pagesize_unix.go:13-15"},
	c.Fn("github.com/bgentry/speakeasy", "FAsk"): {external(model.InputStdin, 0, 1), "github.com/bgentry/speakeasy@v0.2.0 speakeasy.go:19-30"},
	c.Fn("github.com/fsouza/go-dockerclient", "NewAuthConfigurationsFromDockerCfg"): {all(external(model.InputFile, 0, 1), external(model.InputEnv, 0, 1)),
		"github.com/fsouza/go-dockerclient@v1.12.3 auth.go:138-144"},
	c.Fn("github.com/cosmos/cosmos-sdk/runtime/services", "NewReflectionService"): {incomplete,
		"github.com/cosmos/cosmos-sdk@v0.53.8 runtime/services/reflection.go:18-25: " + notSettled},
	c.Fn("cosmossdk.io/client/v2/helpers", "GetNodeHomeDirectory"):         {incomplete, notAtHand},
	c.M("github.com/cockroachdb/pebble/v2", "DB", "NewIter"):               {incomplete, notAtHand},
	c.Fn("github.com/cometbft/cometbft/types", "RawBytesMessageSignBytes"): {incomplete, notAtHand},
	c.Fn("github.com/martinboehm/bchutil", "DecodeAddress"):                {incomplete, notAtHand},
	c.Fn("github.com/martinboehm/bchutil", "PayToAddrScript"):              {incomplete, notAtHand},
	c.Fn("github.com/pirk/ecashutil", "DecodeAddress"):                     {incomplete, notAtHand},
	c.Fn("github.com/pirk/ecashutil", "PayToAddrScript"):                   {incomplete, notAtHand},
}
