package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/cobra"
	"github.com/corbulo-ai/scrinia/internal/catalog/cosmos"
	"github.com/corbulo-ai/scrinia/internal/catalog/cron"
	"github.com/corbulo-ai/scrinia/internal/catalog/grpc"
	"github.com/corbulo-ai/scrinia/internal/catalog/netrpc"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// wiringText prints a registration rule in the oracle table's form: the key and handler arguments, the entry kind
// and, when stated, the runs.
func wiringText(w catalog.Wiring) string {
	var out []string
	if w.Path != nil {
		out = append(out, fmt.Sprintf("path arg %d", w.Path.Index))
	}
	if t := w.Table; t != nil && t.Kind == model.PositionReceiver {
		out = append(out, "table receiver")
	} else if t != nil {
		out = append(out, fmt.Sprintf("table arg %d", t.Index))
	}
	if w.Handler != nil {
		out = append(out, fmt.Sprintf("handler arg %d", w.Handler.Index))
	}
	out = append(out, "entry "+strings.TrimPrefix(w.Entry.String(), "Entry"))
	if w.Runs != model.EntryRunsInvalid {
		out = append(out, "runs "+strings.TrimPrefix(w.Runs.String(), "Runs"))
	}
	if f := w.Methods; f != nil {
		switch f.Form {
		case catalog.MethodsPrefix:
			out = append(out, "methods prefix "+f.Prefix)
		case catalog.MethodsShape:
			out = append(out, "methods shape "+f.Shape.String())
		case catalog.MethodsNamed:
			var calls []string
			for _, m := range f.Calls {
				calls = append(calls, m.String())
			}
			out = append(out, "methods "+strings.Join(calls, ","))
		case catalog.MethodsInvalid:
		}
		if f.Key == catalog.KeyType {
			out = append(out, "key Type")
		}
	}
	if w.Rest {
		out = append(out, "rest")
	}
	return strings.Join(out, " ")
}

// The framework recognisers' registration rules are checked against an oracle table read from the
// library source, catalog/<name>/testdata/wiring_oracles.txt (`callee|wiring|library lines and what they say`):
// every rule is one registration with a line that states it, every line names a rule and cites the library lines.
func TestWiringOracles(t *testing.T) {
	for _, p := range []*catalog.Package{cobra.Package, cosmos.Package, cron.Package, grpc.Package, netrpc.Package} {
		t.Run(p.Name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "catalog", p.Name, "testdata", "wiring_oracles.txt"))
			require.NoError(t, err)
			want := map[string]string{}
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				if strings.HasPrefix(line, "#") {
					continue
				}
				f := strings.SplitN(line, "|", 3)
				require.Len(t, f, 3, line)
				require.NotEmpty(t, f[2], "%s: an oracle line cites the library lines", f[0])
				want[f[0]] = f[1]
			}
			got := map[string]string{}
			for _, e := range p.Entries {
				require.Len(t, e.Wiring, 1, e.Callee.String())
				require.Equal(t, catalog.WireRegister, e.Wiring[0].Kind, e.Callee.String())
				got[e.Callee.String()] = wiringText(e.Wiring[0])
			}
			for _, tr := range p.Tables {
				text := "name"
				if !tr.Name {
					text = "row key " + tr.Key
					if tr.KeyWord {
						text += " first word"
					}
				}
				got[tr.Row.String()] = text
			}
			require.Equal(t, want, got)
		})
	}
}
