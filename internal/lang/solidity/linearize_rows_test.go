package solidity

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestLinearizationFromBaseRows: a reader's C3 over the stored Extends rows in Order (most specific first, as
// model.BaseExtends defines Order) gives solc's linearisation of every contract of the diamond fixture (solc 0.8.28,
// AST linearizedBaseContracts): X; Y; B, X; C, X, Y; D, C, B, X, Y. Nothing stores the linearisation itself.
func TestLinearizationFromBaseRows(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/decls/diamond.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if f.Name == "src/contracts/Diamond.sol" {
			files[f.Name] = string(f.Data)
		}
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	require.Empty(t, tr.Errs)
	f := tr.Files["src/contracts/Diamond.sol"]
	d := &f.Decls
	str := func(x model.StrIx) string { return f.Strings.At(x) }
	type base struct {
		order uint32
		name  string
	}
	bases := map[string][]base{}
	var classes []string
	for i, k := range d.Kind {
		switch k {
		case model.DeclTypeDecl:
			classes = append(classes, str(d.Name[i]))
			bases[str(d.Name[i])] = nil
		case model.DeclBase:
			require.Equal(t, model.BaseExtends, model.BaseKind(d.Sub[i]))
			ty := d.Type[i]
			require.Equal(t, model.TypeNamed, f.Types.Kind[ty])
			owner := str(d.Name[d.Parent[i]])
			bases[owner] = append(bases[owner], base{d.Order[i], str(f.Syms.Name[f.Types.Sym[ty]])})
		case model.DeclInvalid, model.DeclImport, model.DeclTypeParam, model.DeclField, model.DeclCallable, model.DeclParam,
			model.DeclResult, model.DeclVariable, model.DeclNamespace, model.DeclVariant:
		}
	}
	var c3 func(c string) []string
	c3 = func(c string) []string {
		bs := bases[c]
		sort.Slice(bs, func(i, j int) bool { return bs[i].order < bs[j].order })
		var seqs [][]string
		var direct []string
		for _, b := range bs {
			seqs = append(seqs, c3(b.name))
			direct = append(direct, b.name)
		}
		seqs = append(seqs, direct)
		out := []string{c}
		for {
			var head string
			for _, s := range seqs {
				if len(s) == 0 {
					continue
				}
				inTail := false
				for _, o := range seqs {
					for _, x := range o[min(1, len(o)):] {
						inTail = inTail || x == s[0]
					}
				}
				if !inTail {
					head = s[0]
					break
				}
			}
			if head == "" {
				for _, s := range seqs {
					require.Empty(t, s, "C3 over the rows of %s finds no head", c)
				}
				return out
			}
			out = append(out, head)
			for i, s := range seqs {
				if len(s) > 0 && s[0] == head {
					seqs[i] = s[1:]
				}
			}
		}
	}
	solc := map[string][]string{"X": {"X"}, "Y": {"Y"}, "B": {"B", "X"}, "C": {"C", "X", "Y"}, "D": {"D", "C", "B", "X", "Y"}}
	require.ElementsMatch(t, []string{"X", "Y", "B", "C", "D"}, classes)
	for c, want := range solc {
		require.Equal(t, want, c3(c), c)
	}
}
