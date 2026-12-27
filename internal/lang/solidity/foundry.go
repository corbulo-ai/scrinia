package solidity

import (
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
)

// foundryFile is foundry.toml as far as resolution reads it (Foundry book, "Config Reference"): the default
// profile's library directories, remappings and whether remappings are derived from the libraries. Keys it does
// not read are left alone (Foundry has many more); a value of the wrong shape or a file that is not TOML is a
// configuration error (forge refuses it).
type foundryFile struct {
	Profile   map[string]foundryProfile `toml:"profile"`
	Endpoints any                       `toml:"rpc_endpoints"`
}

// foundryProfile is one [profile.<name>] table.
type foundryProfile struct {
	Libs                 []string `toml:"libs"`
	Remappings           []string `toml:"remappings"`
	AutoDetectRemappings *bool    `toml:"auto_detect_remappings"`
	RPC                  any      `toml:"eth_rpc_url"`
}

// foundryConfig is what the project reads of foundry.toml.
type foundryConfig struct {
	libs       []string // library directories, relative to the project root; nil when unset (Foundry's default)
	remappings []remapping
	auto       bool             // derive remappings from the library directories
	networks   []networkSetting // the chains it names, and the one of a call that names none
}

// readFoundry reads foundry.toml strictly.
func readFoundry(raw []byte) (*foundryConfig, error) {
	var f foundryFile
	if _, err := toml.Decode(string(raw), &f); err != nil {
		return nil, err
	}
	c := &foundryConfig{auto: true, networks: foundryNetworks(&f)}
	p, ok := f.Profile["default"]
	if !ok {
		return c, nil
	}
	c.libs = p.Libs
	if p.AutoDetectRemappings != nil {
		c.auto = *p.AutoDetectRemappings
	}
	for i, r := range p.Remappings {
		m, err := parseRemapping(r)
		if err != nil {
			return nil, fmt.Errorf("profile.default.remappings[%d]: %w", i, err)
		}
		m.origin = fromFoundry
		c.remappings = append(c.remappings, m)
	}
	return c, nil
}

// remapping is one import remapping `[context:]prefix=target` (Solidity documentation, "Import Remapping"):
// context and target relative to the project root.
type remapping struct {
	context, prefix, target string
	origin                  remapOrigin
}

// remapOrigin is where a remapping comes from, in priority order: one from foundry.toml shadows one from
// remappings.txt with the same context and prefix, and both shadow a derived one.
type remapOrigin uint8

const (
	fromFoundry    remapOrigin = iota + 1 // foundry.toml remappings
	fromRemappings                        // remappings.txt
	fromLibrary                           // derived from a library directory (auto_detect_remappings)
)

// parseRemapping reads `[context:]prefix=target`; one without `=` or with an empty prefix is an error.
func parseRemapping(s string) (remapping, error) {
	left, target, ok := strings.Cut(strings.TrimSpace(s), "=")
	if !ok {
		return remapping{}, fmt.Errorf("remapping %q has no '='", s)
	}
	r := remapping{prefix: left, target: target}
	if ctx, prefix, ok := strings.Cut(left, ":"); ok {
		r.context, r.prefix = ctx, prefix
	}
	if r.prefix == "" {
		return remapping{}, fmt.Errorf("remapping %q has an empty prefix", s)
	}
	return r, nil
}

// readRemappingsFile reads remappings.txt: one remapping per non-blank line.
func readRemappingsFile(raw []byte) ([]remapping, error) {
	var out []remapping
	for i, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		r, err := parseRemapping(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		r.origin = fromRemappings
		out = append(out, r)
	}
	return out, nil
}
