package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// Whose the keys are that a command gives and the index does not store, by the marks in their place: only where the marks are all there is.
func TestKeys_ofMarks(t *testing.T) {
	for text, want := range map[string]model.ChainAccounts{
		withheld.Published: model.AccountsPublished, withheld.Unpublished: model.AccountsRepository,
		withheld.Published + "," + withheld.Unpublished: model.AccountsInvalid,
		withheld.Mark: model.AccountsInvalid, "pre" + withheld.Unpublished: model.AccountsInvalid, "pre" + withheld.Published: model.AccountsInvalid,
		withheld.Published + "$REST": model.AccountsInvalid,
	} {
		for _, w := range []catalog.CommandWord{{Text: "$X", Withheld: true, Stored: text}, {Text: text, Exact: true}} {
			x := &startChain{}
			(&scripter{}).keys(x, w, "whose keys")
			require.Equal(t, want, x.accounts, "%q", w)
			require.Equal(t, want == model.AccountsInvalid, len(x.gaps) > 0, "%q", w)
		}
	}
}
