// Package sql is the catalogue of database/sql: database operations and transactions.
package sql

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "database/sql"

// Package is the database/sql catalogue package.
var Package = &c.Package{ID: 5, Name: "sql", Entries: entries()}

func entries() []c.Entry {
	var out []c.Entry
	for _, recv := range []string{"DB", "Tx", "Conn", "Stmt"} {
		for _, m := range []string{"Query", "QueryContext", "QueryRow", "QueryRowContext", "Exec", "ExecContext", "Prepare", "PrepareContext"} {
			// a Stmt is prepared already; a Conn declares only the Context forms
			if recv == "Stmt" && (m == "Prepare" || m == "PrepareContext") || recv == "Conn" && !strings.HasSuffix(m, "Context") {
				continue
			}
			out = append(out, c.Rule(c.M(pkg, recv, m), c.Entry{Labels: []model.LabelKind{model.LabelStore}, Access: access(recv, m)}))
		}
	}
	// Begin and BeginTx start the transaction they return (sql.go:1940 "BeginTx starts a transaction"); Commit and
	// Rollback end it (:2309, :2338)
	tx := []model.LabelKind{model.LabelStore, model.LabelTransaction}
	for _, recv := range []string{"DB", "Conn"} {
		for _, m := range []string{"Begin", "BeginTx"} {
			if recv == "Conn" && m == "Begin" {
				continue // a Conn declares only BeginTx
			}
			out = append(out, c.Rule(c.M(pkg, recv, m), c.Entry{Labels: tx, Events: []c.Event{{Kind: c.EventTxBegin, Object: c.Res(0)}}}))
		}
	}
	out = append(out, c.Rule(c.M(pkg, "Tx", "Commit"), c.Entry{Labels: tx, Events: []c.Event{{Kind: c.EventTxCommit, Object: c.Recv()}}}),
		c.Rule(c.M(pkg, "Tx", "Rollback"), c.Entry{Labels: tx, Events: []c.Event{{Kind: c.EventTxRollback, Object: c.Recv()}}}),
		c.Rule(c.Fn(pkg, "Open"), c.Entry{Labels: []model.LabelKind{model.LabelStore}}))
	return out
}

// access is which way a statement method moves data (go1.25.7 src/database/sql/sql.go): Exec runs a statement that
// returns no rows (sql.go:1679 "Exec executes a query without returning any rows", Tx :2519, Stmt :2662), a write;
// Query and QueryRow run the query text they are given (:1749 "typically a SELECT"), Prepare prepares it (:1606):
// the statement's verb decides, read from its text (argument 0, after the context in the Context forms). A Stmt's
// Query has no text at the call: not known.
func access(recv, m string) []c.Access {
	text := c.Arg(0)
	if strings.HasSuffix(m, "Context") {
		text = c.Arg(1)
	}
	switch {
	case strings.HasPrefix(m, "Exec"):
		return []c.Access{c.Write(model.LabelStore)}
	case recv == "Stmt":
		return nil
	}
	return []c.Access{c.ByStatement(model.LabelStore, text)}
}
