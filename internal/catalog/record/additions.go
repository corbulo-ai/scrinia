package record

import (
	"errors"
	"fmt"
	"math"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The added record fields, each onto an existing catalogue field: an exit kind, operand
// roles, configuration reads, tag lines, and the alias, bound and maybe-nil result contracts.

// exits are how a never-returning callee leaves.
var exits = map[string]model.NoReturnKind{"process": model.LeaveProcessExit, "goroutine": model.LeaveGoroutineExit,
	"panic": model.LeavePanic, "hook": model.LeaveHook}

// roles are the operand roles of an effect callee; EffectUnstated is the reader's, never a rule's.
var roles = map[string]model.EffectRole{"path": model.EffectPath, "data": model.EffectData, "mode": model.EffectMode,
	"query": model.EffectQuery, "query_param": model.EffectQueryParam, "statement_rows": model.EffectStatementRows, "transaction": model.EffectTransaction, "build_insert": model.EffectBuildInsert, "build_update": model.EffectBuildUpdate, "build_delete": model.EffectBuildDelete, "build_from": model.EffectBuildFrom, "build_condition": model.EffectBuildCondition, "build_write": model.EffectBuildWrite, "build_select": model.EffectBuildSelect, "build_join": model.EffectBuildJoin, "build_run": model.EffectBuildRun, "key_equal": model.EffectKeyEqual, "key_in": model.EffectKeyIn, "key_compare": model.EffectKeyCompare, "store": model.EffectStore, "fields": model.EffectFields, "command": model.EffectCommand,
	"command_arg": model.EffectCommandArg, "url": model.EffectURL, "host": model.EffectHost, "key": model.EffectKey,
	"value": model.EffectValue, "pattern": model.EffectPattern, "format": model.EffectFormat,
	"template_text": model.EffectTemplateText, "template_data": model.EffectTemplateData, "table": model.EffectTable,
	"topic": model.EffectTopic}

// configKinds are the configuration reads a record may state; routing and registration wiring is
// hand-written, never hunted (V17).
var configKinds = map[string]c.WiringKind{"env": c.WireConfigEnv, "struct": c.WireConfigStruct, "file": c.WireConfigFile,
	"flag": c.WireConfigFlag, "request_param": c.WireRequestParam}

// tagRoles, tagFormats and tagConfigs are what a tag line may say of its key.
var tagRoles = map[string]model.TagRole{"name": model.TagName, "default": model.TagDefault, "prefix": model.TagPrefix}

var tagFormats = map[string]model.WireFormat{"json": model.FormatJSON, "xml": model.FormatXML, "yaml": model.FormatYAML,
	"toml": model.FormatTOML, "form": model.FormatForm, "query": model.FormatQuery, "header": model.FormatHeader,
	"protobuf": model.FormatProtobuf, "database": model.FormatDatabase}

var tagConfigs = map[string]model.ConfigSource{"env": model.ConfigEnv, "flag": model.ConfigFlag, "file": model.ConfigFile}

var events = map[string]c.EventKind{"lock_acquire": c.EventLockAcquire, "lock_release": c.EventLockRelease,
	"rlock_acquire": c.EventRLockAcquire, "rlock_release": c.EventRLockRelease, "acquire": c.EventAcquire,
	"release": c.EventRelease, "tx_begin": c.EventTxBegin, "tx_end": c.EventTxEnd,
	"tx_commit": c.EventTxCommit, "tx_rollback": c.EventTxRollback}

// passKinds are the record's pass kinds; "element" and "key" are a value of that part of the input (From's part).
var passKinds = map[string]c.PassKind{"value": c.PassValue, "element": c.PassValue, "key": c.PassValue, "below": c.PassBelow,
	"made": c.PassMade, "external": c.PassExternal}

// passParts are the parts of the input the record's "element" and "key" pass.
var passParts = map[string]func(c.Endpoint) c.Endpoint{"element": c.Endpoint.Elem, "key": c.Endpoint.Keys}

var measures = map[string]c.Measure{"value": c.MeasureValue, "len": c.MeasureLen, "cap": c.MeasureCap}

var comparisons = map[string]c.Comparison{"==": c.CompareEq, "!=": c.CompareNe, "<": c.CompareLt, "<=": c.CompareLe,
	">": c.CompareGt, ">=": c.CompareGe}

var litKinds = map[string]c.LitKind{"nil": c.LitNil, "number": c.LitNumber, "string": c.LitString, "bool": c.LitBool}

// result converts one result contract.
func result(r Result) (c.Result, error) {
	n, ok := nils[r.Nil]
	if !ok {
		return c.Result{}, fmt.Errorf("nil contract %q", r.Nil)
	}
	out := c.Result{Slot: uint8(r.Slot), Fresh: r.Fresh, Nil: n, Cell: r.Cell}
	for _, y := range r.Yields {
		x, err := pass(y)
		if err != nil {
			return out, err
		}
		out.Yields = append(out.Yields, x)
	}
	if r.Alias != nil {
		a, err := ep(*r.Alias)
		if err != nil {
			return out, err
		}
		out.Alias = &a
	}
	if r.Bound != nil {
		b := uint8(*r.Bound)
		out.Bound = &b
	}
	if r.Points != nil {
		p, err := ep(*r.Points)
		if err != nil {
			return out, err
		}
		out.Points = &p
	}
	if sh := r.Shared; sh != nil {
		out.Shared = &c.Shared{Cell: sh.Cell}
		for _, e := range sh.Elems {
			if e < 0 || e > math.MaxUint8 {
				return out, fmt.Errorf("shared element %d", e)
			}
			out.Shared.Elems = append(out.Shared.Elems, uint8(e))
		}
	}
	return out, nil
}

// convertConfig converts one configuration read into its wiring.
func convertConfig(w Config) (c.Wiring, error) {
	k, ok := configKinds[w.Kind]
	if !ok {
		return c.Wiring{}, fmt.Errorf("configuration kind %q", w.Kind)
	}
	out := c.Wiring{Kind: k, Rest: w.Rest, TagKey: w.TagKey, Default: w.Default}
	for _, x := range []struct {
		from *Endpoint
		to   **c.Endpoint
	}{{w.Path, &out.Path}, {w.Handler, &out.Handler}} {
		if x.from == nil {
			continue
		}
		e, err := ep(*x.from)
		if err != nil {
			return out, err
		}
		*x.to = &e
	}
	if w.Source != "" {
		src, ok := sources()[w.Source]
		if !ok {
			return out, fmt.Errorf("input source %q", w.Source)
		}
		out.Source = src
	}
	return out, nil
}

// ConvertTag turns a tag line into a tag rule stating what the line states; a line with no tag, or with anything a
// callee's rule states, is an error. Its module and versions are provenance (in Source with the sources): a tag rule
// is looked up by key.
func ConvertTag(e Record) (c.TagRule, error) {
	t := e.Tag
	if t == nil {
		return c.TagRule{}, errors.New("not a tag line")
	}
	if e.Pkg != "" || e.Recv != "" || e.Name != "" || e.Summary != nil || len(e.Labels)+len(e.Events)+len(e.ResultTypes)+len(e.Roles)+len(e.Config) > 0 ||
		e.Contract || e.Exit != "" || e.RolesComplete || e.RolesVariadic {
		return c.TagRule{}, errors.New("a tag line states a tag key's meaning only")
	}
	if t.Key == "" {
		return c.TagRule{}, errors.New("a tag line names its key")
	}
	out := c.TagRule{Key: t.Key, Source: strings.Join(e.Sources, "; ")}
	if t.Role != "" {
		r, ok := tagRoles[t.Role]
		if !ok {
			return out, fmt.Errorf("tag role %q", t.Role)
		}
		out.Role = r
	}
	if (t.Format == "") == (t.Config == "") {
		return out, fmt.Errorf("tag %q: exactly one of format and config", t.Key)
	}
	if t.Format != "" {
		f, ok := tagFormats[t.Format]
		if !ok {
			return out, fmt.Errorf("tag format %q", t.Format)
		}
		out.Format = f
	}
	if t.Config != "" {
		k, ok := tagConfigs[t.Config]
		if !ok {
			return out, fmt.Errorf("tag configuration source %q", t.Config)
		}
		out.Config = k
	}
	return out, nil
}

// ConvertCell turns a cell line into the catalogue cell it declares; a line with no cell, or with anything a callee's
// rule states, is an error. Its module, versions and sources are provenance (the cell's Source).
func ConvertCell(e Record) (c.Cell, error) {
	x := e.Cell
	if x == nil {
		return c.Cell{}, errors.New("not a cell line")
	}
	if e.Pkg != "" || e.Recv != "" || e.Name != "" || e.Summary != nil || e.Tag != nil || len(e.Labels)+len(e.Events)+len(e.ResultTypes)+len(e.Roles)+len(e.Config) > 0 ||
		e.Contract || e.Exit != "" || e.RolesComplete || e.RolesVariadic {
		return c.Cell{}, errors.New("a cell line declares a cell only")
	}
	if !c.ValidCellName(x.Name) {
		return c.Cell{}, fmt.Errorf("cell name %q is not <package>.<Type>#<cell>", x.Name)
	}
	out := c.Cell{Name: x.Name, Element: x.Element, Source: strings.Join(e.Sources, "; ")}
	if f := x.Field; f != nil {
		if f.Pkg == "" || f.Type == "" || f.Name == "" {
			return out, fmt.Errorf("cell %s: a field names its package, type and name", x.Name)
		}
		if x.Element {
			return out, fmt.Errorf("cell %s: a real field is one cell of its object, never element-like", x.Name)
		}
		out.Field = &c.FieldRef{Pkg: f.Pkg, Type: f.Type, Name: f.Name}
	}
	return out, nil
}
