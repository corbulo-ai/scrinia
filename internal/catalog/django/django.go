// Package django is the catalogue of Django's URL configuration (py:django.urls, and py:django.conf.urls before
// Django 4). path and re_path (url before 4) make a URL pattern that serves what argument 1 names — a view, or the
// URL patterns include returns — under the route argument 0 writes; the pattern registers on no receiver: the list
// holding it (a URL configuration's urlpatterns) is its router (Wiring.Held: derive across makes a list literal of
// such patterns a router and each element a registration on it). include(module) returns the patterns of a URL
// configuration module, its urlpatterns (Django's getattr(module, "urlpatterns", module): a list given instead is its
// own patterns), the module named by its dotted path or given as the module itself (ModulePaths); the pattern holding
// it mounts them under its route. A view a pattern serves accepts every request method (Django dispatches a function
// view whatever the method).
package django

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"django"}

const source = "Django 5.0 django/urls/conf.py: path, re_path (_path: a URLPattern, or a URLResolver of include's tuple), " +
	"include (import_module of a string, then getattr(urlconf_module, 'urlpatterns', urlconf_module)); " +
	"django/urls/resolvers.py URLResolver: a route's pattern prefixes its sub-patterns; " +
	"Django 3.2 django/conf/urls/__init__.py: url, include"

// viewSource is where the class view rule is read from.
const viewSource = "Django 5.0 django/views/generic/base.py: View.http_method_names, View.as_view (a classmethod returning view), " +
	"View.dispatch (getattr(self, request.method.lower(), self.http_method_not_allowed))"

// Package is the Django catalogue package.
var Package = &c.Package{ID: 305, Name: "django", Entries: append(entries(), requestParts()...)}

// requestParts are what a view reads of the request (Django 5, HttpRequest; REST framework 3, Request), each a property: the query, the form, the
// files, the cookies, the headers and the body, all from the client.
func requestParts() []c.Entry {
	var out []c.Entry
	for _, p := range []struct {
		name string
		src  model.InputSource
	}{{"GET", model.InputQuery}, {"query_params", model.InputQuery}, {"POST", model.InputForm}, {"FILES", model.InputForm}, {"COOKIES", model.InputCookie},
		{"META", model.InputHeader}, {"headers", model.InputHeader}, {"body", model.InputBody}, {"data", model.InputBody}} {
		out = append(out, c.Rule(c.M("py:django.http", "HttpRequest", p.name), c.Entry{Source: "Django 5, HttpRequest; REST framework 3, Request",
			Summary: &c.Summary{NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilNever}},
				Externals: []c.External{{To: c.Res(0), Source: p.src}, {To: c.Res(0).Elem(), Source: p.src}}}}))
	}
	return out
}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	// each returns a new object: a URLPattern or URLResolver, include a (module, app name, namespace) tuple
	fresh := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	}
	// name= is the name reverse() finds the pattern by: no part of what it serves
	pattern := c.Entry{Summary: fresh(2), Wiring: []c.Wiring{{Kind: c.WireRoute, Held: true, Method: model.MethodAny, Path: &a0, Handler: &a1,
		Join: c.JoinConcat, Root: "/", Runs: model.RunsConcurrent, Unread: []string{"name"}}}, Source: source}
	include := c.Entry{Summary: fresh(1), ModulePaths: []c.Endpoint{a0},
		Wiring: []c.Wiring{{Kind: c.WireSub, Handler: &a0, Member: "urlpatterns"}}, Source: source}
	// View.as_view() (a class method, its receiver the view class): the view function it returns dispatches a request
	// to the class's method named by the request method in lower case, among http_method_names (django/views/generic/
	// base.py View.dispatch: getattr(self, request.method.lower())): a held route per such method of the class, its
	// own or inherited, which the pattern holding the view mounts under its route
	recv := c.Recv()
	asView := c.Entry{Summary: &c.Summary{Params: 0, Variadic: true, NResults: 1, Complete: true,
		Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}},
		Wiring: []c.Wiring{{Kind: c.WireRoute, Held: true, Handler: &recv, Runs: model.RunsConcurrent,
			Methods: &c.MethodFilter{Form: c.MethodsNames, Names: []string{"get", "post", "put", "patch", "delete", "head", "options", "trace"}}}},
		Source: viewSource}
	// QueryDict.get(key, default), getlist(key), pop and the like take out what was sent under key
	part := c.Entry{Source: "Django 5, QueryDict", Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
		Flows: []c.Flow{{From: c.Recv(), To: c.Res(0), How: c.HowDerived}, {From: c.Recv(), To: c.Res(0).Elem(), How: c.HowDerived}, {From: a1, To: c.Res(0), How: c.HowCopy}}}}
	return []c.Entry{
		c.Rule(c.M("py:django.http", "QueryDict", "get"), part), c.Rule(c.M("py:django.http", "QueryDict", "getlist"), part),
		c.Rule(c.M("py:django.http", "QueryDict", "pop"), part),
		c.Rule(c.M("py:django.views", "View", "as_view"), asView),
		c.Rule(c.M("py:django.views.generic", "View", "as_view"), asView),
		c.Rule(c.M("py:django.views.generic.base", "View", "as_view"), asView),
		c.Rule(c.Fn("py:django.urls", "path"), pattern),
		c.Rule(c.Fn("py:django.urls", "re_path"), pattern),
		c.Rule(c.Fn("py:django.conf.urls", "url"), pattern),
		c.Rule(c.Fn("py:django.urls", "include"), include),
		c.Rule(c.Fn("py:django.conf.urls", "include"), include),
	}
}
