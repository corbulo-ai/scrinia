// Declarations of google.golang.org/grpc/connectivity at v1.78.0 (declarations only, no body).

package connectivity

const Connecting State = 1
const Idle State = 0
const Ready State = 2

type ServingMode int

func (ServingMode) String() string

const ServingModeNotServing ServingMode = 2
const ServingModeServing ServingMode = 1
const ServingModeStarting ServingMode = 0
const Shutdown State = 4

type State int

func (State) String() string

const TransientFailure State = 3
