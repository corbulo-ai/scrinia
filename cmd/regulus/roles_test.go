package main

import (
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/registry"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
)

// testRoles says what the calls of the tests' programs are to security. The program itself has no such table; one that has
// asks through bindings.WithRoles, as these tests do.
func testRoles(t *testing.T) *gql.CallRoleTable {
	t.Helper()
	of := func(role, kind string, argument []int, keys ...string) (out []gql.CallRoleEntry) {
		for _, k := range keys {
			out = append(out, gql.CallRoleEntry{Key: k, Role: role, Kind: kind, Args: argument, Why: "a call of the tests' programs"})
		}
		return out
	}
	var all []gql.CallRoleEntry
	for _, es := range [][]gql.CallRoleEntry{
		of("source", "request_input", nil, "net/http.Request.FormValue", "npm:express-serve-static-core.Request.get"),
		of("source", "archive_entry_name", nil, "archive/tar.Reader.Next"),
		of("sink", "sql_query", []int{0}, "database/sql.DB.Exec", "database/sql.DB.Query", "database/sql.Tx.Exec", "java:java.sql.Statement.executeQuery(java.lang.String)",
			"java:java.sql.Connection.prepareStatement(java.lang.String)", "py:sqlalchemy.text", "java:java.sql.Statement.execute(java.lang.String)"),
		of("sink", "sql_query", []int{1}, "c.sqlite3_exec"),
		of("sink", "file_path", []int{0}, "os.MkdirAll", "os.Open"),
		of("sink", "outbound_url", []int{2}, "net/http.NewRequestWithContext"),
		of("sink", "template_source", []int{0}, "html/template.Template.Parse", "text/template.Template.Parse"),
		of("sink", "shell_command", []int{0}, "py:os.system", "node:child_process.exec", "node:child_process.execSync"),
		of("sink", "code_eval", []int{0}, "py:builtins.eval"),
		of("sink", "deserialize", []int{0}, "py:pickle.loads"),
		of("credential", "secret_key", []int{1}, "crypto/hmac.New", "node:crypto.createHmac"),
		of("sanitizer", "containment", nil, "path/filepath.Base"),
		of("sanitizer", "canonicalize", []int{0}, "path/filepath.Clean"),
		of("sanitizer", "numeric_parse", []int{0}, "strconv.Atoi", "globalThis.parseInt", "globalThis.Number"),
		of("guard", "verification", nil, "crypto/hmac.Equal", "node:crypto.timingSafeEqual"),
		of("gate", "authentication", nil, "net/http.Request.BasicAuth"),
	} {
		all = append(all, es...)
	}
	table, err := gql.NewCallRoleTable(all, registry.CommandOptions())
	ok(t, err)
	return table
}

func withRoles(ask verification.Ask) verification.Ask {
	return verification.Ask(bindings.WithRoles(bindings.Ask(ask)))
}
