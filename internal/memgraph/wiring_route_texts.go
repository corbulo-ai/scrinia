package memgraph

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// What a route's registration states beside its path, read off the call as it is stored: what its handler's parameters are given of the
// request, and the constants of its keyword arguments.

func init() {
	registerAttrs(
		// requestInputs, on a route: a text per parameter of its handler that the registration gives a part of the request: the
		// position, the source (InputSource) and the name it has there, parted by query.FrontPart
		&heldAttr{Name: "requestInputs", Carriers: kinds(KindWiring), Has: (*Graph).routeStated, Joined: true,
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				w, i, ok := gr.wiringOf(n)
				if !ok || w.Callable[i] == (model.KeyHash{}) || len(w.Source) != len(w.Op) {
					return
				}
				f := gr.fns[gr.Owner[n]]
				var seen []string
				for r := range w.Op { // the parameters are registered beside the route
					if w.Kind[r] != model.ItemRequestParam || w.Callable[r] != w.Callable[i] || w.SubParam[r] == model.NoIndex {
						continue
					}
					name := ""
					if w.Path[r] != model.NoStr {
						name = f.x.Strings.At(w.Path[r])
					}
					t := strings.Join([]string{strconv.FormatUint(uint64(w.SubParam[r]), 10), w.Source[r].String(), name}, query.FrontPart)
					if !slices.Contains(seen, t) {
						seen = append(seen, t)
						visit(t)
					}
				}
			}},
		// statedOptions, on a route: each constant keyword argument of its registration, "consumes=text/plain"
		&heldAttr{Name: "statedOptions", Carriers: kinds(KindWiring), Has: (*Graph).routeStated, Joined: true,
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				w, i, ok := gr.wiringOf(n)
				if !ok {
					return
				}
				b := gr.fns[gr.Owner[n]].b
				args := callArgs(b, w.Op[i])
				ca := &b.CallArgs
				for r, op := range ca.Op {
					if op != w.Op[i] || ca.Form[r] != model.ArgKeyword || int(ca.Index[r]) >= len(args) {
						continue
					}
					v := model.DynamicPart
					if l, is := b.AsLiteral(args[ca.Index[r]]); is {
						if t, text := litText(&b.Lits, &b.Strings, l.Lit()); text {
							v = t
						}
					}
					visit(b.Keyword(r) + "=" + v)
				}
			}})
}

// routeStated reports whether node n is a registration of a route.
func (gr *Graph) routeStated(n uint32) bool {
	w, i, ok := gr.wiringOf(n)
	return ok && w.Kind[i] == model.ItemRoute
}
