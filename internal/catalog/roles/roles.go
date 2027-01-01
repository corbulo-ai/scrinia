// Package roles is the catalogue of what the operands of effect callees are to the effect: the path of a file
// operation, the data written, the query and its parameters, the command and its arguments, the URL, a format
// string, a template's text and data. Each rule was read from the callee's source (testdata/oracles.txt); the labels
// of these callees are their own packages' rules.
package roles

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the operand-role catalogue package.
var Package = &c.Package{ID: 32, Name: "roles", Entries: entries(), Cells: []c.Cell{
	{Name: clientTimeout, Field: &c.FieldRef{Pkg: "net/http", Type: "Client", Name: "Timeout"}, Source: "net/http@go1.25.7 src/net/http/client.go:192-197: deadline reads c.Timeout"},
	{Name: clientTransport, Field: &c.FieldRef{Pkg: "net/http", Type: "Client", Name: "Transport"}, Source: "net/http@go1.25.7 src/net/http/client.go:199-204: transport reads c.Transport"},
}}

const (
	clientTimeout   = "net/http.Client.Timeout"
	clientTransport = "net/http.Client.Transport"
)

func entries() []c.Entry {
	type role = c.OperandRole
	at := func(r model.EffectRole, e c.Endpoint) role { return role{Role: r, At: e} }
	arg := func(r model.EffectRole, i uint8) role { return at(r, c.Arg(i)) }
	// ofClient is what limits a call of a client: its Timeout, above zero (client.go:192-197), and its transport; with none,
	// DefaultTransport (client.go:199-204), which waits 30 s to connect.
	timeout := c.CellOf(c.Recv(), clientTimeout)
	ofClient := []role{{Role: model.EffectWaitOwner, At: c.Recv()}, {Role: model.EffectWait, At: timeout},
		{Role: model.EffectWaitZeroUnlimited, At: timeout}, {Role: model.EffectWaitNegativeUnlimited, At: timeout},
		{Role: model.EffectWaitBy, At: c.CellOf(c.Recv(), clientTransport)},
		{Role: model.EffectWaitOwner, Text: "net/http.DefaultTransport"}, {Role: model.EffectWaitConnect, Text: "30"},
		// DefaultClient is &Client{} (client.go:109): it states no Timeout and no transport, where the program sets none
		{Role: model.EffectWaitUnlimited, Of: "net/http.DefaultClient"},
		{Role: model.EffectWaitOwner, Text: "net/http.DefaultClient", Of: "net/http.DefaultClient"}}
	client := func(name string, roles ...role) c.Entry {
		return c.Rule(c.M("net/http", "Client", name), c.Entry{Roles: append(roles, ofClient...), RolesComplete: true})
	}
	// ofDefault is what limits a call of DefaultClient (client.go:109: &Client{}, no Timeout): nothing, but its transport's
	// limit on connecting (transport.go:45-56: 30 s), where the program changes neither
	ofDefault := []role{{Role: model.EffectWaitUnlimited}, {Role: model.EffectWaitOwner, Text: "net/http.DefaultClient"},
		{Role: model.EffectWaitOwner, Text: "net/http.DefaultTransport"}, {Role: model.EffectWaitConnect, Text: "30"}}
	method := func(m model.RequestMethod) role { return role{Role: model.EffectMethod, Method: m} }
	rule := func(callee c.Callee, variadic bool, roles ...role) c.Entry {
		// A role rule states no version range of its own: the callee's summary (another rule) is selected by version,
		// and a role rule with a range would be a rule set of that range without the summary. The version read is in
		// the oracle file.
		return c.Rule(callee, c.Entry{Roles: roles, RolesComplete: true, RolesVariadic: variadic})
	}
	// rebind is a call returning its query argument's text with the placeholders rewritten (sqlx's Rebind): the
	// argument is the result's one text part, and the result is computed from it. A rule replaces the callee's summary,
	// so it states the flow too; the driver name choosing the placeholder form is no part of the text the result holds.
	rebind := func(callee c.Callee, query uint8) c.Entry {
		return c.Rule(callee, c.Entry{Roles: []role{arg(model.EffectTextPart, query)}, RolesComplete: true,
			Summary: &c.Summary{Params: query + 1, NResults: 1, Complete: true, Flows: []c.Flow{{From: c.Arg(query), To: c.Res(0), How: c.HowDerived}}}})
	}
	into := func(name string) c.Entry {
		return rule(c.M("bufio", "Writer", name), false, at(model.EffectFillsBuffer, c.Recv()))
	}
	// unset: Command makes &Cmd{Path, Args} (exec.go:398-402), and CommandContext sets ctx and Cancel of one (exec.go:478-489)
	unset := func(field string) role { return role{Role: model.EffectMadeUnset, Text: "os/exec.Cmd." + field} }
	out := []c.Entry{
		rule(c.Fn("os", "ReadFile"), false, arg(model.EffectPath, 0)),
		rule(c.Fn("os", "WriteFile"), false, arg(model.EffectPath, 0), arg(model.EffectData, 1), arg(model.EffectMode, 2)),
		rule(c.Fn("io/ioutil", "WriteFile"), false, arg(model.EffectPath, 0), arg(model.EffectData, 1), arg(model.EffectMode, 2)),
		rule(c.Fn("os", "Open"), false, arg(model.EffectPath, 0)),
		rule(c.Fn("os", "Create"), false, arg(model.EffectPath, 0)),
		rule(c.Fn("os", "OpenFile"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 2)),
		rule(c.M("os", "File", "Write"), false, arg(model.EffectData, 0), at(model.EffectWritesThrough, c.Recv())),
		rule(c.M("os", "File", "WriteString"), false, arg(model.EffectData, 0), at(model.EffectWritesThrough, c.Recv())),
		rule(c.M("os", "File", "WriteAt"), false, arg(model.EffectData, 0), at(model.EffectWritesThrough, c.Recv())),
		rule(c.M("os", "File", "Sync"), false, at(model.EffectSyncs, c.Recv())),
		rule(c.Fn("os", "Chmod"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.M("os", "File", "Chmod"), false, arg(model.EffectMode, 0)),
		rule(c.Fn("os", "Mkdir"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.Fn("os", "MkdirAll"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.Fn("os", "Remove"), false, arg(model.EffectPath, 0)),
		// the other functions that take a path: the file or the folder they work on
		rule(c.Fn("os", "Link"), false, arg(model.EffectPath, 0), arg(model.EffectPath, 1)),
		rule(c.Fn("os", "Symlink"), false, arg(model.EffectPath, 0), arg(model.EffectPath, 1)),
		// a buffer over a writer (bufio.go: Writer): what fills it, and what writes it out
		rule(c.M("bufio", "Writer", "Flush"), false, at(model.EffectFlushes, c.Recv())),
		into("Write"), into("WriteString"), into("WriteByte"), into("WriteRune"), into("ReadFrom"),
		rule(c.Fn("syscall", "Fsync"), false, arg(model.EffectSyncs, 0)),
		rule(c.Fn("syscall", "Fdatasync"), false, arg(model.EffectSyncs, 0)),
		rule(c.Fn("syscall", "Sync"), false, role{Role: model.EffectSyncs}),
		rule(c.Fn("golang.org/x/sys/unix", "Fsync"), false, arg(model.EffectSyncs, 0)),
		rule(c.Fn("golang.org/x/sys/unix", "Fdatasync"), false, arg(model.EffectSyncs, 0)),
		rule(c.Fn("golang.org/x/sys/unix", "Sync"), false, role{Role: model.EffectSyncs}),
		rule(c.Fn("golang.org/x/sys/unix", "Syncfs"), false, arg(model.EffectSyncs, 0)),
		rule(c.Fn("os", "Rename"), false, arg(model.EffectPath, 0), arg(model.EffectPath, 1)),
		rule(c.Fn("syscall", "Chmod"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.Fn("syscall", "Fchmod"), false, arg(model.EffectMode, 1)),
		rule(c.Fn("syscall", "Fchmodat"), false, arg(model.EffectPath, 1), arg(model.EffectMode, 2)),
		rule(c.Fn("syscall", "Mkdir"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.Fn("syscall", "Mkdirat"), false, arg(model.EffectPath, 1), arg(model.EffectMode, 2)),
		rule(c.Fn("syscall", "Mknod"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.Fn("syscall", "Mknodat"), false, arg(model.EffectPath, 1), arg(model.EffectMode, 2)),
		rule(c.Fn("syscall", "Creat"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.Fn("syscall", "Open"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 2)),
		rule(c.Fn("syscall", "Openat"), false, arg(model.EffectPath, 1), arg(model.EffectMode, 3)),
		rule(c.Fn("os/exec", "Command"), true, role{Role: model.EffectWaitNothing}, role{Role: model.EffectLimitNone},
			unset("Stdin"), unset("Stdout"), unset("Stderr"), unset("WaitDelay"), unset("Cancel"),
			arg(model.EffectCommand, 0), arg(model.EffectCommandArg, 1)), // the variadic one last (RolesVariadic)
		rule(c.Fn("os/exec", "CommandContext"), true, role{Role: model.EffectWaitNothing}, arg(model.EffectLimitKept, 0),
			unset("Stdin"), unset("Stdout"), unset("Stderr"), unset("WaitDelay"), role{Role: model.EffectMadeOwn, Text: "os/exec.Cmd.Cancel"},
			arg(model.EffectCommand, 1), arg(model.EffectCommandArg, 2)),
		// net/http client.go: Get, Head, Post and PostForm are DefaultClient's, which build their request with the
		// method named in the body (Client.Get: NewRequest("GET", url, nil); Head "HEAD"; Post "POST"; PostForm is
		// Post with the encoded form)
		rule(c.Fn("net/http", "Get"), false, append([]role{arg(model.EffectURL, 0), method(model.MethodGet)}, ofDefault...)...),
		rule(c.Fn("net/http", "Head"), false, append([]role{arg(model.EffectURL, 0), method(model.MethodHead)}, ofDefault...)...),
		rule(c.Fn("net/http", "Post"), false, append([]role{arg(model.EffectURL, 0), arg(model.EffectData, 2), method(model.MethodPost)}, ofDefault...)...),
		rule(c.Fn("net/http", "PostForm"), false, append([]role{arg(model.EffectURL, 0), arg(model.EffectData, 1), method(model.MethodPost)}, ofDefault...)...),
		client("Get", arg(model.EffectURL, 0), method(model.MethodGet)),
		client("Head", arg(model.EffectURL, 0), method(model.MethodHead)),
		client("Post", arg(model.EffectURL, 0), arg(model.EffectData, 2), method(model.MethodPost)),
		client("PostForm", arg(model.EffectURL, 0), arg(model.EffectData, 1), method(model.MethodPost)),
		// Client.Do sends the request it is given: its method and URL are those NewRequest gave it
		client("Do", arg(model.EffectRequest, 0), arg(model.EffectWaitWithin, 0)),
		// request.go: NewRequest(method, url, body) is NewRequestWithContext(context.Background(), method, url, body)
		rule(c.Fn("net/http", "NewRequest"), false, arg(model.EffectMethod, 0), arg(model.EffectURL, 1), arg(model.EffectData, 2), role{Role: model.EffectLimitNone}),
		rule(c.Fn("net/http", "NewRequestWithContext"), false, arg(model.EffectMethod, 1), arg(model.EffectURL, 2), arg(model.EffectData, 3), arg(model.EffectLimitKept, 0)),
		// WithContext and Clone return a copy of the request with the context given (request.go:368-376, 386-392)
		rule(c.M("net/http", "Request", "WithContext"), false, arg(model.EffectLimitKept, 0)),
		rule(c.M("net/http", "Request", "Clone"), false, arg(model.EffectLimitKept, 0)),
		rule(c.Fn("fmt", "Sprintf"), false, arg(model.EffectFormat, 0)),
		// print.go: Sprint formats its operands in order, adding a space between two operands when neither is a string
		rule(c.Fn("fmt", "Sprint"), true, arg(model.EffectTextPart, 0)),
		// sqlx bind.go: Rebind(bindType, query) returns query with each ? placeholder rewritten in the driver's form
		// ($n, :argn, @pn): the statement's text is the query's; DB.Rebind and Tx.Rebind call it with their driver's
		rebind(c.Fn("github.com/jmoiron/sqlx", "Rebind"), 1),
		rebind(c.M("github.com/jmoiron/sqlx", "DB", "Rebind"), 0),
		rebind(c.M("github.com/jmoiron/sqlx", "Tx", "Rebind"), 0),
		// path.Join joins its elements with slashes and cleans the result; url.JoinPath parses base and joins the
		// elements onto its path the same way; URL.JoinPath joins them onto the receiver's path; strings.Join puts
		// sep between the elements of a slice
		rule(c.Fn("path", "Join"), true, arg(model.EffectPathElement, 0)),
		rule(c.Fn("net/url", "JoinPath"), true, arg(model.EffectBase, 0), arg(model.EffectPathElement, 1)),
		rule(c.M("net/url", "URL", "JoinPath"), true, role{Role: model.EffectBase, At: c.Recv()}, arg(model.EffectPathElement, 0)),
		rule(c.Fn("strings", "Join"), false, arg(model.EffectSeparator, 1)),
		rule(c.Fn("fmt", "Fprintf"), false, arg(model.EffectFormat, 1)),
		rule(c.Fn("fmt", "Errorf"), false, arg(model.EffectFormat, 0)),
	}
	for _, m := range []string{"Query", "QueryRow", "Exec"} {
		out = append(out,
			rule(c.M("database/sql", "DB", m), true, arg(model.EffectQuery, 0), arg(model.EffectQueryParam, 1)),
			rule(c.M("database/sql", "DB", m+"Context"), true, arg(model.EffectQuery, 1), arg(model.EffectQueryParam, 2)),
			rule(c.M("database/sql", "Tx", m), true, arg(model.EffectQuery, 0), arg(model.EffectQueryParam, 1)),
			rule(c.M("database/sql", "Tx", m+"Context"), true, arg(model.EffectQuery, 1), arg(model.EffectQueryParam, 2)),
			rule(c.M("database/sql", "Conn", m+"Context"), true, arg(model.EffectQuery, 1), arg(model.EffectQueryParam, 2)))
		// pgx v5: a pool, a pooled connection, a connection and a transaction run the statement text after the
		// context with its arguments
		for _, r := range [][2]string{{"github.com/jackc/pgx/v5/pgxpool", "Pool"}, {"github.com/jackc/pgx/v5/pgxpool", "Conn"},
			{"github.com/jackc/pgx/v5", "Conn"}, {"github.com/jackc/pgx/v5", "Tx"}} {
			out = append(out, rule(c.M(r[0], r[1], m), true, arg(model.EffectQuery, 1), arg(model.EffectQueryParam, 2)))
		}
	}
	// pgx v5's CopyFrom copies rows into a table (copy_from.go): the table at argument 1, its columns at 2, the rows at 3
	for _, r := range [][2]string{{"github.com/jackc/pgx/v5/pgxpool", "Pool"}, {"github.com/jackc/pgx/v5/pgxpool", "Conn"},
		{"github.com/jackc/pgx/v5", "Conn"}, {"github.com/jackc/pgx/v5", "Tx"}} {
		out = append(out, rule(c.M(r[0], r[1], "CopyFrom"), false, arg(model.EffectTable, 1), arg(model.EffectFields, 2), arg(model.EffectData, 3)))
	}
	// pgx v5 rows.go: baseRows.Scan, behind these interfaces, scans values[i] into dest[i], as many as the columns
	for _, recv := range []string{"Row", "Rows", "CollectableRow"} {
		out = append(out, c.Rule(c.M("github.com/jackc/pgx/v5", recv, "Scan"), c.Entry{Roles: []role{arg(model.EffectColumn, 0)},
			RolesComplete: true, RolesVariadic: true, Contract: true}))
	}
	for _, pkg := range []string{"text/template", "html/template"} {
		out = append(out,
			rule(c.M(pkg, "Template", "Parse"), false, arg(model.EffectTemplateText, 0), role{Role: model.EffectWaitNothing}),
			rule(c.M(pkg, "Template", "Execute"), false, arg(model.EffectTemplateData, 1)))
	}
	out = append(out, rule(c.Fn("path/filepath", "Glob"), false, arg(model.EffectPath, 0), arg(model.EffectPattern, 0)))
	for _, name := range []string{"Open", "ReadFile", "Stat", "Lstat", "Readlink", "OpenRoot", "Create", "Remove", "RemoveAll", "Chown", "Lchown", "Chtimes"} {
		out = append(out, rule(c.M("os", "Root", name), false, arg(model.EffectPath, 0)))
	}
	for _, name := range []string{"Rename", "Link", "Symlink"} {
		out = append(out, rule(c.M("os", "Root", name), false, arg(model.EffectPath, 0), arg(model.EffectPath, 1)))
	}
	out = append(out, rule(c.M("os", "Root", "OpenFile"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 2)),
		rule(c.M("os", "Root", "WriteFile"), false, arg(model.EffectPath, 0), arg(model.EffectData, 1), arg(model.EffectMode, 2)),
		rule(c.M("os", "Root", "Mkdir"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.M("os", "Root", "MkdirAll"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)),
		rule(c.M("os", "Root", "Chmod"), false, arg(model.EffectPath, 0), arg(model.EffectMode, 1)))
	for pkg, names := range map[string][]string{
		"os":            {"RemoveAll", "Stat", "Lstat", "ReadDir", "Chdir", "Readlink", "Truncate", "Chown", "Lchown", "Chtimes", "CreateTemp", "MkdirTemp", "CopyFS", "OpenRoot"},
		"path/filepath": {"Walk", "WalkDir", "EvalSymlinks"},
		"io/ioutil":     {"ReadFile", "ReadDir", "TempFile", "TempDir"},
	} {
		for _, name := range names {
			out = append(out, rule(c.Fn(pkg, name), false, arg(model.EffectPath, 0)))
		}
	}
	return out
}
