package spawn

// Pool runs the functions submitted to it on its worker goroutines.
type Pool struct {
	jobs chan func()
}

// NewPool starts n workers draining the pool's jobs.
func NewPool(n int) *Pool {
	p := &Pool{jobs: make(chan func())}
	for i := 0; i < n; i++ {
		go p.work()
	}
	return p
}

// work runs each function it receives.
func (p *Pool) work() {
	for f := range p.jobs {
		f()
	}
}

// Submit hands f to a worker: a worker runs it on its own goroutine.
func (p *Pool) Submit(f func()) {
	p.jobs <- f
}

// Pooled submits a closure to the pool.
func Pooled(p *Pool) {
	p.Submit(func() {
		hits++
	})
}

// now calls f before it returns: f is not spawned.
func now(f func()) {
	f()
}

// Now runs a closure through now.
func Now() {
	now(func() {
		hits++
	})
}

// holder keeps a function in a field.
type holder struct {
	f func()
}

var keep holder

// stash stores f into a field: when and where it runs is not decided.
func stash(f func()) {
	keep.f = f
}

// Stash hands a closure to stash.
func Stash() {
	stash(func() {
		hits--
	})
}
