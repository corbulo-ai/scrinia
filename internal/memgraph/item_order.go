package memgraph

import (
	"fmt"
	"strconv"
	"strings"
)

// ItemOrder is the order a publication run asks its listed questions in: the order the run lists them (the default,
// as a graph is loaded), reversed, or shuffled by a fixed seed. A run whose questions share one tabulation (SubShare)
// answers each as asked alone only where no question's facts subsume another's (memmember.go subsumed); asking them
// in another order shows where its record depends on the order (the publication harness's INV check,
// The order applies to the questions a run lists before it asks
// them: the below run's channel values (closerOrigins.prefetch), the wiring run's items and the sync run's
// channel values. The network and persisted-data runs ask theirs as their follows reach them, in the program's
// callable order, and are not reordered.
type ItemOrder struct {
	Kind ItemOrderKind
	Seed uint64 // ItemsShuffled: the shuffle's seed
}

// ItemOrderKind is how an ItemOrder orders a run's listed questions.
type ItemOrderKind uint8

// The orders.
const (
	ItemsListed   ItemOrderKind = iota // as the run lists them
	ItemsReversed                      // the run's list reversed
	ItemsShuffled                      // the run's list shuffled by ItemOrder.Seed
)

// String is the order as ParseItemOrder reads it.
func (o ItemOrder) String() string {
	switch o.Kind {
	case ItemsReversed:
		return "reversed"
	case ItemsShuffled:
		return "shuffled:" + strconv.FormatUint(o.Seed, 10)
	default:
		return "listed"
	}
}

// ParseItemOrder reads an order: "listed", "reversed" or "shuffled:SEED".
func ParseItemOrder(s string) (ItemOrder, error) {
	switch {
	case s == "listed":
		return ItemOrder{}, nil
	case s == "reversed":
		return ItemOrder{Kind: ItemsReversed}, nil
	case strings.HasPrefix(s, "shuffled:"):
		seed, err := strconv.ParseUint(strings.TrimPrefix(s, "shuffled:"), 10, 64)
		if err != nil {
			return ItemOrder{}, fmt.Errorf("item order %q: the seed: %w", s, err)
		}
		return ItemOrder{Kind: ItemsShuffled, Seed: seed}, nil
	}
	return ItemOrder{}, fmt.Errorf("item order %q is none of listed, reversed, shuffled:SEED", s)
}

// UseItemOrder sets the order the graph's publication runs ask their listed questions in (ItemOrder), until
// UseItemOrder(ItemOrder{}).
func (gr *Graph) UseItemOrder(o ItemOrder) { gr.order = o }

// itemOrder is the order a run asks the questions of its list of n in: the positions 0..n-1, permuted as the graph's
// ItemOrder says. A shuffle is a Fisher-Yates shuffle over the splitmix64 sequence of the order's seed and n, so a
// run's list is shuffled the same way every time (no clock and no random source).
func (gr *Graph) itemOrder(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	switch gr.order.Kind {
	case ItemsReversed:
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	case ItemsShuffled:
		x := gr.order.Seed ^ uint64(n)
		for i := n - 1; i > 0; i-- {
			j := int(splitmix64(&x) % uint64(i+1))
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

// splitmix64 advances state x and returns its next value (Steele, Lea and Flood's SplitMix64).
func splitmix64(x *uint64) uint64 {
	*x += 0x9e3779b97f4a7c15
	z := *x
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
