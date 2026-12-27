package typescript

import (
	"sort"
	"strings"
)

// nodeBuiltins are Node's built-in modules: require('module').builtinModules of Node.js v24.21.0, re-derived
// for this package (the old engines' generated list agrees). Each is importable bare or with the node: scheme.
var nodeBuiltins = map[string]bool{"_http_agent": true, "_http_client": true, "_http_common": true,
	"_http_incoming": true, "_http_outgoing": true, "_http_server": true, "_stream_duplex": true,
	"_stream_passthrough": true, "_stream_readable": true, "_stream_transform": true, "_stream_wrap": true,
	"_stream_writable": true, "_tls_common": true, "_tls_wrap": true, "assert": true, "assert/strict": true,
	"async_hooks": true, "buffer": true, "child_process": true, "cluster": true, "console": true, "constants": true,
	"crypto": true, "dgram": true, "diagnostics_channel": true, "dns": true, "dns/promises": true, "domain": true,
	"events": true, "fs": true, "fs/promises": true, "http": true, "http2": true, "https": true, "inspector": true,
	"inspector/promises": true, "module": true, "net": true, "os": true, "path": true, "path/posix": true,
	"path/win32": true, "perf_hooks": true, "process": true, "punycode": true, "querystring": true, "readline": true,
	"readline/promises": true, "repl": true, "stream": true, "stream/consumers": true, "stream/promises": true,
	"stream/web": true, "string_decoder": true, "sys": true, "timers": true, "timers/promises": true, "tls": true,
	"trace_events": true, "tty": true, "url": true, "util": true, "util/types": true, "v8": true, "vm": true,
	"wasi": true, "worker_threads": true, "zlib": true}

// nodePrefixOnly are the built-ins that exist only with the node: scheme (the same list's node:-prefixed entries).
var nodePrefixOnly = map[string]bool{"sea": true, "sqlite": true, "test": true, "test/reporters": true}

// builtin returns the Standard identity of a Node built-in specifier ("node:fs" for "fs" and "node:fs").
func builtin(spec string) (string, bool) {
	if name, ok := strings.CutPrefix(spec, "node:"); ok {
		if nodeBuiltins[name] || nodePrefixOnly[name] {
			return spec, true
		}
		return "", false
	}
	if nodeBuiltins[spec] {
		return "node:" + spec, true
	}
	return "", false
}

// StandardModules returns the identities of Node's built-in modules ("node:fs", …), sorted: the modules of the
// Standard tier (LIB-3) besides the environment globals; the catalogue's Node package declares them its paths.
func StandardModules() []string {
	out := make([]string, 0, len(nodeBuiltins)+len(nodePrefixOnly))
	for name := range nodeBuiltins {
		out = append(out, "node:"+name)
	}
	for name := range nodePrefixOnly {
		out = append(out, "node:"+name)
	}
	sort.Strings(out)
	return out
}
