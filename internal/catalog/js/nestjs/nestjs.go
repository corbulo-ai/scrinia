// Package nestjs is the catalogue of NestJS (npm:@nestjs/common, npm:@nestjs/core, npm:@nestjs/typeorm):
// decorator routes, controller prefixes, guards, interceptors, pipes and filters as middleware of the decorated
// class or method, providers and injection (W6, W7), request-parameter decorators, the application's listen and
// global middleware.
//
// Keys: a decorator is evaluated as a call in the defining scope (AttributeDecorator.Call): a rule is keyed on the
// resolved decorator callee, (npm:@nestjs/common, "", Get) — never on the decorator's spelling, so a @Get of
// routing-controllers or a local function named Get is not a Nest route (old known-wrong #1). The decorated
// declaration is the rule's target (catalog.Wiring.Target). The application's members are keyed on
// INestApplication; NestFactory is a NestFactoryStatic.
package nestjs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"nestjs"}

const (
	common = "npm:@nestjs/common"
	core   = "npm:@nestjs/core"
	orm    = "npm:@nestjs/typeorm"
)

// Package is the NestJS catalogue package.
var Package = &c.Package{ID: 46, Name: "nestjs", Entries: entries()}

// verbs are the route decorators and their methods.
var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"Get", model.MethodGet}, {"Post", model.MethodPost}, {"Put", model.MethodPut}, {"Delete", model.MethodDelete},
	{"Patch", model.MethodPatch}, {"Options", model.MethodOptions}, {"Head", model.MethodHead}, {"All", model.MethodAny}}

// decorator is a decorator factory's call: it returns the decorator applied to the target.
func decorator(n uint8, w c.Wiring) *s.S {
	w.Target = true
	return s.Sig(n).Variadic().Fresh().Wire(w)
}

func entries() []c.Entry {
	path := s.P(s.A0)
	var out []c.Entry
	for _, v := range verbs {
		// @Get() with no argument registers the controller's own path; the route's path is the controller's prefix
		// joined with it (router-explorer.ts, route-path-factory.ts: each without its slashes, "/"-joined), under the
		// application's global prefix (setGlobalPrefix: "/api" + "/articles")
		w := c.Wiring{Kind: c.WireRoute, Method: v.method, Path: path, Join: c.JoinSlashTrimmed, Runs: model.RunsConcurrent}
		out = append(out, c.Rule(c.Fn(common, v.name), decorator(1, w).Entry()))
	}
	// a guard, interceptor, pipe or filter decorator runs its values in front of the decorated method's route, or of
	// every route of the decorated class's methods: of each (a class the container builds, or an instance) the
	// framework calls the method its kind names (guards-consumer.ts canActivate, interceptors-consumer.ts intercept,
	// pipes-consumer.ts transform, exceptions-handler.ts catch)
	mw := func(name, method string) c.Entry {
		return c.Rule(c.Fn(common, name), decorator(1, c.Wiring{Kind: c.WireUse, Handler: path, Rest: true, Scope: c.UseDecorated,
			Methods: &c.MethodFilter{Form: c.MethodsNames, Names: []string{method}}}).Entry())
	}
	param := func(name string, src model.InputSource) c.Entry {
		return c.Rule(c.Fn(common, name), decorator(2, c.Wiring{Kind: c.WireRequestParam, Path: path, Source: src}).Entry())
	}
	out = append(out,
		// @Controller(prefix) or @Controller({path}): the class's routes are under the prefix
		c.Rule(c.Fn(common, "Controller"), decorator(1, c.Wiring{Kind: c.WirePrefix, Path: path}).Entry()),
		mw("UseGuards", "canActivate"), mw("UseInterceptors", "intercept"), mw("UsePipes", "transform"), mw("UseFilters", "catch"),
		param("Body", model.InputBody), param("Param", model.InputPath), param("Query", model.InputQuery),
		param("Headers", model.InputHeader), param("Req", model.InputRequest), param("Request", model.InputRequest),
		// @Injectable() makes the class a provider under its own type, which the container builds, injecting each
		// constructor parameter by its declared type (injector.ts resolveConstructorParams reads design:paramtypes);
		// @Inject(token) on a parameter injects the provider of token instead
		c.Rule(c.Fn(common, "Injectable"), decorator(1, c.Wiring{Kind: c.WireProvide}).
			Wire(c.Wiring{Kind: c.WireInject, ByType: true, Target: true}).Entry()),
		c.Rule(c.Fn(common, "Inject"), decorator(1, c.Wiring{Kind: c.WireInject, Path: path}).Entry()),
		c.Rule(c.Fn(orm, "InjectRepository"), decorator(2, c.Wiring{Kind: c.WireInject, Path: path}).Entry()),
		// @Module({controllers, providers}): its providers are provided (an object element { provide: token, ... } under
		// its token), its controllers built by the container, their constructor parameters injected by type
		c.Rule(c.Fn(common, "Module"), decorator(1, c.Wiring{Kind: c.WireProvide, Handler: s.P(s.A0.At("providers").Elem()), KeyMember: "provide"}).
			Wire(c.Wiring{Kind: c.WireInject, ByType: true, Handler: s.P(s.A0.At("controllers").Elem()), Target: true}).Entry()),
	)
	return append(out, appEntries()...)
}

// appEntries: NestFactory.create builds the application from the root module; listen serves it; the global
// middleware and prefix apply to every route.
func appEntries() []c.Entry {
	global := func(name string) c.Entry {
		return c.Rule(c.M(common, "INestApplication", name), s.Sig(1).Variadic().Alias(s.Self).
			Wire(c.Wiring{Kind: c.WireUse, Handler: s.P(s.A0), Rest: true, Scope: c.UseAll}).Entry())
	}
	return []c.Entry{
		// @nestjs/core 7.0.5's root exports NestFactory only; its class NestFactoryStatic is the nest-factory entry's
		c.Rule(c.M(core+"/nest-factory", "NestFactoryStatic", "create"), s.Async(3, s.A0).Wire(c.Wiring{Kind: c.WireRouter, From: s.P(s.A0)}).Entry()),
		c.Rule(c.M(common, "INestApplication", "listen"), s.AsyncMade(3).Label(model.LabelNetwork).
			Wire(c.Wiring{Kind: c.WireServe, Handler: s.P(s.Self)}).Entry()),
		global("useGlobalGuards"), global("useGlobalInterceptors"), global("useGlobalPipes"), global("useGlobalFilters"),
		global("use"),
		c.Rule(c.M(common, "INestApplication", "setGlobalPrefix"), s.Sig(2).Alias(s.Self).
			Wire(c.Wiring{Kind: c.WirePrefix, Path: s.P(s.A0), Handler: s.P(s.Self)}).Entry()),
		// get throws for a token no module provides
		c.Rule(c.M(common, "INestApplicationContext", "get"), s.Sig(2).Throws().Wire(c.Wiring{Kind: c.WireInject, Path: s.P(s.A0)}).Entry()),
	}
}
