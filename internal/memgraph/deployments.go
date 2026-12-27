package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// deploymentsSince is the first model version whose data entries say what a tool's record states of contracts put on a
// chain (the roles model.KeyRole.OfDeployed).
const deploymentsSince = 259

// Deployments are the contracts the generation's records of deployments state (query.Reader Deployments).
func (r *reader) Deployments(ctx context.Context) (*query.Deployments, error) {
	held, err := r.gr.dataRows(ctx)
	if err != nil {
		return nil, err
	}
	return &query.Deployments{Rows: held.deployed.shown, Absent: r.gr.absentFiles(holdsData), OutOfScope: r.gr.configOutOfScope(), Unread: held.deployed.unread, NotRecorded: r.gr.g.Pointer.Model < deploymentsSince}, nil
}

// deployedRows are the contracts and the events of accounts the record files state, as they are read, and, once every
// file is (joinDeployed), as they are shown.
type deployedRows struct {
	rows   []heldDeployment
	events []accountEvent
	shown  []query.Deployment
	unread []query.StartGap
}

// heldDeployment is a contract one record states, with the script whose run the record is: its file's name and the
// directory of its project.
type heldDeployment struct {
	query.Deployment
	dir string
}

// accountEvent is what one event says of an account (chain id/address).
type accountEvent struct {
	account string
	query.DeployedChange
}

// add files what data file f, at path p, states of deployed contracts.
func (e *deployedRows) add(f *model.FileFragment, p string) {
	d, s := &f.Data, &f.Scopes
	runs := map[uint32]*heldDeployment{} // by chain scope: what the record says of all its contracts
	made := map[uint32]*heldDeployment{} // by the contract's scope
	var order []uint32
	for i, k := range s.Kind {
		switch k {
		case model.DataScopeChain:
			runs[uint32(i)] = &heldDeployment{}
			if n := s.Name[i]; n != model.NoStr {
				runs[uint32(i)].Chain = f.Strings.At(n)
			}
		case model.DataScopeDeployed:
			h := &heldDeployment{Deployment: query.Deployment{Outcome: query.DeploymentStated,
				Places: []string{fmt.Sprintf("%s:%d", p, lineOf(f.LineStarts, s.Site[i].Start))}}}
			if n := s.Name[i]; n != model.NoStr {
				h.Contract = f.Strings.At(n)
			}
			made[uint32(i)] = h
			order = append(order, uint32(i))
		case model.DataScopeInvalid, model.DataScopeFile, model.DataScopeDocument, model.DataScopeService, model.DataScopeContainer,
			model.DataScopeStage, model.DataScopeJob, model.DataScopeObject, model.DataScopeSupply, model.DataScopeTarget, model.DataScopeProcess,
			model.DataScopeAction, model.DataScopeScript:
		}
	}
	if len(runs) == 0 {
		if lang.RecordFile(p) && f.Stamp.Model < deploymentsSince { // stored before a language read them
			e.unread = append(e.unread, query.StartGap{Reason: model.ReasonNotBuilt.String(), Place: p + ":1", Read: "whether this file records a deployment: it was indexed before such records were read"})
		}
		return
	}
	first := len(e.events)
	for i, role := range d.Role {
		if !role.OfDeployed() {
			continue
		}
		value, key := f.Strings.At(f.Lits.Text[d.Lit[i]]), f.Strings.At(d.Key[i])
		run, h := runs[d.Scope[i]], made[d.Scope[i]]
		switch {
		case role == model.KeyDeployedScript:
			run.dir, run.Script = key, value
		case role == model.KeyDeployedUnread:
			e.unread = append(e.unread, query.StartGap{Reason: model.ReasonParseRecovery.String(), Place: p + ":1", Read: "the record of a deployment in this file: " + value})
		case role == model.KeyDeployedCommit:
			run.Commit = value
		case role == model.KeyDeployedTime:
			run.SavedAt = recordTime(value)
		case role == model.KeyDeployedAddress:
			h.Address = value
		case role == model.KeyDeployedArgument:
			h.Arguments = append(h.Arguments, query.DeployedArgument{Value: value})
		case role == model.KeyDeployedSender:
			h.Sender = value
		case role == model.KeyDeployedTransaction:
			h.Transaction = value
		case role == model.KeyDeployedOutcome && value == "1":
			h.Outcome = query.DeploymentSucceeded
		case role == model.KeyDeployedOutcome && value == "0":
			h.Outcome = query.DeploymentReverted
		case role == model.KeyDeployedOutcome:
			h.Outcome = query.DeploymentUnconfirmed
		case role == model.KeyDeployedListed:
			h.Listed = strings.TrimSpace(key + " " + value)
		case role.OfAccount():
			c := query.DeployedChange{Change: strings.TrimPrefix(role.String(), "Deployed"), Value: value,
				Places: []string{fmt.Sprintf("%s:%d", p, lineOf(f.LineStarts, d.Site[i].Start))}}
			at := strings.SplitN(f.Strings.At(d.Path[i]), "/", 3) // transaction, index and, of a grant, the role
			c.Transaction, c.Index = at[0], at[1]
			if len(at) == 3 {
				c.Role = at[2]
			}
			e.events = append(e.events, accountEvent{key, c})
		}
	}
	saved := make(map[string]time.Time, len(runs)) // by chain; a record is saved at one time
	for _, run := range runs {
		saved[run.Chain] = run.SavedAt
	}
	for i := first; i < len(e.events); i++ { // the time is stated after the events
		chain, _ := cutLast(e.events[i].account)
		e.events[i].SavedAt = saved[chain]
	}
	for _, i := range order {
		h, run := made[i], runs[s.Parent[i]]
		h.Chain, h.Script, h.Commit, h.SavedAt, h.dir = run.Chain, run.Script, run.Commit, run.SavedAt, run.dir
		e.rows = append(e.rows, *h)
	}
}

