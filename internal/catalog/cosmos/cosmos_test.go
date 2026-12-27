package cosmos

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestIBCOtherMajor: an assertion to ibc-go's port interfaces at another major version resolves to the v10 rule;
// the v10 path itself is no other major.
func TestIBCOtherMajor(t *testing.T) {
	cat, err := c.New(Package)
	require.NoError(t, err)

	v8 := "github.com/cosmos/ibc-go/v8/modules/core/05-port/types"
	require.Nil(t, cat.OtherMajor(ibcPortPkg, "IBCModule"), "the rule's own version is no other major")
	other := cat.OtherMajor(v8, "IBCModule")
	require.NotNil(t, other)
	require.Equal(t, ibcPortPkg, other.Pkg)
	require.Len(t, cat.PackageInterfaces(v8), 2, "IBCModule and Middleware")
	require.Len(t, cat.PackageInterfaces(govPkg), 1, "a v1beta1 element is no major version")
}
