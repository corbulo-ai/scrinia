package memgraph

import "slices"

// addLanes adds lanes+ to an extending query: lanes its own rules name, after the extended query's (base). The
// extended query's rules, ends, breaks and otherwise that hold in any lane hold in its own lanes alone: a fact in an
// added lane is the extending query's.
func (s *scope) addLanes(desc *Desc, base string, plus []string) error {
	own := make([]uint8, len(s.lanes))
	for i := range own {
		own[i] = uint8(i)
	}
	for _, l := range plus {
		if slices.Contains(s.lanes, l) {
			return s.errf("lanes+: %s is a lane of %s already", l, base)
		}
		s.lanes = append(slices.Clone(s.lanes), l)
	}
	desc.Breaks = slices.Clone(desc.Breaks)
	for i := range desc.Rules {
		if len(desc.Rules[i].InLanes) == 0 {
			desc.Rules[i].InLanes = own
		}
	}
	for i := range desc.Ends {
		if len(desc.Ends[i].InLanes) == 0 {
			desc.Ends[i].InLanes = own
		}
	}
	for i := range desc.Breaks {
		if len(desc.Breaks[i].InLanes) == 0 {
			desc.Breaks[i].InLanes = own
		}
	}
	if len(desc.OtherwiseInLanes) == 0 {
		desc.OtherwiseInLanes = own
	}
	return nil
}