// secondsPast5000 is a time in seconds after the year 5000.
const secondsPast5000 = 100_000_000_000

// recordTime is the time a record states in seconds or milliseconds since 1970, the zero time for one it does not: a
// number past secondsPast5000 is of milliseconds.
func recordTime(text string) time.Time {
	n, err := strconv.ParseInt(text, 10, 64)
	switch {
	case err != nil || n <= 0:
		return time.Time{}
	case n > secondsPast5000:
		return time.UnixMilli(n).UTC()
	}
	return time.Unix(n, 0).UTC()
}

// joinDeployed makes the rows shown: a contract that several copies of one record state is one row, each contract is
// given what the events of every record say of its account, and its script and declaration in the checkout.
func (gr *Graph) joinDeployed(ctx context.Context, e *deployedRows) error {
	if len(e.rows) == 0 {
		return nil
	}
	e.merge()
	events := e.changes()
	sources := gr.deployedSources(e.rows)
	for i := range e.rows {
		h := &e.rows[i]
		h.Changes = events[h.Chain+"/"+strings.ToLower(h.Address)]
		for _, p := range sources.scripts[h.Script] {
			if h.dir == "." || strings.HasPrefix(p, h.dir+"/") {
				h.Scripts = append(h.Scripts, p)
			}
		}
		if err := sources.declare(ctx, h); err != nil {
			return err
		}
		e.shown = append(e.shown, h.Deployment)
	}
	e.rows, e.events = nil, nil
	slices.SortStableFunc(e.shown, func(a, b query.Deployment) int {
		return cmp.Or(cmp.Compare(len(a.Chain), len(b.Chain)), strings.Compare(a.Chain, b.Chain), a.SavedAt.Compare(b.SavedAt),
			strings.Compare(a.Contract, b.Contract), strings.Compare(a.Address, b.Address))
	})
	return nil
}

// merge makes the statements of one creation one row: a tool writes a run's record under several names (run-latest and
// run-<time>), also before every receipt is in. The statement with a receipt is kept, with the places of all.
func (e *deployedRows) merge() {
	at := map[string]int{}
	var out []heldDeployment
	for _, h := range e.rows {
		k := h.Chain + "/" + strings.ToLower(h.Address) + "/" + strings.ToLower(h.Transaction)
		if h.Transaction == "" || h.Chain == "" {
			k += h.Places[0] // nothing says two of them are one
		}
		j, seen := at[k]
		if !seen {
			at[k] = len(out)
			out = append(out, h)
			continue
		}
		if out[j].Outcome == query.DeploymentUnconfirmed && h.Outcome != query.DeploymentUnconfirmed {
			out[j], h = h, out[j]
			out[j].Places, h.Places = h.Places, out[j].Places
		}
		out[j].Places = append(out[j].Places, h.Places...)
	}
	e.rows = out
}

// changes are the events by account, one of each event (a copy of a record states it again), the oldest record's first and
// a record's in its order.
func (e *deployedRows) changes() map[string][]query.DeployedChange {
	type eventKey struct{ account, tx, index string }
	at := map[eventKey]int{}
	out := map[string][]query.DeployedChange{}
	slices.SortStableFunc(e.events, func(a, b accountEvent) int { return a.SavedAt.Compare(b.SavedAt) })
	for _, ev := range e.events {
		k := eventKey{ev.account, ev.Transaction, ev.Index}
		if j, seen := at[k]; seen {
			c := &out[ev.account][j]
			c.Places = append(c.Places, ev.Places...)
			continue
		}
		at[k] = len(out[ev.account])
		out[ev.account] = append(out[ev.account], ev.DeployedChange)
	}
	return out
}

