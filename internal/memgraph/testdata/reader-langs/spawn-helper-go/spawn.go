package spawn

var hits int

// start runs f on a new goroutine.
func start(f func()) {
	go f()
}

// relay hands g on to start: g runs on start's goroutine.
func relay(g func()) {
	start(g)
}

// Run starts a closure through start.
func Run() {
	start(func() {
		hits++
	})
}

// Chain starts a closure through relay, which hands it on to start.
func Chain() {
	relay(func() {
		hits--
	})
}
