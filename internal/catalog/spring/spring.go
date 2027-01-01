// Package spring is the catalogue of what Spring does with the annotations of a program: routes (web MVC and WebFlux), message
// listeners (JMS, RabbitMQ, Kafka), scheduled methods, and what is asked before a method runs (method security).
//
// An annotation is no call. The Java front end puts each registration together (the class's paths before the method's) and states it as
// a call of the annotation in a callable of the class that no one calls (lang/java, annotations.go): its argument 0 is the method, then
// the path and the request method, the destinations, the position and the name of a parameter, or the text of a check. Annotations
// says which annotations register, and the rules below what such a call means.
//
// Not stated here: functional routes (RouterFunction), the path the whole application is under (server.servlet.context-path,
// spring.webflux.base-path: configuration), @FeignClient interfaces, which send requests and serve none.
package spring

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang/java"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"springframework", "preauthorize", "jmslistener", "kafkalistener", "rabbitlistener"}

const (
	web       = "org.springframework.web.bind.annotation"
	messaging = "org.springframework.messaging.handler.annotation"
	source    = "Spring Framework 6.1: spring-web org/springframework/web/bind/annotation, RequestMappingHandlerMapping.createRequestMappingInfo " +
		"and RequestMappingInfo.combine; spring-jms JmsListenerAnnotationBeanPostProcessor; spring-amqp RabbitListenerAnnotationBeanPostProcessor; " +
		"spring-kafka KafkaListenerAnnotationBeanPostProcessor; spring-security PreAuthorizeAuthorizationManager"
)

// Package is the Spring catalogue package.
var Package = &c.Package{ID: 391, Name: "spring", Entries: entries()}

type annotation struct {
	pkg, name string
	a         java.Annotation
	w         c.Wiring
}

func annotations() []annotation {
	a0, a1, a2 := c.Arg(0), c.Arg(1), c.Arg(2)
	var out []annotation
	path := []string{"path", "value"}
	also := []string{"consumes", "produces", "params", "headers"}
	route := c.Wiring{Kind: c.WireRoute, Unread: also, DefaultRouter: true, Method: model.MethodAny, Handler: &a0, Path: &a1, MethodArg: &a2, Runs: model.RunsConcurrent}
	for _, n := range []string{"Controller", "RestController"} {
		pkg := web
		if n == "Controller" {
			pkg = "org.springframework.stereotype"
		}
		out = append(out, annotation{pkg: pkg, name: n, a: java.Annotation{Role: java.AnnotationServes}})
	}
	out = append(out, annotation{web, "RequestMapping", java.Annotation{Role: java.AnnotationRoute, Names: path, Methods: "method", Also: also,
		Simple: web + ".RequestParam", Other: web + ".ModelAttribute"}, route})
	for _, m := range [][2]string{{"Get", "GET"}, {"Post", "POST"}, {"Put", "PUT"}, {"Delete", "DELETE"}, {"Patch", "PATCH"}} {
		out = append(out, annotation{web, m[0] + "Mapping", java.Annotation{Role: java.AnnotationRoute, Names: path, Fixed: m[1], Also: also,
			Simple: web + ".RequestParam", Other: web + ".ModelAttribute"}, route})
	}
	param := func(pkg, name string, src model.InputSource, names ...string) {
		out = append(out, annotation{pkg, name, java.Annotation{Role: java.AnnotationParameter, Names: names},
			c.Wiring{Kind: c.WireRequestParam, Handler: &a0, Path: &a2, Source: src}})
	}
	param(web, "PathVariable", model.InputPath, "name", "value")
	param(web, "MatrixVariable", model.InputPath, "name", "value")
	param(web, "RequestParam", model.InputQuery, "name", "value")
	param(web, "ModelAttribute", model.InputQuery)
	param(web, "RequestBody", model.InputBody)
	param(web, "RequestPart", model.InputBody, "name", "value")
	param(web, "RequestHeader", model.InputHeader, "name", "value")
	param(web, "CookieValue", model.InputCookie, "name", "value")
	param(messaging, "Payload", model.InputMessage)
	param(messaging, "Header", model.InputMessage, "name", "value")
	param(messaging, "Headers", model.InputMessage)
	param(messaging, "DestinationVariable", model.InputMessage, "name", "value")
	listener := func(pkg, name string, entry model.EntryKind, names ...string) {
		given := messaging + ".Payload"
		if entry == model.EntryScheduled {
			given = "" // it is given nothing
		}
		out = append(out, annotation{pkg, name, java.Annotation{Role: java.AnnotationListens, Names: names, Any: given},
			c.Wiring{Kind: c.WireRegister, Handler: &a0, Path: &a1, Entry: entry, Runs: model.RunsConcurrent}})
	}
	listener("org.springframework.jms.annotation", "JmsListener", model.EntryConsumer, "destination")
	listener("org.springframework.amqp.rabbit.annotation", "RabbitListener", model.EntryConsumer, "queues", "queuesToDeclare", "bindings")
	listener("org.springframework.kafka.annotation", "KafkaListener", model.EntryConsumer, "topics", "topicPattern", "topicPartitions")
	listener("org.springframework.messaging.handler.annotation", "MessageMapping", model.EntryConsumer, "value")
	listener("org.springframework.scheduling.annotation", "Scheduled", model.EntryScheduled, "cron", "fixedRateString", "fixedDelayString")
	for _, l := range [][2]string{{"org.springframework.jms.annotation", "JmsListeners"}, {"org.springframework.amqp.rabbit.annotation", "RabbitListeners"},
		{"org.springframework.kafka.annotation", "KafkaListeners"}, {"org.springframework.scheduling.annotation", "Schedules"}} {
		out = append(out, annotation{pkg: l[0], name: l[1], a: java.Annotation{Role: java.AnnotationEach}})
	}
	check := func(pkg, name string) {
		out = append(out, annotation{pkg, name, java.Annotation{Role: java.AnnotationCheck, Names: []string{"value"}},
			c.Wiring{Kind: c.WireUse, Handler: &a0, Scope: c.UseDecorated}})
	}
	check("org.springframework.security.access.prepost", "PreAuthorize")
	check("org.springframework.security.access.annotation", "Secured")
	for _, ee := range []string{"jakarta", "javax"} {
		check(ee+".annotation.security", "RolesAllowed")
		check(ee+".annotation.security", "DenyAll")
		check(ee+".annotation.security", "PermitAll")
	}
	for _, n := range []string{"Component", "Service", "Repository"} {
		out = append(out, annotation{pkg: "org.springframework.stereotype", name: n, a: java.Annotation{Role: java.AnnotationMakes}})
	}
	out = append(out, annotation{pkg: "org.springframework.context.annotation", name: "Configuration", a: java.Annotation{Role: java.AnnotationMakes}},
		annotation{pkg: "jakarta.servlet.annotation", name: "WebFilter", a: java.Annotation{Role: java.AnnotationMakes}},
		annotation{pkg: "javax.servlet.annotation", name: "WebFilter", a: java.Annotation{Role: java.AnnotationMakes}})
	for _, n := range []string{"EnableMethodSecurity", "EnableGlobalMethodSecurity", "EnableReactiveMethodSecurity"} {
		out = append(out, annotation{pkg: "org.springframework.security.config.annotation.method.configuration", name: n, a: java.Annotation{Role: java.AnnotationTurnsOn}})
	}
	return out
}

