package treesitter

import (
	"testing"

	sitter "github.com/corbulo-ai/scrinia/internal/third_party/go-tree-sitter"
	tsts "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-typescript/bindings/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewGrammar_kinds(t *testing.T) {
	for _, s := range samples {
		t.Run(s.label, func(t *testing.T) {
			g := grammar(t, s.label)
			again, err := NewGrammar(s.spec)
			require.NoError(t, err)
			assert.Equal(t, g.Kinds(), again.Kinds(), "kind enumeration is stable")
			assert.Equal(t, g.Fingerprint(), again.Fingerprint())
			assert.Equal(t, s.spec.Name, g.Name())
			assert.Equal(t, s.spec.Version, g.Version())
			assert.GreaterOrEqual(t, g.ABI(), uint32(sitter.MIN_COMPATIBLE_LANGUAGE_VERSION))
			assert.LessOrEqual(t, g.ABI(), uint32(sitter.LANGUAGE_VERSION))

			kinds := g.Kinds()
			classes := map[KindClass]int{}
			for i, k := range kinds {
				classes[k.Class]++
				if i > 0 && k.ID != KindError {
					assert.Less(t, kinds[i-1].ID, k.ID, "kinds in id order")
				}
				assert.Equal(t, k.Name, g.KindName(k.ID))
				if k.ID != KindError {
					assert.Equal(t, uint16(k.ID), g.lang.PublicNodeKindId(uint16(k.ID)), "%s is its nodes' kind", k.Name)
				}
			}
			// Every grammar has named kinds and tokens; supertypes and hidden rules are the grammar author's choice
			// (the Solidity grammar declares no supertypes).
			for _, c := range []KindClass{ClassNamed, ClassToken} {
				assert.Positive(t, classes[c], "class %d", c)
			}
			assert.Equal(t, KindInfo{ID: KindError, Name: "ERROR", Class: ClassNamed}, kinds[len(kinds)-1])

			decl, err := g.Named(s.decl)
			require.NoError(t, err)
			assert.Equal(t, s.decl, g.KindName(decl))
			_, err = g.Named("no_such_kind")
			assert.Error(t, err)
			lb, err := g.Token("(")
			require.NoError(t, err)
			assert.Equal(t, "(", g.KindName(lb))
			_, err = g.Token(s.decl)
			assert.Error(t, err, "a named kind is not a token")

			name, err := g.Field("name")
			require.NoError(t, err)
			assert.Equal(t, "name", g.FieldName(name))
			assert.Empty(t, g.FieldName(0))
			_, err = g.Field("no_such_field")
			assert.Error(t, err)
		})
	}
}

func TestNewGrammar_spec(t *testing.T) {
	ok := Spec{Name: "x", Version: "v1", Binding: tsts.LanguageTypescript, Sources: []string{"fp"}}
	tests := []struct {
		name   string
		edit   func(*Spec)
		errMsg string
	}{
		{"no name", func(s *Spec) { s.Name = "" }, "no name"},
		{"no version", func(s *Spec) { s.Version = "" }, "no version"},
		{"no binding", func(s *Spec) { s.Binding = nil }, "no binding"},
		{"no source fingerprints", func(s *Spec) { s.Sources = nil }, "no source fingerprints"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := ok
			tt.edit(&s)
			_, err := NewGrammar(s)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errMsg)
		})
	}
	a, err := NewGrammar(ok)
	require.NoError(t, err)
	other := ok
	other.Sources = []string{"fp2"}
	b, err := NewGrammar(other)
	require.NoError(t, err)
	assert.NotEqual(t, a.Fingerprint(), b.Fingerprint(), "a source fingerprint changes the grammar's")
}

func TestCheckTable(t *testing.T) {
	g := grammar(t, "ts")
	var named []string
	for _, k := range g.Kinds() {
		if k.Class == ClassNamed && k.ID != KindError {
			named = append(named, k.Name)
		}
	}
	require.NotEmpty(t, named)
	tests := []struct {
		name          string
		classes       []KindClass
		table         []string
		missing, unkn []string
	}{
		{"complete", []KindClass{ClassNamed}, named, nil, nil},
		{"one missing", []KindClass{ClassNamed}, without(named, "if_statement"), []string{"if_statement"}, nil},
		{"one unknown", []KindClass{ClassNamed}, append(append([]string{}, named...), "not_a_kind"), nil, []string{"not_a_kind"}},
		{"a token is not a named kind", []KindClass{ClassNamed}, append(append([]string{}, named...), "("), nil, []string{"("}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := g.CheckTable(tt.classes, tt.table)
			assert.Equal(t, tt.missing, c.Missing)
			assert.Equal(t, tt.unkn, c.Unknown)
			if tt.missing == nil && tt.unkn == nil {
				assert.NoError(t, c.Err())
			} else {
				assert.Error(t, c.Err())
			}
		})
	}
}

func TestCheckTable_tokens(t *testing.T) {
	c := grammar(t, "ts").CheckTable([]KindClass{ClassToken}, []string{"("})
	assert.NotEmpty(t, c.Missing)
	assert.NotContains(t, c.Missing, "(")
	assert.Empty(t, c.Unknown)
}

func without(xs []string, x string) []string {
	var out []string
	for _, y := range xs {
		if y != x {
			out = append(out, y)
		}
	}
	return out
}
