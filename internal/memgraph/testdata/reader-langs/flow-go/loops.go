package flow

type Gauge struct {
	gate  chan struct{}
	count int
	inner int
}

func (g *Gauge) Shrink(n int) {
	for i := 0; i < n; i++ {
		select {
		case <-g.gate:
		default:
		}
	}
}

func (g *Gauge) Count(n int) {
	for i := 0; i < n; i++ {
		g.count = i
	}
}

func (g *Gauge) Nested(n, m int) {
	for i := 0; i < n; i++ {
		for j := 0; j < m; j++ {
			g.inner = j
		}
	}
	g.count = n
}
