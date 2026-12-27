package registry

import (
	"sort"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// notNilAt are the results summary s says are not nil, whatever the call does; or, with conditional, under a condition.
func notNilAt(s *catalog.Summary, conditional bool) []uint8 {
	var out []uint8
	for _, f := range s.Facts {
		plain := catalog.NotNil(f.Of.Index)
		if f.Lit != nil && *f.Lit == *plain.Lit && f.Of == plain.Of && f.Passed == nil && f.Measure == plain.Measure && f.Op == plain.Op && (len(f.When) > 0) == conditional {
			out = append(out, f.Of.Index)
		}
	}
	return out
}

// Every hand-written and hunted rule that says a result is not nil whatever the call does, each compared with the
// library's source: the function returns the address of a value it makes, a struct value in an interface, a closure
// or, for the servers, one of the errors its body returns, none of which is nil.
func TestRulesThatStateNeverNil(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	var got []string
	for _, p := range pkgs {
		if p.Name == "ported" {
			continue
		}
		for _, e := range p.Entries {
			if e.Summary == nil {
				continue
			}
			for _, r := range notNilAt(e.Summary, false) {
				got = append(got, e.Callee.String()+" "+strconv.Itoa(int(r)))
			}
		}
	}
	sort.Strings(got)
	want := []string{
		"container/list.List#PushBack 0", "container/list.List#PushFront 0",
		"context#Background 0", "context#TODO 0", "context#WithoutCancel 0",
		"context#WithCancel 0", "context#WithCancel 1", "context#WithCancelCause 0", "context#WithCancelCause 1",
		"context#WithDeadline 0", "context#WithDeadline 1", "context#WithTimeout 0", "context#WithTimeout 1",
		"crypto/hmac#New 0", "flag#Bool 0", "flag#Duration 0", "flag#Float64 0", "flag#Int 0", "flag#Int64 0", "flag#String 0", "flag#Uint 0", "flag#Uint64 0",
		"flag.FlagSet#Bool 0", "flag.FlagSet#Duration 0", "flag.FlagSet#Float64 0", "flag.FlagSet#Int 0", "flag.FlagSet#Int64 0", "flag.FlagSet#String 0", "flag.FlagSet#Uint 0", "flag.FlagSet#Uint64 0",
		"github.com/gin-gonic/gin#New 0", "github.com/gin-gonic/gin#Default 0", "github.com/gin-gonic/gin.RouterGroup#Group 0",
		"github.com/go-chi/chi#NewRouter 0", "github.com/go-chi/chi#NewMux 0",
		"github.com/go-chi/chi.Mux#Route 0", "github.com/go-chi/chi.Mux#Group 0", "github.com/go-chi/chi.Mux#With 0",
		"github.com/go-chi/chi/v5#NewRouter 0", "github.com/go-chi/chi/v5#NewMux 0",
		"github.com/go-chi/chi/v5.Mux#Route 0", "github.com/go-chi/chi/v5.Mux#Group 0", "github.com/go-chi/chi/v5.Mux#With 0",
		"github.com/gofiber/fiber/v2#New 0", "github.com/gofiber/fiber/v2.App#Group 0", "github.com/gofiber/fiber/v2.App#Route 0",
		"github.com/gofiber/fiber/v2.Group#Group 0", "github.com/gofiber/fiber/v2.Group#Route 0",
		"github.com/golang-jwt/jwt/v5#New 0", "github.com/golang-jwt/jwt/v5#NewWithClaims 0",
		"github.com/gorilla/mux#NewRouter 0", "github.com/gorilla/mux.Router#HandleFunc 0", "github.com/gorilla/mux.Router#Handle 0",
		"github.com/gorilla/mux.Router#PathPrefix 0", "github.com/gorilla/mux.Router#NewRoute 0", "github.com/gorilla/mux.Route#Subrouter 0",
		"github.com/hibiken/asynq#NewTask 0", "github.com/julienschmidt/httprouter#New 0",
		"github.com/labstack/echo/v4#New 0", "github.com/labstack/echo/v4.Echo#Group 0", "github.com/labstack/echo/v4.Group#Group 0",
		"github.com/redis/go-redis/v9.cmdable#Publish 0", "github.com/redis/go-redis/v9.Client#Subscribe 0", "github.com/redis/go-redis/v9.Client#PSubscribe 0",
		"github.com/segmentio/kafka-go#NewReader 0",
		"github.com/stretchr/testify/assert#New 0", "github.com/stretchr/testify/require#New 0",
		"go.temporal.io/sdk/internal.SearchAttributeKeyKeyword#ValueSet 0", "go.temporal.io/sdk/internal.SearchAttributeKeyString#ValueSet 0",
		"go.temporal.io/sdk/internal.TestWorkflowEnvironment#OnActivity 0", "go.temporal.io/sdk/internal.TestWorkflowEnvironment#OnGetVersion 0",
		"go.temporal.io/sdk/internal.TestWorkflowEnvironment#OnWorkflow 0",
		"go.temporal.io/sdk/internal.WorkflowTestSuite#NewTestActivityEnvironment 0", "go.temporal.io/sdk/internal.WorkflowTestSuite#NewTestWorkflowEnvironment 0",
		"go.temporal.io/sdk/temporal#NewApplicationError 0", "go.temporal.io/sdk/temporal#NewNonRetryableApplicationError 0",
		"golang.org/x/sync/semaphore#NewWeighted 0",
		"net/http#ListenAndServe 0", "net/http#ListenAndServeTLS 0", "net/http#Serve 0", "net/http#ServeTLS 0",
	}
	// pflag's functions that make a flag's variable return its address, on the command line's set and on a set, with and
	// without a shorthand
	for _, typ := range []string{"Bool", "BoolSlice", "BytesBase64", "BytesHex", "Count", "Duration", "DurationSlice", "Float32",
		"Float32Slice", "Float64", "Float64Slice", "IP", "IPMask", "IPNet", "IPNetSlice", "IPSlice", "Int", "Int16", "Int32", "Int32Slice",
		"Int64", "Int64Slice", "Int8", "IntSlice", "String", "StringArray", "StringSlice", "StringToInt", "StringToInt64",
		"StringToString", "Time", "Uint", "Uint16", "Uint32", "Uint64", "Uint8", "UintSlice"} {
		for _, of := range []string{"github.com/spf13/pflag#", "github.com/spf13/pflag.FlagSet#"} {
			want = append(want, of+typ+" 0", of+typ+"P 0")
		}
	}
	sort.Strings(want)
	require.Equal(t, want, got)
}

// What a call of the assembled catalogue is told, after a hand-written rule has replaced a recorded one.
func TestNeverNilInTheAssembledCatalogue(t *testing.T) {
	c, err := Catalogue()
	require.NoError(t, err)
	summary := func(callee catalog.Callee) *catalog.Summary {
		var out *catalog.Summary
		for _, e := range c.Lookup(callee) {
			if e.Summary != nil {
				require.Nil(t, out, "%s: one summary", callee)
				out = e.Summary
			}
		}
		require.NotNil(t, out, callee.String())
		return out
	}
	for callee, results := range map[catalog.Callee][]uint8{
		catalog.Fn("context", "WithTimeout"):            {0, 1},
		catalog.Fn("context", "WithCancel"):             {0, 1},
		catalog.Fn("context", "WithValue"):              {0},
		catalog.Fn("context", "Background"):             {0},
		catalog.M("container/list", "List", "PushBack"): {0},
		catalog.Fn("flag", "String"):                    {0},
		catalog.Fn("time", "NewTicker"):                 {0},
		catalog.Fn("crypto/md5", "New"):                 {0},
		catalog.Fn("net/http/httptest", "NewRecorder"):  {0},
		catalog.M("net/http", "Request", "WithContext"): {0},
		catalog.Fn("bytes", "NewBufferString"):          {0},
		catalog.Fn("strings", "NewReader"):              {0},
	} {
		require.Equal(t, results, notNilAt(summary(callee), false), callee.String())
	}
	for _, callee := range []catalog.Callee{
		catalog.M("github.com/redis/go-redis/v9", "PubSub", "ReceiveMessage"), // nil beside an error
		catalog.Fn("net/http", "NewRequest"),                                  // nil beside an error
		catalog.M("github.com/redis/go-redis/v9", "Cmdable", "Publish"),       // an interface: a program's own may return nil
		catalog.M("github.com/go-chi/chi/v5", "Router", "Group"),
		catalog.M("github.com/gin-gonic/gin", "IRouter", "Group"),
		catalog.M("github.com/gofiber/fiber/v2", "Router", "Group"),
		catalog.Fn("github.com/decred/dcrd/wire", "NewMsgTx"), // its contract cites no line of the library
		catalog.M("container/list", "List", "InsertBefore"),   // nil for a mark of another list
	} {
		require.Empty(t, notNilAt(summary(callee), false), callee.String())
	}
	for _, callee := range []catalog.Callee{catalog.M("github.com/redis/go-redis/v9", "PubSub", "ReceiveMessage"), catalog.Fn("net/http", "NewRequest")} {
		require.Equal(t, []uint8{0}, notNilAt(summary(callee), true), "%s: not nil when the error is nil", callee)
	}
}

// No rule of a language whose absent value is not nil, or whose contracts were not compared with the library's source,
// states the fact: a status number of 0 (pthread_mutex_lock's success), a comparison's 0, a null handed back.
func TestNeverNilIsNotStatedOfNumbersAndOperands(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, p := range pkgs {
		for _, e := range p.Entries {
			if e.Summary == nil {
				continue
			}
			switch e.Callee.Name {
			case "pthread_mutex_lock", "atexit", "compare", "indexOf", "includes", "freeze", "seal", "preventExtensions", "try_lock", "acquire":
				seen[e.Callee.Name] = true
				require.Empty(t, notNilAt(e.Summary, false), "%s: %s", p.Name, e.Callee)
			}
		}
	}
	for _, name := range []string{"pthread_mutex_lock", "compare", "freeze", "try_lock", "acquire"} {
		require.True(t, seen[name], name)
	}
}

// A rule that says a result is never nil, by its contract or by a fact without a condition, says nowhere else that it
// may be: not in another contract, not in a contract or a fact under a condition ("nil when there is an error"), and
// not by a fact that says it is not nil only under one. Every rule is asked, of each of its results.
func TestNeverNilContradictsNoRule(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	mayBeNil := func(r *catalog.Result, slot uint8) bool {
		return r != nil && r.Slot == slot && r.Cell == "" && (r.Nil == catalog.NilMaybe || r.Nil == catalog.NilAlways)
	}
	var wrong []string
	several := 0
	for _, p := range pkgs {
		for _, e := range p.Entries {
			if e.Summary == nil {
				continue
			}
			never := map[uint8]bool{}
			for _, slot := range notNilAt(e.Summary, false) {
				never[slot] = true
			}
			for _, r := range e.Summary.Results {
				if r.Nil == catalog.NilNever && r.Cell == "" {
					never[r.Slot] = true
				}
			}
			if len(never) > 0 && e.Summary.NResults > 1 {
				several++
			}
			for slot := range never {
				says := func(what string) {
					wrong = append(wrong, p.Name+": "+e.Callee.String()+" result "+strconv.Itoa(int(slot))+" is never nil, and "+what)
				}
				for i := range e.Summary.Results {
					if mayBeNil(&e.Summary.Results[i], slot) {
						says("another contract says it may be")
					}
				}
				for _, k := range e.Summary.Conditional {
					if mayBeNil(k.Result, slot) {
						says("a contract under a condition says it may be")
					}
				}
				for _, f := range e.Summary.Facts {
					ofNil := f.Of == catalog.Res(slot) && f.Passed == nil && f.Measure == catalog.MeasureValue && f.Lit != nil && f.Lit.Kind == catalog.LitNil
					if ofNil && f.Op == catalog.CompareEq {
						says("a fact says it is nil")
					}
					if ofNil && f.Op == catalog.CompareNe && len(f.When) > 0 {
						says("a fact says so only under a condition")
					}
				}
			}
		}
	}
	require.NotZero(t, several, "rules with several results are asked too")
	sort.Strings(wrong)
	require.Empty(t, wrong)
}
