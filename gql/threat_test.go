package gql

import (
	"slices"
	"testing"
)

// TestThreatCoversEveryInputSource: the one table maps every InputSource of the parsed schema to a Threat of the
// schema, names no other source, and every Threat has a source (a source missing from it fails).
func TestThreatCoversEveryInputSource(t *testing.T) {
	t.Parallel()
	s, err := loadSchema()
	if err != nil {
		t.Fatal(err)
	}
	if s.Types["Threat"] == nil || s.Types["InputSource"] == nil {
		t.Fatal("the schema declares no Threat or no InputSource")
	}
	threats := map[string]bool{}
	for _, v := range s.Types["Threat"].EnumValues {
		threats[v.Name] = true
	}
	sources := map[string]bool{}
	for _, v := range s.Types["InputSource"].EnumValues {
		sources[v.Name] = true
		th, ok := inputThreat[v.Name]
		if !ok {
			t.Errorf("InputSource %s has no threat", v.Name)
		} else if !threats[th] {
			t.Errorf("InputSource %s maps to %q, no Threat of the schema", v.Name, th)
		}
	}
	used := map[string]bool{}
	for src, th := range inputThreat {
		if !sources[src] {
			t.Errorf("the table names %s, no InputSource of the schema", src)
		}
		used[th] = true
	}
	for th := range threats {
		if !used[th] {
			t.Errorf("Threat %s maps no input source", th)
		}
	}
}

// TestThreatSources: the table per threat, stated here again; threats together are the union of their sources;
// an empty list is refused.
func TestThreatSources(t *testing.T) {
	t.Parallel()
	for th, want := range map[string][]string{
		"remote":         {"Body", "Chain", "Cookie", "Form", "Header", "Message", "Path", "Query", "Request", "Signer"},
		"local":          {"Args", "Stdin"},
		"environment":    {"Env", "Host"},
		"file":           {"File"},
		"identity":       {"Principal"},
		"nondeterminism": {"Clock", "Random"},
	} {
		got, err := threatSources([]string{th})
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %v, %v; want %v", th, got, err, want)
		}
	}
	got, err := threatSources([]string{"environment", "local", "environment"})
	if want := []string{"Args", "Env", "Host", "Stdin"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("environment, local: got %v, %v; want %v", got, err, want)
	}
	if _, err := threatSources(nil); err == nil {
		t.Error("an empty threat list is refused")
	}
}
