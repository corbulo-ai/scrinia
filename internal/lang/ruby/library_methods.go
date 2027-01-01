package ruby

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
)

// The methods of library classes that the rules of the catalogue ask about, by the class that has them. A class of the
// program below one of these has others from modules of other libraries too, and any of those may define a name; for these
// names it is taken that none does.

var controllerMethods = []string{"params", "request", "response", "session", "cookies", "headers", "render", "render_to_string", "head",
	"redirect_to", "redirect_back", "redirect_back_or_to", "send_data", "send_file", "performed?", "action_name", "controller_name",
	"controller_path", "authenticate_or_request_with_http_basic", "authenticate_with_http_basic", "authenticate_or_request_with_http_token",
	"authenticate_with_http_token", "request_http_basic_authentication", "reset_session", "verify_authenticity_token"}

var controllerClassMethods = []string{"before_action", "around_action", "after_action", "prepend_before_action", "prepend_around_action",
	"prepend_after_action", "append_before_action", "append_around_action", "append_after_action", "skip_before_action", "skip_around_action",
	"skip_after_action", "protect_from_forgery", "skip_forgery_protection", "helper_method", "rescue_from", "layout"}

var libMethods = map[string][]string{
	// activerecord 8.0 lib/active_record/querying.rb, connection_handling.rb
	"#<Class:ActiveRecord::Base>":     {"find_by_sql", "async_find_by_sql", "count_by_sql", "connection", "lease_connection"},
	"ActionController::Base":          controllerMethods,
	"ActionController::API":           controllerMethods,
	"#<Class:ActionController::Base>": controllerClassMethods,
	"#<Class:ActionController::API>":  controllerClassMethods,
	// Grape 3 lib/grape/dsl/inside_route.rb, lib/grape/endpoint.rb
	"Grape::Endpoint": {"params", "declared", "error!", "redirect", "status", "content_type", "cookies", "body", "return_no_content",
		"present", "header", "headers", "request", "env", "route", "version", "routes", "stream", "sendfile"},
}

// requestValues are the classes of what the methods of libMethods give of the request: every method of one of these gives a
// part of it (catalog/rails, catalog/grape).
var requestValues = map[string]map[string]string{
	"ActionController::Base": controllerValues,
	"ActionController::API":  controllerValues,
	"Grape::Endpoint": {"params": "ActionController::Parameters", "declared": "ActionController::Parameters", "request": "ActionDispatch::Request",
		"headers": "ActionController::Parameters", "cookies": "ActionController::Parameters"},
	// what is taken out of the parameters of a request and holds parameters itself (actionpack 8 strong_parameters.rb), and the parts of a request that
	// are read by name (actionpack 8 http/request.rb, http/parameters.rb)
	"ActionController::Parameters": parametersOf("require", "required", "permit", "permit!", "slice", "except", "merge", "reverse_merge", "to_unsafe_h", "to_h",
		"deep_dup", "compact", "with_defaults", "select", "reject", "transform_keys"),
	"ActionDispatch::Request": parametersOf("headers", "params", "parameters", "query_parameters", "request_parameters", "path_parameters", "GET", "POST",
		"cookies", "env"),
}

// parametersOf are methods that each give a value read by name.
func parametersOf(methods ...string) map[string]string {
	out := map[string]string{}
	for _, m := range methods {
		out[m] = "ActionController::Parameters"
	}
	return out
}

var controllerValues = map[string]string{"params": "ActionController::Parameters", "request": "ActionDispatch::Request",
	"cookies": "ActionController::Parameters"}

