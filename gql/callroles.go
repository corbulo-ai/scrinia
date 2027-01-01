package gql

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// Call roles: what a call is to a reader of the graph — a taint source, a sink, a sanitizer, a
// credential taker, a guard — by the table the reader is given (Config.CallRoles),
// keyed by the call's stored callee key (the exact library identity the link resolved). The table is the reader's
// own judgement, never stored in the index; a name never decides a role, so a call whose callee did not resolve to a ruled library callee
// has none.

// CallRoleEntry is one entry of the role table: the callee key, the role (a CallRole value), its kind, the 0-based
// arguments it names and why the callee has it.
type CallRoleEntry struct {
	Key, Role, Kind string
	Args            []int
	Why             string
}

// CallRoleTable is the role table a document's call roles are read from (Config.CallRoles).
type CallRoleTable struct {
	byKey  map[string][]CallRoleEntry
	byRole map[string][]string // role → its callee keys, sorted
	keys   []KeyLibrary
	// commands are the options a program takes a secret by: no command is shown without them
	commands withheld.Options
	// managers are the names of package managers' files: which of a repository's were not read is not said without them
	managers query.ManagerFiles
	// readAt is what the library of a callee was read at (WithReadAt); nil: not known to this reader
	readAt func(key string) (library string, versions []string)
	// keysOnly: the table states the calls that take a key and nothing of the others
	keysOnly bool
}

// KeyLibrary states which functions of a library take a key that signs (gql/keycalls): Keys the arguments
// that take one, by function; Others the functions that take none. A function of its types in neither may take one in any
// argument. Language is that of the programs that use it, by its name in the index.
type KeyLibrary struct {
	Language string
	Runtime  string // what the names of the language's own functions begin with
	Package  string
	Types    []string
	Keys     map[string][]int
	Others   map[string]bool
}

// callRoleNames are the schema's CallRole values.
var callRoleNames = []string{"source", "sink", "sanitizer", "credential", "guard", "gate", "middleware"}

// NewCallRoleTable is the table of entries es; an entry with no key, a role the schema does not
// name, no kind or no reason fails it. Commands are the options programs take a secret by, and a table without them fails; keys are the
// libraries whose functions take a key that signs.
func NewCallRoleTable(es []CallRoleEntry, commands withheld.Options, keys ...KeyLibrary) (*CallRoleTable, error) {
	if len(commands) == 0 {
		return nil, errors.New("gql: the call role table is given no options of commands")
	}
	t := &CallRoleTable{byKey: map[string][]CallRoleEntry{}, byRole: map[string][]string{}, keys: keys, commands: commands}
	for _, e := range es {
		switch {
		case e.Key == "" || e.Kind == "" || e.Why == "":
			return nil, fmt.Errorf("gql: call role entry %+v: a key, a kind and a reason are required", e)
		case !slices.Contains(callRoleNames, e.Role):
			return nil, fmt.Errorf("gql: call role entry %s: role %q is no CallRole", e.Key, e.Role)
		}
		t.byKey[e.Key] = append(t.byKey[e.Key], e)
		if !slices.Contains(t.byRole[e.Role], e.Key) {
			t.byRole[e.Role] = append(t.byRole[e.Role], e.Key)
		}
	}
	for _, ks := range t.byRole {
		slices.Sort(ks)
	}
	return t, nil
}

// LaterSettings are settings of the files of one name that an index holds only from a model version on (registry.ManagerFiles).
type LaterSettings = query.LaterSettings

// WithManagerFiles gives the table the names of the files package managers read settings from, and of the manifests that state some
// (query.ManagerFiles), and returns it.
func (t *CallRoleTable) WithManagerFiles(files, manifests []string, later []LaterSettings) *CallRoleTable {
	t.managers = query.ManagerFiles{Files: files, Manifests: manifests, Later: later}
	return t
}

// WithReadAt gives the table which library a callee is of, and the versions of it that what is known of the callee was read at, and
// returns it.
func (t *CallRoleTable) WithReadAt(of func(key string) (library string, versions []string)) *CallRoleTable {
	t.readAt = of
	return t
}

