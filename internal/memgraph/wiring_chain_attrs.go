package memgraph

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// chainFacts is what a route's chain as a whole is, apart from what each wrapped-by row says of its own item (a row
// states its member and place only): that the chain is all of it is a fact about the routers the route is on, not
// about one middleware in front of it. Exact when nothing is stated; ClosedSet (several_routers: the route is made on
// several routers, each has its chain, the rows' branch) or Open with the stated reasons: for a router whose uses the
// index does not all hold (the engine handed to code outside, a call with no rule on it) the break kind and reason
// of its uses ("open_caller_set OutsideCode": more middleware may be added there).
type chainFacts struct {
	compl model.Completeness
	keys  []string
}

func (f *chainFacts) add(c model.Completeness, key string) {
	f.compl, _ = worse(f.compl, c, model.ReasonInvalid, model.ReasonInvalid)
	if !slices.Contains(f.keys, key) {
		f.keys = append(f.keys, key)
	}
}

func init() {
	registerAttrs(
		&heldAttr{Name: "chainCompleteness", Carriers: kinds(KindWiring), Has: (*Graph).wiringChained, Joined: true,
			Vocab: enumVocab(model.CompletenessValues()),
			Valid: func(v uint32) bool { return model.Completeness(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f := gr.chainOf(n); f != nil {
					c := f.compl
					if c == model.CompletenessInvalid {
						c = model.CompletenessExact
					}
					visit(uint32(c))
				}
			},
			Unknown: (*Graph).wiringUnknown},
		&heldAttr{Name: "chainOpen", Carriers: kinds(KindWiring), Has: (*Graph).wiringChained, Joined: true,
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if f := gr.chainOf(n); f != nil {
					for _, k := range slices.Sorted(slices.Values(f.keys)) {
						visit(k)
					}
				}
			},
			Unknown: (*Graph).wiringUnknown},
		// front, on a route: a text per function or library's thing that certainly runs in front of it, in the order it runs: the
		// function's handle, the library's name, where it is put there, whether it can refuse (FrontRefuses) and where, parted by
		// query.FrontPart
		&heldAttr{Name: "front", Carriers: kinds(KindWiring), Has: (*Graph).wiringChained, Joined: true,
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				x, ok := gr.wiringItem(n)
				w := gr.wiring.rec
				if !ok || int(x) >= len(w.Front) {
					return
				}
				for k := w.Front[x].Off; k < w.Front[x].Off+w.Front[x].N; k++ {
					handle := ""
					text := func(s model.StrIx) string {
						if s == model.NoStr {
							return ""
						}
						return w.Strings.At(s)
					}
					if w.FrontFn[k] != model.NoIndex {
						handle = gr.handle(w.FrontFn[k]).String()
					}
					visit(strings.Join([]string{strconv.Itoa(int(k - w.Front[x].Off)), handle, text(w.FrontName[k]), text(w.FrontAt[k]), w.FrontRefuse[k].String(),
						text(w.FrontHow[k])}, query.FrontPart))
				}
			},
			Unknown: (*Graph).wiringUnknown},
	)
}

// chainOf is the chain facts of HTTP route (or Serve) wiring node n (nil: n has none).
func (gr *Graph) chainOf(n uint32) *chainFacts {
	if x, ok := gr.wiringItem(n); ok {
		return gr.wiring.chains[x]
	}
	return nil
}

// wiringChained reports whether wiring node n carries chain facts: a route or a Serve of the held record. With no
// record held, every wiring item does (its value is not known).
func (gr *Graph) wiringChained(n uint32) bool {
	if gr.Kinds[n] != KindWiring {
		return false
	}
	if _, ok := gr.wiringItem(n); !ok {
		return gr.wiring.rec == nil || gr.wiring.item == nil
	}
	return gr.chainOf(n) != nil
}