// fileResults are the classes of what the methods of Ruby's own library give that makes files and paths, by owner and method (Ruby 3.4: File.open
// and Tempfile.create give the open file; a Pathname's methods that make a path give a Pathname).
var fileResults = map[string]map[string]string{
	"#<Class:File>":      {"open": "File"},
	"#<Class:Tempfile>":  {"open": "Tempfile", "create": "File"},
	"#<Class:Zip::File>": {"open": "Zip::File"},
	"#<Class:Net::HTTP>": {"start": "Net::HTTP"},
	"#<Class:Pathname>":  {"pwd": "Pathname", "getwd": "Pathname"},
	"#<Class:Rails>":     {"root": "Pathname"}, // railties lib/rails.rb: application.config.root, a Pathname
	"Kernel":             {"Pathname": "Pathname"},
	// connection_handling.rb: a connection of the adapter for the database; the methods that send a statement are the abstract one's
	"#<Class:ActiveRecord::Base>": {"connection": "ActiveRecord::ConnectionAdapters::AbstractAdapter", "lease_connection": "ActiveRecord::ConnectionAdapters::AbstractAdapter"},
	"Pathname": {"join": "Pathname", "+": "Pathname", "/": "Pathname", "parent": "Pathname", "dirname": "Pathname", "basename": "Pathname",
		"cleanpath": "Pathname", "sub": "Pathname", "sub_ext": "Pathname", "relative_path_from": "Pathname", "expand_path": "Pathname",
		"realpath": "Pathname", "open": "File"},
}

// opens are the methods of fileResults that give what they make to their block, where they have one, and then what the block gives.
var opens = map[string]bool{"open": true, "create": true, "start": true}

// givenBy is the class of what method name of library class lib gives when it is called with args, the first of which is the block ("": none known).
func givenBy(lib, name string, args []*ctree.Expr) string {
	if opens[name] && len(args) > 0 && args[0].Kind != ctree.ExprLit {
		return "" // what the block gives
	}
	return fileResults[lib][name]
}

// libOwner is the library class among ancs that has method name by libMethods ("": none).
func libOwner(ancs []anc, name string) string {
	for _, a := range ancs {
		if a.ns == nil && libKnown(a.lib, name) {
			return a.lib
		}
	}
	return ""
}

// libKnown reports that library class lib is known to have method name (libMethods).
func libKnown(lib, name string) bool { return slices.Contains(libMethods[lib], name) }

// behindModule is the program's method name of the ancestors ancs, the first of which is a library's (nil: none, or which
// isn't fixed). Only a library's module can stand before a class or module of the program: a class that includes a gem's
// module and calls what its own superclass or another module of the program defines means that. That the gem's module has
// a method of the same name, which would come first, is left out.
func (u *unit) behindModule(ancs []anc, name string) *method {
	for _, a := range ancs {
		switch {
		case a.ns == nil && a.lib == "":
			return nil // a module of a computed value
		case a.ns == nil:
		case a.ns.mayDefine(name) || len(a.ns.methods[name]) > 1:
			return nil
		case len(a.ns.methods[name]) == 1:
			return a.ns.methods[name][0]
		}
	}
	return nil
}

// A library's controller may derive from a class of the program that a setting names: Devise's from
// Devise.parent_controller, which is "ApplicationController" unless the program sets another (devise.rb), Doorkeeper's from
// base_controller, "ActionController::Base" unless it does (doorkeeper/config.rb). So the filters of that class run before
// their actions, and its methods are theirs.

// controllerSettings are the settings that name such a class: the module whose controllers derive from it, and its default.
var controllerSettings = map[string]struct{ of, byDefault string }{
	"parent_controller=": {"Devise", "ApplicationController"},
	"base_controller":    {"Doorkeeper", ""},
}

// deviseMethods are the methods of Devise's own controllers (app/controllers/devise_controller.rb and devise/).
var deviseMethods = strings.Fields(`new create destroy edit update show cancel failure passthru resource resource_name resource_class scope_name
	signed_in_resource devise_mapping navigational_formats resource= require_no_authentication successfully_sent? set_flash_message
	set_flash_message! set_minimum_password_length devise_i18n_options find_message clean_up_passwords respond_with_navigational
	resource_params translation_scope assert_is_devise_resource! is_navigational_format? unknown_action! is_flashing_format?
	sign_in_params serialize_options auth_options verify_signed_out_user all_signed_out? respond_to_on_destroy build_resource sign_up
	update_resource update_needs_confirmation? after_sign_up_path_for after_inactive_sign_up_path_for after_update_path_for
	authenticate_scope! sign_up_params account_update_params after_resetting_password_path_for assert_reset_token_passed
	after_sending_reset_password_instructions_path_for after_confirmation_path_for after_resending_confirmation_instructions_path_for
	after_sending_unlock_instructions_path_for after_unlock_path_for failed_strategy failure_message after_omniauth_failure_path_for`)

