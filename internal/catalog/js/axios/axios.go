// Package axios is the catalogue of axios (npm:axios), from axios 1.13.2 (lib/axios.js, lib/core/Axios.js,
// index.d.ts): the default export and the instances create makes send HTTP requests over the network.
//
// Keys: the verbs are declared by the class Axios (index.d.ts:505-524), which AxiosInstance and AxiosStatic extend,
// so axios.get and instance.get name (npm:axios, Axios, get); calling the default export itself (axios(url)) is
// (npm:axios, "", default); create is AxiosInstance's (526-535, create at 530).
//
// Every request runs the request and response interceptors registered on the instance before (Axios.js:65-198
// _request: interceptors.request/response forEach, then dispatchRequest through the configured adapter): code the
// call site does not name runs, so every request's contract is Open. request is an async function
// (Axios.js:38-63): a failure rejects the promise, nothing throws at the call.
package axios

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"axios"}

const pkg = "npm:axios"

// Package is the axios catalogue package.
var Package = &c.Package{ID: 56, Name: "axios", Entries: entries()}

// request is a request's shape: a new promise fulfilled with the response the network gives (AsyncMade), the URL
// at url when the call takes one, the request body at data when it takes one.
func request(n uint8, url, data *c.Endpoint) *s.S {
	return requestOf(n, url, data, model.MethodInvalid)
}

// requestOf is request with the method it sends: m when the verb states it (Axios.js:208-236 merge {method} over
// the config), else none here (the caller states where the config's method is).
func requestOf(n uint8, url, data *c.Endpoint, m model.RequestMethod) *s.S {
	sh := s.AsyncMade(n).Label(model.LabelNetwork).Open()
	if url != nil {
		sh = sh.Role(model.EffectURL, *url)
	}
	if data != nil {
		sh = sh.Role(model.EffectData, *data)
	}
	if m != model.MethodInvalid {
		sh = sh.Method(m)
	}
	return sh
}

// verbs are the request methods of the verb members.
var verbs = map[string]model.RequestMethod{"delete": model.MethodDelete, "get": model.MethodGet, "head": model.MethodHead,
	"options": model.MethodOptions, "post": model.MethodPost, "put": model.MethodPut, "patch": model.MethodPatch,
	"postForm": model.MethodPost, "putForm": model.MethodPut, "patchForm": model.MethodPatch}

func entries() []c.Entry {
	a0, a1 := s.A0, s.A1
	var out []c.Entry
	// Axios.js:208-217: delete, get, head and options are request(mergeConfig(config || {}, {method, url,
	// data: (config || {}).data})): the URL is argument 0.
	for _, m := range []string{"delete", "get", "head", "options"} {
		out = append(out, c.Rule(c.M(pkg, "Axios", m), requestOf(2, &a0, nil, verbs[m]).Entry()))
	}
	// Axios.js:219-236: post, put and patch, and their Form variants (a multipart/form-data Content-Type), are
	// request(mergeConfig(config || {}, {method, headers, url, data})): the URL is argument 0, the body argument 1.
	for _, m := range []string{"post", "put", "patch", "postForm", "putForm", "patchForm"} {
		out = append(out, c.Rule(c.M(pkg, "Axios", m), requestOf(3, &a0, &a1, verbs[m]).Entry()))
	}
	return append(out,
		// Axios.js:65-71, 91-95: request(config) takes the URL from config.url and the method from config.method,
		// lower-cased, "get" when neither the config nor the defaults name one
		c.Rule(c.M(pkg, "Axios", "request"), request(1, nil, nil).MemberRole(model.EffectURL, a0, "url").
			MethodMember(a0, "method", model.MethodGet).Entry()),
		// axios.js:28-47: the default export is Axios.prototype.request bound to an Axios of the defaults; a string
		// argument 0 is the URL (Axios.js:66-69) and argument 1 the config, whose method is the request's (GET by
		// default); a config as argument 0 is not read here.
		c.Rule(c.Fn(pkg, "default"), request(2, &a0, nil).MethodMember(a1, "method", model.MethodGet).Entry()),
		// axios.js:39-41: create(instanceConfig) is createInstance(mergeConfig(defaultConfig, instanceConfig)): a new
		// instance whose defaults are the receiver's defaults merged with argument 0.
		c.Rule(c.M(pkg, "AxiosInstance", "create"), s.Sig(1).Fresh().Derive(s.Self, a0).Entry()),
	)
}
