package flow

import "sync"

var mu sync.Mutex

func (g *Gate) Locked(v int) {
	mu.Lock()
	defer mu.Unlock()
	if v < 0 {
		return
	}
	g.slots = v
}