// readControllerSettings reads the classes the settings name.
func (u *unit) readControllerSettings() {
	u.parents = map[string]*ns{}
	named := map[string]string{}
	for _, s := range controllerSettings {
		named[s.of] = s.byDefault
	}
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		if n.T == "CallNode" {
			if s, ok := controllerSettings[n.Str("name")]; ok {
				if args := callArgs(n); len(args) == 1 {
					if c, ok := u.eval(args[0], scope{}).str(); ok {
						named[s.of] = strings.TrimPrefix(c, "::")
					}
				}
			}
		}
		for _, c := range children(n) {
			walk(c)
		}
	}
	for _, f := range u.files {
		if strings.Contains("/"+f.path, "/initializers/") {
			walk(f.d.tree)
		}
	}
	for of, name := range named {
		if c := u.nss[name]; c != nil && !c.module {
			u.parents[of] = c
		}
	}
}

// libParent is the class of the program that library controller lib derives from (nil: none).
func (u *unit) libParent(lib string) *ns {
	if !strings.HasSuffix(lib, "Controller") {
		return nil
	}
	of, _, below := strings.Cut(lib, "::")
	if !below {
		of = strings.TrimSuffix(lib, "Controller")
	}
	return u.parents[of]
}

// aboveLib are the ancestors of a class whose superclass is the library's class lib (meta: of its singleton class).
func (u *unit) aboveLib(lib string, meta bool) []anc {
	name := lib
	if meta {
		name = metaName(lib)
	}
	out := []anc{{lib: name}}
	if c := u.libParent(lib); c != nil {
		if meta {
			c = c.meta
		}
		out = append(out, u.ancestors(c)...)
	}
	return out
}

// smallModules are modules of Ruby and Rails that have a few methods and no others, by those (ActiveModel 8 naming.rb, conversion.rb; GlobalID 1
// identification.rb; Ruby 3.4 forwardable.rb, comparable): one of them beside another library's class leaves no doubt which has a method.
var smallModules = map[string][]string{
	"ActiveModel::Naming":      {"model_name", "extended"},
	"ActiveModel::Conversion":  {"to_model", "to_key", "to_param", "to_partial_path"},
	"GlobalID::Identification": {"to_global_id", "to_gid", "to_gid_param", "to_signed_global_id", "to_sgid", "to_sgid_param"},
	"Forwardable":              {"delegate", "instance_delegate", "def_delegator", "def_delegators", "def_instance_delegator", "def_instance_delegators"},
	"Comparable":               {"==", "<", "<=", ">", ">=", "between?", "clamp"},
}

// ofParent reports whether library class lib, below which a class of the program derives from another of the program's
// (libParent), has method name itself, where its methods are known (known false: they aren't); so of a small module (smallModules).
func (u *unit) ofParent(lib, name string) (has, known bool) {
	if ms, small := smallModules[lib]; small {
		return slices.Contains(ms, name), true
	}
	if !strings.HasPrefix(lib, "Devise") || u.libParent(lib) == nil {
		return false, false
	}
	return slices.Contains(deviseMethods, name), true
}

// givenParameters is the type of what method m of the program gives: the parameters of a request where its last expression is a part of them
// (def file_params = params.require(:file).permit(:path)), else of no class that the source fixes.
func givenParameters(m *method) *ctree.TypeRef {
	if m.node == nil || m.node.T != "DefNode" {
		return unknown()
	}
	last := m.node.N("body")
	if last != nil && last.T == "StatementsNode" {
		if of := last.L("body"); len(of) > 0 {
			last = of[len(of)-1]
		}
	}
	for n := last; n != nil && n.T == "CallNode"; n = n.N("receiver") {
		name := n.Str("name")
		if n.N("receiver") == nil {
			if name == "params" || name == "declared" {
				return libType("ActionController::Parameters")
			}
			break
		}
		if requestValues["ActionController::Parameters"][name] == "" {
			break
		}
	}
	return unknown()
}
