// Declarations of google.golang.org/grpc/attributes at v1.78.0 (declarations only, no body).

package attributes

type Attributes struct{ m map[any]any }

func (*Attributes) WithValue(key any, value any) *Attributes
func (*Attributes) Value(key any) any
func (*Attributes) Equal(o *Attributes) bool
func (*Attributes) String() string
func (*Attributes) MarshalJSON() ([]byte, error)
func New(key any, value any) *Attributes
