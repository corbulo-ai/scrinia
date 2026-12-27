// Declarations of github.com/RichardKnop/machinery/v1/tasks at v1.10.8 (declaration-only, no body;
// the signature surface only).

package tasks

type Arg struct {
	Name  string
	Type  string
	Value interface{}
}

type Signature struct {
	UUID       string
	Name       string
	RoutingKey string
	Args       []Arg
}

func NewSignature(name string, args []Arg) (*Signature, error)
