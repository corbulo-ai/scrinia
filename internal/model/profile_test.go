package model

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestProfileCommon: the common profile of two keeps a row both state alike and states none for a row they state
// differently or only one states — for every row of the profile, so a row added to it is merged too.
func TestProfileCommon(t *testing.T) {
	rows := reflect.TypeOf(Profile{}).NumField()
	for i := range rows {
		name := reflect.TypeOf(Profile{}).Field(i).Name
		var p, q, alike Profile
		reflect.ValueOf(&p).Elem().Field(i).SetUint(1)
		reflect.ValueOf(&q).Elem().Field(i).SetUint(2)
		reflect.ValueOf(&alike).Elem().Field(i).SetUint(1)
		require.Equal(t, Profile{}, p.Common(q), "%s: stated differently", name)
		require.Equal(t, Profile{}, p.Common(Profile{}), "%s: stated by one", name)
		require.Equal(t, alike, p.Common(alike), "%s: stated alike", name)
	}
}
