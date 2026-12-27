package gql

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// failures answers the generation's failed units (query.Reader Failures): every run unit that failed alone, in the
// order the generation stores them. It is read from the generation's failure table, not from the graph: the rows
// are no nodes, so the list is no answer of the session (no id, no groups, no within).
func (e *Engine) failures(ctx context.Context) (any, error) {
	fs, err := e.rn.rd.Failures(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the generation's failed units: %w", err)
	}
	o := newObj("FailedUnits")
	o.vals["total"] = len(fs)
	o.lazy["rows"] = func(ctx context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 20)
		if err != nil {
			return nil, err
		}
		start := 0
		if a, ok := c.args["after"].(string); ok && a != "" {
			if start, err = strconv.Atoi(a); err != nil || start < 0 {
				return nil, refuse("after %q: give the number of rows already shown", a)
			}
		}
		start = min(start, len(fs))
		end := min(start+max(first, 0), len(fs))
		rows := make([]*obj, 0, end-start)
		for _, f := range fs[start:end] {
			row, err := e.failedUnitRow(ctx, f)
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	return o, nil
}

// noAssignment ends the message on a line of an environment file that is no assignment (internal/lang/dotenv). It is the index's own text, which reads
// as a name with a value.
const noAssignment = " is no KEY=VALUE assignment"

// dataUnit is in the name of the unit of a configuration file, whose failure quotes the line that does not read: of an environment file
// that is in an index made before model 264 alone.
const dataUnit = " [data:"

// quotedLine is such a line.
var quotedLine = regexp.MustCompile(`: "((?:[^"\\]|\\.)*)"$`)

// failureShown is the message of a configuration file's failure without the secrets in the line it quotes. Such a line states no name by the file's own
// rules; one whose first word is a secret's name (API_TOKEN x) is withheld whole.
func (e *Engine) failureShown(message string) string {
	quoted, own := message, ""
	if text, is := strings.CutSuffix(quoted, noAssignment); is {
		quoted, own = text, noAssignment
	}
	if at := quotedLine.FindStringSubmatchIndex(quoted); at != nil {
		if name, value, is := strings.Cut(strings.TrimSpace(quoted[at[2]:at[3]]), " "); is && secretSetting(name, strings.TrimSpace(value)) {
			quoted = quoted[:at[2]] + withheldWord + quoted[at[3]:]
		}
	}
	return e.withoutKeys(quoted) + own
}

// failedUnitRow is one failed unit; the published units it leaves absent are named as Unit.name names them.
func (e *Engine) failedUnitRow(ctx context.Context, f query.FailedUnit) (*obj, error) {
	units := make([]string, 0, len(f.Units))
	if len(f.Units) > 0 {
		nodes, err := e.rn.rd.Get(ctx, f.Units)
		if err != nil {
			return nil, fmt.Errorf("gql: the units failed unit %s leaves absent: %w", f.Unit, err)
		}
		if len(nodes) != len(f.Units) {
			return nil, fmt.Errorf("gql: failed unit %s names %d units, %d of them are held", f.Unit, len(f.Units), len(nodes))
		}
		for i := range nodes {
			units = append(units, e.short(nodes[i].Name))
		}
	}
	o := newObj("FailedUnit")
	o.vals["step"], o.vals["class"], o.vals["reason"] = f.Step, f.Class, f.Reason
	o.vals["unit"], o.vals["message"] = f.Unit, f.Message
	if strings.Contains(f.Unit, dataUnit) {
		o.vals["message"] = e.failureShown(f.Message)
	}
	o.vals["files"], o.vals["units"] = orEmpty(f.Files), units
	return o, nil
}
