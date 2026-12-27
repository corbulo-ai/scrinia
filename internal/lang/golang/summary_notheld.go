package golang

import "strings"

// providerOf is the module providing import path ip to code of module from, and the code it builds with: from itself,
// else the longest of from's requirements that is a prefix of ip, at the code the repository module's replace
// directives select for its version. false when none provides it.
func providerOf(from *heldModule, ip string) (selection, bool) {
	if ip == from.path || strings.HasPrefix(ip, from.path+"/") {
		return selection{Path: from.path, Src: from.src, SrcVersion: from.version}, true
	}
	mod, ver := "", ""
	for m, v := range from.requires {
		if (ip == m || strings.HasPrefix(ip, m+"/")) && len(m) > len(mod) {
			mod, ver = m, v
		}
	}
	if mod == "" {
		return selection{}, false
	}
	return from.repo.selects(mod, ver), true
}

// callIntoNotHeld records one call site (at) of a held library body, in module from, whose callee's package ip is in
// a library the run does not hold. A site is one call whatever number of summaries and configurations read it.
func (sm *summarizer) callIntoNotHeld(from *heldModule, ip, at string) {
	lib := ""
	if sel, ok := providerOf(from, ip); ok {
		lib = sel.Src + "@" + sel.SrcVersion
		if sel.Dir != "" {
			lib = sel.Path + " => " + sel.Dir
		}
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.notHeld[lib] == nil {
		sm.notHeld[lib] = map[string]bool{}
	}
	sm.notHeld[lib][at] = true
}

// CallsIntoNotHeld are the call sites the run's summaries could not follow into a library that is not held, by
// library (lang.NotHeldCalls).
func (s *steps) CallsIntoNotHeld() map[string]int {
	if s.sum == nil {
		return nil
	}
	s.sum.mu.Lock()
	defer s.sum.mu.Unlock()
	out := make(map[string]int, len(s.sum.notHeld))
	for lib, sites := range s.sum.notHeld {
		out[lib] = len(sites)
	}
	return out
}

// BodiesWalked is how many held bodies the run's summaries walked (lang.BodiesWalked).
func (s *steps) BodiesWalked() int64 {
	if s.sum == nil {
		return 0
	}
	return s.sum.walked.Load()
}
