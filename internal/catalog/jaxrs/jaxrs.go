// Package jaxrs is the catalogue of Jakarta RESTful Web Services (JAX-RS, in javax and in jakarta: RESTEasy, Quarkus, Jersey, Dropwizard):
// routes by @Path and @GET and the like, through the methods that give the object that serves the rest of a path, what a parameter is given
// of the request, and the filters that run in front.
//
// The Java front end puts each route together (lang/java, resources.go) and states it as a call of the annotation of its request method: the
// whole path, the locators on the way in their order, the filters bound to the method by name, and the method.
//
// Not stated here: the path the whole application is under (@ApplicationPath, quarkus.rest.path: configuration), what a field of a resource
// or of a @BeanParam object is given, resources that are registered by a program's own code under a path it computes (Resource.builder), and
// request methods that a program defines itself (@HttpMethod).
package jaxrs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang/java"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"resteasy", "containerrequestfilter", "namebinding"}

const source = "Jakarta RESTful Web Services 4.0, sections 3.2 to 3.7 and 6.2 to 6.5; RESTEasy 6.2 ResourceMethodRegistry, ResourceLocatorInvoker, ResourceMethodInvoker"

// ID is the package's number.
const ID = 395

// Package is the catalogue package.
var Package = &c.Package{ID: ID, Name: "jaxrs", Entries: entries()}

var editions = []string{"jakarta.ws.rs", "javax.ws.rs"}

// reactive are the annotations of RESTEasy Reactive beside the standard's.
const reactive = "org.jboss.resteasy.reactive"

// verbs are the annotations of a request method, params those of a part of the request: @PathParam, and @RestPath of RESTEasy Reactive. In
// the order they are stated in: the front end's table is a part of what an index is made from.
var (
	verbs = []struct {
		name   string
		method model.RequestMethod
	}{{"GET", model.MethodGet}, {"POST", model.MethodPost}, {"PUT", model.MethodPut}, {"DELETE", model.MethodDelete}, {"PATCH", model.MethodPatch},
		{"HEAD", model.MethodHead}, {"OPTIONS", model.MethodOptions}}
	params = []struct {
		name   string
		source model.InputSource
	}{{"Path", model.InputPath}, {"Matrix", model.InputPath}, {"Query", model.InputQuery}, {"Form", model.InputBody}, {"Header", model.InputHeader},
		{"Cookie", model.InputCookie}}
)

type annotation struct {
	pkg, name string
	a         java.Annotation
	w         c.Wiring
}

// locator is the name of the call for a locator whose object is not known.
const locator = "Path"

// entity is the name of the annotation that would say that a parameter is the request's body.
const entity = "Entity"

func annotations() []annotation {
	a0, a1, a2 := c.Arg(0), c.Arg(1), c.Arg(2)
	also := []string{"consumes", "produces"}
	route := func(m model.RequestMethod) c.Wiring {
		return c.Wiring{Kind: c.WireRoute, DefaultRouter: true, Method: m, Path: &a0, Handler: &a1, Chain: true, Unread: also, Runs: model.RunsConcurrent}
	}
	given := func(src model.InputSource) c.Wiring {
		return c.Wiring{Kind: c.WireRequestParam, Handler: &a0, Path: &a2, Source: src}
	}
	var out []annotation
	for _, pkg := range editions {
		out = append(out, annotation{pkg, locator, java.Annotation{Role: java.AnnotationPath, Names: []string{"value"}}, route(model.MethodAny)},
			annotation{pkg, entity, java.Annotation{Role: java.AnnotationParameter}, given(model.InputBody)},
			annotation{pkg, "NameBinding", java.Annotation{Role: java.AnnotationBinds}, c.Wiring{}},
			annotation{pkg, "Consumes", java.Annotation{Role: java.AnnotationNarrows, Names: []string{"value"}, Fixed: "consumes"}, c.Wiring{}},
			annotation{pkg, "Produces", java.Annotation{Role: java.AnnotationNarrows, Names: []string{"value"}, Fixed: "produces"}, c.Wiring{}},
			annotation{pkg + ".ext", "Provider", java.Annotation{Role: java.AnnotationMakes}, c.Wiring{}})
		for _, v := range verbs {
			out = append(out, annotation{pkg, v.name, java.Annotation{Role: java.AnnotationVerb, Fixed: v.name}, route(v.method)})
		}
		for _, p := range params {
			out = append(out, annotation{pkg, p.name + "Param", java.Annotation{Role: java.AnnotationParameter, Names: []string{"value"}}, given(p.source)})
		}
		out = append(out, annotation{pkg, "BeanParam", java.Annotation{Role: java.AnnotationParameter}, given(model.InputRequest)})
	}
	for _, p := range params {
		out = append(out, annotation{reactive, "Rest" + p.name, java.Annotation{Role: java.AnnotationParameter, Names: []string{"value"}}, given(p.source)})
	}
	return out
}

// callbacks are the types whose method runs in front of a request's method, or before the request has one.
func callbacks() []java.Callback {
	var out []java.Callback
	for _, pkg := range editions {
		out = append(out, java.Callback{Type: pkg + ".container.ContainerRequestFilter", Method: "filter"},
			java.Callback{Type: pkg + ".container.DynamicFeature", Method: "configure"})
	}
	return out
}

// Registers is what the Java front end reads of a program's classes for these rules.
func Registers() java.Registers {
	r := java.Registers{Callbacks: callbacks(), Locator: editions[0] + "." + locator, Entity: editions[0] + "." + entity}
	for _, a := range annotations() {
		a.a.Name = a.pkg + "." + a.name
		r.Annotations = append(r.Annotations, a.a)
	}
	for _, pkg := range editions {
		r.Injected = append(r.Injected, pkg+".core.Context", pkg+".container.Suspended")
	}
	return r
}

func entries() []c.Entry {
	a0 := c.Arg(0)
	var out []c.Entry
	for _, pkg := range editions {
		for _, name := range []string{"ContainerRequestFilter", "DynamicFeature"} {
			out = append(out, c.Rule(c.Fn("java:"+pkg+".container", name), c.Entry{Summary: &c.Summary{Params: 1, Variadic: true, Complete: true},
				Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryModule, Runs: model.RunsConcurrent}}, Source: source}))
		}
	}
	for _, a := range annotations() {
		if a.w.Kind == c.WireInvalid {
			continue // it registers nothing by itself: the front end reads it
		}
		out = append(out, c.Rule(c.Fn("java:"+a.pkg, a.name), c.Entry{Summary: &c.Summary{Params: 1, Variadic: true, Complete: true}, Wiring: []c.Wiring{a.w}, Source: source}))
	}
	return out
}
