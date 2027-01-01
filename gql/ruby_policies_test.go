package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestDeclarativePolicy: an ability is a method of the policy that asks the rules taking it, then those giving it, each at
// its own line; conditions are the methods the library makes of them.
func TestDeclarativePolicy(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"app/policies/base.rb": `class BasePolicy < DeclarativePolicy::Base
  condition(:blocked) { @user.blocked? }
  rule { blocked }.prevent_all
end
`,
		"app/policies/shared.rb": `module Shared
  extend ActiveSupport::Concern
  included do
    condition(:frozen_item) { @subject.frozen? }
    rule { frozen_item }.prevent :update_item
    rule { frozen_item }.prevent_all { except :read_item, *computed }
  end
end
`,
		"app/policies/item.rb": `class ItemPolicy < BasePolicy
  include Shared
  delegate { @subject.project }
  condition(:owner) { @subject.owner == @user }
  condition(:archived, scope: :subject) { @subject.archived? }
  rule { owner & ~archived }.enable :update_item
  rule { can?(:update_item) }.policy do
    enable :read_item
    prevent :destroy_item
  end
  rule { (owner | default) }.enable(*%i[read_item list_item])
  %i[wiki].each do |f|
    condition(:"#{f}_off") { @subject.off?(f) }
    rule { cond(:"#{f}_off") }.prevent :"read_#{f}"
  end
  rule { owner }.enable computed(:x)
end
`,
	})
	require.Empty(t, h.Failed)
	calls := callsOf(t, h, "app/")
	outside := []string{"DeclarativePolicy::Base.policy_for", "ItemPolicy.delegate anonymous_1", "allowed?"} // whose rules give it too
	require.ElementsMatch(t, append([]string{"ItemPolicy.owner?", "ItemPolicy.archived?"}, outside...), calls["ItemPolicy.enables update_item"])
	require.ElementsMatch(t, append([]string{"ItemPolicy.ability update_item", "ItemPolicy.owner?", "DeclarativePolicy::Base.default?"}, outside...),
		calls["ItemPolicy.enables read_item"])
	require.ElementsMatch(t, []string{"ItemPolicy.prevents read_item", "ItemPolicy.enables read_item"}, calls["ItemPolicy.ability read_item"])
	require.Contains(t, calls["ItemPolicy.prevents destroy_item"], "ItemPolicy.ability update_item")
	require.Contains(t, calls["ItemPolicy.ability update_item"], "ItemPolicy.prevents update_item")
	require.Contains(t, calls["ItemPolicy.prevents update_item"], "ItemPolicy.frozen_item?")
	require.Contains(t, calls["ItemPolicy.prevents list_item"], "ItemPolicy.prevents list_item by shared")
	require.Contains(t, calls["ItemPolicy.prevents list_item by shared"], "ItemPolicy.frozen_item?")
	require.NotContains(t, calls["ItemPolicy.prevents read_item"], "ItemPolicy.frozen_item?")
	require.Contains(t, calls["ItemPolicy.prevents list_item"], "BasePolicy.prevents every ability")
	require.Contains(t, calls["ItemPolicy.prevents read_wiki"], "ItemPolicy.wiki_off?")
	require.Equal(t, []string{"BasePolicy.blocked?"}, calls["BasePolicy.prevents every ability"])
	require.Equal(t, []string{"ItemPolicy.owner?"}, calls["ItemPolicy.enables an ability not known"], "a rule for a computed name is kept, and says so")

	var got struct {
		Function struct {
			Function struct {
				Exits gqlRows[struct {
					Last      int
					DecidedBy []struct {
						Side      string
						Condition struct{ Place, Source string }
					}
				}]
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t),
		`{ function(name: "ItemPolicy.prevents destroy_item") { function { exits { total rows { last decidedBy { side condition { place source } } } } } } }`, &got)
	var places []string
	for _, e := range got.Function.Function.Exits.Rows {
		for _, d := range e.DecidedBy {
			places = append(places, d.Condition.Place)
		}
	}
	require.Contains(t, places, "app/policies/item.rb:9", "each rule is asked where it is written: %v", places)
}
