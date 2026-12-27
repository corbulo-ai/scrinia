package lib

// Handler handles a number.
type Handler func(int)

// Other is neither a function nor an interface.
type Other struct{}

// Wrap returns h unchanged.
func Wrap(h Handler, name string) Handler { return h }

// Use takes a value it cannot call.
func Use(x any, y Other) {}

// Server calls its handler.
type Server struct {
	H    Handler
	Name string
}

// Serve calls s.H with n.
func (s *Server) Serve(n int) { s.H(n) }