// scriptsByName are the repository's files named as a script of rows is, by name; none of a dependency's.
func (gr *Graph) scriptsByName(rows []heldDeployment) map[string][]string {
	out := map[string][]string{}
	for i := range rows {
		if rows[i].Script != "" {
			out[rows[i].Script] = nil
		}
	}
	ft := &gr.g.Manifest.Files
	for r := range ft.Path {
		p := ft.Strings.At(ft.Path[r])
		name := path.Base(p)
		if at, ok := out[name]; ok && ft.Class[r] != model.CodeClassVendored && !slices.Contains(at, p) {
			out[name] = append(at, p)
		}
	}
	return out
}

// typesByName are the type declarations of the generation by their own name.
func (gr *Graph) typesByName() map[string][]uint32 {
	out := map[string][]uint32{}
	for n := range gr.typeKinds {
		key := gr.keys[n]
		name := key[strings.LastIndexByte(key, '.')+1:]
		out[name] = append(out[name], n)
	}
	return out
}

// filesTakenIn are the files the file at path p takes in through its recorded imports, one after another, and p itself.
func (gr *Graph) filesTakenIn(p string) map[string]bool {
	ft := &gr.g.Manifest.Files
	seen := map[uint32]bool{}
	var queue []uint32
	for _, r := range gr.fileRows(p) {
		seen[gr.fileBase+r] = true
		queue = append(queue, gr.fileBase+r)
	}
	for ; len(queue) > 0; queue = queue[1:] {
		gr.Fwd.Edges(queue[0], FamFileImport, func(k uint32) {
			if n := gr.Fwd.To[k]; !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		})
	}
	out := map[string]bool{}
	for n := range maps.Keys(seen) {
		out[ft.Strings.At(ft.Path[n-gr.fileBase])] = true
	}
	return out
}

// declare gives contract h its declaration in the checkout, when its script is there, one contract fits the name and what the
// script takes in or names (of), and the arguments recorded are ones its constructor takes. What stops it is a gap, and so is
// a checkout of another commit than the recorded one, whose code the chain has.
func (s *deployedSources) declare(ctx context.Context, h *heldDeployment) error {
	h.SourceOf = sourceOf(h.Commit, s.gr.g.Pointer.Commit)
	gap := func(why model.Reason, format string, args ...any) {
		h.Gaps = append(h.Gaps, query.StartGap{Reason: why.String(), Place: h.Places[0], Read: fmt.Sprintf(format, args...)})
	}
	if h.Chain == "" {
		gap(model.ReasonOutsideCode, "which chain this is on: the file that says it is not beside the record; what the record's events say is not read then")
	}
	if h.Script == "" {
		gap(model.ReasonOutsideCode, "the declaration of the contract: the record names no script, whose files would say which contract of the checkout it is")
		return nil
	}
	switch len(h.Scripts) {
	case 0:
		gap(model.ReasonOutsideCode, "the script whose run this is: no file %s is in this checkout", h.Script)
		return nil
	case 1:
	default:
		gap(model.ReasonInstanceNotDecided, "which script's run this is: a record names its script's file %s without its directory, and several files are named so", h.Script)
	}
	if h.Contract == "" {
		gap(model.ReasonOutsideCode, "which contract this is: the record names none")
		return nil
	}
	src, err := s.of(ctx, h)
	if err != nil {
		return err
	}
	switch len(src.nodes) {
	case 0:
		gap(model.ReasonOutsideCode, "the declaration of %s: %s", h.Contract, src.why)
		return nil
	case 1:
	default:
		gap(model.ReasonInstanceNotDecided, "the declaration of %s: several contracts of the name are in the files the script takes in or names; the record does not say which", h.Contract)
		h.Candidates = src.nodes
		return nil
	}
	decl := src.decl
	params := decl.params
	switch {
	case !decl.read:
		gap(model.ReasonNotBuilt, "the declaration of %s: its constructor is not read", h.Contract)
		return nil
	case len(h.Arguments) == 0 && len(params) > 0:
		gap(model.ReasonOutsideCode, "the arguments of the constructor: the record states none, and today's constructor of %s takes %d", h.Contract, len(params))
		return nil
	case !fitting(h.Arguments, params):
		gap(model.ReasonOutsideCode, "the declaration of %s: today's constructor does not take the arguments recorded: the contract changed since commit %s", h.Contract, h.Commit)
		return nil
	}
	for i := range params {
		h.Arguments[i].Name, h.Arguments[i].Type = params[i].name, params[i].shown
	}
	h.Declaration = &src.nodes[0]
	if h.SourceOf == query.SourceOfOtherCommit {
		gap(model.ReasonOutsideCode, "whether %s is the code at this address: it was made from commit %s and this checkout is of %s; the history says whether the file or one it imports changed between them",
			h.Declaration.File, h.Commit, s.gr.g.Pointer.Commit)
	}
	return nil
}