// KeysOnly marks the table as one that states only which calls take a key (gql/keycalls), and returns it: what is a
// secret is masked by it, and a question of a call's role is refused, since "none" would not be true.
func (t *CallRoleTable) KeysOnly() *CallRoleTable {
	t.keysOnly = true
	return t
}

var errNoCallRoles = errors.New("the call role table is not configured for this reader")

// CodeNoCallRoles is the code of the error of a field that asks a call's role of a reader that has no table of them.
const CodeNoCallRoles = "no_call_roles"

// errKeysOnly refuses a question of a call's role that the reader's table does not answer.
var errKeysOnly = query.Refuse(query.InvalidArguments, errors.New("this reader has no table of call roles (source, sink, sanitizer, guard, gate, middleware): name the functions themselves, as in ops(callee: [\"os/exec.Command\"])"))

// roles is the table to answer a question of roles from.
func (e *Engine) roles() (*CallRoleTable, error) {
	switch t := e.cfg.CallRoles; {
	case t == nil:
		return nil, errNoCallRoles
	case t.keysOnly:
		return nil, errKeysOnly
	default:
		return t, nil
	}
}

// callRoleFacts are op node n's role entries as CallRoleFact objects: the entries of each name its callees go by.
// Any other operation has none.
func (e *Engine) callRoleFacts(n *query.Node) (any, error) {
	table, err := e.roles()
	if err != nil {
		return nil, err
	}
	out := []*obj{}
	if op := attr(n, "op"); op != "Call" {
		return out, nil
	}
	for _, k := range n.RuleNames() {
		for _, en := range table.byKey[k] {
			o := newObj("CallRoleFact")
			o.vals["role"], o.vals["kind"], o.vals["why"] = en.Role, en.Kind, en.Why
			args := make([]any, len(en.Args))
			for i, a := range en.Args {
				args[i] = a
			}
			o.vals["arguments"] = args
			out = append(out, o)
		}
	}
	return out, nil
}

// callRolePred is the name predicate of ops(callRole:): the calls whose callee key is a key of the table's entries
// of one of the roles named, matched exactly.
func (e *Engine) callRolePred(roles []string) (map[string]any, error) {
	table, err := e.roles()
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, r := range roles {
		for _, k := range table.byRole[r] {
			keys = append(keys, regexp.QuoteMeta(k))
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("callRole: the role table holds no entry of %s", strings.Join(roles, ", "))
	}
	return nameOf("callee", "^("+strings.Join(keys, "|")+")$"), nil
}

// opCallRoles adds Op.callRoles to an op row.
func (e *Engine) opCallRoles(o *obj, n *query.Node) {
	o.lazy["size"] = func(ctx context.Context, _ call) (any, error) { return e.sizeOf(ctx, n) }
	o.lazy["flushTimers"] = func(ctx context.Context, _ call) (any, error) { return e.flushTimers(ctx, n) }
	o.lazy["syncs"] = func(ctx context.Context, c call) (any, error) { return e.syncsAfter(ctx, n, c.args) }
	o.lazy["waitLimits"] = func(ctx context.Context, _ call) (any, error) { return e.waitsOf(ctx, n) }
	o.lazy["loops"] = func(ctx context.Context, _ call) (any, error) { return e.loopsOf(ctx, n) }
	o.lazy["claims"] = func(ctx context.Context, _ call) (any, error) { return e.claimsOf(ctx, n) }
	o.lazy["claimedBy"] = func(ctx context.Context, _ call) (any, error) { return e.claimedBy(ctx, n) }
	o.lazy["callRoles"] = func(context.Context, call) (any, error) { return e.callRoleFacts(n) }
	o.lazy["compares"] = func(ctx context.Context, _ call) (any, error) { return e.comparesText(ctx, n) }
	o.lazy["changesText"] = func(ctx context.Context, _ call) (any, error) { return e.changesText(ctx, n) }
}