// callbacks are the types of the servlet API and of Spring whose method runs in front of a request's handler.
var callbacks = []java.Callback{
	{Type: "jakarta.servlet.Filter", Method: "doFilter"}, {Type: "javax.servlet.Filter", Method: "doFilter"},
	{Type: "jakarta.servlet.http.HttpFilter", Method: "doFilter"}, {Type: "javax.servlet.http.HttpFilter", Method: "doFilter"},
	{Type: "org.springframework.web.filter.GenericFilterBean", Method: "doFilter"},
	{Type: "org.springframework.web.filter.OncePerRequestFilter", Method: "doFilterInternal"},
	{Type: "org.springframework.web.server.WebFilter", Method: "filter"},
	{Type: "org.springframework.web.servlet.HandlerInterceptor", Method: "preHandle"},
	{Type: "org.springframework.web.servlet.AsyncHandlerInterceptor", Method: "preHandle"},
	{Type: "org.springframework.web.servlet.handler.HandlerInterceptorAdapter", Method: "preHandle"},
}

// Registers is what the Java front end reads of a program's classes for these rules.
func Registers() java.Registers { return java.Registers{Annotations: read(), Callbacks: callbacks} }

func read() []java.Annotation {
	var out []java.Annotation
	for _, a := range annotations() {
		a.a.Name = a.pkg + "." + a.name
		out = append(out, a.a)
	}
	return out
}

func entries() []c.Entry {
	a0 := c.Arg(0)
	var out []c.Entry
	for _, b := range callbacks {
		dot := strings.LastIndexByte(b.Type, '.')
		out = append(out, c.Rule(c.Fn("java:"+b.Type[:dot], b.Type[dot+1:]), c.Entry{Summary: &c.Summary{Params: 1, Variadic: true, Complete: true},
			Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryModule, Runs: model.RunsConcurrent}}, Source: source}))
	}
	for _, a := range annotations() {
		if a.w.Kind == c.WireInvalid {
			if a.a.Role == java.AnnotationTurnsOn {
				out = append(out, c.Rule(c.Fn("java:"+a.pkg, a.name), c.Entry{Summary: &c.Summary{Complete: true}, Source: source}))
			}
			continue // it registers nothing by itself: the front end reads it
		}
		out = append(out, c.Rule(c.Fn("java:"+a.pkg, a.name), c.Entry{Summary: &c.Summary{Params: 1, Variadic: true, Complete: true}, Wiring: []c.Wiring{a.w}, Source: source}))
	}
	return out
}