// deployedDecl is the declaration of a class with its constructor's parameters; read is false where they are not known.
type deployedDecl struct {
	params []ctorParam
	read   bool
}

// ctorParam is a constructor's parameter: its name, its type as shown, and whether an argument of the text can be one of it.
type ctorParam struct {
	order       uint32
	name, shown string
	takes       func(text string) bool
}

func fitting(args []query.DeployedArgument, params []ctorParam) bool {
	if len(args) != len(params) {
		return false
	}
	for i := range args {
		if !params[i].takes(args[i].Value) {
			return false
		}
	}
	return true
}

// constructorParams are the parameters of the constructor of type declaration n, in order: none for a type that
// declares no constructor. ok is false where its declaration is not in the generation.
func (gr *Graph) constructorParams(ctx context.Context, n uint32) (out []ctorParam, ok bool, err error) {
	k, ok := gr.Decl(n)
	if !ok {
		return nil, false, nil
	}
	f, x, ok, err := gr.g.Declaration(ctx, k.Unit, k.Key)
	if err != nil || !ok {
		return nil, false, err
	}
	names := translate.FileNames(f)
	d := &f.Decls
	ctor := model.NoDecl
	for i, kind := range d.Kind {
		if kind == model.DeclCallable && d.Parent[i] == x && model.CallableKind(d.Sub[i]) == model.CallableConstructor {
			ctor = model.DeclIx(i)
		}
	}
	if ctor == model.NoDecl {
		return nil, true, nil
	}
	for i, kind := range d.Kind {
		if kind != model.DeclParam || d.Parent[i] != ctor || model.ParamKind(d.Sub[i]) == model.ParamReceiver {
			continue
		}
		p := ctorParam{order: d.Order[i], takes: func(string) bool { return true }}
		if s := d.Name[i]; s != model.NoStr {
			p.name = f.Strings.At(s)
		}
		if t := d.Type[i]; t != model.NoType && int(t) < len(f.Types.Kind) {
			p.shown = names.Type(t)
			p.takes = func(text string) bool { return argumentFits(&f.Types, t, text) }
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b ctorParam) int { return cmp.Compare(a.order, b.order) })
	return out, true, nil
}

// argumentFits reports whether text, an argument as a deployment tool writes it (foundry-common fmt format_token_raw: an
// account 0x and 40 digits, bytes 0x and two digits each, a number in decimal, a list in brackets, a struct in
// parentheses, a string as it is), can be a value of type t. A type the text cannot refute takes it.
func argumentFits(ts *model.Types, t model.TypeIx, text string) bool {
	hexDigits := func() (int, bool) {
		digits, ok := strings.CutPrefix(text, "0x")
		return len(digits), ok && strings.Trim(digits, "0123456789abcdefABCDEF") == ""
	}
	isByte := func(x model.TypeIx) bool {
		return x != model.NoType && ts.Kind[x] == model.TypeBasic && ts.Flags[x]&model.TypeByte != 0
	}
	kind := ts.Kind[t]
	if kind == model.TypeSlice || kind == model.TypeArray {
		if !isByte(ts.Elem[t]) {
			return strings.HasPrefix(text, "[")
		}
		n, ok := hexDigits()
		return ok && n%2 == 0 && (kind == model.TypeSlice || int64(n) == 2*ts.Len[t])
	}
	if kind == model.TypeNamed {
		if ts.Flags[t]&model.TypeNoMembers != 0 { // an enum or a value type: written as the type below it
			return true
		}
		if ts.Flags[t]&model.TypeNoNil != 0 { // an account, or a contract, which is written as its account
			n, ok := hexDigits()
			return ok && n == 40
		}
		return strings.HasPrefix(text, "(") // a struct
	}
	if kind != model.TypeBasic {
		return true
	}
	if basic := ts.Basic[t]; basic == model.BasicBool {
		return text == "true" || text == "false"
	} else if basic == model.BasicInt || basic == model.BasicUint {
		if basic == model.BasicInt {
			text = strings.TrimPrefix(text, "-")
		}
		return text != "" && strings.Trim(text, "0123456789") == ""
	}
	return true
}
